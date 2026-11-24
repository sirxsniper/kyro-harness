package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/tools"
	"github.com/sirxsniper/kyro-harness/internal/tui"
	"github.com/sirxsniper/kyro-harness/internal/version"
	"github.com/sirxsniper/kyro-harness/internal/web"
)

// githubToken finds a token for the private repo: KYRO_GITHUB_TOKEN,
// GITHUB_TOKEN, or the GitHub CLI's sign-in.
func githubToken() string {
	for _, e := range []string{"KYRO_GITHUB_TOKEN", "GITHUB_TOKEN", "GH_TOKEN"} {
		if v := os.Getenv(e); v != "" {
			return v
		}
	}
	if out, err := exec.Command("gh", "auth", "token").Output(); err == nil {
		return strings.TrimSpace(string(out))
	}
	return ""
}

type release struct {
	Tag    string `json:"tag_name"`
	Assets []struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	} `json:"assets"`
}

func ghGet(ctx context.Context, url, accept string) (*http.Response, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	req.Header.Set("Accept", accept)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if t := githubToken(); t != "" {
		req.Header.Set("Authorization", "Bearer "+t)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode/100 != 2 {
		resp.Body.Close()
		if resp.StatusCode == 404 {
			return nil, errors.New("release not found (the repo is private: sign in with gh auth login, or set KYRO_GITHUB_TOKEN)")
		}
		return nil, fmt.Errorf("GitHub answered %d", resp.StatusCode)
	}
	return resp, nil
}

func assetName() string {
	n := fmt.Sprintf("kyro-%s-%s", runtime.GOOS, runtime.GOARCH)
	if runtime.GOOS == "windows" {
		n += ".exe"
	}
	return n
}

func runUpdate() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	resp, err := ghGet(ctx, "https://api.github.com/repos/"+version.Repo+"/releases/latest", "application/vnd.github+json")
	if err != nil {
		return err
	}
	var rel release
	json.NewDecoder(resp.Body).Decode(&rel)
	resp.Body.Close()
	if rel.Tag == version.Version || "v"+version.Version == rel.Tag {
		tui.Say("ok", "Kyro "+version.Version+" is the latest version.")
		return nil
	}
	var binID, sumID int64
	for _, a := range rel.Assets {
		switch a.Name {
		case assetName():
			binID = a.ID
		case "checksums.txt":
			sumID = a.ID
		}
	}
	if binID == 0 {
		return fmt.Errorf("release %s has no build for %s/%s", rel.Tag, runtime.GOOS, runtime.GOARCH)
	}
	tui.Say("", "Downloading Kyro "+rel.Tag+"…")
	get := func(id int64) ([]byte, error) {
		r, err := ghGet(ctx, fmt.Sprintf("https://api.github.com/repos/%s/releases/assets/%d", version.Repo, id), "application/octet-stream")
		if err != nil {
			return nil, err
		}
		defer r.Body.Close()
		return io.ReadAll(io.LimitReader(r.Body, 200<<20))
	}
	bin, err := get(binID)
	if err != nil {
		return err
	}
	if sumID != 0 {
		sums, err := get(sumID)
		if err != nil {
			return err
		}
		h := sha256.Sum256(bin)
		want := ""
		for _, l := range strings.Split(string(sums), "\n") {
			f := strings.Fields(l)
			if len(f) == 2 && strings.TrimPrefix(f[1], "*") == assetName() {
				want = f[0]
			}
		}
		if want == "" || want != hex.EncodeToString(h[:]) {
			return errors.New("checksum does not match; the download was not installed")
		}
		tui.Say("ok", "Checksum verified")
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	self, _ = filepath.EvalSymlinks(self)
	tmp := self + ".new"
	if err := os.WriteFile(tmp, bin, 0o755); err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		os.Rename(self, self+".old")
	}
	if err := os.Rename(tmp, self); err != nil {
		return err
	}
	tui.Say("ok", "Updated to "+rel.Tag)
	return nil
}

func runDoctor() error {
	tui.Say("title", "Kyro doctor")
	self, _ := os.Executable()
	tui.Say("ok", "kyro "+version.Version+" at "+self)
	if !config.Exists() {
		tui.Say("warn", "Not set up yet: run kyro setup")
		return nil
	}
	s, err := config.Load()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	for _, r := range connections(ctx, s, web.New(web.Options{ExaKey: config.GetKey(s.ExaKeyName, "EXA_API_KEY")})) {
		if r.OK {
			tui.Say("ok", fmt.Sprintf("%s · %s · %s", r.Name, r.Address, r.Ping))
		} else {
			tui.Say("warn", fmt.Sprintf("%s · %s · %s", r.Name, r.Address, r.Detail))
		}
	}
	if _, err := exec.LookPath("git"); err == nil {
		tui.Say("ok", "git found: snapshots and /undo work")
	} else {
		tui.Say("warn", "git not found: /undo and the done gate's change detection are off")
	}
	if _, err := exec.LookPath("rg"); err == nil {
		tui.Say("ok", "ripgrep found: fast search")
	} else {
		tui.Say("dim", "ripgrep not found: search uses the built-in engine")
	}
	if b := tools.FindBrowser(); b != "" {
		tui.Say("ok", "browser for screenshots: "+b)
	} else {
		tui.Say("warn", "no Chrome, Chromium, Edge or Brave: screenshots are off")
	}
	inPath := false
	for _, d := range filepath.SplitList(os.Getenv("PATH")) {
		if _, err := os.Stat(filepath.Join(d, filepath.Base(self))); err == nil {
			inPath = true
		}
	}
	if inPath {
		tui.Say("ok", "kyro is on your PATH")
	} else {
		tui.Say("warn", "kyro is not on your PATH: open a new terminal, or add "+filepath.Dir(self))
	}
	return nil
}

func runUninstall() error {
	i, err := tui.Choose("Remove Kyro?", "", []string{"Remove the program only", "Remove the program, settings, sessions and memory", "Cancel"}, nil)
	if err != nil || i == 2 {
		return tui.ErrCancelled
	}
	self, _ := os.Executable()
	if s, err := config.Load(); err == nil {
		for _, p := range s.Providers {
			if p.KeyName != "" && i == 1 {
				config.DeleteKey(p.KeyName)
			}
		}
	}
	if i == 1 {
		os.RemoveAll(config.Dir())
	}
	os.Remove(self)
	tui.Say("ok", "Kyro removed. The PATH line in your shell profile can be deleted by hand.")
	return nil
}
