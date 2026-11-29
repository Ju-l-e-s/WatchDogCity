"""Build the public synthetic PDFs from the reviewed, non-identifying excerpts.

This generator reads only the committed annotations and funding JSON fixtures.
The original PDFs are neither read nor copied.
"""
import json
from hashlib import sha256
from pathlib import Path
from textwrap import wrap

CORPUS = Path(__file__).resolve().parent
FIXTURES = CORPUS / "fixtures"


def pdf_bytes(source_id, page_count, excerpts):
    """Emit a minimal text-only PDF with physical pages and standard fonts."""
    objects = [
        b"<< /Type /Catalog /Pages 2 0 R >>",
        b"",  # Page tree is filled once all page references are known.
        b"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
    ]
    pages = []
    for number in range(1, page_count + 1):
        lines = [f"FIXTURE SYNTHETIQUE - {source_id} - page {number}"]
        for excerpt in sorted(excerpts.get(number, ())):
            normalized = " ".join(excerpt.split()).replace("−", "-")
            lines.extend(wrap(normalized, width=95, break_long_words=False, break_on_hyphens=False))
        assert len(lines) <= 50, (source_id, number, len(lines))
        stream = b"BT /F1 9 Tf 14 TL 40 780 Td\n"
        for line in lines:
            stream += b"<" + line.encode("cp1252").hex().encode("ascii") + b"> Tj T*\n"
        stream += b"ET\n"
        page, contents = len(objects) + 1, len(objects) + 2
        pages.append(f"{page} 0 R")
        objects.append(
            f"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] "
            f"/Resources << /Font << /F1 3 0 R >> >> /Contents {contents} 0 R >>".encode()
        )
        objects.append(f"<< /Length {len(stream)} >>\nstream\n".encode() + stream + b"endstream")
    objects[1] = f"<< /Type /Pages /Count {page_count} /Kids [{' '.join(pages)}] >>".encode()

    output = bytearray(b"%PDF-1.4\n")
    offsets = [0]
    for number, obj in enumerate(objects, 1):
        offsets.append(len(output))
        output.extend(f"{number} 0 obj\n".encode() + obj + b"\nendobj\n")
    xref = len(output)
    output.extend(f"xref\n0 {len(offsets)}\n0000000000 65535 f \n".encode())
    for offset in offsets[1:]:
        output.extend(f"{offset:010d} 00000 n \n".encode())
    output.extend(f"trailer\n<< /Size {len(offsets)} /Root 1 0 R >>\nstartxref\n{xref}\n%%EOF\n".encode())
    return output


def add_evidence(excerpts, evidence):
    excerpts.setdefault(evidence["page"], set()).add(evidence["excerpt"])


def main():
    manifest = json.loads((FIXTURES / "public-manifest.json").read_text())
    annotations = json.loads((CORPUS / "pilot_2026-11.json").read_text())["documents"]
    by_id = {row["id"]: row for row in annotations}
    for source_id, entry in manifest["documents"].items():
        excerpts = {}
        if source_id in by_id:
            doc = by_id[source_id]
            for key in ("critical_facts", "source_discrepancies", "secondary_facts"):
                for annotation in doc.get(key, []):
                    for evidence in annotation["evidence"]:
                        add_evidence(excerpts, evidence)
        if source_id.startswith("D23") or source_id.startswith("D02"):
            candidate = "D23-complet.json" if source_id.startswith("D23") else "D02-sans-delai.json"
            for fact in json.loads((FIXTURES / "funding-review" / candidate).read_text())["critical_facts"]:
                add_evidence(excerpts, fact["evidence"])
        if source_id.startswith("D02"):
            add_evidence(excerpts, {
                "page": 2,
                "excerpt": "selon les modalités financières qui seront définies dans le cadre d'une convention.",
            })

        path = FIXTURES / entry["file"]
        data = pdf_bytes(source_id, entry["pages"], excerpts)
        path.write_bytes(data)
        entry["synthetic_sha256"] = sha256(data).hexdigest()
    (FIXTURES / "public-manifest.json").write_text(json.dumps(manifest, indent=2) + "\n")


if __name__ == "__main__":
    main()
