// Command kyro is Kyro Harness: a terminal coding agent.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/commands"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/snapshot"
	"github.com/sirxsniper/kyro-harness/internal/tools"
	"github.com/sirxsniper/kyro-harness/internal/tui"
	"github.com/sirxsniper/kyro-harness/internal/version"
	"github.com/sirxsniper/kyro-harness/internal/web"
)

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "version", "--version", "-v":
			fmt.Println("kyro", version.Version)
			return
		case "setup":
			exit(runSetup())
		case "update":
			exit(runUpdate())
		case "doctor":
			exit(runDoctor())
		case "uninstall":
			exit(runUninstall())
		case "help", "--help", "-h":
			usage()
			return
		}
	}
	exit(run())
}

func exit(err error) {
	if err != nil && !errors.Is(err, tui.ErrCancelled) {
		tui.Say("error", err.Error())
		os.Exit(1)
	}
	os.Exit(0)
}

func usage() {
	fmt.Print(`Kyro Harness ` + version.Version + `

Usage:
  kyro                    start in the current folder
  kyro -p "task"          run one task without the screen and print the result
  kyro --continue         reopen the last session in this folder
  kyro --mode auto|full   start in another permission mode (full lasts one session)
  kyro --model name       use another model (provider/model or model)
  kyro setup              connect a model server
  kyro update             install the latest version
  kyro doctor             check the install and connections
  kyro uninstall          remove Kyro

Inside: type / for commands, shift+tab to switch Ask and Auto, esc to stop.
`)
}

func run() error {
	fs := flag.NewFlagSet("kyro", flag.ContinueOnError)
	mode := fs.String("mode", "", "ask, auto or full")
	modelFlag := fs.String("model", "", "model to use")
	prompt := fs.String("p", "", "run one task and print the result")
	cont := fs.Bool("continue", false, "reopen the last session")
	fs.BoolVar(cont, "c", false, "reopen the last session")
	trust := fs.Bool("trust", false, "trust this folder without asking (headless)")
	if err := fs.Parse(os.Args[1:]); err != nil {
		return nil
	}
	if *prompt == "" && fs.NArg() > 0 {
		*prompt = strings.Join(fs.Args(), " ")
	}
	headless := *prompt != ""

	root, err := os.Getwd()
	if err != nil {
		return err
	}
	if !config.Exists() {
		if headless {
			return errors.New("Kyro is not set up yet: run kyro once without -p, or kyro setup")
		}
		if err := runSetup(); err != nil {
			return err
		}
	}
	s, err := config.Load()
	if err != nil {
		return err
	}

	// Folder trust
	if !config.IsTrusted(root) {
		if headless {
			if !*trust {
				return fmt.Errorf("this folder is not trusted yet: run kyro here once, or pass --trust")
			}
			config.Trust(root)
		} else if err := askTrust(root); err != nil {
			return err
		}
	}

	// Model
	ref := s.Model
	if *modelFlag != "" {
		ref = parseModelFlag(*modelFlag, s)
	}
	main, err := connectModel(s, ref)
	if err != nil {
		return err
	}

	permMode := permission.Ask
	if m, ok := permission.ParseMode(s.Mode); ok {
		permMode = m
	}
	if *mode != "" {
		m, ok := permission.ParseMode(*mode)
		if !ok {
			return fmt.Errorf("unknown mode %q (ask, auto, full)", *mode)
		}
		permMode = m
	}

	slug := config.ProjectSlug(root)
	notesName, notes, userNotes := agent.ProjectNotes(root, config.Path("KYRO.md"))
	memDir := config.Path("memory", slug)
	memory := tools.LoadMemory(memDir, 6000)
	shell := tools.DefaultShell()
	system := agent.SystemPrompt(root, shell, notesName, notes, userNotes, memory)
	rules := config.ProjectRules(root)
	rules.Allow = append(rules.Allow, s.Permissions.Allow...)
	rules.Ask = append(rules.Ask, s.Permissions.Ask...)
	rules.Deny = append(rules.Deny, s.Permissions.Deny...)
	cmds := commands.Load(config.Path("commands"), filepath.Join(root, ".kyro", "commands"))

	sessDir := config.Path("sessions", slug)
	var log *session.Log
	var resumed []provider.Message
	if *cont {
		if list := session.List(sessDir); len(list) > 0 {
			resumed, _ = session.Load(list[0].Path)
			log, _ = session.Append(list[0].Path)
		}
	}
	if log == nil {
		if log, err = session.New(sessDir); err != nil {
			return err
		}
	}
	defer log.Close()
	defer tools.StopAllJobs()

	webClient := web.New(web.Options{ExaKey: config.GetKey(s.ExaKeyName, "EXA_API_KEY")})
	cfg := agent.Config{
		Root: root, Main: main, Effort: s.Effort, MaxOutput: s.MaxOutputTokens,
		Mode: permMode, Rules: permission.Rules{Allow: rules.Allow, Ask: rules.Ask, Deny: rules.Deny},
		AllowDisasters: s.AllowDisasters, Web: webClient,
		Snap: snapshot.Open(root, config.Path("snapshots", slug)), Log: log, Commands: cmds,
		Headless: headless, System: system, Checks: agent.ChecksFromNotes(notes),
		MemDir: memDir, TmpDir: config.Path("tmp", slug), Shell: shell,
		MaxSubagents: s.Subagents(),
	}
	if v := pickVision(s, main); v != nil {
		cfg.Vision = v
	}
	if s.SubagentModel.Model != "" {
		if sm, err := connectModel(s, s.SubagentModel); err == nil {
			cfg.Subagent = &sm
		}
	}

	if headless {
		return runHeadless(cfg, *prompt, resumed)
	}

	bridge := tui.NewBridge()
	a := agent.New(cfg, bridge)
	if resumed != nil {
		a.LoadMessages(resumed)
	}
	printStart(root, s, main, permMode, notesName, len(memory), len(cmds), sessDir, resumed != nil)
	if permMode == permission.Full {
		fmt.Println(fullBannerText())
	}
	return tui.Run(bridge, tui.Options{
		Agent: a, Root: root, Settings: s, Commands: cmds, Version: version.Version,
		NotesName: notesName, MemoryCount: len(memory), MCPCount: 1, SkillCount: 0,
		ListModels: func(ctx context.Context) []tui.ModelChoice { return listModels(ctx, s) },
		UseModel: func(c tui.ModelChoice) (agent.Model, error) {
			m, err := connectModel(s, config.ModelRef{Provider: c.Provider, Model: c.Info.ID})
			if err == nil {
				s.Model = config.ModelRef{Provider: c.Provider, Model: c.Info.ID}
				s.Save()
			}
			return m, err
		},
		SetVision: func(c tui.ModelChoice) error {
			s.VisionModel = config.ModelRef{Provider: c.Provider, Model: c.Info.ID}
			return s.Save()
		},
		Connections: func(ctx context.Context) []tui.ConnRow { return connections(ctx, s, webClient) },
		SessionsDir: sessDir,
		Resume: func(path string) (string, error) {
			msgs, err := session.Load(path)
			if err != nil {
				return "", err
			}
			a.LoadMessages(msgs)
			return fmt.Sprintf("Opened the session from %s (%d messages).", filepath.Base(path), len(msgs)), nil
		},
		TestServer: func(ctx context.Context, base, key string) ([]provider.ModelInfo, error) {
			return provider.New(base, key).Models(ctx)
		},
		SaveAgents: func(n int) {
			s.SetSubagents(n)
			s.Save()
		},
		SaveMode: func(m permission.Mode) {
			if m != permission.Full {
				s.Mode = m.String()
				s.Save()
			}
		},
	})
}

func parseModelFlag(v string, s *config.Settings) config.ModelRef {
	if p, m, ok := strings.Cut(v, "/"); ok {
		if _, found := s.Provider(p); found {
			return config.ModelRef{Provider: p, Model: m}
		}
	}
	return config.ModelRef{Provider: s.Model.Provider, Model: v}
}

func clientFor(p config.Provider, s *config.Settings) *provider.Client {
	c := provider.New(p.BaseURL, config.GetKey(p.KeyName, p.KeyEnv))
	c.IdleTimeout = time.Duration(s.IdleTimeoutSec) * time.Second
	return c
}

// connectModel connects to a provider and reads the model's details.
func connectModel(s *config.Settings, ref config.ModelRef) (agent.Model, error) {
	p, ok := s.Provider(ref.Provider)
	if !ok {
		return agent.Model{}, fmt.Errorf("no server named %q; run kyro setup", ref.Provider)
	}
	c := clientFor(p, s)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	models, err := c.Models(ctx)
	if err != nil {
		return agent.Model{}, fmt.Errorf("cannot reach %s at %s: %v (check the server, or run kyro setup)", p.Name, p.BaseURL, err)
	}
	info := provider.ModelInfo{ID: ref.Model}
	found := false
	for _, m := range models {
		if m.ID == ref.Model {
			info, found = m, true
		}
	}
	if !found {
		if ref.Model == "" && len(models) > 0 {
			info = models[0]
		} else if len(models) > 0 {
			var ids []string
			for _, m := range models {
				ids = append(ids, m.ID)
			}
			return agent.Model{}, fmt.Errorf("%s has no model %q; it has: %s", p.Name, ref.Model, strings.Join(ids, ", "))
		}
	}
	c.SendReasoning = info.ReasoningSeparate || strings.Contains(strings.ToLower(info.ID), "qwen")
	return agent.Model{Provider: p.Name, Client: c, Info: info}, nil
}

func pickVision(s *config.Settings, main agent.Model) *agent.Model {
	if main.Info.Vision {
		return nil
	}
	if s.VisionModel.Model != "" {
		if v, err := connectModel(s, s.VisionModel); err == nil {
			return &v
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, c := range listModels(ctx, s) {
		if c.Info.Vision {
			if v, err := connectModel(s, config.ModelRef{Provider: c.Provider, Model: c.Info.ID}); err == nil {
				return &v
			}
		}
	}
	return nil
}

func listModels(ctx context.Context, s *config.Settings) []tui.ModelChoice {
	var out []tui.ModelChoice
	for _, p := range s.Providers {
		ms, err := clientFor(p, s).Models(ctx)
		if err != nil {
			continue
		}
		for _, m := range ms {
			out = append(out, tui.ModelChoice{Provider: p.Name, Info: m})
		}
	}
	return out
}

func connections(ctx context.Context, s *config.Settings, w *web.Client) []tui.ConnRow {
	var rows []tui.ConnRow
	for _, p := range s.Providers {
		c := clientFor(p, s)
		row := tui.ConnRow{Name: p.Name, Kind: "OpenAI-compatible", Address: p.BaseURL, Account: "no key needed"}
		if k := config.GetKey(p.KeyName, p.KeyEnv); k != "" {
			row.Account = "key " + config.Mask(k)
		}
		if d, err := c.Ping(ctx); err == nil {
			row.OK, row.Ping = true, fmt.Sprintf("%d ms", d.Milliseconds())
			if ms, err := c.Models(ctx); err == nil {
				var ids []string
				for _, m := range ms {
					ids = append(ids, m.ID)
				}
				row.Detail = "models: " + strings.Join(ids, ", ")
				if len(ms) > 0 && ms[0].Context > 0 {
					row.Detail += fmt.Sprintf(" · context %d read from the server", ms[0].Context)
				}
			}
		} else {
			row.Ping = "—"
			row.Detail = err.Error()
		}
		rows = append(rows, row)
	}
	state, ping, err := w.Status(ctx)
	er := tui.ConnRow{Name: "Exa", Kind: "web search, fetch", Address: web.DefaultExaURL, Account: state, OK: err == nil}
	if err == nil {
		er.Ping = fmt.Sprintf("%d ms", ping.Milliseconds())
	} else {
		er.Ping = "—"
		er.Detail = "web_fetch still works by reading pages directly"
	}
	return append(rows, er)
}

func askTrust(root string) error {
	detail := tui.Dim(root) + "\n\n" +
		"  Kyro will read files and run commands here, and edit them when you allow it.\n" +
		"  Files in this folder (KYRO.md, .kyro/settings.json, .kyro/commands) can change what Kyro does."
	if r := config.RiskyRoot(root); r != "" {
		detail += "\n\n  " + tui.Warn("! "+r+" Better to start Kyro inside a project folder.")
	}
	fmt.Println()
	i, err := tui.Choose("Do you trust the files in this folder?", detail, []string{"Yes, trust this folder", "No, exit"}, nil)
	if err != nil {
		return err
	}
	if i != 0 {
		return tui.ErrCancelled
	}
	return config.Trust(root)
}

func printStart(root string, s *config.Settings, m agent.Model, mode permission.Mode, notesName string, mem, ncmd int, sessDir string, resumed bool) {
	home, _ := os.UserHomeDir()
	shown := root
	if home != "" && strings.HasPrefix(root, home) {
		shown = "~" + strings.TrimPrefix(root, home)
	}
	modeLine := map[permission.Mode]string{permission.Ask: "Ask · shift+tab for Auto", permission.Auto: "Auto · shift+tab for Ask", permission.Full: "Full · this session only"}[mode]
	ctxNote := ""
	if m.Info.Context > 0 {
		ctxNote = fmt.Sprintf(" · %dk context", m.Info.Context/1000)
	}
	project := []string{}
	if notesName != "" {
		project = append(project, notesName)
	}
	project = append(project, fmt.Sprintf("%d commands", ncmd), fmt.Sprintf("memory %d", mem))
	info := []string{
		tui.Bold("Kyro Harness") + " " + tui.Dim(version.Version),
		"",
		tui.Dim("model    ") + m.Info.ID + tui.Dim(" · "+m.Provider+ctxNote),
		tui.Dim("folder   ") + shown,
		tui.Dim("mode     ") + modeLine,
		tui.Dim("project  ") + strings.Join(project, tui.Dim(" · ")),
	}
	width := termWidth()
	tui.Header(info, width)
	if resumed {
		tui.Say("ok", "Reopened the last session in this folder.")
	} else if list := session.List(sessDir); len(list) > 0 {
		fmt.Println("  " + tui.Bold("Recent sessions"))
		for i, si := range list {
			if i == 3 {
				break
			}
			fmt.Printf("    %-18s %-44s %s\n", si.Started.Format("Mon 2 Jan 15:04"), si.Title, tui.Dim(fmt.Sprintf("%d turns", si.Turns)))
		}
		fmt.Println("  " + tui.Dim("/resume or kyro --continue to open one"))
	}
	fmt.Println("\n  " + tui.Dim("Tips  ") + tui.Accent("/init") + tui.Dim(" writes a KYRO.md   ") + tui.Accent("/plan") + tui.Dim(" plans first   ") + tui.Accent("esc") + tui.Dim(" stops Kyro   ") + tui.Accent("/help") + tui.Dim(" keys and commands"))
	fmt.Println()
}

func fullBannerText() string {
	return "  " + tui.Warn("▲ FULL PERMISSIONS") + "  Kyro will not ask before deleting, pushing, deploying or stopping anything.\n  " +
		tui.Dim("Snapshots and the session log stay on. Full lasts for this session only.")
}
