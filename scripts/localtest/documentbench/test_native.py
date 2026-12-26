import unittest

from native import MODEL, SOL, bodies, digest, strict
from recovery import Hold


class Native(unittest.TestCase):
    def test_equivalent_inputs(self):
        shape = {"type": "OBJECT", "required": ["checks"], "properties": {
            "checks": {"type": "ARRAY", "items": {"type": "OBJECT", "properties": {
                "status": {"type": "STRING", "format": "enum", "enum": ["OK"]}}}}}}
        request = {"sha256": digest(b"pdf"), "prompt": "review", "schema": shape}
        pair = bodies(b"pdf", request)
        pdf, text = pair[MODEL]["contents"][0]["parts"]
        file, prompt = pair[SOL]["input"][0]["content"]
        self.assertEqual(pdf["inlineData"]["data"], file["file_data"].split(",")[1])
        self.assertEqual(text["text"], prompt["text"])
        closed = pair[SOL]["text"]["format"]["schema"]["properties"]["checks"]["items"]
        self.assertFalse(closed["additionalProperties"])
        self.assertEqual(closed["required"], ["status"])
        self.assertEqual(closed["properties"]["status"], {"type": ["string", "null"], "enum": ["OK", None]})
        with self.assertRaises(Hold):
            bodies(b"other", request)
        with self.assertRaises(Hold):
            strict(dict(shape, unknown=True))


class Receipts(unittest.TestCase):
    def test_completion_and_usage(self):
        from replay_native import message, usage
        g = {"modelVersion": MODEL, "responseId": "fixture",
             "candidates": [{"finishReason": "STOP", "content": {"parts": [{"text": "{}"}]}}],
             "usageMetadata": {"serviceTier": "standard", "promptTokenCount": 100,
                               "candidatesTokenCount": 10, "thoughtsTokenCount": 90, "totalTokenCount": 200}}
        self.assertEqual(usage(MODEL, g), (100, 100, 90, 45000, 90000))
        self.assertEqual(message(MODEL, g), "{}")
        g["candidates"][0]["finishReason"] = "MAX_TOKENS"
        with self.assertRaises(Hold):
            message(MODEL, g)
        g["usageMetadata"]["totalTokenCount"] = 110
        with self.assertRaises(Hold):
            usage(MODEL, g)
        sol = {"model": SOL, "id": "fixture", "status": "completed", "store": False,
               "service_tier": "default", "reasoning": {"effort": "medium"},
               "output": [{"type": "message", "status": "completed",
                           "content": [{"type": "output_text", "text": "{}"}]}],
               "usage": {"input_tokens": 100, "output_tokens": 100, "total_tokens": 200,
                         "input_tokens_details": {"cache_write_tokens": 80, "cached_tokens": 0},
                         "output_tokens_details": {"reasoning_tokens": 90}}}
        self.assertEqual(usage(SOL, sol), (100, 100, 90, 124000, 124000))
        self.assertEqual(message(SOL, sol), "{}")
        with self.assertRaises(Hold):
            message(SOL, dict(sol, status="incomplete"))
        with self.assertRaises(Hold):
            usage(SOL, dict(sol, service_tier="priority"))

    def test_expanded_receipt_keeps_short_trial_limits(self):
        from replay_native import usage
        response = dict(service_tier="default", store=False, reasoning={"effort": "medium"},
                        usage={"input_tokens": 64000, "output_tokens": 12544, "total_tokens": 76544,
                               "input_tokens_details": {"cached_tokens": 0},
                               "output_tokens_details": {"reasoning_tokens": 1024}})
        with self.assertRaises(Hold):
            usage(SOL, response)
        self.assertEqual(usage(SOL, response, large=True)[3], 28544000)
        response["usage"].update(input_tokens=64001, total_tokens=76545)
        with self.assertRaises(Hold):
            usage(SOL, response, large=True)
