# The Kyro Code banner

`docs/brand/banner.svg` is made by `gen_banner.py`: KYRO gathers from dust, and CODE is written from top to bottom in a chip as tall as the letters. A light runs round the chip and a band crosses the word. Motion stops for anyone who turns it off.

    python3 -I scripts/brand/gen_banner.py e docs/brand/banner.svg

Option `e` is the chosen design. Options `a` to `d` are the earlier ones, kept for comparison.

The terminal logo (internal/tui/logo.go) should follow this design, with CODE written top to bottom beside KYRO; see issue #1.

The fonts are Geist and Geist Mono, under the SIL Open Font License 1.1.
