# The Kyro Code banner

`docs/brand/banner.svg` is made by `gen_banner.py`: KYRO gathers from dust, and CODE is written from top to bottom in a chip as tall as the letters. A light runs round the chip and a band crosses the word. Motion stops for anyone who turns it off.

    python3 -I scripts/brand/gen_banner.py e docs/brand/banner.svg

Option `e` is the chosen design. Options `a` to `d` are the earlier ones, kept for comparison.

The terminal logo (internal/tui/logo.go) follows this design: CODE written top to bottom in a chip as tall as KYRO (four rows, KYRO half a row lower), its rows growing from the top and its letters coming in order as the logo opens, and a light running round it, in the header, the start banner and the work view. On a narrow header the chip gives way first; see issue #1.

The fonts are Geist and Geist Mono, under the SIL Open Font License 1.1.
