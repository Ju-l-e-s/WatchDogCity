"""Offline v3 replay. Recreate both requests, bind receipts and run native QC."""
import json
import os
from pathlib import Path
import subprocess
import tempfile

from compare import cost, count_request
from hybrid import decode_review
from native import MODEL, SOL, digest, encode, prepare, require


def counts(model, body):
    if model == SOL:
        return count_request(body)
    require(model == MODEL, "provider")
    return {"generateContentRequest": dict(body, model="models/"+model)}


def usage(model, response, *, large=False):
    """Report costs in 10^-8 USD, separately from transport completeness."""
    if model == SOL:
        u = response["usage"]
        i, o = u["input_tokens"], u["output_tokens"]
        thoughts = u["output_tokens_details"]["reasoning_tokens"]
        fee = cost(model, u)*10
        ttl = u["input_tokens_details"].get("cache_write_tokens_details", {})
        require(not ttl.get("ttl_12h_tokens", 0) and response.get("service_tier") in ("default", "standard")
                and response["store"] is False and response["reasoning"]["effort"] == "medium", "tier")
        total = u["total_tokens"]
        january = fee
    else:
        require(model == MODEL, "model")
        u = response["usageMetadata"]
        i, cached, thoughts, visible = (u.get(k, 0) for k in (
            "promptTokenCount", "cachedContentTokenCount", "thoughtsTokenCount", "candidatesTokenCount"))
        require(all(type(x) is int and x >= 0 for x in (i, cached, thoughts, visible))
                and cached <= i and u["serviceTier"].lower() == "standard", "tier")
        o = thoughts + visible
        total = u["totalTokenCount"]
        fee = (i-cached)*75 + cached*7.5 + o*375
        january = fee*2
    require(not large or model == SOL, "unsupported tier")
    inputs, outputs, ceiling = (64000, 12544, 28544000) if large else (
        16000, 8448, 12448000 if model == SOL else 8736000)
    require(0 < i <= inputs and 0 < o <= outputs and i+o == total
            and 0 < january <= ceiling, "usage")
    return i, o, thoughts, fee, january


def message(model, response):
    if model == SOL:
        require(response["id"] and response["model"] == model and response["status"] == "completed"
                and not response.get("error") and not response.get("incomplete_details"), "incomplete")
        msg, = [m for m in response["output"] if m["type"] != "reasoning"]
        part, = msg["content"]
        require(msg["type"] == "message" and msg["status"] == "completed"
                and part["type"] == "output_text", "refused")
        return part["text"]
    require(model == MODEL and response["modelVersion"] == model and response["responseId"], "model")
    c, = response["candidates"]
    require(c["finishReason"] == "STOP", "incomplete")
    return "".join(p["text"] for p in c["content"]["parts"] if not p.get("thought")).strip()


def evaluate(pdf, draft, case, model, body, raw_path, receipt, *, pdfium=False, preindex=False):
    raw = raw_path.read_bytes()
    require(receipt[:6] == ["received", case, model, "review", digest(encode(body)), digest(raw)],
            "unbound response")
    response = decode_review(raw)
    text = message(model, response)
    report = decode_review(text)
    prompt = body["input"][0]["content"][1]["text"] if model == SOL else body["contents"][0]["parts"][1]["text"]
    here = Path(__file__).resolve().parent
    with tempfile.TemporaryDirectory() as tmp:
        overlay, item, hold, result = [Path(tmp)/s for s in ("overlay", "item", "hold", "result")]
        env = dict(os.environ, GOPROXY="off", AWS_EC2_METADATA_DISABLED="true",
                   BENCH_PREINDEX=str(int(preindex)), BENCH_SOURCE=digest(pdf.read_bytes()), BENCH_PROMPT=digest(prompt.encode()),
                   BENCH_RAW=str(raw_path.resolve()), BENCH_RECEIPT=receipt[5], BENCH_TIME=receipt[6],
                   BENCH_MODEL=model, BENCH_VERDICT=digest(text.encode()), BENCH_CASE=case,
                   BENCH_PDF=str(pdf.resolve()), BENCH_DRAFT=str(draft.resolve()), BENCH_ITEM=str(item),
                   BENCH_HOLD=str(hold), BENCH_RESULT=str(result))
        for module in ("worker", "validator"):
            cwd = here.parents[2]/"lambdas"/module
            overlay.write_text(json.dumps({"Replace": {
                str(cwd/"replay_local_test.go"): str(here/"testdata"/("replay_"+module+"_test.go"))}}))
            subprocess.run(["go", "test", *(["-tags", "pdfium"] if pdfium and module == "worker" else []), "-overlay", str(overlay), "-count=1", "-run", "^TestLocalReceipt$", "."],
                           cwd=cwd, env=env, check=True, stdout=subprocess.DEVNULL)
            if hold.exists():
                require(module == "worker" and not item.exists(), "inconsistent hold")
                return report, {"approved": False, "hold": hold.read_text()}
        return report, json.loads(result.read_bytes())

JOURNAL = "1f37ac3e881bf90fff286c753532fe1f8694d0e963542cfa9143a0103c8f3ca9"


def replay(archive, drafts, d19):
    ledger = (archive/"ledger").read_bytes()
    require(digest(ledger) == JOURNAL, "changed journal")
    lines = iter(row.split() for row in ledger.decode().splitlines())
    header = next(lines)
    require(header[0] == "reserved" and int(header[2]) == 42368000, "reservation")
    d02 = Path(__file__).resolve().parents[3]/"lambdas/worker/corpus/fixtures/funding-review/D02-2026_120.synthetic.pdf"
    jobs, manifest = [], []
    for case, pdf in (("D02", d02), ("D19", d19)):
        draft = drafts/(case+".trial")
        for model, body in prepare(pdf, draft).items():
            manifest.append([case, model, digest(encode([model, body]))])
            jobs.append((case, model, body, pdf, draft))
    require(digest(encode(manifest)) == header[1], "changed request")
    for case, model, body, pdf, draft in jobs:
        for op, data in (("count", counts(model, body)), ("review", body)):
            sent, received = next(lines), next(lines)
            path = archive/f"{case}.{model}.{op}"
            key = [case, model, op, digest(encode(data))]
            raw = path.read_bytes()
            require(sent[:-1] == ["pending", *key] and received[:6] == ["received", *key, digest(raw)],
                    "receipt mismatch")
            if op == "count":
                n = decode_review(raw)["input_tokens" if model == SOL else "totalTokens"]
                require(type(n) is int and 0 < n <= 12000, "count")
        stats = usage(model, decode_review(raw))
        require(next(lines) == ["usage", case, model, str(n), *map(str, stats)], "usage mismatch")
        report, result = evaluate(pdf, draft, case, model, body, path, received)
        require(next(lines) == ["native", case, model, str(result["approved"]), str(result.get("complete", "-"))],
                "changed admission")
        require(next(lines) == ["assessment", case, model, "pass" if case == "D02" else "control"], "assessment")
        print(case, model, n, *stats, result, [row["status"] for row in report["axes"]])
    require(list(lines) == [["closed"]], "incomplete trial")


def replay_d21(archive, draft, pdf):
    """§39. Frozen draft, no retroactive addition of a session date."""
    journal = (archive/"D21.ledger").read_bytes()
    require(digest(journal) == "c95a9489a63686e4151f1c159718e0bab663d8bcde45128c7fd113d85fc3b75a", "journal")
    lines = [row.split() for row in journal.decode().splitlines()]
    body = prepare(pdf, draft, pdfium=True)[SOL]
    require(digest(encode([SOL, body])) == lines[0][1], "different D21 request")
    for op, data, receipt in (("count", counts(SOL, body), lines[2]), ("review", body, lines[4])):
        path = archive/("D21."+op)
        raw = path.read_bytes()
        require(receipt[:6] == ["received", "D21", SOL, op, digest(encode(data)), digest(raw)], "receipt")
        if op == "count":
            n = decode_review(raw)["input_tokens"]
    stats = usage(SOL, decode_review(raw))
    require(lines[5] == ["usage", "D21", SOL, str(n), *map(str, stats)], "usage")
    report, result = evaluate(pdf, draft, "D21", SOL, body, path, lines[4], pdfium=True)
    require(not result["approved"] and "objection on A3" in result["hold"], "D21 must remain on hold")
    print("D21", n, *stats, result, [a["status"] for a in report["axes"]])


def replay_sol(ledger, draft, pdf, pin):
    """Pinned, preindexed revision. A different prompt or verdict fails closed."""
    raw = ledger.read_bytes()
    require(digest(raw) == pin and ledger.suffix == ".ledger", "journal")
    case = ledger.stem
    rows = [r.split() for r in raw.decode().splitlines()]
    require(len(rows) == 7 and rows[0][0] == "reserved", "incomplete journal")
    large = rows[0][2] == "28544000"
    require(large or rows[0][2] == "12448000", "unexpected reservation")
    body = prepare(pdf, draft, pdfium=True, preindex=True)[SOL]
    count = counts(SOL, body)
    if large:
        body["max_output_tokens"] = 12288
    require(digest(encode([SOL, body])) == rows[0][1], "different request")
    for pos, op, data in ((1, "count", count), (3, "review", body)):
        path = ledger.with_suffix("."+op)
        raw = path.read_bytes()
        key = [case, SOL, op, digest(encode(data))]
        require(rows[pos] == ["pending", *key] and
                rows[pos+1][:6] == ["received", *key, digest(raw)], "receipt")
        if op == "count":
            n = decode_review(raw)["input_tokens"]
            require(type(n) == int and 0 < n <= (60000 if large else 12000), "precount")
    stats = usage(SOL, decode_review(raw), large=large)
    require(rows[5] == ["usage", case, SOL, str(n), *map(str, stats)], "usage")
    _, result = evaluate(pdf, draft, case, SOL, body, path, rows[4], pdfium=True, preindex=True)
    require(rows[6] == ["native", case, str(result["approved"]), str(result.get("complete", "-"))],
            "changed admission")
    print(case, n, *stats, result["approved"], result.get("complete"))


def replay_archive(folder, pin):
    """Verify a durable §42+ trial, including the actual wire bodies."""
    os.environ["BENCH_CURRENT"] = "1"
    manifest = (folder/"manifest.json").read_bytes()
    binding = [digest(manifest)] + [digest((folder/name).read_bytes()) for name in
                                    ("count.receipt.json", "review.receipt.json", "native.json")]
    require(digest(encode(binding)) == pin, "untrusted archive")
    meta = json.loads(manifest)
    pdf, = folder.glob("*_expurge.pdf")
    draft = folder/"draft.json"
    require(digest(pdf.read_bytes()) == meta["pdf"] and digest(draft.read_bytes()) == meta["draft"], "source")
    body = prepare(pdf, draft, pdfium=True, preindex=True)[SOL]
    count = counts(SOL, body)
    body["max_output_tokens"] = 12288
    for op, data in (("count", count), ("review", body)):
        key = digest(encode(data))
        require(meta[op] == key and (folder/f"{op}.request.json").read_bytes() == encode(data), "request")
        path = folder/f"{op}.response.json"
        raw = path.read_bytes()
        receipt = json.loads((folder/f"{op}.receipt.json").read_bytes())["binding"]
        require(receipt[:6] == ["received", folder.name, SOL, op, key, digest(raw)], "receipt")
        if op == "count":
            n = decode_review(raw)["input_tokens"]
    stats = usage(SOL, decode_review(raw), large=True)
    reserved = (n+4000)*250 + 12544*1000
    require(0 < n <= 60000 and stats[0] == n and stats[1] <= 12288
            and stats[3] <= reserved <= meta["ceiling_e8_usd"], "usage")
    _, result = evaluate(pdf, draft, folder.name, SOL, body, path, receipt, pdfium=True, preindex=True)
    require(result == json.loads((folder/"native.json").read_bytes()), "changed native verdict")
    print(folder.name, result["approved"], stats)


if __name__ == "__main__":
    import sys
    os.umask(0o077)
    if sys.argv[1:2] == ["--archive"]:
        replay_archive(Path(sys.argv[2]), sys.argv[3])
    elif sys.argv[1:2] == ["--sol"]:
        replay_sol(*map(Path, sys.argv[2:5]), sys.argv[5])
    elif sys.argv[1:2] == ["--d21"]:
        replay_d21(*map(Path, sys.argv[2:]))
    else:
        replay(*map(Path, sys.argv[1:]))
