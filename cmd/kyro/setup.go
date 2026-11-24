package main

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tui"
)

func termWidth() int {
	if w, _, err := term.GetSize(int(os.Stdout.Fd())); err == nil && w > 0 {
		return w
	}
	return 100
}

type found struct {
	name, url string
	models    []provider.ModelInfo
}

// detectLocal looks for model servers on this machine.
func detectLocal() []found {
	cands := []struct{ name, url string }{
		{"Ollama", "http://localhost:11434/v1"},
		{"LM Studio", "http://localhost:1234/v1"},
		{"llama.cpp", "http://localhost:8080/v1"},
	}
	var out []found
	for _, c := range cands {
		ctx, cancel := context.WithTimeout(context.Background(), 600*time.Millisecond)
		ms, err := provider.New(c.url, "").Models(ctx)
		cancel()
		if err == nil && len(ms) > 0 {
			out = append(out, found{c.name, c.url, ms})
		}
	}
	return out
}

func runSetup() error {
	s, err := config.Load()
	if err != nil {
		return err
	}
	tui.Say("title", "Welcome to Kyro Harness. Two questions and you are ready.")
	fmt.Println()

	local := detectLocal()
	var opts, details []string
	for _, f := range local {
		opts = append(opts, f.name+" on this machine")
		details = append(details, fmt.Sprintf("%s · %d models found", f.url, len(f.models)))
	}
	opts = append(opts, "OpenAI-compatible server", "Anthropic API", "OpenAI API")
	details = append(details, "dgpp, llama.cpp, vLLM, SGLang, Ollama, LM Studio", "needs an API key", "needs an API key")
	i, err := tui.Choose("1/2  Which model server?", "", opts, details)
	if err != nil {
		return err
	}

	var base, name, keyEnvHint string
	needKey := false
	switch {
	case i < len(local):
		base = local[i].url
		name = strings.ToLower(strings.ReplaceAll(local[i].name, " ", ""))
		name = strings.ReplaceAll(name, ".", "")
	case opts[i] == "Anthropic API":
		base, name, needKey, keyEnvHint = "https://api.anthropic.com/v1", "anthropic", true, "ANTHROPIC_API_KEY"
	case opts[i] == "OpenAI API":
		base, name, needKey, keyEnvHint = "https://api.openai.com/v1", "openai", true, "OPENAI_API_KEY"
	default:
		for {
			base, err = tui.Input("Server address", "http://localhost:8080/v1")
			if err != nil {
				return err
			}
			base = normaliseBase(base)
			if u, e := url.Parse(base); e == nil && u.Host != "" {
				break
			}
			tui.Say("warn", "That does not look like an address, e.g. http://10.0.0.20:8888/v1")
		}
		if u, e := url.Parse(base); e == nil {
			name = strings.Split(u.Hostname(), ".")[0]
		}
	}

	key := ""
	if needKey {
		key = os.Getenv(keyEnvHint)
		if key == "" {
			key, err = tui.Input("API key (kept in the system key store)", "")
			if err != nil {
				return err
			}
		} else {
			tui.Say("ok", "Using the key from "+keyEnvHint)
		}
	} else if i >= len(local) {
		key, _ = tui.Input("API key, if the server needs one", "none")
		if key == "none" {
			key = ""
		}
	}

	c := provider.New(base, key)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	models, err := c.Models(ctx)
	cancel()
	if err != nil {
		tui.Say("error", "Could not connect: "+err.Error())
		tui.Say("dim", "Check the address and that the server is running, then run kyro setup again.")
		return tui.ErrCancelled
	}
	tui.Say("ok", fmt.Sprintf("Connected, %d models available", len(models)))

	var model provider.ModelInfo
	if len(models) == 1 {
		model = models[0]
	} else if len(models) > 1 {
		var mo, md []string
		for _, m := range models {
			mo = append(mo, m.ID)
			var d []string
			if m.Context > 0 {
				d = append(d, fmt.Sprintf("%dk context", m.Context/1000))
			}
			if m.Vision {
				d = append(d, "vision")
			}
			md = append(md, strings.Join(d, " · "))
		}
		j, err := tui.Choose("Which model?", "", mo, md)
		if err != nil {
			return err
		}
		model = models[j]
	} else {
		id, err := tui.Input("Model name", "")
		if err != nil || id == "" {
			return tui.ErrCancelled
		}
		model = provider.ModelInfo{ID: id}
	}

	tui.Say("ok", "Detected for "+model.ID+": "+model.Summary())

	name, err = tui.Input("Name this server", name)
	if err != nil {
		return err
	}
	name = strings.ToLower(strings.TrimSpace(strings.ReplaceAll(name, " ", "-")))
	if name == "" {
		name = "local"
	}
	p := config.Provider{Name: name, Kind: "openai", BaseURL: base}
	if key != "" {
		if needKey && os.Getenv(keyEnvHint) == key {
			p.KeyEnv = keyEnvHint
		} else if err := config.SetKey(name, key); err == nil {
			p.KeyName = name
		} else {
			tui.Say("warn", "No key store here: "+err.Error())
			tui.Say("dim", fmt.Sprintf("Set KYRO_%s_KEY in your shell instead.", strings.ToUpper(name)))
			p.KeyEnv = "KYRO_" + strings.ToUpper(name) + "_KEY"
		}
	}
	s.UpsertProvider(p)
	s.Model = config.ModelRef{Provider: name, Model: model.ID}

	fmt.Println()
	k, err := tui.Choose("2/2  Default mode?", "", []string{"Ask", "Auto"}, []string{"asks before edits and commands", "free hand, asks before deleting, pushing or stopping anything"})
	if err != nil {
		return err
	}
	s.Mode = []string{"ask", "auto"}[k]
	if err := s.Save(); err != nil {
		return err
	}
	fmt.Println()
	tui.Say("ok", "Saved to "+config.SettingsPath()+". Type kyro in any project to start.")
	fmt.Println()
	return nil
}

func normaliseBase(b string) string {
	b = strings.TrimSpace(strings.TrimRight(b, "/"))
	if !strings.Contains(b, "://") {
		b = "http://" + b
	}
	if u, err := url.Parse(b); err == nil && (u.Path == "" || u.Path == "/") {
		b += "/v1"
	}
	return b
}
