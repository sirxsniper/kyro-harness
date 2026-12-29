package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/memory"
)

// Memory is what Kyro keeps between conversations (internal/memory): notes
// for every project (the user's) and for this one, and the machines worked
// on with what was done there. The model searches and keeps notes with the
// memory tool; the user sees and edits them with /memory and kyro memory.

func init() { MemoryGuard = memoryGuard }

// memoryGuard refuses text that holds a password, key or token, or the
// placeholder of one ($KYRO_SECRET_n): memory never keeps those. A login
// written as ssh and scp take it, user:password@host (in a note's text,
// its subject or the machines it names), is one.
func memoryGuard(text string) error {
	if reSecretName.MatchString(text) || len(SecretSpans(text)) > 0 || loginInText(text) || looseSecret(text) {
		return errors.New("a password, key or token")
	}
	return nil
}

// A note is kept for good and found in other conversations, so memory
// refuses more than a message keeps from the model: a password written
// the loose ways people write one down ("root pw: …", "Wi-Fi key: …",
// "CT 132 root / …", "proxmox root:…", "… is the password for root",
// another language's word for it), a TOTP secret, a token after its name
// with no colon.
var (
	// pw: X, psw = X, Passwort: X, contraseña es X, mot de passe : X.
	reLoosePassword = regexp.MustCompile(`(?i)(?:^|[^\pL\pN_])(?:pw|psw|pwd|pass|password|passwd|passphrase|passcode|passwort|kennwort|contrase(?:ñ|n)a|mot de passe|mdp|senha|wachtwoord|has(?:ł|l)o|пароль|parol(?:a|ă))\s*(?:[:=]|-|\bis\b|\bwas\b|\bes\b|\best\b|\bist\b)\s*("[^"\n]+"|'[^'\n]+'|\S+)`)
	// Wi-Fi key: X, the key = X.
	reLooseKey = regexp.MustCompile(`(?i)\b(?:key|psk|wpa2?)\s*[:=]\s*("[^"\n]+"|'[^'\n]+'|\S+)`)
	// root / X, admin, X: an account and its password after it.
	reAccountPassword = regexp.MustCompile(`(?i)\b(?:root|admin|administrator|pi|ubuntu|debian|user|guest|postgres|mysql|sa|ftp|git)(?:\s+/\s*|\s*/\s+|\s*,\s*)("[^"\n]+"|'[^'\n]+'|\S+)`)
	// proxmox root:X.
	reAccountColon = regexp.MustCompile(`(?i)\b(?:root|admin|administrator|pi|ubuntu|debian|guest|postgres|mysql|sa|ftp):([^\s:/@,;]+)`)
	// The credentials are admin / X.
	reCredentials = regexp.MustCompile(`(?i)\b(?:credentials?|creds|login|logon)\b[^.\n]{0,40}?\b[^\s/:,]+(?:\s+/\s*|\s*/\s+|\s*,\s*)("[^"\n]+"|'[^'\n]+'|\S+)`)
	// X is the password for root.
	reIsThePassword = regexp.MustCompile(`(?i)("[^"\n]+"|'[^'\n]+'|\S+)\s+(?:is|was)\s+(?:the\s+|my\s+|our\s+|its\s+)?(?:\S+\s+)?(?:password|passwd|pw|passphrase|passcode)\b`)
	// The root password for CT 132 is the same as the router's: X.
	rePasswordColon = regexp.MustCompile(`(?i)\b(?:password|passwd|pw|passphrase|passcode|pwd)\b[^\n:]{0,80}?:\s*("[^"\n]+"|'[^'\n]+'|\S+)`)
	// TOTP secret JBSWY3DPEHPK3PXP.
	reTOTP = regexp.MustCompile(`(?i)\b(?:totp|2fa|otp|mfa|authenticator)\s+(?:secret|seed|key)\s*[:=]?\s*([A-Za-z0-9]{16,})`)
	// Cloudflare API token X, BRAVE_API_KEY X: a long token after its name.
	reNamedToken = regexp.MustCompile(`(?i)\b(?:api[ _-]?(?:key|token)|access[ _-]?token|auth[ _-]?token|bot[ _-]?token|token|[a-z][a-z0-9]*_(?:api_?key|token|secret|password))\s+("[^"\n]+"|'[^'\n]+'|[A-Za-z0-9_\-.:+/=]{16,})`)
)

// looseSecret reports a password, key or token in one of the loose forms.
func looseSecret(text string) bool {
	for _, re := range []*regexp.Regexp{reLoosePassword, reLooseKey, reAccountPassword, reAccountColon, reCredentials, reIsThePassword, rePasswordColon} {
		for _, m := range re.FindAllStringSubmatch(text, -1) {
			// After root: a version or a port is no password (postgres:16-alpine).
			if looseValue(m[1]) && !(re == reAccountColon && m[1][0] >= '0' && m[1][0] <= '9') {
				return true
			}
		}
	}
	for _, re := range []*regexp.Regexp{reTOTP, reNamedToken} {
		for _, m := range re.FindAllStringSubmatch(text, -1) {
			if v := strings.Trim(m[1], `"'`); len(v) >= 16 && strings.IndexFunc(v, func(r rune) bool { return r >= '0' && r <= '9' }) >= 0 && looseValue(v) {
				return true
			}
		}
	}
	return false
}

// looseValue reports a word that looks like a password where a loose form
// puts one: not an ordinary word, a path, a variable or a kind of key; a
// digit or a symbol in it, or a capital after its first letter
// (passwordLike), or quoted.
func looseValue(v string) bool {
	quoted := len(v) > 1 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0]
	t := strings.TrimRight(strings.Trim(v, `"'`), ".,;:!?)")
	low := strings.ToLower(t)
	switch {
	case t == "" || notSecret[low] || keyKind[low] || t == Hidden || strings.ContainsAny(t, `/\~$<>{}[]()`) || strings.HasPrefix(t, "-"):
		return false
	case strings.Contains(low, "password") || strings.Contains(low, "secret") || strings.Contains(low, SecretPrefix):
		return false
	case placeholder(low) || codeRef(t):
		return false
	case quoted:
		return len(t) >= 4
	}
	return passwordLike(strings.Trim(v, `"'`))
}

// reBareLogin is user:password@host with no scheme before it (one with a
// scheme, https://user:password@host, is a secret SecretSpans finds).
var reBareLogin = regexp.MustCompile(`(?:^|[\s"'(<\[=,;])([A-Za-z_][A-Za-z0-9._-]*):([^\s@:/"'<>]+)@(\[[0-9A-Fa-f:.]+\]|[A-Za-z0-9][A-Za-z0-9.-]*)`)

// notLogin are the words before a colon that make user:x@host an address,
// not a login (mailto:x@example.com).
var notLogin = map[string]bool{"mailto": true, "sip": true, "sips": true, "xmpp": true, "im": true, "tel": true, "news": true}

// loginInText reports a user:password@host whose password is written out
// (not a variable, nor one already hidden). An image pinned by its digest,
// name:tag@sha256:..., is no login.
func loginInText(text string) bool {
	for _, ix := range reBareLogin.FindAllStringSubmatchIndex(text, -1) {
		user, pw, host := text[ix[2]:ix[3]], text[ix[4]:ix[5]], text[ix[6]:ix[7]]
		if notLogin[strings.ToLower(user)] || strings.HasPrefix(pw, "$") || pw == "[hidden]" || strings.Trim(pw, "*•x.") == "" {
			continue
		}
		if digest := strings.ToLower(host); (digest == "sha256" || digest == "sha384" || digest == "sha512") && strings.HasPrefix(text[ix[7]:], ":") {
			continue
		}
		return true
	}
	return false
}

// The memory tool's words for what goes wrong (M1-M5).
const (
	memSecret   = "This looks like it holds a password, key or token, and memory never keeps those. Save how to get in instead (for example: key login as root)."
	memTooLong  = "A memory note holds one fact in at most 600 characters: split this into notes of their own."
	memFull     = "Memory for %s holds 1,000 notes, the most it keeps: forget or merge some in /memory first."
	memNoID     = "No memory note ID: search memory to find its id."
	memNotHere  = "memory is not available here"
	memOff      = "Memory is off in this conversation (in the settings, or --no-memory for this session): do not search or save memory."
	memSubagent = "Only the main conversation saves memory: put the fact in your report."
)

// MemoryTool is the memory tool: search, save, update, forget.
type MemoryTool struct{}

func (MemoryTool) Name() string { return "memory" }
func (MemoryTool) Description() string {
	return "Kyro's memory between conversations: notes (the user's, for every project, and this project's) and the machines worked on with what was done there. search finds notes and machines; save keeps one fact for later; update or forget a note by its id."
}
func (MemoryTool) Schema() map[string]any {
	return schema([]string{"action"}, map[string]any{
		"action":  map[string]any{"type": "string", "enum": []string{"search", "save", "update", "forget"}},
		"query":   prop("string", "search: words, a host, an IP or a container (CT 132)."),
		"text":    prop("string", "save, update: the fact, in one or two sentences."),
		"subject": prop("string", "save: a short name for what it is about; the same subject updates its note."),
		"kind":    map[string]any{"type": "string", "enum": memory.Kinds},
		"hosts":   map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Machines it is about: addresses, containers (CT 132) and the names the user calls them."},
		"scope":   map[string]any{"type": "string", "enum": []string{"user", "project", "all"}, "description": "user: every project; project: this one; all: search every project."},
		"id":      prop("string", "update, forget: the note's id (u-… or p-…)."),
	})
}

// CheckSchema is what a call is checked against before it runs: the
// schema with no argument required, and save_memory's fact and delete, so
// a call written for save_memory, or an alias's call with no action
// (memory_search with a query, remember with a text), still runs.
func (t MemoryTool) CheckSchema() map[string]any {
	s := t.Schema()
	props := map[string]any{"fact": map[string]any{"type": "string"}, "delete": map[string]any{"type": "boolean"}}
	for k, v := range s["properties"].(map[string]any) {
		props[k] = v
	}
	return map[string]any{"type": "object", "properties": props}
}

// memoryAction is what a call asks for, reading the calls Kyro's older
// save_memory took (fact, id, delete) and the aliases' (memory_search with
// a query, remember with a text).
func memoryAction(args map[string]any) string {
	if a := strings.ToLower(strings.TrimSpace(str(args, "action"))); a != "" {
		if a == "delete" || a == "remove" {
			return "forget"
		}
		if a == "add" || a == "remember" {
			return "save"
		}
		return a
	}
	id, text, query := strings.TrimSpace(str(args, "id")), memText(args), strings.TrimSpace(str(args, "query"))
	switch {
	case id != "" && boolean(args, "delete"):
		return "forget"
	case id != "" && text != "":
		return "update"
	case text != "":
		return "save"
	case query != "":
		return "search"
	case id != "":
		return "forget"
	}
	return ""
}

// memText is the fact a call gives: text, or save_memory's fact.
func memText(args map[string]any) string {
	if t := strings.TrimSpace(str(args, "text")); t != "" {
		return t
	}
	return strings.TrimSpace(str(args, "fact"))
}

// memList reads a list argument: a JSON list, a list sent as text ("a,
// b" or `["a","b"]`, as calls written as text give it).
func memList(args map[string]any, key string) []string {
	switch v := args[key].(type) {
	case []any:
		var out []string
		for _, x := range v {
			if s := strings.TrimSpace(fmt.Sprint(x)); s != "" {
				out = append(out, s)
			}
		}
		return out
	case []string:
		return v
	case string:
		v = strings.TrimSpace(v)
		var list []string
		if strings.HasPrefix(v, "[") && json.Unmarshal([]byte(v), &list) == nil {
			return list
		}
		var out []string
		for _, p := range strings.Split(v, ",") {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
		return out
	}
	return nil
}

// scopeName is a scope as the user reads it.
func scopeName(s memory.Scope) string {
	if s == memory.User {
		return "yours"
	}
	return "this project"
}

func (MemoryTool) Run(ctx context.Context, env *Env, args map[string]any) Result {
	if env.Memory == nil {
		return errResult(memNotHere)
	}
	if env.MemoryMode != nil {
		if on, _ := env.MemoryMode(); !on {
			// The model's line, and the user's: a short one, not the
			// model's instruction.
			return Result{Content: memOff, Display: "memory is off", IsError: true}
		}
	}
	action := memoryAction(args)
	if action != "search" && action != "" && env.Sub != "" {
		return errResult(memSubagent)
	}
	switch action {
	case "search":
		return memSearch(env, args)
	case "save":
		return memSave(env, args)
	case "update":
		return memUpdate(env, args)
	case "forget":
		return memForget(env, args)
	case "":
		return errResult("give action: search, save, update or forget")
	}
	return errResult("memory has no action %q: search, save, update or forget", action)
}

// memError is a store's error in the tool's words.
func memError(err error, scope memory.Scope) Result {
	switch {
	case errors.Is(err, memory.ErrSecret):
		return errResult(memSecret)
	case errors.Is(err, memory.ErrTooLong):
		return errResult(memTooLong)
	case errors.Is(err, memory.ErrFull):
		return errResult(memFull, scopeName(scope))
	case errors.Is(err, memory.ErrNotFound):
		return errResult("%v: search memory to find its id.", err)
	}
	return errResult("%v", err)
}

// memProject sets the project's folder (for its .project file) and gives
// its slug.
func memProject(env *Env) string {
	if env.MemProject != "" && env.Root != "" {
		env.Memory.SetFolder(env.MemProject, config.ProjectFolder(env.Root))
	}
	return env.MemProject
}

// memSession is the session's id (its log's name) for a note's record.
func memSession(env *Env) string {
	return strings.TrimSuffix(filepath.Base(env.SessionPath), ".jsonl")
}

func memSave(env *Env, args map[string]any) Result {
	text := memText(args)
	if text == "" {
		return errResult("give text: the fact to keep, in one or two sentences")
	}
	scope := memory.Scope(strings.ToLower(strings.TrimSpace(str(args, "scope"))))
	if scope == memory.All {
		return errResult("save as yours (scope user) or this project's (scope project); all is for search")
	}
	kind := strings.ToLower(strings.TrimSpace(str(args, "kind")))
	n := memory.Note{Text: text, Subject: str(args, "subject"), Kind: kind, Hosts: memList(args, "hosts"), Scope: scope,
		Project: memProject(env), Source: "model", Session: memSession(env)}
	moved := false
	if kind == "user" || kind == "host" {
		// About the user or a machine: for every project, whatever scope
		// the call gave, so another project's conversation finds it (a
		// host note kept as one project's is never recalled elsewhere).
		moved = n.Scope == memory.Project
		n.Scope = memory.User
	} else if n.Scope == "" {
		n.Scope = memory.Project
	}
	res, err := env.Memory.Save(n)
	if err != nil {
		return memError(err, n.Scope)
	}
	ref := memory.Ref(res.Note, env.MemProject)
	var out string
	if res.Action == "updated" {
		out = fmt.Sprintf("Updated %s (it said: «%s»).", ref, res.Before)
		if res.Different {
			out += " That replaced a different fact; if it still holds, add it back with update or save it under its own subject."
		}
		return Result{Content: out, Display: "updated · " + firstLine(text, 70)}
	}
	where := "this project's"
	if res.Note.Scope == memory.User {
		where = "yours, every project"
	}
	if moved {
		where += ": a " + kind + " note is for every project"
	}
	out = fmt.Sprintf("Saved %s (%s).", ref, where)
	if res.Similar != nil {
		out += fmt.Sprintf(" Similar note %s: «%s». If it is now out of date, update or forget it.", memory.Ref(*res.Similar, env.MemProject), res.Similar.Text)
	}
	return Result{Content: out, Display: "saved · " + firstLine(text, 70)}
}

// memRef reads a call's id: the note's scope, project and id; a result
// when it cannot be changed from here.
func memRef(env *Env, args map[string]any) (memory.Scope, string, string, *Result) {
	ref := strings.TrimSpace(str(args, "id"))
	if ref == "" {
		r := errResult(memNoID)
		return "", "", "", &r
	}
	scope, project, id, ok := memory.ParseRef(ref, env.MemProject)
	if !ok {
		r := errResult("No memory note %q: search memory to find its id (u-… or p-…).", ref)
		return "", "", "", &r
	}
	if scope == memory.Project && project != env.MemProject {
		r := errResult("%s is another project's note: change it from that project.", ref)
		return "", "", "", &r
	}
	return scope, project, id, nil
}

func memUpdate(env *Env, args map[string]any) Result {
	scope, project, id, bad := memRef(env, args)
	if bad != nil {
		return *bad
	}
	var p memory.Patch
	if t := memText(args); t != "" {
		p.Text = &t
	}
	if v, ok := args["subject"].(string); ok {
		p.Subject = &v
	}
	if k := strings.TrimSpace(str(args, "kind")); k != "" {
		p.Kind = &k
	}
	if _, ok := args["hosts"]; ok {
		h := memList(args, "hosts")
		p.Hosts = &h
	}
	if s := memory.Scope(strings.ToLower(strings.TrimSpace(str(args, "scope")))); s == memory.User || s == memory.Project {
		p.Scope = &s
	}
	if p == (memory.Patch{}) {
		return errResult("give text (the new fact), subject, kind, hosts or scope to change")
	}
	if scope == memory.User {
		project = env.MemProject // where a note of yours moves with scope project
	}
	// About a machine or the user: kept yours, for every project, as a
	// save keeps it (a host note moved to one project is never recalled
	// in another), and one made such a kind moves there.
	p.Shared = true
	memProject(env)
	n, old, err := env.Memory.Update(scope, project, id, p)
	if err != nil {
		return memError(err, scope)
	}
	out := fmt.Sprintf("Updated %s (it said: «%s»).", memory.Ref(n, env.MemProject), old)
	asked := scope // where the call leaves it
	if p.Scope != nil {
		asked = *p.Scope
	}
	if asked == memory.Project && n.Scope == memory.User {
		if scope == memory.Project {
			out += " It is yours now, for every project"
		} else {
			out += " It stays yours, for every project"
		}
		out += ": a " + n.Kind + " note is for every project."
	}
	if p.Text != nil && memory.Overlap(n.Text, old) < 0.3 {
		out += " That replaced a different fact; if it still holds, add it back with update or save it under its own subject."
	}
	return Result{Content: out, Display: "updated · " + firstLine(n.Text, 70)}
}

func memForget(env *Env, args map[string]any) Result {
	scope, project, id, bad := memRef(env, args)
	if bad != nil {
		return *bad
	}
	n, err := env.Memory.Forget(scope, project, id)
	if err != nil {
		return memError(err, scope)
	}
	return Result{Content: fmt.Sprintf("Forgot %s («%s»).", memory.Ref(n, env.MemProject), n.Text), Display: "forgot · " + firstLine(n.Text, 70)}
}

func memSearch(env *Env, args map[string]any) Result {
	query := strings.TrimSpace(str(args, "query"))
	if query == "" {
		query = memText(args)
	}
	scope := memory.Scope(strings.ToLower(strings.TrimSpace(str(args, "scope"))))
	kind := strings.ToLower(strings.TrimSpace(str(args, "kind")))
	hits := env.Memory.Search(memory.Query{Text: query, Project: env.MemProject, Kind: kind, Scope: scope, Limit: 10})
	where := "yours and this project's; scope all searches every project"
	switch scope {
	case memory.User:
		where = "yours"
	case memory.Project:
		where = "this project's"
	case memory.All:
		where = "yours and every project's"
	}
	if len(hits) == 0 {
		if query == "" {
			return Result{Content: "Memory holds no notes and no machines (" + where + ").", Display: "searched · 0 found"}
		}
		return Result{Content: fmt.Sprintf("Nothing in memory matches «%s» (%s).", query, where), Display: "searched · 0 found"}
	}
	notes, hosts := 0, 0
	var lines []string
	for _, h := range hits {
		if h.Note != nil {
			notes++
		} else {
			hosts++
		}
		lines = append(lines, memory.SearchLine(h))
	}
	head := fmt.Sprintf("%s, %s (%s):", countText(notes, "note", "notes"), countText(hosts, "machine", "machines"), where)
	return Result{Content: head + "\n" + strings.Join(lines, "\n"), Display: fmt.Sprintf("searched · %d found", len(hits))}
}

// ---- the project's notes as Kyro v0.1.80 kept them ---------------------------
//
// /memory and Kyro Desktop's memory list still work with these until they
// use memory.Store themselves: thin wrappers over the store for one
// project's folder (dir is <memory root>/<project slug>).

// MemoryNote is one saved note.
type MemoryNote struct {
	ID    string // e.g. 20261126-141530
	Text  string
	Saved time.Time
}

// memoryDir is the store and the project of a project's memory folder.
func memoryDir(dir string) (*memory.Store, string) {
	dir = filepath.Clean(dir)
	return memory.Open(filepath.Dir(dir), memory.Options{Guard: memoryGuard, SSHConfig: "-"}), filepath.Base(dir)
}

// MemoryNotes lists the notes in dir, oldest first.
func MemoryNotes(dir string) []MemoryNote {
	if dir == "" {
		return nil
	}
	s, p := memoryDir(dir)
	var out []MemoryNote
	for _, n := range s.Notes(memory.Project, p) {
		out = append(out, MemoryNote{ID: n.ID, Text: n.Text, Saved: n.Saved})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// LoadMemory returns the newest notes that fit in maxChars, oldest first,
// each as "[id] text".
func LoadMemory(dir string, maxChars int) []string {
	notes := MemoryNotes(dir)
	var out []string
	total := 0
	for i := len(notes) - 1; i >= 0; i-- {
		if total+len(notes[i].Text) > maxChars {
			break
		}
		total += len(notes[i].Text)
		out = append([]string{"[" + notes[i].ID + "] " + notes[i].Text}, out...)
	}
	return out
}

// SaveMemoryNote saves a new note and returns its id.
func SaveMemoryNote(dir, text string) (string, error) {
	if strings.TrimSpace(text) == "" {
		return "", fmt.Errorf("a memory needs some text")
	}
	s, p := memoryDir(dir)
	n, err := s.Add(memory.Note{Scope: memory.Project, Project: p, Text: text, Source: "user"})
	if err != nil {
		return "", memWrapErr(err, "")
	}
	return n.ID, nil
}

// memWrapErr is a store's error as the wrappers said them.
func memWrapErr(err error, id string) error {
	switch {
	case errors.Is(err, memory.ErrNotFound):
		return fmt.Errorf("no memory %q", strings.Trim(strings.TrimSpace(id), "[]"))
	case errors.Is(err, memory.ErrSecret):
		return errors.New(memSecret)
	case errors.Is(err, memory.ErrTooLong):
		return errors.New(memTooLong)
	}
	return err
}

// UpdateMemoryNote replaces a note's text and returns what it said before.
func UpdateMemoryNote(dir, id, text string) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", fmt.Errorf("a memory needs some text; to forget it, delete it")
	}
	s, p := memoryDir(dir)
	_, old, err := s.Update(memory.Project, p, id, memory.Patch{Text: &text})
	if err != nil {
		return "", memWrapErr(err, id)
	}
	return old, nil
}

// DeleteMemoryNote forgets a note and returns what it said.
func DeleteMemoryNote(dir, id string) (string, error) {
	s, p := memoryDir(dir)
	n, err := s.Forget(memory.Project, p, id)
	if err != nil {
		return "", memWrapErr(err, id)
	}
	return n.Text, nil
}
