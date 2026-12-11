#!/usr/bin/env python3
"""Build EPUB 3 files with generated typographic covers from Project Gutenberg texts.

    pip install ebooklib pillow
    python3 build_books.py TEXT_DIR OUT_DIR

The files are excerpts (the first chapters). Series are written as calibre:series and
belongs-to-collection so Tsundoku groups them.
"""
import html, io, os, re, sys
from ebooklib import epub
from PIL import Image, ImageDraw, ImageFont

FONT = "/usr/share/fonts/truetype/freefont/FreeSerif%s.ttf"
MAX_CHAPTERS = 12

# id, title, author, author sort, language, year, series, number, cover (bg, ink, accent)
BOOKS = [
    (161, "Sense and Sensibility", "Jane Austen", "Austen, Jane", "en", 1811, None, None, ("#e8d5d0", "#5a2a33", "#a05563")),
    (98, "A Tale of Two Cities", "Charles Dickens", "Dickens, Charles", "en", 1859, None, None, ("#1f2a44", "#f1e6c8", "#c0392b")),
    (1400, "Great Expectations", "Charles Dickens", "Dickens, Charles", "en", 1861, None, None, ("#2e3b2f", "#efe4c4", "#c9a227")),
    (18857, "Journey to the Centre of the Earth", "Jules Verne", "Verne, Jules", "en", 1864, "Voyages Extraordinaires", 1, ("#7a2e1b", "#f4e3c1", "#e8a33d")),
    (83, "From the Earth to the Moon", "Jules Verne", "Verne, Jules", "en", 1865, "Voyages Extraordinaires", 2, ("#16324f", "#f2ead3", "#e0b252")),
    (103, "Around the World in Eighty Days", "Jules Verne", "Verne, Jules", "en", 1872, "Voyages Extraordinaires", 3, ("#0f5c5a", "#f6ecd2", "#f0b03a")),
    (1661, "The Adventures of Sherlock Holmes", "Arthur Conan Doyle", "Doyle, Arthur Conan", "en", 1892, "Sherlock Holmes", 1, ("#2b2b2b", "#e9dfc4", "#b8872f")),
    (2852, "The Hound of the Baskervilles", "Arthur Conan Doyle", "Doyle, Arthur Conan", "en", 1902, "Sherlock Holmes", 2, ("#232f2a", "#e5dfc6", "#9aa86b")),
    (1837, "The Prince and the Pauper", "Mark Twain", "Twain, Mark", "en", 1881, None, None, ("#5b2333", "#f2e2c0", "#d4a24c")),
    (5200, "The Metamorphosis", "Franz Kafka", "Kafka, Franz", "en", 1915, None, None, ("#d9d2bf", "#1d1d1b", "#b3261e")),
    (2591, "Grimms' Fairy Tales", "Brothers Grimm", "Grimm, Brothers", "en", 1812, None, None, ("#3d5a3a", "#f1e8c9", "#d6a54a")),
    (35, "The Time Machine", "H. G. Wells", "Wells, H. G.", "en", 1895, None, None, ("#2c2438", "#e8dcc0", "#d98c2b")),
    (2701, "Moby Dick", "Herman Melville", "Melville, Herman", "en", 1851, None, None, ("#173a52", "#eee5cc", "#d9d9d9")),
    (2554, "Crime and Punishment", "Fyodor Dostoevsky", "Dostoevsky, Fyodor", "en", 1866, None, None, ("#3a1f1f", "#e9dcc2", "#a8452f")),
    (1952, "The Yellow Wallpaper", "Charlotte Perkins Gilman", "Gilman, Charlotte Perkins", "en", 1892, None, None, ("#d8c24a", "#3a3210", "#6b5a14")),
    (2229, "Faust: Der Tragödie erster Teil", "Johann Wolfgang von Goethe", "Goethe, Johann Wolfgang von", "de", 1808, None, None, ("#3b1c2e", "#f0e2c4", "#c8963e")),
]

BLURBS = {
    161: "Elinor and Marianne Dashwood, left with little money after their father's death, learn that love asks for both good sense and feeling.",
    98: "London and Paris before and during the French Revolution: a story of sacrifice, resurrection and the long reach of the past.",
    1400: "Pip, a poor orphan, is given the means to become a gentleman by a benefactor he cannot name.",
    18857: "Professor Lidenbrock deciphers a runic note and leads his nephew down an Icelandic volcano to the centre of the Earth.",
    83: "The members of the Baltimore Gun Club decide to fire a cannon-ball at the Moon, and to go with it.",
    103: "Phileas Fogg wagers half his fortune that he can circle the globe in eighty days, with a detective on his heels.",
    1661: "Twelve cases of the consulting detective of Baker Street, told by his friend Dr. Watson.",
    2852: "A spectral hound haunts the Baskerville family on the moors of Devon, and Holmes is called in.",
    1837: "A pauper boy and a prince, born on the same day and alike as two peas, swap places in Tudor London.",
    5200: "Gregor Samsa wakes one morning to find himself changed into a monstrous insect.",
    2591: "The collected household tales of Jacob and Wilhelm Grimm, from golden birds to wolves and witches.",
    35: "A Victorian inventor travels to the year 802,701 and finds the gentle Eloi and the underground Morlocks.",
    2701: "Call me Ishmael: the voyage of the whaling ship Pequod and Captain Ahab's pursuit of the white whale.",
    2554: "A destitute student in Saint Petersburg commits a murder and struggles with his conscience.",
    1952: "A woman confined to a country house for a nervous condition becomes obsessed with the wallpaper of her room.",
    2229: "Der Gelehrte Heinrich Faust schließt einen Pakt mit Mephistopheles und begegnet Gretchen.",
}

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


def build(src, out, row):
    n, title, author, sort, lang, year, series, num, colors = row
    book = epub.EpubBook()
    book.set_identifier(f"urn:demo:gutenberg:{n}")
    book.set_title(title)
    book.set_language(lang)
    book.add_author(author)
    book.add_metadata("DC", "date", str(year))
    book.add_metadata("DC", "description", BLURBS[n])
    if series:
        book.add_metadata("OPF", "meta", "", {"name": "calibre:series", "content": series})
        book.add_metadata("OPF", "meta", "", {"name": "calibre:series_index", "content": str(num)})
        book.add_metadata(None, "meta", series, {"property": "belongs-to-collection", "id": "c01"})
        book.add_metadata(None, "meta", "series", {"refines": "#c01", "property": "collection-type"})
        book.add_metadata(None, "meta", str(num), {"refines": "#c01", "property": "group-position"})
    book.set_cover("cover.jpg", cover(title, author, colors))
    css = epub.EpubItem(uid="css", file_name="style.css", media_type="text/css", content=(
        "body{font-family:serif;line-height:1.5}h1{text-align:center;margin:2em 0 1em;font-size:1.4em}"
        "p{margin:0 0 .8em;text-align:justify;text-indent:0}"))
    book.add_item(css)
    chs = []
    for i, (name, body) in enumerate(chapters(open(src, encoding="utf8").read())):
        c = epub.EpubHtml(title=name, file_name=f"c{i + 1:02d}.xhtml", lang=lang)
        c.add_item(css)
        c.content = f"<h1>{html.escape(name)}</h1>\n" + xhtml(body, n == 2229)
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
    print("built", title, len(chs), "chapters")


if __name__ == "__main__":
    for row in BOOKS:
        build(os.path.join(sys.argv[1], f"{row[0]}.txt"), sys.argv[2], row)
