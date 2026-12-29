package skillimport

import (
	"errors"
	"fmt"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/product"
)

// Error is an import's failure in plain words, with its code (E1…E22) for
// tests and the screens.
type Error struct {
	Code, Text string
}

func (e *Error) Error() string { return e.Text }

// Code is an error's code ("" for one that is not an import's).
func Code(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

func fail(code, format string, a ...any) *Error {
	return &Error{Code: code, Text: fmt.Sprintf(format, a...)}
}

// The texts of §3.13, filled in.

func errUnknown(x string) *Error {
	return fail("E1", "Kyro cannot tell what %q is. Give a GitHub or GitLab link, a git address (https), a .zip or .skill file or link, npm:<package>, a folder, or claude:, pi: or dsh: and a name.", x)
}

func errHTTP() *Error {
	return fail("E2", "Kyro fetches only over https: use https://… instead of http://.")
}

func errSSH(x string) *Error {
	return fail("E3", "Kyro fetches over https only and cannot tell the https address of %s. Give the https link of the repository.", x)
}

func errCredentials() *Error {
	return fail("E4", "Leave the user name and token out of the link; git uses the sign-in it has saved.")
}

func errNothing(x, ref, path string) *Error {
	if ref == "" {
		ref = "the default branch"
	}
	if path == "" {
		path = "the top folder"
	}
	return fail("E5", "Nothing found at %s: check the link, the branch (%s) and the folder (%s).", x, ref, path)
}

// errSignIn: the host asked for a sign-in, which over https is what it
// answers for a repository that is not there as for a private one, so the
// likely typo comes first; the git command only where there is a terminal.
func errSignIn(host, repo string) *Error {
	if product.Get().ID == product.KyroDesktop.ID {
		return fail("E6", "Nothing found at %s: check the link for a typo. If the repository is private, Kyro uses the sign-in git has saved on this computer (%s asked for one); Kyro does not sign in for you.", repo, host)
	}
	return fail("E6", "Nothing found at %s: check the link for a typo. If the repository is private, Kyro uses the sign-in git has saved (%s asked for one); check that `git ls-remote %s` works in a terminal, then try again.", repo, host, repo)
}

func errTooBig(x, ref, path string) *Error {
	if ref == "" {
		ref = "main"
	}
	if path == "" {
		path = "skills/<name>"
	}
	return fail("E7", "%s holds more than 100 MB; Kyro imports at most 100 MB. Link the skill's own folder instead (…/tree/%s/%s).", x, ref, path)
}

func errSlow(x string) *Error {
	return fail("E8", "Fetching %s took longer than 3 minutes and was stopped. Try again, or link a smaller folder.", x)
}

func errNoCommit(short, x string) *Error {
	return fail("E9", "There is no commit %s in %s. Give the full 40-character commit, a branch or a tag.", short, x)
}

// errBadRef: a ref git must never be given (an option, odd characters).
func errBadRef(ref, x string) *Error {
	return fail("E9", "There is no branch, tag or commit %q in %s. Give the full 40-character commit, a branch or a tag.", cutLine(ref, 80), x)
}

// errFileTooBig: one file past the 20 MB a file may have.
func errFileTooBig(x, file string) *Error {
	return fail("E7", "%s has a file of more than 20 MB (%s); Kyro imports files of at most 20 MB.", x, file)
}

func errNoSkills(x string) *Error {
	return fail("E10", "No skills or plugin found at %s. Kyro looked for SKILL.md, skills/<name>/SKILL.md, .claude-plugin/plugin.json or marketplace.json, a Kyro plugin.json, a pi package (package.json with \"pi\"), and DeepSeek Harness skill folders.", x)
}

func errNoName(folder string) *Error {
	return fail("E11", "The skill in %s has no usable name: its name must be letters, digits and dashes.", folder)
}

func errNotImported(item, say string) *Error {
	return fail("E12", "%s is not imported: %s.", item, say)
}

func errOffline(host string) *Error {
	return fail("E13", "Cannot reach %s: check the connection, then try again.", host)
}

func errModelHeadless() *Error {
	return fail("E14", "This link did not come from the user and no one can be asked here, so Kyro does not install it. Give the user the link to add.")
}

// errModelSource: a link the model found itself that names a variable or
// a shared folder, which Kyro never looks at (no question either).
func errModelSource() *Error {
	return fail("E14", `This link did not come from the user and names a variable ($…) or a shared or device path (\\host\…), which Kyro never opens for a link the model found. Give the user the link to add.`)
}

func errHeadless(link string) *Error {
	return fail("E15", "Installing needs a yes and no one can answer here: run `kyro skill add %s` in a terminal, or add -y.", link)
}

// errHeadlessDo is E15 for a kyro skill command other than add (update,
// remove, rollback, programs on, link): what it does needs a yes and no
// one can answer.
func errHeadlessDo(what, command string) *Error {
	return fail("E15", "%s needs a yes and no one can answer here: run `kyro skill %s` in a terminal, or add -y.", what, command)
}

func errUntrusted() *Error {
	return fail("E16", "This folder is not trusted yet, so it cannot have skills of its own. Trust it first (Kyro asks when you open it), or install for yourself without --project.")
}

func errNoGit() *Error {
	return fail("E18", "git is not installed, and importing from a link needs it. Install Git for Windows (https://git-scm.com), then try again.")
}

func errDsh(x string) *Error {
	return fail("E19", "%s is a DeepSeek Harness plugin (program code for DeepSeek Harness) with no skills in it; Kyro cannot run it.", x)
}

func errPiExtension(x string) *Error {
	return fail("E20", "%s is a pi extension (TypeScript code for pi) with no skills in it; Kyro cannot run it.", x)
}

func errInUse(name, program string) *Error {
	if program == "" {
		program = "a program"
	}
	return fail("E21", "%s is in use by another program (%s, from Kyro Desktop or another session), so Windows will not let Kyro replace its folder. Close it or turn the plugin's programs off there, then try again. Nothing was changed.", name, program)
}

func errSubagent() *Error {
	return fail("E22", "Only the main conversation installs skills, and not in a read-only turn: say which link to add in your report or reply.")
}

// shown is a link as the lines name it: github.com/o/r for a clone URL.
func shown(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(strings.TrimPrefix(s, "https://"), "http://")
	return strings.TrimSuffix(strings.TrimSuffix(s, "/"), ".git")
}

// notAPlugin is kyro plugin add's error for a source that is no Kyro
// plugin: what it is instead, and that kyro skill add imports it.
func notAPlugin(src, kind string) error {
	what := map[string]string{
		"claude-plugin": "a Claude Code plugin", "claude-marketplace": "a Claude Code marketplace", "pi-package": "a pi package",
		"dsh-bundle": "a DeepSeek Harness plugin", "dsh-index": "a DeepSeek Harness plugin index", "skill": "a skill",
		"skill-collection": "a folder of skills", "flat-skills": "a folder of skills",
	}[kind]
	if what == "" {
		return fmt.Errorf("%s is not a plugin: it has no plugin.json", src)
	}
	return fail("E10", "%s is not a Kyro plugin: it is %s. Add it with kyro skill add %s: its skills come as they are, and its hooks and MCP servers stay off until you say yes.", src, what, src)
}

// NotAPluginAt is kyro plugin add's error for a folder with no Kyro
// plugin in it: what it holds, when Kyro can import that.
func NotAPluginAt(src, dir string) error {
	lay, err := Detect(dir, nil)
	if err != nil {
		return fmt.Errorf("%s is not a plugin: it has no plugin.json", src)
	}
	return notAPlugin(src, lay.Kind)
}
