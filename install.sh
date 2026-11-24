#!/bin/sh
# Kyro Harness installer for macOS and Linux.
#   curl -fsSL <install.sh address> | sh
# While the repository is private this needs a GitHub sign-in: the GitHub CLI
# (gh auth login) or a token in KYRO_GITHUB_TOKEN.
set -eu

REPO="sirxsniper/kyro-harness"
KYRO_DIR="${KYRO_HOME:-$HOME/.kyro}"
BIN_DIR="$KYRO_DIR/bin"

blue() { printf '\033[1;38;2;127;165;255m%s\033[0m' "$1"; }
ok() { printf '  \033[32m✓\033[0m %-11s \033[2m%s\033[0m\n' "$1" "$2"; }
fail() { printf '  \033[31m✗\033[0m %s\n' "$1" >&2; exit 1; }

printf '\n  %s\n\n' "$(blue 'Kyro Harness installer')"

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
  fail "cannot read the latest release. The repository is private: run 'gh auth login' first, or set KYRO_GITHUB_TOKEN."

tag=$(printf '%s' "$rel" | tr ',' '\n' | grep -m1 '"tag_name"' | sed 's/.*"tag_name": *"\([^"]*\)".*/\1/')

asset_id() {
  printf '%s' "$rel" | tr ',' '\n' | awk -v n="\"$1\"" '
    /"id":/ { line=$0; gsub(/[^0-9]/, "", line); id=line }
    /"name":/ { if (index($0, n)) { print id; exit } }'
}

bin_id=$(asset_id "$asset")
sum_id=$(asset_id "checksums.txt")
[ -n "$bin_id" ] || fail "release $tag has no build for $os $arch"

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
api "https://api.github.com/repos/$REPO/releases/assets/$bin_id" "application/octet-stream" > "$tmp/kyro" ||
  fail "download failed"
size=$(wc -c < "$tmp/kyro" | tr -d ' ')
ok "Download" "kyro $tag · $((size / 1048576)).$(( (size % 1048576) * 10 / 1048576 )) MB"

if [ -n "$sum_id" ]; then
  api "https://api.github.com/repos/$REPO/releases/assets/$sum_id" "application/octet-stream" > "$tmp/sums" || fail "checksum download failed"
  want=$(awk -v n="$asset" '$2 == n || $2 == "*"n { print $1 }' "$tmp/sums")
  if command -v shasum >/dev/null 2>&1; then
    got=$(shasum -a 256 "$tmp/kyro" | awk '{print $1}')
  else
    got=$(sha256sum "$tmp/kyro" | awk '{print $1}')
  fi
  [ -n "$want" ] && [ "$want" = "$got" ] || fail "checksum does not match; nothing was installed"
  ok "Verified" "checksum"
fi

mkdir -p "$BIN_DIR"
chmod +x "$tmp/kyro"
mv "$tmp/kyro" "$BIN_DIR/kyro"
ok "Installed" "$BIN_DIR/kyro"

line="export PATH=\"$BIN_DIR:\$PATH\""
case "${SHELL##*/}" in
  zsh) rc="$HOME/.zshrc" ;;
  bash) if [ "$os" = darwin ]; then rc="$HOME/.bash_profile"; else rc="$HOME/.bashrc"; fi ;;
  fish) rc="$HOME/.config/fish/config.fish"; line="fish_add_path $BIN_DIR" ;;
  *) rc="$HOME/.profile" ;;
esac
case ":$PATH:" in
  *":$BIN_DIR:"*) ok "PATH" "already set" ;;
  *)
    mkdir -p "$(dirname "$rc")"
    if ! grep -qs "$BIN_DIR" "$rc"; then
      printf '\n# Kyro Harness\n%s\n' "$line" >> "$rc"
    fi
    ok "PATH" "added to ${rc#$HOME/}"
    ;;
esac

if ! command -v rg >/dev/null 2>&1; then
  if [ "$os" = darwin ]; then how="brew install ripgrep"; else how="your package manager's ripgrep"; fi
  printf '  \033[2m· optional: %s makes search faster\033[0m\n' "$how"
fi
printf '\n  Done. Open a new terminal and type %s.\n\n' "$(blue kyro)"
