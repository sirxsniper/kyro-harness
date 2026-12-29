package permission

import (
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
)

// pathEnv resolves paths the way the shell and the file tools see them.
type pathEnv struct {
	root, realRoot       string
	home, realHome       string
	scratch, realScratch string // Kyro's own scratch folder ($KYRO_TMP), if known
	kyroHome             string // Kyro's own folder (~/.kyro), if known
	realKyroHome         string
	// appHomes are the other Kyro app's own folders (Kyro Desktop's for
	// Kyro Code, Kyro Code's for Kyro Desktop), as written and with links
	// followed: their settings, hooks, sign-ins and keys are guarded as
	// this app's own are, so one app's session never changes the other's
	// checks or reads its keys unasked.
	appHomes []string
	// homeShown names Kyro's own folder and the other app's in the skill
	// question, as given (see shownDir), by their form here.
	homeShown map[string]string
	// skills are the skill folders (see skillDirs), once skillsMade.
	skills     []skillDir
	skillsMade bool
	tmp        []string
	fold       bool // file names ignore case (macOS, Windows)
	win        bool // Windows: paths are compared in Kyro's one form (see winCanon)
	remote     bool // a host's paths, which are never looked up here
	ps         bool // the commands run in PowerShell (see Checker.PowerShell)
	// steps counts the lookups on disk realPath makes while a line is
	// judged (see classifier.spend), and reals keeps what it found.
	steps func(int)
	reals map[string]string
	// kyroRead is set when a path found secret is one of Kyro's own
	// sign-ins or keys, or a folder that holds them: the read it belongs to
	// is CatKyroSecret (secretCat, classifier.add).
	kyroRead bool
}

// hostOS is the system the commands run on; tests set it to judge commands
// the way another system runs them.
var hostOS = runtime.GOOS

// systemTemp lists the system's folders for throwaway files, which are
// scratch space. Tests set it to judge paths the way a machine whose temp
// folder holds none of the test's files does (see scratchFreeHome).
var systemTemp = func() []string {
	return []string{"/tmp", "/var/tmp", "/private/tmp", "/private/var/tmp", "/dev/shm", os.TempDir()}
}

func newPathEnv(root, home, scratch string) *pathEnv {
	e := &pathEnv{fold: hostOS == "darwin" || hostOS == "windows", win: hostOS == "windows"}
	root, home, scratch = e.canon(root), e.canon(home), e.canon(scratch)
	if root != "" {
		e.root = path.Clean(root)
		e.realRoot = e.realPath(e.root)
	}
	if home != "" {
		e.home = path.Clean(home)
		e.realHome = e.realPath(e.home)
	}
	seen := map[string]bool{}
	for _, t := range systemTemp() {
		t = e.canon(t)
		if t == "" || !path.IsAbs(t) {
			continue
		}
		for _, v := range []string{path.Clean(t), e.realPath(path.Clean(t))} {
			// Never treat the root of the file system or the home folder as
			// scratch space, whatever TMPDIR says.
			if v == "/" || v == e.home || v == e.realHome || seen[v] {
				continue
			}
			seen[v] = true
			e.tmp = append(e.tmp, v)
		}
	}
	// Kyro's scratch folder is scratch space too, and its own: nothing in it
	// is the user's. Never the root, the home folder or the project.
	if scratch != "" && path.IsAbs(scratch) {
		s := path.Clean(scratch)
		r := e.realPath(s)
		if s != "/" && s != e.home && r != e.realHome && !under(r, e.realRoot) && !under(e.realRoot, r) && !under(e.realHome, r) {
			e.scratch, e.realScratch = s, r
			e.tmp = append(e.tmp, s)
			if r != s {
				e.tmp = append(e.tmp, r)
			}
		}
	}
	return e
}

// setKyroHome records Kyro's own folder, written the way paths are compared
// here. Its tmp folder holds the scratch folders: when the project is the
// home folder, Kyro's own folder is inside the project, and the scratch
// folder in its tmp is still Kyro's, never the user's.
func (e *pathEnv) setKyroHome(kh, scratch string) {
	raw := kh
	if kh = e.canon(kh); kh == "" || !path.IsAbs(kh) {
		return
	}
	e.kyroHome = path.Clean(kh)
	e.realKyroHome = e.realPath(e.kyroHome)
	e.noteShown(raw, e.kyroHome, e.realKyroHome)
	s := path.Clean(e.canon(scratch))
	if e.scratch != "" || scratch == "" || !path.IsAbs(s) {
		return
	}
	r := e.realPath(s)
	if !e.inKyroTmp(s) || !e.inKyroTmp(r) || s == e.home || r == e.realHome {
		return
	}
	e.scratch, e.realScratch = s, r
	e.tmp = append(e.tmp, s)
	if r != s {
		e.tmp = append(e.tmp, r)
	}
}

// setAppHome records the other Kyro app's own folder (appHomes).
func (e *pathEnv) setAppHome(dir string) {
	raw := dir
	if dir = e.canon(dir); dir == "" || !path.IsAbs(dir) {
		return
	}
	dir = path.Clean(dir)
	for _, h := range []string{e.kyroHome, e.realKyroHome} {
		if h != "" && e.underFold(dir, h) && e.underFold(h, dir) {
			return // the same folder
		}
	}
	e.appHomes = append(e.appHomes, dir)
	r := e.realPath(dir)
	if r != dir {
		e.appHomes = append(e.appHomes, r)
	}
	e.noteShown(raw, dir, r)
}

// noteShown keeps how the skill question names a folder of Kyro's, given
// as raw, by its forms here.
func (e *pathEnv) noteShown(raw string, forms ...string) {
	if e.homeShown == nil {
		e.homeShown = map[string]string{}
	}
	for _, f := range forms {
		e.homeShown[f] = e.shownDir(raw)
	}
}

// inKyroTmp reports a path strictly inside the tmp folder of Kyro's own
// folder, where its scratch folders are.
func (e *pathEnv) inKyroTmp(p string) bool {
	for _, h := range []string{e.kyroHome, e.realKyroHome} {
		if h != "" && e.underFold(p, h+"/tmp") {
			return true
		}
	}
	return false
}

// inScratch reports whether abs is Kyro's scratch folder or inside it, once
// symlinks are followed.
func (e *pathEnv) inScratch(abs string) bool {
	return e.realScratch != "" && under(e.realPath(abs), e.realScratch)
}

// abs expands a leading ~ and makes p absolute against cwd. A path with ".."
// is resolved the way the kernel does it (symlinks first, then ".."), so
// "link/../x" lands next to the link's target; other paths are only cleaned.
func (e *pathEnv) abs(p, cwd string) string {
	p = e.driveRelative(e.canon(p), cwd)
	switch {
	case p == "~":
		p = e.home
	case strings.HasPrefix(p, "~/"):
		p = e.home + p[1:]
	}
	if p == "" {
		p = cwd
	}
	if !path.IsAbs(p) {
		p = cwd + "/" + p
	}
	for _, part := range strings.Split(p, "/") {
		if part == ".." {
			return e.realPath(p)
		}
	}
	return path.Clean(p)
}

// lexicalAbs is p made absolute against cwd the way the tools do it
// (tools.Resolve): ~ expanded, then cleaned without following links.
func (e *pathEnv) lexicalAbs(p, cwd string) string {
	return path.Clean(e.joined(p, cwd))
}

// joined is p with ~ expanded, joined to cwd when relative, and not
// cleaned: "link/.." is still there for the kernel to resolve.
func (e *pathEnv) joined(p, cwd string) string {
	p = e.driveRelative(e.canon(p), cwd)
	switch {
	case p == "~":
		p = e.home
	case strings.HasPrefix(p, "~/"):
		p = e.home + p[1:]
	}
	if p == "" {
		p = cwd
	}
	if !path.IsAbs(p) {
		p = cwd + "/" + p
	}
	return p
}

// driveRelative is p (in the form compared here) with a drive and no
// folder after it (D:.pi\skills\x) made absolute as Windows does: on
// cwd's drive from cwd, on another from that drive's top (its own
// current folder there is not known here).
func (e *pathEnv) driveRelative(p, cwd string) string {
	if !e.win || len(p) < 2 || p[1] != ':' || !isDriveLetter(p[0]) {
		return p
	}
	d := "/" + p[:1]
	if cwd == d || strings.HasPrefix(cwd, d+"/") {
		return cwd + "/" + p[2:]
	}
	return d + "/" + p[2:]
}

// maxLinks is the most links realPath follows for one path, as many as
// Go's own filepath.EvalSymlinks does; the kernel follows fewer.
const maxLinks = 255

// realPath resolves symlinks in every part of p that exists, keeping the
// rest as written. A dangling symlink is followed to where it points. Links
// are followed one by one, at most maxLinks of them, and none that names
// the process looking (see selfPath), which is Kyro and not the command
// (/dev/stdin stays /dev/stdin); one in /dev/shm, a folder like /tmp, is
// followed as any other. While a line is judged (see steps), each lookup
// counts as a step and a path that leads through more links stops the
// walk; otherwise it is kept as written, as no program can open it.
func (e *pathEnv) realPath(p string) string {
	if !path.IsAbs(p) || e.remote {
		return path.Clean(p)
	}
	if r, ok := e.reals[p]; ok {
		return r
	}
	step := func() {
		if e.steps != nil {
			e.steps(1)
		}
	}
	todo := strings.Split(p, "/")
	cur, links := "/", 0
	for len(todo) > 0 {
		part := todo[0]
		todo = todo[1:]
		switch part {
		case "", ".":
			continue
		case "..":
			cur = path.Dir(cur)
			continue
		}
		next := path.Join(cur, part)
		if selfPath(next) {
			cur = path.Join(append([]string{next}, todo...)...)
			break
		}
		step()
		fi, err := lstatPath(next)
		if err != nil {
			cur = path.Join(append([]string{next}, todo...)...)
			break
		}
		if e.win && strings.Contains(part, "~") {
			// A short name (CLAUDE~1 for .claude) is the folder's long one.
			step()
			if long := longName(next); long != "" {
				next = path.Join(cur, long)
			}
		}
		if fi.Mode()&os.ModeSymlink == 0 && !(e.win && fi.Mode()&os.ModeIrregular != 0) {
			// Not a link; on Windows a junction (mklink /J, New-Item
			// -ItemType Junction) is not one to Go, but it leads elsewhere
			// as a link does, and Readlink reads it.
			cur = next
			continue
		}
		step()
		target, err := readLink(next)
		if err != nil {
			cur = next
			continue
		}
		if links++; links > maxLinks {
			if e.steps != nil {
				panic(errTooDeep)
			}
			return path.Clean(p)
		}
		if path.IsAbs(target) {
			cur = "/"
		}
		todo = append(strings.Split(target, "/"), todo...)
	}
	cur = path.Clean(cur)
	if e.reals != nil {
		e.reals[p] = cur
	}
	return cur
}

// selfPath reports a path whose meaning depends on the process that opens
// it: standard input, output and error, the open files in /dev/fd, and
// anything in /proc (/proc/self, /proc/<pid>, /proc/mounts).
func selfPath(p string) bool {
	switch p {
	case "/dev/stdin", "/dev/stdout", "/dev/stderr":
		return true
	}
	return under(p, "/dev/fd") || under(p, "/proc")
}

// underFold is under, ignoring case where the file system does (macOS,
// Windows): used to find what must not be missed, never to grant.
func (e *pathEnv) underFold(p, dir string) bool {
	if e.fold {
		return under(strings.ToLower(p), strings.ToLower(dir))
	}
	return under(p, dir)
}

// inScratchReal and insideReal test a path whose links are already
// followed as far as a delete goes (see reached).
func (e *pathEnv) inScratchReal(p string) bool {
	return e.realScratch != "" && under(p, e.realScratch)
}

func (e *pathEnv) insideReal(p string) bool {
	return e.realRoot != "" && under(p, e.realRoot)
}

// reached is the real path a delete of m reaches: m itself with the folder
// it is in followed through links, or, with follow, m followed too.
func (e *pathEnv) reached(m string, follow bool) string {
	if follow {
		return e.realPath(m)
	}
	return path.Join(e.realPath(path.Dir(m)), path.Base(m))
}

// under reports whether p is dir or inside it.
func under(p, dir string) bool {
	if dir == "" || p == "" {
		return false
	}
	if p == dir || dir == "/" && strings.HasPrefix(p, "/") {
		return true
	}
	return strings.HasPrefix(p, strings.TrimSuffix(dir, "/")+"/")
}

// inside reports whether abs is inside the project once symlinks are
// followed.
func (e *pathEnv) inside(abs string) bool {
	if e.root == "" {
		return false
	}
	return under(e.realPath(abs), e.realRoot)
}

func (e *pathEnv) isTemp(abs string) bool {
	r := e.realPath(abs)
	for _, t := range e.tmp {
		if under(r, t) {
			return true
		}
	}
	return false
}

// devSink reports paths that swallow or show output without touching files.
func devSink(p string) bool {
	switch p {
	case "/dev/null", "/dev/stdout", "/dev/stderr", "/dev/stdin", "/dev/tty", "/dev/zero", "/dev/full":
		return true
	}
	return strings.HasPrefix(p, "/dev/fd/") || strings.HasPrefix(p, "/proc/self/fd/")
}

// netDev reports bash's /dev/tcp and /dev/udp pseudo files, which open a
// network connection.
func netDev(p string) bool {
	return strings.HasPrefix(p, "/dev/tcp/") || strings.HasPrefix(p, "/dev/udp/")
}

// blockDevice reports whole disks and partitions.
func blockDevice(p string) bool {
	if l := strings.ToLower(strings.ReplaceAll(p, `\`, "/")); strings.HasPrefix(l, "//./physicaldrive") || strings.HasPrefix(l, "//./harddisk") || strings.HasPrefix(l, "//?/volume") || strings.HasPrefix(l, "//./volume") {
		return true // Windows' raw disks and volumes
	}
	rest, ok := strings.CutPrefix(path.Clean(p), "/dev/")
	if !ok {
		return false
	}
	for _, pre := range []string{"sd", "hd", "vd", "xvd", "nvme", "disk", "rdisk", "mmcblk", "md", "dm-", "mapper/", "nbd", "zd"} {
		if strings.HasPrefix(rest, pre) {
			return true
		}
	}
	return false
}

// configFile reports a path in the project that changes what Kyro or git
// do from then on: Kyro's settings, commands, agents, skills and plugins
// under .kyro (but its plans and check scripts, which workflows write),
// the instruction files Kyro reads (KYRO.md, AGENTS.md, CLAUDE.md), and a
// repository's .git file or folder, its config and its hooks.
func (e *pathEnv) configFile(abs string) bool {
	for _, p := range []string{abs, e.realPath(abs)} {
		for _, root := range []string{e.root, e.realRoot} {
			if root == "" || !e.underFold(p, root) || len(p) <= len(root) {
				continue
			}
			if e.configRel(strings.Split(strings.TrimPrefix(p[len(root):], "/"), "/")) {
				return true
			}
		}
	}
	return false
}

// planFile reports a path that is a plan file, .kyro/plans/*.md in the
// project, the way the write tools tell one, or with dir the plans folder
// or a folder in it, which the write tools make for a plan; both as named
// and with its links followed: a plan name that is a symlink or a hard
// link to another file writes that file.
func (e *pathEnv) planFile(abs string, dir bool) bool {
	plan := func(p, root string) bool {
		if root == "" || p == root || !under(p, root) {
			return false
		}
		rel := strings.TrimPrefix(p[len(root):], "/")
		if dir {
			return under(rel, ".kyro/plans")
		}
		return strings.HasPrefix(rel, ".kyro/plans/") && strings.HasSuffix(strings.ToLower(rel), ".md")
	}
	rp := e.realPath(abs)
	if !(plan(abs, e.root) || plan(abs, e.realRoot)) || !plan(rp, e.realRoot) {
		return false
	}
	if e.remote {
		return false // Kyro's plans are on this machine
	}
	fi, err := statPath(rp)
	return err != nil || !fi.Mode().IsRegular() || linkCount(nativePath(rp), fi) <= 1
}

func (e *pathEnv) configRel(parts []string) bool {
	for i := range parts {
		parts[i] = strings.ToLower(parts[i]) // names Kyro and git look for, in any case
	}
	if len(parts) == 0 {
		return false
	}
	if parts[0] == ".kyro" && (len(parts) == 1 || kyroProjectName(parts[1])) {
		return true
	}
	// Anything else in .kyro is the project's own and is judged as any
	// project path: an instruction file or a repository's hooks there
	// change what Kyro or git do as they do in src/.
	switch parts[len(parts)-1] {
	case "kyro.md", "agents.md", "claude.md":
		return true
	}
	for i, p := range parts {
		if p != ".git" {
			continue
		}
		rest := parts[i+1:]
		if len(rest) == 0 {
			return true // the .git file or folder itself: which repository it is
		}
		for j, q := range rest {
			if q == "hooks" || q == "config" && j == len(rest)-1 {
				return true
			}
		}
	}
	return false
}

// outsideWrite reports whether writing abs touches something outside the
// project, other than scratch space and output sinks.
func (e *pathEnv) outsideWrite(abs string) bool {
	if devSink(abs) || e.inside(abs) || e.isTemp(abs) {
		return false
	}
	return true
}

func (e *pathEnv) rel(abs string) (string, bool) {
	if e.root == "" || !under(abs, e.root) {
		return "", false
	}
	r, err := filepath.Rel(e.root, abs)
	if err != nil {
		return "", false
	}
	return filepath.ToSlash(r), true
}

// ruleArgs lists the spellings of a path a file rule may match: as given,
// relative to the root, and absolute.
func (e *pathEnv) ruleArgs(raw, abs string) []string {
	out := []string{raw}
	if r, ok := e.rel(abs); ok {
		out = append(out, r)
	} else if e.root != "" {
		if r, err := filepath.Rel(e.root, abs); err == nil {
			out = append(out, filepath.ToSlash(r))
		}
	}
	return append(out, abs)
}

// Top-level folders whose loss breaks the machine.
var systemDirs = []string{
	"/usr", "/etc", "/bin", "/sbin", "/lib", "/lib32", "/lib64", "/libx32", "/boot",
	"/var", "/home", "/Users", "/System", "/Library", "/Applications", "/private",
	"/opt", "/root", "/dev", "/proc", "/sys", "/srv", "/snap", "/Volumes", "/cores",
}

func isSystemDir(p string) bool {
	for _, d := range systemDirs {
		if strings.EqualFold(p, d) {
			return true
		}
	}
	return false
}

// critical reports whether removing (or recursively re-owning) p would wreck
// the machine or, with home set, the user's home: /, a top-level system
// folder, the home folder, or a glob that reaches one of those or everything
// inside them.
func (e *pathEnv) critical(p string, home bool) bool {
	for _, c := range []string{path.Clean(p), e.realPath(path.Clean(p))} {
		if e.criticalLexical(c, home) {
			return true
		}
	}
	return false
}

func (e *pathEnv) criticalLexical(p string, home bool) bool {
	if p == "" {
		return false // a place nobody knows (see deleteReach), not the drive's root
	}
	if p == "/" || isSystemDir(p) {
		return true
	}
	homes := []string{}
	if home {
		homes = []string{e.home, e.realHome}
	}
	if e.win && winCritical(p, homes...) {
		return true
	}
	for _, h := range homes {
		if h != "" && h != "/" && strings.EqualFold(p, h) {
			return true
		}
	}
	if !hasGlob(p) {
		return false
	}
	cands := []string{"/", "/x", "/.x"}
	for _, d := range systemDirs {
		cands = append(cands, d, d+"/x", d+"/.x")
	}
	for _, h := range homes {
		if h != "" {
			cands = append(cands, h, h+"/x", h+"/.x", h+"/Documents")
		}
	}
	for _, c := range cands {
		if ok, _ := pathMatch(p, c); ok {
			return true
		}
	}
	return false
}

// pathMatch is path.Match: "/" separates, whatever the system.
func pathMatch(pattern, name string) (bool, error) { return path.Match(pattern, name) }

func hasGlob(s string) bool {
	return strings.ContainsAny(s, "*?[")
}

var envTemplates = map[string]bool{
	".env.example": true, ".env.sample": true, ".env.template": true, ".env.dist": true,
}

// Name fragments that make a glob worth testing against secret names.
var secretFragments = []string{".env", ".pem", ".key", ".p12", ".pfx", "id_", "netrc", "pgpass", "credentials", "vault", "hist", ".my.cnf"}
var secretSamples = []string{".env", ".env.local", ".env.production", "server.pem", "server.key", "cert.p12", "cert.pfx", "id_rsa", "id_ed25519", "id_ecdsa", "id_dsa",
	".netrc", "_netrc", ".pgpass", ".git-credentials", ".vault-token", ".my.cnf", ".bash_history", ".zsh_history", ".history", ".zhistory", ".histfile", ".lesshst"}

// Secret file names, wherever they live.
var secretNames = map[string]bool{
	".netrc": true, "_netrc": true, ".pgpass": true, ".git-credentials": true, ".vault-token": true, ".my.cnf": true,
	".history": true, ".zhistory": true, ".histfile": true, ".lesshst": true,
}

// secretBase reports file names that are secret wherever they live.
func secretBase(base string) bool {
	b := strings.ToLower(base)
	if hasGlob(b) {
		frag := false
		for _, f := range secretFragments {
			if strings.Contains(b, f) {
				frag = true
				break
			}
		}
		if !frag {
			return false
		}
		for _, s := range secretSamples {
			if ok, _ := pathMatch(b, s); ok {
				return true
			}
		}
		return false
	}
	if b == ".env" || strings.HasPrefix(b, ".env.") && !envTemplates[b] {
		return true
	}
	if secretNames[b] || strings.HasSuffix(b, "_history") {
		return true // shell, database and language prompt histories hold typed passwords
	}
	switch path.Ext(b) {
	case ".pem", ".key", ".p12", ".pfx":
		return true
	}
	for _, pre := range []string{"id_rsa", "id_ed25519", "id_ecdsa", "id_dsa"} {
		if strings.HasPrefix(b, pre) && !strings.HasSuffix(b, ".pub") {
			return true
		}
	}
	return false
}

var homeSecretFiles = []string{
	".aws/credentials", ".netrc", "_netrc", ".docker/config.json", ".kube/config",
	".config/gh/hosts.yml", ".git-credentials", ".npmrc", ".pypirc",
	".pgpass", ".vault-token", ".cargo/credentials.toml", ".cargo/credentials", ".my.cnf", ".s3cfg", ".boto",
	".config/gcloud/application_default_credentials.json", ".config/gcloud/credentials.db", ".config/gcloud/access_tokens.db",
	".config/rclone/rclone.conf", ".terraform.d/credentials.tfrc.json", ".config/hub", ".config/glab-cli/config.yml",
	".config/doctl/config.yaml", ".gem/credentials", ".composer/auth.json", ".config/composer/auth.json",
	".m2/settings.xml", ".m2/settings-security.xml", ".gradle/gradle.properties", ".config/git/credentials",
	".config/containers/auth.json", ".claude/.credentials.json", ".codex/auth.json", ".config/configstore/firebase-tools.json",
	".kyro/keys.json",
}

// Folders whose every file is secret.
var homeSecretTrees = []string{".gnupg", ".config/gcloud", ".azure", ".oci", ".password-store", ".local/share/keyrings", "Library/Keychains", ".config/op", ".kyro/signin"}

// Secret files a folder search can meet under home, beside homeSecretFiles.
var homeSecretSamples = []string{".ssh/id_rsa", ".ssh/id_ed25519", ".ssh/id_ecdsa", ".ssh/config", ".gnupg/private-keys-v1.d", ".kyro/credentials.json"}

// Folders that hold credentials: copying or searching the folder itself
// counts as reading them.
var homeSecretDirs = []string{".ssh", ".aws", ".kube", ".docker", ".config/gh", ".gnupg", ".kyro",
	".config/gcloud", ".azure", ".oci", ".password-store", ".local/share/keyrings", "Library/Keychains", ".config/op"}

// secretGlob reports whether a search filter (grep_search's glob, as
// ripgrep reads it: "*.pem", "id_*", "**/.env", ".aws/*") lets secret files
// through in the folder dir.
func (e *pathEnv) secretGlob(g, dir string) bool {
	if g == "" || strings.HasPrefix(g, "!") {
		return false
	}
	g = strings.TrimPrefix(g, "/")
	for strings.HasPrefix(g, "**/") {
		g = strings.TrimPrefix(g, "**/")
	}
	if secretBase(path.Base(g)) {
		return true
	}
	if !hasGlob(g) {
		return e.secret(e.abs(g, dir))
	}
	// A pattern with a folder in it: test it against the secret files that
	// live under dir.
	for _, h := range []string{e.home, e.realHome} {
		if h == "" {
			continue
		}
		for _, list := range [][]string{homeSecretFiles, homeSecretSamples} {
			for _, f := range list {
				p := h + "/" + f
				if !e.underFold(p, dir) || p == dir {
					continue
				}
				rel := strings.TrimPrefix(p[len(dir):], "/")
				ok, _ := pathMatch(g, rel)
				if !ok && e.fold {
					ok, _ = pathMatch(strings.ToLower(g), strings.ToLower(rel))
				}
				if ok {
					e.noteKyro(p)
					return true
				}
			}
		}
	}
	return false
}

// holdsSecret reports whether abs is a folder that holds one of the home
// folder's secret folders or files (the home folder, ~/.config, a folder
// above home...): searching or copying all of it reads them.
func (e *pathEnv) holdsSecret(abs string) bool {
	if abs == "" {
		return false
	}
	for _, p := range []string{abs, e.realPath(abs)} {
		if e.kyroFolderRead(p) { // Kyro's own folder, which holds its sign-ins and keys
			e.kyroRead = true
			return true
		}
		for _, h := range []string{e.home, e.realHome} {
			if h == "" {
				continue
			}
			for _, list := range [][]string{homeSecretDirs, homeSecretFiles} {
				for _, d := range list {
					if e.underFold(h+"/"+d, p) {
						return true
					}
				}
			}
		}
	}
	return false
}

// kyroSecretRoots are where Kyro keeps its sign-ins and keys: the signin
// folder and keys.json of its own folder, in the home folder and wherever
// KYRO_HOME puts it, as written and with links followed.
func (e *pathEnv) kyroSecretRoots() []string {
	var out []string
	for _, h := range []string{e.home, e.realHome} {
		if h != "" {
			out = append(out, h+"/.kyro/signin", h+"/.kyro/keys.json")
		}
	}
	for _, h := range append([]string{e.kyroHome, e.realKyroHome}, e.appHomes...) {
		if h != "" {
			out = append(out, h+"/signin", h+"/keys.json")
		}
	}
	return out
}

// kyroSecretPath reports one of Kyro's own sign-ins or keys: under its
// signin folder, or its keys.json.
func (e *pathEnv) kyroSecretPath(p string) bool {
	for _, k := range e.kyroSecretRoots() {
		if e.underFold(p, k) {
			return true
		}
	}
	return false
}

// kyroFolderRead reports a folder that holds Kyro's own sign-ins or keys:
// one with a signin folder or keys.json of Kyro's under it, such as Kyro's
// own folder (~/.kyro, or wherever KYRO_HOME puts it), the home folder or
// the root of the file system. Searching or copying all of it reads them.
func (e *pathEnv) kyroFolderRead(p string) bool {
	for _, k := range e.kyroSecretRoots() {
		if e.underFold(k, p) {
			return true
		}
	}
	return false
}

// kyroSecretGlob reports a wildcard path that can match one of Kyro's own
// sign-ins or keys: its keys.json, its signin folder or anything under it.
// It is matched segment by segment, ignoring case where file names do; a
// pattern whose leading segments match the signin folder and that goes on
// past it matches what is in it.
func (e *pathEnv) kyroSecretGlob(p string) bool {
	if !hasGlob(p) {
		return false
	}
	match := func(pat, name string) bool {
		ok, _ := pathMatch(pat, name)
		if !ok && e.fold {
			ok, _ = pathMatch(strings.ToLower(pat), strings.ToLower(name))
		}
		return ok
	}
	ps := strings.Split(p, "/")
	for _, k := range e.kyroSecretRoots() {
		ks := strings.Split(k, "/")
		if len(ps) < len(ks) || len(ps) > len(ks) && path.Base(k) != "signin" {
			continue
		}
		hit := true
		for i := range ks {
			if !match(ps[i], ks[i]) {
				hit = false
				break
			}
		}
		if hit {
			return true
		}
	}
	return false
}

// noteKyro marks the read under way as one of Kyro's own sign-ins or keys
// when one of paths, found secret, is one, or Kyro's own folder holding
// them.
func (e *pathEnv) noteKyro(paths ...string) {
	for _, p := range paths {
		if e.kyroSecretPath(p) || e.kyroFolderRead(p) {
			e.kyroRead = true
			return
		}
	}
}

// secret reports whether abs (as written or with symlinks followed) is a
// secret file or a folder of them.
func (e *pathEnv) secret(abs string) bool {
	if abs == "" {
		return false
	}
	if e.secretPath(abs) {
		e.noteKyro(abs)
		return true
	}
	if r := e.realPath(abs); r != abs && e.secretPath(r) {
		e.noteKyro(abs, r)
		return true
	}
	return false
}

func (e *pathEnv) secretPath(p string) bool {
	base := path.Base(p)
	if secretBase(base) {
		return true
	}
	lb := strings.ToLower(base)
	same := func(a, b string) bool { return a == b || e.fold && strings.EqualFold(a, b) }
	for _, h := range []string{e.home, e.realHome} {
		if h == "" {
			continue
		}
		ssh := h + "/.ssh"
		if e.underFold(p, ssh) && !same(p, ssh) {
			return !strings.HasSuffix(lb, ".pub") && !strings.HasPrefix(lb, "known_hosts")
		}
		for _, f := range homeSecretFiles {
			if same(p, h+"/"+f) {
				return true
			}
		}
		for _, d := range homeSecretDirs {
			if same(p, h+"/"+d) {
				return true
			}
		}
		for _, d := range homeSecretTrees {
			if e.underFold(p, h+"/"+d) {
				return true
			}
		}
		if e.underFold(p, h+"/.kyro") && strings.Contains(lb, "credentials") {
			return true
		}
	}
	// Kyro's own folder wherever KYRO_HOME puts it: its sign-ins and the
	// keys file when there is no system key store.
	for _, h := range append([]string{e.kyroHome, e.realKyroHome}, e.appHomes...) {
		if h != "" && (e.underFold(p, h+"/signin") || same(p, h+"/keys.json")) {
			return true
		}
	}
	if p == "/etc/shadow" || p == "/etc/gshadow" || p == "/etc/master.passwd" {
		return true
	}
	if ok, _ := pathMatch("/proc/*/environ", p); ok {
		return true
	}
	return false
}

// rawSecretHint reports a word that cannot be expanded but whose text
// names a secret file: cat $(echo ~/.ssh/id_rsa), "$(echo ~/.aws)/credentials".
func rawSecretHint(raw string) bool {
	l := strings.ToLower(raw)
	for _, f := range []string{"/.ssh", ".ssh/", "id_rsa", "id_ed25519", "id_ecdsa", "id_dsa", ".aws", ".env", ".netrc", ".pgpass",
		"credentials", ".git-credentials", ".npmrc", ".pypirc", ".kube", ".docker/config", ".vault-token", "_history",
		".gnupg", "gcloud", ".pem", ".p12", ".pfx", "/etc/shadow", "/environ", ".password-store", ".my.cnf"} {
		if strings.Contains(l, f) {
			return true
		}
	}
	return false
}

// kyroProjectNames are what Kyro reads from a project's .kyro folder (as
// the system writes the names: lowercase on Windows and macOS): its
// settings (permission rules, hooks, MCP servers), its instructions, the
// skills, plugins, commands, agents and guides it loads, the tests /bench
// runs, and the files the console sends (uploads). A change to one of them
// changes what Kyro does later. Anything else there is the project's own:
// a model's scratch scripts and pictures were asked about every time and
// could never be deleted (kd-014: 8 questions in Bypass for mkdir -p .kyro
// and dbg*.mjs, then rm of them refused for good). The plans and check
// scripts workflows write are not in it. TestEveryKyroNameIsJudged keeps
// it whole: a name the engine reads that is in neither list fails it.
var kyroProjectNames = map[string]bool{
	"settings.json": true, "settings.local.json": true, "kyro.md": true,
	"skills": true, "plugins": true, "commands": true, "agents": true, "guides": true,
	"bench": true, "uploads": true,
}

// kyroProjectName reports a name in a project's .kyro folder that is Kyro's
// (any case: a system that ignores it reads .KYRO/Settings.json too).
func kyroProjectName(name string) bool { return kyroProjectNames[strings.ToLower(name)] }

// kyroFile reports one of Kyro's own files, which the user is asked about
// every time before a change: the project's KYRO.md and what Kyro reads
// from its .kyro folder (kyroProjectNames), and what is under Kyro's own
// folder (but the scratch folders in it, and the folders /bench runs its
// tests in, each a project of its own). The .kyro folder itself is: what
// is cloned, unpacked or copied as it is unknown (but mkdir of it, see
// writeCat).
func (e *pathEnv) kyroFile(abs string) bool {
	for _, p := range []string{abs, e.realPath(abs)} {
		if e.inKyroTmp(p) {
			continue // the scratch folders, also when the project holds Kyro's own folder
		}
		for _, root := range []string{e.root, e.realRoot} {
			if root == "" || !e.underFold(p, root) || len(p) <= len(root) {
				continue
			}
			parts := strings.Split(strings.TrimPrefix(p[len(root):], "/"), "/")
			for i := range parts {
				parts[i] = strings.ToLower(parts[i])
			}
			if len(parts) == 1 && parts[0] == "kyro.md" {
				return true
			}
			if parts[0] == ".kyro" && (len(parts) == 1 || kyroProjectName(parts[1])) {
				return true
			}
		}
		if e.inBenchRun(p) {
			continue
		}
		for _, h := range []string{e.kyroHome, e.realKyroHome} {
			if h != "" && e.underFold(p, h) {
				return true
			}
		}
	}
	// The other Kyro app's folder, its scratch and bench folders included:
	// none of it is this session's.
	for _, p := range []string{abs, e.realPath(abs)} {
		for _, h := range e.appHomes {
			if e.underFold(p, h) {
				return true
			}
		}
	}
	return false
}

// projectKyroDir reports the project's .kyro folder itself, as written
// and where it leads.
func (e *pathEnv) projectKyroDir(abs string) bool {
	eq := func(a, b string) bool { return a == b || e.fold && strings.EqualFold(a, b) }
	rp := e.realPath(abs)
	for _, root := range []string{e.root, e.realRoot} {
		if root != "" && (eq(path.Clean(abs), root+"/.kyro") || eq(rp, root+"/.kyro")) {
			return true
		}
	}
	return false
}

// inBenchRun reports a path inside one of the folders /bench runs its
// tests in (bench/runs/<run> in Kyro's own folder), the folder itself
// included: the run's project, not Kyro's.
func (e *pathEnv) inBenchRun(p string) bool {
	for _, h := range []string{e.kyroHome, e.realKyroHome} {
		runs := h + "/bench/runs"
		if h != "" && e.underFold(p, runs) && !e.underFold(runs, p) {
			return true
		}
	}
	return false
}

// kyroDeleteHit reports a delete that takes one of Kyro's own files with
// it: the file itself, or a folder holding one (the project folder holds
// its KYRO.md; Kyro's own folder holds its settings).
func (e *pathEnv) kyroDeleteHit(abs string) bool {
	if e.kyroFile(abs) && !e.projectKyroDir(abs) {
		return true // the project's .kyro folder is judged by what it holds, below
	}
	held := []string{}
	for _, root := range []string{e.root, e.realRoot} {
		if root != "" {
			held = append(held, path.Join(root, "KYRO.md"))
			for _, name := range []string{"settings.json", "settings.local.json", "KYRO.md", "skills", "plugins", "commands", "agents", "guides", "bench", "uploads"} {
				held = append(held, path.Join(root, ".kyro", name))
			}
		}
	}
	for _, h := range []string{e.kyroHome, e.realKyroHome} {
		if h != "" {
			held = append(held, path.Join(h, "KYRO.md"), path.Join(h, "settings.json"))
		}
	}
	for _, p := range []string{abs, e.realPath(abs)} {
		for _, f := range held {
			if _, err := statPath(f); err != nil || e.remote {
				continue // Kyro's own files are on this machine
			}
			if e.underFold(f, p) {
				return true
			}
		}
	}
	return false
}
