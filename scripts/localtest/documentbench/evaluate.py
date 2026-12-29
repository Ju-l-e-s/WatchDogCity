"""Offline-only checks for the supplied December grant corpus. No prompt inputs."""
from hashlib import sha256
import json
from pathlib import Path
import re
import sys

from recovery import Hold, recover, require
from measure import normalize


def assess(packet, ref):
    """Test the projected material propositions, not all prose or the entity's legal identity."""
    candidate = packet["candidate"]
    facts = {f["id"]: f for f in candidate["critical_facts"]}
    vote, pages = ref["vote"], ref["pages"]
    advance = "reference_2026_cents" in ref
    common = {"decision", "vote", "result", "award", "purpose", "authority", "account"}
    required = common | ({"non", "ratio", "reference"} if advance else {"signature"})
    require(set(facts) == required and len(required) == len(candidate["critical_facts"]), "missing or extra fact")
    decision = facts["decision"]
    year = 2027 if advance else ref["exercice"]
    party = ref["beneficiaire"]
    if party == "CCAS":
        party = "Centre communal d'action sociale"
    party = normalize(party).lower()
    value = ref["premier_versement_2027_cents" if advance else "montant_attribue_cents"]
    award = facts["award"]
    require(award["money"]["cents"] == value == 100*candidate["budget_impact"]
            and award["money"]["period"] == str(year) and award["status"] == "ADOPTE"
            and award["evidence"]["page"] == decision["evidence"]["page"] == pages["decision"], "award")
    for line in (decision["label"], candidate["summary"], candidate["analysis_data"]["decision"]):
        require(party in normalize(line).lower(), "beneficiary")
    for line in (candidate["summary"], candidate["analysis_data"]["decision"]):
        require(f"{value//100:,}".replace(",", " ") + " €" in line
                and not re.search(r"a versé|a payé|a reçu|en une seule fois|définitif", line), "stage")
    if advance:
        base = facts["reference"]
        require(base["money"]["cents"] == ref["reference_2026_cents"]
                and base["money"]["period"] == "2026" and base["audience"] == "SITE"
                and "premier versement" in decision["label"] and "quart" in facts["ratio"]["label"]
                and "annual_grant" in packet["unknown"], "prior grant")
        require(str(vote["non_participations"]) + " non-participations" in facts["non"]["label"]
                and facts["non"]["evidence"]["page"] == pages["vote"], "participation")
    else:
        trigger = facts["signature"]
        require("attribue" in decision["label"] and trigger["financial_fact_id"] == award["id"]
                and trigger["audience"] == "BRIEF" and "signature" in trigger["label"]
                and "payment_mode" in packet["unknown"], "prerequisite")
    require({"execution", "payment_deadline"} <= set(packet["unknown"]), "unknowns")
    account = ref["imputation"]
    require(f"chapitre {account['chapitre']}, article {account['article']}" in facts["account"]["label"]
            and facts["account"]["evidence"]["page"] == pages.get("imputation", 2)
            and facts["authority"]["status"] == "AUTORISE", "appropriation or authority")
    require(facts["vote"]["vote"] == {"for": vote["pour"], "against": None, "abstain": None}
            and facts["vote"]["evidence"]["page"] == pages["vote"]
            and str(vote["votants"]) + " votants" in facts["vote"]["label"]
            and "unanimité" in facts["result"]["label"], "vote")
    require(not any("expurg" in f["evidence"]["excerpt"].lower() for f in facts.values()), "redaction")


def evaluate(folder):
    manifest = json.loads((folder/"manifest.json").read_bytes())
    ref = json.loads((folder/"REFERENCE_FACTS.json").read_bytes())
    require(manifest == ref["sources"] and len(manifest) == 5
            and {r["id"] for r in manifest} == {"D01", "D19", "D20", "D21", "D22"}, "different corpora")
    for row in manifest:
        key = row["id"]
        drafts = []
        for root, name, digest in [(folder, row["expurge"], row["sha256_expurge"]),
                                    (folder.parent, row["source"], row["sha256_original"])]:
            require(Path(name).name == name and name.endswith(".pdf"), "invalid filename")
            raw = (root/name).read_bytes()
            require(sha256(raw).hexdigest() == digest, "revision mismatch")
            try:
                packet = recover(raw)
            except Hold:
                require(key in ("D01", "D19"), "unexpected hold")
                continue
            require(key in ("D20", "D21", "D22"), "unexpected draft")
            assess(packet, ref[key])
            drafts.append(packet["candidate"])
        require(not drafts or (len(drafts) == 2 and drafts[0] == drafts[1]), "different drafts")
        print(key, "hold" if not drafts else "paired draft", len(drafts[0]["critical_facts"]) if drafts else 0)


if __name__ == "__main__":
    evaluate(Path(sys.argv[1]))
