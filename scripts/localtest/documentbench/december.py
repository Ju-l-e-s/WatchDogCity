"""Offline cross-checks, never load the reference in request construction."""
import json
from pathlib import Path
import sys

from experiment import digest
from measure import normalize
from recovery import require
from relations import vote


def by_id(rows):
    data = {r["source_id"]: r for r in rows}
    require(len(data) == len(rows), "duplicate source")
    return data


def inventory(folder, analyses, newsletter):
    import pypdfium2 as fi

    refs = by_id(analyses["documents"])
    parts = ("adopted", "tensions", "briefs")
    letter = by_id([r for k in parts for r in newsletter[k]])
    files = {f.name: f for f in folder.glob("*.pdf")}
    require(files.keys() == refs.keys() == letter.keys() and len(refs) == 27, "manifest")
    summary = {"sections": [len(newsletter[k]) for k in parts], "pages": 0, "empty": 0,
               "chars": 0, "words": 0, "vote_match": [], "vote_diff": [], "abstain": [],
               "missing_fields": 0, "image_pages": 0, "text_and_image": 0}
    seen = set()
    for name in sorted(files):
        raw = files[name].read_bytes()
        ref = refs[name]
        key = digest(raw)
        require(key == ref["sha256"] and key not in seen, "source revision")
        seen.add(key)
        with fi.PdfDocument(raw) as doc:
            require(len(doc) == ref["pages_pdf"], "length")
            summary["pages"] += len(doc)
            votes = []
            for n, page in enumerate(doc, 1):
                tp = page.get_textpage()
                text = normalize(tp.get_text_bounded())
                summary["empty"] += not text
                summary["chars"] += len(text)
                summary["words"] += len(text.split())
                if any(o.type == fi.raw.FPDF_PAGEOBJ_IMAGE for o in page.get_objects()):
                    summary["image_pages"] += 1
                    summary["text_and_image"] += bool(text)
                if "VOTANTS" in text:
                    votes.append((n, vote(tp)))
        if len(votes) != 1 or votes[0][1] is None:
            summary["abstain"].append(name)
            continue
        page_no, table = votes[0]
        ok = page_no == ref["page_vote"] and table["Votants"][0] == ref["votants"]
        for field in ("Pour", "Contre", "Abstentions"):
            expected = ref["votes"][field.lower()]
            if field not in table:
                summary["missing_fields"] += 1
                ok &= expected in (0, None)  # compatible, never infer an explicit zero
            else:
                ok &= table[field][0] == expected
        summary["vote_match" if ok else "vote_diff"].append(name)
    return summary


if __name__ == "__main__":
    folder, analyses, letter = map(Path, sys.argv[1:])
    print(json.dumps(inventory(folder, json.loads(analyses.read_bytes()),
                               json.loads(letter.read_bytes())), indent=2))
