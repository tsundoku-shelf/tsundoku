#!/usr/bin/env python3
"""Download the public-domain Project Gutenberg texts used for the demo library.

Source: the Hugging Face dataset manu/project_gutenberg (parquet, one row per book; ids look like
"1342-0"). Only the id column is scanned, then the row groups holding the wanted books are read.

    pip install pyarrow huggingface_hub
    python3 fetch_texts.py OUT_DIR
"""
import os, sys
import pyarrow.parquet as pq
from huggingface_hub import HfFileSystem

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import catalog

# Gutenberg ebook numbers of the catalogue; the dataset is a subset, so books that are missing get a
# placeholder text in build_books.py (only cover and metadata show on the shelves).
WANT = {str(r[8]) for r in catalog.BOOKS if r[8]}
BASE = "datasets/manu/project_gutenberg/data/"


def main(out):
    os.makedirs(out, exist_ok=True)
    fs = HfFileSystem()
    files = [f for f in fs.ls(BASE.rstrip("/"), detail=False) if "/en-" in f or "/de-" in f]
    jobs = {}
    for f in files:
        ids = pq.ParquetFile(fs.open(f, "rb")).read(columns=["id"]).column("id").to_pylist()
        for i, x in enumerate(ids):
            n = x.split("-")[0]
            if n in WANT and not os.path.exists(f"{out}/{n}.txt"):
                jobs.setdefault(f, []).append((i, n))
        print("scanned", f[-30:], flush=True)
    for f, items in jobs.items():
        pf = pq.ParquetFile(fs.open(f, "rb"))
        off = 0
        for rg in range(pf.num_row_groups):
            n = pf.metadata.row_group(rg).num_rows
            here = [(i - off, b) for i, b in items if off <= i < off + n]
            if here:
                col = pf.read_row_group(rg, columns=["text"]).column("text")
                for j, b in here:
                    with open(f"{out}/{b}.txt", "w", encoding="utf8") as f:
                        f.write(col[j].as_py())
                    print("got", b, flush=True)
            off += n


if __name__ == "__main__":
    main(sys.argv[1])
