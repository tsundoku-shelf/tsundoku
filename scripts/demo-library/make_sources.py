#!/usr/bin/env python3
"""Writes SOURCES.md: where every cover and comic scan of the demo library comes from.

    python3 make_sources.py CACHE_DIR SCAN_DIR        (after fetch_covers.py and fetch_comics.py)
"""
import hashlib, os, re, sys, urllib.parse
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import catalog, comics_catalog, wikicover


def upload(name):
    name = name.replace(" ", "_")
    h = hashlib.md5(name.encode()).hexdigest()
    return f"https://upload.wikimedia.org/wikipedia/commons/{h[0]}/{h[:2]}/{urllib.parse.quote(name)}"


def commons(name):
    return "https://commons.wikimedia.org/wiki/File:" + urllib.parse.quote(name.replace(" ", "_"))


def main(cache, scans):
    out = ["# Sources of the demo library", "",
           "Everything in the demo library is public domain. Covers are scans of editions published before 1929",
           "(public domain in the United States) of works by authors who died before 1955; comic and manga pages",
           "are scans of publications from 1814 to 1922. Images were found through the Wikipedia article named",
           "in the last column (the infobox image) and downloaded from Wikimedia Commons by",
           "`fetch_covers.py` and `fetch_comics.py`; the originals are not part of this repository.", "",
           "Notes: all texts and authors are old enough to be public domain; a few illustrators lived longer than the",
           "authors (for example Frank Schoonover, who painted the first Barsoom covers, died in 1972, and Rudolph Dirks,",
           "who started the Katzenjammer Kids, died in 1968). Those images were published before 1929 and are in the",
           "public domain in the United States. Plain title pages of first editions are not used as covers; those",
           "books get a generated cover. Each Commons file page names the licence and the original publication.", "",
           "## Book covers", "",
           "| Title | Edition of the cover | Commons file | Source image | Wikipedia article |", "|---|---|---|---|---|"]
    real = fallback = 0
    for page, title, author, _, _, year, *_ in catalog.BOOKS:
        info = wikicover.page_info(cache, page) if page else None
        have = page and any(os.path.exists(os.path.join(cache, "img", re.sub(r"\W", "_", page) + e)) for e in (".jpg", ".png"))
        if not have:
            fallback += 1
            out.append(f"| {title} ({author}) | generated typographic cover | none | none | none |")
            continue
        real += 1
        f = info["file"]
        cap = info.get("caption") or "infobox image"
        out.append(f"| {title} ({author}, {year}) | {cap} | [{f}]({commons(f)}) | <{upload(f)}> | <{info['url']}> |")
    out += ["", f"{real} covers are real scans, {fallback} are generated.", "", "## Comics and manga", "",
            "| Series | Creator | Commons file | Source image |", "|---|---|---|---|"]
    n = 0
    for lib, series_list in comics_catalog.LIBRARIES.items():
        for series, year, writer, _, _, vols in series_list:
            for num, title, files in vols:
                for f in files:
                    if os.path.exists(os.path.join(scans, f)):
                        n += 1
                        out.append(f"| {series} #{num} ({lib}) | {writer} | [{f}]({commons(f)}) | <{upload(f)}> |")
    for writer, title, year, lang, files in comics_catalog.ONESHOTS:
        for f in files:
            if os.path.exists(os.path.join(scans, f)):
                n += 1
                out.append(f"| {title} (one-shot, comics) | {writer} | [{f}]({commons(f)}) | <{upload(f)}> |")
    out += ["", f"{n} scans used.", "", "Wikimedia Commons file pages list the licence and the original publication of each image.", ""]
    with open(os.path.join(os.path.dirname(os.path.abspath(__file__)), "SOURCES.md"), "w") as f:
        f.write("\n".join(out))


if __name__ == "__main__":
    main(sys.argv[1], sys.argv[2])
