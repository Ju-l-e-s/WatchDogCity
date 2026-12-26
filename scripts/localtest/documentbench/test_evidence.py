import unittest

from evidence import grouped, locate


class Page:
    def __init__(self, value):
        self.value = value
        self.page = self

    def count_chars(self):
        return len(self.value)

    def get_text_range(self, index, count):
        return self.value[index:index+count]

    def count_rects(self, start, count):
        self.bounds = (start, start+count)
        return 1

    def get_rect(self, i):
        return self.bounds[0], 10, self.bounds[1], 15

    def get_width(self):
        return 100

    def get_height(self):
        return 100


class TestEvidence(unittest.TestCase):
    def test_positions(self):
        self.assertEqual(locate(Page("A l’aide\n  de"), "l'aide de"), [(2,10,13,15)])
        self.assertFalse(locate(Page("10 € et 10 €"), "10 €"))
        self.assertFalse(locate(Page("14,40 €"), "14,04 €"))
        self.assertFalse(locate(Page("Sans prix"), ""))

    def test_two_groups(self):
        rows = [("Pour les A", None), ("≤ 7", "Exonération"), ("> 7", "90 €"),
                ("Pour les B", None), ("> 7", "80 €")]
        self.assertEqual(grouped(rows)["Pour les A", "≤ 7"], "Exonération")
        self.assertNotEqual(grouped(rows), grouped(rows[:-1]))
        self.assertRaises(ValueError, grouped, rows[1:])
        self.assertRaises(ValueError, grouped, rows+rows[-1:])
