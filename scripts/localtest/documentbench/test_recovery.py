"""Synthetic documents only. No private inputs, renderer, or model required."""
from copy import deepcopy
import json
from pathlib import Path
import unittest

from recovery import Hold, check_deadline, inventory, project
from test_relations import Table


class Text(Table):
    def __init__(self, value):
        super().__init__({value: []})

    def count_rects(self, start, count):
        self.boxes = [(1, 1, 50, 5)]
        return 1


def pages():
    return [
        Text("SÉANCE DU 4 mai 2031 ___ DÉLIBÉRATION N°2031_017 OBJET : ATTRIBUTION D'UNE SUBVENTION "
             "EXCEPTIONNELLE À L'ASSOCIATION ALPHA L'an fictif 1"),
        Text("Madame Exemple expose : Vie du quartier. L'association Alpha a célébré ses dix années d'existence le 1 mai 2031 par l'organisation "
             "d'une fête à l'échelle du quartier. La Ville de Bègles souhaite apporter son soutien à "
             "l'association par l'attribution d'une subvention exceptionnelle permettant à l'association "
             "de soutenir les frais engagés pour l'organisation de ce temps fort. Ceci étant exposé, il vous "
             "est demandé, Mesdames, Messieurs, de bien vouloir, si tel est votre avis, adopter les termes "
             "de la délibération suivante : Le Conseil municipal, ENTENDU le rapport de présentation VU "
             "le premier alinéa de l'article L.2311-7 du Code général des collectivités territoriales "
             "VU la loi N° 92.125 du 6 février 1992 relative à l'administration territoriale "
             "CONSIDÉRANT que le versement de cette subvention sera subordonné à la signature d'une "
             "convention consultable au sein des services municipaux de la Ville DÉCIDE "
             "Article 1 : D'attribuer une subvention exceptionnelle de 2 345 € à l'association Alpha. "
             "Article 2 : D'autoriser Monsieur le Maire, ou son représentant, à signer tout acte afférent. "
             "Article 3 : D'imputer cette subvention sur le budget principal de l'exercice 2031 de la Ville, "
             "chapitre 65, article 65432. 2"),
        Table({"VOTANTS : 21 VOIX": [(5, 85, 80, 90)],
               "Pour 21": [(5, 70, 30, 75), (70, 70, 80, 75)],
               "ADOPTÉE À L'UNANIMITÉ": [(5, 20, 95, 25)],
               "Fait et délibéré le 4 mai 2031 3": []})]


class Grant(unittest.TestCase):
    def setUp(self):
        # The compound passage spans the header and the first table row.
        self.pages = pages()
        self.pages[2].rows["VOTANTS : 21 VOIX Pour 21"] = [(5, 70, 80, 90)]

    def test_from_source(self):
        result = project(inventory(self.pages))
        self.assertIn("2 345 € à l’association Alpha", result["summary"])
        self.assertIn("signature", result["analysis_data"]["decision"])
        facts = {f["id"]: f for f in result["critical_facts"]}
        self.assertIsNone(facts["vote"]["vote"]["against"])
        self.assertEqual(facts["award"]["money"]["cents"], 234500)
        self.assertEqual(facts["signature"]["financial_fact_id"], "award")
        self.assertIn("65432", facts["account"]["label"])
        self.assertNotIn("non", facts)
        self.assertEqual(facts["result"]["evidence"]["page"], 3)

    def test_unknown_scope(self):
        for old, new in [
            ("Article 2", "Le paiement intervient en juin. Article 2"),
            ("DÉCIDE", "Selon les conditions fixées en annexe. DÉCIDE"),
            ("DÉCIDE", "Le dossier doit être fourni sous trois mois. DÉCIDE"),
            ("D'attribuer", "De verser"), ("2 345 €", "2 345,99 €"),
            ("Vie du quartier.", "Un accord écrit est obligatoire."),
            ("signature", "lecture"), ("Alpha.", "Bêta."),
            ("Article 2", "Article 2 : D'attribuer une seconde aide de 2 345 €. Article 3"),
            ("L'association Alpha", "Solde sous trente jours. L'association Alpha")]:
            with self.subTest(new=new), self.assertRaises(Hold):
                changed = deepcopy(self.pages)
                changed[1].value = changed[1].value.replace(old, new)
                inventory(changed)
        for incomplete in [self.pages[:2], self.pages+[Text("")], [self.pages[0], Text(""), self.pages[2]]]:
            with self.assertRaises(Hold):
                inventory(incomplete)

    def test_deadline(self):
        fixture = Path(__file__).resolve().parents[3]/"lambdas/worker/corpus/fixtures/funding-review/D23-complet.json"
        facts = json.loads(fixture.read_bytes())["critical_facts"]
        texts = [Text(" ".join(f["evidence"]["excerpt"] for f in facts if f["evidence"]["page"] == i))
                 for i in range(1, 7)]
        check_deadline(texts, facts)
        for patch in [None, {"financial_fact_id": "fact_depenses_payees"}, {"label": "En une seule fois"},
                      {"audience": "EXTRACTION"}, {"status": "PAYE"}]:
            with self.subTest(patch=patch), self.assertRaises(Hold):
                changed = deepcopy(facts)
                target = next(f for f in changed if f["id"] == "delai")
                if patch:
                    target.update(patch)
                else:
                    changed.remove(target)
                check_deadline(texts, changed)


class FirstPayment(unittest.TestCase):
    def make_pages(self, split):
        cover = Text("SÉANCE DU 4 mai 2031 ___ DÉLIBÉRATION N°2031_017 OBJET : 1ER VERSEMENT DE LA SUBVENTION AU "
                     "CENTRE FICTIF, ÉTABLISSEMENT PUBLIC DE LA VILLE DE BÈGLES, AU TITRE DE L'ANNÉE 2032 L'an fictif")
        body = ("Afin de permettre à l'établissement public du Centre fictif, de pouvoir continuer à fonctionner "
                "avant l'adoption du Budget Primitif 2032, il vous est proposé de voter un 1er versement qui "
                "correspond à un quart du montant de la subvention qui lui a été allouée par délibération au "
                "moment du vote du Budget Primitif de l'année 2031. Ceci étant exposé, si tel est votre avis, "
                "CONSIDÉRANT le montant de 800 € attribué au Centre fictif lors du Budget Primitif et supplémentaire "
                "2031 DÉCIDE Article 1 : D'accorder au Centre fictif, établissement public de la Ville de Bègles, "
                "un 1er versement à valoir sur la subvention 2032, de 200 €.")
        tail = ("Article 2 : D'autoriser Monsieur le Maire, ou son représentant, à signer tout acte afférent. "
                "Article 3 : De prévoir et prélever ces crédits sur le chapitre 65, article 65432 du budget "
                "principal 2032 de la Ville.")
        vote = Table({"VOTANTS : 21 VOIX": [(5, 85, 80, 90)],
                      "Pour 21": [(5, 70, 30, 75), (70, 70, 80, 75)],
                      "Ne participent pas au vote 3": [(5, 50, 45, 55), (72, 50, 78, 55)],
                      "ADOPTÉE À L'UNANIMITÉ": [(5, 20, 95, 25)],
                      "Fait et délibéré le 4 mai 2031 3": []})
        vote.rows["VOTANTS : 21 VOIX Pour 21"] = [(5, 70, 80, 90)]
        if split:
            vote.value = tail + " " + vote.value
            for sentence in tail.split(". "):
                vote.rows[sentence.rstrip(".")+"."] = [(5, 92, 80, 99)]
        else:
            body += " " + tail
        return [cover, Text(body + " 2"), vote]

    def test_move_articles(self):
        for split in (True, False):
            draft = project(inventory(self.make_pages(split)))
            facts = {f["id"]: f for f in draft["critical_facts"]}
            self.assertEqual(facts["account"]["evidence"]["page"], 3 if split else 2)
            self.assertEqual(draft["budget_impact"], 200)
            self.assertEqual(facts["reference"]["money"]["cents"], 80000)
            self.assertIn("3 non-participations", facts["non"]["label"])
            self.assertIsNone(draft["vote"]["abstention"])
            self.assertNotIn("signature", facts)

    def test_refuse_mutations(self):
        for before, after in [("2032 de la Ville", "2033 de la Ville"), ("800 €", "900 €"),
                              ("Ceci étant exposé", "Ceci étant exposé sous réserve d’une convention"),
                              ("Article 2", "Versement unique. Article 2"),
                              ("au Centre fictif lors", "au Centre voisin lors")]:
            with self.subTest(after=after), self.assertRaises(Hold):
                inputs = self.make_pages(False)
                inputs[1].value = inputs[1].value.replace(before, after)
                inventory(inputs)
