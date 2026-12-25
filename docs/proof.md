# Proving the work

A change is done when something proved it after the last edit: the project's checks, a command that runs what was built, or pictures of the screen it changed. Kyro holds the model to that when it tries to finish, whatever the project has.

## When the model finishes a change

- **The project has checks** (KYRO.md's `## Checks`, or found from its files: `go.mod`, `package.json`, pytest, Cargo, .NET, Gradle, CMake's `ctest`, Deno, a Makefile's `test:`): Kyro runs them itself. A failure goes back to the model, up to three times.
- **It has none**, or none can run here: the model is asked to prove the change itself. It runs the script with sample input, starts the server in the background and sends it a request, or writes a small test under `$KYRO_TMP`, and passes those commands to `verify`. Checks that only look at files (`ls`, `cat`, `grep`, `test -f`, `Get-ChildItem`...) or at the code's syntax (`node --check`, `php -l`, `python -m py_compile`, `true`) are refused: they prove nothing about what was built, and neither do they when the project's own checks ran no test (pytest found none). A check that starts a server (`php -S`, `python -m http.server`, `npm run dev`...) is refused too: it would hold `verify` until its time limit. It is asked at most twice a turn; a reply that says `Not verified:` and why, after one ask, ends the turn.
- **A changed file draws a screen**: it is pictured after the last change, all of the page, one picture 1024 pixels wide or more and one 480 or less (1280×800 and 390×844), whatever the checks said. A page of its own needs both of itself, at its own address (see [Pictures of each page](#pictures-of-each-page)). A desktop app or a game gets a picture of its own window instead. A picture counts once the model has written what it saw in it (see [Looking at the pictures](#looking-at-the-pictures)). Asked again after a later change (a fix of what the pictures showed), or when the reply took none and does not say why, twice a turn at most. When the checks passed on the files as they are and only the pictures are missing, the checks are not run again. In a project with no checks, pictures of every changed page prove a change of pages alone; a window's picture never proves a desktop program alone, as it shows nothing of what its buttons do. The asks name the states the request names too (a form's error and its success, sent in the browser); those are not counted.
- **A trivial change** costs no extra step: the docs only, comments or blank lines only, or two lines or fewer in one file that was there already. It is the turn's own change that counts: a one-line fix of a file an earlier turn left unproven is trivial.
- A reply that ends with a question is asked for proof all the same: an offer of more work ("Want me to add a footer?") leaves the work as unproven as "Done." does.
- **The asks are used up** and the work is still unproven: a reply that does not say so is asked, once, to be written again ending with `Not verified:` and why (or to prove it first). Failing checks have notes of their own (checks that could not run here, their command not installed, are not failing: the work is asked for its proof as where there are none), and a reply that ends on a question waits for the user.

The finish rule at the end of the system prompt says the same, and asks the reply to end with `Checked:` (each command and what it printed, each screenshot by its number and what it showed) or `Not verified:` and why, last, with nothing after it. A reply that ends a turn with a change in it and goes on after that block is asked once to put it last; the ask lists the turn's pictures as they were taken. The line under the turn shows what proved the work (the checks that passed, each picture that counts) and, when the work is not verified, which pictures are still missing or not reviewed, whatever the reply says; under it, the pictures the turn took, each with its number, page, size, whether it shows all of the page, after what, and whether it counts. A one-task run (`kyro -p`) lists them too (see [Running without the screen](headless.md#output)), and ends with code 2 when the work is not verified and the reply does not say so.

A command whose tools cannot edit files (no `write_file` or `edit`) is held to the same when its shell commands changed files.

## Agents at work

- **A turn that ends while an agent works** (a builder on a step, a reviewer, any agent in the background) is not checked then: the agent's work is not finished. The turn its report wakes, or the first that ends with no agent at work, checks that turn's changes and the agent's as its own: the checks run, and the asks for proof and pictures are made, though the waking turn changed nothing itself. A turn that changed nothing and only started an agent leaves nothing to ask about.
- **A builder**, and a custom agent that edits the project, proves its work before its report goes back, as the main agent does before it finishes: Kyro runs the checks after its change and a failure goes back to it, and it is asked for proof and pictures. Its report ends with `Checked:` or `Not verified:` and why. Reviewers, critics and explorers change nothing of the project's and are not held to it.
- When the builder has ended, Kyro says itself whether its verify passed after its last change on the files as they are: in the prompt its report wakes, and after the report of one the main agent waited for.
- In a workflow step a builder makes, checks that fail go back to the builder: the main agent is told to start it again with what failed, not to fix it itself.

## Task lists

An item of `todo_write`'s list marked completed while files changed since it started and nothing proved them (more than a trivial change) is kept in progress, held for proof: the result names it, says what proves it (verify with checks that run it, the pictures still to take) and to end with `Not verified:` if it cannot be proven. An item never started is the work since the list was last written; one that changed nothing since it started, the work since the list was last written before it started, or since the turn began (done before it was marked in progress). A held item stays held however often it is ticked again; once verify passes, the tick is taken. A list is never shown all done on unproven work; at the end of the turn the note on unfinished items names the held ones. A subagent's own list is its own.

## Workflows

- The build goes on to the critique only once verify passed after its last change, with the pictures a screen needs; the fix goes on to the final checks only so too, as they only verify and a failure there stops the workflow with nothing fixed.
- The final checks run: done needs a verify passed in them, after the last change, with no file changed in them.
- A plan's checks, a workflow's, a goal's criteria and those of a plan built now were written by the model: checks among them that only look at files prove a change of the docs, never one of code. With none of the project's own checks run, verify then needs one that runs what was built. When Kyro runs them itself as the turn ends, that is no failure either: the model is asked to prove the change, as where there are no checks, and so too when the project's own checks could not run here and those are all that ran.

## Which files draw a screen

- web pages, styles and components (`.html`, `.css`, `.jsx`, `.tsx`, `.vue`, `.svelte`, templates...), and in a web project (an HTML file at its top or one folder down, not a test report's or a build's, or a `package.json` of a front end: React, Vue, Vite...; a server's alone such as Express is not one) its scripts too: a canvas game's `game.js` alone needs its pictures. A test, a setting (`*.test.*`, `*.spec.*`, `__tests__/`, `*.config.*`), a server's code (`server.js`, `server/`, `api/`, `routes/`...) and a test report (`coverage/`) draw none;
- a PHP file that holds markup (a page of a plain `php -S` site), and any file under `templates/`, `views/` or `components/`;
- a window: a Python program that imports tkinter, pygame, PyQt or PySide (or a `.pyw`), Go with fyne or ebiten, Rust with egui or eframe, C# with WinForms or WPF (and `.xaml`), and an Electron app's main script and pages.

A phone app's screens (Swift, Kotlin) cannot be pictured here and need none. Files a shell command wrote are named one by one, so a page a generator made needs its pictures like one written with `write_file`; a big or binary file's lines are never read for it. At the end of the turn Kyro also compares the files with the turn's snapshot, or with what the turn's last `verify` left, so changes a background job, a hook or an agent with a record of its own made are checked too, each from the time it was made. What a check wrote (a build's output, a test report) is the check's, not a change; nor is a picture saved in the project (most often the model's own screenshot, which counts as one when read), nor a file the user sent by remote control, nor a file the turn made and deleted again (a scratch test).

## Pictures of each page

A changed page of its own needs its own wide and narrow picture after its last change, and after that of every other file it shows (its styles, its scripts, the server's code): an index page, a page another changed page links or sends a form to (`href`, `action`, a `Location:` header), and a page a picture showed already, say at one width. A picture is of a page when its address is the page's file, or a web address whose path ends as the file's does: `/` and `/admin/` are index pages, `/admin` is `admin.php`, `admin.html` or `admin/index.php`, a query is left out. A part of a page (a template, a component, an include whose name starts with `_`, a file under `templates/`, `views/` or `components/`) and a style sheet or script need a wide and a narrow picture of any page. A picture the model took itself and read is of a page Kyro does not know, so it does for any. Each change of a page of its own asks only for that page again; a change of a style sheet or a script asks for a wide and a narrow picture of any page, and for those of the pages still waiting for theirs again after it.

## Looking at the pictures

Each picture's result gives its number (`#3`) and asks the model to write, before its next step, `seen:`, `wrong:` and `missing:` for it: what the request asks to see there that it shows, what is off, and what is not there (none where none). A picture a changed screen needs counts once a reply of the agent that took it holds those three for each page and width among its pictures not reviewed yet; a line that calls them clean is no review. A reply that goes on from them without it is told once, at the end of its calls' results, which pictures it went on from; the reply that ends the turn is asked once for the list, not for the pictures again. A builder's pictures it ends without reviewing are no proof: no one else saw them. A picture taken when no changed screen needs one is never asked about.

What is still to take is said once all of a reply's calls have run, so pictures taken together are counted together: a wide and a narrow one in one reply leave nothing to take.

## Honest pictures

A picture counts only when it shows the page as it works:

- a page that logged a script error, answered with status 400 or more, shows a PHP error or a Python traceback, or is the browser's own error page counts for nothing, and the result says why. The status is asked for as a browser asks, so a single-page app's route that its server answers only for browsers counts;
- a page opened from disk whose scripts the browser will not load from there (modules, `fetch`) is to be served instead, and the result says how;
- nothing answering at an address is an error before any picture: start the server first;
- a `file://` page that is not there is an error too;
- a window that shows a single colour counts for nothing;
- a picture of only the top of a page taller than its view (the browser's screenshot of what is in view) is no proof of the whole page, and the result says how high the page is;
- a picture with a layer fixed over the page and the page under it (an open menu, a dialog, a banner), over three tenths of the view or more, shows that state, not the page: it is no proof of the page, and the result says what covers it and to close it. A fixed header covers too little, and a fixed layer with nothing under it is the page itself (an app, a game).

Each picture's result asks the model to fix what is wrong and shoot again, and never to call a visible fault a capture artifact.

## The tools

- `screenshot` pictures all of a page, laid out in a view of the size asked for (1280×800 by default), in a browser Kyro drives over its debugging port: a part of the page one screen high stays one screen high, and the picture is as high as the page, at most 5000 pixels. With `full_page` false it pictures the top of the page in one run of the browser, as before. With `window` in place of `url` it pictures the window of a program the session started in the background: by its job (`job 3`), its PID or its title. Only windows of the session's jobs, and of what they started, are ever pictured; on Windows with the system's own window capture, on macOS with `screencapture`, on Linux with `xdotool` and ImageMagick's `import`.
- `browser` has `viewport` (`mobile` for a phone's 390×844, with touch and the page's own viewport rules, or any `width` and `height`), which `open` takes too, `screenshot` with `full` for all of the page, `press` with `hold_ms` for a game's keys, and `wait` with `ms`. Its pictures say what was done on the page before them (the latest clicks, keys and typing since it was opened).
- A picture the model took itself (a Playwright shot, a capture of its own) counts when `read_file` reads it after the last change: wide at 1024 pixels or more, narrow at a phone's width (also at twice or three times it).

Every picture sent to the model is at most 2000 pixels on its long edge; the file saved keeps the size asked for.

## Other checks

- Checks that could not run (their command not installed yet) are tried again once the files change: installing a fresh project's packages turns them back on.
- "It was already failing" is taken only when `try_checks` ran the failing check on a clean copy of the last commit in the same turn (before the change or after it) and it failed there too; otherwise the model is told once more how to show it. A reply after the model's own failed `verify` gets the same note. It is not said after a trivial change or a turn that changed nothing (a question about the failure is answered), when the only failing checks could not run (their command is not installed), nor once Kyro has stopped for them (a workflow's final checks, or three tries).
- The checks of a plan approved to be built now run with every `verify`, as a goal's criteria do, until the work is proven after a change: the plan is built, and later work is not held to them. Those that only look at files prove no change of code (see Workflows).
- In host mode, a change made on the host in the turn is tried there: the model is asked once to run it on the host and say what it printed.
- The reviewer and the critic are told to picture a change with a screen at both widths and compare it with the request.
