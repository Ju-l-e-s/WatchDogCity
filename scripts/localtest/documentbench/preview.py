"""Generate disposable, unreviewed local previews using the real offline checks."""
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile

from recovery import recover, require

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[2]


def check_projection(candidate, payload):
    # Only the Worker-generated budget note may differ from the projection.
    expected = candidate.copy()
    money = next(f["money"] for f in expected["critical_facts"] if f["id"] == "award")
    euros = f"{money['cents']//100:,}".replace(",", " ")
    period = "".join(" " + money[k] for k in ("basis", "period") if k in money)
    expected["budget_note"] = f"Subvention : {euros} €{period} (voté)."
    # JSON comparison keeps booleans distinct from 0/1.
    require(json.dumps(payload, sort_keys=True) == json.dumps(expected, sort_keys=True),
            "unexpected Worker projection")


def preview(source, out):
    raw = source.read_bytes()
    packet = recover(raw)
    out.mkdir(mode=0o700, exist_ok=False)
    env = dict(os.environ, GOPROXY="off", AWS_EC2_METADATA_DISABLED="true", BENCH_PDF=str(source))
    for k in ("packet", "payload", "preview", "html"):
        env["BENCH_" + k.upper()] = str(out/k)
    (out/"packet").write_text(json.dumps(packet))
    with tempfile.TemporaryDirectory() as tmp:
        overlay = Path(tmp)/"overlay.json"
        for module in ("worker", "validator", "shared"):
            cwd = ROOT/"lambdas"/module
            overlay.write_text(json.dumps({"Replace": {
                str(cwd/"local_grant_test.go"): str(HERE/"testdata"/(module+"_test.go"))}}))
            subprocess.run(["go", "test", "-overlay", str(overlay), "-count=1", "-run", "^TestLocalGrantDraft$",
                            "."], cwd=cwd, env=env, check=True)
    payload = json.loads((out/"payload").read_bytes())
    check_projection(packet["candidate"], payload)
    subprocess.run(["node", str(HERE/"preview.cjs"), str(ROOT/"frontend/app.js")], env=env, check=True)


if __name__ == "__main__":
    os.umask(0o077)
    preview(Path(sys.argv[1]).resolve(), Path(sys.argv[2]).resolve())
