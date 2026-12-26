import unittest

from relations import first_instalment, price_row, vote
from test_evidence import Page


class Table(Page):
    def __init__(self, rows):
        super().__init__(" ".join(rows))
        self.rows = rows

    def get_text_bounded(self):
        return self.value

    def count_rects(self, start, count):
        self.boxes = self.rows.get(self.value[start:start+count], [])
        return len(self.boxes)

    def get_rect(self, i):
        return self.boxes[i]


class Relations(unittest.TestCase):
    def test_vote(self):
        rows = {"VOTANTS : 31 VOIX": [(5, 85, 80, 90)],
                "Pour 31": [(5, 70, 30, 75), (70, 70, 80, 75)],
                "Ne participent pas au vote 8": [(5, 55, 55, 60), (5, 45, 28, 50), (72, 55, 78, 60)],
                "ADOPTÉE À L'UNANIMITÉ": [(5, 20, 95, 25)]}
        self.assertEqual(vote(Table(rows))["Non-participation"][0], 8)
        self.assertNotIn("Contre", vote(Table(rows)))
        for tail in ["NE PARTICIPENT PAS AU VOTE", "VOTANTS : 1 VOIX", "ADOPTÉE"]:
            self.assertIsNone(vote(Table({**rows, tail: []})))
        for box in [(72, 40, 78, 45), (84, 55, 90, 60), (0, 55, 4, 60)]:
            changed = dict(rows)
            key = "Ne participent pas au vote 8"
            changed[key] = rows[key][:-1] + [box]
            self.assertIsNone(vote(Table(changed)))
        self.assertIsNone(vote(Table({k.replace("Pour 31", "Pour 30"): v for k,v in rows.items()})))

    def test_amount(self):
        rows = {"Aide": [(5, 62, 40, 68)], "15 000,00 €": [(52, 62, 92, 68)],
                "Total": [(5, 40, 40, 46)], "25 000,00 €": [(52, 40, 92, 46)]}
        self.assertTrue(price_row(Table(rows), "Aide | 15 000,00 €"))
        for amount in ["25 000,00 €", "5 000,00 €", "15 000,10 €"]:
            self.assertFalse(price_row(Table(rows), "Aide | " + amount))
        rows["15 000,00 €"] = [(52, 40, 92, 46)]
        self.assertFalse(price_row(Table(rows), "Aide | 15 000,00 €"))


class Instalment(unittest.TestCase):
    def test_links(self):
        proposal = ("il vous est proposé de voter un 1er versement qui correspond à un quart du montant de la subvention "
                    "qui lui a été allouée par délibération au moment du vote du Budget "
                    "Primitif de l'année 2026.")
        base = ("CONSIDÉRANT le montant de 800 € attribué au Centre fictif "
                "lors du Budget Primitif et supplémentaire 2026")
        decision = ("DÉCIDE Article 1 : D'accorder au Centre fictif, établissement "
                    "public de la Ville de Bègles, un 1er versement à valoir sur la "
                    "subvention 2027, de 200 €.")

        def read(article):
            return first_instalment(Table({proposal: [(1, 80, 90, 90)],
                                           base: [(1, 60, 90, 70)],
                                           article: [(1, 40, 90, 50)]}))

        self.assertEqual(read(decision)["granted"], ("2027", "200"))
        for old, new in [("Centre fictif", "Centre voisin"), ("2027", "2026"),
                         ("200", "201"), ("accorder", "avoir versé")]:
            self.assertIsNone(read(decision.replace(old, new)))
