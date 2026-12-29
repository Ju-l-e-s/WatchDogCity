"""Offline v3 request comparison. No credentials, network or approval path."""
import argparse
import base64
import json
import os
from pathlib import Path
import subprocess
import tempfile

from compare import LIMIT, SOL, count_request, review
from experiment import MODEL, digest, encode
from recovery import require


def strict(node, optional=False):
    """Translate just the Worker schema subset. Fail on any new constraint."""
    require(not set(node).difference(("properties", "required", "items", "enum", "format", "type"))
            and node.get("format", "enum") == "enum", "unsupported schema")
    kind = node["type"].lower()
    result = {"type": [kind, "null"] if optional else kind}
    if "enum" in node:
        result["enum"] = node["enum"] + ([None] if optional else [])
    if kind == "array":
        result["items"] = strict(node["items"])
    if kind == "object":
        fields = node["properties"]
        required = node.get("required", [])
        require(set(required) <= fields.keys(), "unknown required field")
        result.update(additionalProperties=False, required=sorted(fields),
                      properties={k: strict(v, k not in required) for k, v in fields.items()})
    return result


def bodies(raw, request):
    require(digest(raw) == request["sha256"], "PDF changed")
    parts = [{"inlineData": {"mimeType": "application/pdf", "data": base64.b64encode(raw).decode()}},
             {"text": request["prompt"]}]
    gemini = {"contents": [{"role": "user", "parts": parts}],
              "generationConfig": {"responseSchema": request["schema"], "responseMimeType": "application/json",
                                   "maxOutputTokens": LIMIT, "thinkingConfig": {"thinkingLevel": "MEDIUM"}}}
    sol = dict(review(parts, SOL), service_tier="default")
    sol["text"]["format"]["schema"] = strict(request["schema"])
    if "sol_count" in request:
        require(request["sol_count"] == count_request(sol), "Worker Sol payload differs from bench")
    else:
        count_request(sol)
    return {MODEL: gemini, SOL: sol}


def prepare(pdf, draft, *, pdfium=False, preindex=False):
    require(not preindex or pdfium, "preindex requires PDFium")
    here = Path(__file__).resolve().parent
    worker = here.parents[2]/"lambdas"/"worker"
    with tempfile.TemporaryDirectory() as tmp:
        overlay, request = Path(tmp)/"overlay", Path(tmp)/"request"
        overlay.write_text(json.dumps({"Replace": {
            str(worker/"native_test.go"): str(here/"testdata"/"native_test.go")}}))
        env = dict(os.environ, GOPROXY="off", AWS_EC2_METADATA_DISABLED="true",
                   BENCH_PREINDEX=str(int(preindex)), BENCH_PDF=str(pdf.resolve()), BENCH_DRAFT=str(draft.resolve()), BENCH_REQUEST=str(request))
        subprocess.run(["go", "test", *(["-tags", "pdfium"] if pdfium else []), "-overlay", str(overlay), "-count=1", "-run", "^TestLocalDocumentRequest$", "."],
                       cwd=worker, env=env, check=True, stdout=subprocess.DEVNULL)
        return bodies(pdf.read_bytes(), json.loads(request.read_bytes()))


if __name__ == "__main__":
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--pdfium", action="store_true")
    parser.add_argument("--preindex", action="store_true", help="Run the extraction preflight before preparing a new candidate")
    parser.add_argument("pdf", type=Path)
    parser.add_argument("draft", type=Path)
    for model, body in prepare(**vars(parser.parse_args())).items():
        print(model, digest(encode([model, body])))
