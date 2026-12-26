import tempfile
import unittest
from pathlib import Path
from unittest.mock import Mock

from experiment import MODEL, reserve, run


class Transport(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.log = Path(tmp.name)/"ledger"
        self.jobs = [(str(i//3), 1, scope, {"id": i, "generationConfig": {
            "maxOutputTokens": 4096*len(scope)}})
            for i,scope in enumerate(["AB","A","B"]*4)]
        self.count = Mock(return_value=12000)
        self.response = {"modelVersion": MODEL, "usageMetadata": {
            "promptTokenCount": 40000, "totalTokenCount": 44352},
            "candidates": [{"finishReason": "MAX_TOKENS"}]}
        self.send = Mock(return_value=self.response)

    def invoke(self):
        run(self.jobs, self.count, self.send, self.log)

    def test_limit(self):
        self.assertEqual(4*reserve(8192)+8*reserve(4096), 123456000)
        self.invoke()
        self.assertEqual(self.send.call_count, 12)
        self.assertRaises(FileExistsError, self.invoke)
        self.assertEqual(self.send.call_count, 12)

    def test_unknown_payment(self):
        self.send.side_effect = TimeoutError
        self.assertRaises(TimeoutError, self.invoke)
        self.assertRaises(FileExistsError, self.invoke)
        self.assertEqual(self.send.call_count, 1)
        self.assertTrue(self.log.read_text().splitlines()[-1].startswith("pending "))

    def test_unpriced(self):
        self.response.pop("usageMetadata")
        self.assertRaises(KeyError, self.invoke)
        self.assertEqual(self.send.call_count, 1)

    def test_model_drift(self):
        self.response["modelVersion"] = "other"
        self.assertRaises(ValueError, self.invoke)
        self.assertEqual(self.send.call_count, 1)

    def test_overrun(self):
        self.response["usageMetadata"]["totalTokenCount"] += 1
        self.assertRaises(ValueError, self.invoke)
        self.assertEqual(self.send.call_count, 2)

    def test_count(self):
        self.count.side_effect = [2000]*11+[12001]
        self.assertRaises(ValueError, self.invoke)
        self.send.assert_not_called()

    def test_duplicate(self):
        self.jobs[-1] = self.jobs[-2]
        self.assertRaises(ValueError, self.invoke)
        self.count.assert_not_called()
