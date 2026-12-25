# Using a page in the browser

The `browser` tool lets the model use a page it builds: open it, fill in its form, click its buttons and see what goes wrong. It starts the Chrome, Chromium, Edge or Brave that is installed, with no window, on a throwaway profile: never your own profile, sign-ins or cookies. `screenshot` stays the quick way to look at a page at desktop and phone widths.

## What it can do

| Action | What it does |
| --- | --- |
| `open` | Opens an address or a local file; with `width` and `height`, or `mobile`, it lays the page out at that size from the start, as `viewport` does. |
| `read` | The page as short lines of text, with a ref such as `e12` for each thing that can be clicked or typed into. `text` keeps only the lines with that text. A long page is cut, and it says what was left out. |
| `click`, `type`, `select` | Clicks, fills in a field (`enter` presses Enter after it) or picks an option, by ref. |
| `press` | A key or a combination: `Enter`, `Escape`, `Control+a`; `hold_ms` holds it down, for a game. |
| `scroll` | `up`, `down`, `top`, `bottom`, or to a ref. |
| `wait` | Until a text shows, until the page is quiet, or for `ms` milliseconds (a game, an animation). |
| `screenshot` | A picture of what the page shows now; with `full`, of all of it. It says what was done on the page before it. It counts as proof only of a page that answered and logged no script error, with all of the page in it and nothing fixed over it (an open menu, also one in a sticky header, a dialog), once the model wrote what it saw in it (see [Proving the work](proof.md)). |
| `viewport` | The page's size: `mobile` for a phone's 390×844, with touch and the page's own viewport rules, or any `width` and `height`. It holds until the browser closes. |
| `console` | Console errors and failed requests since the last look. |
| `back`, `close` | The page before; the end of the browser. |

An action that changes the page answers in a few lines: the address and title if they changed, the text that came and went, and new errors.

## What it asks

Opening a page is judged like a screenshot of it: a web address asks in Ask, a file of the project does not, and a secret file asks.

Clicking, typing, pressing a key and selecting ask nothing on a page of this machine: a local file, `localhost` or `127.0.0.1`. On any other site they ask in Ask, and the question says what is clicked or typed. Allowing it for the session covers that site alone; allowing web pages does not cover it.

On other sites Kyro never types into password or payment fields, in any mode. Fill those in yourself, in your own browser.

## What a page cannot do

- Lead somewhere the model may not go without asking: a link or redirect to another site is stopped and reported, and the model has to `open` it. A page of another site may not lead to this machine or the local network, nor send requests there; only what a frame of yet another site inside the page sends by itself is not watched.
- Give orders: its text reaches the model marked as web content.
- Download files, open a file picker or a new window. A new window's address is reported instead.
- Hang the session: alerts and questions are answered at once and reported, each action has a time limit, and Esc stops it. A page that crashes gives one line, and the next `open` starts afresh.

## When it ends

A session has one browser, started on first use and shared with its subagents. It ends on `close`, after 10 minutes without use, with `/clear` and when the session ends. It also ends when Kyro is stopped by force, and a profile left behind is removed at a later start.

Uploading files, the clipboard keys and the inside of frames from other sites are not supported.
