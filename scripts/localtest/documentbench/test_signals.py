import unittest

from signals import index, schedule, uncovered
from test_recovery import Text


class Signals(unittest.TestCase):
    def test_outcome_is_independent_of_proposal(self):
        record = index([Text("DÉCIDE Article 1 : D'attribuer 700 €. VOTANTS REJETÉE")])
        self.assertEqual(record["actions"], [(1, "grant")])
        self.assertEqual(record["outcomes"], [(1, "REJETÉE")])
        self.assertFalse(record["votes"])

    def test_repeated_values(self):
        text = ("Article 1 : Subvention pour l'exercice 2032 de 800 €. "
                "Article 2 : Mars 2032 - 50 % : 400 € Juin 2032 - solde : 400 €")
        self.assertEqual(schedule(Text(text))["issues"], [])
        for change, expected in [("Juin 2031", ["order", "outside_year"]),
                                 ("Juin 2033", ["outside_year"])]:
            self.assertEqual(schedule(Text(text.replace("Juin 2032", change)))["issues"], expected)
        self.assertEqual(schedule(Text(text.replace("50 %", "40 %")))["issues"], ["percentage"])
        self.assertEqual(schedule(Text(text.replace("400 €", "410 €", 1)))["issues"], ["percentage", "sum"])
        self.assertIsNone(schedule(Text(text.replace("Juin 2032", ""))))

    def test_unmatched_context(self):
        text = "Phrase libre. Attribution de 400 €. Clause libre. VOTANTS"
        fact = {"evidence": {"page": 2, "excerpt": "Attribution de 400 €."}}
        gaps = uncovered([Text("Objet"), Text(text)], [fact, fact])
        self.assertEqual([text[g["start"]:g["end"]].strip() for g in gaps],
                         ["Phrase libre.", "Clause libre."])

    def test_ceiling(self):
        from signals import ceiling_alerts
        source = "Aide de 120 euros maximum, revenu inférieur à 9 000 €."
        fields = {"fixed": "Aide de 120 €.", "limit": "Jusqu’à 120 euros.",
                  "other": "Le plafond de ressources est de 9 000 €. Aide de 120 euros.",
                  "also_limit": "Une aide plafonnée à 120 €."}
        self.assertEqual(ceiling_alerts(source, fields), [("fixed", 12000), ("other", 12000)])
