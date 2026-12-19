"""Plan local pour D23. Lecture seule, aucune écriture ni fabrication de preuve."""
import argparse
from hashlib import sha256
import json
from pathlib import Path

DOCUMENT = "D23-2026_153.pdf"
SOURCE = "47b6e08e56b493e0aa5d6eec92a154792247199ea5d09decc3891c88d68a61bd"
PUBLIC_ROW = "6daf606457354ca4395538647c3befe2c8b88a158f47f59706911a38122749b1"
# Projection Publisher contrôlée hors ligne. URL et empreinte du PDF sont vérifiées séparément.
CORRECTED_CONTENT = "9d2e70961d44bfadf62d377db9081856b3c9b97e040b32a0cb513ee7d9883942"
COUNCIL = "https://www.mairie-begles.fr/d%C3%A9lib%C3%A9rations/deliberations-du-conseil-municipal-du-14-decembre-2026/"


def corrected_candidate():
    """Transcription contrôlée des pages 2 et 3, sans estampille de revue."""
    decision = (
        "Avant le vote du budget primitif 2027, le conseil autorise par anticipation "
        "des dépenses d’investissement dans deux limites distinctes."
    )
    vote = "Le conseil a adopté la délibération par 30 voix pour et 9 contre."
    first = (
        "Hors autorisations de programme, le plafond est de 2 401 164 €, dans la limite "
        "du quart des crédits ouverts en 2026 hors reports et remboursement de la dette."
    )
    second = (
        "Sur autorisations de programme, le plafond du chapitre 23 est de 4 188 833 €, "
        "dans la limite du tiers des crédits ouverts en 2026 hors reports."
    )
    prefix = "D’autoriser l’anticipation des dépenses d’investissement "
    article1 = (
        prefix + "hors autorisations de programmes du Budget Primitif 2027 dans la limite du quart "
        "des crédits, hors reports et remboursement de la dette, ouverts sur l’exercice 2026 "
        "soit un montant de 2 401 164 €"
    )
    article2 = (
        prefix + "sur autorisations de programmes du Budget Primitif 2027 dans la limite du tiers "
        "des crédits, hors reports, ouverts sur l’exercice 2026 soit un montant de 4 188 833 €"
    )

    def ceiling(identifier, label, category, cents, excerpt, cell):
        return {
            "id": identifier, "kind": "FINANCE", "label": label, "status": "AUTORISE",
            "audience": "BRIEF", "evidence": {"page": 3, "excerpt": excerpt, "cell": cell},
            "money": {"role": "PLAFOND", "category": category, "period": "2027", "cents": cents},
        }

    return {
        "title": "Deux plafonds de dépenses d’investissement avant le vote du budget 2027",
        "summary": " ".join((decision, first, second)),
        "topic_tag": "Budget", "is_substantial": True, "acronyms": {},
        "analysis_data": {
            "contexte": "La Ville prévoit de recourir à cette possibilité en attendant le vote du budget primitif 2027.",
            "decision": " ".join((decision, first, second)),
            "impacts": "Hors autorisations de programme, le maire peut engager, liquider et mandater les dépenses. Sur autorisations de programme, il peut les liquider et les mandater.",
            "points_debattus": None,
        },
        "budget_impact": 0, "budget_type": "AUCUN", "budget_note": "",
        "budget_breakdown": [], "budget_changes": [], "climate_impact": "neutre",
        "key_points": [first, second, vote],
        "vote": {"has_vote": True, "pour": 30, "contre": 9, "abstention": 0},
        "disagreements": "Neuf élus ont voté contre la délibération.",
        "critical_facts": [
            {"id": "decision", "kind": "DECISION", "label": decision, "status": "AUTORISE",
             "audience": "BRIEF", "evidence": {"page": 3, "excerpt": article1}},
            ceiling("hors_ap", "Hors autorisations de programme, quart des crédits 2026 hors reports et remboursement de la dette",
                    "INVESTISSEMENT", 240116400, article1, "Article 1, total des crédits autorisés"),
            ceiling("sur_ap", "Sur autorisations de programme, chapitre 23, tiers des crédits 2026 hors reports",
                    "AP", 418883300, article2, "Article 2, chapitre 23, crédits autorisés"),
            {"id": "vote", "kind": "VOTE", "label": "Vote du conseil", "status": "ADOPTE",
             "audience": "BRIEF", "vote": {"for": 30, "against": 9, "abstain": 0},
             "evidence": {"page": 3, "excerpt": "VOTANTS : 39 VOIX Pour 30 Contre 9"}},
        ],
    }


def fingerprint(value):
    encoded = json.dumps(value, ensure_ascii=False, sort_keys=True, separators=(",", ":"))
    return sha256(encoded.encode()).hexdigest()


def council_rows(data):
    councils = [c for c in data["councils"] if c.get("id") == COUNCIL]
    if len(councils) != 1 or councils[0]["date"] != "2026-12-14":
        raise ValueError("Séance absente, ambiguë ou modifiée")
    council = councils[0]
    rows = {d["id"]: d for d in council["deliberations"]}
    if (len(rows) != len(council["deliberations"]) or len(rows) != 22 or
            council["available_pdfs"] != 22 or council["expected_pdfs"] != 27 or council["partial"] is not True):
        raise ValueError("Périmètre de la séance modifié, réexaminer la correction")
    if rows.get(DOCUMENT, {}).get("source_pdf_sha256") != SOURCE:
        raise ValueError("Fiche absente, ambiguë ou source différente")
    return rows


def preview(data, pdf=None, after=None):
    rows = council_rows(data)
    if fingerprint(rows[DOCUMENT]) != PUBLIC_ROW:
        raise ValueError("Fiche publique modifiée, réexaminer la correction")
    if pdf is not None and sha256(pdf.read_bytes()).hexdigest() != SOURCE:
        raise ValueError("Le PDF ne correspond plus à la référence")
    if after is not None:
        if pdf is None:
            raise ValueError("L'original est nécessaire au contrôle après correction")
        updated = council_rows(after)
        old, new = rows.pop(DOCUMENT), updated.pop(DOCUMENT)
        if fingerprint(rows) != fingerprint(updated):
            raise ValueError("Les autres fiches de la séance ont changé")
        content = {k: v for k, v in new.items() if k not in ("pdf_url", "source_pdf_sha256")}
        if new["pdf_url"] != old["pdf_url"] or fingerprint(content) != CORRECTED_CONTENT:
            raise ValueError("La fiche publiée diffère de la projection attendue")
        return {"document": DOCUMENT, "projection_conforme": True, "autres_fiches_inchangees": len(rows)}
    candidate = corrected_candidate()
    return {
        "document": DOCUMENT,
        "pdf_sha256": SOURCE,
        "octets_pdf_controles": pdf is not None,
        "statut": "PROPOSITION HORS LIGNE — nouvelle revue Worker et approbation Validator requises",
        "projection_cible": {
            "budget_changes": [], "budget_impact": 0, "budget_type": "AUCUN", "budget_note": "",
            "analysis_data.decision": candidate["analysis_data"]["decision"],
        },
        "candidat": candidate if pdf is not None else None,
        "consigne": "Ne remplacer la fiche qu’après contrôle de version et autorisation. Préserver les compteurs.",
    }


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--fixture", type=Path, required=True, help="Instantané public data.json local")
    parser.add_argument("--pdf", type=Path, help="Original local pour contrôler les octets")
    parser.add_argument("--after", type=Path, help="Second data.json local à comparer à la projection prévue")
    args = parser.parse_args()
    try:
        after = json.loads(args.after.read_text(encoding="utf-8")) if args.after else None
        if args.after and not isinstance(after, dict):
            raise ValueError("Second instantané invalide")
        plan = preview(json.loads(args.fixture.read_text(encoding="utf-8")), args.pdf, after)
    except (ValueError, KeyError, OSError) as exc:
        parser.error(str(exc))
    print(json.dumps(plan, ensure_ascii=False, indent=2))
