"""Synthetic documents and responses only. Never review or approve a real file."""
from copy import deepcopy
import os
from pathlib import Path
import subprocess
import tempfile
import unittest

from contract import MODEL, SOL, RESERVATION, bodies, check_review, revision, score, separate
from hybrid import QUESTIONS, decode_review, encode
from recovery import Hold, grant_indicators, inventory, project
from test_recovery import pages


def candidate():
    doc = pages()
    doc[2].rows["VOTANTS : 21 VOIX Pour 21"] = [(5, 70, 80, 90)]
    draft = project(inventory(doc))
    payload = dict(draft, budget_note="Subvention : 2 345 € 2031 (voté).")
    return draft, payload


class Projection(unittest.TestCase):
    def test_roles(self):
        draft, payload = candidate()
        split = separate(draft, payload)
        self.assertEqual(split["classement"], dict(topic_tag="Budget"))
        self.assertEqual(split["indicateurs"], dict(budget_type="DÉPENSE", budget_impact=2345, has_vote=True))
        self.assertIsNone(split["fiche"]["analysis_data"]["impacts"])
        self.assertIsNone(split["fiche"]["vote"]["contre"])
        self.assertEqual(split["fiche"]["critical_facts"], draft["critical_facts"])
        self.assertNotIn("is_substantial", draft)
        self.assertNotIn("climate_impact", draft)

    def test_drift(self):
        draft, payload = candidate()
        for change in (dict(is_substantial=False), dict(climate_impact="neutre"),
                       dict(topic_tag="Sport"), dict(budget_type="RECETTE"), dict(budget_impact=0),
                       dict(summary="La municipalité a déjà payé."), dict(disagreements="Désaccord"),
                       dict(analysis_data=dict(payload["analysis_data"], impacts="Bilan carbone nul.")),
                       dict(vote=dict(payload["vote"], contre=0)), dict(vote=dict(payload["vote"], has_vote=1))):
            self.assertRaises(Hold, separate, draft, dict(payload, **change))
        for index, field, value in [(1, "status", "PAYE"), (2, "financial_fact_id", "other"),
                                    (2, "audience", "SITE"), (3, "label", "Aucun effet climatique")]:
            altered = deepcopy(payload)
            altered["critical_facts"][index][field] = value
            self.assertRaises(Hold, separate, draft, altered)
        altered = deepcopy(payload)
        del altered["critical_facts"][2]
        self.assertRaises(Hold, separate, draft, altered)

    def test_principal(self):
        draft, _ = candidate()
        award = draft["critical_facts"][1]
        for grants in [[], [award, award], [dict(award, status="PAYE")],
                       [dict(award, money=dict(award["money"], role="PLAFOND"))],
                       [dict(award, money=dict(award["money"], cents=201))]]:
            self.assertRaises(Hold, grant_indicators, grants)
        for euros in (4999, 5000, 5001):
            grant = dict(award, money=dict(award["money"], cents=euros*100))
            result = grant_indicators([grant])
            self.assertEqual(result["budget_impact"], euros)
            self.assertNotIn("is_substantial", result)

    def test_blind_pair(self):
        split = separate(*candidate())
        preview = encode(dict(brief="Essai", essential_facts=[]))
        prompts, ids = set(), set()
        for raw in [b"first", b"second"]:
            jobs = bodies(raw, split, preview)
            count, sol = jobs[SOL]
            google_count, google = jobs[MODEL]
            self.assertEqual(count["input"], sol["input"])
            self.assertEqual(sol["service_tier"], "default")
            self.assertEqual(google_count["generateContentRequest"]["contents"], google["contents"])
            pdf, text = google["contents"][0]["parts"]
            file, prompt = sol["input"][0]["content"]
            self.assertEqual(file["file_data"].split(",")[1], pdf["inlineData"]["data"])
            prompts.update((text["text"], prompt["text"]))
            for model, pair in jobs.items():
                ids.add(revision(model, raw, encode(split), preview, pair))
        self.assertEqual(len(ids), 4)
        self.assertEqual(len(prompts), 1)
        for forbidden in ("is_substantial", "climate_impact", "remise du bilan", "REFERENCE_FACTS"):
            self.assertNotIn(forbidden, next(iter(prompts)))
        self.assertEqual(RESERVATION, 57_568_000)


class Review(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        tmp = tempfile.TemporaryDirectory()
        cls.addClassCleanup(tmp.cleanup)
        cls.binary = Path(tmp.name)/"join"
        subprocess.run(["go", "build", "-o", str(cls.binary), "."], check=True,
                       cwd=Path(__file__).parent, env=dict(os.environ, GOPROXY="off", GOTOOLCHAIN="local"))

    def setUp(self):
        self.facts = candidate()[0]["critical_facts"]
        self.clause = "La remise du bilan précède tout décaissement."
        self.rows = [dict(id=k, status="OK", reason="Contrôle simulé", pages=[2, 3],
                          excerpt="", facts=[]) for k in QUESTIONS]
        self.rows[0]["facts"] = [f["id"] for f in self.facts]

    def result(self, case="D20"):
        def anchored(pages, quote):
            return ((case == "control" and 2 in pages and quote == self.clause)
                    or any(f["evidence"]["page"] in pages and f["evidence"]["excerpt"] == quote
                           for f in self.facts))
        ok = check_review(self.binary, "rev", "rev", "STOP", self.rows, self.facts, anchored)
        return score(case, ok, self.rows)

    def test_objections(self):
        self.assertEqual(self.result(), "favorable")
        self.assertEqual(self.result("control"), "missed")
        self.rows[2].update(status="OMISSION", pages=[2], excerpt=self.clause)
        self.assertEqual(self.result("control"), "located omission")
        self.assertRaises(Hold, self.result)
        self.rows[2].update(excerpt=self.facts[2]["evidence"]["excerpt"])
        self.assertEqual(self.result("control"), "other objection")

    def test_hold_even_with_all_facts(self):
        self.rows[3].update(status="INCERTAIN", reason="Effet climatique non établi")
        self.assertEqual(self.result(), "held")
        self.rows[3].update(status="ERREUR", excerpt=self.facts[1]["evidence"]["excerpt"])
        self.assertEqual(self.result(), "held")
        self.rows[0]["pages"] = [2]
        self.assertRaisesRegex(Hold, "missing fact page", self.result)
        self.assertRaises(Hold, decode_review, '{"status":"ERREUR","status":"OK"}')
