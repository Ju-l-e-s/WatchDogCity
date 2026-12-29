"""Private archive benchmark. No API and no document content in stdout."""
import gzip
import json
import re
import resource
import statistics
import sys
import time
from hashlib import sha256
from pathlib import Path


def normalize(s):
    return " ".join(s.replace("’", "'").split())


def quotes(folder):
    if not (folder / "req2").exists():
        return []
    parts = json.loads((folder / "req2").read_bytes())["contents"][0]["parts"]
    s = parts[2]["text"]
    data, _ = json.JSONDecoder().raw_decode(s[s.index("{"):])
    return [fact["evidence"] for fact in data["critical_facts"]]


def extract(raw, engine, library):
    if engine == "pdfium":
        doc = library.PdfDocument(raw)
        try:
            return [dict(text=p.get_textpage().get_text_bounded()) for p in doc]
        finally:
            doc.close()
    with library.open(stream=raw, filetype="pdf") as doc:
        pages = []
        for p in doc:
            page = dict(text=p.get_text())
            if engine != "text":
                page.update(size=list(p.rect), rotation=p.rotation, words=p.get_text("words"),
                            images=[img["bbox"] for img in p.get_image_info()])
            if engine == "tables":
                page["tables"] = [dict(rows=t.extract(), cells=[r.cells for r in t.rows])
                                  for t in p.find_tables().tables]
            pages.append(page)
        return pages


def measure(root, engine):
    start = time.perf_counter()
    if engine == "pdfium":
        import pypdfium2 as library
    else:
        import pymupdf as library
    init = time.perf_counter() - start
    files = sorted(root.glob("[DMN][0-9][0-9]/source.pdf"))
    hashes = sorted(sha256(f.read_bytes()).hexdigest() for f in files)
    if sha256("".join(hashes).encode()).hexdigest() != (
            "ffa2a85929bc49331f51950358d92fdfa182fea29998927c626e206c9cdabd0a"):
        raise ValueError("unexpected archive")
    elapsed, sizes, hits, extra = [], [], [], []
    count = tables = 0
    for f in files:
        raw = f.read_bytes()
        start = time.perf_counter()
        pages = extract(raw, engine, library)
        elapsed.append(round((time.perf_counter() - start)*1000, 2))
        count += len(pages)
        tables += sum(len(p.get("tables", [])) for p in pages)
        encoded = json.dumps(pages, ensure_ascii=False, separators=(",", ":")).encode()
        sizes.append((len(raw), len(encoded), len(gzip.compress(encoded, compresslevel=6))))
        for group, folder in [(hits, f.parent), (extra, root/"low/step17/R"/f.parent.name)]:
            if group is extra and f.parent.name not in {"D01","D19","D20","D21","D22"}:
                continue
            mask = []
            for q in quotes(folder):
                needle = normalize(q["excerpt"])
                mask.append(bool(needle and needle in normalize(pages[q["page"]-1]["text"])))
            if mask:
                group.append(mask)
    def score(group):
        return sum(map(sum, group)), sum(map(len, group)), sum(map(all, group)), len(group)
    print(engine, "import ms", round(init*1000), "pages", count, "tables", tables,
          "ms first/median/p95/max", elapsed[0], statistics.median(elapsed),
          sorted(elapsed)[-2], max(elapsed), "RSS", resource.getrusage(resource.RUSAGE_SELF).ru_maxrss,
          "mean/max bytes", [(round(statistics.mean(s)),max(s)) for s in zip(*sizes)],
          "hits", score(hits), score(extra))
    return hits, extra


if __name__ == "__main__":
    if len(sys.argv) != 3 or sys.argv[2] not in ("pdfium", "text", "words", "tables"):
        sys.exit("measure.py PRIVATE_ARCHIVE pdfium|text|words|tables")
    measure(Path(sys.argv[1]), sys.argv[2])
