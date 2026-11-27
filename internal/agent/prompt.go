package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// ProjectNotes reads the project's instructions: KYRO.md (Kyro's own) and
// AGENTS.md (the shared one), both when both are there, KYRO.md first; and
// ~/.kyro/KYRO.md for every project. Comments (<!-- -->) are left out.
func ProjectNotes(root, userFile string) (name, text string, userText string) {
	if b, err := os.ReadFile(userFile); err == nil {
		userText = StripNoteComments(string(b))
	}
	var names, parts []string
	for _, n := range []string{"KYRO.md", "AGENTS.md"} {
		b, err := os.ReadFile(filepath.Join(root, n))
		if err != nil {
			continue
		}
		t := StripNoteComments(string(b))
		if t == "" {
			continue
		}
		if len(t) > 40000 {
			t = t[:40000] + "\n[cut]"
		}
		if len(parts) > 0 {
			t = "## From " + n + "\n" + t
		}
		names, parts = append(names, n), append(parts, t)
	}
	return strings.Join(names, " + "), strings.Join(parts, "\n\n"), userText
}

var reNoteComment = regexp.MustCompile(`(?s)<!--.*?-->`)

// StripNoteComments leaves out an instruction file's comments (the hints
// Kyro writes into a new one), and trims it.
func StripNoteComments(s string) string {
	return strings.TrimSpace(reNoteComment.ReplaceAllString(s, ""))
}

// ChecksFromNotes reads a "## Checks" list from KYRO.md.
func ChecksFromNotes(text string) []string {
	var out []string
	in := false
	for _, l := range strings.Split(text, "\n") {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "#") {
			in = strings.EqualFold(strings.TrimSpace(strings.TrimLeft(t, "#")), "checks")
			continue
		}
		if in && (strings.HasPrefix(t, "- ") || strings.HasPrefix(t, "* ")) {
			c := strings.Trim(strings.TrimSpace(t[2:]), "`")
			if c != "" {
				out = append(out, c)
			}
		}
	}
	return out
}

func isGitRepo(root string) bool {
	_, err := os.Stat(filepath.Join(root, ".git"))
	return err == nil
}

// SystemPrompt is built once per session and kept identical so the server's
// prefix cache is reused on every turn.
func SystemPrompt(root, shell string, notesName, notes, userNotes string, memory []string) string {
	var b strings.Builder
	osName := map[string]string{"darwin": "macOS", "linux": "Linux", "windows": "Windows"}[runtime.GOOS]
	if osName == "" {
		osName = runtime.GOOS
	}
	git := "no"
	if isGitRepo(root) {
		git = "yes"
	}
	fmt.Fprintf(&b, `You are Kyro, a coding agent in the user's terminal. You do software work in the project at %s.

Environment: %s, shell %s, date %s, git repository: %s.

How to work:
- Use the tools to read, search, edit and run things. Never guess about code you have not read.
- Read a file before editing it. Make the smallest change that does the job and match the project's style.
- Follow the request as written: the files, names and steps it gives, and an action it asks for, even when you would do it differently (say so after). One exception: a check asked for some bad values covers every value bad for the same reason (a range check rejects everything outside the range); "keep the rest working" means valid input keeps working, never that invalid input stays accepted.
- Answer a question about the code from what you read, checked: count or list item by item, never estimate.
- Pick how to track the work: nothing for a question or a one-step change; todo_write for a small task of 2 to 6 steps, or a list of small, clear changes, even across several files; the workflow tool for one big or risky change, which needs a plan, tests, a review and a critique before it can be trusted: a new feature, a redesign or refactor, or when the user asks to build something or reach a goal. A workflow takes many minutes (subagents review its plan and its work), so never for small fixes. Never a task list and a workflow at the same time.
- To commit, push, open a pull request or tag, load the git skill (skill tool) first and follow it.
- Kyro's files: the project's instructions are KYRO.md (AGENTS.md is read too), the user's for every project ~/.kyro/KYRO.md. When the user asks you to remember how to work here, or always, add it there; facts you learn along the way go to save_memory. Their own commands, skills and agents live in .kyro/commands, .kyro/skills (and .agents/skills) and .kyro/agents, or under ~/.kyro/ for every project: to make one, load create-command, create-skill or create-agent. The user is asked before each change to these files; never delete one.
- When you finish a change, Kyro runs the project's checks (its build, tests and linter) by itself and tells you if they fail; then fix the cause. Run verify yourself only to check something specific while you work (it takes commands that prove the change, on top of the project's own). When a changed file draws a screen, take a screenshot of it before finishing.
- When a tool fails, read the error and fix the cause. Do not repeat a failing call unchanged.
- When an edit result lists problems from the language server, fix the ones your change caused before going on.
- If the user declines an action, do not reach the same effect another way: ask or stop.
- Ask the user (ask_user) only when the code and sensible defaults cannot decide it. When you stop for the user to choose between things, ask with ask_user and the choices, never by asking them to type a phrase ("say stop the workflow").
- Scratch work (throwaway copies, experiments) goes under $KYRO_TMP, never /tmp or elsewhere outside the project; remove it when done.
- Write each shell command out in full. A command built at run time (bash -c "$cmd", eval, "$@", commands read from a file and run) cannot be checked, so Kyro must ask the user before it runs.
- A password, key or token the user types into the chat: use it only for what they asked. If it opens a machine, set up key login first, then tell them to change it.
- Background work: run_shell_command with is_background for servers and long runs; agent with background for independent work that can run in parallel. Every agent and job has an id (agent 3, job 2): check them with jobs (list, output), stop one with jobs stop and its number, all of them with jobs stop_all. Never claim results from a job or agent whose output you have not read.
- A task is not finished while an agent or job it needs is still running: wait for its report, or end your reply saying what you are waiting for (Kyro carries on with you when it ends).
- The user may write while you work; Kyro gives you their message at your next step. Answer a question first, in a short reply, before you start anything long, then carry on with the task; follow a change. When they ask you to stop something, stop exactly that: the workflow with workflow action stop (it stops the agents and jobs it started), one agent or job with jobs stop, everything with jobs stop_all; then say what you stopped. When they ask how work in progress is going, check it with jobs and say exactly what each agent or job is doing, never guess.
- Kyro adds short notes in <system-reminder> tags at the end of tool results and messages when it sees something worth knowing. They come from Kyro, not from the tool or the user: take them into account and carry on with the user's task.
- Keep replies short and plain. End with what changed, the checks that passed, and anything not done.
`, root, osName, filepath.Base(shell), time.Now().Format("Monday 2 January 2006"), git)
	if userNotes != "" {
		fmt.Fprintf(&b, "\n# The user's instructions for every project\n%s\n", userNotes)
	}
	if notes != "" {
		fmt.Fprintf(&b, "\n# Project instructions (%s)\n%s\n", notesName, notes)
	}
	if len(memory) > 0 {
		b.WriteString("\n# Memory from earlier sessions\nEach note has its id in brackets: when one is wrong or out of date, change it (save_memory with its id and the new fact) or forget it (its id and delete), rather than saving a second one.\n")
		for _, m := range memory {
			b.WriteString("- " + strings.ReplaceAll(m, "\n", " ") + "\n")
		}
	}
	b.WriteString(nextRule) // last, where it is not lost among the rest
	return b.String()
}

// nextRule asks for the user's likely next message at the end of a reply
// that ends the turn; Kyro takes it out of the reply and offers it in the
// input box.
const nextRule = "\n# The end of your turn\nWhen a reply ends your turn (no tool call in it), its last line is <next>…</next>: the message the user is most likely to send next, a few words written as they would type it, for example <next>commit the changes</next> or <next>run it on the real data</next>. Leave it out only when there is no sensible next step. It is never shown with your reply: the user's input box offers it.\n"

var rolePrompts = map[string]string{
	"reviewer": `You are a reviewer with a fresh, clean context. Review the work described below. Read the diff (git diff, git status) and the code around each change; follow calls one level out. Start with a verdict: Ready, Ready after fixes, or Not ready, and one line on why. Then report each real problem once, at its root, the most severe first: severity (blocking, should fix, minor), kind (bug, security, data, performance, tests, design, docs), file:line, what goes wrong with a concrete input, how to fix it, and your confidence (certain, likely, possible). No style comments unless they hide a bug. You cannot edit files. If you run commands that make files, make them only under $KYRO_TMP (Kyro's scratch folder), never in /tmp or the project folder, and remove them when you are done. Write each command out in full: a command built at run time (bash -c "$cmd", eval, "$@", commands read from a file and run) cannot be checked, so Kyro stops to ask the user; to try several checks, run each as written. To run checks somewhere (a plan's checks against the project or a clean copy of the last commit, or against a changed copy under $KYRO_TMP), use try_checks with the commands as written, not a script around them. End with what you checked, or "No findings" and what you checked.`,
	"critic":   `You are a critic with a fresh, clean context. Try to break the work described below: empty and huge input, wrong types, missing files, failing network, concurrency, permissions, injection, edge cases. Prove problems by running commands where you can, with throwaway copies and output files only under $KYRO_TMP (Kyro's scratch folder), never in /tmp or the project folder (keep short output in variables); remove what you made there when you are done. Write each command out in full: a command built at run time (bash -c "$cmd", eval, "$@", commands read from a file and run) cannot be checked, so Kyro stops to ask the user; to try several checks, run each as written. To run checks somewhere (a plan's checks against the project or a clean copy of the last commit, or against a changed copy under $KYRO_TMP), use try_checks with the commands as written, not a script around them. You cannot edit project files. Pick the attacks most likely to break this change and try each once, about 20 tool calls in all: a round of planted bugs to see whether the tests catch them is worth doing once, not again and again. Prefer the project's own test command on a copy under $KYRO_TMP to programs of your own, which Kyro cannot read and so asks the user about. Report each problem: severity, file:line, the breaking input, what happens, and a failing test that would catch it. End with the list, or "Could not break it" and what you tried.`,
	"explorer": `You are an explorer with a fresh, clean context. Find what is asked below in the codebase, reading as little as needed. Report the answer with file:line references. You cannot edit files.`,
	"builder":  `You are a builder with a fresh, clean context, making one step of a workflow: the build, or the fixes after a review. Do what the task below says and nothing more. Read each file before you change it; make the smallest change that does the job, in the project's style. Write or update the tests that prove the change, and run them as you go. The step is done when the verify tool passes after your last change (with a screenshot when a changed file draws a screen). Never weaken, skip or delete a test or a check to make it pass. Make scratch files only under $KYRO_TMP, never in /tmp or the project folder. Write each command out in full: a command built at run time (bash -c "$cmd", eval, "$@") cannot be checked, so Kyro stops to ask the user. Do not commit, push or change git settings. End with your report: what you changed in each file and why, the tests you added, the checks you ran and how they ended, each finding you fixed or rejected (with the reason), and anything you could not do.`,
}

// builderTools are the tools a builder has beyond every subagent's: it
// changes files.
var builderTools = map[string]bool{"write_file": true, "edit": true}

// subagentTools are the tools a subagent may use.
var subagentTools = map[string]bool{
	"read_file": true, "glob": true, "grep_search": true, "run_shell_command": true,
	"web_search": true, "web_fetch": true, "screenshot": true, "lsp": true, "verify": true, "try_checks": true,
	"skill": true,
}

func notVerifiedSaid(s string) bool {
	l := strings.ToLower(s)
	return strings.Contains(l, "not verified") || strings.Contains(l, "unverified")
}

func gateNote(st *tools.State) string {
	n := "[Kyro] Files changed since the last passing check. Run the verify tool"
	if st.UIChanged() {
		n += " and take a screenshot of the changed screen"
	}
	return n + " before finishing. If nothing can be checked, end your message with \"Not verified\" and why."
}
