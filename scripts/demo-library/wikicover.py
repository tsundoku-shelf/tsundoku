#!/usr/bin/env python3
"""Find and download public-domain cover images through Wikipedia article pages.

Wikipedia/Wikimedia APIs throttle shared addresses, article HTML does not. For an article the
infobox image is read; only files hosted on Wikimedia Commons are accepted (never local
fair-use uploads). Thumbnails come from upload.wikimedia.org one at a time, honouring Retry-After.

    python3 wikicover.py CACHE_DIR PAGE [PAGE ...]      # prints the infobox file and caption
"""
import json, os, re, subprocess, sys, time, urllib.parse

UA = "TsundokuDemoBuilder/1.0 (https://github.com/tsundoku-shelf/tsundoku)"
STEPS = (250, 330, 500, 960)


def curl(url, dest=None):
    cmd = ["curl", "-s", "-m", "90", "-A", UA, "-D", "-", "-L"]
    cmd += ["-o", dest] if dest else ["-o", "/dev/stdout"]
    r = subprocess.run(cmd + [url], capture_output=True)
    head = r.stdout.decode("latin1") if dest else ""
    return r, head


def page_info(cache, page, lang="en"):
    """Returns {file, caption, thumb_path} of the infobox image, cached as JSON."""
    jf = os.path.join(cache, "pages", re.sub(r"\W", "_", lang + "_" + page) + ".json")
    if os.path.exists(jf):
        with open(jf) as f:
            return json.load(f)
    os.makedirs(os.path.dirname(jf), exist_ok=True)
    url = f"https://{lang}.wikipedia.org/wiki/{urllib.parse.quote(page)}"
    r = subprocess.run(["curl", "-s", "-L", "-m", "60", "-A", UA, url], capture_output=True)
    h = r.stdout.decode("utf8", "replace")
    info = {"page": page, "url": url, "file": None, "caption": ""}
    m = re.search(r'class="infobox-image"[^>]*>.*?<img[^>]*resource="[^"]*/File:([^"]+)"[^>]*src="//(?:upload|thumb)\.wikimedia\.org/wikipedia/(\w+)/', h, re.S)
    if m:
        info["file"] = urllib.parse.unquote(m.group(1))
        info["repo"] = m.group(2)
        src = re.search(r'src="//(?:upload|thumb)\.wikimedia\.org/wikipedia/commons/thumb/([0-9a-f]/[0-9a-f]{2}/[^/"]+)/', h[m.start():])
        info["hash_path"] = src.group(1) if src else None
        c = re.search(r'class="infobox-caption"[^>]*>(.*?)</div>', h[m.start():], re.S)
        if c:
            info["caption"] = re.sub(r"\s+", " ", re.sub(r"<[^>]+>", "", c.group(1))).strip()
    with open(jf, "w") as f:
        json.dump(info, f, indent=1)
    return info


def download(cache, info, width=500):
    """Fetch a thumbnail (or the original for small files) of a Commons file; returns the path."""
    if info.get("repo") != "commons":
        return None
    import hashlib
    name = info["file"].replace(" ", "_")
    md5 = hashlib.md5(name.encode()).hexdigest()
    info["hash_path"] = f"{md5[0]}/{md5[:2]}/{name}"  # the directory is the md5 of the file name
    ext = os.path.splitext(name)[1].lower()
    dest = os.path.join(cache, "img", re.sub(r"\W", "_", info["page"]) + (".jpg" if ext in (".jpg", ".jpeg") else ".png"))
    os.makedirs(os.path.dirname(dest), exist_ok=True)
    if os.path.exists(dest) and os.path.getsize(dest) > 3000:
        return dest
    hp = info["hash_path"]
    base = urllib.parse.quote(urllib.parse.unquote(name))
    url = f"https://upload.wikimedia.org/wikipedia/commons/thumb/{hp}/{width}px-{base}"
    if ext == ".svg":
        url += ".png"
    for attempt in range(300):
        r, head = curl(url, dest)
        code = re.findall(r"HTTP/[\d.]+ (\d+)", head)[-1:] or ["0"]
        if code[0] == "200" and os.path.getsize(dest) > 3000:
            time.sleep(2)
            return dest
        wait = 20
        m = re.search(r"(?i)retry-after: *(\d+)", head)
        if m:
            wait = int(m.group(1)) + 3
        print("HTTP", code[0], name, "waiting", wait, flush=True)
        if os.path.exists(dest):
            os.remove(dest)
        if code[0] in ("400", "404"):
            return None
        time.sleep(wait)
    return None


if __name__ == "__main__":
    cache = sys.argv[1]
    for p in sys.argv[2:]:
        i = page_info(cache, p)
        print(p, "|", i.get("repo"), "|", i["file"], "|", i["caption"], flush=True)
        time.sleep(0.5)


def page_images(cache, page, lang="en"):
    """All Commons images of an article: [(file name, hash path)], skipping icons and non-images."""
    hf = os.path.join(cache, "pages", re.sub(r"\W", "_", lang + "_" + page) + ".html")
    os.makedirs(os.path.dirname(hf), exist_ok=True)
    if not os.path.exists(hf):
        url = f"https://{lang}.wikipedia.org/wiki/{urllib.parse.quote(page)}"
        r = subprocess.run(["curl", "-s", "-L", "-m", "60", "-A", UA, url], capture_output=True)
        with open(hf, "wb") as f:
            f.write(r.stdout)
        time.sleep(1)
    with open(hf, encoding="utf8", errors="replace") as f:
        h = f.read()
    seen, out = set(), []
    for m in re.finditer(r"wikipedia/commons/(?:thumb/)?([0-9a-f]/[0-9a-f]{2})/([^/\"?]+)", h):
        name = urllib.parse.unquote(m.group(2))
        if name in seen or not re.search(r"\.(jpe?g|png|gif|tiff?)$", name, re.I) or re.search(r"logo|icon|lock-|Commons-|Wikisource|Question_book|Flag_of|Edit-", name, re.I):
            continue
        seen.add(name)
        out.append((name, m.group(1)))
    return out


def commons_thumb(dest, name, width=1280):
    """Download a Commons file as a thumbnail of at most the given width (the hash directory is the md5 of
    the name); falls back to smaller sizes and finally the original for small scans."""
    import hashlib
    if os.path.exists(dest) and os.path.getsize(dest) > 3000:
        return dest
    name = name.replace(" ", "_")
    h = hashlib.md5(name.encode()).hexdigest()
    q = urllib.parse.quote(name)
    base = f"https://upload.wikimedia.org/wikipedia/commons/{h[0]}/{h[:2]}/{q}"
    urls = [f"https://upload.wikimedia.org/wikipedia/commons/thumb/{h[0]}/{h[:2]}/{q}/{w}px-{q}" for w in (1280, 960, 500, 330) if w <= width] + [base]
    os.makedirs(os.path.dirname(dest), exist_ok=True)
    for url in urls:
        for attempt in range(300):
            r, head = curl(url, dest)
            code = re.findall(r"HTTP/[\d.]+ (\d+)", head)[-1:] or ["0"]
            if code[0] == "200" and os.path.getsize(dest) > 3000:
                time.sleep(2)
                return dest
            if os.path.exists(dest):
                os.remove(dest)
            if code[0] in ("400", "404"):
                break  # this size does not exist: try the next one
            m = re.search(r"(?i)retry-after: *(\d+)", head)
            wait = int(m.group(1)) + 3 if m else 20
            print("HTTP", code[0], name, "waiting", wait, flush=True)
            time.sleep(wait)
    print("not available:", name, flush=True)
    return None
