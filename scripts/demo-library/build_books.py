#!/usr/bin/env python3
"""Build EPUB 3 files for the demo library from catalog.py.

    pip install ebooklib pillow
    python3 build_books.py TEXT_DIR COVER_CACHE OUT_DIR

Covers are the public-domain first-edition scans fetched by fetch_covers.py (SOURCES.md lists them); books
without one get a generated typographic cover. Texts are excerpts (the first chapters) from Project Gutenberg
where the dataset has the book, otherwise a short placeholder: only cover and metadata show on the shelves.
Series are written as calibre:series and belongs-to-collection so Tsundoku groups them.
"""
import html, io, os, re, sys
from ebooklib import epub
from PIL import Image, ImageDraw, ImageFont
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import catalog

FONT = "/usr/share/fonts/truetype/freefont/FreeSerif%s.ttf"
MAX_CHAPTERS = 12
PLACEHOLDER = ("This volume of the demo library holds only its cover and its metadata. The cover is a scan of the "
               "first edition, in the public domain; see scripts/demo-library/SOURCES.md.")


def real_cover(cache, page):
    """The cached Commons scan of a page as JPEG bytes (max 600x900), or None."""
    for ext in (".jpg", ".png"):
        p = os.path.join(cache, "img", re.sub(r"\W", "_", page) + ext)
        if os.path.exists(p) and os.path.getsize(p) > 3000:
            im = Image.open(p).convert("RGB")
            im.thumbnail((600, 900))
            buf = io.BytesIO()
            im.save(buf, "JPEG", quality=90)
            return buf.getvalue()
    return None


HEAD = re.compile(
    r"^[ \t]*((CHAPTER|Chapter)\b[^\n]*|[IVXL]+\.?[ \t]*|[IVXL]+\.?[ \t]+[A-Z][^\n.!?,;]{2,45})$", re.M)


def wrap(draw, text, font, width):
    lines, cur = [], ""
    for w in text.split():
        t = (cur + " " + w).strip()
        if draw.textlength(t, font=font) <= width:
            cur = t
        else:
            lines.append(cur)
            cur = w
    return lines + [cur]


def cover(title, author, colors):
    bg, ink, accent = colors
    W, H = 600, 900
    im = Image.new("RGB", (W, H), bg)
    d = ImageDraw.Draw(im)
    d.rectangle([28, 28, W - 28, H - 28], outline=accent, width=3)
    d.rectangle([40, 40, W - 40, H - 40], outline=accent, width=1)
    f_au = ImageFont.truetype(FONT % "", 34)
    for i, l in enumerate(wrap(d, author.upper(), f_au, W - 140)):
        d.text((W / 2, 120 + i * 44), l, font=f_au, fill=ink, anchor="mm")
    size = 64
    while True:
        f = ImageFont.truetype(FONT % "Bold", size)
        lines = wrap(d, title, f, W - 120)
        if len(lines) * size * 1.2 < 420 or size <= 36:
            break
        size -= 4
    y = 450 - len(lines) * size * 1.2 / 2
    for l in lines:
        d.text((W / 2, y), l, font=f, fill=ink, anchor="mm")
        y += size * 1.2
    d.line([W / 2 - 60, 740, W / 2 + 60, 740], fill=accent, width=3)
    d.ellipse([W / 2 - 7, 733, W / 2 + 7, 747], fill=accent)
    buf = io.BytesIO()
    im.save(buf, "JPEG", quality=88)
    return buf.getvalue()


def chapters(text):
    i = text.find("*** START")
    text = text[text.find("\n", i) + 1 :] if i >= 0 else text
    j = text.find("*** END")
    text = text[:j] if j >= 0 else text
    text = text.replace("\r\n", "\n").lstrip("﻿")
    ms = list(HEAD.finditer(text))
    parts = []
    norm = [re.sub(r"[^a-z0-9 ]", "", m.group(0).lower().replace("chapter", "")).split() for m in ms]
    if ms and norm[0] in norm[1:]:  # the first heading is listed twice: skip the contents list
        ms = ms[norm.index(norm[0], 1) :]
    for a, b in zip(ms, ms[1:] + [None]):
        body = text[a.end() : b.start() if b else len(text)].strip()
        if len(body) > 1500:
            parts.append((re.sub(r"\s+", " ", a.group(0)).strip().rstrip("."), body))
    if len(parts) < 3:  # no usable headings: cut into parts
        paras = [p for p in re.split(r"\n\s*\n", text) if p.strip()]
        parts, cur = [], []
        for p in paras:
            cur.append(p)
            if sum(map(len, cur)) > 7000:
                parts.append((f"Part {len(parts) + 1}", "\n\n".join(cur)))
                cur = []
    return parts[:MAX_CHAPTERS]


def xhtml(body, verse):
    out = []
    for p in re.split(r"\n\s*\n", body):
        p = p.strip("\n")
        if not p.strip():
            continue
        if verse:
            out.append("<p>" + "<br/>".join(html.escape(l.strip()) for l in p.split("\n")) + "</p>")
        else:
            out.append("<p>" + html.escape(re.sub(r"\s*\n\s*", " ", p).strip()) + "</p>")
    return "\n".join(out)


def build(texts, cache, out, row):
    page, title, author, sort, lang, year, series, num, gid, blurb = row
    book = epub.EpubBook()
    book.set_identifier("urn:demo:" + re.sub(r"\W", "-", title.lower()))
    book.set_title(title)
    book.set_language(lang)
    book.add_author(author)
    book.add_metadata("DC", "date", str(year))
    book.add_metadata("DC", "description", blurb)
    if series:
        book.add_metadata("OPF", "meta", "", {"name": "calibre:series", "content": series})
        book.add_metadata("OPF", "meta", "", {"name": "calibre:series_index", "content": str(num)})
        book.add_metadata(None, "meta", series, {"property": "belongs-to-collection", "id": "c01"})
        book.add_metadata(None, "meta", "series", {"refines": "#c01", "property": "collection-type"})
        book.add_metadata(None, "meta", str(num), {"refines": "#c01", "property": "group-position"})
    img = real_cover(cache, page) if page else None
    book.set_cover("cover.jpg", img or cover(title, author, catalog.COLORS[title]))
    css = epub.EpubItem(uid="css", file_name="style.css", media_type="text/css", content=(
        "body{font-family:serif;line-height:1.5}h1{text-align:center;margin:2em 0 1em;font-size:1.4em}"
        "p{margin:0 0 .8em;text-align:justify;text-indent:0}"))
    book.add_item(css)
    src = os.path.join(texts, f"{gid}.txt") if gid else ""
    parts = [(title, PLACEHOLDER)]
    if src and os.path.exists(src):
        with open(src, encoding="utf8") as f:
            parts = chapters(f.read())
    chs = []
    for i, (name, body) in enumerate(parts):
        c = epub.EpubHtml(title=name, file_name=f"c{i + 1:02d}.xhtml", lang=lang)
        c.add_item(css)
        c.content = f"<h1>{html.escape(name)}</h1>\n" + xhtml(body, gid == 2229)
        book.add_item(c)
        chs.append(c)
    book.toc = chs
    book.add_item(epub.EpubNcx())
    book.add_item(epub.EpubNav())
    book.spine = ["nav"] + chs
    folder = os.path.join(out, author)
    if series:
        folder = os.path.join(folder, series)
    os.makedirs(folder, exist_ok=True)
    name = f"{num:02d} - {title}" if series else title
    epub.write_epub(os.path.join(folder, re.sub(r"[/:]", "", name) + ".epub"), book)
    print("built", title, "(real cover)" if img else "(generated cover)", len(chs), "chapters")


if __name__ == "__main__":
    for row in catalog.BOOKS:
        build(sys.argv[1], sys.argv[2], sys.argv[3], row)
