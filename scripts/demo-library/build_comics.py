#!/usr/bin/env python3
"""Pack the downloaded Commons scans into CBZ files with ComicInfo.xml.

    pip install pillow
    python3 build_comics.py SCAN_DIR OUT_DIR       # writes OUT_DIR/comics and OUT_DIR/manga
"""
import io, os, sys, zipfile
from xml.sax.saxutils import escape
from PIL import Image
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import comics_catalog


def page(path):
    im = Image.open(path)
    im.seek(0)
    im = im.convert("RGB")
    im.thumbnail((1500, 2000))
    buf = io.BytesIO()
    im.save(buf, "JPEG", quality=85)
    return buf.getvalue()


def main(src, out):
    for lib, all_series in comics_catalog.LIBRARIES.items():
        for series, year, writer, lang, rtl, vols in all_series:
            folder = os.path.join(out, lib, f"{series} ({year})")
            os.makedirs(folder, exist_ok=True)
            for num, title, files in vols:
                paths = [os.path.join(src, f) for f in files]
                paths = [p for p in paths if os.path.exists(p) and os.path.getsize(p) > 3000]  # a download may be missing
                if not paths:
                    continue
                info = (f'<?xml version="1.0" encoding="utf-8"?>\n<ComicInfo>\n  <Title>{escape(title)}</Title>\n'
                        f'  <Series>{escape(series)}</Series>\n  <Number>{num}</Number>\n  <Year>{year}</Year>\n'
                        f'  <Writer>{escape(writer)}</Writer>\n  <Penciller>{escape(writer)}</Penciller>\n'
                        f'  <LanguageISO>{lang}</LanguageISO>\n  <PageCount>{len(paths)}</PageCount>\n'
                        + ("  <Manga>YesAndRightToLeft</Manga>\n" if rtl else "") + '</ComicInfo>\n')
                with zipfile.ZipFile(os.path.join(folder, f"{series} #{num:03d} ({year}).cbz"), "w", zipfile.ZIP_DEFLATED) as z:
                    z.writestr("ComicInfo.xml", info)
                    for i, p in enumerate(paths, 1):
                        z.writestr(f"{i:03d}.jpg", page(p))
                print("built", series, num, len(paths), "pages")

    for writer, title, year, lang, files in comics_catalog.ONESHOTS:
        paths = [os.path.join(src, f) for f in files if os.path.exists(os.path.join(src, f))]
        if not paths:
            continue
        folder = os.path.join(out, "comics")  # in the library root, so they are single volumes and not a series
        os.makedirs(folder, exist_ok=True)
        info = (f'<?xml version="1.0" encoding="utf-8"?>\n<ComicInfo>\n  <Title>{escape(title)}</Title>\n'
                + (f'  <Year>{year}</Year>\n' if year else "") + f'  <Writer>{escape(writer)}</Writer>\n'
                f'  <LanguageISO>{lang}</LanguageISO>\n  <PageCount>{len(paths)}</PageCount>\n</ComicInfo>\n')
        with zipfile.ZipFile(os.path.join(folder, f"{title.replace('/', '')}.cbz"), "w", zipfile.ZIP_DEFLATED) as z:
            z.writestr("ComicInfo.xml", info)
            for i, p in enumerate(paths, 1):
                z.writestr(f"{i:03d}.jpg", page(p))
        print("built one-shot", title)


if __name__ == "__main__":
    main(sys.argv[1], sys.argv[2])
