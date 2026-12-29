"""Small regression probes on frozen private copies. Never a publication gate."""
import csv
import hashlib
import io
import re
import subprocess
import sys
from pathlib import Path

from measure import normalize, quotes


def locate(textpage, excerpt):
    """Return unique PDFium rectangles in PDF coordinates or abstain."""
    n = textpage.count_chars()
    needle = normalize(excerpt)
    if not n or not needle:
        return []
    text = textpage.get_text_range(index=0, count=n).replace("’", "'")
    # Keep the character index in sync. Reject inserted/elided characters.
    if len(text) != n:
        return []
    pattern = r"\s+".join(map(re.escape, needle.split()))
    match = re.search(pattern, text)
    if not match or re.search(pattern, text[match.start()+1:]):
        return []
    count = textpage.count_rects(match.start(), match.end()-match.start())
    rects = [textpage.get_rect(i) for i in range(count)]
    page = textpage.page
    if not all(0 <= l < r <= page.get_width() and 0 <= b < t <= page.get_height()
               for l,b,r,t in rects):
        return []
    return rects


def grouped(rows):
    # H07 only. Carry the group across a verified continuation. Never discard
    # row zero of a continuation just because the engine calls it a header.
    group = None
    result = {}
    for label, amount in rows:
        if label and label.startswith("Pour les ") and amount is None:
            group = normalize(label)
            continue
        if not (group and label and amount):
            raise ValueError("unresolved row")
        key = group, normalize(label)
        if key in result:
            raise ValueError("ambiguous row")
        result[key] = normalize(amount)
    return result


def ocr_lines(page, rect, scale, start, end, psm):
    import pymupdf as pdf
    clip = rect.x0+start/scale, rect.y0, rect.x0+end/scale, rect.y1
    image = page.get_pixmap(matrix=pdf.Matrix(scale,scale), clip=clip, colorspace=pdf.csGRAY)
    tsv = subprocess.check_output(
        ["tesseract", "stdin", "stdout", "-l", "eng", "--psm", str(psm), "tsv"],
        input=image.tobytes("png"), timeout=15, stderr=subprocess.DEVNULL)
    lines = {}
    for row in csv.DictReader(io.StringIO(tsv.decode()), delimiter="\t", quoting=csv.QUOTE_NONE):
        if row["level"] == "5":
            key = row["block_num"], row["par_num"], row["line_num"]
            center = int(row["top"]) + int(row["height"])/2
            lines.setdefault(key, []).append((center, row["text"]))
    return [(sum(y for y,_ in line)/len(line), " ".join(s for _,s in line))
            for line in lines.values()]


def scan(page, scale=3):
    """Diagnostic for the two-column D19/D14 images. No fuzzy name matching."""
    import pymupdf as pdf
    rect = max((pdf.Rect(i["bbox"]) for i in page.get_image_info()), key=lambda r:r.get_area())
    if rect.get_area()*scale**2 > 8_000_000:
        raise ValueError("oversized raster")
    pix = page.get_pixmap(matrix=pdf.Matrix(scale,scale), clip=rect, colorspace=pdf.csGRAY)
    w, data = pix.width, pix.samples
    def darkness(x):
        return sum(t < 150 for t in data[x::w])
    cut = max(range(w//3,w*9//10), key=darkness)
    if darkness(cut) < pix.height/2:
        raise ValueError("weak separator")
    left = ocr_lines(page, rect, scale, 0, cut-2, 6)
    right = ocr_lines(page, rect, scale, cut+2, w, 11)
    for y,price in sorted(right):
        if re.fullmatch(r"[\d ]+[,.]\d{2} *€", price):
            near = [label for z,label in left if abs(z-y)<scale*3.7]
            yield y, price, near[0] if len(near)==1 else None


def holdout(root):
    import pymupdf as pdf
    paths = [root/"H01.pdf", root/"H07.pdf"]
    for path, digest in zip(paths, (
        "15cb20b63d7b9e2502ba91f8db5693d2fe37992685ba449523b0822852280b8c",
        "dcedb06afda05f4dcc074f7356f5adf531cac532656b04302c13283b6cf29796",
    )):
        if hashlib.sha256(path.read_bytes()).hexdigest()!=digest:
            raise ValueError("revision changed")
    with pdf.open(paths[0]) as doc:
        page = doc[1]
        print("H01 total in text", "27 636,94" in page.get_text(),
              "tables", len(page.find_tables().tables), "images", len(page.get_image_info()))
    with pdf.open(paths[1]) as doc:
        first, second = [[t for t in doc[i].find_tables().tables if t.col_count==2]
                         for i in (2,3)]
        a, b = first[0], second[0]
        if len(first)!=1 or len(second)!=1 or any(abs(a.bbox[i]-b.bbox[i])>1 for i in (0,2)):
            raise ValueError("unverified continuation")
        rows = a.extract()[1:]+b.extract()
        by_key = grouped(rows)
        if len(by_key)!=8 or list(by_key.values())!=[
                "19,20 €","41,90 €","57,80 €","115,50 €","Exonération","19,20 €","38,40 €","78,70 €"]:
            raise ValueError("grid discrepancy")
        target = ("Pour les dispositifs publicitaires et préenseignes (affichage numérique)",
                  "Superficie > 50 m²")
        if by_key[target]!="115,50 €":
            raise ValueError("wrong group")
        print("H07 keyed rows", len(by_key), "removed row detected",
              target not in grouped([row for row in rows if row[1]!="115,50 €"]))


def archived(root):
    import pypdfium2 as fi
    import pymupdf as pdf
    files = sorted(root.glob("[DMN][0-9][0-9]/source.pdf"))
    if len(files) != 22:
        raise ValueError("archive incomplete")
    for group in (root, root/"low/step17/R"):
        hits = total = 0
        for path in files:
            if group != root and path.parent.name not in {"D01","D19","D20","D21","D22"}:
                continue
            doc = fi.PdfDocument(path)
            try:
                for q in quotes(group/path.parent.name):
                    total += 1
                    page = doc[q["page"]-1]
                    hits += bool(locate(page.get_textpage(), q["excerpt"]))
            finally:
                doc.close()
        print("unique in-bounds positions", hits, "/", total)
    for k,n in [("D19",3),("D19",4),("D14",3)]:
        with pdf.open(root/k/"source.pdf") as doc:
            rows = list(scan(doc[n-1]))
            print(k, n, "prices", len(rows), "paired", sum(r[2] is not None for r in rows))


if __name__ == "__main__":
    if len(sys.argv) not in (2,3):
        sys.exit("evidence.py PRIVATE_HOLDOUT [PRIVATE_ARCHIVE]")
    holdout(Path(sys.argv[1]))
    if len(sys.argv) == 3:
        archived(Path(sys.argv[2]))
