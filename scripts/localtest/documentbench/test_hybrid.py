import unittest

from hybrid import CAP, LIMIT, manifest, request, reserve, verify_rows
from recovery import Hold


class Hybrid(unittest.TestCase):
    def test_freeze_and_reserve(self):
        def job(i):
            return str(i), request(str(i).encode(), b"{}", b'{"brief":"","essential_facts":[]}')
        jobs = [job(i) for i in range(4)]
        self.assertEqual(len(jobs)*reserve(LIMIT), 49_344_000)
        self.assertLess(len(jobs)*reserve(LIMIT), CAP)
        key = manifest(jobs)
        self.assertRaises(Hold, manifest, jobs[:3])
        self.assertRaises(Hold, manifest, jobs[:3]+[jobs[0]])
        jobs[0][1]["contents"][0]["parts"][1]["text"] += "."
        self.assertNotEqual(manifest(jobs), key)

    def test_objections_and_missing_coverage(self):
        def check(**changes):
            row = dict(status="OK", pages=[2], facts=["award"], excerpt="")
            row.update(changes)
            return verify_rows([row], {"award"}, lambda pages, quote: pages == [2] and quote == "source")
        self.assertTrue(check())
        self.assertFalse(check(status="INCERTAIN"))
        self.assertFalse(check(status="OMISSION", excerpt="source"))
        for changes in (dict(facts=[]), dict(facts=["other"]), dict(facts=["award", "award"]),
                        dict(status="ERREUR"), dict(status="OMISSION", excerpt="source", pages=[1])):
            self.assertRaises(Hold, check, **changes)

    def test_receipt_rejects_reuse(self):
        from hybrid import digest, encode
        from replay import binding
        job = ("revision", {"candidate": 1})
        sent = ["sample", "generateContent", job[0], digest(encode(job[1]))]
        log = [["pending", *sent, str(reserve(LIMIT))],
               ["received", *sent, digest(b"raw"), "time", "1.2"]]
        self.assertEqual(binding(log, "sample", job, b"raw"), ("revision", "time"))
        for records, name, request_body, raw in (
                (log, "other", job, b"raw"), (log, "sample", job, b"edited"),
                (log, "sample", ("revision", {"candidate": 2}), b"raw"),
                (log, "sample", ("other", job[1]), b"raw"),
                (log[:1], "sample", job, b"raw"), (log*2, "sample", job, b"raw")):
            self.assertRaises(Hold, binding, records, name, request_body, raw)

    def test_stop_before_parsing(self):
        from replay import MODEL, complete
        candidate = {"finishReason": "MAX_TOKENS", "content": {"parts": [{"text": '[{"id":'}]}}
        response = {"responseId": "sample", "modelVersion": MODEL, "candidates": [candidate]}
        self.assertRaisesRegex(Hold, "incomplete", complete, response)
        candidate["content"]["parts"][0]["text"] = "[]"
        self.assertRaisesRegex(Hold, "incomplete", complete, response)
