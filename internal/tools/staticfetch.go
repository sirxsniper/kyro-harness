package tools

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// A request that fetches a file as it is (a page, a script, a style
// sheet) through a server reads that file, as cat would: grep of what it
// fetched proves the file holds a word, never that what was built works.
// Such a request is known by the kind of file its address names, with no
// query, or by the server at its port, whatever it asks: one that only
// serves files (python -m http.server, http-server, serve), the agent's
// own job or one the check starts itself, or PHP's own server (php -S,
// with no router script) for an address that comes to an index.html with
// no index.php on its way.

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
// kind a server sends as it is, with no query, or one static (nil for
// none) says the server at its port sends as it is.
func fetchOnly(words []string, static func(port int, p string) bool) bool {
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

// staticAddress reports whether an address fetches a file as it is: static
// (nil for none) says the server at its port sends what its path names as
// it is, whatever it asks, or its path names a file of a kind a server
// sends as it is, with no query.
func staticAddress(u string, static func(port int, p string) bool) bool {
	if _, rest, ok := strings.Cut(u, "://"); ok {
		u = rest
	}
	host, p := u, "/"
	if i := strings.IndexByte(u, '/'); i >= 0 {
		host, p = u[:i], u[i:]
	}
	p, _, _ = strings.Cut(p, "#")
	p, _, query := strings.Cut(p, "?")
	switch {
	case static != nil && strings.Contains(host, ":") && static(lastPort(host), p):
		return true
	case query:
		return false // a program may answer a query
	}
	return staticExts[strings.ToLower(path.Ext(p))]
}

// sendsFiles reports whether one of the agent's own running jobs listens
// on port and sends what the path p names as it is: a server that only
// serves files (python -m http.server, npx serve), or PHP's own server,
// for an address with no kind of file that comes to a page (phpSendsPage).
func (env *Env) sendsFiles(port int, p string) bool {
	if port <= 0 {
		return false
	}
	for _, it := range env.bg().List() {
		if it.Kind == KindShell && it.Running && ownJob(env, it) && slices.Contains(it.Ports, port) {
			return fileServerCommand(it.Command) || path.Ext(p) == "" && phpSendsPage(env.Root, it.Command, p)
		}
	}
	return false
}

// phpSendsPage reports whether command starts PHP's own server with no
// router script (php -S host:port, -t its folder) that answers p, an
// address with no kind of file, with an index.html as it is: PHP looks for
// index.php, then index.html, in the folder p names and each above it, up
// to the server's folder. A command that moves (cd) is not read.
func phpSendsPage(root, command, p string) bool {
	words := strings.Fields(strings.NewReplacer(`"`, " ", `'`, " ").Replace(command))
	i := slices.IndexFunc(words, func(w string) bool { return progName(w) == "php" })
	if i < 0 || slices.ContainsFunc(words, func(w string) bool { return w == "cd" || w == "pushd" || strings.EqualFold(w, "set-location") }) {
		return false
	}
	served, dir := false, root
	for j := i + 1; j < len(words) && !strings.ContainsAny(words[j], ";&|"); j++ {
		switch w := words[j]; {
		case w == "-S":
			served, j = true, j+1
		case w == "-t" && j+1 < len(words):
			j++
			dir = Resolve(root, words[j])
		case strings.HasPrefix(w, "-S"):
			served = true
		case strings.HasPrefix(w, "-t"):
			dir = Resolve(root, w[2:])
		case strings.HasSuffix(strings.ToLower(w), ".php"):
			return false // a router script answers every address
		}
	}
	if !served {
		return false
	}
	at := filepath.Join(dir, filepath.FromSlash(path.Clean("/"+p)))
	if fi, err := os.Stat(at); err == nil && !fi.IsDir() {
		return true // a file of no kind, sent as it is
	} else if err != nil {
		at = filepath.Dir(at)
	}
	for {
		if _, err := os.Stat(filepath.Join(at, "index.php")); err == nil {
			return false
		}
		if _, err := os.Stat(filepath.Join(at, "index.html")); err == nil {
			return true
		}
		if rel, err := filepath.Rel(dir, at); err != nil || rel == "." || strings.HasPrefix(rel, "..") {
			return false
		}
		at = filepath.Dir(at)
	}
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
// jobs that sends files as they are fetches a file as it is, whatever its
// address asks (sendsFiles).
func (env *Env) looksOnly(check string) bool {
	return inspectOnly(withPort(env, check), true, env.sendsFiles)
}
