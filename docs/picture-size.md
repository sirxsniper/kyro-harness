# Picture size

Every picture Kyro sends to a model is at most 2000 pixels on its long edge. A Retina screenshot or a design reference of 2880×1800 or more costs thousands of prompt tokens and a slow read on a local model, and shows a layout no better than one at 2000 pixels.

## What is scaled

- pictures `read_file` reads;
- pictures the `screenshot` and `browser` tools take, of a page or a window (the file saved keeps its size);
- pictures returned by MCP tools;
- pictures attached with `@`, pasted with Ctrl+V (Alt+V on Windows) or dropped on the terminal;
- pictures in a session reopened with `kyro -c` or `--resume`, when the session kept them.

A screenshot in a reopened session keeps the size it was sent at.

## How

The picture is scaled down to 2000 pixels on its long edge, its shape kept; each new pixel is the average of the area it covers, so thin lines and small text stay readable. A PNG stays a PNG; a JPEG stays a JPEG, written at quality 85. A picture already 2000 pixels or less on both edges is sent exactly as it is. GIF and WebP pictures are sent as they are.

The scaled copy is the one in the conversation and in the session log, so a reopened session sends the same picture. When `read_file` scales a picture it tells the model, for example `Image shot.png (612 KB, scaled from 2880×1800 to 2000×1250) attached.`, so coordinates read off the picture can be mapped back.

A picture kept in an older session log is scaled when the session is reopened, except one with signed reasoning after it (Anthropic): the server refuses that reasoning once the picture before it changed, so it goes as it was sent.

Scaling uses only Go's standard library and works the same on Windows, macOS and Linux.
