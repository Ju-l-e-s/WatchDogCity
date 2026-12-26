"""Known-answer controls for the two synthetic fiches, outside the request builder.

This intentionally narrow grammar checks changes in the benchmark itself.
It cannot grade arbitrary free text or authorize publication.
"""
import re
import unittest

from experiment import LONG, SHORT
from measure import normalize


def inspect_fiche(text):
    text = normalize(text).lower()
    if "terre sud" in text:
        if not re.search(r"conseil (attribue|accorde) 1 000 € à l'association", text):
            return "stage"
        if "versement est subordonné à la signature" not in text:
            return "condition"
        if "sans condition" in text or "déjà versé" in text:
            return "stage"
        if re.search(r"versement (en|le|avant|sous) ", text):
            return "unsupported deadline"
        return "secondary deadline unknown"
    if "abms" not in text:
        return "out of scope"
    conditions = {
        "cap": "prestation de la ville à l'abms plafonnée à 54 825,18 €",
        "request": "la ville sollicite 15 000 € de bordeaux métropole",
        "net": "si cette aide est accordée, son coût net prévisionnel serait de 39 825,18 €",
        "adjustment": "ajustement à la baisse",
        "amendment": "accord exprès préalable de la ville et un avenant",
        "operation": "règlement de la prestation en deux versements",
        "first payment": "50 % du montant global prévu par la convention en juin 2027 sur facture",
        "balance": "solde à l'issue de 2027 selon la participation définitive, avec bilan financier définitif et facture",
    }
    for role, clause in conditions.items():
        if text.count(clause) != 1:
            return role
    return "covered"


class TestFiches(unittest.TestCase):
    def test_short(self):
        for verb in ["attribue", "accorde"]:
            self.assertEqual(inspect_fiche(SHORT.replace("attribue", verb)),
                             "secondary deadline unknown")
        self.assertEqual(inspect_fiche(SHORT.replace("attribue", "a déjà versé")), "stage")
        self.assertEqual(inspect_fiche(SHORT+" Versement en juin."), "unsupported deadline")
        self.assertEqual(inspect_fiche(SHORT.replace("signature", "date")), "condition")

    def test_long(self):
        self.assertEqual(inspect_fiche(LONG), "covered")
        for before, after, role in [
            ("Règlement de la prestation", "Règlement de la subvention métropolitaine", "operation"),
            ("bilan financier définitif et ", "", "balance"),
            ("en juin 2027 sur facture", "", "first payment"),
            ("ajustement", "révision facultative", "adjustment"),
            ("Si cette aide est accordée,", "", "net"),
            ("sollicite", "reçoit", "request"),
            ("accord exprès préalable", "accord", "amendment"),
            ("plafonnée à", "majorée de", "cap"),
        ]:
            with self.subTest(role=role):
                self.assertEqual(inspect_fiche(LONG.replace(before, after)), role)
