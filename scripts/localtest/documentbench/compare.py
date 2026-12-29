"""Offline §32 comparison. No HTTP, file upload, credentials, or approval path."""
import json
from pathlib import Path
import sys

from hybrid import FROZEN, LIMIT, QUESTIONS, SCHEMA_H, decode_review, digest, encode, manifest, plan
from recovery import require

SOL = "gpt-6.2-sol"
ASTRA = "gpt-6.3-astra"
MAX_COUNT = 12_000
# Units of 0.1 micro-USD. Short Standard, 30 min writes, no tools.
RATES = {SOL: (20, 1, 25, 100), ASTRA: (80, 4, 100, 400)}


def cost(model, usage):
    normal, read, write, output = RATES[model]
    i, o = usage["input_tokens"], usage["output_tokens"]
    details = usage["input_tokens_details"]
    cached = details["cached_tokens"]
    # Bound rather than assume free writes when the field is unavailable.
    written = details.get("cache_write_tokens", i - cached)
    thoughts = usage["output_tokens_details"]["reasoning_tokens"]
    require(all(type(v) is int and v >= 0 for v in (i, o, cached, written, thoughts))
            and cached + written <= i <= 272_000 and 0 < i and thoughts <= o, "usage")
    return normal*(i-cached-written) + read*cached + write*written + output*o


def reserve_pair(model):
    # Keep the original §32.5 margin even though input counts are free.
    _, _, write, output = RATES[model]
    return 2*(2*16_000*write + (LIMIT+256)*output)


def count_request(body):
    """Only fields accepted by /v1/responses/input_tokens for the frozen trial."""
    keys = ("model", "input", "reasoning", "text")
    require(set(body) - {"service_tier"} == {*keys, "max_output_tokens", "store"}
            and body.get("service_tier", "default") == "default"
            and body["store"] is False and body["max_output_tokens"] == LIMIT,
            "unexpected generation parameters")
    return {k: body[k] for k in keys}


def standard_pair(corpus, drafts):
    """Reconstruct §33 HTTP bodies, preserving the original §32 JSONL manifest."""
    jobs = list(pair(corpus, drafts, SOL))
    blob = b"".join(encode(r)+b"\n" for r in jobs)
    require(digest(blob) == "d22aa7a871f17ce93ba82d5232a100a29b51a51acb4c24efc18f39aaf48feea7",
            "different comparison")
    for job in jobs:
        body = dict(job["body"], service_tier="default")
        yield count_request(body), body


def preflight(count, model, remaining):
    require(type(count) is int and 0 < count <= MAX_COUNT, "unexpected count")
    require(remaining >= reserve_pair(model)//2, "insufficient reservation")


def schema(node):
    """Translate the existing Gemini schema into a closed JSON Schema."""
    result = dict(node, type=node["type"].lower())
    if "properties" in node:
        result.update(additionalProperties=False,
                      properties={k: schema(v) for k, v in node["properties"].items()})
    if "items" in node:
        result["items"] = schema(node["items"])
    return result


def review(parts, model):
    require(model in RATES, "unexpected model")
    pdf, prompt = parts
    shape = {"type": "object", "additionalProperties": False, "required": ["checks"],
             "properties": {"checks": schema(SCHEMA_H)}}
    return {"model": model, "store": False, "max_output_tokens": LIMIT,
            "reasoning": {"effort": "medium"},
            "input": [{"role": "user", "content": [
                {"type": "input_file", "filename": "source.pdf", "detail": "high",
                 "file_data": "data:application/pdf;base64," + pdf["inlineData"]["data"]},
                {"type": "input_text", "text": prompt["text"]}]}],
            "text": {"format": {"type": "json_schema", "name": "review",
                                "strict": True, "schema": shape}}}


def pair(corpus, drafts, model=SOL):
    jobs = list(plan(corpus, drafts))
    require(manifest(jobs) == FROZEN, "different protocol")
    for revision, original in jobs[:2]:
        body = review(original["contents"][0]["parts"], model)
        key = digest(encode([revision, "/v1/responses", body]))
        yield {"custom_id": key[:48], "method": "POST", "url": "/v1/responses", "body": body}


def responses(expected, lines):
    """Correlate an offline Batch simulation. Fail the comparison on any gap."""
    ids = {r["custom_id"] for r in expected}
    require(len(ids) == len(expected) > 0 and len({r["body"]["model"] for r in expected}) == 1,
            "invalid input manifest")
    result = {}
    for line in lines:
        key = line["custom_id"]
        require(key in ids and key not in result and not line.get("error"), "unexpected result")
        r = line["response"]
        require(r["status_code"] == 200, "HTTP error")
        result[key] = r["body"]
    require(result.keys() == ids, "missing response")
    return [result[r["custom_id"]] for r in expected]


def checks(r, model):
    """Still requires hybrid.reconcile on a separately bound receipt and source."""
    require(r["status"] == "completed" and not r.get("error") and not r.get("incomplete_details")
            and r["model"] == model and r.get("id"), "incomplete or unexpected response")
    messages = [x for x in r["output"] if x["type"] != "reasoning"]
    require(len(messages) == 1 and messages[0]["type"] == "message"
            and messages[0]["status"] == "completed", "unexpected output")
    parts = messages[0]["content"]
    require(len(parts) == 1 and parts[0]["type"] == "output_text", "refusal or extra content")
    data = decode_review(parts[0]["text"])
    require(isinstance(data, dict) and set(data) == {"checks"} and isinstance(data["checks"], list)
            and len(data["checks"]) == len(QUESTIONS), "invalid report")
    for row in data["checks"]:
        require(isinstance(row, dict) and set(row) == set(SCHEMA_H["items"]["required"])
                and row["id"] in QUESTIONS and row["status"] in ("OK", "ERREUR", "OMISSION", "INCERTAIN")
                and isinstance(row["reason"], str) and row["reason"].strip()
                and isinstance(row["pages"], list) and row["pages"]
                and all(type(n) is int and 1 <= n <= 3 for n in row["pages"])
                and isinstance(row["facts"], list) and isinstance(row["excerpt"], str), "invalid row")
    require({row["id"] for row in data["checks"]} == set(QUESTIONS), "missing axis")
    return data["checks"]


if __name__ == "__main__":
    corpus, *dirs = map(Path, sys.argv[1:])
    drafts = dict(zip(("D20", "D21", "D22"), dirs, strict=True))
    for model in RATES:
        jobs = list(pair(corpus, drafts, model))
        blob = b"".join(encode(r)+b"\n" for r in jobs)
        print(model, digest(blob), len(blob), reserve_pair(model)/10**7)
