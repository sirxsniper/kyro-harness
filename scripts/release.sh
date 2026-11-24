#!/bin/sh
# Build every release file and publish a GitHub release.
#   scripts/release.sh v0.1.0          build and publish
#   scripts/release.sh v0.1.0 --dry    build only (files land in dist/)
# Nothing is published unless the full test suite passes first.
set -eu
tag="${1:?give a version tag, e.g. v0.1.0}"
dry="${2:-}"
cd "$(dirname "$0")/.."

echo "Running the test suite…"
go vet ./...
go test ./...

rm -rf dist && mkdir dist
ld="-s -w -X github.com/sirxsniper/kyro-harness/internal/version.Version=$tag"
for target in darwin/arm64 darwin/amd64 linux/amd64 linux/arm64 windows/amd64 windows/arm64; do
  os=${target%/*}; arch=${target#*/}
  out="dist/kyro-$os-$arch"
  [ "$os" = windows ] && out="$out.exe"
  echo "Building $out"
  CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags "$ld" -o "$out" ./cmd/kyro
done
(cd dist && sha256sum kyro-* > checksums.txt)
ls -la dist

if [ "$dry" = "--dry" ]; then
  echo "Dry run: not published."
  exit 0
fi
notes="docs/releases/$tag.md"
if [ -f "$notes" ]; then
  gh release create "$tag" dist/* --repo sirxsniper/kyro-harness --title "Kyro Harness $tag" --notes-file "$notes"
else
  gh release create "$tag" dist/* --repo sirxsniper/kyro-harness --title "Kyro Harness $tag" --notes "Kyro Harness $tag"
fi
