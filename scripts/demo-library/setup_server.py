#!/usr/bin/env python3
"""Create the admin account and the demo libraries on a fresh server, then wait for the scan.

    python3 setup_server.py BASE_URL SETUP_TOKEN LIBRARY_ROOT

LIBRARY_ROOT holds books/ and comics/ (see build_books.py and build_comics.py). All metadata
providers are switched off so nothing replaces the covers.
"""
import http.cookiejar, json, sys, time, urllib.request

base, token, root = sys.argv[1:4]
op = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))


def call(method, path, body=None):
    req = urllib.request.Request(base + "/api/v1" + path, method=method,
                                 data=json.dumps(body).encode() if body is not None else None,
                                 headers={"Content-Type": "application/json"})
    with op.open(req) as r:
        raw = r.read()
        return json.loads(raw) if raw else None


call("POST", "/auth/setup", {"token": token, "username": "demo", "display_name": "Demo", "password": "demo-library-2026"})
for p in call("GET", "/metadata/providers"):
    if p["enabled"]:
        call("PUT", "/metadata/providers/" + p["id"], {"enabled": False})
libs = [("Books", "book", root + "/books"), ("Comics", "comic", root + "/comics"), ("Manga", "manga", root + "/manga")]
for name, kind, path in libs:
    lib = call("POST", "/libraries", {"name": name, "kind": kind, "mode": "readonly", "paths": [path]})
    print("library", name, lib.get("id"))
time.sleep(1)
for lib in call("GET", "/libraries"):
    for _ in range(120):
        st = call("GET", f"/libraries/{lib['id']}/scan")
        if not st or not st.get("running"):
            break
        time.sleep(1)
    print("scanned", lib["name"])

# Short descriptions so the series pages are not empty (written to the database only).
SUMMARIES = {
    "Voyages Extraordinaires": ("Jules Verne's cycle of adventure novels, from the centre of the Earth to the Moon and around the world.", ["Adventure", "Science fiction"]),
    "Sherlock Holmes": ("The detective of 221B Baker Street and his friend Dr. Watson.", ["Mystery", "Crime"]),
    "Little Nemo in Slumberland": ("Winsor McCay's Sunday pages: every week a boy's dream takes him further into Slumberland, until he wakes in the last panel.", ["Fantasy", "Humour"]),
    "Dream of the Rarebit Fiend": ("Weekly strips of nightmares that follow a late supper of Welsh rarebit.", ["Humour", "Surreal"]),
    "The Yellow Kid": ("The bald, yellow-nightshirted kid of Hogan's Alley, often called the first newspaper comic character.", ["Humour"]),
    "Buster Brown": ("A well-dressed boy and his dog Tige make mischief and then resolve to do better.", ["Humour"]),
    "Max und Moritz": ("Wilhelm Busch's tale of two rascals in seven pranks.", ["Humour", "Classic"]),
    "Histoire de M. Cryptogame": ("One of Rodolphe Toepffer's picture stories, an early ancestor of the comic.", ["Humour", "Classic"]),
    "The Katzenjammer Kids": ("Hans and Fritz, two German-American brothers, and their pranks on the Captain and Mama.", ["Humour"]),
    "Krazy Kat": ("George Herriman's strip about a cat who loves Ignatz Mouse, who answers with bricks, and Offissa Pupp, who guards the peace.", ["Humour", "Surreal"]),
    "Hokusai Manga": ("Katsushika Hokusai's sketchbooks of people, animals, landscapes and ghosts, published in fifteen volumes from 1814.", ["Art", "Classic"]),
    "Oz": ("L. Frank Baum's fourteen books of Oz, from the cyclone in Kansas to the Emerald City and beyond.", ["Fantasy", "Children"]),
    "Tarzan": ("Edgar Rice Burroughs' ape-man, from the African jungle to Paris and back.", ["Adventure"]),
    "Barsoom": ("John Carter and the dying world of Mars.", ["Science fiction", "Adventure"]),
    "Anne of Green Gables": ("Anne Shirley's years on Prince Edward Island.", ["Classic", "Children"]),
}
for lib in call("GET", "/libraries"):
    items = call("GET", f"/libraries/{lib['id']}/items")["items"]
    for it in items:
        if it["type"] == "series" and it["series"]["title"] in SUMMARIES:
            text, genres = SUMMARIES[it["series"]["title"]]
            call("PATCH", f"/series/{it['series']['id']}/metadata", {"summary": text, "genres": genres})
print("done")
