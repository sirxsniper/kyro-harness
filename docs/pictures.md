# Pictures in the conversation

The screenshot tool's pictures, and the pictures you attach to a message with `@`, show as small pictures in the conversation, under their line, in terminals that can draw them. Everywhere else the line stays as it is: the tool's line with the picture's size, or the attached file's name under your message.

## Where they show

| Terminal | Full window | Classic screen |
| --- | --- | --- |
| kitty | yes | yes |
| Ghostty | yes | yes |
| WezTerm | the line | yes (iTerm2 inline images) |
| iTerm2 | the line | yes |
| Windows Terminal | the line | yes (sixel) |
| macOS Terminal, the Windows console, VS Code, others | the line | the line |
| anything inside tmux or screen | the line | the line |

In the full window a picture is drawn with the Kitty graphics protocol's Unicode placeholders. The picture is sent to the terminal once, and the rows that show it are ordinary cells of the screen: it scrolls with the conversation, is cut at the window's edge like text, is drawn again whenever the screen is, and never covers the sidebar, the input or a box. Terminals that draw pictures only on top of the text (iTerm2's inline images, sixel) cannot do that, so the full window keeps the line there.

The classic screen prints the conversation into the terminal's own scrollback, which no frame draws over, so it can use those too: each picture is drawn into rows kept for it.

Kyro tells which terminal it runs in from its environment (`TERM`, `TERM_PROGRAM`, `KITTY_WINDOW_ID`, `GHOSTTY_RESOURCES_DIR`, `WEZTERM_PANE`, `LC_TERMINAL`, `WT_SESSION` and the like). It never asks the terminal, whose answer would arrive among the keys you type. Over SSH, kitty and Ghostty are still known by `TERM`, and iTerm2 by `LC_TERMINAL` when your SSH client sends it.

## Pictures Kyro Cloud made

A picture `make_picture` or `retouch_picture` made is drawn the same way under its call, with a line linked to the saved file: `⎿ saved …6-12-28-153012-red-fox.png · 1024×1024 · 2.1 MB`. Only PNG and JPEG are drawn; an animation shows its still, a WebP only its line. The picture is never sent to the model, which gets the file's path (see [kyro-cloud.md](kyro-cloud.md)).

## Settings

In `~/.kyro/settings.json`, or `/settings` → Screen → Pictures in the conversation:

```json
{
  "inline_pictures": "auto",
  "picture_rows": 12
}
```

- `inline_pictures`: `auto` (the default) draws pictures in the terminals above; `on` also draws them with Kitty placeholders in a terminal Kyro does not know (try it if yours has Kitty graphics with placeholders), while the terminals in the table keep what they have there; `off` keeps the lines only. Inside tmux or screen pictures stay off whatever the setting.
- `picture_rows`: the most rows a picture takes, from 3 to 40 (12 by default). A picture is never drawn larger than its own pixels, and takes fewer rows in a narrow window. On the classic screen an iTerm2 or sixel picture also takes at most the window's height less two rows, so a short window still draws it whole.

A picture is scaled down before it is sent, to about twice the pixels it is shown at, so a large screenshot costs the terminal little. Pictures in PNG, JPEG and GIF are drawn; others keep their line.
