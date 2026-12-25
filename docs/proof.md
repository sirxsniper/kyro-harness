# Proving the work

A change is done when something proved it after the last edit: the project's checks, a command that runs what was built, or pictures of the screen it changed. Kyro holds the model to that when it tries to finish, whatever the project has.

## When the model finishes a change

- **The project has checks** (KYRO.md's `## Checks`, or found from its files: `go.mod`, `package.json`, pytest, Cargo, .NET, Gradle, CMake's `ctest`, Deno, a Makefile's `test:`): Kyro runs them itself. A failure goes back to the model, up to three times.
- **It has none**, or none can run here: the model is asked to prove the change itself. It runs the script with sample input, starts the server in the background and sends it a request, or writes a small test under `$KYRO_TMP`, and passes those commands to `verify`. Checks that only look at files (`ls`, `cat`, `grep`, `test -f`, `Get-ChildItem`...) or at the code's syntax (`node --check`, `php -l`, `python -m py_compile`, `true`) are refused: they prove nothing about what was built, and neither do they when the project's own checks ran no test (pytest found none). A check that starts a server (`php -S`, `python -m http.server`, `npm run dev`...) is refused too: it would hold `verify` until its time limit. It is asked at most twice a turn; a reply that says `Not verified:` and why, after one ask, ends the turn.
- **A changed file draws a screen**: it is pictured after the last change, one shot 1024 pixels wide or more and one 480 or less (1280×800 and 390×844), whatever the checks said. A desktop app or a game gets a picture of its own window instead. Asked again after a later change (a fix of what the pictures showed), twice a turn at most. When the checks passed on the files as they are and only the pictures are missing, the checks are not run again. In a project with no checks, pictures of every changed page prove a change of pages alone; a window's picture never proves a desktop program alone, as it shows nothing of what its buttons do.
- **A trivial change** costs no extra step: the docs only, comments or blank lines only, or two lines or fewer in one file that was there already. It is the turn's own change that counts: a one-line fix of a file an earlier turn left unproven is trivial.
- A reply that ends with a question is asked for proof all the same: an offer of more work ("Want me to add a footer?") leaves the work as unproven as "Done." does.

The finish rule at the end of the system prompt says the same, and asks the reply to end with `Checked:` (each command and what it printed, each screenshot and what it showed) or `Not verified:` and why. The line under the turn shows what proved the work (the checks that passed, each picture with its size) and, when the work is not verified, which pictures are still missing, whatever the reply says. A one-task run (`kyro -p`) ends with code 2 when the work is not verified and the reply does not say so.

## Which files draw a screen

- web pages, styles and components (`.html`, `.css`, `.jsx`, `.tsx`, `.vue`, `.svelte`, templates...), and in a web project (an HTML file at its top or one folder down, not a test report's or a build's, or a `package.json` of a front end: React, Vue, Vite...; a server's alone such as Express is not one) its scripts too: a canvas game's `game.js` alone needs its pictures. A test, a setting (`*.test.*`, `*.spec.*`, `__tests__/`, `*.config.*`), a server's code (`server.js`, `server/`, `api/`, `routes/`...) and a test report (`coverage/`) draw none;
- a PHP file that holds markup (a page of a plain `php -S` site), and any file under `templates/`, `views/` or `components/`;
- a window: a Python program that imports tkinter, pygame, PyQt or PySide (or a `.pyw`), Go with fyne or ebiten, Rust with egui or eframe, C# with WinForms or WPF (and `.xaml`), and an Electron app's main script and pages.

A phone app's screens (Swift, Kotlin) cannot be pictured here and need none. Files a shell command wrote are named one by one, so a page a generator made needs its pictures like one written with `write_file`; a big or binary file's lines are never read for it. At the end of the turn Kyro also compares the files with the turn's snapshot, or with what the turn's last `verify` left, so changes a background job, a hook or an agent with a record of its own made are checked too, each from the time it was made. What a check wrote (a build's output, a test report) is the check's, not a change; nor is a picture saved in the project (most often the model's own screenshot, which counts as one when read), nor a file the user sent by remote control, nor a file the turn made and deleted again (a scratch test).

## Honest pictures

A picture counts only when it shows the page as it works:

- a page that logged a script error, answered with status 400 or more, shows a PHP error or a Python traceback, or is the browser's own error page counts for nothing, and the result says why. The status is asked for as a browser asks, so a single-page app's route that its server answers only for browsers counts;
- a page opened from disk whose scripts the browser will not load from there (modules, `fetch`) is to be served instead, and the result says how;
- nothing answering at an address is an error before any picture: start the server first;
- a `file://` page that is not there is an error too;
- a window that shows a single colour counts for nothing.

Each picture's result asks the model to list what the request asks to see there, mark each seen, wrong or missing, fix what is wrong and shoot again, and never to call a visible fault a capture artifact.

## The tools

- `screenshot` pictures a page at the size asked for (the top of it). With `window` in place of `url` it pictures the window of a program the session started in the background: by its job (`job 3`), its PID or its title. Only windows of the session's jobs, and of what they started, are ever pictured; on Windows with the system's own window capture, on macOS with `screencapture`, on Linux with `xdotool` and ImageMagick's `import`.
- `browser` has `viewport` (`mobile` for a phone's 390×844, with touch and the page's own viewport rules, or any `width` and `height`), `press` with `hold_ms` for a game's keys, and `wait` with `ms`.
- A picture the model took itself (a Playwright shot, a capture of its own) counts when `read_file` reads it after the last change: wide at 1024 pixels or more, narrow at a phone's width (also at twice or three times it).

Every picture sent to the model is at most 2000 pixels on its long edge; the file saved keeps the size asked for.

## Other checks

- Checks that could not run (their command not installed yet) are tried again once the files change: installing a fresh project's packages turns them back on.
- "It was already failing" is taken only when `try_checks` ran the failing check on a clean copy of the last commit in the same turn (before the change or after it) and it failed there too; otherwise the model is told once more how to show it. A reply after the model's own failed `verify` gets the same note. It is not said after a trivial change or a turn that changed nothing (a question about the failure is answered), when the only failing checks could not run (their command is not installed), nor once Kyro has stopped for them (a workflow's final checks, or three tries).
- The checks of a plan approved to be built now run with every `verify`, as a goal's criteria do, until the work is proven after a change: the plan is built, and later work is not held to them.
- In host mode, a change made on the host in the turn is tried there: the model is asked once to run it on the host and say what it printed.
- The reviewer and the critic are told to picture a change with a screen at both widths and compare it with the request.
