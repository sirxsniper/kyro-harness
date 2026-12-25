package tools

import (
	"path/filepath"
	"slices"
	"strings"
)

// verifyRunsNote is told once, after a request the model sent a local
// server by hand while its work is unproven: verify runs such a request
// itself and keeps it as proof, so running it here first is a step spent
// twice. "" when it is not told.
func verifyRunsNote(env *Env, command string, code int) string {
	if code != 0 || readOnlyRole(env) || !localRequest(env, command) || !env.State.Unverified() || !env.State.tellVerifyRuns() {
		return ""
	}
	return "[Kyro] verify runs checks itself and keeps them as proof: give it a request like this as a check directly, rather than running it here first.\n"
}

// tellVerifyRuns reports whether verifyRunsNote is still to be told, and
// marks it told.
func (s *State) tellVerifyRuns() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	told := s.toldVerifyRuns
	s.toldVerifyRuns = true
	return !told
}

// localRequest reports whether a command sends a request to a server on
// this computer: a client (curl, wget, Invoke-WebRequest...) given a local
// address with its port.
func localRequest(env *Env, command string) bool {
	for _, seg := range reSegments.Split(withPort(env, command), -1) {
		if clients[progName(firstWord(seg))] && reLocalPort.MatchString(seg) {
			return true
		}
	}
	return false
}

// savingServers are servers that run the project's code as they serve,
// which may save what a request sends into the project's files: not those
// that only serve files.
var savingServers = map[string]bool{"php": true, "php-cgi": true, "flask": true, "uvicorn": true, "gunicorn": true,
	"hypercorn": true, "rails": true, "json-server": true}

// servedFromProject is the note for a reviewer's or critic's command that
// starts a server running the project in place ("" for one that does
// not): what the server saves (a vote, a message) lands in the project,
// which they never change, so they serve a copy under $KYRO_TMP.
func servedFromProject(env *Env, dir, command string) string {
	if !readOnlyRole(env) || !inProject(env.Root, dir) {
		return ""
	}
	for _, seg := range reSegments.Split(command, -1) {
		words := strings.Fields(strings.NewReplacer(`"`, " ", `'`, " ").Replace(seg))
		i := slices.IndexFunc(words, func(w string) bool { return !strings.Contains(w, "=") })
		if i < 0 {
			continue
		}
		switch prog := progName(words[i]); {
		case prog == "cd" || prog == "pushd" || prog == "set-location":
			return "" // it serves from where it went
		case prog == "php" && !slices.Contains(words, "-S") && !slices.ContainsFunc(words, func(w string) bool { return strings.HasPrefix(w, "-S") }):
		case prog == "python" || prog == "python3" || prog == "py":
			if !slices.Contains(words, "runserver") && !slices.Contains(words, "flask") && !slices.Contains(words, "uvicorn") {
				continue
			}
			return copyNote(env)
		case savingServers[prog]:
			if t := slices.Index(words, "-t"); prog == "php" && t >= 0 && t+1 < len(words) {
				root := words[t+1]
				if strings.Contains(root, "$") || !inProject(env.Root, Resolve(dir, root)) {
					continue
				}
			}
			return copyNote(env)
		}
	}
	return ""
}

// inProject reports whether dir is the project's folder or one in it.
func inProject(root, dir string) bool {
	rel, err := filepath.Rel(root, dir)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// copyNote tells a reviewer or critic to serve a copy of the project.
func copyNote(env *Env) string {
	return "[Kyro] This server runs the project in place: what it saves (a vote, a message, a note) lands in the project's files, which a " + env.Sub +
		" never changes. To try saving, serve a copy instead: copy the files to \"$KYRO_TMP/site\" and serve that (php -S 127.0.0.1:$KYRO_PORT -t \"$KYRO_TMP/site\").\n"
}
