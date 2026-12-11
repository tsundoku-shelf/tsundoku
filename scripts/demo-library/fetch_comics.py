#!/usr/bin/env python3
"""Download public-domain comic scans from Wikimedia Commons (upload.wikimedia.org).

    python3 fetch_comics.py OUT_DIR

Polite on purpose: it waits out HTTP 429 (Retry-After; upload.wikimedia.org throttles shared\naddresses hard, so this can take a while) and pauses between requests.
All files are Commons uploads tagged public domain (publications from 1896-1905 or earlier).
"""
import os, subprocess, sys, time, urllib.parse

FILES = """\
7/7a/Little_Nemo_1906-10-14.jpg
d/df/Little_Nemo_1907-09-29.jpg
a/a3/1896-11-15_Yellow_Kid.jpg
0/09/Dream_of_the_Rarebit_Fiend_1905-01-28.jpg
f/fc/Max_und_Moritz_(Busch)_014.png
1/17/Busterbrown15.jpg
5/5b/Max_und_Moritz_(Busch)_029.png""".split("\n")


def main(out):
    os.makedirs(out, exist_ok=True)
    for f in FILES:
        a, b, name = f.split("/", 2)
        dest = os.path.join(out, name)
        if os.path.exists(dest) and os.path.getsize(dest) > 5000:
            continue
        url = f"https://upload.wikimedia.org/wikipedia/commons/{a}/{b}/{urllib.parse.quote(name)}"
        while True:
            r = subprocess.run(["curl", "-s", "-m", "90", "-A", "DemoImageFetcher/1.0", "-D", "-", "-o", dest, url],
                               capture_output=True, text=True)
            code = r.stdout.split("HTTP/2 ")[-1][:3]
            if code == "200":
                break
            wait = 60
            for line in r.stdout.splitlines():
                if line.lower().startswith("retry-after:"):
                    wait = int(line.split(":")[1]) + 10
            os.remove(dest) if os.path.exists(dest) else None
            print("HTTP", code, name, "waiting", wait, flush=True)
            time.sleep(wait)
        print("ok", name, flush=True)
        time.sleep(30)


if __name__ == "__main__":
    main(sys.argv[1])
