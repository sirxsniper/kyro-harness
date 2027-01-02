package tools

import (
	"bytes"
	"debug/pe"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/bg"
)

// procGroup holds every process one command Kyro runs starts, the
// programs those start too, whichever of them ends first: a job object on
// Windows, else the command's process group (see startGroup). What the
// command leaves running when it ends, a server started with & or nohup,
// is found there, and Kyro ends it as its own: the group holds nothing
// Kyro did not start.
type procGroup struct {
	pid     int    // the command's own process
	created string // its creation time: the group's processes began no earlier
	sys     groupSys
	// taken is set for a job an earlier Kyro Code left running (left.go):
	// the group is its while one of the processes it knew runs in it.
	taken *leftMembers
}

// consoleHost is the program Windows runs beside a console program, which
// ends by itself once nothing uses its console.
const consoleHost = "conhost.exe"

// left are the group's processes that still run, the console's host aside.
func (g *procGroup) left() []bg.Running {
	if g == nil {
		return nil
	}
	var out []bg.Running
	for _, p := range g.procs() {
		if !strings.EqualFold(p.Name, consoleHost) {
			out = append(out, p)
		}
	}
	return out
}

// waitGone waits until no process of the group runs.
func (g *procGroup) waitGone() {
	for !g.empty() {
		time.Sleep(250 * time.Millisecond)
	}
}

// shellNames are the shells a command line runs in. One left beside the
// programs it started (Git Bash keeps one for each program started with &)
// is not named: it says nothing the program does not.
var shellNames = map[string]bool{"bash": true, "sh": true, "dash": true, "zsh": true, "cmd": true, "powershell": true, "pwsh": true}

// named are processes as they are named to the model and the user: those
// that listen first, and a shell only when nothing else runs.
func named(procs []bg.Running, ports map[int][]int) []bg.Running {
	isShell := func(p bg.Running) bool { return shellNames[progName(p.Name)] }
	ps := slices.Clone(procs)
	if slices.ContainsFunc(ps, func(p bg.Running) bool { return !isShell(p) }) {
		ps = slices.DeleteFunc(ps, isShell)
	}
	slices.SortStableFunc(ps, func(a, b bg.Running) int { return len(ports[b.PID]) - len(ports[a.PID]) })
	return ps
}

// procNames names processes with their ports: "php.exe (PID 27024, port
// 8080)". At most three, then how many more.
func procNames(procs []bg.Running, ports map[int][]int) string {
	ps := named(procs, ports)
	var parts []string
	for i, p := range ps {
		if i == 3 {
			parts = append(parts, fmt.Sprintf("%d more", len(ps)-3))
			break
		}
		name := p.Name
		if name == "" {
			name = "a program"
		}
		s := fmt.Sprintf("%s (PID %d", name, p.PID)
		if len(ports[p.PID]) > 0 {
			s += ", " + portWords(ports[p.PID])
		}
		parts = append(parts, s+")")
	}
	return strings.Join(parts, ", ")
}

// portWords is "port 8080" or "ports 8080 and 8081".
func portWords(ports []int) string {
	ws := make([]string, len(ports))
	for i, p := range ports {
		ws[i] = strconv.Itoa(p)
	}
	if len(ws) == 1 {
		return "port " + ws[0]
	}
	return "ports " + strings.Join(ws[:len(ws)-1], ", ") + " and " + ws[len(ws)-1]
}

// allPorts are the ports of every process, in order, each once.
func allPorts(ports map[int][]int) []int {
	var out []int
	for _, ps := range ports {
		for _, p := range ps {
			if !slices.Contains(out, p) {
				out = append(out, p)
			}
		}
	}
	slices.Sort(out)
	return out
}

// reservedOf is the first of ports that is reserved (0 for none).
func (env *Env) reservedOf(ports []int) int {
	for _, p := range ports {
		if env.Reserved.Has(p) {
			return p
		}
	}
	return 0
}

// adoptLeft takes what a command left running when it ended (a server
// started with & or nohup) into the session's background work: a job like
// one started with is_background, listed, stopped with jobs stop, and
// stopped when its agent or Kyro ends. It says so for the command's result
// ("" when nothing was left). What listens on a reserved port is ended
// instead, and a program opened for the user is let go (forTheUser).
func adoptLeft(env *Env, g *procGroup, command string) string {
	left := g.left()
	if len(left) == 0 {
		g.release()
		return ""
	}
	ports := portsOf(left)
	if p := env.reservedOf(allPorts(ports)); p != 0 {
		names := procNames(left, ports)
		g.kill()
		g.release()
		return fmt.Sprintf("Kyro ended what the command left running, %s: port %d is reserved in Kyro's settings (reserved_ports). Use another port%s.\n", names, p, env.portHint())
	}
	if forTheUser(left, ports, command) {
		g.release()
		return ""
	}
	it := env.bg().adopt(env, g, command, left, ports)
	end := "Kyro stops it when it exits"
	if env.Sub != "" {
		end = "Kyro stops it when you end"
	}
	start := "a program that runs on"
	if len(ports) > 0 {
		start = "a server"
	}
	return fmt.Sprintf("Left running when the command ended: %s. It is background job %d now: the jobs tool (action stop, id %d) ends it, and %s. Start %s with is_background, not &.\n", it.Procs, it.ID, it.ID, end, start)
}

// openers are programs that open a file or an address in the user's own
// program for it (a browser, an editor) and return.
var openers = map[string]bool{"xdg-open": true, "gio": true, "gnome-open": true, "kde-open": true, "wslview": true,
	"sensible-browser": true, "x-www-browser": true, "open": true, "code": true}

// forTheUser reports whether what a command left running is a program it
// opened for the user (start index.html, Start-Process, code ., xdg-open):
// a browser, an editor or a file's own program, which listens on no port.
// On Windows each is a windowed program, a shell Git Bash keeps beside it
// aside; elsewhere the command ran an opener. It is the user's from then
// on: no job, never stopped, and its end is no news.
func forTheUser(left []bg.Running, ports map[int][]int, command string) bool {
	if len(allPorts(ports)) > 0 {
		return false
	}
	if hostOS != "windows" {
		for _, part := range reCommandSplit.Split(command, -1) {
			if openers[programName(firstWord(part))] {
				return true
			}
		}
		return false
	}
	gui := map[string]bool{} // by program file, each read once
	for _, p := range left {
		if shellNames[progName(p.Name)] {
			continue
		}
		is, ok := gui[p.Image]
		if !ok {
			is = guiProgram(p.Image)
			gui[p.Image] = is
		}
		if !is {
			return false
		}
	}
	return len(gui) > 0
}

// guiProgram reports whether a program's file is a windowed Windows
// program: its PE header names the Windows GUI subsystem. A variable so
// tests can name one.
var guiProgram = func(image string) bool {
	f, err := pe.Open(image)
	if err != nil {
		return false
	}
	defer f.Close()
	switch h := f.OptionalHeader.(type) {
	case *pe.OptionalHeader32:
		return h.Subsystem == pe.IMAGE_SUBSYSTEM_WINDOWS_GUI
	case *pe.OptionalHeader64:
		return h.Subsystem == pe.IMAGE_SUBSYSTEM_WINDOWS_GUI
	}
	return false
}

// runCheck runs a check's command and ends what it left running: a check
// cleans up after itself, and a server it started is not a job. buf, its
// output, says what was ended.
func runCheck(cmd *exec.Cmd, buf *bytes.Buffer) error {
	g, err := startGroup(cmd)
	if err != nil {
		return err
	}
	if err = cmd.Wait(); errors.Is(err, exec.ErrWaitDelay) {
		err = nil // a program it left running held its output open
	}
	if left := g.left(); len(left) > 0 {
		fmt.Fprintf(buf, "\n[Kyro ended what the check left running: %s]\n", procNames(left, nil))
		g.kill()
	}
	g.release()
	return err
}
