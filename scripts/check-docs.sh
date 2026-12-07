#!/bin/sh
set -eu

repo=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
image='jekyll/jekyll@sha256:9964cb159c2c423444985a7ee546f7817ddede8126ef64f188feee5dd02a9cb4'
scratch=$(mktemp -d "${TMPDIR:-/tmp}/ncsync-docs.XXXXXX")
cleanup() {
  rm -rf "$scratch"
}
trap cleanup EXIT HUP INT TERM

if ! command -v docker >/dev/null 2>&1; then
  echo "documentation check requires local Docker" >&2
  exit 1
fi
if ! docker image inspect "$image" >/dev/null 2>&1; then
  echo "documentation image is not present locally: $image" >&2
  exit 1
fi

mkdir -p "$scratch/root" "$scratch/subpath/ncsync-test"
docker run --rm --network none --read-only \
  --tmpfs /tmp:rw,nosuid,nodev,size=256m \
  --mount "type=bind,src=$repo,dst=/repo,readonly" \
  --mount "type=bind,src=$scratch,dst=/work" \
  --entrypoint /bin/sh "$image" -ec '
    export HOME=/tmp/home JEKYLL_ENV=production
    mkdir -p "$HOME"

    jekyll build --safe --config /repo/docs/_config.yml \
      --source /repo/docs --destination /work/root --baseurl ""
    jekyll build --safe --config /repo/docs/_config.yml \
      --source /repo/docs --destination /work/subpath/ncsync-test \
      --baseurl /ncsync-test

    check_liquid() {
      ruby -e '"'"'
        require "find"
        root = ARGV.fetch(0)
        failures = []
        Find.find(root) do |path|
          next unless File.file?(path) && path.end_with?(".html")
          text = File.read(path)
          failures << path if text.match?(/\{\{.*?\}\}|\{%.*?%\}/m)
        end
        abort "unresolved Liquid in: #{failures.join(", ")}" unless failures.empty?
      '"'"' "$1"
    }
    check_liquid /work/root
    check_liquid /work/subpath/ncsync-test

    htmlproofer --disable-external --check-internal-hash \
      --root-dir /work/root /work/root
    htmlproofer --disable-external --check-internal-hash \
      --root-dir /work/subpath /work/subpath/ncsync-test

    make_fixture() {
      dir=$1
      prefix=$2
      mkdir -p "$dir${prefix}/target" "$dir${prefix}/assets"
      cat >"$dir${prefix}/index.html" <<EOF
<!doctype html><html><body><a href="${prefix}/target/#supported">target</a>
<img src="${prefix}/assets/pixel.svg" alt="fixture">
<link rel="stylesheet" href="${prefix}/assets/site.css"></body></html>
EOF
      cat >"$dir${prefix}/target/index.html" <<EOF
<!doctype html><html><body><h1 id="supported">Target</h1></body></html>
EOF
      printf "%s\n" "body { color: black; }" >"$dir${prefix}/assets/site.css"
      cat >"$dir${prefix}/assets/pixel.svg" <<EOF
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"><path d="M0 0h1v1H0z"/></svg>
EOF
    }

    make_fixture /work/fixture-root ""
    htmlproofer --disable-external --check-internal-hash \
      --root-dir /work/fixture-root /work/fixture-root

    make_fixture /work/fixture-subpath "/ncsync-test"
    htmlproofer --disable-external --check-internal-hash \
      --root-dir /work/fixture-subpath /work/fixture-subpath/ncsync-test

    make_broken_fixture() {
      dir=$1
      prefix=$2
      kind=$3
      make_fixture "$dir" "$prefix"
      case "$kind" in
        link)
          cat >"$dir${prefix}/index.html" <<EOF
<!doctype html><html><body><a href="${prefix}/target/#supported">valid</a>
<a href="${prefix}/missing/">broken local link</a>
<img src="${prefix}/assets/pixel.svg" alt="valid fixture">
<link rel="stylesheet" href="${prefix}/assets/site.css"></body></html>
EOF
          ;;
        asset)
          cat >"$dir${prefix}/index.html" <<EOF
<!doctype html><html><body><a href="${prefix}/target/#supported">valid</a>
<img src="${prefix}/assets/pixel.svg" alt="valid fixture">
<img src="${prefix}/assets/missing.svg" alt="broken local asset">
<link rel="stylesheet" href="${prefix}/assets/site.css"></body></html>
EOF
          ;;
        fragment)
          cat >"$dir${prefix}/index.html" <<EOF
<!doctype html><html><body><a href="${prefix}/target/#missing">broken fragment</a>
<img src="${prefix}/assets/pixel.svg" alt="valid fixture">
<link rel="stylesheet" href="${prefix}/assets/site.css"></body></html>
EOF
          ;;
      esac
    }
    for prefix in "" "/ncsync-test"; do
      case "$prefix" in
        "") root=/work/broken-root ;;
        *) root=/work/broken-subpath ;;
      esac
      for kind in link asset fragment; do
        make_broken_fixture "$root" "$prefix" "$kind"
        proot=$root
        site=$root
        [ -z "$prefix" ] || site=$root/ncsync-test
        output=/work/proofer-"$kind".log
        if htmlproofer --disable-external --check-internal-hash \
             --root-dir "$proot" "$site" >"$output" 2>&1; then
          echo "HTML Proofer did not reject broken $kind fixture ($prefix)" >&2
          exit 1
        fi
        case "$kind" in
          link) reason="internally linking to .*missing/" ;;
          asset) reason="image .*missing\\.svg" ;;
          fragment) reason="hash.*missing.*does not" ;;
        esac
        if ! grep -E "$reason" "$output" >/dev/null; then
          echo "HTML Proofer rejected broken $kind fixture for an unexpected reason ($prefix):" >&2
          cat "$output" >&2
          exit 1
        fi
        rm -rf "$root"
      done
    done
    echo "HTML Proofer rejected broken root and subpath link/asset/fragment fixtures"
  '

python3 - "$repo/README.md" "$repo" <<'PY'
import os
import re
import sys
from urllib.parse import unquote, urlsplit

readme, root = sys.argv[1:]
text = open(readme, encoding="utf-8").read()
links = re.findall(r"!?\[[^\]]*\]\(([^)]+)\)", text)
missing = []
for raw in links:
    target = raw.strip().split(maxsplit=1)[0].strip("<>")
    parsed = urlsplit(target)
    if parsed.scheme or parsed.netloc or not parsed.path:
        continue
    path = os.path.normpath(os.path.join(os.path.dirname(readme), unquote(parsed.path)))
    if not os.path.exists(path):
        missing.append(target)
if missing:
    raise SystemExit("README local source links missing from checkout: " + ", ".join(missing))
print(f"README local source links exist in checkout ({len(links)} links inspected)")
PY
