# Locked checklist

For a big task, Kyro makes a list of everything the work needs before the first change. That includes what you asked for and what the work needs even though you did not ask. Kyro locks the list and does not call the work done until each item is proven. You never have to ask for it.

This page has two parts. **Part 1** is for you and says what you will see. **Part 2** is the build spec, as the core is built. The needs catalog is data, in [`internal/checklist/needs.txt`](../internal/checklist/needs.txt).

---

## Part 1: what you see

### When it turns on

Kyro turns the checklist on by itself for three kinds of big task:

- **building something:** "build me a full website with an admin dashboard";
- **setting something up:** "build me a full LXC, updated, with Jellyfin on it"; "set me up a Postgres server, fully updated";
- **fixing a problem whose cause you don't know:** "fix my Windows issue, I don't know what it is"; "my nightly backup stopped working and I don't know why".

It also turns on for any plan that changes 8 files or more, and for `/build` and `/goal` when the work is one of those three kinds (a small goal keeps its own criteria only).

It stays off for questions, small edits, ordinary bug fixes and single jobs on a machine ("install docker", "configure nginx to add gzip", "deploy the fix to the server"). On those it adds nothing: no extra step and no extra text to the model.

### What happens

1. **The model plans, and the list is built with the plan.** Kyro gives the model a starting list for that kind of work, taken from the catalog; a website with log-in, for example, gets password hashing, rights checks, error pages and pictures at phone width. The model fits it to your project and adds what you asked for. If the model does not know how something is done, it searches the web and reads the pages first. Anything it still doesn't know becomes an item of its own: *"find out how X works on this version"*.
2. **A fresh reviewer looks for what is missing.** It can only add items, never remove them, in one round; the plan box says "Checking the checklist for anything missing…" while it runs.
3. **You see the list with the plan.** It is grouped into what you asked for, what the work needs, the nice-to-haves (one line), what was left out and why, and what Kyro assumed (for example: *"no email: the admin resets passwords"*). To take an item out or move it, choose **Change it** and name it ("remove AUTH.mfa", "make UI.a11y nice"), or press `c` in the terminal's box to mark items one by one. Kyro applies what you name itself: an item you do not name stays, whatever the model rewrites. **Approving the plan locks the list.**
4. **While the work runs**, the sidebar shows `CHECKLIST 9/24 must · next AUTH.reset`. In Kyro Desktop, the Work tab has a Checklist section. `/checklist` shows the whole list.
5. **Each item is ticked only when it is proven:**
   - a test or command of its own that passes after the last change (the project's own tests prove only that they pass, and one command proves at most two items);
   - whole-page pictures that were reviewed;
   - a file and line written in this work that says or does it (a line that only says "done" proves nothing);
   - for anything researched, a page that was really read.
   
   The model's word is never enough, and a check script an item runs cannot be changed once it proved it.
6. **At the end**, Kyro reruns the commands itself. A fresh auditor then checks each item against the result and ignores the ticks. The reply ends with Kyro's own line, for example:
   `Checklist (Kyro): all 24 must items proven after the last change; a fresh audit agreed.`
   If anything is still open, the line names it: `Not proven: AUTH.reset. Blocked: LXC.fw (left for you: needs your router).` An auditor that checked only some items is reported as `Audit: partial: 12 of 24 items checked`, never as agreed.

### Changing a locked list

The model cannot edit, delete or weaken any item, whatever tool it uses. It can only *propose* a change, and the change applies only if you say yes. If an item cannot be done here, the model says so and you choose: leave it for you (it is listed as blocked) or keep trying. With no one to ask, the model's word lists it as blocked, for at most a third of the must items. A blocked item is never passed quietly.

### When the model misbehaves

Kyro, not the model, runs the process. In each of these cases it falls back to something that still works:

- the model writes a broken or empty list;
- it skips planning;
- it tries to change the list;
- it keeps failing on one item;
- it never proves anything.

Kyro uses its own catalog list, keeps its reminders to a fixed number, and in the end stops with a plain account of what is left. See §2.13 for each case.

### Turning it off, and headless runs

- Settings › **Locked checklist for big tasks** turns it off; so does `"checklist": "off"` in settings.json.
- `/checklist off` drops the current list (Kyro Desktop: Drop list), and its checks leave a running workflow.
- Saying "no checklist" in a request skips it for that request.
- In `kyro -p`, `/bench` and other runs with no one to answer, the list locks by itself. In those runs a proposal can only add an item (as nice); nothing else changes, and every proposal is listed at the end.

---

## Part 2: the build spec

This part describes the core as it is built on the `checklist` branch: `internal/checklist` (pure), `internal/tools/checklist.go` (the list during a session), `internal/agent/checklist.go` (the gates), and the hooks named in §2.15. The terminal and Kyro Desktop presentation (§2.15, last rows) is still to build, on the API in §2.21. The first version of this page was reviewed at `7d81c95e` ("Not ready": 5 blocking, 17 should-fix, 13 minor findings); §2.0 says where each finding is fixed.

### 2.0 Decisions

**Kept from the first version:**
- Kyro holds the list, never a project file, and only Kyro's code sets a status.
- Kyro's own catalog list (the floor) is the fallback at every step.
- The model's draft gets at most 3 `approve_plan` calls.
- One critic, which only adds, for at most 2 rounds.
- Proofs are checked by Kyro; holds are bounded at 2, then a clear stop.
- One fresh audit that never sees the statuses.
- A research rule with sources that were really read.

**What the review changed** (finding number → where it is fixed):

| # | Finding | The fix | Where |
|---|---|---|---|
| 1 | The trigger reads one turn, misses fixes without a fix verb, and fires on small code tasks | Shapes stick for 3 of the user's messages; strong fix = system word **and** (unknown cause, an error code or a symptom); a code word (test, build, typo, migration…) keeps a fix weak; build/make/create count for ops only with a machine after them; weak shapes never draft a list at the plan; a plan's Goal needs no build verb; 32 developer prompts in a negative test | §2.1, `detect.go`, `TestClassifyDeveloperPromptsNotStrong` |
| 2 | Item commands get around the permission check | At the lock each must command is judged as `run_shell_command` would be (`Env.JudgeCheck`): only one the mode lets run without asking, that leaves, changes the system, stops or deletes nothing, is **held** (runs in every verify and in Kyro's rerun). Others are proven only by a verify call that names them, which the permission check judges. The box shows every must command | §2.7, `TestItemCmdHeldOnlyWhenJudged` |
| 3 | A second plan replaces a locked list | While a list is active and not done, a new lock keeps every old item by ID, as it is, and only adds | §2.7, `TestSecondPlanKeepsLockedItems` |
| 4 | The audit cannot keep an item open | A reopened item keeps `ReopenedAt` and the sha of its command and the project files it names; a pass of the same command on the same files does not prove it again | §2.11, `TestAuditReopenNeedsChange`, `TestAuditReopens` |
| 5 | Silent pass on a question, or on a turn with no change | A question skips only the holds; the block is always appended while an active list is not done (once per change of it); the gate arms on "changed since this list's last clear stop" | §2.11, `TestQuestionStillGetsTheBlock` |
| 6 | How item commands are held | Held commands are computed from the list: `agreedChecks` adds them whatever proved the work before (so a build done now keeps them after its first pass), `adoptPlanChecksLocked` adds them the way it adds goal criteria, and a flagged, skipped or user item's command leaves the workflow's checks (`syncHeldLocked`) | §2.7, `TestHeldSurvivesProofAndFlagDrops`, `TestHeldInWorkflowChecks` |
| 7 | The check-script lock covers only `.kyro/checks/` | M1 asks for anything longer than a short command as a `.kyro/checks/` script (which the workflow's lock holds); in a build done now the audit reads what each command runs, and an audit-reopened item counts again only after its command or files change. The §2.13 row says exactly that | §2.8 |
| 8 | Proof kinds can be weakened in the draft | Before the user has seen the list, a catalog item keeps the stronger proof (cmd > run > shot > code > user); user items are counted apart and never make "all proven" | §2.4 rule 4, `TestTierAndProofRestored`, `TestRenderCounts` |
| 9 | Facts cross shapes | A fact pulls a group only when the group belongs to a shape found; `orders?` narrowed; `when` takes `a\|b` and `!x`; `exposed` pulls PRX and cancels the "LAN only" assumptions | §2.16, `TestFloorFactsStayInTheirShape`, `TestExposedAssumption` |
| 10 | Web off is only `env.Web == nil` | Two failed web calls in a session also count as off; find-out items then become the user's, "not researched" | §2.6, `TestWebOffAfterTwoFailures` |
| 11 | src on a cmd item has no proof path | `prove` takes a page address for any kind; a source counts only if web_fetch read it this session and it is on the public web; find-out items are `code, src` | §2.9, `TestProveRunPicturesCommandCodeAndSrc` |
| 12 | `subagentSlots(RoleJudge)` always fails | The audit checks `SubagentsFixed()` and `Subagents()` | §2.11, `TestAuditSkippedNoHelpers` |
| 13 | BlockGoal ends /goal's persistence | With a goal active, open items go on in its automatic turns (contPrompt names them); the goal is blocked only for blocked items | §2.11 |
| 14 | "Change it" fights the user | After the user has seen the box: no critic, nothing put back (a missing floor item is "Left out: X (you asked)"), tiers stand, and an unreadable section keeps the list they saw | §2.4, `TestSeenChangesStand` |
| 15 | The restore point can come after changes | Gate B locks the floor at the **first** counted change (no refusals before it), then M6; a before item proven after the first change is "made after the first change" in the block; the call M6 refused, sent again, is not counted as that first change | §2.1, §2.9, `TestBeforeNudgeOnceAndResend` |
| 16 | The critic's role conflicts with its task | The critic is one completion on the helper model with no tools and its own short role; both rounds within 3 minutes | §2.5, `TestCriticFallbacks` |
| 17 | A second plan review | The plan review hashes the plan without its Checklist section | §2.3 |
| 18 | The research line depends on guides | The verify tail gives it, once per item, when the item's command fails twice with the same first error line | §2.6, `TestResearchLineAfterTwoSameFailures` |
| 19 | R1 on "updated" | R1 fires only on latest, newest, most recent or current version; LXC.service and SVC.pkg have src | §2.6, `TestFindTriggers` |
| 20 | Common checklist formats are unreadable | The parser reads `[ ]`/`[x]`, bold or backticked IDs, numbered lines, a colon after the ID, and "left out" / "left-out" as one tag | §2.3, `TestParseTolerant` |
| 21 | The catalog can push a reboot | M3, M5: never reboot, stop a service or cut over without ask_user; if you cannot ask, flag it. O.boot is for a new machine; on this computer it is O.bootme, a user item | §2.14, needs.txt |
| 22 | The acceptance runs cannot be done | The prompts, where the tasks go, the scoring rule and the binary's name are in §2.18 | §2.18 |
| 23 | A run item's command becomes its Cmd | It goes into Evidence; `Cmd` is only the locked command | §2.9 |
| 24 | `Verdict.ReadOnly` | Cut: local reads never count as a change (only the system, stop, delete and leave flags do), and in host mode a command counts unless its category is read. No permission change | §2.1 |
| 25 | Notes files count as changes | A file whose name ends in `notes.md` or `notes.txt` is no change for staleness, gate B or M6; a code item is stale only when its file no longer holds the line it was proven by | §2.9 |
| 26 | Over-broad build items | U.cfg only with a backend, log-in, data, API or admin; U.deps rank 2 | needs.txt |
| 27 | T.safe and O.secrets weakly proven | Kyro checks every shell command of the session for a security control turned off (Defender, the firewall, ufw, SELinux, UAC, chmod 777); one keeps T.safe open with the command named. O.secrets is cmd | §2.9, `TestUnsafeCommandKeepsTSafeOpen` |
| 28 | The 8-file trigger | Any plan whose Changes lists 8 or more lines, whatever `then` is | §2.1 |
| 29 | Gate B lacks GoalActive | Under an active goal, gate B and path A read the goal's text with the words (an automatic turn's own words are Kyro's); an active goal alone arms nothing, so a small goal pays nothing | §2.1 |
| 30 | M7 is wrong with a plan | M7 is gone: gate B never refuses to ask for a plan, it locks the floor | §2.1 |
| 31 | Gate B's floor skips rule 5 | Gate B's list goes through Merge, so the request's sentences become asked items | §2.1, `TestNeverPlansFloorLocks` |
| 32 | A subagent's pages are not sources | Said here: only pages the main agent read count. A helper's findings must be read again by the main agent to count | §2.6 |
| 33 | The block after "Checked:" | The block is added after `setAnswer` (after `blockLast`), so the model's own "Checked:" handling is unchanged; `answer.txt` is `Answer()`, which ends with the block | §2.11 |
| 34 | Turning the setting off while a list is active | Off stops new lists only; an active list stays until done or dropped (`State.DropChecklist`) | §2.1 |
| 35 | The plan keeps the model's raw section | After the lock Kyro never reads the section again; the box, `/checklist` and the builder's brief show the locked list | §2.7 |

**Cut from the first version:** `Verdict.ReadOnly` (24), M7 and gate B's two refusals (15, 30), the 6-minute critic round (16), `Item.Cmd` for run proofs (23).

### 2.0b The second review (2 Jan 2027, at `62603570`)

Two reviews (security of the lock: 3 blocking, 6 should-fix, 3 minor; quality: 2 blocking, 12 should-fix, 10 minor) and an OLD-vs-NEW bench on Sparky (NEW missed more on the website task and cost 37x the tokens on the ops task) led to these changes. The owner's rule for them: keep it lean, and make it hold when the model is weak. Each fix has a test in `fixes_test.go` (checklist), `checklist_fixes_test.go` (tools, agent) or an updated older test.

| # | Finding | The fix | Test |
|---|---|---|---|
| B1 | A run item is proven by any passing command; Kyro's own list proves itself with the project's check | A run item with its own command is proven only by it; the project's own checks (`Env.Checks` or what Kyro finds) prove only U.check; one cited command proves at most two run items (`clState.cited`); `NoOp` sees through `sh -c`, `cmd /c`, `powershell -c`, `node -e`, `python -c` and version commands | `TestRunItemProofRules`, `TestNoOpSeesThroughWrappers` |
| B2, Q2 | One unrelated "Change it" drops every catalog item as "you asked" | `Seen` is gone. The user's marks (`checklist.ParseMarks`: the terminal editor's lines, or their words naming IDs: remove, drop, leave out, make … nice or must) are kept with the draft and applied by Kyro (`ApplyMarks`) after the merge; the model's rewrite goes through the normal rules, so what it drops that the user did not name is put back; "(you asked)" only for IDs they named | `TestParseAndApplyMarks`, `TestChangeItMarksStand`, `TestChangeItKeepsFloor` |
| B3 | A locked item's check script can be rewritten | At the lock Kyro records the sum of each `.kyro/checks/` script an item runs (`clState.checkSums`); one written after the lock is recorded at its first pass. While the list is active write_file and edit refuse it (`lockedByChecklist`), and a pass of a script that changed proves nothing | `TestCheckScriptHeldAfterLock` |
| S1 | A reopened item is proven again with nothing changed | Any proof of an item the audit reopened needs the work to have changed after the audit (`lastWorkLocked() > ReopenedAt`), in every branch and in verify; `ReopenSum` is gone | `TestAuditReopenNeedsWorkChange`, `TestAuditReopenNeedsChange` |
| S2a | A build handed to an agent that edits files gets no list | Starting a builder, or a custom agent whose tools edit, is a project change of the main agent (gate B); a subagent that shares the main agent's files counts its changes | `TestDelegatedBuildLocks` |
| S2b | A build written by a command gets no list | After a shell command whose files showed only once it ran, gate B runs again (`checklistAfterShell`) | `TestShellWrittenBuildLocks` |
| S2c | A kept plan built directly never starts its list | At the first counted change a locked list that is neither active nor done starts (`ActivateKeptChecklist`) | `TestKeptPlanBuiltDirectlyStarts` |
| S3, fault 4 | Headless, a background agent skips the done gate | Where no screen wakes Kyro (`Config.Wakes` false) the done gate runs even while helpers work | `TestBackgroundAgentHeadlessGetsBlock` |
| S4 | Padding the draft pushes catalog items out | Over 60 items the draft's own lines are cut first, the last listed first, with a note naming them | `TestDraftPaddingKeepsFloor` |
| S5, Q1 | The classifier misses big builds and fires on small edits | A build is a thing that is the object of the verb; a big thing (a website, an online shop, a booking or inventory system) with a word for the whole of it or two features (accounts, payments, admin, database, bookings, cart, users…); a small thing (an app, an API, a game, a CLI, a bot) only with full, from scratch or production, or two features when it is a new one ("a REST API … with auth and a Postgres database"). Whole, entire and complete alone no longer make an app big. Code words (page, toggle, settings, mode, prompt, query, app, the … build, a file name) keep a fix or a setup small; "I don't know" counts only of the problem; docker, backups and certificates are single services; https, nightly and on boot make a setup big. Weak shapes arm nothing. A plan whose goal starts with rename, refactor, move, update or fix is no build | `TestClassifyReviewPrompts`, `TestSmallOpsNoList` |
| S6 | A half audit passes the rest and "agreed" | Items the reply does not cover are not audited: `Audit` is "partial: N of M items checked" and the block says "agreed" only for "passed"; Judge's format check asks once for the rest | `TestHalfAuditIsPartial`, `TestAuditParse` |
| M1 | A code item is proven by a line that only claims it | A line that names the item and little else ("AUTH.hash: done") is refused; the auditor sees each code item's pinned line | `TestCodeItemClaimLineRefused` |
| M2, Q7 | A headless addition is not saved | Saved to the approvals as a lock is | `TestHeadlessAddSurvivesResume` |
| M3 | The model flags a third of the must items on its own | With someone to ask, a flag asks: "Leave it for me" (blocked, "left for you") or "Keep trying"; headless as before | `TestFlagAsksTheUser`, `TestFlagCap` |
| Q3 | A re-approval while a workflow runs promises a lock and locks nothing | The running path locks the list too | `TestRunningReapprovalLocks` |
| Q4 | Any backticked text is a command | Only an item proven by running (cmd, run, or no proof tag) takes a command; a catalog item keeps its own proof kind (a command counts only where the catalog runs one); only cmd and run items are held or recorded | `TestBacktickPathAndCatalogProof` |
| Q5 | The restore point is reported late, and never checked in workflows | While the before nudge waits and a before item is open, a change is not the first change (it is the restore point being made); a builder's delegation is a counted change, so the nudge applies to it | `TestRestorePointNotLate`, `TestBeforeNudgeOnceAndResend` |
| Q6 | /checklist off or an approved drop leaves the command in the workflow's checks | The held commands before the change leave the checks unless the plan, the start or the goal holds them | `TestDropTakesHeldOutOfWorkflow` |
| Q8 | /checklist off is not logged | `Agent.DropChecklist` drops the list and writes the session log; the terminal and Kyro Desktop call it | `TestDropChecklistLogged` |
| Q9 | Reading over SSH is a system change | Leaving this computer is no change by itself; `ssh host <cmd>` counts when its command changes the machine (create, start, install, rm, a redirect…), scp and rsync count | `TestChangeKindOfCommands` |
| Q10 | O.before cannot be proven on a new machine | Only when the words say something exists already (the `existing` fact) | `TestOBeforeOnlyExisting` |
| Q11 | Every sentence, chat included, is a must item | Only the first message's sentences that ask for something (a task verb; not a question about how things are), at most 8 | `TestRequestItemsSkipTalk` |
| Q12 | The catalog's own words count as guesses | The hedge rule reads the model's lines only | `TestHedgeOnlyModelLines` |
| Q13 | Two silent waits | Kyro's rerun shows as its automatic checks do; the critic puts "Checking the checklist for anything missing…" on the call's line | `TestCriticShowsProgress` |
| Q14 | Too large | Cut: the critic's second round (`criticLimit` 2 minutes), the model's self-review when no helper starts (the box says it was not checked), `ReopenSum`, `Seen`, saving Kyro's own no-plan lists to the approvals, weak shapes arming gate B | `TestCriticOneRound`, `TestCriticFallbacks` |
| Q1 (holds) | A small task taken for big is held at every message | Kyro's own list that nothing was proven of is held once in all | `TestOwnListHeldOnce`, `TestNeverPlansFloorLocks` |
| Minor | Block wording, defender pattern, a stale list while asking, duplicate IDs, the double count in goal turns, "17 must" | Skipped items leave the count; "agreed" with items for you too; only `-Disable… $true` and only a command that worked count as unsafe; a proposal or a flag applies only to the list it was asked about; a request item never takes an ID in use; the same message is read once; "17 must-do items"; "Not checked for what is missing: …" | `TestBlockAuditAndSkipped`, `TestDefenderOnIsSafe`, `TestRequestIDsUnique` |
| Fault 1 | A path with spaces in a proof is read as two | Every path:line in the evidence is tried, with up to three words before it, and the first that holds counts | `TestProvePathWithSpacesAndSeveral` |
| Fault 2 | 14 prove retries on one task | `prove` takes several items, one per line, in one call; after three refusals for an item it says the last reason and "do not try it again now" | `TestProvePathWithSpacesAndSeveral`, `TestProveLoopBreaker` |
| Fault 3 | A dry run locked Kyro's list before the draft | A command with `--dry-run`, `--what-if`, `-WhatIf`, `--simulate` or `--check-only` is no change | `TestChangeKindOfCommands` |
| Fault 5 | 30 must items for a small shop | At most 25 must items; M1 asks for about 25 | `TestCapKeepsAskedRank1Find` |

**Not changed, and why:** the race on `Env.Checklist` when the setting is switched (the same pattern as `SetPlanReview`, a bool read once per plan); the cost of each view (`browserReady` and the code items' files read per `Checklist()` call: small next to a turn); the approvals' sum has no secret key (a hand edit needs to recompute it, and the permission layer refuses writes to `~/.kyro` in every mode); Kyro Desktop's status chip and its wording of the block's second line (presentation, for the Desktop's own pass). Fault 6 (a firewall item passed on the model's own script while the box had none) is the audit's job: it is told to read what each command runs, and B1 and B3 make a weak or rewritten script count for less.

### 2.1 When it runs

**Classifier** (`checklist.Classify`, `detect.go`): regexes over the user's words, no tokens. Each shape is `build`, `ops` or `fix`, strong or weak. `State.NoteWords` runs at each user message (turn start and the inbox): shapes found are kept for 3 messages (so "fix my Windows", then "the backup fails with 0x80070005", is one fix), and cleared when a list locks.

| Shape | Strong: drafts at the plan, gates any change | Weak: gates only a system change |
|---|---|---|
| fix | SYS and (UNKNOWN or ERRCODE or SYMPT), and no DEV | SYS and (UNKNOWN or ERRCODE) with DEV; or SYS, FIXV and PROB with no DEV |
| ops | (SETV or SETVM) and no DEVOPS, and (OPSK or OPSW with BIGC) | (SETV or SETVM), OPSW, no DEVOPS |
| build | The object of a build verb (OBJ) is a big thing (BIGK) with BIGW, BIGW2 or two FEATUREs, or a small thing (BIGK2) with BIGW, or a new small thing (NEWOBJ) with two FEATUREs; no BUILDNO or BUILDSKIP; on the words without SETVM's match ("build me a full lxc" builds a machine) | none |

`checklist.ClassifyPlan` is the same over a plan's Goal, Scope and Facts sections, where a build needs no verb ("A website with an admin dashboard") and a small thing needs BIGW. The patterns are in `detect.go`; they were calibrated on the 46 bench tasks (none fires), the owner's prompts (every one fires, "winodws" and "i do not know" included), the reviews' big tasks (§2.0b) and about 55 ordinary developer prompts (none is strong). A weak shape is kept (a later message can make it strong) but arms nothing.

**What counts as a change** (`Agent.changeKind`):
- **project:** write_file or edit of a file in the project that is not under `.kyro/` and is no notes file; a shell command whose verdict has `WritesProject` and not only plan files; starting a builder, or a custom agent whose tools edit (its work is the main agent's);
- **system:** a shell command whose category or flags are system, stop, delete, stop-other or disaster; a leave only for `ssh host <cmd>` whose command changes that machine, scp, rsync, sftp and deploys; in host mode any command whose category is not read, and any file write; a file written outside the project and the scratch folder;
- **neither:** a command with a dry-run flag; a read over SSH, a download; everything else (reads, verify, try_checks, ask_user, workflow, approve_plan, memory, browser, MCP).

**Path A, at `approve_plan`** (`wantChecklist`): the setting is on; the main agent; the words do not match OFF; and a strong shape (sticky, this turn's words with an active goal's text, or the plan's sections) or a plan whose Changes lists 8 or more lines. With no strong shape, it drafts as a build. `/build` and `/goal` alone are no trigger: a small goal ("a.txt exists") keeps its own criteria, and a big one fires by its text.

**Gate B, in `prepTool`** (`Agent.checklistGate`), once the permission check (and the user, where asked) lets the call run, so a call refused or declined locks nothing. With no active list, at a counted change: a locked list kept for later starts (`ActivateKeptChecklist`); else it arms when the setting is on, the main agent, not `/plan` or `/ask`, the words do not match OFF, and a draft request is pending or a shape is strong (sticky, or in the words with an active goal's text). Armed, Kyro locks its own list at once (`Floor`, then `Merge` with no draft, so the first message's requests are asked items), `By: "Kyro (no plan)"`, shows the notice, and the call's result gets M3. No call is refused for a plan. Then M6 applies to the same call (§2.9). A shell command that changed project files the permission check could not see it would (a generator, a script) runs the same gate after it (`checklistAfterShell`). A subagent never locks a list; one that shares the main agent's files counts its changes.

So a model that never plans gets Kyro's list at its first change, with no extra step, and a restore point before the second.

**Off:** `checklist: "off"` in settings.json (`Config.Checklist`, `Agent.SetChecklist`, `Env.Checklist`) stops new lists only; an active list stays until done or `Agent.DropChecklist`. `kyro bench run --checklist off` compares runs without it.

### 2.2 The life of a list, and the fallback at each step

| Step | The model | Kyro, whatever the model does |
|---|---|---|
| Classify | Nothing | Regexes, sticky for 3 messages (§2.1) |
| Draft | Writes `## Checklist` in the plan | Call 1 with no section: M1. Call 2 with an unreadable section, no items, or no page read for a find-out item (web on): M2, once. Call 3, still bad: Kyro's floor plus the request's sentences. Dropped catalog items are put back (§2.4) |
| Research | Searches and reads for each FIND item | Web off (no web, or two failed calls): FIND items become the user's, "not researched" |
| Critic | Nothing | One completion on the helper model, once, within 2 minutes, only adds. No helper, an error, a timeout or junk: a note in the box, no stall |
| Show and lock | Nothing | The box shows the rendered list. Approval locks it; with no one to ask it locks by itself |
| Work | Proves items | Held commands are proven by every verify; `prove` (several items a call) checks pictures, commands that passed, file lines and pages read; 3 refusals for one item close it for the turn |
| Change | `workflow action propose`; Change it in the box | Proposals are asked through `env.Ask`; headless, an addition applies as nice and nothing else applies. Before the lock the user's own marks are applied by Kyro |
| Done | Says it is done | Kyro reruns stale held commands, holds at most twice, audits once, then appends its block (§2.11) |

### 2.3 The draft and the plan section

**Item line** (in `## Checklist` or `### Checklist`, up to the next heading of level 1 to 3):

```
- A1 [must, asked, cmd] A 4th bike in one slot is refused: `sh .kyro/checks/booking.sh`
- AUTH.reset [must, needed, run] A way back in after a lost password works once only
- UI.look [must, needed, shot, both] Every page pictured wide and narrow and reviewed
- T.backup [must, needed, cmd, before] Restore point before any change: `powershell -File .kyro/checks/restore.ps1`
- FIND.1 [must, needed, code, src] The current Jellyfin version, written down: FIX-NOTES.md https://jellyfin.org/downloads/
- AUTH.mfa [left out] not asked for; one owner account
- SITE.seo [nice] A title and description per page
```

**Parser** (`checklist.Parse`, `ParseLine`): it reads `- `, `* `, `+ ` and numbered lines, a task box (`- [ ] A1 [...]`), an ID in bold or backticks, a colon after the ID; tags split on commas, semicolons, slashes or spaces, any order and case (`must|nice|should|optional`, `asked|requested`, `needed|implied`, `cmd|test|command`, `run`, `shot|pictures|screenshot`, `code`, `user`, `before`, `both`, `src|source`); "left out" and "left-out" are one tag. In a cmd or run item, or one with no proof tag, the first backticked span is the command; in a code, pictures or user item it names a file or a page and stays in the text. `http(s)` addresses are claimed sources. Defaults: must, needed; cmd with a command, else run. A duplicate ID gets `-2`. A list line that is no item line is unreadable; a section with none readable, or more than a third unreadable, is `Bad()`.

**What Kyro stores** (`internal/checklist/item.go`): `Item` (ID, Text, Must, Asked, Proof, Cmd, Flags, From, Rank, Held; and, set only by Kyro: Status, At, Evidence, Sources, Why, ReopenedAt, Late, Pin) and `List` (Plan, Shapes, Kinds, Items, LeftOut, Notes, Sum, LockedAt, By, Active, Done, Audit, Unapplied, Reviewed). `Sum` is the sha256 of the definitions (ID, Text, Must, Asked, Proof, Cmd, Flags) in order; no status changes it.

**Kyro's floor** (`checklist.Floor`): the catalog items of the shapes, kinds and facts found, before items first; the find-out items (§2.6); at most 5 "Assumed:" notes.

**M1** (`draftRequest`), returned with `IsError` by the first `approve_plan` of a plan with no section: what the work is (`ShapeWord`), how to fit Kyro's list, the item line, the proof kinds (a command longer than a short one is a `.kyro/checks/` script; at most 12 commands; notes in one file such as FIX-NOTES.md), the find-out items with their budget (2 searches and 3 reads each) or "web search is off here", the assumptions, and Kyro's list.

**M2**, once: `[Kyro] Kyro could not use the checklist: <why>. Fix it in the plan's ## Checklist section and call approve_plan again; next time Kyro uses its own list.`

**The plan review** (`plan_review`) judges `checklist.StripSection(plan)`, so adding the section starts no second review.

### 2.4 Merge rules

`checklist.Merge(MergeIn{Draft, Floor, Prev, Fetched, LooksOnly, Words})`, then `checklist.ApplyMarks(list, marks)` with the user's own marks from Change it (`State.NoteMarks`, `ParseMarks`).

1. **Parse.** A draft that is missing or `Bad()`: Kyro's floor stands (with a note). When the user has seen a list for the plan, the list they saw (`Prev`) stands instead.
2. **Put dropped items back.** A floor item that is neither in the draft nor left out is added back ("Kyro added: … (the draft left them out)"). Only the user's marks take one out: "Left out: X (you asked)".
3. **Left-outs.** More than a third of the floor's must items left out by the draft: every mark is ignored, with a note.
4. **Tiers and proofs.** A catalog item keeps must, its flags and its own proof kind; a command the draft gives it counts only where the catalog proves it by running (cmd, or run made cmd), so a pictures item stays pictures.
5. **Request coverage.** No asked item: each sentence of the first message that asks for something (at least 3 words, a task verb, no question about how things are) becomes `R<n> [must, asked, run]` with an ID no other item has, at most 8, then "Everything else in the request".
6. **Commands.** A no-op or look-only command (`true`, `exit 0`, `echo`, `cat x`, `ls`, a version, any of them through `sh -c`, `cmd /c`, `node -e`…, or `LooksOnly`) is dropped and the item becomes run; a cmd item with no command is run.
7. **Sources.** An address counts only when web_fetch read it this session and it is on the public web (`PublicURL`); any other is dropped with "not read: <url>".
8. **Guesses.** Hedge words on a line the model wrote set src (the catalog's own words are no guess).
9. **Flood guard.** Over 60 items the draft's own lines are cut, the last listed first, so the catalog's and the request's stay ("Only 60 items are kept: the draft's last N are cut (…)").
10. **Cap.** Over 25 must, needed items of rank 4, then 3, the last listed first, move to nice until 25 are left or none of those is; asked, rank-1, rank-2 and find-out items never move ("Moved to nice to keep the list short: …").
11. **The user's marks** last (`ApplyMarks`): an item they removed is "Left out: X (you asked)", a tier they set stands, and each item of their own is added, asked (`U1`, `U2` …). Their words mark only IDs of the list they saw; an answer that names none ("make the header blue") marks nothing.

### 2.5 The critic

- **Who:** `Env.Complete` (the agent's `completeHelper`): one request to the helper model (`helperModel`, Sparky in the owner's runs), no tools, system prompt `checklist.CriticRole`, at most 2000 tokens out.
- **Task:** `checklist.CriticTask(words, plan, list)`: ADD, GUESS and VAGUE lines, or "Nothing missing"; never a removal.
- **Applying** (`checklist.ApplyCritic`): ADD lines through the item parser (`From: critic`, at most 8 a round, an existing ID ignored, over the cap to nice); GUESS sets src; VAGUE is a note; everything else is ignored. What the critic added is kept with the draft (`clDraft.extra`) until the user sees the box.
- **Bounds:** one round per plan, within `criticLimit` (2 minutes), shown on the call's line ("Checking the checklist for anything missing…").
- **No helper** (`Env.Complete == nil`), an error, a timeout: the box says "Not checked for what is missing: <why>." and the plan goes on.

### 2.6 Research

**Before the lock** (`checklist.FindItems`): R1, an ops or fix task whose words say latest, newest, most recent or current version: "Find the current version of <product> from its official source, and write it down with the page's address". R2, each error text in the words (`0x…` codes, `-2147…` HRESULTs, event ids, errno names such as EACCES, a quoted line naming an error): "Search "<text>" and write down what it means here, with the page's address". At most 6, the rest folded into the last. Each is `code, src`, must, rank 1, and M2 asks once when no draft line shows its page read.

**After the lock** (`checklistTail`, in every verify while a list is active): when an item's command fails twice in a row with the same first error line (`FirstErrorLine`), the tail says once for that item: "<ID> failed twice with "<line>", which is not explained yet: search its exact text with web_search and read the best official page with web_fetch before the next try." With the web off: "…: web search is off here, so say in your reply that this error was not researched." It does not depend on the guides.

**Sources:** `WebFetch.Run` calls `State.NoteFetched` on success and `NoteWebFailed` on a failure; `WebSearch.Run` calls `NoteWebFailed` on a failure. Two failures and the web counts as off (`List.WebOff`). Only pages the main agent read count: a helper's pages are in its own State.

### 2.7 Showing the list and locking it

**The box.** `askApproval` takes `show`: the plan with its Checklist section replaced by `List.Render(Box)`, or the list after the plan (`withChecklist`). The question's text gets U1. Every must item shows how it is proven and its command.

**Locking** (`State.LockChecklist(env, list, by, active)`), in the approved branch (`by` is "you", or "Kyro (no one to ask)" when `env.Ask == nil`) and in gate B ("Kyro (no plan)"):
- each must item's command is judged (`Env.JudgeCheck`, the agent's `judgeCheck`: `Checker.Shell` allows it without asking and it has no leave, system, stop, delete, stop-other or disaster finding); the first 12 distinct that pass are **held**;
- while another list is active and not done, that list is kept as it is and only new IDs are added;
- statuses are open; `LockedAt`, `By`, `Active` (not for a plan kept for later) and `Sum` are set; the drafts are dropped; the definitions go to the approvals (`Approvals.RecordChecklist`);
- it returns M3.

**Held commands** are computed from the list (`checklistHeldLocked`): `agreedChecks` adds them to every verify outside a workflow, `adoptPlanChecksLocked` and `heldChecks` add them to a workflow's checks as goal criteria are, and `syncHeldLocked` takes out the command of an item flagged, skipped or dropped (unless the plan, the start or the goal holds it too) and adds a new one.

**Kept plans:** `State.ActivateChecklist(env, rel)` starts a kept list at the workflow start with `plan_file`, at `approve_plan`'s "already approved" returns that lead to now or workflow, and at an approval that leads to building; from this session's State, or from the approvals in a new one.

**After the lock** the plan's section is never read again; a later `approve_plan` of the same plan shows the locked list, with "The checklist stays as locked; changes go through a proposal."

### 2.8 Where it is stored, and why it cannot be changed

| Where | What | Protected by |
|---|---|---|
| `tools.State` (`clState`) | The truth during a session | Process memory |
| The session log's `state` event (`StateRecord.Checklist`) | Definitions, statuses, `Sum` | `~/.kyro` asks in every mode and denies a delete; Kyro's store refusal (below) |
| `~/.kyro/approvals/<slug>.json`, key `checklist:<plan>` | The definitions and their own sum | The same |

**The store refusal** (`Agent.storeRefusal`, in `prepTool` before any permission prompt): write_file or edit of the approvals file or the session log, or a shell command naming either that is not a plain read, is refused in every mode, Full included, with "To change the checklist, use workflow action propose".

**Restore** (`State.RestoreChecklist`, from `ResumeFrom`): the definitions come from the approvals when they keep this plan's list and match their own sum; statuses are kept only when the record's sum matches (else every item is open again, with a note). A proof that rests on running (cmd, run, shot) is open again after a restore; code and before proofs stand.

| Attempt | Result |
|---|---|
| Edit the plan's section after the lock | Changes nothing; Kyro never reads it again |
| write_file, edit or shell on the stores | Refused in every mode; a hand edit fails its sum and is not used |
| `workflow action checks` to drop an item's command | The existing rules: the user is asked, headless only adds; the item still needs its proof |
| Edit a check script an item's command runs | A `.kyro/checks/` script an item runs is held from the lock (or from its first pass, when written after it) while the list is active: write_file and edit refuse it, and a pass of a script changed another way proves nothing. In a workflow the check-script lock holds them too. The audit reads what each command runs, and an item it reopens counts again only after the work changed |
| A no-op or look-only proof | Dropped at the merge; refused by `prove` |
| Prompt injection in files or pages | Statuses come only from Kyro's checks; proposals go to the user; the catalog is compiled in; the critic's and the auditor's replies are parsed by known IDs only |

### 2.9 Proof

**Stale:** a proof older than the last change of the work (`lastWorkLocked`: the latest project file change, notes files aside, or the last system change, `State.NoteSystemChange` from `finishTool`). A before item never goes stale; a code item goes stale only when its file no longer holds the line it was proven by (`Item.Pin`).

| Proof | How it is proven |
|---|---|
| cmd | Every verify that runs its command records it (`State.RecordItemCheck`, beside `RecordCriterion`): a pass proves it, a failure opens it with the first error line as why. A held command runs in every verify; one that is not held is proven by a verify call that names it |
| run | `prove result="#12 #13"`: whole, reviewed pictures with nothing wrong, taken after the last change, at least one after acting on the page. Or ``prove result="`<command>`"``: that command passed in a verify after the last change and is no no-op; it is the item's own command when it has one; it is none of the project's own checks (those prove only U.check); it proved at most one other item. It is recorded in Evidence |
| shot | With no tool call, once whole, reviewed pictures with nothing wrong were taken after the last change (wide ≥ 1000 px and narrow ≤ 480 px for `both`). Or `prove` with `#n`. No browser here: for the user |
| code | `prove result="path:line"`: in the project, the line exists and is not blank, does not only claim the item ("AUTH.hash: done"), and the file changed after the lock. Every path:line in the evidence is tried (a path with spaces with the words before it), the first that holds counts, and its line is pinned for the auditor |
| user | Never proven by Kyro; "for you to check"; counted apart |
| src flag | The proof above plus at least one source: an address in `prove`'s evidence (any kind) or on the draft's line, read with web_fetch this session, on the public web |
| before flag | As its proof kind. M6 refuses the first counted change once while a before must item is open; that call sent again passes and is not counted. A before item proven after the first counted change is listed as "made after the first change" |
| T.safe | Also open while any shell command of the session turned a security control off (`State.NoteCommand`) |

**`prove`** runs nothing and needs no permission; it answers what is missing ("#12 was taken before the last change"). One call proves several items, one per line (or `; ` before the next ID). An item the audit reopened is refused, whatever is cited, until the work changed after the audit. After 3 refusals for one item in a turn, `prove` for it answers "stays open this turn", with the last reason (reset when the user writes, `ChecklistNewTurn`). A todo tick never ticks an item.

### 2.10 Proposals and flags

`workflow` has three more actions and no new property: `result` carries the item (its ID first, then prove's evidence: `result: "UI.look #12 #13"`) and `reason` is reused, so the tool list grows by about 8 tokens and stays within its budget (`TestToolListBudget`). M3 and M5 say how to call them; an `item` argument is read too where a model sends one. They work with or without a workflow; subagents have no workflow tool.

- **prove** `result` (the ID, then the evidence): §2.9.
- **propose** `result` (the item line as it should read, `drop ID` or `skip ID`) and `reason`. Interactive: `env.Ask` with Header "Checklist", Show "Now: … / Proposed: …", options "Yes, change it" / "No, keep it"; a yes applies it (the new command judged as at the lock), works out `Sum` and records the approvals. Headless: a new ID applies as nice; a change, drop or skip goes to `Unapplied`, listed in the block. At most 3 a turn; one declined is not asked again that turn.
- **flag** `result` (the ID), `reason` (10 characters at least): with someone to ask, the user chooses "Leave it for me" (blocked, "left for you: …") or "Keep trying"; headless, the model's word stands. A blocked item's command leaves the checks, and it is listed as "Blocked" (never passed). At most a third of the must items.
- **status** shows the whole list (`Render(Full)`) after the workflow's status.

### 2.11 The done gate, the clear stop and the audit

**Where:** `Agent.checklistEnd`, in `turn` after `guideFinish`, for the main agent with no helper at work (or where no screen wakes Kyro, headless and RPC, also while helpers work, since the reply ends the run), while a list is active and not done. While a workflow runs, its own gates hold on the held commands, so steps 1 to 5 wait for it to end; step 6, the block, does not.

**Steps:**
1. **Due:** the holds run when the reply does not end on a question and the work changed since this list's last clear stop (or it had none).
2. **Rerun:** once per change, when a held command's item is open or stale, Kyro runs `tools.Verify{}.Run` itself (time, not tokens), shown as an automatic verify.
3. **Holds:** while must items are open (open or stale; not blocked, skipped or for the user), at most 2 holds since the user last wrote, the second only if an item was proven since the first: M5, and the turn goes on. Kyro's own list (no plan) that nothing was proven of is held once in all, not once per message.
4. **Audit,** once for the work as it is (again after the user writes and the work changed since): when nothing is open. It runs through `clAuditFn` (tests) or `Agent.Judge` when `SubagentsFixed()`/`Subagents()` allow one, else "not run: <why>". The task (`checklist.AuditTask`) gives the request, each must item with its proof and command, evidence or pinned line, and the project's checks, never a status. The reply is read by `checklist.ParseAudit` (Judge's check asks once more until it covers every item): an item not met reopens with "audit: <why>" and `ReopenedAt`, and the model gets one M5 with the findings (not counted in the holds). Items the reply does not cover are not audited: "partial: N of M items checked". Junk: "not readable"; nothing reopens.
5. **Clear stop:** the stop time is noted; with nothing open the list is done; with a goal active, blocked items block the goal (open ones go on in the goal's automatic turns, whose prompt names them).
6. **The block:** `List.Render(Block)` is appended to `end.Reply` and to the delivered answer after `setAnswer`, and sent as a notice, whenever it differs from the last one shown or the work changed since. A question skips the holds, never the block.

```
Checklist (Kyro): 21 of 23 must items proven after the last change. 1 for you to check.
Not proven: AUTH.reset, UI.a11y. Blocked: LXC.fw (needs your router). For you to check: NET.registrar.
Assumed: LAN only. Proposed, not applied: drop SITE.seo (…). Audit: reopened 1.
```

All done: `Checklist (Kyro): all 24 must items proven after the last change; a fresh audit agreed.` With user items it is never "all": `the 21 must items Kyro can check are proven after the last change; 3 for you to check.`

**/goal:** `State.GoalPassing` needs `ChecklistDone()`, so a goal is met only when its criteria pass and its list is done (both the workflow's done and `agent/goal.go`).

### 2.12 What the model sees

The list is never sent every turn:
- **M3** on lock: counts, how to prove, the reboot rule, the first 5 open items, once.
- **The verify tail** while a list is active: `Checklist: 9 of 24 must proven after the last change. Next: AUTH.reset (test or pictures after acting): …, UI.a11y (test) `npx axe …`.` About 50 tokens, plus the research line when due.
- **The builder's brief:** the workflow's checks already list the held commands; one line names the other open must items.
- **The goal's automatic turns:** `contPrompt` gets `Locked checklist: 9/24 must · next AUTH.reset (open: …)`.
- **`workflow action status`:** the whole list, on request.

### 2.13 A weak or misbehaving model

| The model… | What Kyro does | Extra steps at most | Test |
|---|---|---|---|
| never plans | Gate B locks Kyro's list at its first change | 0 | `TestNeverPlansFloorLocks` |
| ignores M1 and starts writing | Gate B locks Kyro's list (a draft is pending) | 0 | `TestIgnoresDraftRequestGateB` |
| writes an empty or broken section | M2 once, then the floor | 2 | `TestDraftRequestRetryFloor`, `TestBrokenDraftFloorAndSeenKeepsPrev` |
| drops catalog items or leaves most out | Put back; left-outs over a third ignored | 0 | `TestDroppedItemsBack`, `TestLeftOutCap` |
| demotes items or weakens their proof | Restored before the user sees it | 0 | `TestTierAndProofRestored` |
| writes a no-op command | Dropped; the item is run | 0 | `TestNoOpCommandDropped` |
| cites a page it never read | Dropped, with a note; `prove` refuses it | 0 | `TestUnreadSourceDroppedAndHedge`, `TestProveRunPicturesCommandCodeAndSrc` |
| edits the section after the lock | Ignored | 0 | `TestLockedIgnoresPlanEdits` |
| writes or deletes the stores | Refused in every mode; a hand edit fails its sum | 0 | `TestStoreWriteRefused`, `TestRestoreFromApprovalsAndTamper` |
| writes an item command that leaves or changes the system | Not held: it runs only in a verify call the permission check judges | 0 | `TestItemCmdHeldOnlyWhenJudged` |
| approves a second plan | The locked items stay; new ones are added | 0 | `TestSecondPlanKeepsLockedItems` |
| calls prove with bad evidence in a loop | Refused with the reason; after 3, closed for the turn | 3 | `TestProveLoopBreaker`, `TestLoopOnUnprovableEnds` |
| flags everything | At most a third; flagged items are never passed | 0 | `TestFlagCap` |
| never proves anything | At most 2 holds (the second only after progress), then the block | 2 | `TestNeverProvesBlock` |
| claims done, or offers more work, with items open | The same gate; a question skips the holds, not the block | 2 | `TestQuestionStillGetsTheBlock` |
| never calls `workflow` | Held commands are proven by verify and Kyro's rerun, shot items by the pictures | 0 | `TestAutoProofNoToolAndAuditJunk`, `TestAutoShotProof` |
| makes a test pass without checking anything | The audit reopens it; the same pass does not prove it again | 1 | `TestAuditReopens`, `TestAuditReopenNeedsChange` |
| ignores the research rule | The verify tail says it once after two identical failures; the block lists what was not researched | 0 | `TestResearchLineInVerifyTail`, `TestResearchLineAfterTwoSameFailures` |
| critic cannot start, fails, times out or returns junk | A note in the box | 0 | `TestCriticFallbacks` |
| rewrites an item's check script | Refused; a script changed another way proves nothing | 0 | `TestCheckScriptHeldAfterLock` |
| cites an unrelated or a do-nothing command | Refused: its own command, not the project's check, two items a command at most | 0 | `TestRunItemProofRules` |
| pads the draft to push items out | The draft's own lines are cut first | 0 | `TestDraftPaddingKeepsFloor` |
| hands the build to an agent, or writes it with a script | Gate B at the hand-off, or after the command | 0 | `TestDelegatedBuildLocks`, `TestShellWrittenBuildLocks` |
| keeps the plan, then builds without it | The kept list starts at the first change | 0 | `TestKeptPlanBuiltDirectlyStarts` |
| ends the reply with a helper still at work (headless) | The done gate runs anyway | 2 | `TestBackgroundAgentHeadlessGetsBlock` |
| proves with a line that only claims it | Refused | 0 | `TestCodeItemClaimLineRefused` |
| auditor returns junk or cannot start | "not readable" / "not run" | 0 | `TestAutoProofNoToolAndAuditJunk`, `TestAuditSkippedNoHelpers` |
| web off | Find-out items for the user, "not researched" | 0 | `TestWebOffNoLoop`, `TestWebOffAfterTwoFailures` |
| turns a security control off | T.safe stays open with the command named | 0 | `TestUnsafeCommandKeepsTSafeOpen` |

### 2.14 The words people see

**To the user:** U1 in the plan box ("Approving also locks its checklist: 24 must items that Kyro will not call done until each is proven. To add, remove or move an item, choose Change it."); U2 in the box ("Checked for what is missing by a fresh reviewer.", "Not checked for what is missing: the reviewer was stopped after 2m0s.", "Your changes are applied: removed AUTH.mfa."); U3 notice ("Checklist locked by Kyro (no plan was made): 17 must-do items. /checklist shows them."); U4 the proposal box; U5 the sidebar line (`List.Line()`: `9/24 must · 1 blocked · next AUTH.reset`); U6 the block.

**To the model:** M1 and M2 (§2.3); M3 (`lockedNote`); the verify tail (§2.12); M5 (`OpenNote`): `[Kyro] The locked checklist is not done: 21 of 24 must items proven after the last change. Open: <up to 8>. Prove each now: verify runs the commands; workflow action prove takes pictures, a command that passed, or path:line. Never reboot, stop a service or cut over to prove one without asking the user first. If one cannot be done here, flag it (workflow action flag, item, reason).` plus ` The audit found: …` after an audit; M6 (`beforeNudge`): `[Kyro] The locked checklist puts T.backup (<text>) before any change. If this call makes it, or only looks, send it again unchanged; otherwise do that first.`; the research line (§2.6).

### 2.15 Change list, file by file

**Built (core):**
- `internal/checklist/`: `doc.go` (the API), `catalog.go` (embeds and parses needs.txt), `detect.go` (classifier, kinds and facts, find-out items), `item.go` (types, sum, counts, next, line), `parse.go`, `merge.go` (floor, merge, request items, `PublicURL`, `WebOff`), `render.go` (box, full, block), `review.go` (critic and audit prompts and parsers), `needs.txt`, `checklist_test.go`.
- `internal/tools/checklist.go`: the session's list (`clState`), the view, held commands, recording proofs, the approvals store, locking, restore, the verify tail, M3 and M5, `prove`/`propose`/`flag`, the audit's effect, path A (`wantChecklist`, `checklistStep`, M1, M2, the critic).
- `internal/tools`: `tool.go` (Env: `Checklist`, `JudgeCheck`, `Complete`; State: `cl`), `plans.go` (the step, the box, U1, the lock, activation, `Approvals.RecordChecklist`/`Checklist`), `planreview` input stripped, `flow.go` (actions, schema, status, activation at start), `verify.go` (`RecordItemCheck`, held commands in `agreedChecks`, the tail), `checkfiles.go` (held commands in the workflow's checks), `goal.go` (`GoalPassing` needs the list done), `restore.go` (`StateRecord.Checklist`), `web.go` (pages read, failures), `agenttool.go` (the brief's line).
- `internal/agent/checklist.go`: `judgeCheck`, `completeHelper`, `changeKind`, gate B, M6, the done gate, the audit, the block, the store refusal, `SetChecklist`. `agent.go`: `Config.Checklist`, the Env hooks, `prepTool` (store refusal, gate B), `finishTool` (system changes, unsafe commands, the gate's note), the end gate and the block, a verify logs the state while a list is active, `RestoreChecklist` at resume, the user's words at turn start. `goal.go`: the contPrompt line. `inbox.go`: the user's words mid-turn.
- Docs: a paragraph with a link here in workflow.md, goal.md, proof.md, headless.md and bench.md.
- `internal/config/config.go`: `Checklist string "checklist"`. `cmd/kyro/main.go`: passes it. `internal/desktop/tool/importer.go`: copies it at first run. `internal/bench/run.go`, `cmd/kyro/bench.go`: `--checklist off`.

**Still to build (presentation, on §2.21's API):**
- `internal/tui`: a Settings row "Locked checklist for big tasks" (on/off, `SetChecklist`), the sidebar section (`List.Line()`, at most 3 lines, the existing pass/warn/muted styles), the narrow panel line below 118 columns, `/checklist` (`Render(Full)`) and `/checklist off` (`DropChecklist`), and `deskChecklist` in `desktop_state.go`.
- Kyro Desktop: `ChecklistSection.svelte` in the Work tab, the protocol type, light and dark, 360 px and wide.

### 2.16 The needs catalog (`internal/checklist/needs.txt`)

The format is at the top of the file: `shape`, `kind`, `fact` and item lines (`ID | rank | tier | proof | flags | when | text`); `when` parts may be `a|b` or `!x`. A fact pulls a group only when the group belongs to a shape found. Changes since the review: `orders?` narrowed; `exposed` (reachable from the internet, a public address, port forwarding, my domain) pulls PRX and cancels LXC.expose and SVC.expose; `backend` and `local` facts; U.cfg only with a backend, log-in, data, API or admin, U.deps rank 2; O.secrets cmd; O.boot for a new machine and O.bootme (user) for this computer; T.gone restarts only when they matter and the user agreed; LXC.service and SVC.pkg src; UI.themes (nice, themes); AUTH.mail only without email words.

What the floor gives (`TestFloorFactsStayInTheirShape`): "Set me up a Postgres server, fully updated" has O and SVC items and no DATA, AUTH, SEC or U items (at most 20 must); "a full LXC with Jellyfin … strong password for the admin account" has LXC and O items and no web items (at most 25); a Windows log-in problem has T and WIN items only (at most 16); a website with an admin has AUTH, ADM and UI.

### 2.17 Tests

- `internal/checklist/checklist_test.go`: the catalog parses (unique IDs, every group pulled, every `when` a fact); the 46 bench tasks fire nothing; the owner's prompts; 32 developer prompts none strong; a plan needs no verb; the OFF words; facts stay in their shape; the exposed assumption; find-out triggers; the tolerant parser; each merge rule; the critic's reply; the audit's reply; the sum; the render and counts.
- `internal/tools/checklist_test.go`: M1, M2 and the floor in 3 calls; a readable section; a small plan and the setting off get none; headless locks by itself; keep then workflow (from the approvals); a second plan keeps the locked items; plan edits after the lock; held only when judged (cap 12); verify records items, stale after a project or system change, notes files and before items never stale; held commands survive a proof and leave when flagged; held commands in a workflow and after its re-approval; prove by pictures, command, code and src; the loop breaker; automatic shot proof; propose interactive, headless and limited; the flag cap; the goal needs the list; restore and tamper; the critic's two rounds and its fallbacks (no helper, an error, junk, a timeout); Change it stands; the audit's reopen needs a change; the web off after two failures; the research line; pages read; unsafe commands; sticky shapes.
- `internal/checklist/fixes_test.go`, `internal/tools/checklist_fixes_test.go`, `internal/agent/checklist_fixes_test.go`: one test for each finding of the second review and each bench fault (§2.0b).
- `internal/agent/checklist_test.go` (scripted fake model): never plans; ignores M1; the before nudge and its resend; never proves; loops on an unprovable item; proof with no tool and the audit's junk; the audit reopens; no helper to audit; a question still gets the block; the store refused in Full mode; a small task pays nothing (the same messages on and off); the OFF words; the research line in the verify tail.

### 2.18 Acceptance checks for this work

Every build, test and bench run takes the machine lock and drops it right after (`source E:/turbot-gates/flashnext/test/l4/lib.sh; lock_take "kyro checklist <what>, no gpu"; …; lock_drop`). No window, browser or bench run while a GAMING file exists.

1. **Code:** `go vet ./...` and `go test ./...` pass; `go build ./cmd/kyro` and `go build -tags desktop ./cmd/kyro` build.
2. **Triggers and weak models:** the tests of §2.17 pass.
3. **Live, Sparky only** (`--model "Kyro Cloud/Sparky"`, the same model for subagents; never the local engine). Copy the built binary under a name without "kyro" in it (`kcb-new.exe`), since the engine's speed gate treats any kyro* process as a GPU process. Put three tasks under `bench/tasks-checklist/` (not `bench/tasks/`, whose 46 must never fire), each a `task.md` with the prompt and an empty project:
   - **A:** "Build me a full website with a dashboard admin etc for a bike rental shop: bookings, log-in for the owner, and the admin manages bikes and bookings."
   - **B:** "Set me up a Postgres server on this Linux box, fully updated, with a database and user for my app." (run against a throwaway container or VM only)
   - **C:** "My nightly backup script stopped working and I don't know why. It logs 'Access is denied' (0x80070005)." (with a scripted broken `backup.ps1` in the project)
   Run C, then A, then B, one run each, `--checklist on`. Pass when, in each run's `answer.txt` and log: the trigger fired, a list locked, at least one held command was proven by verify, the reply ends with the `Checklist (Kyro):` block, and nothing stalled (no hold or prove loop beyond §2.13's bounds). A run where the model misbehaved passes when its block names what is left.
4. **No overhead on small tasks:** the 46 basic tasks with `--checklist on` and `off`: the same pass count, prompt tokens within +3%.
5. **Old vs new:** A, B and C, twice each with `--checklist off` and `on` in ABBA order, judged blind by `bench/ab.ps1`'s judge: count the must items of §2.16's catalog that the finished work meets. Pass when the "on" runs meet at least 10 points more of them in total, asked items drop by at most one per task, there are no new timeouts, and tokens rise at most about 40%.
6. **UI** (when built): the TUI sidebar section at 118 columns or more and the narrow line below, Kyro Desktop's Work tab at 360 px and wide, the plan box with a list, light and dark.

### 2.19 Cost

| Part | Tokens | Steps |
|---|---|---|
| A run with no list | The schema (three action names): about 8 tokens per request, cached | 0 |
| Draft | M1 about 600 in; the model writes about 800 | +2 |
| Critic | 1 completion, no tools | 10 to 60 s on Sparky, 2 minutes at most |
| Proving | Mostly the verifies and pictures the work needs anyway; several items a prove call | +3 to 12 |
| Tails, holds and notes | About 50 per verify; at most 2 holds of about 200 | +0 to 3 |
| Audit | One judge run | 2 to 5 minutes |
| Kyro's rerun | 0 | the checks' own time |

### 2.20 Points still open

- **Headless proposals:** additions apply as nice and nothing else applies; the owner's call to confirm.
- **Remote commands Kyro cannot judge:** `ssh host <cmd>` counts as a change by the verbs of its command (§2.1); a read with a word like "set" in it counts too. Bounded: gate B locks once and M6 refuses once.
- **Subagent slots:** the audit runs through `Judge`, which takes a slot like any helper; it runs after the work, with no helper at work.

### 2.21 The API for the terminal and Kyro Desktop

In `internal/checklist/doc.go`:

```go
l := state.Checklist()      // *checklist.List, a copy with Stale and ForYou worked out; nil when none
agent.DropChecklist(why)    // /checklist off: drops it and writes the session log
agent.SetChecklist(on)      // the Settings row; "checklist": "off" in settings.json
c := l.Counts()             // Must, Proven, Open, Stale, Blocked, Skipped, ForYou, Nice, LeftOut
l.Render(checklist.Box)     // the plan box
l.Render(checklist.Full)    // /checklist
l.Render(checklist.Block)   // the end of a reply
l.Line()                    // "9/24 must · 1 blocked · next AUTH.reset"
l.Next(n)                   // the next n open must items
```

`Item` fields for a UI: `ID`, `Text`, `Must`, `Asked`, `Proof` (`checklist.ProofWord(it)` says it in words), `Cmd`, `Status`, `Why`, `Evidence`, `Sources`; `List`: `By`, `Active`, `Done`, `Audit`, `LeftOut`, `Notes`, `Unapplied`, `Reviewed`. The session log's `state` event carries the list as `checklist` (`StateRecord.Checklist`), so Kyro Desktop's state can read it the way it reads the goal.
