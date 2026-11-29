"""Offline regression tests of the exact source bytes supplied to arm B."""
from decimal import Decimal
import json
import re
import unittest

import pymupdf

from render import PDF_DIR, TEXT_DIR, corpus_docs, locate_passage, match_form, snapshot


class RenderTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.rendered = snapshot()
        cls.reference, cls.docs = corpus_docs()

    def pages(self, prefix):
        name = next(d["id"] for d in self.docs if d["id"].startswith(prefix))
        text = self.rendered[name + ".txt"].decode("utf-8")
        return dict((int(n), body) for n, body in re.findall(
            r"^=== Page physique (\d+) ===\n(.*?)(?=^=== Page physique|\Z)", text, re.M | re.S
        ))

    def test_rerender_equals_frozen_bytes_and_retains_all_physical_pages(self):
        manifest = json.loads(self.rendered["manifest.json"])
        self.assertEqual(self.reference, manifest["reference_sha256"])
        for name, data in self.rendered.items():
            self.assertEqual(data, (TEXT_DIR / name).read_bytes(), name)
        for doc in self.docs:
            self.assertEqual(list(self.pages(doc["id"])), list(range(1, doc["pages"] + 1)), doc["id"])

    def test_source_clues_for_all_20_critical_groups_and_two_supplemental_annotations(self):
        # These are documentary checks on the text input, not expected/model
        # outputs. Negative conclusions (conditional payments, no spend total)
        # still require a reading of the corresponding pages.
        anchors = {
            "D07-recrutement": [(3, "Article 1 : De recruter 7 agents vacataires du 21 janvier 2027 au 27 février 2027")],
            "D07-hmsa": [(3, "Habitations mobiles et personnes sans abri (HMSA) le 21 et 22 janvier 2027")],
            "D07-bareme": [(3, a) for a in ("Feuille de logement : 2,07 € / feuille", "Enquête famille : 2,00€ / par enquête",
                                            "Bulletin individuel : 3,11 € / bulletin", "Formations/Repérage : 75 €",
                                            "Forfait déplacement : 35 € pour toute la période de recensement")],
            "D07-budget": [(2, "difficile de quantifier à l’avance et qui sera rémunéré après service fait"),
                           (3, "prélever les crédits correspondants sur le chapitre 012")],
            "D07-vote": [(3, "L02 | Pour | 38"), (3, "ADOPTÉE À L’UNANIMITÉ")],
            "D09-decision": [(4, "D’adopter la décision modificative N°1 de l’exercice 2026 chapitre par chapitre, en fonctionnement et en investissement"),
                             (5, "Fait et délibéré le 16 novembre 2026")],
            "D09-investissement": [(3, f"Total {nature} d'investissement | [fusion] | [fusion] | -1 102 550,42")
                                    for nature in ("Dépenses", "Recettes")],
            "D09-fonctionnement": [(4, f"Total {nature} de fonctionnement | [fusion] | [fusion] | 233 364,06")
                                    for nature in ("Dépenses", "Recettes")],
            "D09-vote": [(5, "VOTANTS : 39"), (5, "Pour | 30"), (5, "Contre | 9")],
            "D10-decision": [(3, "l’actualisation et la révision des autorisations de programme et des crédits de paiement")],
            "D10-vote": [(3, "VOTANTS : 39"), (3, "Pour | 30"), (3, "Abstentions | 9")],
            "D10-ap-prevert": [(3, "du groupe scolaire Prévert de moins 500 000 Euros")],
            "D10-cp-prevert": [(4, "7,179,457.12 | - 200,000 € | 6,479,457.12 €")],
            "D10-cp-complexe": [(4, "4,635,000.00 | - 1,000,000 € | 3,635,000.00 €")],
            "D10-cp-total": [(4, "13,917,705.20 € | - 1,200,000 € | 12,217,705.20 €")],
            "D10-cp-prevert-columns": [(4, "CP ouvert 2026 (BP + BS) | Réajustement Répartition des CP 2026_DM1 | CP ouvert 2026 (BP + BS+ DM1)"),
                                       (4, "Groupe scolaire Prevert")],
            "D23-decision": [(2, "D’approuver les termes de la convention de financement"),
                             (2, "ou son représentant, à signer tous documents"),
                             (3, "Fait et délibéré le 28 septembre 2026"),
                             (6, "La subvention sera créditée au compte de la commune")],
            "D23-stade": [(1, "plantations 2024-2025"),
                          (2, "travaux réalisés au Parc des Sœurs de la Charité"),
                          (2, "cour de l’école maternelle La Ferrade")],
            "D23-plafond": [(5, "23 792 € (pour un montant de dépenses éligibles de 47 582,18 € HT)"),
                             (5, "dans l’hypothèse où les dépenses réelles s’avèreraient être inférieures"),
                             (5, "de la règle de proportionnalité")],
            "D23-conditions": [(6, "en une seule fois après obtention des justificatifs"),
                               (6, "la présente convention signée"), (6, "Article 5 - JUSTIFICATIFS"),
                               (6, "dans les six mois suivant la fin de la réalisation de l’investissement"),
                               (6, "du projet s’il se réalise sur une seule année ou de la phase réalisée")],
            "D23-vote": [(3, "Pour | 39"), (3, "ADOPTÉE À L’UNANIMITÉ")],
            "D23-arbres": [(5, "Un total de 495 arbres")],
        }
        ids = {entry["id"] for d in self.docs for key in ("critical_facts", "source_discrepancies", "secondary_facts")
               for entry in d.get(key, [])}
        self.assertEqual(len(ids), 22)
        self.assertEqual(set(anchors), ids)
        for key, items in anchors.items():
            pages = self.pages(key[:3])
            for page_number, clue in items:
                with self.subTest(group=key, page=page_number):
                    self.assertIn(match_form(clue), match_form(pages[page_number]))

    def test_financial_associations_and_known_layout_limits(self):
        page = self.pages("D10")[4]

        def row(n):
            line = next(l for l in page.splitlines() if l.startswith(f"L{n:02d} |"))
            return [part.strip() for part in line.split("|")[1:]]

        header, prevert, sport, total = (row(n) for n in (1, 6, 9, 15))
        self.assertIn("Réajustement", header[8])
        self.assertEqual(prevert[5], "- 500,000 €")
        self.assertEqual(prevert[7:10], ["7,179,457.12", "- 200,000 €", "6,479,457.12 €"])
        self.assertEqual(sport[8], "- 1,000,000 €")
        self.assertEqual(total[0], "TOTAL")
        self.assertEqual(total[8], "- 1,200,000 €")
        before, printed, after = (Decimal(re.sub(r"[^\d.\-]", "", amount)) for amount in prevert[7:10])
        self.assertEqual(after - before, Decimal(-700_000))
        self.assertNotEqual(after - before, printed)
        self.assertIn("association à vérifier : L9 C14, L13 C15", page)
        self.assertIn("Certains libellés de cellules sont mal découpés", self.pages("D09")[3])
        d23 = self.pages("D23")
        self.assertIn("Caractères atypiques", d23[5])
        self.assertEqual([n for n, body in d23.items() if "image non transcrite" in body], [10, 11, 12, 13, 15, 16, 17])

    def test_evidence_locator_checks_the_original_page_without_judging_a_claim(self):
        d23 = PDF_DIR / "D23-2026_113.pdf"
        with pymupdf.open(d23) as doc:
            line = "en une seule fois après obtention des justificatifs"
            self.assertEqual(locate_passage(doc, 6, line), "localise_sur_page")
            self.assertEqual(locate_passage(doc, 5, line), "localise_sur_autre_page")
            self.assertEqual(locate_passage(doc, 6, "preuve fictive de crédit bancaire"), "a_verifier_visuellement")
            self.assertEqual(locate_passage(doc, 18, line), "page_invalide")
        with pymupdf.open(PDF_DIR / "D10-2026_128.pdf") as doc:
            self.assertEqual(locate_passage(doc, 4, "- 1,200,000 €"), "localise_sur_page")


if __name__ == "__main__":
    unittest.main()
