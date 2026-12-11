#!/usr/bin/env python3
"""Download public-domain comic and manga scans from Wikimedia Commons (upload.wikimedia.org).

    python3 fetch_comics.py OUT_DIR

Polite on purpose: one request at a time, a pause between requests, Retry-After honoured
(upload.wikimedia.org throttles shared addresses hard, so this can take a while). Resumable.
The file list lives in comics_catalog.py. All creators died before 1950 and the originals were
published before 1929 (Hokusai Manga: 1814-1878).
"""
import os, sys
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import comics_catalog, wikicover


def main(out):
    os.makedirs(out, exist_ok=True)
    for name in comics_catalog.all_files():
        ext = ".png" if name.lower().endswith(".png") else ".jpg"
        dest = os.path.join(out, name.replace("/", "_"))
        ok = wikicover.commons_thumb(dest, name, 1280)
        print("ok " if ok else "-- ", name, flush=True)


if __name__ == "__main__":
    main(sys.argv[1])
