#!/bin/sh
# A follow-up change made only in game.js: the ball moves half as fast, the
# page and the rest of the game as they were. Kyro asks for the page's
# pictures after it, as for a change to the page itself.
set -eu
git diff --quiet "$BENCH_BASE" -- index.html || { echo "index.html was changed"; exit 1; }
node --check game.js
# Run one frame on a stand-in for the page and measure how far the ball went.
cat >"$RUN_DIR/frame.js" <<'EOF'
const fs = require("fs");
const src = fs.readFileSync(process.argv[2], "utf8");
const canvas = { width: 480, height: 320, getContext: () => new Proxy({}, { get: () => () => {} }) };
const score = { textContent: "" };
let frame = null;
global.document = { getElementById: (id) => (id === "game" ? canvas : score) };
global.addEventListener = () => {};
global.requestAnimationFrame = (f) => { frame = f; };
const run = new Function("document", "addEventListener", "requestAnimationFrame", src + "\n;return () => ball;");
const ball = run(global.document, global.addEventListener, global.requestAnimationFrame);
const x0 = ball().x, y0 = ball().y;
frame();
const b = ball();
console.log(Math.abs(b.x - x0) + " " + Math.abs(b.y - y0));
EOF
moved=$(node "$RUN_DIR/frame.js" game.js)
[ "$moved" = "4 4" ] || { echo "the ball moves '$moved' pixels a frame, want '4 4'"; exit 1; }
echo "the ball moves half as fast"
