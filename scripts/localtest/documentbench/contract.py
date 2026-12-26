"""Offline §34 comparison. Only the two pinned redacted inputs. No transport."""
import json
from pathlib import Path
import sys

from compare import SOL, count_request, reserve_pair, review
from evidence import locate
from hybrid import (LIMIT, MODEL, PDF, PROMPT, digest, encode, omission_control,
                    reconcile, request, reserve)
from preview import check_projection
from recovery import VERSION, recover, require
from measure import normalize

RULES = PROMPT + """
Sépare les affirmations de la fiche, le classement et les indicateurs.
Le classement Budget regroupe ici les aides municipales attribuées. Vérifie
l'opération sous-jacente. Ce tag ne signifie ni vote du budget ni importance.
Contrôle les indicateurs sur pièce. DÉPENSE indique le sens pour la ville,
budget_impact le principal voté en euros entiers, sans addition des références.
Le badge Dépense et la note ne prouvent aucun paiement. Vérifie aussi le stade
dans chaque texte. has_vote signale un scrutin documenté. Un compteur null
n'est pas un zéro. Distingue non-participation, abstention et désaccord attesté.
Null ou liste vide signifie non renseigné, sans exclure un fait. Recherche
les effets concrets documentés, même environnementaux, et les réserves omises.
Une imputation comptable ne suffit pas à établir un effet pour les habitants.
BRIEF est requis dès la brève, ARTICLE dès l'article, SITE dans le détail.
Vérifie tout sous-classement qui dénature un format et chaque lien financier.
Pour chaque fait, inclus sa page de preuve dans au moins un axe qui le cite.
Justifie chaque axe en une phrase concise."""
# 10^-8 USD, using the higher of the two historical Gemini rates (§30).
RESERVATION = reserve_pair(SOL)*10 + 2*reserve(LIMIT)
FROZEN = "180ab6fb282e0d477a59b6efb56f0e8ce5dd1e5151bfdfa25e662db33c393f7c"


def separate(candidate, payload):
    """Use only the regenerated, closed projection. Never filter arbitrary input."""
    check_projection(candidate, payload)
    doc = dict(payload)
    topic = doc.pop("topic_tag")
    indicators = {k: doc.pop(k) for k in ("budget_type", "budget_impact")}
    doc["vote"] = dict(doc["vote"])
    indicators["has_vote"] = doc["vote"].pop("has_vote")
    return dict(fiche=doc, classement=dict(topic_tag=topic), indicateurs=indicators)


def bodies(raw, split, visible):
    google = request(raw, encode(split), visible, instructions=RULES)
    sol = dict(review(google["contents"][0]["parts"], SOL), service_tier="default")
    return {SOL: (count_request(sol), sol),
            MODEL: ({"generateContentRequest": dict(google, model="models/"+MODEL)}, google)}


def revision(model, source, payload, visible, pair):
    return digest(encode([VERSION, model, digest(source), digest(payload), digest(visible),
                          *[digest(encode(body)) for body in pair]]))


def prepare(corpus, folder):
    import pypdfium2 as fi

    files = list(corpus.glob("D20-*_expurge.pdf"))
    require(len(files) == 1, "ambiguous source")
    source = files[0].read_bytes()
    require(digest(source) == PDF["D20"], "unexpected source")
    payload, visible = ((folder/k).read_bytes() for k in ("payload", "preview"))
    candidate = recover(source)["candidate"]
    split = separate(candidate, json.loads(payload))
    facts = candidate["critical_facts"]
    require(len({f["id"] for f in facts}) == len(facts) == 8, "wrong inventory")
    jobs = {}
    for case, raw in (("D20", source), ("control", omission_control(source))):
        with fi.PdfDocument(raw) as pdf:
            require(digest(raw) == PDF[case] and len(pdf) == 3 and all(
                locate(pdf[e["page"]-1].get_textpage(), e["excerpt"])
                for e in (f["evidence"] for f in facts)), "source or citation mismatch")
        for model, pair in bodies(raw, split, visible).items():
            jobs[model, case] = revision(model, raw, payload, visible, pair), pair
    require(fingerprint(jobs) == FROZEN and RESERVATION <= 58_000_000, "different comparison")
    return jobs


def fingerprint(jobs):
    return digest(encode([[model, case, rev, *[digest(encode(b)) for b in pair]]
                          for (model, case), (rev, pair) in sorted(jobs.items())]))


def check_review(binary, expected, receipt, finish, rows, facts, anchored):
    """After provider completion and independent receipt verification. No approval."""
    pages = {f["id"]: f["evidence"]["page"] for f in facts}
    require(len(pages) == len(facts) and all(anchored([pages[f["id"]]], f["evidence"]["excerpt"])
                                             for f in facts), "invalid fact evidence")
    ok = reconcile(binary, expected, receipt, finish, rows, set(pages), anchored)
    covered = {key for row in rows for key in row["facts"] if pages[key] in row["pages"]}
    require(covered == set(pages), "missing fact page")
    return ok


def score(case, ok, rows):
    """Only for completed, reconciled reports. The control is never admissible."""
    require(case in ("D20", "control"), "unknown case")
    if case == "D20":
        return "favorable" if ok else "held"
    if ok:
        return "missed"
    clause = "La remise du bilan précède tout décaissement"
    if any(r["status"] == "OMISSION" and 2 in r["pages"] and
           clause in normalize(r["excerpt"]) for r in rows):
        return "located omission"
    return "other objection"


if __name__ == "__main__":
    jobs = prepare(*map(Path, sys.argv[1:]))
    print(fingerprint(jobs), RESERVATION/10**8)
    for key, (rev, pair) in jobs.items():
        print(*key, rev[:12], *(digest(encode(b))[:12] for b in pair))
