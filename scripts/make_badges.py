#!/usr/bin/env python3
"""Draws docs/badges/*.svg (wordmark and the README buttons, each in a light and a -dark variant) with all text converted to paths, so
GitHub shows them exactly as designed without web fonts.

    cd web && npm ci && cd ..
    pip install fonttools brotli
    python3 scripts/make_badges.py
"""
import glob, os
from fontTools.ttLib import TTFont
from fontTools.varLib.instancer import instantiateVariableFont
from fontTools.pens.svgPathPen import SVGPathPen
from fontTools.pens.transformPen import TransformPen

root = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..")
nm = os.path.join(root, "web", "node_modules")
out = os.path.join(root, "docs", "badges")
os.makedirs(out, exist_ok=True)


def newsreader(wght):
    f = TTFont(os.path.join(nm, "@fontsource-variable/newsreader/files/newsreader-latin-wght-normal.woff2"))
    if "opsz" in [a.axisTag for a in f["fvar"].axes]:
        return instantiateVariableFont(f, {"wght": wght, "opsz": 24})
    return instantiateVariableFont(f, {"wght": wght})


def zen():
    return [TTFont(p) for p in sorted(glob.glob(os.path.join(nm, "@fontsource/zen-kaku-gothic-new/files/zen-kaku-gothic-new-*-700-normal.woff2")))]


def text_path(fonts, text, size, x, y, track=0.0):
    """Returns (svg path data, end x) for the text set in the first font that has each glyph."""
    d, pen_x = [], x
    for ch in text:
        for f in fonts:
            cmap = f.getBestCmap()
            if ord(ch) in cmap:
                g = cmap[ord(ch)]
                s = size / f["head"].unitsPerEm
                pen = SVGPathPen(f.getGlyphSet())
                f.getGlyphSet()[g].draw(TransformPen(pen, (s, 0, 0, -s, pen_x, y)))
                d.append(pen.getCommands())
                pen_x += f["hmtx"][g][0] * s + track * size
                break
        else:
            pen_x += size * 0.3
    return " ".join(d), pen_x


SERIF = newsreader(600)

# Two palettes: the default for light pages and a "-dark" variant for GitHub's dark mode (#0d1117);
# the README picks between them with <picture> and prefers-color-scheme.
LIGHT = dict(ink="#2a2118", blue="#2d4a8a", fill="#f6f0e4", edge="#d8cdb6", suffix="")
DARK = dict(ink="#f6f0e4", blue="#8fb0f0", fill="#1b222c", edge="#3d4756", suffix="-dark")


def write(name, svg):
    with open(os.path.join(out, name + ".svg"), "w") as f:
        f.write(svg)


def wordmark(c):
    # Tsundoku in the header serif, 積ん読 in blue
    d1, x = text_path([SERIF], "Tsundoku", 84, 0, 84, -0.01)
    d2, x2 = text_path(zen(), "積ん読", 40, x + 22, 84)
    # On a plate of its own, like the buttons: GitHub does not always pick the <picture> variant that
    # matches its theme, and bare dark text would vanish on a dark page (and light text on a light one).
    pad = 28
    w = int(x2 + 4 + 2 * pad)
    write("wordmark" + c["suffix"],
          f'<svg xmlns="http://www.w3.org/2000/svg" width="{w}" height="136" viewBox="0 -16 {w} 136" role="img" aria-label="Tsundoku 積ん読">'
          f'<title>Tsundoku 積ん読</title><rect x="1" y="-15" width="{w - 2}" height="134" rx="22" fill="{c["fill"]}" stroke="{c["edge"]}" stroke-width="2"/>'
          f'<g transform="translate({pad} 0)"><path d="{d1}" fill="{c["ink"]}"/><path d="{d2}" fill="{c["blue"]}"/></g></svg>\n')


def button(c, name, label, sub, icon):
    H = 56
    d1, e1 = text_path([SERIF], label, 19, 62, 26)
    d2, e2 = text_path([SERIF], sub, 13, 62, 44)
    W = int(max(e1, e2) + 24)
    write(name + c["suffix"],
          f'<svg xmlns="http://www.w3.org/2000/svg" width="{W}" height="{H}" viewBox="0 0 {W} {H}" role="img" aria-label="{label}">'
          f'<title>{label}</title><rect x="1" y="1" width="{W - 2}" height="{H - 2}" rx="12" fill="{c["fill"]}" stroke="{c["edge"]}" stroke-width="2"/>'
          f'<g transform="translate(14 10)">{icon(c)}</g><path d="{d1}" fill="{c["ink"]}"/><path d="{d2}" fill="{c["blue"]}"/></svg>\n')


# 36x36 icons
def docker(c):
    b = c["blue"]
    return (f'<rect x="2" y="14" width="7" height="7" fill="{b}"/><rect x="10" y="14" width="7" height="7" fill="{b}"/>'
            f'<rect x="18" y="14" width="7" height="7" fill="{b}"/><rect x="10" y="6" width="7" height="7" fill="{b}"/>'
            f'<rect x="18" y="6" width="7" height="7" fill="{b}"/><path d="M1 23h26c4 0 7-3 8-7-3-1-6 0-7 2-1-3-4-4-6-4 0 6-3 9-8 9H1z" fill="{b}" opacity=".8"/>')


def download(c):
    b = c["blue"]
    return (f'<path d="M18 3v18M9 13l9 9 9-9" fill="none" stroke="{b}" stroke-width="4" stroke-linecap="round" stroke-linejoin="round"/>'
            f'<path d="M5 30h26" stroke="{b}" stroke-width="4" stroke-linecap="round"/>')


def cup(c):
    b = c["blue"]
    return (f'<path d="M5 9h22v10a9 9 0 0 1-9 9h-4a9 9 0 0 1-9-9z" fill="{b}"/><path d="M27 12h2a4 4 0 0 1 0 8h-2" fill="none" stroke="{b}" stroke-width="3"/>'
            f'<path d="M16 24c-5-3-6-6-3-8 1-1 3-1 3 1 0-2 2-2 3-1 3 2 2 5-3 8z" fill="{c["fill"]}"/>')


for c in (LIGHT, DARK):
    wordmark(c)
    button(c, "docker", "Run with Docker", "Docker Compose in a minute", docker)
    button(c, "github", "Download", "Binaries on GitHub releases", download)
    button(c, "kofi", "Buy me a coffee", "Support on Ko-fi", cup)
print("ok")
