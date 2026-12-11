#!/usr/bin/env python3
"""Download the first-edition covers of catalog.py (public domain, Wikimedia Commons).

    python3 fetch_covers.py CACHE_DIR      # also writes SOURCES.md next to this script (--sources)

Resumable: everything lives in CACHE_DIR and finished files are not fetched again.
"""
import os, sys, urllib.parse
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import catalog, wikicover


def main(cache):
    for row in catalog.BOOKS:
        page = row[0]
        if not page:
            continue
        info = wikicover.page_info(cache, page)
        path = wikicover.download(cache, info) if info.get("repo") == "commons" else None
        print("ok " if path else "-- ", row[1], info.get("file"), flush=True)


if __name__ == "__main__":
    main(sys.argv[1])
