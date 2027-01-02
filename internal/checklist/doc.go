// Package checklist is the locked checklist's pure part: the needs catalog
// (needs.txt), the classifier that tells a big task from a small one, the
// parser for the model's draft, Kyro's own floor list, the merge rules, the
// critic's and the auditor's prompts and replies, and the rendering. It has
// no state and imports nothing of Kyro's: internal/tools holds the list
// during a session (tools.State), and internal/agent runs the gates.
// docs/checklist.md is the design.
//
// # The API for the terminal and Kyro Desktop
//
// The UIs never change a list: they read a copy and render it. From a
// session (package tools):
//
//	l := state.Checklist()      // *checklist.List, a copy; nil when there is none
//	agent.DropChecklist(why)    // /checklist off: drops it and writes the session log
//
// On a list (this package):
//
//	c := l.Counts()             // must total, proven, open, blocked, for you, nice, left out
//	l.Render(checklist.Box)     // the plan box: the list as the user approves it
//	l.Render(checklist.Full)    // /checklist and workflow action status: every item with its status
//	l.Render(checklist.Block)   // the lines Kyro ends a reply with
//	l.Line()                    // one line: "9/24 must · 1 blocked · next AUTH.reset"
//	l.Next(n)                   // the next n open must items, in list order
//
// Item.Status is one of Open, Proven, Stale (proven, but something changed
// after the proof), Blocked, Skipped and ForYou (a user item, or one Kyro
// cannot check here). The copy state.Checklist returns has Stale already
// worked out, so a UI shows what Kyro's own gate would count.
//
// # What Kyro holds, and what the model may do
//
// The model writes a draft once (a ## Checklist section in its plan); Kyro
// parses it, puts back what it dropped and locks the result when the user
// approves the plan (or by itself where no one can answer). From then on the
// list lives in Kyro's memory, the session log and ~/.kyro/approvals, never
// in a project file, and only Kyro's own code sets a status. The model can
// prove an item (through verify, pictures, a file and line, a page it read),
// propose a change (applied only on the user's yes), or flag an item it
// cannot do here (the user agrees, or with no one to ask it is listed as
// blocked; never passed). Before the lock the user's own marks on the
// list they saw (Change it) are applied by Kyro (ParseMarks, ApplyMarks).
package checklist
