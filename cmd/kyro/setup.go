package main

import (
	"context"
	"fmt"
	"net"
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

// setupTopic is the word after "setup" on the command line, as in
// `kyro setup terminal`, which prints how to make Shift+Enter a new line in
// this terminal instead of asking the setup questions.
func setupTopic(args []string) string {
	for i, a := range args {
		if a == "setup" {
			if i+1 < len(args) {
				return args[i+1]
			}
			return ""
		}
	}
	return ""
}

// bypassDetail is said under the mode question, which offers Ask and Auto:
// two lines, each whole in 80 columns with the question's margin.
const bypassDetail = "Bypass runs commands, edits and decisions without asking, and tells you what\n" +
	"it decided. It is for one session at a time: shift+tab or kyro --mode bypass."

func runSetup() error {
	if setupTopic(os.Args[1:]) == "terminal" {
		fmt.Println(tui.TerminalSetupText())
		return nil
	}
	s, err := config.Load()
	if err != nil {
		return err
	}
	tui.Say("title", "Welcome to Kyro Harness. A few questions and you are ready.")
	fmt.Println()

	local := provider.DetectLocal(800 * time.Millisecond)
	var opts, details []string
	for _, f := range local {
		opts = append(opts, f.Preset.Name+" on this machine")
		details = append(details, fmt.Sprintf("%s · %d models found", f.Preset.BaseURL, len(f.Models)))
	}
	opts = append(opts, "Kyro", "A cloud provider", "An open-source server", provider.CustomPreset.Name)
	details = append(details, "your Kyro console: its address and an API key",
		"OpenAI, Anthropic, Google Gemini, xAI, DeepSeek, Mistral, Qwen, OpenRouter, Groq and more",
		"llama.cpp, Ollama, LM Studio, vLLM, SGLang, LocalAI, Jan and more, here or on another machine",
		provider.CustomPreset.Detail)
	i, err := tui.Choose("Which model server?", "", opts, details)
	if err != nil {
		return err
	}

	var pre provider.Preset
	var base string
	switch {
	case i < len(local):
		pre, base = local[i].Preset, local[i].Preset.BaseURL
	case opts[i] == "Kyro":
		pre, _ = provider.PresetByID("kyro")
	case opts[i] == "A cloud provider", opts[i] == "An open-source server":
		group := provider.GroupCloud
		if opts[i] == "An open-source server" {
			group = provider.GroupLocal
		}
		list := provider.InGroup(group)
		var po, pd []string
		for _, p := range list {
			po, pd = append(po, p.Name), append(pd, p.Detail)
		}
		j, err := tui.Choose("Which one?", "", po, pd)
		if err != nil {
			return err
		}
		pre, base = list[j], list[j].BaseURL
	default:
		pre = provider.CustomPreset
	}
	for base == "" {
		def := "http://localhost:8080/v1"
		if pre.Port > 0 {
			def = fmt.Sprintf("localhost:%d", pre.Port)
		} else if pre.ID == "kyro" {
			def = ""
		}
		label := "Address of the " + pre.Name + " server (an IP, host:port or URL)"
		switch pre.ID {
		case provider.CustomPreset.ID:
			label = "Server address (an IP, host:port or URL)"
		case "kyro":
			label = "Address of your Kyro console (as its Connect page shows it)"
		}
		typed, err := tui.Input(label, def)
		if err != nil {
			return err
		}
		base = provider.NormaliseAddress(typed, pre.Port)
		if u, e := url.Parse(base); e != nil || u.Host == "" {
			tui.Say("warn", "That does not look like an address, e.g. 192.168.1.20:8080 or https://gateway.example.com/v1")
			base = ""
		}
	}
	// An address on api.anthropic.com is Anthropic's however it was given:
	// its key is needed, and ANTHROPIC_API_KEY is read.
	pre = provider.PresetFor(pre, base)
	name := pre.ID
	if name == provider.CustomPreset.ID {
		name = "server" // an IP or localhost says nothing
		if u, e := url.Parse(base); e == nil && net.ParseIP(u.Hostname()) == nil && u.Hostname() != "localhost" {
			name = strings.Split(u.Hostname(), ".")[0]
		}
	}

	key, keyEnv := "", ""
	switch {
	case pre.KeyEnv != "" && pre.Group != provider.GroupLocal && os.Getenv(pre.KeyEnv) != "" && provider.EnvKeyAllowed(base):
		// A key from the environment never goes in plain text to a host
		// off the local network.
		key, keyEnv = os.Getenv(pre.KeyEnv), pre.KeyEnv
		tui.Say("ok", "Using the key from $"+pre.KeyEnv)
	case pre.NeedsKey():
		key, err = tui.Secret("API key (kept in " + config.KeyStore() + "; not shown as you type)")
		if err != nil {
			return err
		}
	case i >= len(local):
		key, _ = tui.Secret("API key, if the server needs one (Enter for none; not shown as you type)")
		if key == "none" {
			key = ""
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	kind := provider.KindFor(pre.ID, base)
	models, found, err := provider.DiscoverKind(ctx, kind, base, key)
	cancel()
	if err != nil {
		tui.Say("error", "Could not connect: "+err.Error())
		tui.Say("dim", "Check the address and that the server is running, then run kyro setup again.")
		return tui.ErrCancelled
	}
	base = found
	tui.Say("ok", fmt.Sprintf("Connected, %d model%s available", len(models), map[bool]string{true: "", false: "s"}[len(models) == 1]))

	var model provider.ModelInfo
	if len(models) == 1 {
		model = models[0]
	} else if len(models) > 1 {
		var mo, md []string
		for _, m := range models {
			mo = append(mo, m.ID)
			var d []string
			if m.NotLoaded() {
				d = append(d, "not loaded")
			}
			if m.Context > 0 {
				d = append(d, fmt.Sprintf("%dk context", m.Context/1000))
			}
			if m.Vision {
				d = append(d, "vision")
			}
			md = append(md, strings.Join(d, " · "))
		}
		for {
			j, err := tui.Choose("Which model?", "", mo, md)
			if err != nil {
				return err
			}
			if !models[j].NotLoaded() {
				model = models[j]
				break
			}
			// Sending to it would load it in place of the one in use.
			tui.Say("warn", provider.NotLoadedLine(models[j].ID, provider.LoadedModels(models)))
		}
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
	p := config.Provider{Name: name, Kind: kind, BaseURL: base, Preset: pre.ID}
	if key != "" {
		if keyEnv != "" {
			p.KeyEnv = keyEnv
		} else if where, err := config.StoreKey(name, key); err == nil {
			p.KeyName = name
			tui.Say("ok", "Key kept in "+where)
		} else {
			tui.Say("warn", "No key store here: "+err.Error())
			tui.Say("dim", fmt.Sprintf("Set KYRO_%s_KEY in your shell instead.", strings.ToUpper(name)))
			p.KeyEnv = "KYRO_" + strings.ToUpper(name) + "_KEY"
		}
	}
	s.UpsertProvider(p)
	s.Model = config.ModelRef{Provider: name, Model: model.ID}

	fmt.Println()
	k, err := tui.Choose("How much should Kyro ask you?", bypassDetail, []string{"Ask", "Auto"}, []string{
		"reads freely; asks before every edit and any command that can change something",
		"free hand in the project; asks before deleting, pushing, stopping or system changes",
	})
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
