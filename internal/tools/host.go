package tools

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Host is a machine Kyro works on through the system's ssh client: in host
// mode read_file, write_file, edit, glob, grep_search and
// run_shell_command act there instead of on this machine. Kyro holds no
// password for it: ssh logs in with the user's own keys and agent.
type Host struct {
	Target string // user@host, or a name from ~/.ssh/config
	Dir    string // the folder the work is in there; the login folder until Connect
	Home   string // the home folder there, once connected
	// Scratch is a folder of Kyro's own there for throwaway files, given
	// to commands as $KYRO_TMP; "" when none could be made.
	Scratch string
	uid     string // the user's id there, for the backup folder
	sock    string // the shared connection's control socket ("" for none)
	stamp   string // names this session's backup folder
	count   atomic.Int64
}

// reHostTarget is what a target may hold: a name or address with an
// optional user, and an IPv6 address in brackets. A leading "-" would be
// read by ssh as an option, so it is refused.
var reHostTarget = regexp.MustCompile(`^([A-Za-z0-9._][A-Za-z0-9._-]*@)?([A-Za-z0-9._][A-Za-z0-9._%-]*|\[[0-9A-Fa-f:.%]+\])$`)

// ParseHost reads user@host[:/path]. tmpDir is Kyro's tmp folder, where
// the shared connection's control socket goes on systems that have one.
func ParseHost(spec, tmpDir string) (*Host, error) {
	spec = strings.TrimSpace(spec)
	target, dir := spec, ""
	if i := strings.Index(spec, "]"); strings.Contains(spec, "[") && i > 0 {
		target, dir = spec[:i+1], strings.TrimPrefix(spec[i+1:], ":")
	} else if t, d, ok := strings.Cut(spec, ":"); ok {
		target, dir = t, d
	}
	if target == "" || !reHostTarget.MatchString(target) {
		return nil, fmt.Errorf("%q is not a host: give user@host, optionally with :/path", spec)
	}
	if strings.ContainsAny(dir, "\n\r\x00") {
		return nil, fmt.Errorf("the folder in %q holds a line break", spec)
	}
	h := &Host{Target: target, Dir: dir, stamp: time.Now().Format("20060102-150405")}
	if runtime.GOOS != "windows" && tmpDir != "" {
		// One connection is shared by every call.
		h.sock = controlSocket(tmpDir, target)
	}
	return h, nil
}

// sockFits reports a control socket path ssh can use: while it makes the
// socket, ssh binds the path with 17 more bytes (a dot and 16 letters),
// and the whole must fit the 104 bytes macOS gives a socket's path (108
// on Linux) with its closing zero byte.
func sockFits(p string) bool { return len(p)+17 < 104 }

// controlSocket is where the shared connection's socket goes: in Kyro's
// tmp folder, or, when that path is too long for a socket, in a folder of
// the user's own in the system's temp folder; "" when neither fits, and
// then every call logs in on its own.
func controlSocket(tmpDir, target string) string {
	sum := sha256.Sum256([]byte(target))
	name := fmt.Sprintf("ssh-%x", sum[:5])
	if p := filepath.Join(tmpDir, name); sockFits(p) && os.MkdirAll(tmpDir, 0o700) == nil {
		return p
	}
	dir := filepath.Join(os.TempDir(), fmt.Sprintf("kyro-%d", os.Getuid()))
	p := filepath.Join(dir, name)
	if !sockFits(p) {
		return ""
	}
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return ""
	}
	if !ownPrivateDir(dir) {
		return "" // a folder someone else made, or others can enter
	}
	return p
}

// Label is the host and its folder as the screen shows them.
func (h *Host) Label() string {
	if h.Dir == "" {
		return h.Target
	}
	return h.Target + ":" + h.Dir
}

// Key is a path on the host as Kyro names it: host:path.
func (h *Host) Key(p string) string { return h.Target + ":" + p }

// Abs is a path argument as a path on the host: ~ is its home folder, and
// a relative path is under the folder the work is in.
func (h *Host) Abs(p string) string {
	p = strings.TrimSpace(p)
	switch {
	case p == "" || p == ".":
		return h.Dir
	case p == "~":
		return h.Home
	case strings.HasPrefix(p, "~/"):
		return path.Join(h.Home, p[2:])
	case strings.HasPrefix(p, "/"):
		return path.Clean(p)
	}
	return path.Join(h.Dir, p)
}

// rel is a path on the host relative to the folder the work is in, when
// it is inside it.
func (h *Host) rel(p string) string {
	if h.Dir != "" && h.Dir != "/" && strings.HasPrefix(p, h.Dir+"/") {
		return strings.TrimPrefix(p, h.Dir+"/")
	}
	if h.Dir == "/" && strings.HasPrefix(p, "/") && p != "/" {
		return strings.TrimPrefix(p, "/")
	}
	return p
}

// HostLink holds the host the tools work on, shared by the main agent and
// its subagents; nil, or one holding nil, is this machine.
type HostLink struct{ p atomic.Pointer[Host] }

// Get is the host the tools work on, nil for this machine.
func (l *HostLink) Get() *Host {
	if l == nil {
		return nil
	}
	return l.p.Load()
}

// Set makes the tools work on h (nil: this machine).
func (l *HostLink) Set(h *Host) { l.p.Store(h) }

var (
	hostsMu sync.Mutex
	opened  []*Host
)

// CloseHosts ends the shared connections Kyro opened, as it quits.
func CloseHosts() {
	hostsMu.Lock()
	list := opened
	opened = nil
	hostsMu.Unlock()
	for _, h := range list {
		h.Close()
	}
}

// Close removes the scratch folder Kyro made on the host and ends the
// host's shared connection, if it has one.
func (h *Host) Close() {
	if h == nil {
		return
	}
	h.dropScratch()
	if h.sock == "" {
		return
	}
	if _, err := os.Stat(h.sock); err != nil {
		return
	}
	prog, err := exec.LookPath("ssh")
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, prog, "-o", "ControlPath="+h.sock, "-O", "exit", "--", h.Target)
	setProcGroup(cmd)
	cmd.Run()
}

// Connect logs in once: it proves the host answers, learns its home
// folder and the full path of the folder the work is in, both with links
// followed, and makes a scratch folder there for $KYRO_TMP.
func (h *Host) Connect(ctx context.Context) error {
	script := "h=$(cd -P -- \"$HOME\" 2>/dev/null && pwd -P) || h=$HOME\nprintf '%s\\n' \"$h\"\n"
	if h.Dir != "" {
		d := h.Dir
		if d == "~" {
			d = "."
		}
		d = strings.TrimPrefix(d, "~/")
		script += "cd -- " + shQuote(d) + " 2>/dev/null || { echo 'no such folder' >&2; exit 3; }\n"
	}
	script += "pwd -P\nu=$(id -u)\nprintf '%s\\n' \"$u\"\n" +
		"s=$(mktemp -d " + shQuote(hostRoot()) + "/kyro-\"$u\"-XXXXXXXX 2>/dev/null) && s=$(cd -P -- \"$s\" && pwd -P) || s=\n" +
		"printf 's:%s\\n' \"$s\"\n"
	out, errOut, code, err := h.run(ctx, script, nil)
	if err != nil {
		return err
	}
	if code == 3 {
		return fmt.Errorf("%s has no folder %s", h.Target, h.Dir)
	}
	if code != 0 {
		return fmt.Errorf("%s: %s", h.Target, lastLine(errOut, "the login did not work"))
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) != 4 || !strings.HasPrefix(lines[3], "s:") {
		return fmt.Errorf("%s gave an answer Kyro cannot read; host mode needs a POSIX shell there", h.Target)
	}
	h.Home, h.Dir, h.uid = strings.TrimSpace(lines[0]), strings.TrimSpace(lines[1]), strings.TrimSpace(lines[2])
	h.Scratch = strings.TrimSpace(strings.TrimPrefix(lines[3], "s:"))
	hostsMu.Lock()
	opened = append(opened, h)
	hostsMu.Unlock()
	return nil
}

// scratchName is the name of a scratch folder Connect makes:
// kyro-<uid>-XXXXXXXX.
var scratchName = regexp.MustCompile(`^kyro-[0-9]+-[A-Za-z0-9]{8}$`)

// dropScratch removes the scratch folder Kyro made on the host when it
// connected. Only a folder of exactly that name, in the folder it was made
// in (or that folder behind a link, as /private/tmp is /tmp on a Mac), is
// ever removed; the backups stay.
func (h *Host) dropScratch() {
	s := h.Scratch
	if s == "" {
		return
	}
	dir, base := path.Dir(s), path.Base(s)
	if root := hostRoot(); !scratchName.MatchString(base) || dir != root && !strings.HasSuffix(dir, root) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, _, code, err := h.run(ctx, "rm -rf -- "+shQuote(s), nil); err == nil && code == 0 {
		h.Scratch = ""
	}
}

// hostBackupRoot, when set, is the folder on a host that holds the backup
// folders and the scratch folders; tests point it elsewhere. Unset, it is
// $KYRO_HOST_TMP, else /tmp (hostRoot).
var hostBackupRoot = ""

// hostRoot is the folder on the host for Kyro's backups and scratch
// folders: /tmp, or the folder KYRO_HOST_TMP names, for a host whose /tmp
// is small or mounted noexec.
func hostRoot() string {
	if hostBackupRoot != "" {
		return hostBackupRoot
	}
	if v := strings.TrimRight(os.Getenv("KYRO_HOST_TMP"), "/"); v != "" {
		return v
	}
	return "/tmp"
}

// BackupDir is the folder on the host where every write keeps the copy of
// the file it replaces, one for each user there.
func (h *Host) BackupDir() string {
	uid := h.uid
	if uid == "" {
		uid = "user"
	}
	return hostRoot() + "/kyro-backup-" + uid
}

// args is the ssh command line that runs remote there.
func (h *Host) args(remote string) []string {
	a := []string{"-T", "-o", "BatchMode=yes", "-o", "ConnectTimeout=15", "-o", "ServerAliveInterval=15"}
	if h.sock != "" {
		a = append(a, "-o", "ControlMaster=auto", "-o", "ControlPath="+h.sock, "-o", "ControlPersist=300")
	}
	return append(a, "--", h.Target, remote)
}

// run sends a POSIX shell script to the host on ssh's standard input, so
// nothing in it is quoted for the login shell, whichever it is; out also
// gets the output as it comes, when given. code is the script's exit code;
// err is set when ssh itself failed, as one plain line. The script first
// prints a line of its own on both outputs: what comes before it is the
// login's (a greeting a start-up file prints), never the script's, and a
// script that never printed it never ran, so its exit code is ssh's.
func (h *Host) run(ctx context.Context, script string, out io.Writer) (stdout, stderr []byte, code int, err error) {
	prog, lerr := exec.LookPath("ssh")
	if lerr != nil {
		return nil, nil, -1, errors.New("ssh is not installed here; host mode uses the system's ssh client")
	}
	mark := "KYRO-START-" + nonce()
	cmd := exec.CommandContext(ctx, prog, h.args("sh -s")...)
	cmd.Stdin = strings.NewReader("printf '%s\\n' " + mark + " >&2; printf '%s\\n' " + mark + "\n" + script)
	var o, e bytes.Buffer
	var sink io.Writer = &capped{w: &o, max: 64 << 20}
	if out != nil {
		sink = io.MultiWriter(sink, out)
	}
	so := &afterMark{mark: []byte(mark + "\n"), w: sink}
	se := &afterMark{mark: []byte(mark + "\n"), w: &capped{w: &e, max: 1 << 20}}
	cmd.Stdout, cmd.Stderr = so, se
	setProcGroup(cmd)
	rerr := cmd.Run()
	if rerr != nil {
		var ee *exec.ExitError
		if !errors.As(rerr, &ee) {
			if ctx.Err() != nil {
				return o.Bytes(), e.Bytes(), -1, nil
			}
			return nil, nil, -1, fmt.Errorf("cannot run ssh: %v", rerr)
		}
		code = ee.ExitCode()
	}
	if !se.seen && ctx.Err() == nil {
		msg := sshFailure(h.Target, string(se.held))
		if msg == "" {
			msg = "ssh: " + h.Target + ": " + lastLine(se.held, fmt.Sprintf("the login ended with code %d and ran nothing", code))
		}
		return nil, nil, code, errors.New(msg)
	}
	return o.Bytes(), e.Bytes(), code, nil
}

// nonce is 16 random hex digits, for a line no output holds by chance.
func nonce() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// afterMark passes on to w only what comes after the first mark; until
// then it holds what came (up to 1 MB) in held.
type afterMark struct {
	mark []byte
	w    io.Writer
	seen bool
	held []byte
}

func (a *afterMark) Write(p []byte) (int, error) {
	if a.seen {
		a.w.Write(p)
		return len(p), nil
	}
	from := max(0, len(a.held)-len(a.mark))
	a.held = append(a.held, p...)
	if i := bytes.Index(a.held[from:], a.mark); i >= 0 {
		a.seen = true
		rest := a.held[from+i+len(a.mark):]
		a.held = a.held[:from+i]
		if len(rest) > 0 {
			a.w.Write(rest)
		}
	} else if len(a.held) > 1<<20 {
		a.held = append(a.held[:0], a.held[len(a.held)-64<<10:]...)
	}
	return len(p), nil
}

// sshFailure is what ssh's own error says, in one plain line; "" when
// stderr holds none (a command that ended with code 255 itself).
func sshFailure(target, stderr string) string {
	low := strings.ToLower(stderr)
	switch {
	case strings.Contains(low, "connection refused"):
		return "ssh: " + target + " refused the connection; check that its ssh server runs and the port is right"
	case strings.Contains(low, "could not resolve hostname"), strings.Contains(low, "name or service not known"), strings.Contains(low, "nodename nor servname"):
		return "ssh: " + target + " is not a known host name; check the spelling or your ~/.ssh/config"
	case strings.Contains(low, "host key verification failed"), strings.Contains(low, "remote host identification has changed"):
		return "ssh: the host key of " + target + " is not known or has changed; connect once with ssh in a terminal to check it"
	case strings.Contains(low, "permission denied"), strings.Contains(low, "too many authentication failures"):
		return "ssh: " + target + " turned down the login; Kyro uses your ssh keys and agent and never a password, so add your key there (ssh-copy-id)"
	case strings.Contains(low, "timed out"):
		return "ssh: " + target + " did not answer in time"
	case strings.Contains(low, "no route to host"), strings.Contains(low, "network is unreachable"):
		return "ssh: " + target + " cannot be reached from this network"
	case strings.Contains(low, "connection closed"), strings.Contains(low, "connection reset"):
		return "ssh: " + target + " closed the connection"
	case strings.HasPrefix(strings.TrimSpace(low), "ssh:"):
		return "ssh: " + target + ": " + strings.TrimSpace(strings.TrimPrefix(lastLine([]byte(stderr), ""), "ssh:"))
	}
	return ""
}

// lastLine is the last line of out that is not empty, or def.
func lastLine(out []byte, def string) string {
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" {
			return l
		}
	}
	return def
}

// shQuote quotes s for a POSIX shell.
func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// hostReadMax is the most of a file a read on the host fetches.
const hostReadMax = 8 << 20

// remote file kinds fetch tells apart.
const (
	hostFile   = "file"
	hostDir    = "dir"
	hostNone   = "none"
	hostDenied = "denied"
)

// hostRealPath is a shell function that prints the path its argument
// really names on the host: every link followed, in its folders and at
// its end, as the kernel follows them when the file is opened or written.
// The parts of the path that do not exist yet are kept as written.
const hostRealPath = `rp() {
  p=$1; n=0
  while [ -L "$p" ] && [ $n -lt 40 ]; do
    t=$(readlink -- "$p") || break
    case $t in /*) p=$t ;; *) p=$(dirname -- "$p")/$t ;; esac
    n=$((n+1))
  done
  [ "$p" = / ] && { printf '/\n'; return; }
  d=$(dirname -- "$p"); rest=$(basename -- "$p")
  while [ ! -d "$d" ] && [ "$d" != / ] && [ "$d" != . ]; do
    rest=$(basename -- "$d")/$rest; d=$(dirname -- "$d")
  done
  d=$(cd -P -- "$d" 2>/dev/null && pwd -P) || { printf '%s\n' "$p"; return; }
  case $d in /) printf '/%s\n' "$rest" ;; *) printf '%s/%s\n' "$d" "$rest" ;; esac
}
`

// fetch reads a file on the host, at most hostReadMax bytes of it; kind
// says what is there, real the path it really is with every link followed,
// and full whether all of it came.
func (h *Host) fetch(ctx context.Context, p string) (kind, real string, data []byte, full bool, err error) {
	script := hostRealPath + "f=" + shQuote(p) + `
r=$(rp "$f")
if [ -d "$f" ]; then printf 'dir\n%s\n' "$r"; exit 0; fi
if [ ! -e "$f" ]; then printf 'none\n%s\n' "$r"; exit 0; fi
if [ ! -r "$f" ]; then printf 'denied\n%s\n' "$r"; exit 0; fi
printf 'file\n%s\n' "$r"
wc -c < "$f"
if command -v base64 >/dev/null 2>&1; then head -c ` + strconv.Itoa(hostReadMax) + ` < "$f" | base64; else head -c ` + strconv.Itoa(hostReadMax) + ` < "$f" | openssl base64; fi
`
	out, errOut, code, err := h.run(ctx, script, nil)
	if err != nil {
		return "", "", nil, false, err
	}
	if code != 0 {
		return "", "", nil, false, errors.New(lastLine(errOut, fmt.Sprintf("the read ended with code %d", code)))
	}
	unread := errors.New("the host gave an answer Kyro cannot read")
	lines := strings.SplitN(string(out), "\n", 4)
	if len(lines) < 3 {
		return "", "", nil, false, unread
	}
	kind, real = strings.TrimSpace(lines[0]), strings.TrimRight(lines[1], "\r")
	if real != "" {
		real = path.Clean(real)
	}
	switch kind {
	case hostDir, hostNone, hostDenied:
		return kind, real, nil, false, nil
	case hostFile:
	default:
		return "", "", nil, false, unread
	}
	if len(lines) < 4 {
		return "", "", nil, false, unread
	}
	size, serr := strconv.ParseInt(strings.TrimSpace(lines[2]), 10, 64)
	if serr != nil {
		return "", "", nil, false, unread
	}
	data, derr := base64.StdEncoding.DecodeString(strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == ' ' {
			return -1
		}
		return r
	}, lines[3]))
	if derr != nil {
		return "", "", nil, false, errors.New("the file's text came back damaged; is base64 installed there?")
	}
	return kind, real, data, int64(len(data)) >= size, nil
}

// ReadAll is a whole file on the host; a file that is not there gives
// fs.ErrNotExist.
func (h *Host) ReadAll(ctx context.Context, p string) ([]byte, error) {
	kind, _, data, full, err := h.fetch(ctx, p)
	switch {
	case err != nil:
		return nil, err
	case kind == hostNone:
		return nil, fs.ErrNotExist
	case kind == hostDir:
		return nil, errors.New("it is a folder")
	case kind == hostDenied:
		return nil, fs.ErrPermission
	case !full:
		return nil, fmt.Errorf("it is over %d MB", hostReadMax>>20)
	}
	return data, nil
}

// write puts data into p on the host. It sends the bytes as base64 on
// ssh's input, writes them to a file beside p and renames that over p, so
// p is never left half written; a link keeps being a link and is written
// through. A file that was there is first copied into the backup folder,
// whose copy it names.
func (h *Host) write(ctx context.Context, p string, data []byte) (backup string, err error) {
	n := h.count.Add(1)
	bk := path.Join(h.BackupDir(), h.stamp, p) + "." + strconv.FormatInt(n, 10)
	tag := fmt.Sprintf("KYRO_DATA_%d_%d", time.Now().UnixNano(), n)
	enc := base64.StdEncoding.EncodeToString(data)
	var b strings.Builder
	b.WriteString("f=" + shQuote(p) + "\nd=" + shQuote(path.Dir(p)) + "\nbr=" + shQuote(h.BackupDir()) + "\nbk=" + shQuote(bk) + "\n")
	b.WriteString(`b64d() { base64 -d < "$1" > "$2" 2>/dev/null || base64 -D < "$1" > "$2" 2>/dev/null || openssl base64 -d < "$1" > "$2"; }
mkdir -p -- "$d" || exit 21
if [ -e "$f" ] || [ -L "$f" ]; then
  (umask 077; mkdir -p -- "$br") || exit 22
  [ -O "$br" ] || { echo "the backup folder $br belongs to another user" >&2; exit 22; }
  (umask 077; mkdir -p -- "$(dirname -- "$bk")") || exit 22
  cp -p -- "$f" "$bk" || exit 22
  echo "backup $bk"
fi
t="$d/.kyro-write-` + strconv.FormatInt(n, 10) + `-$$.tmp"
(umask 077; cat > "$t.b64") <<'` + tag + "'\n")
	for len(enc) > 64 {
		b.WriteString(enc[:64] + "\n")
		enc = enc[64:]
	}
	if enc != "" {
		b.WriteString(enc + "\n")
	}
	b.WriteString(tag + "\n")
	b.WriteString(`[ -e "$t.b64" ] || exit 23
if [ -f "$f" ] && [ ! -L "$f" ]; then cp -p -- "$f" "$t" 2>/dev/null; fi
b64d "$t.b64" "$t" || { rm -f -- "$t" "$t.b64"; exit 23; }
rm -f -- "$t.b64"
if [ -L "$f" ]; then
  cat -- "$t" > "$f" || { rm -f -- "$t"; exit 24; }
  rm -f -- "$t"
else
  mv -f -- "$t" "$f" || { rm -f -- "$t"; exit 24; }
fi
`)
	out, errOut, code, err := h.run(ctx, b.String(), nil)
	if err != nil {
		return "", err
	}
	if code != 0 {
		why := lastLine(errOut, fmt.Sprintf("the write ended with code %d", code))
		if code == 22 {
			why = "no backup copy could be kept, so nothing was written: " + why
		}
		return "", errors.New(why)
	}
	for _, l := range strings.Split(string(out), "\n") {
		if r, ok := strings.CutPrefix(strings.TrimSpace(l), "backup "); ok {
			backup = r
		}
	}
	return backup, nil
}

// list is a folder's entries on the host: folders end with "/".
func (h *Host) list(ctx context.Context, p string) ([]string, error) {
	out, errOut, code, err := h.run(ctx, "ls -1Ap -- "+shQuote(p)+"\n", nil)
	if err != nil {
		return nil, err
	}
	if code != 0 {
		return nil, errors.New(lastLine(errOut, "it cannot be listed"))
	}
	var names []string
	for _, l := range strings.Split(string(out), "\n") {
		if l = strings.TrimRight(l, "\r"); l != "" {
			names = append(names, l)
		}
	}
	return names, nil
}

// hostFindMax is the most files a glob on the host looks through.
const hostFindMax = 50000

// find lists the files under base on the host, leaving out the folders
// search tools skip, each with its time of change where the host's find
// can give it (GNU find), else 0.
func (h *Host) find(ctx context.Context, base string) (paths []string, mods []float64, err error) {
	var prune []string
	for d, skip := range SkipDirs {
		if skip {
			prune = append(prune, "-name "+shQuote(d))
		}
	}
	expr := `\( ` + strings.Join(prune, " -o ") + ` \) -prune -o -type f`
	script := "cd -- " + shQuote(base) + " || exit 2\n" +
		"if find . -maxdepth 0 -printf '' >/dev/null 2>&1; then find . " + expr + " -printf '%T@\\t%p\\n' 2>/dev/null | head -n " + strconv.Itoa(hostFindMax) +
		"; else find . " + expr + " -print 2>/dev/null | head -n " + strconv.Itoa(hostFindMax) + "; fi\n"
	out, errOut, code, err := h.run(ctx, script, nil)
	if err != nil {
		return nil, nil, err
	}
	if code != 0 {
		return nil, nil, errors.New(lastLine(errOut, "it cannot be searched"))
	}
	for _, l := range strings.Split(string(out), "\n") {
		if l == "" {
			continue
		}
		var mod float64
		if t, p, ok := strings.Cut(l, "\t"); ok {
			if v, err := strconv.ParseFloat(t, 64); err == nil {
				mod, l = v, p
			}
		}
		paths = append(paths, path.Join(base, strings.TrimPrefix(l, "./")))
		mods = append(mods, mod)
	}
	return paths, mods, nil
}

// grep searches the host with ripgrep where it is installed, else with
// grep -rn: case-insensitive, each line as file:line:text, file paths
// relative to the folder the work is in when inside it.
func (h *Host) grep(ctx context.Context, pat, base, glob string, limit int) ([]string, error) {
	target := h.rel(base)
	if base == h.Dir {
		target = "."
	}
	rg := "rg -n -H -i --no-heading --color never --max-columns 400 --max-columns-preview"
	gr := "grep -rnHiIE --exclude-dir=.git --exclude-dir=node_modules"
	if glob != "" {
		rg += " -g " + shQuote(glob)
		gr += " --include=" + shQuote(glob)
	}
	tail := " -e " + shQuote(pat) + " -- " + shQuote(target) + " 2>/dev/null | head -n " + strconv.Itoa(limit)
	script := "cd -- " + shQuote(h.Dir) + " || exit 2\n" +
		"if command -v rg >/dev/null 2>&1; then " + rg + tail + "; else " + gr + tail + "; fi\n"
	out, errOut, code, err := h.run(ctx, script, nil)
	if err != nil {
		return nil, err
	}
	if code != 0 {
		return nil, errors.New(lastLine(errOut, "the search failed"))
	}
	var lines []string
	for _, l := range strings.Split(string(out), "\n") {
		if l = strings.TrimRight(l, "\r"); l != "" {
			lines = append(lines, strings.TrimPrefix(l, "./"))
		}
	}
	return lines, nil
}

// shell runs a command on the host in dir, with bash where it is there,
// else sh, no input and $KYRO_TMP set to the scratch folder there. It
// runs in a process group of its own (setsid, else perl), under the host's
// timeout (GNU) a little past limit as well, should the connection drop;
// when ctx ends first, the whole group is stopped there before shell
// returns, as a command here is.
func (h *Host) shell(ctx context.Context, dir, command string, limit time.Duration, out io.Writer) (stdout, stderr []byte, code int, err error) {
	tag := "KYRO-PID-" + nonce()
	secs := strconv.Itoa(int(limit/time.Second) + 5)
	script := "cd -- " + shQuote(dir) + " 2>/dev/null || { echo " + shQuote("directory "+dir+" does not exist") + " >&2; exit 1; }\n"
	if h.Scratch != "" {
		script += "KYRO_TMP=" + shQuote(h.Scratch) + "; export KYRO_TMP\n"
	}
	script += "c=" + shQuote(command) + "\n" +
		"if command -v bash >/dev/null 2>&1; then set -- bash -c \"$c\"; else set -- sh -c \"$c\"; fi\n" +
		"if timeout --version >/dev/null 2>&1; then set -- timeout -s KILL " + secs + " \"$@\"; fi\n" +
		"if command -v setsid >/dev/null 2>&1; then setsid \"$@\" </dev/null &\n" +
		"elif command -v perl >/dev/null 2>&1; then perl -e 'setpgrp(0,0); exec @ARGV or exit 127' \"$@\" </dev/null &\n" +
		"else \"$@\" </dev/null & fi\n" +
		"p=$!\nprintf '%s %s\\n' " + tag + " \"$p\" >&2\nwait \"$p\"\n"
	stdout, stderr, code, err = h.run(ctx, script, out)
	stderr, pid := cutPID(stderr, tag)
	if ctx.Err() != nil && pid != "" {
		h.stop(pid)
	}
	return stdout, stderr, code, err
}

// cutPID takes the line that names the command's process out of stderr.
func cutPID(stderr []byte, tag string) ([]byte, string) {
	i := bytes.Index(stderr, []byte(tag+" "))
	if i < 0 {
		return stderr, ""
	}
	end := bytes.IndexByte(stderr[i:], '\n')
	if end < 0 {
		end = len(stderr) - i
	} else {
		end++
	}
	pid := strings.TrimSpace(string(stderr[i+len(tag)+1 : i+end]))
	rest := append(append([]byte{}, stderr[:i]...), stderr[i+end:]...)
	if pid == "" || strings.Trim(pid, "0123456789") != "" {
		return rest, ""
	}
	return rest, pid
}

// stop ends the process group pid leads on the host, or, where it leads
// none, pid and the processes it started.
func (h *Host) stop(pid string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	h.run(ctx, "kill -9 -"+pid+" 2>/dev/null || { pkill -9 -P "+pid+" 2>/dev/null; kill -9 "+pid+" 2>/dev/null; }\n", nil)
}
