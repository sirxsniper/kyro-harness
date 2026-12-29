package skillimport

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// YesAsker answers yes to every question: the first option, every row (-y).
type YesAsker struct{}

// nobody is the Asker of a caller that gave none: no one can answer.
type nobody struct{}

func (nobody) Confirm(title, detail, yes, no string) (bool, error)        { return false, ErrNoOneToAsk }
func (nobody) Choose(title, detail string, options []string) (int, error) { return -1, ErrNoOneToAsk }
func (nobody) ChooseMany(title, detail string, items []Item) ([]int, error) {
	return nil, ErrNoOneToAsk
}

func (YesAsker) Confirm(title, detail, yes, no string) (bool, error) { return true, nil }
func (YesAsker) Choose(title, detail string, options []string) (int, error) {
	return 0, nil
}
func (YesAsker) ChooseMany(title, detail string, items []Item) ([]int, error) {
	out := make([]int, len(items))
	for i := range out {
		out[i] = i
	}
	return out, nil
}

// envAsker asks through the conversation's ask (the skill tool's install):
// the screen's dialog, Kyro Desktop's window, rpc's ask. A typed answer
// takes a choice's words or its number, as the box shows it; one that is
// neither is asked once more, then is No (what was typed is kept for the
// model's line). No answer (Esc) or an error is No; a pick list takes the
// names typed for "Only some".
type envAsker struct {
	ctx       context.Context
	env       *tools.Env
	typed     string // the names typed for "Only some"
	unmatched string // a typed answer that was none of the choices, twice
}

func (a *envAsker) ask(q tools.Question) (string, error) {
	if a.env == nil || a.env.Ask == nil {
		return "", ErrNoOneToAsk
	}
	ans, err := a.env.Ask(a.ctx, q)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(ans), nil
}

func (a *envAsker) Confirm(title, detail, yes, no string) (bool, error) {
	i, err := a.Choose(title, detail, []string{yes, no})
	return err == nil && i == 0, err
}

func (a *envAsker) Choose(title, detail string, options []string) (int, error) {
	q := tools.Question{Header: "Install", Text: title, Show: detail, Plain: true, Options: options, Recommended: -1,
		Other: "Something else", OtherDetail: "type one of the choices, or its number"}
	pick := len(options) == 3 && options[1] == "Choose"
	if pick {
		// A pick list: all, or only some by name, in one question.
		q.Options = []string{options[0], options[2]}
		q.Other, q.OtherDetail = "Only some", "type their names, separated by commas"
	}
	shownOpts := q.Options
	for tries := 0; ; tries++ {
		ans, err := a.ask(q)
		if err != nil {
			return len(options) - 1, err
		}
		for i, o := range options {
			if strings.EqualFold(ans, o) {
				return i, nil
			}
		}
		if n, err := strconv.Atoi(ans); err == nil && n >= 1 && n <= len(shownOpts) {
			for i, o := range options {
				if o == shownOpts[n-1] {
					return i, nil
				}
			}
		}
		switch {
		case ans == "" || ans == tools.NoAnswer:
			return len(options) - 1, nil
		case pick:
			if !strings.EqualFold(ans, "Only some") {
				a.typed = ans
			}
			return 1, nil
		case tries >= 1:
			a.unmatched = ans
			return len(options) - 1, nil
		}
		// Not one of the choices: asked again (what it adds is shown already).
		q.Show, q.Text = "", "“"+cutLine(ans, 60)+"” is not one of the choices. "+title
	}
}

func (a *envAsker) ChooseMany(title, detail string, items []Item) ([]int, error) {
	names := a.typed
	a.typed = ""
	if names == "" {
		var list []string
		for _, it := range items {
			list = append(list, it.Label)
		}
		ans, err := a.ask(tools.Question{Header: "Install", Text: title + " Type their names, separated by commas.", Plain: true, Show: strings.Join(list, "\n"), Recommended: -1})
		if err != nil {
			return nil, err
		}
		if ans == tools.NoAnswer {
			return nil, nil
		}
		names = ans
	}
	return pickByName(items, names), nil
}

// pickByName finds the rows typed by name or number.
func pickByName(items []Item, typed string) []int {
	var out []int
	for _, w := range strings.FieldsFunc(typed, func(r rune) bool { return r == ',' || r == ' ' || r == ';' }) {
		w = strings.TrimSpace(w)
		if n, err := strconv.Atoi(w); err == nil && n >= 1 && n <= len(items) {
			out = append(out, n-1)
			continue
		}
		for i, it := range items {
			label := strings.TrimSuffix(it.Label, " (plugin)")
			if strings.EqualFold(label, w) {
				out = append(out, i)
				break
			}
		}
	}
	sort.Ints(out)
	var keep []int
	for i, n := range out {
		if i == 0 || n != out[i-1] {
			keep = append(keep, n)
		}
	}
	return keep
}

// ---- DeepSeek Harness plugin indexes --------------------------------------------

// readIndex reads a JSON file a link named: a DeepSeek Harness plugin index
// ("format": 1, plugins[].versions[].source), each plugin with its newest
// version, or a marketplace.json read on its own (whose plugins in its own
// repository cannot be reached from it).
func readIndex(st *stage) (Layout, error) {
	lay := Layout{Servers: map[string]config.MCPServer{}}
	entries, _ := os.ReadDir(st.src)
	var file string
	for _, en := range entries {
		if strings.HasSuffix(strings.ToLower(en.Name()), ".json") {
			file = filepath.Join(st.src, en.Name())
		}
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return lay, errNoSkills(st.link.Typed)
	}
	var idx struct {
		Format  json.Number `json:"format"`
		Title   string      `json:"title"`
		Plugins []struct {
			Name        string `json:"name"`
			Title       string `json:"title"`
			Description string `json:"description"`
			Versions    []struct {
				Version   string         `json:"version"`
				Published json.Number    `json:"publishTimestamp"`
				Source    map[string]any `json:"source"`
			} `json:"versions"`
			Source json.RawMessage `json:"source"`
		} `json:"plugins"`
	}
	if err := json.Unmarshal(b, &idx); err != nil {
		return lay, fail("E10", "%s is not a plugin index Kyro can read: %v.", st.link.Typed, err)
	}
	if idx.Format.String() == "1" {
		lay.Kind, lay.Harness, lay.Name = "dsh-index", "dsh", sanitiseName(idx.Title)
		for _, p := range idx.Plugins {
			if len(p.Versions) == 0 {
				continue
			}
			best := p.Versions[0]
			for _, v := range p.Versions[1:] {
				a, _ := best.Published.Int64()
				c, _ := v.Published.Int64()
				if c > a {
					best = v
				}
			}
			src := map[string]any{}
			for k, v := range best.Source {
				src[k] = v
			}
			if t, _ := src["type"].(string); t == "npm" {
				if _, ok := src["package"]; !ok {
					src["package"] = p.Name
				}
				src["version"] = best.Version
			}
			lay.Plugins = append(lay.Plugins, Entry{Name: p.Name, Description: oneLine(firstOf(p.Description, p.Title)), Source: src, Version: best.Version})
		}
		if len(lay.Plugins) == 0 {
			return lay, errNoSkills(st.link.Typed)
		}
		return lay, nil
	}
	// A marketplace.json on its own: only plugins with a source of their own.
	if len(idx.Plugins) > 0 {
		os.MkdirAll(filepath.Join(st.src, ".claude-plugin"), 0o755)
		os.WriteFile(filepath.Join(st.src, ".claude-plugin", "marketplace.json"), b, 0o644)
		mlay, err := detectMarketplace(st.src, nil, Layout{Servers: map[string]config.MCPServer{}})
		if err != nil {
			return lay, err
		}
		var keep []Entry
		for _, en := range mlay.Plugins {
			if _, ok := entryFolder(en); ok {
				mlay.Skipped = append(mlay.Skipped, Skipped{en.Name, "it lives in the marketplace's own repository: give the repository's link instead"})
				continue
			}
			keep = append(keep, en)
		}
		mlay.Plugins = keep
		mlay.Skills = nil
		if len(keep) == 0 {
			return lay, fail("E10", "The plugins of %s live in its own repository: give the repository's link instead.", st.link.Typed)
		}
		return mlay, nil
	}
	return lay, errNoSkills(st.link.Typed)
}
