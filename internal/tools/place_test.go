package tools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const placeGo = `package main

import (
	"fmt"
	"log"
	"net/http"
	"time"
)

// handleLogin checks the user's password and starts a session.
func handleLogin(w http.ResponseWriter, r *http.Request) {
	user := r.FormValue("user")
	expires := time.Now().Unix() + 3600*1000
	log.Printf("login %s until %d", user, expires)
	fmt.Fprintln(w, "welcome", user)
}

// legacyLogin is the old form handler, kept for the mobile app.
func legacyLogin(w http.ResponseWriter, r *http.Request) {
	log.Println("legacy login used")
	handleLogin(w, r)
}

type server struct {
	addr string
}

func main() {
	http.HandleFunc("/login", handleLogin)
	http.HandleFunc("/legacy/login", legacyLogin)
	log.Fatal(http.ListenAndServe(":8080", nil))
}
`

// The three kinds of place in Go: a change inside a function or a type,
// a whole function taken out, a whole one put in.
func TestPlaceNamesEachKindInGo(t *testing.T) {
	for _, c := range []struct{ name, old, new, want string }{
		{"in a function", "\texpires := time.Now().Unix() + 3600*1000\n", "\texpires := time.Now().Add(time.Hour)\n", "in handleLogin"},
		{"in a struct", "\taddr string\n", "\taddr string\n\tport int\n", "in server"},
		{"the signature itself", "func legacyLogin(w http.ResponseWriter, r *http.Request) {", "func legacyLogin(w http.ResponseWriter, req *http.Request) {", "in legacyLogin"},
		{"a whole function removed", "// legacyLogin is the old form handler, kept for the mobile app.\nfunc legacyLogin(w http.ResponseWriter, r *http.Request) {\n\tlog.Println(\"legacy login used\")\n\thandleLogin(w, r)\n}\n\n", "", "removes legacyLogin"},
		{"a whole function added", "// handleLogin checks", "// limited lets each address log in five times a minute.\nfunc limited(next http.HandlerFunc) http.HandlerFunc {\n\treturn func(w http.ResponseWriter, r *http.Request) {\n\t\tnext(w, r)\n\t}\n}\n\n// handleLogin checks", "adds limited"},
		{"a type added", "func main() {", "type limiter struct{ n int }\n\nfunc main() {", "adds limiter"},
		{"outside any declaration", "\t\"time\"\n)", "\t\"time\"\n\t\"sync\"\n)", ""},
		{"a line between two functions", "}\n\ntype server", "}\n\nvar debug = false\n\ntype server", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			if !strings.Contains(placeGo, c.old) {
				t.Fatalf("the test's old text is not in the file: %q", c.old)
			}
			now := strings.Replace(placeGo, c.old, c.new, 1)
			if got := Place("server.go", []byte(placeGo), []byte(now)); got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}

// A signature changed and its body kept is a change in the function, not
// one removed and another added; a rename names the new name.
func TestPlaceRenameIsInTheNewName(t *testing.T) {
	now := strings.Replace(placeGo, "func legacyLogin(", "func oldLogin(", 1)
	if got := Place("server.go", []byte(placeGo), []byte(now)); got != "in oldLogin" {
		t.Fatalf("got %q", got)
	}
}

// Changes in several places name the first and count the others; two
// changes in the one function are one place, and so are two changes close
// enough to share their lines of context, which the screen shows as one.
func TestPlaceCountsTheOtherPlaces(t *testing.T) {
	now := strings.Replace(placeGo, "legacy login used", "legacy login", 1)
	now = strings.Replace(now, "\tlog.Fatal(", "\tlog.Println(\"listening\")\n\tlog.Fatal(", 1)
	now = strings.Replace(now, "\t\"time\"\n", "\t\"time\"\n\t\"sync\"\n", 1)
	if got := Place("server.go", []byte(placeGo), []byte(now)); got != "in legacyLogin and 2 more" {
		t.Fatalf("three places: %q", got)
	}
	// An import and the function under it share their context: one part,
	// placed in the function.
	now = strings.Replace(placeGo, "Unix() + 3600*1000", "Add(time.Hour)", 1)
	now = strings.Replace(now, "\t\"time\"\n", "\t\"time\"\n\t\"sync\"\n", 1)
	if got := Place("server.go", []byte(placeGo), []byte(now)); got != "in handleLogin" {
		t.Fatalf("an import and the function under it: %q", got)
	}
	// The struct and main are a few lines apart: one part of the diff.
	now = strings.Replace(placeGo, "Unix() + 3600*1000", "Add(time.Hour)", 1)
	now = strings.Replace(now, "\tlog.Fatal(", "\tlog.Println(\"listening\")\n\tlog.Fatal(", 1)
	now = strings.Replace(now, "\taddr string\n", "\taddr string\n\ttls  bool\n", 1)
	if got := Place("server.go", []byte(placeGo), []byte(now)); got != "in handleLogin and 1 more" {
		t.Fatalf("two parts: %q", got)
	}
	// The same function twice, far apart: still one place.
	long := strings.Replace(placeGo, "\tuser := r.FormValue(\"user\")\n", "\tuser := r.FormValue(\"user\")\n"+strings.Repeat("\t_ = user\n", 8), 1)
	now = strings.Replace(long, "r.FormValue(\"user\")", "r.PostFormValue(\"user\")", 1)
	now = strings.Replace(now, "\"welcome\"", "\"hello\"", 1)
	if got := Place("server.go", []byte(long), []byte(now)); got != "in handleLogin" {
		t.Fatalf("one function, two parts: %q", got)
	}
	// A part it cannot place still counts.
	now = strings.Replace(placeGo, "\t\"time\"\n", "\t\"time\"\n\t\"sync\"\n", 1)
	now = strings.Replace(now, "legacy login used", "legacy login", 1)
	if got := Place("server.go", []byte(placeGo), []byte(now)); got != "in legacyLogin and 1 more" {
		t.Fatalf("an import and a function: %q", got)
	}
	// A blank line added inside a function is placed in it, alone and as
	// one part of a change with another far away.
	now = strings.Replace(placeGo, "\tuser := r.FormValue(\"user\")\n", "\tuser := r.FormValue(\"user\")\n\n", 1)
	if got := Place("server.go", []byte(placeGo), []byte(now)); got != "in handleLogin" {
		t.Fatalf("a blank line added: %q", got)
	}
	now = strings.Replace(now, "legacy login used", "legacy login", 1)
	if got := Place("server.go", []byte(placeGo), []byte(now)); got != "in handleLogin and 1 more" {
		t.Fatalf("a blank line added and a change elsewhere: %q", got)
	}
	// Removing one function and adding another in its place names both.
	now = strings.Replace(placeGo, "// legacyLogin is the old form handler, kept for the mobile app.\nfunc legacyLogin(w http.ResponseWriter, r *http.Request) {\n\tlog.Println(\"legacy login used\")\n\thandleLogin(w, r)\n}\n",
		"func logout(w http.ResponseWriter, r *http.Request) {\n\thttp.SetCookie(w, &http.Cookie{Name: \"session\", MaxAge: -1})\n}\n", 1)
	if got := Place("server.go", []byte(placeGo), []byte(now)); got != "removes legacyLogin and 1 more" {
		t.Fatalf("one out, one in: %q", got)
	}
}

const placeTS = `import { Request } from "express";

export interface Session {
  user: string;
  expires: number;
}

export class Sessions {
  private all = new Map<string, Session>();

  start(user: string): Session {
    const s = { user, expires: Date.now() + 3600 * 1000 };
    this.all.set(user, s);
    return s;
  }

  end(user: string) {
    this.all.delete(user);
  }
}

export const limited = (req: Request) => {
  return req.ip;
};

function legacyLogin(user: string) {
  console.log("legacy login used", user);
}
`

func TestPlaceNamesEachKindInTypeScript(t *testing.T) {
	for _, c := range []struct{ name, old, new, want string }{
		{"in a method", "Date.now() + 3600 * 1000", "Date.now() + 3600_000", "in start"},
		{"in an interface", "  expires: number;\n", "  expires: number;\n  ip?: string;\n", "in Session"},
		{"in a class, between its methods", "  private all = new Map<string, Session>();\n", "  private all = new Map<string, Session>();\n  private count = 0;\n", "in Sessions"},
		{"in an arrow function", "  return req.ip;", "  return req.ip ?? \"\";", "in limited"},
		{"a whole function removed", "function legacyLogin(user: string) {\n  console.log(\"legacy login used\", user);\n}\n", "", "removes legacyLogin"},
		{"a whole method added", "  end(user: string) {", "  has(user: string): boolean {\n    return this.all.has(user);\n  }\n\n  end(user: string) {", "adds has"},
		{"a whole exported function added", "export const limited", "export async function refresh(user: string) {\n  return user;\n}\n\nexport const limited", "adds refresh"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if !strings.Contains(placeTS, c.old) {
				t.Fatalf("the test's old text is not in the file: %q", c.old)
			}
			now := strings.Replace(placeTS, c.old, c.new, 1)
			if got := Place("sessions.ts", []byte(placeTS), []byte(now)); got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}

const placePy = `import time


class Sessions:
    """Who is signed in, and until when."""

    ttl = 3600

    def start(self, user):
        expires = time.time() + self.ttl * 1000
        return expires

    def end(self, user):
        pass


def legacy_login(user):
    print("legacy login used", user)


def main():
    Sessions().start("ann")
`

func TestPlaceNamesEachKindInPython(t *testing.T) {
	for _, c := range []struct{ name, old, new, want string }{
		{"in a method", "self.ttl * 1000", "self.ttl", "in start"},
		{"in a class, between its methods", "    ttl = 3600\n", "    ttl = 3600\n    limit = 5\n", "in Sessions"},
		{"in a function", "    Sessions().start(\"ann\")\n", "    Sessions().start(\"bob\")\n", "in main"},
		{"a whole function removed", "def legacy_login(user):\n    print(\"legacy login used\", user)\n\n\n", "", "removes legacy_login"},
		{"a whole method added", "    def end(self, user):", "    def active(self):\n        return []\n\n    def end(self, user):", "adds active"},
		{"a whole class added", "def main():", "class Limiter:\n    def allow(self, ip):\n        return True\n\n\ndef main():", "adds Limiter"},
		{"at the top", "import time\n", "import time\nimport os\n", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			if !strings.Contains(placePy, c.old) {
				t.Fatalf("the test's old text is not in the file: %q", c.old)
			}
			now := strings.Replace(placePy, c.old, c.new, 1)
			if got := Place("sessions.py", []byte(placePy), []byte(now)); got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}

// The other languages' declarations, one line each.
func TestDeclarationNamesByLanguage(t *testing.T) {
	for _, c := range []struct{ path, line, want string }{
		{"a.go", "func (s *Server) handleLogin(w http.ResponseWriter) {", "handleLogin"},
		{"a.go", "type Limiter interface {", "Limiter"},
		{"a.go", "\treturn func(w http.ResponseWriter, r *http.Request) {", ""},
		{"a.js", "export default async function handler(req, res) {", "handler"},
		{"a.ts", "export type Handler = (req: Request) => void;", "Handler"},
		{"a.ts", "export enum Role {", "Role"},
		{"a.ts", "  if (user) {", ""},
		{"a.ts", "  async login(user: string): Promise<void> {", "login"},
		{"a.py", "    async def fetch(self):", "fetch"},
		{"a.rs", "pub(crate) async fn serve(addr: &str) -> Result<()> {", "serve"},
		{"a.rs", "impl<T: Into<String>> Display for Wrapper<T> {", "Wrapper"},
		{"a.rs", "impl Server {", "Server"},
		{"a.rs", "pub struct Server {", "Server"},
		{"a.rs", "trait Store {", "Store"},
		{"A.java", "public final class LoginService {", "LoginService"},
		{"A.java", "    public static List<String> names(int n) {", "names"},
		{"A.java", "    private LoginService(Store s) {", "LoginService"},
		{"A.java", "    return names(3);", ""},
		{"A.cs", "    public async Task<bool> LoginAsync(string user)", "LoginAsync"},
		{"A.cs", "internal sealed record Session(string User);", "Session"},
		{"a.c", "static int parse_args(int argc, char **argv)", "parse_args"},
		{"a.c", "int parse_args(int argc, char **argv);", ""},
		{"a.cpp", "void Server::handle(Request &r) {", "handle"},
		{"a.cpp", "class Server : public Base {", "Server"},
		{"a.c", "struct config {", "config"},
		{"a.c", "    if (argc < 2) {", ""},
		{"a.php", "    public static function login(string $user): bool", "login"},
		{"a.php", "final class Sessions", "Sessions"},
		{"a.rb", "  def self.login!(user)", "login!"},
		{"a.rb", "class Admin::Sessions < Base", "Sessions"},
		{"a.txt", "func notCode() {", ""},
	} {
		if got := declName(declLang(c.path), c.line); got != c.want {
			t.Errorf("%s %q: got %q, want %q", c.path, c.line, got, c.want)
		}
	}
}

// A brace on its own line under a function, a label set back from the
// code and a block that ends with end all read as they are meant.
func TestPlaceReadsBracesLabelsAndEnds(t *testing.T) {
	c := "int other(void)\n{\n    return 0;\n}\n\nstatic int count(int n)\n{\n    int k = 0;\nagain:\n    k++;\n    return k;\n}\n"
	now := strings.Replace(c, "    k++;", "    k += 2;", 1)
	if got := Place("a.c", []byte(c), []byte(now)); got != "in count" {
		t.Fatalf("C with braces on their own lines: %q", got)
	}
	rb := "class Sessions\n  def start(user)\n    @user = user\n  end\n\n  TTL = 3600\nend\n"
	now = strings.Replace(rb, "  TTL = 3600", "  TTL = 60", 1)
	if got := Place("a.rb", []byte(rb), []byte(now)); got != "in Sessions" {
		t.Fatalf("Ruby after a method's end: %q", got)
	}
	now = strings.Replace(rb, "    @user = user", "    @user = user.strip", 1)
	if got := Place("a.rb", []byte(rb), []byte(now)); got != "in start" {
		t.Fatalf("Ruby in a method: %q", got)
	}
}

// A long name is cut to about 30 characters; a new file, a language with
// no patterns and no change say nothing.
func TestPlaceIsShortAndQuietWhenUnsure(t *testing.T) {
	long := "func handleTheLoginOfEveryUserWithAPasswordAndASecondFactor() {\n\tx := 1\n}\n"
	got := Place("a.go", []byte(long), []byte(strings.Replace(long, "x := 1", "x := 2", 1)))
	if got != "in handleTheLoginOfEveryUserWith…" || len([]rune(got)) != 3+placeMax {
		t.Fatalf("long name: %q", got)
	}
	if got := Place("a.go", nil, []byte(long)); got != "" {
		t.Fatalf("a new file: %q", got)
	}
	if got := Place("notes.md", []byte("# A\n\nx\n"), []byte("# A\n\ny\n")); got != "" {
		t.Fatalf("prose: %q", got)
	}
	if got := Place("a.go", []byte(long), []byte(long)); got != "" {
		t.Fatalf("no change: %q", got)
	}
}

func TestAtPlaceGoesAfterThePath(t *testing.T) {
	for _, c := range [][3]string{
		{"server.go  +7 -3", "in handleLogin", "server.go · in handleLogin · +7 -3"},
		{"server.go  +7 -3 · gofmt · no problems", "in handleLogin", "server.go · in handleLogin · +7 -3 · gofmt · no problems"},
		{"server.go · 41 lines", "adds limited", "server.go · adds limited · 41 lines"},
		{"server.go  +7 -3", "", "server.go  +7 -3"},
		{"other.go  +1 -1", "in x", "other.go  +1 -1"}, // not the path it was given
	} {
		if got := atPlace(c[0], "server.go", c[1]); got != c[2] {
			t.Errorf("atPlace(%q, %q) = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}

// The three edits of the scripted run, through the edit tool: each line
// names its place after the path, before the counts.
func TestEditLineNamesWhereItHappened(t *testing.T) {
	env := newEnv(t)
	p := filepath.Join(env.Root, "server.go")
	if err := os.WriteFile(p, []byte(placeGo), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, env, ReadFile{}, map[string]any{"file_path": "server.go"})
	r := run(t, env, Edit{}, map[string]any{"file_path": "server.go", "old_string": "\texpires := time.Now().Unix() + 3600*1000\n\tlog.Printf(\"login %s until %d\", user, expires)\n",
		"new_string": "\t// The session lasts one hour.\n\texpires := time.Now().Add(time.Hour)\n\tlog.Printf(\"login %s until %s\", user, expires.Format(time.RFC3339))\n"})
	if r.IsError || r.Display != "server.go · in handleLogin · +3 -2" {
		t.Fatalf("in: %q %s", r.Display, r.Content)
	}
	r = run(t, env, Edit{}, map[string]any{"file_path": "server.go", "old_string": "// legacyLogin is the old form handler, kept for the mobile app.\nfunc legacyLogin(w http.ResponseWriter, r *http.Request) {\n\tlog.Println(\"legacy login used\")\n\thandleLogin(w, r)\n}\n\n", "new_string": ""})
	if r.IsError || r.Display != "server.go · removes legacyLogin · +0 -6" {
		t.Fatalf("removes: %q %s", r.Display, r.Content)
	}
	r = run(t, env, Edit{}, map[string]any{"file_path": "server.go", "old_string": "func main() {", "new_string": "func limited(n int) bool {\n\treturn n < 5\n}\n\nfunc main() {"})
	if r.IsError || r.Display != "server.go · adds limited · +4 -0" {
		t.Fatalf("adds: %q %s", r.Display, r.Content)
	}
	// A whole file written over an existing one names its place too.
	now, _ := os.ReadFile(p)
	r = run(t, env, WriteFile{}, map[string]any{"file_path": "server.go", "content": strings.Replace(string(now), "\"welcome\"", "\"hello\"", 1)})
	if r.IsError || !strings.HasPrefix(r.Display, "server.go · in handleLogin · ") {
		t.Fatalf("write_file: %q %s", r.Display, r.Content)
	}
}

// A change on a host names its place the same way, after the host's path.
func TestHostChangeNamesWhereItHappened(t *testing.T) {
	env, h, _ := hostEnv(t, "root@box")
	ctx := context.Background()
	file := filepath.Join(h.Dir, "sessions.py")
	if err := os.WriteFile(file, []byte(placePy), 0o644); err != nil {
		t.Fatal(err)
	}
	key := "root@box:" + file
	ReadFile{}.Run(ctx, env, map[string]any{"file_path": "sessions.py"})
	r := Edit{}.Run(ctx, env, map[string]any{"file_path": "sessions.py", "old_string": "self.ttl * 1000", "new_string": "self.ttl"})
	if r.IsError || r.Display != key+" · in start · +1 -1" {
		t.Fatalf("edit: %q %s", r.Display, r.Content)
	}
	now, _ := os.ReadFile(file)
	r = WriteFile{}.Run(ctx, env, map[string]any{"file_path": "sessions.py", "content": strings.Replace(string(now), "def legacy_login(user):\n    print(\"legacy login used\", user)\n\n\n", "", 1)})
	if r.IsError || !strings.HasPrefix(r.Display, key+" · removes legacy_login · ") {
		t.Fatalf("write_file: %q %s", r.Display, r.Content)
	}
}

// A function passed to a call (setTimeout, jQuery's $, a test's it) is
// not a method of a class: a change inside one is in the function around
// the call, or in none.
func TestPlaceSeesCallbacksAsCalls(t *testing.T) {
	js := "function init() {\n  setTimeout(function () {\n    tick();\n  }, 100);\n  $(function () {\n    ready();\n  });\n}\n\n" +
		"describe(\"login\", function () {\n  it(\"works\", function () {\n    expect(login()).toBe(true);\n  });\n});\n"
	for _, c := range [][3]string{
		{"tick();", "tick(1);", "in init"},
		{"ready();", "ready(1);", "in init"},
		{"expect(login()).toBe(true);", "expect(login()).toBe(false);", ""},
	} {
		if got := Place("a.js", []byte(js), []byte(strings.Replace(js, c[0], c[1], 1))); got != c[2] {
			t.Errorf("%s: got %q, want %q", c[0], got, c[2])
		}
	}
}

// In C a struct or enum named before a function's name is the type it
// returns, and before = the type of a variable: neither is the place.
func TestPlaceTellsCTypesFromFunctions(t *testing.T) {
	c := "#include <stdio.h>\n\nstruct config {\n\tint port;\n};\n\nstruct config *load_config(const char *path)\n{\n\tstruct config *c = malloc(sizeof *c);\n\tc->port = 80;\n\treturn c;\n}\n\n" +
		"enum status parse(const char *s)\n{\n\treturn OK;\n}\n\nstruct config defaults = {\n\t.port = 8080,\n};\n"
	for _, k := range [][3]string{
		{"c->port = 80;", "c->port = 81;", "in load_config"},
		{"return OK;", "return ERR;", "in parse"},
		{".port = 8080,", ".port = 9090,", ""},
		{"\tint port;\n", "\tint port;\n\tint tls;\n", "in config"},
	} {
		if got := Place("a.c", []byte(c), []byte(strings.Replace(c, k[0], k[1], 1))); got != k[2] {
			t.Errorf("%s: got %q, want %q", k[0], got, k[2])
		}
	}
}

// A class with no name of its own is not named after the word that
// follows class.
func TestPlaceNamesNoAnonymousClassExtends(t *testing.T) {
	src := "import React from \"react\";\n\nexport const x = 1;\n"
	now := strings.Replace(src, "export const x = 1;\n", "export const x = 1;\n\nexport default class extends React.Component {\n  render() {\n    return null;\n  }\n}\n", 1)
	if got := Place("a.jsx", []byte(src), []byte(now)); strings.Contains(got, "extends") {
		t.Fatalf("got %q", got)
	}
	if got := declName("js", "export default class implements Store {"); got != "" {
		t.Fatalf("implements: %q", got)
	}
}

// A minified line names no declaration: its first name says nothing of
// where in it a change is.
func TestPlaceSaysNothingInMinifiedLines(t *testing.T) {
	var b strings.Builder
	for k := 0; b.Len() < 1<<20; k++ {
		fmt.Fprintf(&b, "function f%d(a){return a+%d};", k, k)
	}
	old := b.String()
	now := strings.Replace(old, "return a+77}", "return a-77}", 1)
	if got := Place("bundle.min.js", []byte(old), []byte(now)); got != "" {
		t.Fatalf("got %q", got)
	}
}

// When the change is too big for the diff to find its lines (it falls back
// to all removed and all added), no place is named rather than a wrong one.
func TestPlaceSaysNothingWhenTheDiffFallsBack(t *testing.T) {
	env := newEnv(t)
	var c strings.Builder
	c.WriteString("package big\n\n")
	for i := 0; i < 300; i++ {
		fmt.Fprintf(&c, "func g%d(x int) int {\n\ty := x * %d\n\treturn y\n}\n\n", i, i)
	}
	if err := os.WriteFile(filepath.Join(env.Root, "big.go"), []byte(c.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, env, ReadFile{}, map[string]any{"file_path": "big.go"})
	r := run(t, env, Edit{}, map[string]any{"file_path": "big.go", "edits": []any{
		map[string]any{"old_string": "y := x * 3\n", "new_string": "y := x * 33\n"},
		map[string]any{"old_string": "y := x * 290\n", "new_string": "y := x * 2900\n"},
	}})
	if r.IsError || strings.Contains(r.Display, " in ") || strings.Contains(r.Display, "removes") || strings.Contains(r.Display, "adds") || !strings.HasPrefix(r.Display, "big.go  +") {
		t.Fatalf("display %q", r.Display)
	}
}

// The words that start statements are skipped only by the loose patterns
// (a name and its parameters); after def or fn they are names.
func TestNotNamesOnlyStopLoosePatterns(t *testing.T) {
	rs := "struct Pool {\n    size: usize,\n}\n\nimpl Pool {\n    pub fn new(size: usize) -> Self {\n        Pool { size }\n    }\n}\n"
	py := "class Store:\n    def delete(self, key):\n        del self.items[key]\n"
	rb := "class Store\n  def delete(key)\n    @items.delete(key)\n  end\nend\n"
	for _, c := range [][5]string{
		{"a.rs", rs, "Pool { size }", "Pool { size: size * 2 }", "in new"},
		{"a.py", py, "del self.items[key]", "self.items.pop(key, None)", "in delete"},
		{"a.rb", rb, "@items.delete(key)", "@items.delete(key.to_s)", "in delete"},
	} {
		if got := Place(c[0], []byte(c[1]), []byte(strings.Replace(c[1], c[2], c[3], 1))); got != c[4] {
			t.Errorf("%s: got %q, want %q", c[0], got, c[4])
		}
	}
	if got := declName("js", "  if (x) {"); got != "" {
		t.Errorf("an if: %q", got)
	}
}
