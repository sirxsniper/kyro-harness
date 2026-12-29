#!/bin/sh
# Build every release file and publish a GitHub release.
#   scripts/release.sh v0.1.0          build and publish
#   scripts/release.sh v0.1.0 --dry    build only (files land in dist/)
# Nothing is published unless the full test suite passes first.
set -eu
tag="${1:?give a version tag, e.g. v0.1.0}"
dry="${2:-}"
cd "$(dirname "$0")/.."

# A release is built from the working folder, so it must match the commit the
# tag will name: refuse when tracked files have changes not committed.
if [ "$dry" != "--dry" ] && [ -n "$(git status --porcelain --untracked-files=no)" ]; then
  echo "Commit or stash these changes first; the release would not match its tag:" >&2
  git status --short --untracked-files=no >&2
  exit 1
fi

echo "Running the test suite…"
go vet ./...
go vet -tags desktop ./cmd/kyro
go test ./...
go test -tags desktop -run 'Desk|Desktop' ./cmd/kyro

rm -rf dist && mkdir dist

# The Windows builds name their product and version (the file's Properties,
# Details), as code signing asks: a resource made from the tag by
# internal/winres (plain Go, on any system), in cmd/kyro only while they
# build. A .syso another build left there would go into kyro.exe too.
for f in cmd/kyro/*.syso; do
  [ -e "$f" ] || continue
  case "$f" in
    cmd/kyro/zz_kyro_code_windows_*.syso) rm -f "$f" ;;
    *) echo "$f is left from another build (Kyro Desktop's?): remove it first, or it goes into kyro.exe" >&2; exit 1 ;;
  esac
done
trap 'rm -f cmd/kyro/zz_kyro_code_windows_*.syso' EXIT
trap 'exit 130' INT TERM
go run ./internal/winres -version "$tag" -out cmd/kyro -arch amd64,arm64

# The version is the tag the -ldflags stamp, and nothing git says: Go would
# record the module's version from the commit's tags (a pseudo-version here,
# v0.1.81-0.<time>-<commit>, as the tag is made after the build, where
# kyro-code-release.yml's build of the tag records v0.1.81) and the tree's
# state, and those bytes would differ. -buildvcs=false keeps git out, as the
# workflow's build and Kyro Desktop's (build.ps1, package.ps1) do, so the
# same commit builds the same bytes here and there.
ld="-s -w -X github.com/sirxsniper/kyro-harness/internal/version.Version=$tag"
for target in darwin/arm64 darwin/amd64 linux/amd64 linux/arm64 windows/amd64 windows/arm64; do
  os=${target%/*}; arch=${target#*/}
  out="dist/kyro-$os-$arch"
  [ "$os" = windows ] && out="$out.exe"
  echo "Building $out"
  CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -buildvcs=false -ldflags "$ld" -o "$out" ./cmd/kyro
done
(cd dist && sha256sum kyro-* > checksums.txt)
ls -la dist

if [ "$dry" = "--dry" ]; then
  echo "Dry run: not published."
  exit 0
fi
notes="docs/releases/$tag.md"
if [ -f "$notes" ]; then
  gh release create "$tag" dist/* --repo sirxsniper/kyro-harness --title "Kyro Code $tag" --notes-file "$notes"
else
  gh release create "$tag" dist/* --repo sirxsniper/kyro-harness --title "Kyro Code $tag" --notes "Kyro Code $tag"
fi
