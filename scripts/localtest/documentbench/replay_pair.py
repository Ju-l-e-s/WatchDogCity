"""Reproduce the closed §35 comparison from private receipts. No approval or HTTP."""
import base64
from decimal import Decimal
import os
from pathlib import Path
import subprocess
import sys
import tempfile

from compare import SOL, checks, cost
from contract import FROZEN, MODEL, RESERVATION, check_review, prepare, score
from evidence import locate
from hybrid import decode_review, digest, encode
from recovery import require
from replay import complete

JOURNAL = "3f706697918abd941bd037bd1003a8f7c66f9672484d8d8e7f20f4c2a2c24879"


def receipt(archive, lines, model, case, op, rev, body):
    raw = (archive/f"{model}.{case}.{op}").read_bytes()
    key = [model, case, op, rev, digest(encode(body))]
    sent, received = next(lines), next(lines)
    require(sent[:-1] == ["pending", *key] and len(received) == 9
            and received[:7] == ["received", *key, digest(raw)], "unbound response")
    return decode_review(raw), received[4], Decimal(received[-1])


def usage(model, response):
    # Units of 10^-8 USD at the historical December rates.
    if model == SOL:
        u = response["usage"]
        require(response["service_tier"] in ("default", "standard") and response["store"] is False
                and response["reasoning"]["effort"] == "medium", "wrong settings")
        return (u["input_tokens"], u["output_tokens"], u["output_tokens_details"]["reasoning_tokens"],
                10*cost(model, u))
    u = response["usageMetadata"]
    i, t = u["promptTokenCount"], u["thoughtsTokenCount"]
    o = t + u["candidatesTokenCount"]
    require(u["totalTokenCount"] == i+o and not u.get("cachedContentTokenCount")
            and u["serviceTier"].lower() == "standard", "unexpected usage")
    return i, o, t, 75*i+375*o


def replay_pair(archive, corpus, folder, binary):
    import pypdfium2 as fi

    jobs = prepare(corpus, folder)
    ledger = (archive/"ledger").read_bytes()
    require(digest(ledger) == JOURNAL, "different journal")
    lines = iter(line.split() for line in ledger.decode().splitlines())
    require(next(lines) == ["reserved", FROZEN, str(RESERVATION)], "reservation")
    facts = decode_review((folder/"payload").read_bytes())["critical_facts"]
    results = []
    for model in (SOL, MODEL):
        for case in ("D20", "control"):
            rev, (count, body) = jobs[model, case]
            pre, _, start = receipt(archive, lines, model, case, "count", rev, count)
            response, bound, elapsed = receipt(archive, lines, model, case, "review", rev, body)
            n = pre["input_tokens" if model == SOL else "totalTokens"]
            i, o, t, fee = usage(model, response)
            record = next(lines)
            require(record[:-1] == ["usage", model, case, str(n)] and Decimal(record[-1]) == fee,
                    "usage mismatch")
            rows = checks(response, model) if model == SOL else complete(response)
            data = (body["input"][0]["content"][0]["file_data"].split(",")[1] if model == SOL
                    else body["contents"][0]["parts"][0]["inlineData"]["data"])
            with fi.PdfDocument(base64.b64decode(data, validate=True)) as pdf:
                def anchored(pages, quote):
                    return any(locate(pdf[p-1].get_textpage(), quote) for p in pages)
                ok = check_review(binary, rev, bound, "STOP", rows, facts, anchored)
            result = score(case, ok, rows)
            require(next(lines) == ["checked", model, case, *result.split()], "changed verdict")
            if case == "D20":
                require(ok and next(lines) == ["assessment", model, case, "faithful"], "stop")
            results.append((model, case, n, i, o, t, start, elapsed, fee, result))
    require(list(lines) == [["closed"]] and sum(r[-2] for r in results) <= RESERVATION, "not closed")
    return results


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as work:
        binary = Path(work)/"join"
        subprocess.run(["go", "build", "-o", str(binary), "."], cwd=Path(__file__).resolve().parent,
                       env=dict(os.environ, GOPROXY="off", GOTOOLCHAIN="local"), check=True)
        for row in replay_pair(*map(Path, sys.argv[1:]), binary):
            print(*row)
