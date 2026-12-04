package commands

import (
	"strings"
	"testing"
)

// /plan finds out what the work needs before it asks: from a vague request
// in an empty folder as well as from a change to existing code. It looks
// up what can be looked up, asks only what the user decides, one question
// at a time and the most decisive first, and writes a short plan with the
// sources of its facts. Then approve_plan says what comes next.
func TestPlanGuidance(t *testing.T) {
	c := Load("", "")["plan"]
	body := c.Body
	for _, want := range []string{
		"You find out what the work needs and write a plan; you build nothing until the user approves it and chooses to build. Until then the only file you write is the plan, .kyro/plans/<name>.md, where <name> is a short kebab-case name for the work, and you change no code.",
		"An empty folder is a new project: there is no code to read, so the facts come from the request, what you look up (step 3) and the user's answers.",
		"A clear request in an existing project needs few questions or none; a vague one (\"a website for a hosting company\") needs the facts below.",
		"   - what it is for and who uses it;\n   - what it must do: pages, features, flows;\n   - how it must look and read: brand, style, content, language;\n   - its constraints: stack, where it runs or is hosted, integrations, performance, accessibility, how much time it may take;\n   - what done looks like.\n",
		"Look up what can be looked up instead of asking: the project's own files and code, and for a subject you need facts about (what hosting company sites usually offer: plans and pricing, domains, support, a status page, legal pages), web_search and web_fetch. Note where each fact came from.",
		"one question at a time (ask_user), with 2 to 4 options, a short description for each, and the one you recommend first and marked",
		"Ask each question as soon as you have it, before you write the plan: never keep one for the end or leave it open in the plan.",
		"Ask the most decisive first: what it is and for whom before colours. Use each answer before the next question.",
		"Never ask what the code, the request or an earlier answer already settles",
		"Stop when the rest has sensible defaults, and list those as defaults.",
		"   - ## Facts and decisions: each answer the user gave, each default you took, and each fact you looked up with its source (a file, or a page's address).\n",
		"   - ## Scope: what is in, and what is explicitly out.\n",
		"for a new project, the layout and what goes in each file.",
		"   - ## Tests: the fewest tests that cover each behaviour and each error once, and what each proves.\n",
		"one per line as - `command`: what it proves, in a few plain words.",
		"each failing now and passing once the work is done",
		"named here as - `sh .kyro/checks/<name>.sh`: what it proves; the builder writes it first in the build.",
		"Call approve_plan with plan_file and with `then` set to the next step you recommend: keep when the user asked only for a plan, even for big work or one ready to build, whatever else fits; otherwise workflow for bigger work or when the user asked for a workflow, now for a small change.",
		"Start a reviewer for the plan only if the user asks for one, and never a critic",
		"7. Do what approve_plan's result says: start the workflow, build it now, or end with the plan's path.",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("/plan lacks %q", want)
		}
	}
	for _, gone := range []string{"## Steps", "## Context", "## Decisions", "Kyro has it reviewed", ".kyro/checks/<name>.sh: it says", "Change no code.", "are all there is"} {
		if strings.Contains(body, gone) {
			t.Errorf("/plan still has %q", gone)
		}
	}
	names, shell := c.ToolNames()
	for _, n := range []string{"web_search", "web_fetch", "ask_user", "approve_plan", "write_file", "edit"} {
		if !names[n] {
			t.Errorf("/plan lacks the tool %s", n)
		}
	}
	if names["workflow"] || names["run_shell_command"] && strings.Join(shell, "|") != "git|ls" {
		t.Errorf("/plan only reads until the plan is approved: %v %v", names, shell)
	}
	for name, c := range Load("", "") {
		if strings.ContainsAny(c.Body+c.Description, "—–") {
			t.Errorf("/%s: no long dashes", name)
		}
		// approve_plan's argument is named as `then`, so it is not read as
		// afterwards.
		if strings.Contains(c.Body, " then set to") {
			t.Errorf("/%s names approve_plan's argument as a plain then", name)
		}
	}
}

// /build and /goal have the plan approved before the workflow starts from
// it, and plan it first when there is none.
func TestBuildAndGoalStartFromAnApprovedPlan(t *testing.T) {
	m := Load("", "")
	for name, wants := range map[string][]string{
		"build": {
			"to plan it, call workflow action start with only the goal (no plan_file, no checks): Kyro gives you the steps of /plan. Follow them; approve_plan's result says what comes next, and once it has you start the workflow, go on at step 5.",
			"4. Call approve_plan with plan_file and `then` set to workflow; it says so when the user already approved the plan as it is. Then do what its result says: to build it with a workflow, workflow action start with plan_file.",
		},
		"goal": {
			"4. Plan the work: workflow action start with only the goal (no plan_file, no checks) gives you the steps of /plan. Follow them, with the criteria under the plan's ## Checks, and call approve_plan with `then` set to workflow. Then do what its result says; to build it with a workflow, start it with plan_file and the goal: Kyro adds the agreed criteria to its checks and runs them on every verify, so none can be left out.",
			"5. Work through the phases as the workflow tells you, through to the final checks (built now: run verify after each change).",
		},
	} {
		for _, want := range wants {
			if !strings.Contains(m[name].Body, want) {
				t.Errorf("/%s lacks %q", name, want)
			}
		}
		// The user may choose to build it now or keep it: no command starts
		// a workflow whatever they chose.
		if strings.Contains(m[name].Body, "Once the user approves, start") {
			t.Errorf("/%s starts the workflow whatever the user chose", name)
		}
	}
}
