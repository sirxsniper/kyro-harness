#!/bin/bash
# Builds Kyro Desktop for macOS, on a Mac: the frontend, the window
# (kyro-desktop: Wails v3 on the system's WebKit, so cgo with Xcode's command
# line tools) and the session core (kyro-desktop-core: cmd/kyro with the
# desktop tag, pure Go), put together as "Kyro Desktop.app", signed ad hoc
# (codesign -s -) and zipped with ditto, which keeps the bundle's signature
# and modes:
#
#   desktop/scripts/package-macos.sh [-v 0.1.5] [-a arm64|amd64|universal] [-o dir] [--skip-frontend]
#
#   -v  the version stamped (default: the frontend's package.json, as -dev)
#   -a  the Macs it runs on: arm64 (Apple silicon, the default), amd64
#       (Intel) or universal (both, with lipo; arm64 alone if the Intel
#       window does not build, with a warning)
#   -o  where "Kyro Desktop.app", KyroDesktop-macos-<arch>.zip and
#       checksums.txt go (default desktop/bin/macos)
#   --skip-frontend  use frontend/dist as it is
#
# Needs Go (desktop/go.mod's), Node 22+ and npm (for the frontend) and
# Xcode's command line tools (xcode-select --install). Nothing is
# notarised: an ad hoc signature is for the Mac it is opened on, and it
# does not expire. docs/desktop/MACOS.md says how the app is opened the
# first time.
set -euo pipefail

desk=$(cd "$(dirname "$0")/.." && pwd)
root=$(cd "$desk/.." && pwd)
version=""
arch=arm64
out="$desk/bin/macos"
frontend=1

usage() { sed -n '2,23p' "$0" | sed 's/^# \{0,1\}//'; }
warn() {
  if [ "${GITHUB_ACTIONS:-}" = true ]; then echo "::warning::$*"; else echo "warning: $*" >&2; fi
}
while [ $# -gt 0 ]; do
  case "$1" in
    -v|--version) version="${2:?-v needs a version}"; shift 2 ;;
    -a|--arch) arch="${2:?-a needs arm64, amd64 or universal}"; shift 2 ;;
    -o|--out) out="${2:?-o needs a folder}"; shift 2 ;;
    --skip-frontend) frontend=0; shift ;;
    -h|--help) usage; exit 0 ;;
    *) echo "unknown argument: $1" >&2; usage >&2; exit 2 ;;
  esac
done

[ "$(uname -s)" = Darwin ] || { echo "package-macos.sh runs on a Mac: the window is built with Xcode's tools" >&2; exit 1; }
case "$arch" in arm64|amd64|universal) ;; *) echo "-a is arm64, amd64 or universal, not $arch" >&2; exit 2 ;; esac
if [ -z "$version" ]; then
  v=$(sed -n 's/^[[:space:]]*"version":[[:space:]]*"\([^"]*\)".*/\1/p' "$desk/frontend/package.json" | head -1)
  version="${v:-0.0.0}-dev"
fi
version="${version#v}"
if ! printf '%s' "$version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$'; then
  echo "not a version: $version" >&2
  exit 1
fi
short="${version%%-*}"
need="go codesign ditto iconutil lipo plutil sips xcrun"
[ "$frontend" = 1 ] && need="$need npm"
for t in $need; do
  command -v "$t" >/dev/null 2>&1 || { echo "$t is missing" >&2; exit 1; }
done
xcrun --find clang >/dev/null 2>&1 || { echo "Xcode's command line tools are missing: xcode-select --install" >&2; exit 1; }

tmp=$(mktemp -d "${TMPDIR:-/tmp}/kd-macos.XXXXXX")
trap 'rm -rf "$tmp"' EXIT

# 1. The frontend (frontend/dist, which the window embeds).
if [ "$frontend" = 1 ]; then
  (
    cd "$desk/frontend"
    [ -d node_modules ] || npm ci --no-audit --no-fund
    npm run build
  )
fi
[ -f "$desk/frontend/dist/index.html" ] || { echo "frontend/dist has no index.html: build the frontend first" >&2; exit 1; }

# 2. The window and the core, for each kind of Mac. The window's cgo is
# built for macOS 13 and later, as the app asks (macos/Info.plist);
# Go adds clang's -arch for GOARCH, so an Intel window builds on Apple
# silicon too.
export GOOS=darwin
export MACOSX_DEPLOYMENT_TARGET=13.0
export CGO_CFLAGS="-O2 -mmacosx-version-min=13.0"
export CGO_LDFLAGS="-mmacosx-version-min=13.0"
mod=github.com/sirxsniper/kyro-harness
ld_window="-w -s -X $mod/desktop/internal/ui.Version=$version -X $mod/internal/version.Version=$version"
ld_core="-s -w -X $mod/internal/version.Version=$version"

build() { # build <arch>: $tmp/<arch>/kyro-desktop and kyro-desktop-core
  local a=$1
  mkdir -p "$tmp/$a"
  echo "Building the window for $a"
  (cd "$desk" && CGO_ENABLED=1 GOARCH="$a" go build -tags production -trimpath -buildvcs=false -ldflags "$ld_window" -o "$tmp/$a/kyro-desktop" .) || return 1
  echo "Building the session core for $a"
  (cd "$root" && CGO_ENABLED=0 GOARCH="$a" go build -tags desktop -trimpath -buildvcs=false -ldflags "$ld_core" -o "$tmp/$a/kyro-desktop-core" ./cmd/kyro) || return 1
}

case "$arch" in
  universal)
    build arm64
    if build amd64; then
      mkdir -p "$tmp/universal"
      for p in kyro-desktop kyro-desktop-core; do
        lipo -create -output "$tmp/universal/$p" "$tmp/arm64/$p" "$tmp/amd64/$p"
      done
    else
      warn "the Intel (amd64) build failed: Kyro Desktop is built for Apple silicon (arm64) only"
      arch=arm64
    fi
    ;;
  *) build "$arch" ;;
esac
bin="$tmp/$arch"

# 3. The icon: desktop/macos/appicon.png (the app's tile on Apple's icon
# grid) at every size the Finder and the Dock ask for.
iconset="$tmp/icons.iconset"
mkdir "$iconset"
for s in 16 32 128 256 512; do
  sips -z "$s" "$s" "$desk/macos/appicon.png" --out "$iconset/icon_${s}x${s}.png" >/dev/null
  sips -z $((s * 2)) $((s * 2)) "$desk/macos/appicon.png" --out "$iconset/icon_${s}x${s}@2x.png" >/dev/null
done
iconutil -c icns "$iconset" -o "$tmp/icons.icns"

# 4. The bundle.
mkdir -p "$out"
app="$out/Kyro Desktop.app"
rm -rf "$app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
cp "$bin/kyro-desktop" "$bin/kyro-desktop-core" "$app/Contents/MacOS/"
chmod 755 "$app/Contents/MacOS/kyro-desktop" "$app/Contents/MacOS/kyro-desktop-core"
cp "$tmp/icons.icns" "$app/Contents/Resources/icons.icns"
sed -e "s/@SHORT_VERSION@/$short/g" -e "s/@VERSION@/$version/g" "$desk/macos/Info.plist" > "$app/Contents/Info.plist"
plutil -lint "$app/Contents/Info.plist" >/dev/null
printf 'APPL????' > "$app/Contents/PkgInfo"

# 5. Signed ad hoc: the core first (code inside a bundle is signed before
# the bundle), then the bundle, which seals the window, the core and the
# resources. Finder's extended attributes would break the seal: none go in.
xattr -cr "$app"
codesign --force --sign - --timestamp=none --identifier uk.skynest.kyro.desktop.core "$app/Contents/MacOS/kyro-desktop-core"
codesign --force --sign - --timestamp=none --identifier uk.skynest.kyro.desktop "$app"
codesign --verify --deep --strict --verbose=2 "$app"
codesign --display --verbose=2 "$app" 2>&1 | grep -E '^(Identifier|Format|Signature|CodeDirectory)' || true

# 6. The zip, as ditto makes it (the Finder's own), and its checksum.
zip="KyroDesktop-macos-$arch.zip"
rm -f "$out/$zip"
ditto -c -k --keepParent "$app" "$out/$zip"
(cd "$out" && shasum -a 256 "$zip" > checksums.txt)

echo
echo "Kyro Desktop $version for macOS ($arch: $(lipo -archs "$app/Contents/MacOS/kyro-desktop"))"
du -sh "$app" | sed 's/^/  /'
ls -l "$out/$zip" | awk '{ print "  " $5 " bytes  " $NF }'
cat "$out/checksums.txt" | sed 's/^/  /'
