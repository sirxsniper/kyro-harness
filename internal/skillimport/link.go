package skillimport

import (
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// ParseLink reads a link, a folder or an install command (§3.2). A path is
// taken from the current folder.
func ParseLink(s string) (Link, error) { return parseLinkIn(s, "", "") }

var (
	reRepoPart   = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
	reShorthand  = regexp.MustCompile(`^([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+?)(?:\.git)?(?:[@#](.+))?$`)
	reMktEntry   = regexp.MustCompile(`^([a-z0-9][a-z0-9._-]*)@([a-z0-9][a-z0-9._-]*)$`)
	reSCPLink    = regexp.MustCompile(`^[A-Za-z0-9._-]+@([A-Za-z0-9.-]+):(.+)$`)
	reHarness    = regexp.MustCompile(`^(claude|pi|dsh|agents|codex|kyro|desktop):([A-Za-z0-9_.:-]+)$`)
	reHex        = regexp.MustCompile(`^[0-9a-fA-F]+$`)
	reNpmName    = regexp.MustCompile(`^(@[a-z0-9][a-z0-9._~-]*/)?[a-z0-9][a-z0-9._~-]*$`)
	reDriveStart = regexp.MustCompile(`^[A-Za-z]:[\\/]`)
	reRef        = regexp.MustCompile(`^[A-Za-z0-9._/@^~+-]+$`)
)

// validRef reports whether ref is something git may be given as a branch,
// a tag or a commit: plain characters only and never an option (a ref of
// "--upload-pack=…" would run a program).
func validRef(ref string) bool {
	return ref != "" && len(ref) <= 255 && !strings.HasPrefix(ref, "-") && reRef.MatchString(ref)
}

// secretQuery reports whether a link's query carries a sign-in: a key
// that names a token, a password or a signature, or a value that looks
// like a key. Such a link is refused (E4) and never said back or kept.
func secretQuery(u *url.URL) bool {
	if u == nil || u.RawQuery == "" {
		return false
	}
	for k, vs := range u.Query() {
		key := strings.ToLower(strings.TrimSpace(k))
		key = strings.NewReplacer("-", "_", ".", "_").Replace(key)
		switch {
		case strings.Contains(key, "token"), strings.Contains(key, "password"), strings.Contains(key, "passwd"), strings.Contains(key, "secret"),
			strings.Contains(key, "signature"), strings.Contains(key, "credential"), strings.Contains(key, "session"),
			strings.Contains(key, "api_key"), strings.Contains(key, "apikey"), strings.HasSuffix(key, "_key"),
			key == "auth", key == "authorization", strings.HasPrefix(key, "auth_"), strings.HasSuffix(key, "_auth"),
			key == "key", key == "pwd", key == "pass", key == "sig", key == "jwt", key == "code":
			return true
		}
		for _, v := range vs {
			if len(tools.SecretSpans(k+"="+v)) > 0 {
				return true
			}
		}
	}
	return false
}

// isFullSHA reports whether ref is a whole commit id.
func isFullSHA(ref string) bool { return len(ref) == 40 && reHex.MatchString(ref) }

// isShortSHA reports whether ref looks like a short commit id.
func isShortSHA(ref string) bool { return len(ref) >= 7 && len(ref) < 40 && reHex.MatchString(ref) }

// parseLinkIn reads a link, with paths taken from base ("" = the current
// folder) and ~ from home ("" = the user's folder).
func parseLinkIn(s, base, home string) (Link, error) {
	typed := strings.TrimSpace(s)
	s = cleanTyped(typed)
	if s == "" {
		return Link{}, errUnknown(typed)
	}
	if words := splitWords(s); len(words) > 1 {
		if l, ok, err := parseCommand(words, base, home); ok {
			if err != nil {
				return Link{}, err
			}
			l.Typed = typed
			return l, nil
		}
	}
	l, err := parseOne(s, base, home)
	if err != nil {
		return Link{}, err
	}
	l.Typed = typed
	return l, nil
}

// cleanTyped takes what is around a link off it: quotes, <>, a shell
// prompt, a trailing full stop.
func cleanTyped(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "$ ")
	s = strings.TrimPrefix(s, "> ")
	for len(s) >= 2 && (s[0] == '"' && s[len(s)-1] == '"' || s[0] == '\'' && s[len(s)-1] == '\'' || s[0] == '<' && s[len(s)-1] == '>' || s[0] == '`' && s[len(s)-1] == '`') {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	return strings.TrimRight(s, ".,;")
}

// parseOne reads one link or folder (no command around it).
func parseOne(s, base, home string) (Link, error) {
	low := strings.ToLower(s)
	switch {
	case strings.HasPrefix(low, "javascript:"), strings.HasPrefix(low, "data:"), strings.HasPrefix(low, "vbscript:"):
		return Link{}, errUnknown(s)
	case strings.HasPrefix(low, "http://"):
		// GitHub, GitLab and Codeberg serve https only: their http link is
		// taken as its https one, said, as git@github.com:o/r is.
		if u, err := url.Parse(s); err == nil && httpsOnlyHost[strings.ToLower(u.Host)] {
			l, err := parseHTTPS("https://" + s[len("http://"):])
			if err == nil {
				l.Note = "Using https://" + s[len("http://"):] + " (Kyro fetches over https only)."
			}
			return l, err
		}
		return Link{}, errHTTP()
	case strings.HasPrefix(low, "ssh://"), strings.HasPrefix(low, "git://"):
		return Link{}, errSSH(s)
	case strings.HasPrefix(low, "file://"):
		u, err := url.Parse(s)
		if err != nil || (u.Host != "" && !strings.EqualFold(u.Host, "localhost")) {
			return Link{}, errUnknown(s)
		}
		p := u.Path
		if reDriveStart.MatchString(strings.TrimPrefix(p, "/")) {
			p = strings.TrimPrefix(p, "/")
		}
		return parseLocal(filepath.FromSlash(p), s)
	case strings.HasPrefix(low, "npm:"):
		return parseNpm(s[4:], s)
	case strings.HasPrefix(low, "github:"):
		return parseGitSpec("https://github.com/"+strings.TrimPrefix(s[7:], "/"), s, true)
	case strings.HasPrefix(low, "git+https://"):
		return parseGitSpec(s[4:], s, false)
	case strings.HasPrefix(low, "git+ssh://"), strings.HasPrefix(low, "git+http://"):
		if strings.HasPrefix(low, "git+http://") {
			return Link{}, errHTTP()
		}
		return Link{}, errSSH(s)
	case strings.HasPrefix(low, "git:"):
		return parsePiGit(s[4:], s, base, home)
	}
	if m := reHarness.FindStringSubmatch(s); m != nil && !reDriveStart.MatchString(s) {
		return Link{Kind: "harness", Harness: m[1], Pick: []string{m[2]}}, nil
	}
	if m := reSCPLink.FindStringSubmatch(s); m != nil && !reDriveStart.MatchString(s) && !strings.Contains(s, "://") {
		host, path := strings.ToLower(m[1]), strings.TrimSuffix(strings.TrimSuffix(m[2], "/"), ".git")
		switch host {
		case "github.com", "gitlab.com", "codeberg.org":
			ref := ""
			if i := strings.IndexAny(path, "#@"); i >= 0 {
				path, ref = path[:i], path[i+1:]
			}
			repo := "https://" + host + "/" + strings.Trim(path, "/") + ".git"
			return Link{Kind: "git", Repo: repo, Ref: ref, Note: "Using " + strings.TrimSuffix(repo, ".git") + " (Kyro imports over https only)."}, nil
		}
		return Link{}, errSSH(s)
	}
	if strings.HasPrefix(low, "https://") {
		return parseHTTPS(s)
	}
	// A path that is there comes before the owner/repo shorthand.
	if p, ok := localPath(s, base, home); ok {
		return parseLocal(p, s)
	}
	if strings.HasPrefix(low, "github.com/") || strings.HasPrefix(low, "gitlab.com/") || strings.HasPrefix(low, "codeberg.org/") ||
		strings.HasPrefix(low, "raw.githubusercontent.com/") || strings.HasPrefix(low, "skills.sh/") || strings.HasPrefix(low, "www.npmjs.com/") ||
		strings.HasPrefix(low, "npmjs.com/") || strings.HasPrefix(low, "pi.dev/") || strings.HasPrefix(low, "gist.github.com/") {
		return parseHTTPS("https://" + s)
	}
	if m := reMktEntry.FindStringSubmatch(s); m != nil {
		return Link{Kind: "marketplace-entry", Repo: m[2], Pick: []string{m[1]}}, nil
	}
	if m := reShorthand.FindStringSubmatch(s); m != nil && !strings.HasPrefix(s, ".") && !strings.HasPrefix(s, "@") {
		return Link{Kind: "git", Repo: "https://github.com/" + m[1] + "/" + m[2] + ".git", Ref: m[3]}, nil
	}
	if strings.HasPrefix(s, "@") && reNpmName.MatchString(strings.SplitN(strings.TrimPrefix(s, "@"), "@", 2)[0]) {
		// A scoped package name is npm's, never a folder.
		return parseNpm(s, s)
	}
	return Link{}, errUnknown(s)
}

// modelSourceOK is false for a link the model found itself that names a
// variable ($NAME: localPath would spell it out with this computer's value,
// which a share's or a host's name then carries away) or a path to another
// computer or a device (\\host\share, //host, \\?\…, \??\…: opening one
// sends this computer's sign-in to that host). Such a link is never looked
// at, and nothing is asked.
func modelSourceOK(s string) bool {
	t := cleanTyped(strings.TrimSpace(s))
	if strings.Contains(t, "$") {
		return false
	}
	var words []string
	for _, w := range append(splitWords(t), t) {
		words = append(words, strings.Split(w, "=")...)
	}
	for _, w := range words {
		w = cleanTyped(w)
		for _, p := range []string{"git:", "file:"} {
			if len(w) >= len(p) && strings.EqualFold(w[:len(p)], p) {
				w = w[len(p):]
			}
		}
		if strings.HasPrefix(w, `\??\`) || len(w) >= 2 && strings.ContainsRune(`/\`, rune(w[0])) && strings.ContainsRune(`/\`, rune(w[1])) {
			return false
		}
	}
	return true
}

// localPath is s as a path that is there: ~/ and $VAR spelled out,
// relative to base.
func localPath(s, base, home string) (string, bool) {
	p := s
	if rest, ok := strings.CutPrefix(p, "~"); ok && (rest == "" || rest[0] == '/' || rest[0] == '\\') {
		if home == "" {
			home, _ = os.UserHomeDir()
		}
		if home == "" {
			return "", false
		}
		p = filepath.Join(home, rest)
	}
	p = os.ExpandEnv(p)
	if !filepath.IsAbs(p) && !strings.HasPrefix(p, `\\`) {
		if base == "" {
			base, _ = os.Getwd()
		}
		p = filepath.Join(base, p)
	}
	if _, err := os.Stat(p); err != nil {
		return "", false
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", false
	}
	return abs, true
}

// parseLocal reads a folder or a file that is on this computer.
func parseLocal(p, typed string) (Link, error) {
	fi, err := os.Stat(p)
	if err != nil {
		return Link{}, errNothing(typed, "", "")
	}
	if fi.IsDir() {
		return Link{Kind: "local", Repo: p}, nil
	}
	low := strings.ToLower(p)
	switch {
	case isArchiveName(low):
		return Link{Kind: "archive", URL: p}, nil
	case strings.HasSuffix(low, "marketplace.json"):
		dir := filepath.Dir(p)
		if strings.EqualFold(filepath.Base(dir), ".claude-plugin") {
			dir = filepath.Dir(dir)
		}
		return Link{Kind: "local", Repo: dir, File: "marketplace.json"}, nil
	case strings.EqualFold(filepath.Base(p), "SKILL.md"), strings.EqualFold(filepath.Base(p), "plugin.json"), strings.EqualFold(filepath.Base(p), "package.json"):
		dir := filepath.Dir(p)
		if strings.EqualFold(filepath.Base(dir), ".claude-plugin") {
			dir = filepath.Dir(dir)
		}
		return Link{Kind: "local", Repo: dir}, nil
	case strings.HasSuffix(low, ".md"):
		return Link{Kind: "local", Repo: filepath.Dir(p), File: filepath.Base(p)}, nil
	}
	return Link{}, errUnknown(typed)
}

func isArchiveName(low string) bool {
	for _, x := range []string{".zip", ".skill", ".tgz", ".tar.gz"} {
		if strings.HasSuffix(low, x) {
			return true
		}
	}
	return false
}

// parseNpm reads npm:@scope/name[@version].
func parseNpm(spec, typed string) (Link, error) {
	spec = strings.TrimSpace(spec)
	name, ver := spec, ""
	if i := strings.LastIndex(spec, "@"); i > 0 {
		name, ver = spec[:i], spec[i+1:]
	}
	if !reNpmName.MatchString(name) {
		return Link{}, errUnknown(typed)
	}
	return Link{Kind: "npm", Repo: name, Ref: ver}, nil
}

// parsePiGit reads pi's git:host/path[@ref] (also a local repository).
func parsePiGit(rest, typed, base, home string) (Link, error) {
	rest = strings.TrimSpace(rest)
	if strings.HasPrefix(rest, "//") {
		rest = strings.TrimPrefix(rest, "//")
	}
	if p, ok := localPath(rest, base, home); ok {
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			return Link{Kind: "git", Repo: p}, nil
		}
	}
	if m := reSCPLink.FindStringSubmatch(rest); m != nil {
		return parseOne(rest, base, home)
	}
	if strings.HasPrefix(strings.ToLower(rest), "https://") {
		rest = rest[len("https://"):]
	}
	if strings.ContainsAny(rest, "?#") {
		// A repository's address has no query: one is a sign-in's place
		// (?token=…), never said back.
		return Link{}, errCredentials()
	}
	ref := ""
	if i := strings.LastIndex(rest, "@"); i > 0 && !strings.Contains(rest[i:], "/") {
		rest, ref = rest[:i], rest[i+1:]
	}
	rest = strings.TrimSuffix(strings.TrimSuffix(rest, "/"), ".git")
	parts := strings.Split(rest, "/")
	if len(parts) < 3 || !strings.Contains(parts[0], ".") {
		return Link{}, errUnknown(typed)
	}
	return Link{Kind: "git", Repo: "https://" + rest + ".git", Ref: ref}, nil
}

// parseGitSpec reads pnpm's and dsh's git specs: <https URL or
// github.com/o/r>[#<ref>][&path:/<dir>] (or #path:/dir&<ref>).
func parseGitSpec(s, typed string, github bool) (Link, error) {
	u, frag, _ := strings.Cut(s, "#")
	if strings.Contains(u, "@") && strings.HasPrefix(strings.ToLower(u), "https://") && strings.Contains(strings.SplitN(u[8:], "/", 2)[0], "@") {
		return Link{}, errCredentials()
	}
	if pu, err := url.Parse(u); err == nil && secretQuery(pu) {
		return Link{}, errCredentials()
	}
	if i := strings.IndexByte(u, '?'); i >= 0 {
		u = u[:i] // a repository's address has no query
	}
	u = strings.TrimSuffix(strings.TrimSuffix(u, "/"), ".git")
	if github {
		parts := strings.Split(strings.TrimPrefix(u, "https://github.com/"), "/")
		if len(parts) != 2 || !reRepoPart.MatchString(parts[0]) || !reRepoPart.MatchString(parts[1]) {
			return Link{}, errUnknown(typed)
		}
	}
	l := Link{Kind: "git", Repo: u + ".git"}
	for _, part := range strings.Split(frag, "&") {
		part = strings.TrimSpace(part)
		switch {
		case part == "":
		case strings.HasPrefix(part, "path:"):
			l.Path = cleanPath(strings.TrimPrefix(part, "path:"))
		case strings.HasPrefix(part, "semver:"):
			l.Ref = strings.TrimPrefix(part, "semver:")
		default:
			l.Ref = part
		}
	}
	return l, nil
}

// cleanPath is a folder inside a repository: forward slashes, no leading
// or trailing slash, no . or .. parts.
func cleanPath(p string) string {
	p = strings.ReplaceAll(p, `\`, "/")
	var keep []string
	for _, part := range strings.Split(p, "/") {
		if part == "" || part == "." || part == ".." {
			continue
		}
		keep = append(keep, part)
	}
	return strings.Join(keep, "/")
}

// httpsOnlyHost are the hosts whose http link Kyro takes as https.
var httpsOnlyHost = map[string]bool{"github.com": true, "www.github.com": true, "gitlab.com": true, "www.gitlab.com": true, "codeberg.org": true}

// parseHTTPS reads an https link.
func parseHTTPS(s string) (Link, error) {
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return Link{}, errUnknown(s)
	}
	if u.User != nil || secretQuery(u) {
		return Link{}, errCredentials()
	}
	host := strings.ToLower(u.Hostname())
	fragment := u.Fragment
	query := u.Query()
	p, _ := url.PathUnescape(u.EscapedPath())
	p = strings.Trim(p, "/")
	segs := []string{}
	for _, x := range strings.Split(p, "/") {
		if x != "" {
			segs = append(segs, x)
		}
	}
	low := strings.ToLower(p)
	switch host {
	case "github.com", "www.github.com":
		return parseGitHub(segs, s)
	case "raw.githubusercontent.com":
		if len(segs) < 4 {
			return Link{}, errUnknown(s)
		}
		l := Link{Kind: "git", Repo: "https://github.com/" + segs[0] + "/" + strings.TrimSuffix(segs[1], ".git") + ".git"}
		return fileLink(l, segs[2], segs[3:]), nil
	case "codeload.github.com":
		return Link{Kind: "archive", URL: s}, nil
	case "gist.github.com":
		if len(segs) == 0 {
			return Link{}, errUnknown(s)
		}
		return Link{Kind: "git", Repo: "https://gist.github.com/" + strings.TrimSuffix(segs[len(segs)-1], ".git") + ".git"}, nil
	case "skills.sh", "www.skills.sh":
		if len(segs) < 2 {
			return Link{}, errUnknown(s)
		}
		l := Link{Kind: "git", Repo: "https://github.com/" + segs[0] + "/" + segs[1] + ".git"}
		if len(segs) >= 3 {
			l.Pick = []string{segs[2]}
		}
		return l, nil
	case "www.npmjs.com", "npmjs.com":
		if len(segs) >= 2 && segs[0] == "package" {
			name := segs[1]
			if strings.HasPrefix(name, "@") && len(segs) >= 3 {
				name += "/" + segs[2]
			}
			ver := ""
			if i := indexOf(segs, "v"); i >= 0 && i+1 < len(segs) {
				ver = segs[i+1]
			}
			return parseNpm(name+atVersion(ver), s)
		}
		return Link{}, errUnknown(s)
	case "pi.dev", "www.pi.dev":
		if len(segs) >= 2 && segs[0] == "packages" {
			name := segs[1]
			if strings.HasPrefix(name, "@") && len(segs) >= 3 {
				name += "/" + segs[2]
			}
			return parseNpm(name, s)
		}
		return Link{}, errUnknown(s)
	case "gitlab.com", "codeberg.org":
		return parseForge(host, segs, s)
	}
	if strings.Contains(p, "/_git/") || strings.HasPrefix(p, "_git/") || host == "dev.azure.com" && strings.Contains(p, "_git") {
		return parseAzure(u, segs, query, s)
	}
	switch {
	case isArchiveName(low):
		return Link{Kind: "archive", URL: stripFragment(s)}, nil
	case strings.HasSuffix(low, ".git"):
		l := Link{Kind: "git", Repo: "https://" + u.Host + "/" + p}
		if fragment != "" {
			ref, path, _ := strings.Cut(fragment, ":")
			l.Ref, l.Path = ref, cleanPath(path)
		}
		return l, nil
	case strings.HasSuffix(low, ".json"):
		return Link{Kind: "index", URL: stripFragment(s)}, nil
	case strings.HasSuffix(low, "/skill.md") || low == "skill.md" || strings.HasSuffix(low, ".md"):
		return Link{Kind: "file", URL: stripFragment(s), File: segs[len(segs)-1]}, nil
	}
	return Link{}, errUnknown(s)
}

func stripFragment(s string) string {
	if i := strings.Index(s, "#"); i >= 0 {
		s = s[:i]
	}
	return s
}

func indexOf(list []string, s string) int {
	for i, x := range list {
		if x == s {
			return i
		}
	}
	return -1
}

func atVersion(v string) string {
	if v == "" {
		return ""
	}
	return "@" + v
}

// parseGitHub reads a github.com link: o/r, o/r@ref (pi), tree, blob,
// commit and archive links.
func parseGitHub(segs []string, s string) (Link, error) {
	if len(segs) < 2 {
		return Link{}, errUnknown(s)
	}
	owner, repo := segs[0], segs[1]
	ref := ""
	if i := strings.Index(repo, "@"); i > 0 {
		repo, ref = repo[:i], repo[i+1:]
	}
	repo = strings.TrimSuffix(repo, ".git")
	if !reRepoPart.MatchString(owner) || !reRepoPart.MatchString(repo) {
		return Link{}, errUnknown(s)
	}
	l := Link{Kind: "git", Repo: "https://github.com/" + owner + "/" + repo + ".git", Ref: ref}
	if len(segs) == 2 {
		return l, nil
	}
	switch segs[2] {
	case "tree":
		if len(segs) < 4 {
			return l, nil
		}
		return treeLink(l, segs[3:]), nil
	case "blob", "raw", "edit":
		if len(segs) < 5 {
			return Link{}, errUnknown(s)
		}
		return fileLink(l, segs[3], segs[4:]), nil
	case "commit", "commits":
		if len(segs) >= 4 {
			l.Ref = segs[3]
		}
		return l, nil
	case "archive", "releases":
		if isArchiveName(strings.ToLower(segs[len(segs)-1])) {
			return Link{Kind: "archive", URL: stripFragment(s)}, nil
		}
	case "pulls", "issues", "wiki", "actions", "discussions", "pull":
		return l, nil
	}
	return Link{}, errUnknown(s)
}

// treeLink is a link to a folder at a ref: the ref is the first part of
// what follows, unless the repository has a ref with / in it that fits
// better (told by the fetch, from RefPath).
func treeLink(l Link, rest []string) Link {
	l.Ref = rest[0]
	l.Path = cleanPath(strings.Join(rest[1:], "/"))
	if len(rest) > 1 && !isFullSHA(rest[0]) {
		l.RefPath = strings.Join(rest, "/")
	}
	return l
}

// fileLink is a link to one file at a ref: the whole folder it is in is
// what is fetched; a marketplace.json is read from the repository's root.
func fileLink(l Link, ref string, rest []string) Link {
	name := rest[len(rest)-1]
	l = treeLink(l, append([]string{ref}, rest[:len(rest)-1]...))
	switch low := strings.ToLower(name); {
	case low == "marketplace.json":
		l.File = "marketplace.json"
		l.Path = strings.TrimSuffix(strings.TrimSuffix(l.Path, ".claude-plugin"), "/")
	case low == "plugin.json":
		l.Path = strings.TrimSuffix(strings.TrimSuffix(l.Path, ".claude-plugin"), "/")
	case low == "skill.md", low == "package.json":
	case strings.HasSuffix(low, ".md"):
		l.File = name
	}
	return l
}

// parseForge reads a GitLab or Codeberg link (groups may nest on GitLab).
func parseForge(host string, segs []string, s string) (Link, error) {
	sep := -1
	for i, x := range segs {
		if x == "-" || host == "codeberg.org" && (x == "src" || x == "raw") && i >= 2 {
			sep = i
			break
		}
	}
	repoSegs := segs
	if sep >= 0 {
		repoSegs = segs[:sep]
	}
	if len(repoSegs) < 2 {
		return Link{}, errUnknown(s)
	}
	repoSegs[len(repoSegs)-1] = strings.TrimSuffix(repoSegs[len(repoSegs)-1], ".git")
	l := Link{Kind: "git", Repo: "https://" + host + "/" + strings.Join(repoSegs, "/") + ".git"}
	if sep < 0 {
		return l, nil
	}
	rest := segs[sep+1:]
	if host == "gitlab.com" {
		if len(rest) < 2 {
			return l, nil
		}
		switch rest[0] {
		case "tree":
			return treeLink(l, rest[1:]), nil
		case "blob", "raw":
			if len(rest) < 3 {
				return Link{}, errUnknown(s)
			}
			return fileLink(l, rest[1], rest[2:]), nil
		case "archive":
			return Link{Kind: "archive", URL: stripFragment(s)}, nil
		case "commit":
			l.Ref = rest[1]
			return l, nil
		}
		return Link{}, errUnknown(s)
	}
	// Codeberg: /src/branch/<ref>/<path>, /src/tag/…, /src/commit/…
	file := segs[sep] == "raw"
	if len(rest) >= 2 && (rest[0] == "branch" || rest[0] == "tag" || rest[0] == "commit") {
		rest = rest[1:]
	}
	if len(rest) == 0 {
		return l, nil
	}
	last := strings.ToLower(rest[len(rest)-1])
	if file || len(rest) > 1 && (strings.HasSuffix(last, ".md") || strings.HasSuffix(last, ".json")) {
		return fileLink(l, rest[0], rest[1:]), nil
	}
	return treeLink(l, rest), nil
}

// parseAzure reads an Azure DevOps link (…/_git/<repo>[?path=…&version=GB…]).
func parseAzure(u *url.URL, segs []string, q url.Values, s string) (Link, error) {
	i := indexOf(segs, "_git")
	if i < 0 || i+1 >= len(segs) {
		return Link{}, errUnknown(s)
	}
	l := Link{Kind: "git", Repo: "https://" + u.Host + "/" + strings.Join(segs[:i+2], "/")}
	if p := q.Get("path"); p != "" {
		l.Path = cleanPath(p)
	}
	if v := q.Get("version"); len(v) > 2 {
		l.Ref = v[2:]
	}
	return l, nil
}

// splitWords splits a command line as a shell does: spaces part words,
// quotes keep them together.
func splitWords(s string) []string {
	var out []string
	var cur strings.Builder
	quote := byte(0)
	in := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			} else {
				cur.WriteByte(c)
			}
		case c == '"' || c == '\'':
			quote, in = c, true
		case c == ' ' || c == '\t' || c == '\n':
			if in {
				out = append(out, cur.String())
				cur.Reset()
				in = false
			}
		default:
			cur.WriteByte(c)
			in = true
		}
	}
	if in {
		out = append(out, cur.String())
	}
	return out
}

// parseCommand reads the source out of an install command pasted from a
// README (npx skills add, pi install, claude plugin install, /plugin
// marketplace add, dsh plugin add, pnpm add, git clone). Nothing is run.
func parseCommand(w []string, base, home string) (Link, bool, error) {
	cmd := strings.Join(w, " ")
	lw := make([]string, len(w))
	for i, x := range w {
		lw[i] = strings.ToLower(x)
	}
	var rest []string // the words after the command's own
	var picks []string
	ref := ""
	switch {
	case (lw[0] == "npx" || lw[0] == "bunx" || lw[0] == "pnpx") && len(w) > 2:
		i := 1
		for i < len(w) && strings.HasPrefix(w[i], "-") {
			i++
		}
		if i+1 < len(w) && strings.HasPrefix(lw[i], "skills") && (lw[i+1] == "add" || lw[i+1] == "install" || lw[i+1] == "i") {
			rest = w[i+2:]
		}
	case lw[0] == "pnpm" && len(w) > 2 && lw[1] == "dlx" && len(w) > 3 && strings.HasPrefix(lw[2], "skills") && lw[3] == "add":
		rest = w[4:]
	case lw[0] == "pi" && len(w) > 2 && (lw[1] == "install" || lw[1] == "add"):
		rest = w[2:]
	case lw[0] == "claude" && len(w) > 3 && lw[1] == "plugin" && (lw[2] == "install" || lw[2] == "i"):
		rest = w[3:]
	case lw[0] == "claude" && len(w) > 4 && lw[1] == "plugin" && lw[2] == "marketplace" && lw[3] == "add":
		rest = w[4:]
	case lw[0] == "/plugin" && len(w) > 2 && (lw[1] == "install" || lw[1] == "i"):
		rest = w[2:]
	case lw[0] == "/plugin" && len(w) > 3 && lw[1] == "marketplace" && lw[2] == "add":
		rest = w[3:]
	case lw[0] == "dsh" && len(w) > 2 && lw[1] == "plugin":
		i := 2
		for i < len(w) && strings.HasPrefix(w[i], "-") {
			if (lw[i] == "--profile" || lw[i] == "-p") && i+1 < len(w) {
				i++
			}
			i++
		}
		if i < len(w) && (lw[i] == "add" || lw[i] == "install" || lw[i] == "i") {
			rest = w[i+1:]
		}
	case lw[0] == "pnpm" && len(w) > 2 && (lw[1] == "add" || lw[1] == "install" || lw[1] == "i"):
		rest = w[2:]
	case lw[0] == "npm" && len(w) > 2 && (lw[1] == "install" || lw[1] == "i" || lw[1] == "add"):
		rest = w[2:]
	case lw[0] == "git" && len(w) > 2 && lw[1] == "clone":
		rest = w[2:]
	default:
		return Link{}, false, nil
	}
	if rest == nil {
		return Link{}, false, nil
	}
	src := ""
	for i := 0; i < len(rest); i++ {
		a := rest[i]
		la := strings.ToLower(a)
		val := func() string {
			if _, v, ok := strings.Cut(a, "="); ok {
				return v
			}
			if i+1 < len(rest) {
				i++
				return rest[i]
			}
			return ""
		}
		switch {
		case la == "--skill" || la == "-s" || strings.HasPrefix(la, "--skill="):
			for _, p := range strings.Split(val(), ",") {
				if p = strings.TrimSpace(p); p != "" {
					picks = append(picks, p)
				}
			}
		case la == "-b" || la == "--branch" || strings.HasPrefix(la, "--branch="):
			ref = val()
		case la == "--depth" || la == "-a" || la == "--agent" || la == "--profile" || la == "-p" || la == "--scope" || la == "--registry":
			if !strings.Contains(a, "=") {
				i++
			}
		case strings.HasPrefix(a, "-"):
		case src == "":
			src = a
		}
	}
	if src == "" {
		return Link{}, true, errUnknown(cmd)
	}
	src = cleanTyped(src)
	if lw[0] == "pnpm" || lw[0] == "npm" || lw[0] == "dsh" {
		// A bare package name (name@1.2.0) is npm's there, not a marketplace entry.
		name := src
		if i := strings.LastIndex(src, "@"); i > 0 {
			name = src[:i]
		}
		if _, there := localPath(src, base, home); !there && reNpmName.MatchString(name) {
			l, err := parseNpm(src, cmd)
			if err == nil {
				l.Command = cmd
			}
			return l, true, err
		}
	}
	l, err := parseOne(src, base, home)
	if err != nil {
		return Link{}, true, err
	}
	l.Command = cmd
	l.Pick = append(l.Pick, picks...)
	if ref != "" && l.Ref == "" {
		l.Ref = ref
	}
	return l, true, nil
}
