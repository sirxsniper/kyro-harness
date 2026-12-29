# Kyro Cloud: Sparky, pictures and songs

Kyro Cloud is your Kyro console's own service: **Sparky** (chat, 1M context, sees pictures, calls tools, reasons from low to xhigh), **pictures** (made new, or changed from 1 to 3 of yours; with the background removed, upscaled, faces restored, a face animated) and **songs**. The console holds the service's key. Kyro Code and Kyro Desktop never see it: they talk only to the console, with your Kyro account's sign-in.

## Who sees it

Kyro Cloud shows only for a console you signed in to with your Kyro account (`kyro login`, `/connect`, or Connect in Kyro Desktop), and only while the console says it is on for your account. A console set up with an API key has none: sign in instead of the key to use it. The console's owner switches Kyro Cloud off for everyone or for one member.

## Sparky in /model

`/model` has a **Kyro Cloud** heading with Sparky under it, and Kyro Desktop's model picker the same group. Pick it like any model, or start with `--model "Kyro Cloud/Sparky"`. It loads nothing and unloads nothing on the console: Sparky runs elsewhere, also while the PC's engine is off, and many conversations at once, so helpers never take turns on it. It is never picked as the vision model by itself; choose it for that in `/model` if you want.

A saved Kyro Cloud model is kept whatever a start finds. Signed out, the start says `Not signed in to this Kyro console: sign in with /connect.`; switched off, it says the console's words; on a console without Kyro Cloud (an older version, after a rollback), `Kyro Cloud is not on kyro (it may be running an older version). Pick another model with /model.` Kyro never picks another model for you then.

`/connect` has a Kyro Cloud row: `on · through kyro with your Kyro sign-in`, `switched off for your account on kyro`, `switched off on kyro`, `sign in to kyro first (/connect)` or `not set up on kyro`, with what it has (`chat: Sparky · pictures · songs`).

## The three tools

With Kyro Cloud on, every chat model gets three tools, local models included (`retouch_picture` while the console has picture tools, `make_song` while it has a song model; a console answering that its service is down keeps the tools it had):

| Tool | Does | Takes |
| --- | --- | --- |
| `make_picture` | a new picture, or 1 to 3 of yours changed (`images`, a PNG `mask`, `fine` for a finer, slower pass) | 20 to 60 s; a change up to 3 minutes |
| `retouch_picture` | `remove_background` (a transparent PNG), `upscale` (2× or 4×, at most 2048×2048 out), `restore_face`, `animate` (a GIF and a WebP of a face: wink, laugh, nod, surprised, kiss, waving-head-tilt) | 5 to 30 s |
| `make_song` | a song with lyrics you give or ones it writes, or instrumental; 10 s to 10 minutes (5 for members), mp3 or wav (wav up to 2 minutes) | about as long as the song, plus up to 2 minutes for the first after a quiet spell |

The three definitions together are about 700 tokens, in every request of a signed-in session. `"kyro_cloud": {"tools": false}` in `~/.kyro/settings.json` turns them off (Sparky stays in `/model`). Subagents never use them.

The model gets the saved file's path and its facts, never the picture itself: it reads the file when it wants to look. A song's result gives its title, style and lyrics.

Pictures you give are fitted before they go: at most 2048 on the long edge and 4 megapixels (1 megapixel to animate), a phone photo turned upright by its EXIF orientation, a PNG's transparency kept. A WebP is sent as it is when it fits; a larger one is refused (convert it to PNG or JPEG). `upscale` keeps its result within 4 megapixels: 4× only for a picture of at most 512×512, else 2×, and the result says so.

### The tool list stays as the conversation began

The tools are decided when a conversation starts afresh (a new process, `/new`, a compaction, a reopened conversation), from the last state the console really answered, which Kyro keeps in `~/.kyro/cache/kyro-cloud/<console>.json` (no token in it; a sign-out deletes it). A start takes the kept state when it is under 7 days old and for the same sign-in, and asks the console beside connecting the model for the next start; only with nothing kept does a start without the screen (`kyro -p`, `--rpc`) wait for the answer, 3 s at most. So a slow network never changes the prompt start, nor holds up a run whose model is elsewhere. Within a conversation the list never changes: switched off mid-way, the tools stay listed and each call answers the console's line without a request; the next new conversation no longer has them. Switched on again, they come back at the next one, the same bytes.

## Where the files go

`~/.kyro/media/<project>/` (Kyro Desktop: its own home's `media`), outside git, named `2026-12-28-153012-red-fox-sitting-in-snow.png` (the date, the time and the first words); a clash gets `-2`. `save_as` puts it in the project (its extension is the file's real one), and never over a file that is there: `There is already a file at <path>. Give another save_as.` A `save_as` that names a folder (`.`, `assets/`, `assets/..`, a folder that is there) is refused before anything is sent: `save_as assets/ is a folder: give it a file name, such as assets/picture.png.` `"kyro_cloud": {"folder": "D:/Made/{project}"}` changes the folder. A song has a `.txt` beside it with its title, style, where it was made, its licence and its lyrics. An animation keeps its GIF, its WebP and a still PNG (`<name>.poster.png`), side by side wherever the GIF goes; a file of those names that is there already stays, and Kyro's takes `-2` (`<name>-2.webp`, `<name>.poster-2.png`). Kyro never deletes anything there.

In the terminal each file gets a line under its call, linked to the file: `⎿ saved …\2026-12-28-153012-red-fox.png · 1024×1024 · 2.1 MB`, a song `· 2:00 · 4.6 MB · lyrics: ….txt`. Pictures are also drawn where the terminal draws pictures (see [pictures.md](pictures.md)). `kyro -p` says each on stderr and lists them in `--output json`'s `media` (see [headless.md](headless.md#output)). Kyro Desktop shows pictures and plays songs in the conversation.

## Times and waits

One picture call of a session runs at a time; the console makes one picture at a time for everyone (its owner's first) and says so while it waits (`Waiting for Kyro Cloud's picture maker (1 ahead)`). Another app of your account making a picture is waited for (`Waiting for your other Kyro Cloud picture to finish`). A picture call stops after 8 minutes, or a minute with nothing at all from the console. A song is asked after every 5 s (`Writing the lyrics…`, `Queued (1 ahead)…`, `Making the song · 0:41`, `Downloading the song · 4.8 MB`); Kyro waits 2 minutes plus one and a half times its length plus 5 minutes, 25 minutes at most. Esc, or Kyro's wait running out, leaves the song being made: `The song is still being made by Kyro Cloud (id ks1_…). Call make_song with song_id "ks1_…" to get it; Kyro Cloud keeps it for 24 hours.` Esc on a picture: `Stopped. Kyro Cloud may still finish the picture, but it will not be saved.`

## What a call can answer

Each is one plain line, for you and the model:

| Case | Line |
| --- | --- |
| Signed out | `Kyro Cloud needs your Kyro sign-in on kyro: sign in with /connect.` |
| Sign-in ended | `Your Kyro sign-in has ended: sign in again with /connect.` |
| Switched off, for you or everyone; not set up | the console's words (`Kyro Cloud is switched off for your account. Ask the console's owner to switch it on.`) |
| Busy, short of memory, too many pictures in chats, your hourly limit, down, too slow, refused | the console's words, and `Kyro tried for N s.` when Kyro waited itself |
| A picture that is not there | `There is no picture at <path>.` |
| Not a picture Kyro Cloud takes | `<path> is not a PNG, JPEG or WebP picture.` |
| Too large after fitting | `<path> is larger than Kyro Cloud takes (12 MB).` |
| A WebP over the limits | `<path> is a WebP picture larger than Kyro Cloud takes; convert it to PNG or JPEG.` |
| WAV too long | `A WAV song can be at most 2 minutes here; ask for mp3 for a longer one.` |
| Disk full | `Could not save the picture to <path>: <why>.` |
| A console without Kyro Cloud | `Kyro Cloud is not on kyro (it may be running an older version). Pick another model with /model.` |

## Permissions

A call sends words, and maybe pictures, off this computer: it is judged as the web is, allowed in Auto, asked in Ask. Each picture it sends is judged as `read_file` reads it, so a secret file is never sent unasked; one from outside the project (and Kyro's own folder, where Kyro Cloud's pictures are) is asked about in Auto too, and one on another computer's share or a device (`\\host\share`) is never sent; `save_as` as `write_file` writes the file the tool writes (its extension the file's, and an animation's WebP and still or a song's `.txt` beside it). Rules may name the tools (`"allow": ["make_picture"]`). A run without the screen needs `--mode auto` or `--allow make_picture` (and the others). See [permissions.md](permissions.md).

## Licence

Songs are for personal use only (music made with ACE Music): the song's result, its `.txt` and Kyro Desktop's player say so.
