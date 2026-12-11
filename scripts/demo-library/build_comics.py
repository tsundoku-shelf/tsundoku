#!/usr/bin/env python3
"""Pack the downloaded Commons scans into CBZ files with ComicInfo.xml.

    pip install pillow
    python3 build_comics.py SCAN_DIR OUT_DIR
"""
import io, os, sys, zipfile
from xml.sax.saxutils import escape
from PIL import Image

# series, year, writer, language, [(number, title, [scan files])]
SERIES = [
    ("Little Nemo in Slumberland", 1905, "Winsor McCay", "en", [
        (1, "Sunday Pages 1906", ["Little_Nemo_1906-10-14.jpg"]),
        (2, "Sunday Pages 1907", ["Little_Nemo_1907-09-29.jpg"]),
    ]),
    ("Dream of the Rarebit Fiend", 1904, "Winsor McCay", "en", [
        (1, "Early Dreams 1905", ["Dream_of_the_Rarebit_Fiend_1905-01-28.jpg"]),
    ]),
    ("The Yellow Kid", 1896, "Richard F. Outcault", "en", [
        (1, "Hogan's Alley", ["1896-11-15_Yellow_Kid.jpg"]),
    ]),
    ("Buster Brown", 1902, "Richard F. Outcault", "en", [
        (1, "Buster and Tige", ["Busterbrown15.jpg"]),
    ]),
    ("Max und Moritz", 1865, "Wilhelm Busch", "de", [
        (1, "Eine Bubengeschichte in sieben Streichen", ["Max_und_Moritz_(Busch)_014.png", "Max_und_Moritz_(Busch)_029.png"]),
    ]),
]


def page(path):
    im = Image.open(path).convert("RGB")
    im.thumbnail((1500, 2000))
    buf = io.BytesIO()
    im.save(buf, "JPEG", quality=85)
    return buf.getvalue()


def main(src, out):
    for series, year, writer, lang, vols in SERIES:
        folder = os.path.join(out, f"{series} ({year})")
        os.makedirs(folder, exist_ok=True)
        for num, title, files in vols:
            files = [f for f in files if os.path.exists(os.path.join(src, f)) and os.path.getsize(os.path.join(src, f)) > 5000]  # a download may be missing
            if not files:
                continue
            info = (f'<?xml version="1.0" encoding="utf-8"?>\n<ComicInfo>\n  <Title>{escape(title)}</Title>\n'
                    f'  <Series>{escape(series)}</Series>\n  <Number>{num}</Number>\n  <Year>{year}</Year>\n'
                    f'  <Writer>{escape(writer)}</Writer>\n  <Penciller>{escape(writer)}</Penciller>\n'
                    f'  <LanguageISO>{lang}</LanguageISO>\n  <PageCount>{len(files)}</PageCount>\n</ComicInfo>\n')
            with zipfile.ZipFile(os.path.join(folder, f"{series} #{num:03d} ({year}).cbz"), "w", zipfile.ZIP_DEFLATED) as z:
                z.writestr("ComicInfo.xml", info)
                for i, f in enumerate(files, 1):
                    z.writestr(f"{i:03d}.jpg", page(os.path.join(src, f)))
            print("built", series, num)


if __name__ == "__main__":
    main(sys.argv[1], sys.argv[2])
