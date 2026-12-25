package agent

import (
	"strings"
	"testing"
)

// What the main prompt says about finishing with verify, scratch files,
// work outside the project, git, and passing a change to a running agent.
func TestPromptGuidance(t *testing.T) {
	p := SystemPrompt(t.TempDir(), "/bin/sh", "", "", "", nil, "")
	for _, want := range []string{
		"- The project's checks (its build, tests and linter) must pass after your last change. Run them with verify, not in the shell; while you work, run single tests in the shell as you like, but the last run before your reply is verify. A verify that passed after your last change counts; where the project has checks, Kyro also runs them after your reply and gives you any failure. A check that already failed before your change is not yours to fix unless asked: show it fails the same on the last commit (try_checks where head) and say so. Test a page with forms or buttons with browser.\n",
		"- Keep replies short and plain: what changed, the evidence (see Before you finish), and anything not done.\n",
		"- Scratch work (throwaway copies, experiments) goes under $KYRO_TMP, never /tmp or elsewhere outside the project. ",
		`For a scratch folder, name it as its own statement: d="$KYRO_TMP/<what it is for>"; mkdir -p "$d" (Kyro then knows every path under it; a random mktemp name makes it ask). Python: tempfile.mkdtemp(dir=os.environ["KYRO_TMP"]). Kyro clears old scratch files itself: you need not clean up; if you do, remove only what you made, by its exact name, never by pattern or age.`,
		"- Change nothing outside the project and $KYRO_TMP unless the request needs it: no system files (/etc, /usr), other folders, global settings (git config --global, shell profiles, ~/.ssh/config) or installs (sudo, apt, brew, or pip and npm outside the project's own environment). When something outside blocks the task, work around it inside the project if you can, and tell the user what to change and why.\n",
		"- Commit, push, stash, branch or change git settings only when the user asks. Work the user left uncommitted is theirs: never commit, stash or discard it on your own, and never offer to as part of other work; say it is there. To commit, push, open a pull request or tag, load the git skill (skill tool) first and follow it.\n",
		"- Ask the user only when the code and sensible defaults cannot decide it, and then with ask_user and the choices, never by asking them to type a phrase. If the user declines an action, do not reach the same effect another way: ask or stop.\n",
		"- To pass a change to a running agent, use jobs tell with its number; it reads it at its next step. When the user asks you to stop something, stop exactly that",
		"- Never stop, restart or work around a program you did not start: a port in use is another program's, so use another port. Serve on $KYRO_PORT, a free port (browser URLs take it too). When an action is refused or access is denied, say so; never get around it (a scheduled task, runas, another user, a service). Never change a user account, or press keys or click on the desktop for the user (a permission prompt too).\n",
	} {
		if !strings.Contains(p, want) {
			t.Errorf("the main prompt lacks %q", want)
		}
	}
	for _, gone := range []string{
		"by itself and tells you if they fail",
		"Run verify yourself only to check something specific",
		"remove it when done",
		"the checks that passed,",
		"chain is unknown after the chain's ';'",
	} {
		if strings.Contains(p, gone) {
			t.Errorf("the main prompt still says %q", gone)
		}
	}
	// The outside rule comes right after the scratch rule.
	if i, j := strings.Index(p, "- Scratch work"), strings.Index(p, "- Change nothing outside"); i < 0 || j < i || strings.Count(p[i:j], "\n- ") != 0 {
		t.Error("the rule on changes outside the project follows the scratch rule")
	}
	if strings.ContainsAny(p, "—–") {
		t.Error("no long dashes in the prompt")
	}
	// A builder, who works on its own, is told the same in its role.
	if !strings.Contains(rolePrompts["builder"], "Stop only programs you started (a port in use: take another), never change a user account or press keys or click on the desktop for the user, and report access denied as it is.") {
		t.Error("the builder's prompt lacks the rule on programs it did not start")
	}
}

// What to do with a message the user writes during the turn, and with
// problems the language server lists after a change, comes with them, not
// in the main prompt.
func TestRulesSentInTheirSituation(t *testing.T) {
	n := inboxNote([]string{"how is it going?"})
	for _, want := range []string{"A question: answer it first, in a short text reply", "then carry on with the task. A change to the task: follow it."} {
		if !strings.Contains(n, want) {
			t.Errorf("the note lacks %q: %s", want, n)
		}
	}
	p := SystemPrompt(t.TempDir(), "/bin/sh", "", "", "", nil, "")
	for _, gone := range []string{"The user may write while you work", "problems from the language server"} {
		if strings.Contains(p, gone) {
			t.Errorf("the main prompt still says %q", gone)
		}
	}
}

// Reviewers, critics and explorers write throwaway scripts in scratch,
// leave the clearing of old scratch to Kyro, and the critic plants its bugs
// in one try_checks call.
func TestRolePromptGuidance(t *testing.T) {
	const scripts = "You cannot change project files; write throwaway scripts under $KYRO_TMP with write_file and fix them with edit."
	const clearing = "Kyro clears old scratch files itself: remove only what you made, by its exact name, never by pattern or age."
	for _, role := range []string{"reviewer", "critic", "explorer"} {
		text := rolePrompts[role]
		if !strings.Contains(text, scripts) {
			t.Errorf("%s lacks %q", role, scripts)
		}
		for _, gone := range []string{"You cannot edit files.", "You cannot edit project files.", "when you are done"} {
			if strings.Contains(text, gone) {
				t.Errorf("%s still says %q", role, gone)
			}
		}
	}
	if r := rolePrompts["reviewer"]; !strings.Contains(r, "never in /tmp or the project folder. "+clearing+" Write each command") {
		t.Errorf("reviewer: %s", r)
	}
	c := rolePrompts["critic"]
	if !strings.Contains(c, "(keep short output in variables). "+clearing+" Write each command") {
		t.Errorf("critic, on scratch: %s", c)
	}
	if !strings.Contains(c, "a round of planted bugs is worth doing once: one try_checks call with variants (each a small exact old_string/new_string change in the code), never copies and scripts of your own.") || strings.Contains(c, "not again and again") {
		t.Errorf("critic, on planted bugs: %s", c)
	}
}

// Every subagent can wait for, read and stop its own jobs.
func TestSubagentsHaveJobs(t *testing.T) {
	if !subagentTools["jobs"] {
		t.Fatal("jobs is a subagent tool")
	}
	for _, role := range []string{"builder", "reviewer", "critic", "explorer"} {
		if !(&Agent{sub: role}).mayUse("jobs") {
			t.Errorf("a %s cannot use jobs", role)
		}
	}
}

// The prompt offers no way out of proving the work: no "or none", no
// promise that Kyro checks a project that has no checks, no "leave checks
// out". Its block before the end says how to finish, and the reply ends
// with what proved it, or "Not verified:" and why.
func TestPromptHasNoOptOut(t *testing.T) {
	p := SystemPrompt(t.TempDir(), "/bin/sh", "", "", "", nil, "")
	for _, gone := range []string{"or none", "without one, Kyro runs the checks", "leave checks out", "Kyro shows its own run"} {
		if strings.Contains(p, gone) {
			t.Errorf("the prompt still offers a way out: %q", gone)
		}
	}
	for _, want := range []string{
		// The harness's trivial rule, and verify proves it: what the
		// harness accepts as proof is what the rule asks for.
		"\n# Before you finish\nFor any change beyond docs, comments or a line or two in one file:\n1. Prove it with verify: give it as checks commands that use what you built as the user will and compare the output (python app.py 2 3 | grep -qx 5; curl -fsS localhost:$KYRO_PORT/ | grep -q '<text>'). Start a server or app first with run_shell_command is_background; never give it to verify.\n",
		"2. A screen: screenshots at 1280×800 and 390×844 of every page and state asked for, after clicking through the main flow",
		"A desktop program (tkinter, pygame, Electron, WPF; not a web page or browser game): start it with is_background, then screenshot with window.",
		// One rule for the end of the reply: the evidence, then <next>.
		"3. Last, before the <next> line and with nothing after it: \"Checked:\" with each command and what it printed, each screenshot by its number and what it showed; or \"Not verified:\" and why.\n",
	} {
		if !strings.Contains(p, want) {
			t.Errorf("the prompt lacks %q", want)
		}
	}
	// Right before the rule on the end of the turn, the last thing said.
	if i, j := strings.Index(p, "# Before you finish"), strings.Index(p, "# The end of your turn"); i < 0 || j < i || strings.Count(p[i:j], "\n# ") != 0 {
		t.Error("the finish block comes right before the end of the turn")
	}
	if strings.Contains(p, "End your reply with") || strings.Contains(p, "Keep replies short and plain. End with") {
		t.Error("one rule says how a reply ends")
	}
	for _, role := range []string{"reviewer", "critic"} {
		if !strings.Contains(rolePrompts[role], "For a change with a screen, take screenshots at both widths (1280×800 and 390×844) and compare them with the request.") {
			t.Errorf("the %s is not told to look at the screen", role)
		}
	}
}

// A reply says it is not verified as the rule words it: "Not verified:"
// and why, or a line that starts so. The words inside a sentence about
// the work's subject do not end the turn.
func TestNotVerifiedSaid(t *testing.T) {
	for reply, want := range map[string]bool{
		"Not verified: Python is not installed here.":                true,
		"Done. Not verified: the narrow shot could not be taken.":    true,
		"Checked: sh app.sh printed 42.\n**Not verified** the phone": true,
		"Unverified: no browser here.":                               true,
		"Done. Not verified.":                                        true,
		"Fixed login for unverified users.":                          false,
		"Users whose email is not verified are now blocked.":         false,
		"Done.": false,
	} {
		if got := notVerifiedSaid(reply); got != want {
			t.Errorf("notVerifiedSaid(%q) = %v, want %v", reply, got, want)
		}
	}
}
