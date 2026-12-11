#!/usr/bin/env bash
# Rebuilds the demo library and the README screenshots from scratch.
#
#   scripts/demo-library/run.sh [WORK_DIR]        (default /tmp/tsundoku-demo)
#
# Needs: Go, Node.js (Playwright with Chromium installed globally), Python 3 with
# ebooklib, pillow, pyarrow, huggingface_hub, and optionally pngquant for smaller PNGs.
# Everything it downloads (Project Gutenberg texts via Hugging Face, first-edition covers and comic
# scans from Wikimedia Commons, see SOURCES.md) is public domain and stays in WORK_DIR; only
# docs/screenshots/*.png is written to the repo. The Commons downloads are throttled on purpose
# (one at a time, Retry-After honoured) and take a while on the first run; later runs reuse WORK_DIR.
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
repo="$(cd "$here/../.." && pwd)"
work="${1:-/tmp/tsundoku-demo}"
port=8099
mkdir -p "$work"

[ -d "$work/txt" ] || python3 "$here/fetch_texts.py" "$work/txt"
python3 "$here/fetch_covers.py" "$work/covers"   # resumable
python3 "$here/fetch_comics.py" "$work/scans"    # resumable
python3 "$here/make_sources.py" "$work/covers" "$work/scans"
rm -rf "$work/lib" "$work/data"
python3 "$here/build_books.py" "$work/txt" "$work/covers" "$work/lib/books"
python3 "$here/build_comics.py" "$work/scans" "$work/lib"

(cd "$repo/web" && npm ci && npm run build)
(cd "$repo" && go build -o bin/tsundoku ./cmd/tsundoku)

TSUNDOKU_DATA_DIR="$work/data" TSUNDOKU_ADDR=":$port" TSUNDOKU_SCAN_INTERVAL=0 \
  TSUNDOKU_METADATA_REFRESH_INTERVAL=0 "$repo/bin/tsundoku" >"$work/server.log" 2>&1 &
server=$!
trap 'kill $server' EXIT
until grep -q "tsundoku listening" "$work/server.log"; do sleep 0.5; done
token="$(grep -o 'token=[A-Z0-9-]*' "$work/server.log" | cut -d= -f2)"

python3 "$here/setup_server.py" "http://localhost:$port" "$token" "$work/lib"
rm -rf "$work/shots"; mkdir -p "$work/shots" "$repo/docs/screenshots"
NODE_PATH="$(npm root -g)" node "$here/screenshots.js" "http://localhost:$port" "$work/shots"

for f in "$work"/shots/*.png; do
  if command -v pngquant >/dev/null; then
    pngquant --quality 70-90 --strip --force --output "$repo/docs/screenshots/$(basename "$f")" "$f"
  else
    cp "$f" "$repo/docs/screenshots/"
  fi
done
