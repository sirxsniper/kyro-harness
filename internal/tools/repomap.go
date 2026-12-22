package tools

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"math"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/lsp"
	"github.com/sirxsniper/kyro-harness/internal/permission"
)

// RepoMap lists the files of the project most used by other code, with the
// signatures of their main definitions. It is a tool only: the map is never
// put in the prompt, whose start stays the same whatever the project holds.
type RepoMap struct{}

func (RepoMap) Name() string { return "repo_map" }
func (RepoMap) Description() string {
	return "Map of the project's code: the files other code uses most, each with the signatures and line numbers of its main definitions. Use it first in a project you do not know; with a focus, the map starts there and shows what uses it."
}
func (RepoMap) Schema() map[string]any {
	return schema(nil, map[string]any{
		"focus":  prop("string", "a path, a word or a symbol; empty: the whole project"),
		"tokens": prop("integer", fmt.Sprintf("size of the map, %d-%d (default %d)", mapTokensMin, mapTokensMax, mapTokens)),
	})
}

const (
	mapTokens    = 2000
	mapTokensMin = 200
	mapTokensMax = 10000
	mapCharsPer  = 3 // characters of code to a token, on the low side

	mapFileMax    = 512 << 10 // a larger file is data or generated
	mapManyOwners = 40        // a name defined in more files says nothing
	mapDefs       = 8         // definitions shown of a file
	mapFocusDefs  = 40        // those of the files in focus, between them
	mapAsked      = 12        // files a running language server is asked about
)

// The limits of one map (tests lower them).
var (
	mapMaxFiles   = 5000
	mapMaxEntries = 100000
	mapWalkTime   = 4 * time.Second
	mapReadTime   = 6 * time.Second
	mapServerTime = 1500 * time.Millisecond
)

// asideDirs hold code that is not the project's own: read last, and hardly
// counted.
var asideDirs = map[string]bool{"vendor": true, "third_party": true, "site-packages": true, "dist": true, "build": true, "out": true, "external": true, "deps": true}

// codeDef is a definition of a mapped file, its names as numbers.
type codeDef struct {
	names []uint32
	sig   string
	line  int
	in    int
}

// mapFile is what the map keeps of a file while its time and size stay.
type mapFile struct {
	mod  time.Time
	size int64
	lang *codeLang
	defs []codeDef
	uses []uint32 // the words of its code, each once
	word uint32   // what other code calls it by: a Go file's package, else its name
	skip bool     // binary, or minified
}

// mapStore keeps the files read of one project, so the next map only reads
// what changed.
type mapStore struct {
	mu    sync.Mutex
	root  string
	ids   map[string]uint32
	words []string
	files map[string]*mapFile
	idsMu sync.Mutex
}

var mapped mapStore

func (s *mapStore) open(root string) {
	if s.root == root && len(s.words) < 2<<20 {
		return
	}
	s.root, s.ids, s.words, s.files = root, map[string]uint32{}, nil, map[string]*mapFile{}
}

// number is a word's number. s.idsMu must be held.
func (s *mapStore) number(w []byte) uint32 {
	id, ok := s.ids[string(w)]
	if !ok {
		id = uint32(len(s.words))
		s.words = append(s.words, string(w))
		s.ids[s.words[id]] = id
	}
	return id
}

func (s *mapStore) defsOf(found []foundDef) []codeDef {
	s.idsMu.Lock()
	defer s.idsMu.Unlock()
	defs := make([]codeDef, len(found))
	for i, d := range found {
		defs[i] = codeDef{sig: d.sig, line: d.line, in: d.in}
		for _, n := range d.names {
			defs[i].names = append(defs[i].names, s.number([]byte(n)))
		}
	}
	return defs
}

// read reads a file for the map.
func (s *mapStore) read(c codeFile) *mapFile {
	f := &mapFile{mod: c.mod, size: c.size, lang: c.lang}
	src, err := os.ReadFile(c.abs)
	if err != nil || bytes.IndexByte(src[:min(len(src), 8000)], 0) >= 0 ||
		len(src) > 50<<10 && len(src)/(1+bytes.Count(src, []byte("\n"))) > 300 {
		f.skip = true
		return f
	}
	bare := bareCode(c.lang, src)
	f.defs = s.defsOf(readDefs(c.lang, src, bare))
	word := []byte(calledBy(c.rel))
	var brings [][][]byte
	if c.lang == langGo {
		if m := goPackage.FindSubmatch(bare); m != nil {
			word = m[1]
		}
	} else {
		brings = bringsIn.FindAllSubmatch(src, -1)
	}
	seen := map[uint32]bool{}
	s.idsMu.Lock()
	defer s.idsMu.Unlock()
	f.word = s.number(word)
	uses := func(w []byte) {
		if id := s.number(w); !seen[id] {
			seen[id] = true
			f.uses = append(f.uses, id)
		}
	}
	eachWord(bare, uses)
	for _, m := range brings {
		uses([]byte(calledBy(string(m[1]))))
	}
	return f
}

var (
	goPackage = rx(`(?m)^package (\w+)`)
	// bringsIn is a file named in a string: import x from "./a", #include "a.h".
	bringsIn = rx(`(?:from|import|require|include|require_once|include_once)\s*\(?\s*["'<]([^"'<>
]{1,200})["'>]`)
)

// calledBy is what other code calls a file by: its name with no ending, or
// its folder's where the name is the same in every folder.
func calledBy(p string) string {
	name, _, _ := strings.Cut(path.Base(p), ".")
	switch name {
	case "__init__", "index", "mod", "lib":
		return path.Base(path.Dir(p))
	}
	return name
}

// codeFile is a file the walk found, with what the map keeps of it.
type codeFile struct {
	abs, rel, dir string
	lang          *codeLang
	mod           time.Time
	size          int64
	test, aside   bool
	*mapFile

	score, near float64 // how much other code uses it, and how near the focus it is
	users       int
	use         map[uint32]float64 // how much each of its names is used elsewhere
	focus       bool
}

// left is what a map does not show, to be said under it.
type left struct {
	refused, large, unread int
	stopped                string
}

func (RepoMap) Run(ctx context.Context, env *Env, args map[string]any) Result {
	if env.host() != nil {
		return errResult("repo_map reads only the project on this computer, and the work is on the host now; use glob and grep_search there")
	}
	focus := strings.Trim(strings.TrimSpace(str(args, "focus")), "`\"'")
	tokens := num(args, "tokens", mapTokens)
	if tokens <= 0 {
		tokens = mapTokens
	}
	tokens = min(max(tokens, mapTokensMin), mapTokensMax)

	// A focus that names something on disk is a path: inside the project,
	// and one the map can hold.
	at := ""
	if focus != "" {
		abs := Resolve(env.Root, focus)
		if _, err := os.Stat(abs); err == nil {
			rel, ok := under(env.Root, abs)
			if !ok {
				return errResult("%s is outside the project; repo_map only maps the project. Use glob and read_file there", ShowPath(env.Root, abs))
			}
			if at = filepath.ToSlash(rel); at == "." || at == "" {
				focus, at = "", ""
			} else if leftOut(env.Root, abs) {
				return errResult("%s is hidden or git-ignored, which the map leaves out; use glob and read_file there", at)
			}
		}
	}

	s := &mapped
	s.mu.Lock()
	defer s.mu.Unlock()
	s.open(env.Root)
	files, out := walkCode(ctx, env, at)
	files = s.fill(ctx, files, &out)
	if ctx.Err() != nil {
		return errResult("stopped")
	}
	if len(files) == 0 {
		msg := "No code to map: the map reads Go, TypeScript, JavaScript, Python, Rust, C, C++, PHP, Java and C#. Use glob to list the files."
		if n := out.note(0); n != "" {
			msg += "\n" + n
		}
		return Result{Content: msg, Display: "no code files"}
	}
	s.rank(files)
	head := fmt.Sprintf("Map of %s, the most used by other code first", countText(len(files), "code file", "code files"))
	var wanted map[uint32]bool
	if focus != "" {
		wanted = s.aim(files, focus, at)
		switch {
		case slices.ContainsFunc(files, func(f *codeFile) bool { return f.focus }):
			head = fmt.Sprintf("Map of %s around %s: where it is, then what uses it or is used there", countText(len(files), "code file", "code files"), focus)
		case at != "":
			head = fmt.Sprintf("%s holds no code the map can show. %s", at, head)
		default:
			head = fmt.Sprintf("Nothing in the project's code is called %s, and no path matches it. %s", focus, head)
		}
	}
	slices.SortStableFunc(files, func(a, b *codeFile) int {
		return cmp.Or(cmp.Compare(b.near, a.near), cmp.Compare(b.score, a.score), cmp.Compare(a.rel, b.rel))
	})
	body, shown, rest := s.draw(ctx, env, files, wanted, tokens*mapCharsPer-len(head)-200)
	text := head + ".\n\n" + body
	if n := out.note(rest); n != "" {
		text += "\n" + n
	}
	return Result{Content: strings.TrimRight(text, "\n"), Display: fmt.Sprintf("%d of %s", shown, countText(len(files), "file", "files"))}
}

// note says what the map leaves out; hidden is how many files with
// definitions it does not show.
func (l left) note(hidden int) string {
	var parts []string
	if hidden > 0 {
		parts = append(parts, countText(hidden, "less used file", "less used files")+" (more with tokens, or a focus)")
	}
	if l.refused > 0 {
		parts = append(parts, countText(l.refused, "file", "files")+" that may hold secrets or that the user's rules keep from being read unasked")
	}
	if l.large > 0 {
		parts = append(parts, countText(l.large, "file", "files")+" too large, or not written by hand")
	}
	if l.unread > 0 {
		parts = append(parts, countText(l.unread, "file", "files")+" not read in time (the next map goes on from here)")
	}
	if l.stopped != "" {
		parts = append(parts, l.stopped)
	}
	if len(parts) == 0 {
		return ""
	}
	return "[left out: " + strings.Join(parts, "; ") + "]"
}

// walkCode lists the project's code files, the folders near the top first,
// by the rules of the search tools: no hidden, git-ignored or linked files.
// The folder in focus comes before all others, so a limit never cuts it.
func walkCode(ctx context.Context, env *Env, at string) ([]*codeFile, left) {
	var files []*codeFile
	var out left
	mayRead := func(abs string) bool { return !permission.SecretFileName(filepath.Base(abs)) }
	if env.MayRead != nil {
		mayRead = env.MayRead() // asked on every map: rules change
	}
	ig := newIgnorer(env.Root)
	type folder struct {
		abs         string
		aside, near bool // not the project's own code; in focus
	}
	queue, later := []folder{{abs: env.Root}}, []folder(nil)
	seen := map[string]bool{}
	if at != "" {
		p, aside := env.Root, false
		for _, part := range strings.Split(at, "/") {
			next := filepath.Join(p, part)
			if fi, err := os.Lstat(next); err != nil || !fi.IsDir() {
				break
			}
			ig.enter(next)
			p, aside = next, aside || asideDirs[part]
		}
		if p != env.Root {
			queue = append([]folder{{p, aside, true}}, queue...)
		}
	}
	entries, until := 0, time.Now().Add(mapWalkTime)
	for len(queue)+len(later) > 0 {
		if len(queue) == 0 {
			queue, later = later, nil
		}
		dir := queue[0]
		queue = queue[1:]
		if seen[dir.abs] {
			continue
		}
		seen[dir.abs] = true
		switch {
		case ctx.Err() != nil:
			return nil, out
		case entries > mapMaxEntries || time.Now().After(until):
			out.stopped = "folders further down, as the project is very large (give a path to map there)"
			return files, out
		}
		list, _ := os.ReadDir(dir.abs)
		entries += len(list)
		if !dir.aside && !dir.near && holds(list, "os.py") && holds(list, "site.py") {
			dir.aside = true // a copy of Python's own library
			delete(seen, dir.abs)
			later = append(later, dir)
			continue
		}
		if holds(list, "pyvenv.cfg") {
			continue // a virtual environment by another name
		}
		var sub []folder
		for _, d := range list {
			name, abs := d.Name(), filepath.Join(dir.abs, d.Name())
			if strings.HasPrefix(name, ".") {
				continue
			}
			if d.IsDir() {
				if SkipDirs[name] || ig.ignored(abs, true) {
					continue
				}
				ig.enter(abs)
				if asideDirs[name] && !dir.aside {
					later = append(later, folder{abs: abs, aside: true})
				} else {
					sub = append(sub, folder{abs, dir.aside, dir.near})
				}
				continue
			}
			lang := codeLangOf(name)
			if lang == nil || !d.Type().IsRegular() || ig.ignored(abs, false) {
				continue
			}
			fi, err := d.Info()
			if err != nil || !fi.Mode().IsRegular() {
				continue
			}
			if fi.Size() > mapFileMax {
				out.large++
				continue
			}
			if !mayRead(abs) {
				out.refused++
				continue
			}
			if len(files) >= mapMaxFiles {
				out.stopped = fmt.Sprintf("every code file after the first %d, those near the top (give a path to map there)", mapMaxFiles)
				return files, out
			}
			rel, _ := filepath.Rel(env.Root, abs)
			rel = filepath.ToSlash(rel)
			files = append(files, &codeFile{abs: abs, rel: rel, dir: path.Dir(rel), lang: lang, mod: fi.ModTime(), size: fi.Size(), test: testFile(rel), aside: dir.aside})
		}
		if dir.near {
			queue = append(sub, queue...) // all of the folder in focus first
		} else {
			queue = append(queue, sub...)
		}
	}
	return files, out
}

// holds reports whether a folder's list, in order, has a file of a name.
func holds(list []os.DirEntry, name string) bool {
	_, found := slices.BinarySearchFunc(list, name, func(d os.DirEntry, name string) int { return cmp.Compare(d.Name(), name) })
	return found
}

// testFile reports whether a file is a test by its path: what a test uses
// says less about a file than what the program uses.
func testFile(rel string) bool {
	low := strings.ToLower(rel)
	base := path.Base(low)
	stem := strings.TrimSuffix(base, path.Ext(base))
	for _, dir := range strings.Split(path.Dir(low), "/") {
		if dir == "test" || dir == "tests" || dir == "__tests__" || dir == "testdata" || dir == "spec" {
			return true
		}
	}
	return strings.HasPrefix(stem, "test_") || strings.HasSuffix(stem, "_test") || strings.HasSuffix(stem, ".test") || strings.HasSuffix(stem, ".spec") || strings.HasSuffix(path.Base(strings.TrimSuffix(rel, path.Ext(rel))), "Test")
}

// fill reads the files that are new or changed, a few at once, and drops
// what is no code after all. Files gone from the project are forgotten.
func (s *mapStore) fill(ctx context.Context, files []*codeFile, out *left) []*codeFile {
	var todo []*codeFile
	keep := make(map[string]*mapFile, len(files))
	for _, f := range files {
		if old := s.files[f.abs]; old != nil && old.size == f.size && old.mod.Equal(f.mod) {
			f.mapFile = old
			keep[f.abs] = old
		} else {
			todo = append(todo, f)
		}
	}
	work := make(chan *codeFile)
	until := time.Now().Add(mapReadTime)
	var wg sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), 8, len(todo)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for f := range work {
				f.mapFile = s.read(*f)
			}
		}()
	}
	for _, f := range todo {
		if ctx.Err() != nil || time.Now().After(until) {
			break
		}
		work <- f
	}
	close(work)
	wg.Wait()
	have := files[:0]
	for _, f := range files {
		switch {
		case f.mapFile == nil:
			out.unread++
			continue
		case f.skip:
			out.large++
		default:
			have = append(have, f)
		}
		keep[f.abs] = f.mapFile
	}
	if out.stopped != "" {
		for p, old := range s.files { // a walk cut short did not see them all
			if keep[p] == nil && len(keep) < 2*mapMaxFiles {
				keep[p] = old
			}
		}
	}
	s.files = keep
	return have
}

// rank counts how much the other files use each file: a name counts for
// the files that define it, shared among them, less for a plain word that
// may be any variable and for a use in a test.
func (s *mapStore) rank(files []*codeFile) {
	for _, f := range files {
		f.use = map[uint32]float64{}
		for _, d := range f.defs {
			for _, n := range d.names {
				f.use[n] = 0
			}
		}
	}
	owners := ownersOf(files, nil)
	for _, f := range files {
		from := map[*codeFile]float64{}
		s.eachUse(f, owners, func(to *codeFile, id uint32, w float64) {
			from[to] += w
			to.use[id] += w
		})
		for to, w := range from {
			to.score += math.Sqrt(w) // used by many files beats used much by one
			if w >= 0.2 && !f.test {
				to.users++
			}
		}
	}
	for _, f := range files {
		if f.aside {
			f.score /= 10
		}
		if f.test {
			f.score /= 5
		}
	}
}

// ownersOf is which files define each name other files can use; only, when
// not empty, are the names asked about.
func ownersOf(files []*codeFile, only map[uint32]bool) map[uint32][]*codeFile {
	owners := map[uint32][]*codeFile{}
	for _, f := range files {
		exports := f.lang == langJS && slices.ContainsFunc(f.defs, func(d codeDef) bool { return strings.HasPrefix(d.sig, "export ") })
		for _, d := range f.defs {
			if ownOnly(f.lang, d, exports) {
				continue
			}
			for _, n := range d.names {
				if own := owners[n]; (len(only) == 0 || only[n]) && (len(own) == 0 || own[len(own)-1] != f) {
					owners[n] = append(own, f)
				}
			}
		}
	}
	return owners
}

// ownOnly reports a definition only its own file can use, by how it is
// written; exports says its file marks what others may use.
func ownOnly(l *codeLang, d codeDef, exports bool) bool {
	switch l {
	case langJS:
		return d.in < 0 && exports && !strings.HasPrefix(d.sig, "export ") || strings.HasPrefix(d.sig, "private ") || strings.HasPrefix(d.sig, "#")
	case langC:
		return strings.HasPrefix(d.sig, "static ")
	case langRust:
		return d.in < 0 && !strings.HasPrefix(d.sig, "pub") && !strings.HasPrefix(d.sig, "macro_rules!")
	case langJava, langCSharp, langPHP:
		return strings.HasPrefix(d.sig, "private ")
	}
	return false
}

// eachUse calls do for each file that defines a word f uses and does not
// define itself.
func (s *mapStore) eachUse(f *codeFile, owners map[uint32][]*codeFile, do func(to *codeFile, id uint32, w float64)) {
	weight := 1.0
	if f.test {
		weight = 0.3
	}
	if f.aside {
		weight /= 10
	}
	called := make(map[uint32]bool, len(f.uses))
	for _, id := range f.uses {
		called[id] = true
	}
	var to []*codeFile
	for _, id := range f.uses {
		own := owners[id]
		if len(own) == 0 || len(own) > mapManyOwners {
			continue
		}
		if _, itself := f.use[id]; itself {
			continue
		}
		to = to[:0]
		public := f.lang != langGo || upperFirst(s.words[id])
		for _, o := range own {
			if o.lang.name == f.lang.name && (public || o.dir == f.dir) {
				to = append(to, o)
			}
		}
		w, plain := weight/float64(max(len(to), 1)), plainWord(s.words[id])
		if plain {
			w /= 5
		}
		for _, o := range to {
			// Most likely another's name: from a package the file never
			// names, or a plain word from a file it never names.
			if !called[o.word] && (f.lang == langGo && o.dir != f.dir || f.lang != langGo && plain) {
				do(o, id, w/20)
			} else {
				do(o, id, w)
			}
		}
	}
}

// upperFirst reports whether a Go name is exported.
func upperFirst(w string) bool { return w != "" && w[0] >= 'A' && w[0] <= 'Z' }

// plainWord reports a short word all in small letters: as often a variable
// as the definition of that name.
func plainWord(w string) bool {
	return len(w) < 8 && strings.IndexFunc(w, func(r rune) bool { return r < 'a' || r > 'z' }) < 0
}

// aim marks the files in focus and how near the others are to them, and
// returns the names in focus. at is the focus as a path of the project, ""
// for words.
func (s *mapStore) aim(files []*codeFile, focus, at string) map[uint32]bool {
	wanted := map[uint32]bool{}
	mark := func(f *codeFile, how float64) {
		f.focus = true
		f.near = max(f.near, how)
	}
	if at != "" {
		for _, f := range files {
			if f.rel == at || strings.HasPrefix(f.rel, at+"/") {
				mark(f, 1000)
			}
		}
	} else {
		for _, word := range strings.FieldsFunc(focus, func(r rune) bool { return r == ' ' || r == ',' }) {
			s.aimWord(files, word, wanted, mark)
		}
	}
	owners := ownersOf(files, wanted)
	for _, f := range files {
		s.eachUse(f, owners, func(to *codeFile, _ uint32, w float64) {
			if to.focus && !f.focus {
				f.near += w * 10 // it uses what is in focus
			} else if f.focus && !to.focus && len(wanted) == 0 {
				to.near += w * 5
			}
		})
	}
	return wanted
}

// aimWord marks the files where a word is: as the name of a definition, or
// else as a part of one or of a path.
func (s *mapStore) aimWord(files []*codeFile, word string, wanted map[uint32]bool, mark func(*codeFile, float64)) {
	last := word
	if i := strings.LastIndexAny(strings.TrimRight(word, ".:#()"), ".:#"); i >= 0 {
		last = strings.TrimRight(word, ".:#()")[i+1:] // Type.Method, pkg.Name
	}
	last = strings.TrimRight(last, "()")
	low := strings.ToLower(last)
	if low == "" {
		return
	}
	each := func(how float64, is func(name string) bool) bool {
		hit := false
		for _, f := range files {
			for _, d := range f.defs {
				for _, n := range d.names {
					if is(s.words[n]) {
						hit = true
						wanted[n] = true
						mark(f, how)
					}
				}
			}
		}
		return hit
	}
	if each(1000, func(n string) bool { return n == last }) {
		return
	}
	if each(900, func(n string) bool { return strings.EqualFold(n, last) }) {
		return
	}
	path := strings.ToLower(filepath.ToSlash(word))
	for _, f := range files {
		if strings.Contains(strings.ToLower(f.rel), path) {
			mark(f, 800)
		}
	}
	if len(low) >= 3 {
		each(700, func(n string) bool { return strings.Contains(strings.ToLower(n), low) })
	}
}

// draw writes the files in their order until the size is used up, and says
// how many it wrote and how many more define something.
func (s *mapStore) draw(ctx context.Context, env *Env, files []*codeFile, wanted map[uint32]bool, size int) (text string, shown, rest int) {
	inFocus := 0
	for _, f := range files {
		if f.focus {
			inFocus++
		}
		if f.focus || len(f.defs) > 0 {
			rest++
		}
	}
	var b strings.Builder
	asked, until := 0, time.Now().Add(mapServerTime)
	for _, f := range files {
		if len(f.defs) == 0 && !f.focus {
			continue
		}
		most := mapDefs
		if f.focus {
			most = max(mapDefs, mapFocusDefs/inFocus)
		}
		defs := f.defs
		if env.Symbols != nil && f.lang != langGo && asked < mapAsked && time.Now().Before(until) {
			asked++
			sctx, stop := context.WithDeadline(ctx, until)
			if d := s.serverDefs(sctx, env, f); len(d) > 0 {
				defs = d
			}
			stop()
		}
		block := ""
		for ; ; most /= 2 {
			if block = s.block(f, defs, wanted, most); b.Len()+len(block) <= size || most <= 1 {
				break
			}
		}
		if b.Len()+len(block) > size && shown > 0 {
			break
		}
		b.WriteString(block)
		shown++
	}
	return b.String(), shown, rest - shown
}

// block is a file on the map: its path, how many files use it, and its most
// used definitions in the order they stand.
func (s *mapStore) block(f *codeFile, defs []codeDef, wanted map[uint32]bool, most int) string {
	order := make([]int, len(defs))
	worth := make([]float64, len(defs))
	for i, d := range defs {
		order[i] = i
		for _, n := range d.names {
			worth[i] += f.use[n]
			w := s.words[n]
			if wanted[n] {
				worth[i] += 1e6
			}
			if upperFirst(w) || f.lang != langGo && w[0] != '_' {
				worth[i] += 0.01
			}
		}
		if d.in >= 0 && worth[d.in] >= 1e6 || len(wanted) > 0 && s.ofWanted(d.sig, wanted) {
			worth[i] += 1e3 // a member of what is in focus
		}
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(worth[b], worth[a]) })
	pick := map[int]bool{}
	for _, i := range order {
		if len(pick) >= most {
			break
		}
		for ; i >= 0; i = defs[i].in {
			pick[i] = true // with what it is a member of
		}
	}
	var b strings.Builder
	b.WriteString(f.rel)
	if f.users > 0 {
		b.WriteString(" (used by " + countText(f.users, "file", "files") + ")")
	}
	b.WriteString("\n")
	for i, d := range defs {
		if !pick[i] {
			continue
		}
		depth := 1
		for in := d.in; in >= 0; in = defs[in].in {
			depth++
		}
		fmt.Fprintf(&b, "%s%d: %s\n", strings.Repeat("  ", depth), d.line, d.sig)
	}
	if n := len(defs) - len(pick); n > 0 {
		fmt.Fprintf(&b, "  … %d more\n", n)
	}
	return b.String()
}

// ofWanted reports whether a signature is a Go method's of a type in focus.
func (s *mapStore) ofWanted(sig string, wanted map[uint32]bool) bool {
	recv, isMethod := strings.CutPrefix(sig, "func (")
	recv, _, _ = strings.Cut(recv, ")")
	recv, _, _ = strings.Cut(recv, "[")
	if i := strings.LastIndexAny(recv, " *"); i >= 0 {
		recv = recv[i+1:]
	}
	id, known := s.ids[recv]
	return isMethod && known && wanted[id]
}

// serverDefs is what a language server that already runs says a file
// defines, nil when none does or it does not answer.
func (s *mapStore) serverDefs(ctx context.Context, env *Env, f *codeFile) []codeDef {
	syms := env.Symbols(ctx, f.abs)
	if len(syms) == 0 {
		return nil
	}
	src, err := os.ReadFile(f.abs)
	if err != nil {
		return nil
	}
	bare := bareCode(f.lang, src)
	starts := []int{0}
	for i, c := range src {
		if c == '\n' {
			starts = append(starts, i+1)
		}
	}
	var found []foundDef
	var add func(list []lsp.Symbol, in int)
	add = func(list []lsp.Symbol, in int) {
		for _, y := range list {
			kind, line := lsp.KindName(y.Kind), y.Range.Start.Line
			switch kind {
			case "module", "namespace", "package":
				add(y.Children, in)
				continue
			case "class", "method", "constructor", "enum", "interface", "function", "struct":
			default:
				continue
			}
			if line < 0 || line >= len(starts) {
				continue
			}
			sig := signature(f.lang, src, bare, starts[line], false)
			if sig == "" {
				continue
			}
			found = append(found, foundDef{names: []string{y.Name}, sig: sig, line: line + 1, in: in})
			if kind == "class" || kind == "interface" || kind == "struct" {
				add(y.Children, len(found)-1)
			}
		}
	}
	add(syms, -1)
	return s.defsOf(found)
}
