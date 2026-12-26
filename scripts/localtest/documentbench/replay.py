"""Offline replay of the stopped §30 pair. Never writes approval or repairs JSON."""
import base64
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile

from evidence import locate
from hybrid import FROZEN, MODEL, LIMIT, decode_review, digest, encode, manifest, plan, reconcile, reserve
from recovery import require

# Pin the journal captured at transport time, independently of local response files.
JOURNAL = "3aa2ddabe70d77f44063833da65611cbac9c77379e2082d7920297e0f6aa5895"


def binding(records, name, job, raw):
    revision, body = job
    sent = [name, "generateContent", revision, digest(encode(body))]
    pending = ["pending", *sent, str(reserve(LIMIT))]
    matches = [i for i, row in enumerate(records) if row == pending]
    require(len(matches) == 1 and matches[0]+1 < len(records), "missing or ambiguous request")
    receipt = records[matches[0]+1]
    require(len(receipt) == 8 and receipt[:6] == ["received", *sent, digest(raw)],
            "response does not match request")
    return receipt[3], receipt[6]


def complete(response):
    require(response["modelVersion"] == MODEL and response.get("responseId")
            and len(response["candidates"]) == 1, "unexpected model or candidates")
    candidate = response["candidates"][0]
    # Even a complete, explicitly grounded finding in a prefix is not a verdict.
    require(candidate["finishReason"] == "STOP", "incomplete response")
    parts = candidate["content"]["parts"]
    rows = decode_review("".join(p["text"] for p in parts if not p.get("thought")))
    require(isinstance(rows, list) and all(set(row) == {
        "id", "status", "reason", "pages", "facts", "excerpt"} for row in rows), "invalid report")
    return rows


def replay(archive, corpus, drafts, name):
    import pypdfium2 as fi

    jobs = list(plan(corpus, drafts))
    ledger = (archive/"ledger").read_bytes()
    require(manifest(jobs) == FROZEN and digest(ledger) == JOURNAL, "different trial")
    require(name in ("D20", "control"), "not attempted")
    job = jobs[0 if name == "D20" else 1]
    raw = (archive/(name+".generateContent")).read_bytes()
    receipt, timestamp = binding([s.split() for s in ledger.decode().splitlines()], name, job, raw)
    response = json.loads(raw)
    rows = complete(response)
    parts = job[1]["contents"][0]["parts"]
    pdf = base64.b64decode(parts[0]["inlineData"]["data"])
    payload = (drafts["D20"]/"payload").read_bytes()
    require(parts[1]["text"].partition("\nCandidat\n")[2].partition("\nRendus\n")[0].encode() == payload,
            "payload changed after freeze")
    facts = json.loads(payload)["critical_facts"]
    ids = {f["id"] for f in facts}
    with fi.PdfDocument(pdf) as doc:
        def anchored(pages, quote):
            return any(locate(doc[n-1].get_textpage(), quote) for n in pages)
        require(len(doc) == 3 and len(ids) == len(facts) and all(
            anchored([f["evidence"]["page"]], f["evidence"]["excerpt"]) for f in facts),
            "invalid source facts")
        # Never execute a binary from the private response archive.
        with tempfile.TemporaryDirectory() as work:
            binary = Path(work)/"join"
            subprocess.run(["go", "build", "-o", str(binary), "."], cwd=Path(__file__).resolve().parent,
                           env=dict(os.environ, GOPROXY="off", GOTOOLCHAIN="local"), check=True)
            ok = reconcile(binary, job[0], receipt, response["candidates"][0]["finishReason"],
                           rows, ids, anchored)
    require(ok and name != "control", "held")
    return dict(model=MODEL, received=timestamp, pdf=digest(pdf), payload=digest(payload),
                response=digest(raw), revision=receipt)


if __name__ == "__main__":
    archive, corpus, *folders = map(Path, sys.argv[1:])
    drafts = dict(zip(("D20", "D21", "D22"), folders, strict=True))
    print(json.dumps(replay(archive, corpus, drafts, "D20")))
