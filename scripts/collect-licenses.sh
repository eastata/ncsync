#!/bin/sh
set -eu

if [ "$#" -ne 1 ]; then
  echo "usage: sh scripts/collect-licenses.sh NEW_OUTPUT_DIRECTORY" >&2
  exit 2
fi

repo=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$repo"
out=$1
if [ -e "$out" ] || [ -L "$out" ]; then
  echo "notice output already exists: $out" >&2
  exit 1
fi

# The toolchain's own vendored code and licenses require review on upgrades.
if [ "$(cat .go-version)" != "1.27.4" ] || [ "$(go env GOVERSION)" != "go1.27.4" ]; then
  echo "Go toolchain changed; review third-party notices before updating this check" >&2
  exit 1
fi

scratch=$(mktemp -d "${TMPDIR:-/tmp}/ncsync-licenses.XXXXXX")
trap 'rm -rf "$scratch"' EXIT HUP INT TERM
export GOOS=linux GOARCH=arm64 CGO_ENABLED=0 GOEXPERIMENT= GOFLAGS= GOWORK=off
go list -deps -f '{{if .Module}}{{if ne .Module.Path "ncsync"}}{{if .Module.Replace}}REPLACED|{{end}}{{.Module.Path}}|{{.Module.Version}}|{{.Module.Dir}}{{end}}{{end}}' ./cmd/ncsync > "$scratch/packages"
LC_ALL=C sort -u "$scratch/packages" > "$scratch/modules"
awk -F '|' '{print $1 "|" $2}' third_party/modules.txt | LC_ALL=C sort > "$scratch/expected"
awk -F '|' 'NF {print $1 "|" $2}' "$scratch/modules" | LC_ALL=C sort > "$scratch/actual"
if ! diff -u "$scratch/expected" "$scratch/actual"; then
  echo "linked modules changed; review and update third_party/modules.txt" >&2
  exit 1
fi

mkdir "$out"
cp LICENSE "$out/LICENSE"
cp third_party/README.md "$out/README.md"
cp third_party/modules.txt "$out/modules.txt"
cp third_party/UNICODE-LICENSE.txt "$out/UNICODE-LICENSE.txt"
goroot=$(go env GOROOT)
mkdir -p "$out/go"
cp "$goroot/LICENSE" "$goroot/PATENTS" "$out/go/"
for module in crypto net text; do
  mkdir -p "$out/go/vendor/golang.org/x/$module"
  cp "$goroot/src/vendor/golang.org/x/$module/LICENSE" \
    "$goroot/src/vendor/golang.org/x/$module/PATENTS" \
    "$out/go/vendor/golang.org/x/$module/"
done

while IFS='|' read -r module version spdx files; do
  dir=$(awk -F '|' -v name="$module" -v version="$version" '$1 == name && $2 == version {print $3}' "$scratch/modules")
  if [ -z "$dir" ]; then
    echo "missing module directory for $module $version" >&2
    exit 1
  fi
  dest="$out/modules/$module@$version"
  for file in $files; do
    mkdir -p "$dest/$(dirname "$file")"
    cp "$dir/$file" "$dest/$file"
  done
done < third_party/modules.txt
