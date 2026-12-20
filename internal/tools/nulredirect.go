package tools

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// On Windows the shell is bash, which takes cmd's null device "nul" for an
// ordinary file name: "2>nul" makes a real file named nul in the folder,
// and Windows makes a file with that reserved name hard to delete. A
// redirection to nul is sent to /dev/null before the command runs, and a
// nul file a command makes all the same (a script it runs) is removed.

// nulRedirects is command with each redirection to nul, in any case, sent
// to /dev/null instead: ">nul", "2>nul", ">> NUL", "&>nul", "<nul", also
// inside a command substitution. The command is read as bash reads it, so
// a here-document's body and delimiter, quoted or escaped text and longer
// names (nul.txt) stay as they are, and a command bash cannot read is left
// whole.
func nulRedirects(command string) string {
	if len(command) > maxNulSource || !strings.Contains(strings.ToLower(command), "nul") {
		return command
	}
	f, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(command), "")
	if err != nil {
		return command
	}
	type span struct{ from, to uint }
	var spans []span
	syntax.Walk(f, func(n syntax.Node) bool {
		r, ok := n.(*syntax.Redirect)
		if !ok || r.Word == nil {
			return true
		}
		switch r.Op {
		case syntax.Hdoc, syntax.DashHdoc, syntax.WordHdoc:
			return true
		}
		if strings.EqualFold(r.Word.Lit(), "nul") {
			from, to := r.Word.Pos().Offset(), r.Word.End().Offset()
			if from > 0 && to <= uint(len(command)) && strings.EqualFold(command[from:to], "nul") {
				spans = append(spans, span{from, to})
			}
		}
		return true
	})
	sort.Slice(spans, func(i, j int) bool { return spans[i].from > spans[j].from })
	for _, s := range spans {
		command = command[:s.from] + "/dev/null" + command[s.to:]
	}
	return command
}

// maxNulSource is the longest command read for redirections to nul: the
// parser nests as deep as the brackets do.
const maxNulSource = 64 << 10

// windowsBash reports whether commands run by bash on Windows: the shell
// that takes nul for a file name, where PowerShell and cmd do not.
func windowsBash(shell string) bool {
	base := strings.ToLower(shell[strings.LastIndexAny(shell, `\/`)+1:])
	return hostOS == "windows" && !powerShell(shell) && base != "cmd" && base != "cmd.exe"
}

// nulFiles lists the files named nul, in any case, in dirs (each once), as
// paths: what is there before a command runs.
func nulFiles(dirs ...string) map[string]bool {
	out := map[string]bool{}
	for _, dir := range uniqueDirs(dirs) {
		for _, name := range nulNames(dir) {
			out[filepath.Join(dir, name)] = true
		}
	}
	return out
}

// removeNewNulFiles removes the files named nul in dirs that were not
// there before, and lists them relative to root.
func removeNewNulFiles(root string, before map[string]bool, dirs ...string) []string {
	var gone []string
	for _, dir := range uniqueDirs(dirs) {
		for _, name := range nulNames(dir) {
			p := filepath.Join(dir, name)
			if before[p] {
				continue
			}
			if removeReserved(dir, name) == nil {
				gone = append(gone, Rel(root, p))
			}
		}
	}
	sort.Strings(gone)
	return gone
}

// nulNames are the names of the files in dir that are nul in any case.
func nulNames(dir string) []string {
	f, err := os.Open(dir)
	if err != nil {
		return nil
	}
	defer f.Close()
	ents, _ := f.ReadDir(-1)
	var out []string
	for _, e := range ents {
		if !e.IsDir() && strings.EqualFold(e.Name(), "nul") {
			out = append(out, e.Name())
		}
	}
	return out
}

func uniqueDirs(dirs []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, d := range dirs {
		if d == "" {
			continue
		}
		d = filepath.Clean(d)
		if !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	return out
}

// nulNote tells the model which nul files a command made were removed.
func nulNote(gone []string) string {
	if len(gone) == 0 {
		return ""
	}
	return "Removed " + strings.Join(gone, ", ") + ", made by output sent to nul: the shell is bash, so discard output with /dev/null, never nul.\n"
}
