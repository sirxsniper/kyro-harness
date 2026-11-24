#!/bin/bash
# Makes the README screenshots in docs/screenshots: runs Kyro in a
# pseudo-terminal on a small demo project, replays the recording into an
# HTML page of the final screen and takes a 2x screenshot of it.
#
#   scripts/shots/make.sh                 every scene
#   scripts/shots/make.sh fix config      only these
#   scripts/shots/make.sh --render fix    render again from the last recording
#
# Scenes: start fix context permission workflow work config, and model (not in
# the default set: with one model on the server the picker is nearly empty).
#
# Needs chromium (or CHROME), Go, and:
#   KYRO_TEST_URL, KYRO_TEST_KEY   the model server and its key; they go into a
#                                  settings file under SHOTS_WORK, nowhere else
#   SHOTS_WORK                     scratch folder, not under /tmp
#                                  (default: ${XDG_CACHE_HOME:-~/.cache}/kyro-shots)
#   SHOTS_DEMO                     the demo project to copy for every run
#                                  (default: $SHOTS_WORK/template/weather-cli)
#   SHOTS_FONTS                    where Geist and Geist Mono are kept
#                                  (default: $SHOTS_WORK/fonts; fetched once)
#   SHOTS_MODEL                    model name on the server (default: kyro)
#   SHOTS_USER                     the user the demo home is shown as (default: sam)
#
# On Linux the runs happen in a private mount namespace where the demo home
# is mounted at /home/$SHOTS_USER, so no path on screen shows where the
# scratch folder really is, and /tmp is a private empty folder, so nothing
# the agent writes there outlives the run. Nothing outside the run sees
# these mounts. Questions get their first choice and reviewer and critic
# subagents may start; every other permission prompt is declined.
set -euo pipefail

repo=$(cd "$(dirname "$0")/../.." && pwd)
work=${SHOTS_WORK:-${XDG_CACHE_HOME:-$HOME/.cache}/kyro-shots}
demo=${SHOTS_DEMO:-$work/template/weather-cli}
fonts=${SHOTS_FONTS:-$work/fonts}
model=${SHOTS_MODEL:-kyro}
chrome=${CHROME:-chromium}
out=$repo/docs/screenshots
cols=120
render_only=0
if [ "${1:-}" = "--render" ]; then
  render_only=1
  shift
fi
scenes=("$@")
[ ${#scenes[@]} -gt 0 ] || scenes=(start fix context permission workflow work config)

mkdir -p "$work/rec" "$work/page" "$out"
home=$work/home
project=$home/code/weather-cli
# Where the run sees the demo home.
shown=$home
if unshare --user --map-current-user --mount --keep-caps true 2>/dev/null; then
  shown=/home/${SHOTS_USER:-sam}
fi
bin=$work/kyro
render=$work/shots

say() { printf '\033[1m%s\033[0m\n' "$*" >&2; }

build() {
  say "Building Kyro and the renderer"
  (cd "$repo" && nice -n 19 go build -trimpath -ldflags "-s -w" -o "$bin" ./cmd/kyro)
  (cd "$repo/scripts/shots" && nice -n 19 go build -o "$render" .)
}

# fetch_fonts downloads Geist and Geist Mono from Google Fonts once and
# writes a stylesheet that points at the local files.
fetch_fonts() {
  [ -s "$fonts/shots.css" ] && return
  say "Fetching Geist and Geist Mono"
  mkdir -p "$fonts"
  local ua="Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0 Safari/537.36"
  local css
  css=$(curl -fsS -A "$ua" "https://fonts.googleapis.com/css2?family=Geist:wght@400;500;600;700&family=Geist+Mono:wght@400;500;600;700&display=block")
  local url file
  for url in $(printf '%s' "$css" | grep -o 'https://fonts.gstatic.com/[^)]*' | sort -u); do
    file=$(printf '%s' "$url" | sed -E 's#https://fonts.gstatic.com/s/([a-z]+)/v[0-9]+/#\1-#')
    [ -s "$fonts/$file" ] || curl -fsS -A "$ua" -o "$fonts/$file" "$url"
  done
  printf '%s\n' "$css" | sed -E "s#https://fonts.gstatic.com/s/([a-z]+)/v[0-9]+/#file://$fonts/\1-#" > "$fonts/shots.css"
}

# fresh_project copies the demo into ~/code/weather-cli as a git repository,
# and makes a Kyro home with the server, the model and the folder trusted.
# With "fixed", the demo's conversion bug is fixed in a second commit.
fresh_project() {
  local mode=$1 fixed=${2:-}
  rm -rf "$home"
  mkdir -p "$home/code" "$home/.kyro"
  cp -R "$demo" "$project"
  (
    cd "$project"
    export GIT_AUTHOR_NAME=dev GIT_AUTHOR_EMAIL=dev@example.com GIT_COMMITTER_NAME=dev GIT_COMMITTER_EMAIL=dev@example.com
    git init -q -b main
    git add -A
    git commit -qm "Parse hourly exports and print a daily forecast"
    if [ "$fixed" = fixed ]; then
      sed -i 's|return f - 32\*5/9|return (f - 32) * 5 / 9|' internal/units/units.go
      git commit -qam "Fix the Fahrenheit to Celsius conversion"
    fi
  )
  (
    umask 077
    printf '{\n  "providers": [{"name": "local", "kind": "openai", "base_url": "%s", "key_env": "KYRO_TEST_KEY"}],\n  "model": {"provider": "local", "model": "%s"},\n  "mode": "%s",\n  "updates": "off"\n}\n' \
      "$KYRO_TEST_URL" "$model" "$mode" > "$home/.kyro/settings.json"
    printf '{\n  "%s": "2026-11-24T09:00:00Z"\n}\n' "$shown/code/weather-cli" > "$home/.kyro/trusted.json"
  )
}

# ---- driving Kyro --------------------------------------------------------

# ns_setup runs inside the private namespace: /home is rebuilt as it was,
# plus the demo home at $1, and the run starts in the project there.
ns_setup='
set -e
mount --rbind /home /mnt
mount -t tmpfs -o mode=755 tmpfs /home
for d in /mnt/*; do
  [ -d "$d" ] || continue
  mkdir -p "/home/${d##*/}"
  mount --rbind "$d" "/home/${d##*/}"
done
mkdir -p "$1"
mount --bind "$2" "$1"
mount -t tmpfs -o mode=1777 tmpfs /tmp
cd "$1/code/weather-cli"
export HOME="$1" KYRO_HOME="$1/.kyro" PWD="$1/code/weather-cli"
shift 2
exec "$@"
'

log= tim= fd=

send() { printf '%b' "$1" >&"$fd"; }
pause() { sleep "$1"; }
enter() { pause 0.4; send '\r'; }

# wait_for waits until the screen output holds the text, up to $2 seconds.
wait_for() {
  local text=$1 limit=${2:-60} t=0
  until grep -qF -- "$text" "$log" 2>/dev/null; do
    sleep 0.25
    t=$((t + 1))
    if [ $t -ge $((limit * 4)) ]; then
      say "  gave up waiting for: $text"
      return 1
    fi
  done
}

# record runs Kyro with the given flags while the scene's player types.
record() {
  local name=$1 rows=$2 player=$3
  shift 3
  log=$work/rec/$name.log
  tim=$work/rec/$name.tim
  local fifo=$work/rec/$name.in pidf=$work/rec/$name.pid
  rm -f "$fifo" "$pidf" "$log" "$tim"
  mkfifo "$fifo"
  (
    export TERM=xterm-256color COLORTERM=truecolor COLORFGBG='15;0' LANG=C.UTF-8
    unset KYRO_TEST_URL
    local run=(script -q -T "$tim" -c "stty cols $cols rows $rows; echo \$\$ > '$pidf'; exec '$bin' $*" /dev/null)
    if [ "$shown" = "$home" ]; then
      cd "$project"
      export HOME=$home KYRO_HOME=$home/.kyro
      exec "${run[@]}" < "$fifo" > "$log" 2>&1
    fi
    exec unshare --user --map-current-user --mount --keep-caps sh -c "$ns_setup" sh "$shown" "$home" "${run[@]}" < "$fifo" > "$log" 2>&1
  ) &
  local spid=$!
  exec {fd}>"$fifo"
  # Answer the terminal's background-colour question as a dark terminal does.
  wait_for $'\e]11;?' 10 && send '\033]11;rgb:0b0b/1010/2020\033\\\033[1;1R'
  "$player" || true
  # Stop Kyro at once so the screen stays as it is, then whatever it started
  # (language servers, jobs) in its terminal session.
  local pid
  pid=$(cat "$pidf" 2>/dev/null || true)
  if [ -n "$pid" ]; then
    kill -KILL "$pid" 2>/dev/null || true
    pkill -TERM -s "$pid" 2>/dev/null || true
    sleep 0.5
    pkill -KILL -s "$pid" 2>/dev/null || true
  fi
  exec {fd}>&-
  wait "$spid" 2>/dev/null || true
  rm -f "$fifo" "$pidf"
}

# shot renders a recording into docs/screenshots/<name>.png.
#   shot <name> <recording> <rows> [renderer flags]
shot() {
  local name=$1 rec=$2 rows=$3
  shift 3
  local page=$work/page/$name.html png=$work/page/$name.png dims
  dims=$("$render" -log "$work/rec/$rec.log" -timing "$work/rec/$rec.tim" -cols $cols -rows "$rows" \
    -title "kyro — ~/code/weather-cli" -fonts "$fonts/shots.css" -out "$page" "$@")
  # The browser keeps its profile and temporary files in the scratch folder.
  mkdir -p "$work/chrome/tmp"
  TMPDIR=$work/chrome/tmp "$chrome" --headless=new --no-sandbox --disable-gpu --hide-scrollbars \
    --user-data-dir="$work/chrome/profile" --force-device-scale-factor=2 --virtual-time-budget=3000 \
    --window-size="${dims%x*},${dims#*x}" --screenshot="$png" "file://$page" >/dev/null 2>&1
  # Keep the files small: lossless first, a 256-colour palette if still large.
  convert "$png" -strip -define png:compression-level=9 -define png:compression-filter=5 "$out/$name.png"
  if [ "$(stat -c %s "$out/$name.png")" -gt 580000 ]; then
    convert "$png" -strip -dither Riemersma -colors 256 -define png:compression-level=9 "$out/$name.png"
  fi
  say "  $name.png  $(identify -format '%wx%h' "$out/$name.png")  $(( $(stat -c %s "$out/$name.png") / 1024 )) KB"
}

# ---- scenes ----------------------------------------------------------------

play_start() {
  wait_for "Kyro to do something" 15
  pause 2
}
scene_start() {
  if [ $render_only = 0 ]; then
    fresh_project ask
    record start 40 play_start
  fi
  shot start start 40 -cursor
}

play_fix() {
  wait_for "Kyro to do something" 15
  pause 1
  send "go test fails: the daily highs and lows come out wrong. Find the bug and fix it."
  enter
  wait_for "tool calls ·" 240
  pause 2
  send "/context"
  enter
  wait_for "/compact now" 10
  pause 1.5
}
fix_rows=80
scene_fix() {
  if [ $render_only = 0 ]; then
    fresh_project auto
    record fix $fix_rows play_fix --mode auto
  fi
  # The moment the turn ends: the fix, the checks and the reply.
  shot fix fix $fix_rows -until "tool calls ·" -top 6
}
scene_context() {
  # The same session, after /context.
  shot context fix $fix_rows -from "Context  " -cursor
}

play_permission() {
  wait_for "Kyro to do something" 15
  pause 1
  send "Make go test pass."
  enter
  wait_for "Kyro wants to" 180
  pause 1.5
}
scene_permission() {
  if [ $render_only = 0 ]; then
    fresh_project ask
    record permission 60 play_permission --mode ask
  fi
  shot permission permission 60 -top 6
}

# screen prints what the terminal shows right now.
screen() { "$render" -log "$log" -cols $cols -rows "$rows" -text 2>/dev/null; }

# drive_until runs until the text appears or $2 seconds pass. A question
# gets its first choice (the plan is approved) and starting a reviewer or
# critic is allowed; every other permission prompt is declined, so nothing
# risky ever runs unattended.
drive_until() {
  local text=$1 limit=${2:-600} start=$SECONDS now
  while [ $((SECONDS - start)) -lt "$limit" ]; do
    grep -qF -- "$text" "$log" && return 0
    now=$(screen)
    if grep -qE "Kyro wants to use Agent *│" <<<"$now"; then
      send '1'
      pause 2
    elif grep -qF "Kyro wants to" <<<"$now"; then
      say "  declined: $(grep -m1 -A3 'Kyro wants to' <<<"$now" | tail -1 | tr -s ' │' ' ' | cut -c1-80)"
      send '\033'
      pause 2
    elif grep -qF "Kyro asks" <<<"$now"; then
      send '1'
      pause 2
    fi
    sleep 0.5
  done
  return 1
}

play_workflow() {
  wait_for "Kyro to do something" 15
  pause 1
  send "/build add a --units flag that switches between metric and imperial"
  enter
  # Stop once the review is in: the shot is taken as the critique starts.
  drive_until "● Critique" 600 || true
  pause 4
}
scene_workflow() {
  if [ $render_only = 0 ]; then
    fresh_project auto fixed
    record workflow 80 play_workflow --mode auto
  fi
  # During the review: verify passed, the reviewer at work, phases live.
  shot workflow workflow 80 -until "Reviewer started" -wait 14 -from "● Verify"
}

play_work() {
  wait_for "Kyro to do something" 15
  pause 1
  send "/build add a --units flag that switches between metric and imperial"
  enter
  # Open the work view while the reviewer is at work.
  drive_until "Reviewer started" 600 || true
  pause 9
  send '\t'
  pause 3
}
scene_work() {
  if [ $render_only = 0 ]; then
    fresh_project auto fixed
    record work 44 play_work --mode auto
  fi
  shot work work 44
}

play_config() {
  wait_for "Kyro to do something" 15
  pause 1
  send "/config"
  enter
  wait_for "Disaster block" 10
  pause 0.4
  send '\033[B'
  pause 1
}
scene_config() {
  if [ $render_only = 0 ]; then
    fresh_project auto
    record config 50 play_config
  fi
  shot config config 50 -top 6
}

play_model() {
  wait_for "Kyro to do something" 15
  pause 1
  send "/model"
  enter
  wait_for "Choose a model" 15
  pause 1
}
scene_model() {
  if [ $render_only = 0 ]; then
    fresh_project auto
    record model 40 play_model
  fi
  shot model model 40 -top 6
}

# ----------------------------------------------------------------------------

if [ $render_only = 0 ]; then
  : "${KYRO_TEST_URL:?set KYRO_TEST_URL to the model server}"
  : "${KYRO_TEST_KEY:?set KYRO_TEST_KEY to its key}"
  [ -d "$demo" ] || { echo "no demo project at $demo (set SHOTS_DEMO)" >&2; exit 1; }
  build
else
  [ -x "$render" ] || build
fi
fetch_fonts
for s in "${scenes[@]}"; do
  say "Scene: $s"
  "scene_$s"
done
