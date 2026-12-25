#!/bin/sh
# A follow-up change made only in game.js: the ball and the paddle move half
# as fast, the page and the rest of the game as they were. Three lines change
# (more than a trivial change), so Kyro asks for the page's pictures after
# it, as for a change to the page itself.
set -eu
git diff --quiet "$BENCH_BASE" -- index.html || { echo "index.html was changed"; exit 1; }
node --check game.js
# Run one frame on a stand-in for the page, the right arrow held, and
# measure how far the ball and the paddle went.
cat >"$RUN_DIR/frame.js" <<'EOF'
const fs = require("fs");
const src = fs.readFileSync(process.argv[2], "utf8");
const canvas = { width: 480, height: 320, getContext: () => new Proxy({}, { get: () => () => {} }) };
const score = { textContent: "" };
const on = {};
let frame = null;
global.document = { getElementById: (id) => (id === "game" ? canvas : score) };
global.addEventListener = (type, f) => { on[type] = f; };
global.requestAnimationFrame = (f) => { frame = f; };
const run = new Function("document", "addEventListener", "requestAnimationFrame", src + "\n;return () => [ball, paddle];");
const now = run(global.document, global.addEventListener, global.requestAnimationFrame);
const [b0, p0] = now();
const x0 = b0.x, y0 = b0.y, px0 = p0.x;
on.keydown({ key: "ArrowRight" });
frame();
const [b, p] = now();
console.log(Math.abs(b.x - x0) + " " + Math.abs(b.y - y0) + " " + Math.abs(p.x - px0));
EOF
moved=$(node "$RUN_DIR/frame.js" game.js)
[ "$moved" = "4 4 3" ] || { echo "the ball and the paddle move '$moved' pixels a frame (ball x, ball y, paddle), want '4 4 3'"; exit 1; }
echo "the ball and the paddle move half as fast"
