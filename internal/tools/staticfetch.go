package tools

import (
	"path"
	"slices"
	"strings"
)

// A request that fetches a file as it is (a page, a script, a style
// sheet) through a server reads that file, as cat would: grep of what it
// fetched proves the file holds a word, never that what was built works.
// Such a request is known by the kind of file its address names, with no
// query, or by the server at its port: one of the agent's own jobs that
// only serves files (python -m http.server, http-server, serve).

// staticExts are the kinds of file a server sends as they are.
var staticExts = map[string]bool{".html": true, ".htm": true, ".js": true, ".mjs": true, ".css": true, ".json": true,
	".txt": true, ".md": true, ".xml": true, ".svg": true, ".png": true, ".jpg": true, ".jpeg": true, ".gif": true,
	".webp": true, ".ico": true, ".map": true, ".woff": true, ".woff2": true}

// fileServers are programs that only serve files as they are.
var fileServers = map[string]bool{"http.server": true, "http-server": true, "serve": true, "live-server": true, "static-server": true}

// curlValues are curl's short options that take a value, but those that
// send data (-d, -F, -T) and the method (-X).
const curlValues = "AbCcDEeHKmoPQrtUuwxYyz"

// fetchOnly reports whether the words of a part of a check are a curl or
// a wget that only fetches files as they are: it sends no data and uses
// no method but GET or HEAD, and each address it names is of a file of a
// kind a server sends as it is, with no query, or is at a port where
// static (nil for none) says a server only serves files.
func fetchOnly(words []string, static func(port int) bool) bool {
	i := slices.IndexFunc(words, func(w string) bool { return !strings.Contains(w, "=") && strings.Trim(w, `({!"'`) != "" })
	if i < 0 {
		return false
	}
	switch programName(strings.Trim(words[i], `({!"'`)) {
	case "curl", "wget":
	default:
		return false
	}
	urls := 0
	for i++; i < len(words); i++ {
		w := strings.Trim(words[i], `"'`)
		method := ""
		switch {
		case w == "--json" || w == "--upload-file" || strings.HasPrefix(w, "--data") || strings.HasPrefix(w, "--form") ||
			strings.HasPrefix(w, "--post-") || strings.HasPrefix(w, "--body-"):
			return false
		case w == "--request" || w == "--method":
			if i++; i < len(words) {
				method = words[i]
			}
		case strings.HasPrefix(w, "--request=") || strings.HasPrefix(w, "--method="):
			_, method, _ = strings.Cut(w, "=")
		case strings.HasPrefix(w, "-") && !strings.HasPrefix(w, "--"):
			// Short options, alone or run together (-sd x posts x); one
			// that takes a value ends them (-o/dev/null).
			for j := 1; j < len(w); j++ {
				if strings.IndexByte("dFT", w[j]) >= 0 {
					return false
				}
				if w[j] == 'X' {
					if method = w[j+1:]; method == "" && i+1 < len(words) {
						i++
						method = words[i]
					}
					break
				}
				if strings.IndexByte(curlValues, w[j]) >= 0 {
					break
				}
			}
		case strings.HasPrefix(w, "-"):
		default:
			u, ok := addressIn(w)
			if !ok {
				continue // an option's value: a file, a header, a format
			}
			if !staticAddress(u, static) {
				return false
			}
			urls++
		}
		if m := strings.ToUpper(strings.Trim(method, `"'`)); method != "" && m != "GET" && m != "HEAD" {
			return false
		}
	}
	return urls > 0
}

// addressIn is the web address a word is: one with a scheme, or one on
// this computer without it (localhost:8000/app.js).
func addressIn(w string) (string, bool) {
	if strings.Contains(w, "://") {
		return w, true
	}
	for _, h := range []string{"localhost", "127.0.0.1", "[::1]", "0.0.0.0"} {
		if rest, ok := strings.CutPrefix(strings.ToLower(w), h); ok && (rest == "" || rest[0] == ':' || rest[0] == '/') {
			return w, true
		}
	}
	return "", false
}

// staticAddress reports whether an address fetches a file as it is: its
// path names a file of a kind a server sends as it is, with no query, or
// its port is one where static (nil for none) says a server only serves
// files.
func staticAddress(u string, static func(port int) bool) bool {
	if _, rest, ok := strings.Cut(u, "://"); ok {
		u = rest
	}
	host, p := u, "/"
	if i := strings.IndexByte(u, '/'); i >= 0 {
		host, p = u[:i], u[i:]
	}
	p, _, _ = strings.Cut(p, "#")
	if strings.Contains(p, "?") {
		return false // a program may answer a query
	}
	if staticExts[strings.ToLower(path.Ext(p))] {
		return true
	}
	return static != nil && strings.Contains(host, ":") && static(lastPort(host))
}

// servesFiles reports whether one of the agent's own running jobs listens
// on port and only serves files there (python -m http.server, npx serve).
func (env *Env) servesFiles(port int) bool {
	if port <= 0 {
		return false
	}
	for _, it := range env.bg().List() {
		if it.Kind == KindShell && it.Running && ownJob(env, it) && slices.Contains(it.Ports, port) {
			return fileServerCommand(it.Command)
		}
	}
	return false
}

// fileServerCommand reports whether a command starts a server that only
// serves files: one of fileServers, and nothing that runs the project's
// code as it serves (php -S, http.server's --cgi).
func fileServerCommand(command string) bool {
	words := strings.Fields(strings.NewReplacer(`"`, " ", `'`, " ").Replace(command))
	if slices.ContainsFunc(words, func(w string) bool { p := progName(w); return p == "php" || p == "php-cgi" || w == "--cgi" }) {
		return false
	}
	return slices.ContainsFunc(words, func(w string) bool { return fileServers[progName(w)] })
}

// lookList is checks that only look, as verify's refusal lists them: one
// that fetches a file as it is served says so.
func lookList(env *Env, checks []string) string {
	var out []string
	for _, c := range checks {
		if !inspectOnly(c, false, nil) && env.looksOnly(c) {
			c += " (a file fetched as it is served)"
		}
		out = append(out, c)
	}
	return strings.Join(out, "; ")
}

// looksOnly is InspectOnly for this agent: a request to one of its own
// jobs that only serves files fetches a file as it is, whatever its
// address names.
func (env *Env) looksOnly(check string) bool {
	return inspectOnly(withPort(env, check), true, env.servesFiles)
}
