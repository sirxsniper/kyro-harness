package tools

import (
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/sirxsniper/kyro-harness/internal/bg"
	"github.com/sirxsniper/kyro-harness/internal/config"
)

// Ports on this computer. Each agent's servers get a free port of their
// own, given to every command as $KYRO_PORT, so the model never guesses
// one. The ports the user reserves (reserved_ports) are kept off: a
// command that names one on this computer is not run, and a process Kyro
// started that listens on one is ended. A server is not started on a port
// a program already listens on: Kyro's own job is named, and another
// program's is taken, as the stop check says.

// listener is a TCP port a process listens on (pid 0: not known).
type listener struct{ port, pid int }

var (
	portsMu    sync.Mutex
	portsGiven = map[int]bool{} // handed to an agent of this process
)

// portTable lists the ports listened on (listeners); a variable so tests
// can count how often it is asked.
var portTable = listeners

// FreePort picks a port for an agent's servers: from 8100 to 8999, from
// a random one, the first that nothing listens on, that binds on the
// loopback, that is not reserved and that no other agent of this process
// was given (once all were, they are given again). 0 when none is free.
func FreePort(reserved config.Ports) int {
	held := map[int]bool{}
	if listenersCheap {
		for _, l := range portTable(nil) {
			held[l.port] = true
		}
	}
	portsMu.Lock()
	defer portsMu.Unlock()
	for range 2 {
		start := rand.IntN(900)
		for i := range 900 {
			p := 8100 + (start+i)%900
			if held[p] || portsGiven[p] || reserved.Has(p) || !bindable(p) {
				continue
			}
			portsGiven[p] = true
			return p
		}
		clear(portsGiven)
	}
	return 0
}

// bindable reports whether a server could listen on port on the
// loopback, IPv6's too where this computer has it.
func bindable(port int) bool {
	for _, addr := range []string{"127.0.0.1", "::1"} {
		l, err := net.Listen("tcp", net.JoinHostPort(addr, strconv.Itoa(port)))
		if err != nil {
			if addr == "::1" && !hasIPv6() {
				continue
			}
			return false
		}
		l.Close()
	}
	return true
}

var hasIPv6 = sync.OnceValue(func() bool {
	l, err := net.Listen("tcp", "[::1]:0")
	if err != nil {
		return false
	}
	l.Close()
	return true
})

// portHint is what a refusal offers instead: the agent's own free port.
func (env *Env) portHint() string {
	if env.Port == 0 {
		return ""
	}
	return fmt.Sprintf(", such as $KYRO_PORT (%d)", env.Port)
}

// withPort is s with $KYRO_PORT and ${KYRO_PORT} put in, as the shell
// would: a browser address or a URL to wait for takes it too.
func withPort(env *Env, s string) string {
	if env.Port == 0 || !strings.Contains(s, "KYRO_PORT") {
		return s
	}
	p := strconv.Itoa(env.Port)
	return strings.NewReplacer("${KYRO_PORT}", p, "$KYRO_PORT", p).Replace(s)
}

// portUse is a port of this computer a command names: bind when it starts
// a server listening on it, else it reaches it.
type portUse struct {
	port int
	bind bool
}

var (
	reLocalPort = regexp.MustCompile(`(?i)(://)?(?:\blocalhost|\b127\.0\.0\.1|\b0\.0\.0\.0|\[::1?\])\s*:\s*(\d{1,5})\b`)
	reSegments  = regexp.MustCompile(`&&|\|\||[;&|\n]`)
)

// servers are programs that start a server, by how they are named in a
// command: in a segment that runs one, a port flag gives the port it
// listens on.
var servers = map[string]bool{
	"php": true, "php-cgi": true, "http.server": true, "http-server": true, "serve": true, "live-server": true,
	"vite": true, "next": true, "nuxt": true, "nuxi": true, "astro": true, "webpack": true, "webpack-dev-server": true,
	"uvicorn": true, "gunicorn": true, "hypercorn": true, "flask": true, "rails": true, "hugo": true, "jekyll": true,
	"ng": true, "parcel": true, "json-server": true,
}

// portFlags give a server's port, alone or as host:port.
var portFlags = map[string]bool{"-S": true, "--port": true, "-p": true, "-l": true, "--listen": true, "-b": true, "--bind": true}

// clients are programs that connect to the local ports they name.
var clients = map[string]bool{
	"curl": true, "wget": true, "nc": true, "ncat": true, "netcat": true, "telnet": true, "http": true, "https": true,
	"xh": true, "ab": true, "hey": true, "wrk": true, "websocat": true, "grpcurl": true,
	"iwr": true, "irm": true, "invoke-webrequest": true, "invoke-restmethod": true,
}

// textTools only read or write text: an address they name is not reached.
var textTools = map[string]bool{
	"grep": true, "rg": true, "sed": true, "awk": true, "echo": true, "printf": true, "cat": true, "head": true,
	"tail": true, "find": true, "ls": true, "git": true, "sort": true, "wc": true, "diff": true,
	"write-output": true, "select-string": true,
}

// progName is a command word as a program's name: no folder, no .exe, no
// @version (npx vite@5).
func progName(w string) string {
	name := strings.ToLower(strings.TrimSuffix(filepath.Base(strings.ReplaceAll(w, `\`, "/")), ".exe"))
	name, _, _ = strings.Cut(name, "@")
	return name
}

// lastPort is the port of "8080", "localhost:8080" or "[::1]:8080" (0 for
// none).
func lastPort(v string) int {
	p, err := strconv.Atoi(v[strings.LastIndexByte(v, ':')+1:])
	if err != nil {
		return 0
	}
	return p
}

// portsNamed are the ports of this computer a command names: those it
// reaches (a client's localhost:N, any http://localhost:N but in a tool
// that only reads text) and those a server it starts listens on (php -S,
// python -m http.server, manage.py runserver, a server's --port, PORT=).
// For a URL, every port it names is reached.
func portsNamed(text string, url bool) []portUse {
	var out []portUse
	add := func(p int, bind bool) {
		if p < 1 || p > 65535 {
			return
		}
		for i := range out {
			if out[i].port == p {
				out[i].bind = out[i].bind || bind
				return
			}
		}
		out = append(out, portUse{p, bind})
	}
	for _, seg := range reSegments.Split(text, -1) {
		words := strings.Fields(strings.NewReplacer(`"`, " ", `'`, " ").Replace(seg))
		server := slices.ContainsFunc(words, func(w string) bool { return servers[progName(w)] })
		client := slices.ContainsFunc(words, func(w string) bool { return clients[progName(w)] })
		lead, prog := true, ""
		for i, w := range words {
			next := ""
			if i+1 < len(words) {
				next = words[i+1]
			}
			flag, v, inline := strings.Cut(w, "=")
			if lead && !inline && w != "env" && w != "export" {
				lead, prog = false, progName(w)
			}
			switch {
			case lead && inline && flag == "PORT":
				add(lastPort(v), true)
			case w == "http.server":
				// python -m http.server [port]: the first number after it, else 8000.
				port := 8000
				for j := i + 1; j < len(words); j++ {
					if p, err := strconv.Atoi(words[j]); err == nil && !strings.HasPrefix(words[j-1], "-") {
						port = p
						break
					}
				}
				add(port, true)
			case w == "runserver" && next != "" && !strings.HasPrefix(next, "-"):
				add(lastPort(next), true)
			case server && strings.HasPrefix(w, "-S") && len(w) > 2:
				add(lastPort(w[2:]), true)
			case server && portFlags[flag]:
				if !inline {
					v = next
				}
				add(lastPort(v), true)
			}
		}
		for _, m := range reLocalPort.FindAllStringSubmatch(seg, -1) {
			if url || client || m[1] != "" && !textTools[prog] {
				p, _ := strconv.Atoi(m[2])
				add(p, false)
			}
		}
	}
	return out
}

// portRefusal says why a command is not run for the ports it names ("" when
// it is): a reserved port, in it or in a script file it runs, or a server
// started on a port a program Kyro did not start listens on. hint is for a
// run that fails: the port is one Kyro's own job holds.
func portRefusal(env *Env, command string) (refuse, hint string) {
	if msg := scriptRefusal(env, command); msg != "" {
		return msg, ""
	}
	return portsRefusal(env, portsNamed(command, false))
}

// reservedRefusal is portRefusal for the reserved ports alone, of checks
// agreed before (the project's, a workflow's): what else they do is theirs.
func reservedRefusal(env *Env, command string) string {
	if msg := scriptRefusal(env, command); msg != "" {
		return msg
	}
	for _, u := range portsNamed(command, false) {
		if env.Reserved.Has(u.port) {
			return reservedNote(env, u.port, "")
		}
	}
	return ""
}

// reservedNote is the refusal of a port that is reserved, which file names
// ("" for the command itself).
func reservedNote(env *Env, port int, file string) string {
	if file != "" {
		return fmt.Sprintf("Not run: %s names port %d, which is reserved in Kyro's settings (reserved_ports): change it to use another port%s.", file, port, env.portHint())
	}
	return fmt.Sprintf("Not run: port %d is reserved in Kyro's settings (reserved_ports): leave it alone and use another port%s.", port, env.portHint())
}

// checkScriptPorts is the refusal of a check script written to hold a
// reserved port ("" when it holds none): verify would never run it, and a
// check agreed with a plan is locked.
func checkScriptPorts(env *Env, p, content string) string {
	if len(env.Reserved) == 0 || !IsCheckFile(env.Root, p) {
		return ""
	}
	for _, u := range portsNamed(content, false) {
		if env.Reserved.Has(u.port) {
			return fmt.Sprintf("Not written: %s would name port %d, which is reserved in Kyro's settings (reserved_ports): use another port%s.", Rel(env.Root, p), u.port, env.portHint())
		}
	}
	return ""
}

// scriptRunners are programs that run the script file a command gives
// them.
var scriptRunners = map[string]bool{"sh": true, "bash": true, "dash": true, "zsh": true, "python": true, "python3": true, "py": true,
	"node": true, "deno": true, "bun": true, "php": true, "ruby": true, "perl": true, "pwsh": true, "powershell": true}

// scriptRefusal is the refusal of a command that runs a script file which
// names a reserved port ("" when none does): sh .kyro/checks/02-vote.sh,
// python "$KYRO_TMP/t.py", ./check.sh. Each file is read up to 64 KB.
func scriptRefusal(env *Env, command string) string {
	if len(env.Reserved) == 0 {
		return ""
	}
	for _, sc := range scriptsRun(env, command) {
		for _, u := range portsNamed(sc.text, false) {
			if env.Reserved.Has(u.port) {
				return reservedNote(env, u.port, sc.file)
			}
		}
	}
	return ""
}

// script is a script file a command runs, as it names it, with its text.
type script struct{ file, text string }

// scriptsRun are the script files a command runs that are there to read
// (sh .kyro/checks/02-vote.sh, python "$KYRO_TMP/t.py", ./check.sh), each
// read up to 64 KB.
func scriptsRun(env *Env, command string) []script {
	var out []script
	for _, part := range reCommandSplit.Split(command, -1) {
		words := strings.Fields(strings.NewReplacer(`"`, " ", `'`, " ").Replace(part))
		for len(words) > 0 && strings.Contains(words[0], "=") {
			words = words[1:] // NAME=value before the program
		}
		var file string
		switch {
		case len(words) == 0:
			continue
		case scriptRunners[progName(words[0])]:
			for _, w := range words[1:] {
				if !strings.HasPrefix(w, "-") {
					file = w
					break
				}
			}
		case strings.ContainsAny(words[0], `/\`):
			file = words[0] // a script run as a program
		}
		if file == "" {
			continue
		}
		file = strings.NewReplacer("${KYRO_TMP}", ScratchPath(env.TmpDir), "$KYRO_TMP", ScratchPath(env.TmpDir)).Replace(file)
		f, err := os.Open(Resolve(env.Root, file))
		if err != nil {
			continue
		}
		b, _ := io.ReadAll(io.LimitReader(f, 64<<10))
		f.Close()
		out = append(out, script{file, string(b)})
	}
	return out
}

// urlRefusal is portRefusal for an address the browser opens or a wait
// asks.
func urlRefusal(env *Env, url string) string {
	refuse, _ := portsRefusal(env, portsNamed(url, true))
	return refuse
}

// portsRefusal is portRefusal for the ports a text names. A port held by a
// process Kyro started is not refused, as the stop check leaves stopping it
// to the mode: the command may stop it first.
func portsRefusal(env *Env, uses []portUse) (refuse, hint string) {
	for _, u := range uses {
		if env.Reserved.Has(u.port) {
			return reservedNote(env, u.port, ""), ""
		}
	}
	if !slices.ContainsFunc(uses, func(u portUse) bool { return u.bind }) {
		return "", "" // only a server it starts can find its port taken
	}
	var held []int
	for _, l := range portTable(nil) {
		for _, u := range uses {
			if u.bind && u.port == l.port && !slices.Contains(held, l.port) {
				held = append(held, l.port)
			}
		}
	}
	if len(held) == 0 {
		return "", ""
	}
	jobs := env.bg().shellProcs()
	rs, err := bg.RunningProcs()
	if err != nil {
		return "", "" // what is Kyro's cannot be told: the command finds out
	}
	own := map[int]bool{}
	for _, r := range rs {
		own[r.PID] = r.Own
	}
	var pids []int
	for _, j := range jobs {
		for _, p := range j.procs {
			own[p.PID] = true
			pids = append(pids, p.PID)
		}
	}
	for pid, mine := range own {
		if mine {
			pids = append(pids, pid)
		}
	}
	for _, l := range portTable(pids) {
		if !slices.Contains(held, l.port) {
			continue
		}
		for _, j := range jobs {
			if l.pid != 0 && slices.ContainsFunc(j.procs, func(p bg.Running) bool { return p.PID == l.pid }) {
				hint = fmt.Sprintf("Port %d is held by %s (%s), which Kyro started: use it as it is, or stop it first with the jobs tool (action stop, id %d).\n", l.port, j.it.Name(), firstLine(j.it.Label, 60), j.it.ID)
			}
		}
		if l.pid == 0 || !own[l.pid] {
			return fmt.Sprintf("Not run: port %d is held by %s, which Kyro did not start: leave it running. A port it holds is taken: use another port%s.", l.port, holderName(l.pid), env.portHint()), ""
		}
	}
	return "", hint
}

// holderName names the process that listens on a port: "php.exe (PID
// 27024)", or "another program" where the system does not say.
func holderName(pid int) string {
	if pid == 0 {
		return "another program"
	}
	if img, err := bg.ImageOf(pid); err == nil && img != "" {
		if real, err := os.Readlink(img); err == nil { // Linux gives /proc/<pid>/exe
			img = real
		}
		return fmt.Sprintf("%s (PID %d)", filepath.Base(img), pid)
	}
	return fmt.Sprintf("a program (PID %d)", pid)
}

// portsOf are the ports each of procs listens on.
func portsOf(procs []bg.Running) map[int][]int {
	pids := make([]int, 0, len(procs))
	for _, p := range procs {
		pids = append(pids, p.PID)
	}
	out := map[int][]int{}
	for _, l := range portTable(pids) {
		if l.pid != 0 && slices.Contains(pids, l.pid) && !slices.Contains(out[l.pid], l.port) {
			out[l.pid] = append(out[l.pid], l.port)
		}
	}
	for _, ps := range out {
		slices.Sort(ps)
	}
	return out
}
