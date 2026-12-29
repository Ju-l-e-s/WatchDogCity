"""Synthetic protocol tests. No local dossiers or external service needed."""
import unittest
from compare import (ASTRA, SOL, QUESTIONS, checks, cost, count_request, encode,
                     preflight, reserve_pair, responses, review)
from december import by_id
from recovery import Hold


class Comparison(unittest.TestCase):
    def test_precount_matches_input(self):
        body = review([{"inlineData": {"data": "AA=="}}, {"text": "test"}], SOL)
        count = count_request(body)
        self.assertEqual(count, count_request(dict(body, service_tier="default")))
        self.assertRaises(Hold, count_request, dict(body, service_tier="auto"))
        self.assertEqual(set(count), {"model", "input", "reasoning", "text"})
        self.assertEqual(dict(count, store=False, max_output_tokens=8192), body)
        for change in (dict(store=True), dict(max_output_tokens=8193), dict(instructions="extra")):
            self.assertRaises(Hold, count_request, dict(body, **change))

    def test_usage(self):
        usage = dict(input_tokens=1000, input_tokens_details=dict(cached_tokens=200, cache_write_tokens=300),
                     output_tokens=500, output_tokens_details=dict(reasoning_tokens=400))
        self.assertEqual(cost(SOL, usage), 67_700)
        self.assertEqual(cost(ASTRA, usage), 4*67_700)
        del usage["input_tokens_details"]["cache_write_tokens"]
        self.assertEqual(cost(SOL, usage), 70_200)
        self.assertEqual(reserve_pair(SOL), 3_289_600)
        preflight(12_000, SOL, 1_644_800)
        self.assertRaises(Hold, preflight, 12_001, SOL, 3_500_000)
        self.assertRaises(Hold, preflight, 1, ASTRA, 3_500_000)
        usage["output_tokens_details"]["reasoning_tokens"] = 501
        self.assertRaises(Hold, cost, SOL, usage)

    def test_batch(self):
        expected = [dict(custom_id=k, body=dict(model=SOL)) for k in "ab"]
        a, b = [dict(custom_id=k, response=dict(status_code=200, body=k)) for k in "ab"]
        self.assertEqual(responses(expected, [b, a]), ["a", "b"])
        for rows in ([a], [b, b], [a, dict(b, custom_id="c")], [a, dict(b, error="expired")]):
            self.assertRaises(Hold, responses, expected, rows)
        expected[1]["body"]["model"] = ASTRA
        self.assertRaises(Hold, responses, expected, [a, b])
        self.assertRaises(Hold, by_id, [{"source_id": "a"}]*2)

    def test_strict_format(self):
        b = review([{"inlineData": {"data": "AA=="}}, {"text": "test"}], SOL)
        fmt = b["text"]["format"]
        item = fmt["schema"]["properties"]["checks"]["items"]
        self.assertTrue(fmt["strict"])
        self.assertFalse(b["store"] or item["additionalProperties"])
        self.assertEqual(set(item["properties"]), set(item["required"]))
        rows = [dict(id=q, status="OK", reason="test", pages=[2], facts=["sample"], excerpt="")
                for q in QUESTIONS]
        part = dict(type="output_text", text=encode({"checks": rows}))
        r = dict(id="sample", status="completed", model=SOL, output=[
            dict(type="reasoning"), dict(type="message", status="completed", content=[part])])
        self.assertEqual(len(checks(r, SOL)), 6)  # shape only, never a verdict
        from hybrid import verify_rows
        rows[3].update(status="INCERTAIN", reason="Unverified editorial criteria")
        part["text"] = encode({"checks": rows})
        self.assertFalse(verify_rows(checks(r, SOL), {"sample"}, lambda *_: False))
        self.assertRaises(Hold, checks, dict(r, status="incomplete"), SOL)
        self.assertRaises(Hold, checks, r, ASTRA)
        part["text"] = encode({"checks": [rows[0]]*6})
        self.assertRaises(Hold, checks, r, SOL)
        part["type"] = "refusal"
        self.assertRaises(Hold, checks, r, SOL)
