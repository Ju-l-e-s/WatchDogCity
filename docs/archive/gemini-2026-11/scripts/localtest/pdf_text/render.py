"""Render the frozen municipal PDF corpus for the isolated Gemini text arm."""
import argparse
from hashlib import sha256
from importlib.metadata import version
import json
from pathlib import Path
import re
import sys
import unicodedata

import pymupdf

CORPUS = Path(__file__).resolve().parents[3] / "lambdas/worker/corpus"
PDF_DIR = CORPUS / "fixtures/pilot-2026-11"
TEXT_DIR = CORPUS / "fixtures/pilot-2026-11-text"
REFERENCE = CORPUS / "pilot_2026-11.json"
PYMUPDF_VERSION = "1.28.2"


def digest(data):
    return sha256(data).hexdigest()


def compact(text):
    return " ".join(text.split())


def read_region(page, rectangle):
    if rectangle.is_empty or rectangle.width < 1 or rectangle.height < 1:
        return ""
    text = page.get_text("text", clip=rectangle, sort=True)
    return "\n".join(compact(line) for line in text.splitlines()).strip()


def table_lines(page, table):
    """Keep positions from the grid and rejoin glyphs inside a cell only."""
    lines, uncertain, combined = [], [], []
    for n, (row, geometry) in enumerate(zip(table.extract(), table.rows, strict=True), 1):
        cells = []
        for column, (value, bbox) in enumerate(zip(row, geometry.cells, strict=True), 1):
            if bbox is None:
                cells.append("[fusion]")
                continue
            source = compact(value or "")
            visual = compact(read_region(page, pymupdf.Rect(bbox)))
            # For split glyph runs such as "- 1 ,200,000", the visual
            # projection restores spacing without changing any character.
            if "".join(source.split()) == "".join(visual.split()):
                source = visual
            else:
                uncertain.append(f"L{n} C{column}")
            if source.count("€") > 1 or source.count(":") > 1:
                combined.append(f"L{n} C{column}")
            cells.append(source.replace("|", r"\|"))
        lines.append((f"L{n:02d} | " + " | ".join(cells)).rstrip())
    if uncertain:
        lines.append("[Certains libellés de cellules sont mal découpés : " + ", ".join(uncertain) + ".]")
    if combined:
        lines.append("[Plusieurs montants ou libellés dans la même cellule, association à vérifier : " + ", ".join(combined) + ".]")
    return "\n".join(lines)


def render_page(page):
    bounds = page.rect
    title = f"=== Page physique {page.number + 1} ==="
    body = read_region(page, bounds)
    parts = [title]
    large_images = sum(
        (pymupdf.Rect(image["bbox"]) & bounds).get_area() >= 0.05 * bounds.get_area()
        for image in page.get_image_info()
    )
    if large_images:
        parts.append(f"[{large_images} zone(s) image non transcrite(s).]")
    # Preserve unusual glyphs verbatim and flag the font-mapping problem for
    # these French documents. This does not attempt to repair the formula.
    if re.search(r"[\u0b00-\u0c7f\ufffd]", body):
        parts.append("[Caractères atypiques dans le texte extractible, à contrôler dans le PDF.]")
    tables = sorted(page.find_tables().tables, key=lambda table: (table.bbox[1], table.bbox[0]))
    if any(a.bbox[3] > b.bbox[1] for a, b in zip(tables, tables[1:])):
        parts.append("[Grilles qui se chevauchent : texte en ordre visuel sans associations supplémentaires.]")
        return "\n\n".join(parts + [body])

    top = bounds.y0
    for index, table in enumerate(tables, 1):
        left, upper, right, lower = table.bbox
        parts.append(read_region(page, pymupdf.Rect(bounds.x0, top, bounds.x1, upper)))
        parts.append(f"Tableau {index} — lignes Lxx, colonnes dans l’ordre de gauche à droite")
        parts.append(table_lines(page, table))
        # A narrow table can have a caption or notes alongside it.
        for edge, rectangle in [
            ("gauche", pymupdf.Rect(bounds.x0, upper, left, lower)),
            ("droite", pymupdf.Rect(right, upper, bounds.x1, lower)),
        ]:
            side = read_region(page, rectangle)
            if side:
                parts.append(f"Texte à {edge} du tableau {index}\n{side}")
        top = lower
    parts.append(read_region(page, pymupdf.Rect(bounds.x0, top, bounds.x1, bounds.y1)))
    return "\n\n".join(p for p in parts if p)


def corpus_docs():
    reference = REFERENCE.read_bytes()
    return digest(reference), json.loads(reference)["documents"]


def snapshot():
    installed = version("pymupdf")
    if installed != PYMUPDF_VERSION:
        raise ValueError(f"PyMuPDF {installed}, version figée attendue {PYMUPDF_VERSION}")
    reference_sha, docs = corpus_docs()
    manifest = {"pymupdf": installed, "reference_sha256": reference_sha, "documents": {}}
    output = {}
    for entry in docs:
        name = entry["id"]
        data = (PDF_DIR / name).read_bytes()
        if digest(data) != entry["sha256"]:
            raise ValueError(f"{name}: empreinte PDF différente des annotations")
        with pymupdf.open(stream=data, filetype="pdf") as doc:
            if len(doc) != entry["pages"]:
                raise ValueError(f"{name}: nombre de pages inattendu")
            text = ("\n\n".join(map(render_page, doc)) + "\n").encode("utf-8")
        output[name + ".txt"] = text
        manifest["documents"][name] = {
            "pages": entry["pages"], "pdf_sha256": entry["sha256"],
            "text_bytes": len(text), "text_sha256": digest(text),
        }
    output["manifest.json"] = (json.dumps(manifest, sort_keys=True, indent=2) + "\n").encode("utf-8")
    return output


def match_form(text):
    text = unicodedata.normalize("NFKC", text).casefold()
    return compact(text.translate(str.maketrans({"’": "'", "−": "-", "–": "-"})))


def locate_passage(document, page_number, excerpt):
    """Locate a passage independently of the model's factual assertion."""
    if not isinstance(page_number, int) or isinstance(page_number, bool) or not 1 <= page_number <= len(document):
        return "page_invalide"
    if not isinstance(excerpt, str) or not (needle := match_form(excerpt)):
        return "passage_vide"

    def matches(page):
        original = page.get_text("text", sort=True)
        if needle in match_form(original):
            return True
        # A table can contain valid cell text whose visual reading stream
        # interleaves neighboring columns. Check each cell independently.
        return any(
            needle in match_form(read_region(page, pymupdf.Rect(bbox)))
            for table in page.find_tables().tables
            for row in table.rows
            for bbox in row.cells
            if bbox is not None
        )

    if matches(document[page_number - 1]):
        return "localise_sur_page"
    if any(matches(p) for p in document if p.number != page_number - 1):
        return "localise_sur_autre_page"
    return "a_verifier_visuellement"


def check_journal(path):
    _, docs = corpus_docs()
    allowed = {entry["id"]: entry["sha256"] for entry in docs}
    with path.open(encoding="utf-8") as journal:
        for line in journal:
            record = json.loads(line)
            if record.get("kind") != "response" or record.get("stage") not in {"pdf_native", "pdf_local_text"}:
                continue
            name = record["pdf"]
            if name not in allowed:
                raise ValueError("document hors corpus")
            data = (PDF_DIR / name).read_bytes()
            if digest(data) != allowed[name]:
                raise ValueError("version PDF non conforme")
            try:
                facts = json.loads(record.get("raw", ""))["critical_facts"]
            except (ValueError, KeyError, TypeError):
                continue
            if not isinstance(facts, list):
                continue
            with pymupdf.open(stream=data, filetype="pdf") as doc:
                for index, fact in enumerate(facts, 1):
                    evidence = fact.get("evidence") if isinstance(fact, dict) else None
                    evidence = evidence if isinstance(evidence, dict) else {}
                    print(json.dumps({
                        "pdf": name, "arm": record["arm"], "fact": index,
                        "localisation": locate_passage(doc, evidence.get("page"), evidence.get("excerpt")),
                    }, ensure_ascii=False))


def main():
    pymupdf.set_messages(stream=sys.stderr)
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--freeze", action="store_true", help="écrire le rendu de référence")
    mode.add_argument("--evidence", type=Path, help="contrôler les localisations d’un journal du banc")
    args = parser.parse_args()
    if args.evidence:
        check_journal(args.evidence)
    else:
        files = snapshot()
        if args.freeze:
            TEXT_DIR.mkdir(exist_ok=True)
            for name, data in files.items():
                (TEXT_DIR / name).write_bytes(data)
        else:
            for name, data in files.items():
                if data != (TEXT_DIR / name).read_bytes():
                    raise SystemExit(f"{name}: le rendu n’est pas identique au corpus figé")
        print(files["manifest.json"].decode("utf-8"), end="")


if __name__ == "__main__":
    main()
