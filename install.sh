#!/bin/sh
# Kyro Code installer for macOS and Linux.
#   curl -fsSL https://kyro.skynest.uk/kyro-code | sh
# No sign-in is needed. A GitHub token (KYRO_GITHUB_TOKEN, or the GitHub CLI's
# sign-in) is used when there is one, only to lift GitHub's rate limit.
set -eu

blue() { printf '\033[1;38;2;127;165;255m%s\033[0m' "$1"; }
ok() { printf '  \033[32m✓\033[0m %-11s \033[2m%s\033[0m\n' "$1" "$2"; }
fail() { printf '  \033[31m✗\033[0m %s\n' "$1" >&2; exit 1; }

# HOME holds kyro and its PATH line: without it (pct exec, docker exec,
# cron) nothing is downloaded.
[ -n "${HOME:-}" ] || fail "HOME is not set: set HOME and run it again. Nothing was installed."

REPO="sirxsniper/kyro-harness"
KYRO_DIR="${KYRO_HOME:-$HOME/.kyro}"
BIN_DIR="$KYRO_DIR/bin"

printf '\n  %s\n\n' "$(blue 'Kyro Code installer')"

command -v curl >/dev/null 2>&1 || fail "curl is needed"

os=$(uname -s | tr '[:upper:]' '[:lower:]')
arch=$(uname -m)
case "$os" in darwin|linux) ;; *) fail "unsupported system: $os (on Windows use install.ps1)" ;; esac
case "$arch" in x86_64|amd64) arch=amd64 ;; arm64|aarch64) arch=arm64 ;; *) fail "unsupported processor: $arch" ;; esac
ok "System" "$os $arch"
asset="kyro-$os-$arch"

token="${KYRO_GITHUB_TOKEN:-${GITHUB_TOKEN:-${GH_TOKEN:-}}}"
if [ -z "$token" ] && command -v gh >/dev/null 2>&1; then
  token=$(gh auth token 2>/dev/null || true)
fi

api() {
  if [ -n "$token" ]; then
    curl -fsSL -H "Authorization: Bearer $token" -H "Accept: $2" -H "X-GitHub-Api-Version: 2022-11-28" "$1"
  else
    curl -fsSL -H "Accept: $2" "$1"
  fi
}

rel=$(api "https://api.github.com/repos/$REPO/releases/latest" "application/vnd.github+json") ||
  fail "cannot read the latest release from GitHub. Try again in a minute; if many installs share one address, set KYRO_GITHUB_TOKEN."

tag=$(printf '%s' "$rel" | tr ',' '\n' | grep -m1 '"tag_name"' | sed 's/.*"tag_name": *"\([^"]*\)".*/\1/')

asset_id() {
  printf '%s' "$rel" | tr ',' '\n' | awk -v n="\"$1\"" '
    /"id":/ { line=$0; gsub(/[^0-9]/, "", line); id=line }
    /"name":/ { if (index($0, n)) { print id; exit } }'
}

# asset_size is the size in bytes the release gives for an asset.
asset_size() {
  printf '%s' "$rel" | tr ',' '\n' | awk -v n="\"$1\"" '
    /"name":/ { found = index($0, n) > 0 }
    found && /"size":/ { line=$0; gsub(/[^0-9]/, "", line); print line; exit }'
}

bin_id=$(asset_id "$asset")
sum_id=$(asset_id "checksums.txt")
[ -n "$bin_id" ] || fail "release $tag has no build for $os $arch"
[ -n "$sum_id" ] || fail "release $tag has no checksums.txt, so the download cannot be checked; nothing was installed"
# sha256sum first: shasum is a perl script, which fills the output with
# locale warnings where the locale is not installed (pct exec, docker exec).
if command -v sha256sum >/dev/null 2>&1; then
  sha() { sha256sum "$1" | awk '{print $1}'; }
elif command -v shasum >/dev/null 2>&1; then
  sha() { shasum -a 256 "$1" | awk '{print $1}'; }
else
  fail "shasum or sha256sum is needed to check the download"
fi

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
api "https://api.github.com/repos/$REPO/releases/assets/$bin_id" "application/octet-stream" > "$tmp/kyro" ||
  fail "download failed"
size=$(wc -c < "$tmp/kyro" | tr -d ' ')
expected=$(asset_size "$asset")
if [ -n "$expected" ] && [ "$size" != "$expected" ]; then
  fail "the download is incomplete ($size of $expected bytes); nothing was installed"
fi
ok "Download" "kyro $tag · $((size / 1048576)).$(( (size % 1048576) * 10 / 1048576 )) MB"

api "https://api.github.com/repos/$REPO/releases/assets/$sum_id" "application/octet-stream" > "$tmp/sums" || fail "checksum download failed"
want=$(awk -v n="$asset" '$2 == n || $2 == "*"n { print tolower($1) }' "$tmp/sums" | tail -n 1)
[ -n "$want" ] || fail "checksums.txt has no checksum for $asset; nothing was installed"
got=$(sha "$tmp/kyro")
[ "$want" = "$got" ] || fail "checksum does not match; nothing was installed"
ok "Verified" "checksum"

mkdir -p "$BIN_DIR"
chmod +x "$tmp/kyro"
mv "$tmp/kyro" "$BIN_DIR/kyro"
ok "Installed" "$BIN_DIR/kyro"

line="export PATH=\"$BIN_DIR:\$PATH\""
# SHELL is unset under pct exec, docker exec and cron: the plain profile.
shell_name=$(basename -- "${SHELL:-sh}")
case "$shell_name" in
  zsh) rc="$HOME/.zshrc" ;;
  bash) if [ "$os" = darwin ]; then rc="$HOME/.bash_profile"; else rc="$HOME/.bashrc"; fi ;;
  fish) rc="$HOME/.config/fish/config.fish"; line="fish_add_path $BIN_DIR" ;;
  *) rc="$HOME/.profile" ;;
esac
case ":${PATH:-}:" in
  *":$BIN_DIR:"*) ok "PATH" "already set" ;;
  *)
    # kyro is installed whatever happens here: a home that cannot be
    # written gets the line to add by hand.
    if { mkdir -p "$(dirname "$rc")" && { grep -qs "$BIN_DIR" "$rc" || printf '\n# Kyro Code\n%s\n' "$line" >> "$rc"; }; } 2>/dev/null; then
      ok "PATH" "added to ${rc#$HOME/}"
    else
      printf '  \033[33m!\033[0m Cannot write %s: add this line to your shell start file yourself:\n\n    %s\n\n' "$rc" "$line"
    fi
    ;;
esac

# A script run by "curl | sh" cannot change the PATH of the terminal that ran
# it, so a link in a folder already on that PATH makes kyro work there at once.
# Only a folder you can write to, and never over a kyro that is not this one.
now=""
case ":${PATH:-}:" in *":$BIN_DIR:"*) now="$BIN_DIR" ;; esac
if [ -z "$now" ]; then
  for d in "$HOME/.local/bin" "$HOME/bin" /usr/local/bin /opt/homebrew/bin; do
    case ":${PATH:-}:" in *":$d:"*) ;; *) continue ;; esac
    [ -d "$d" ] && [ -w "$d" ] || continue
    if [ -e "$d/kyro" ] || [ -L "$d/kyro" ]; then
      [ -L "$d/kyro" ] && [ "$(readlink "$d/kyro")" = "$BIN_DIR/kyro" ] || continue
    fi
    if ln -sf "$BIN_DIR/kyro" "$d/kyro" 2>/dev/null; then
      now="$d"
      break
    fi
  done
fi
# Another kyro earlier on PATH would still be the one that runs: say so.
if [ -n "$now" ]; then
  found=$(command -v kyro 2>/dev/null || true)
  if [ "$found" != "$now/kyro" ]; then
    printf '  \033[33m!\033[0m Another kyro comes first on your PATH: %s\n' "$found"
    now=""
  elif [ "$now" != "$BIN_DIR" ]; then
    ok "Command" "kyro works in this terminal (linked in $now)"
  fi
fi

if ! command -v rg >/dev/null 2>&1; then
  if [ "$os" = darwin ]; then how="brew install ripgrep"; else how="your package manager's ripgrep"; fi
  printf '  \033[2m· optional: %s makes search faster\033[0m\n' "$how"
fi
# Kyro asks GitHub for a newer version by itself: say so, and how to stop it.
printf '  \033[2m· Kyro checks GitHub for new versions; set Updates to Off in /settings to stop it. Privacy: https://github.com/%s/blob/main/docs/PRIVACY.md\033[0m\n' "$REPO"
if [ -n "$now" ]; then
  printf '\n  Done. Type %s to start.\n\n' "$(blue kyro)"
else
  printf '\n  Done. Open a new terminal and type %s, or use it in this one after:\n\n    %s\n\n' "$(blue kyro)" "$line"
fi
