"""Request and usage checks on the public answer driver's Responses API path."""

import hashlib
import io
import json
import unittest
from functools import partial
from pathlib import Path
from tempfile import TemporaryDirectory
from types import SimpleNamespace
from urllib.error import HTTPError
from unittest.mock import patch

import compare


def synthetic_case():
    # A source larger than the normal 8,000-byte cap, containing only public fixture text.
    text = "On Tuesday Exhibit C moved to room Érable.\n" + "White tile. " * 666
    q = {"question_id": "synthetic-resume", "haystack_dates": ["Tuesday"],
         "question_date": "Wednesday", "question": "Where is Exhibit C now?",
         "haystack_sessions": [[{"role": "user", "content": text}]]}
    hit = {"ID": "t1", "Session": 0, "Message": 0, "Start": 0, "End": len(text.encode())}
    return q, {"Contextless": [hit]}


class UsageTest(unittest.TestCase):
    @patch.dict("os.environ", {"OPENAI_API_KEY": "fixture"})
    def test_provider_request_and_retained_summary(self):
        summary = "Exhibit C\nÉrable."
        wire = []
        def respond(req, timeout):
            wire.append(req.data)
            first = len(wire) % 2 == 1
            obj = {"id": "fixture", "model": "fixture", "status": "completed",
                   "output": [
                       {"type": "reasoning", "summary": [{"type": "summary_text", "text": "INTERNAL"}]},
                       {"type": "message", "content": [{"type": "output_text", "text": summary if first else "Érable"}]}]}
            if first:
                obj["usage"] = {"input_tokens": 2000, "output_tokens": 12800,
                                "output_tokens_details": {"reasoning_tokens": 12000}}
            return io.BytesIO(json.dumps(obj).encode())

        q, rank = synthetic_case()
        with patch.object(compare, "urlopen", side_effect=respond):
            run = compare.answer(q, rank, "summary", "fixture")
            restored = json.loads(json.dumps([q, rank]))
            repeat = compare.answer(*restored, "summary", "fixture")

        self.assertEqual(wire[:2], wire[2:])
        self.assertEqual([entry["request_sha256"] for entry in run["calls"]],
                         [hashlib.sha256(body).hexdigest() for body in wire[:2]])
        self.assertEqual([entry["stage"] for entry in run["calls"]], ["compress", "answer"])
        self.assertEqual(run["calls"][0]["usage"]["output_tokens"], 12800)
        self.assertIsNone(run["calls"][1]["usage"])
        self.assertEqual(run["retained_summary_bytes"], len(summary.encode()))
        self.assertEqual(run["reader_evidence"], summary)
        self.assertEqual(run["reader_evidence_sha256"], hashlib.sha256(summary.encode()).hexdigest())
        self.assertEqual(repeat["reader_evidence_sha256"], run["reader_evidence_sha256"])
        self.assertEqual(json.loads(wire[1])["input"], summary + "\nQuestion: Wednesday\n" + q["question"])

    @patch.dict("os.environ", {"OPENAI_API_KEY": "fixture"})
    def test_archived_live_request_hashes(self):
        archive = json.loads(Path(__file__).with_name("usage-smoke-2026-11-28.json").read_text())
        replies = iter([archive["reader_evidence"], archive["hypothesis"]])
        def respond(req, timeout):
            response = {"id": "fixture", "model": archive["request_model"], "status": "completed",
                        "output": [{"type": "message", "content": [{"type": "output_text", "text": next(replies)}]}]}
            return io.BytesIO(json.dumps(response).encode())

        call = partial(compare.api_call, max_output_tokens=archive["max_output_tokens_per_request"])
        with patch.object(compare, "urlopen", side_effect=respond):
            replay = compare.answer(*synthetic_case(), "summary", archive["request_model"], call=call)
        for field in ("reader_bytes", "reader_evidence_sha256", "candidate_sha256", "retained_summary_bytes"):
            self.assertEqual(replay[field], archive[field], field)
        for i, stage in enumerate(("compress", "answer")):
            self.assertEqual(replay["calls"][i]["stage"], stage)
            self.assertEqual(replay["calls"][i]["request_sha256"], archive["calls"][i]["request_sha256"])

    @patch.dict("os.environ", {"OPENAI_API_KEY": "fixture"})
    def test_failed_reader_preserves_accepted_evidence_and_attempt(self):
        q, rank = synthetic_case()
        summary = "Room Érable."
        first = {"id": "fixture", "model": "fixture", "status": "completed",
                 "usage": {"output_tokens": 6},
                 "output": [{"content": [{"type": "output_text", "text": summary}]}]}
        unavailable = HTTPError("https://example.invalid", 503, "unavailable", {}, io.BytesIO(b"{}"))
        with TemporaryDirectory() as path:
            root = Path(path)
            ranks = root / "ranks"
            ranks.write_text(json.dumps(rank))
            args = SimpleNamespace(arm="summary", model="fixture", id=q["question_id"], out=root, ranks=ranks)
            with patch.object(compare, "urlopen", side_effect=[io.BytesIO(json.dumps(first).encode()), unavailable]):
                with self.assertRaises(HTTPError):
                    compare.batch({args.id: q}, {args.id: rank}, args)
            failed = json.loads((root / "summary" / (args.id + ".json")).read_text())
            self.assertEqual(failed["reader_evidence"], summary)
            self.assertEqual(failed["retained_summary_bytes"], len(summary.encode()))
            self.assertEqual([r["stage"] for r in failed["calls"]], ["compress", "answer"])
            final = failed["calls"][1]
            self.assertEqual(final["http_status"], 503)
            self.assertIsNone(final["usage"])
            self.assertIsNone(final["model"])
            self.assertEqual(len(final["request_sha256"]), 64)
            self.assertGreaterEqual(final["seconds"], 0)
            self.assertNotIn("hypothesis", failed)

    @patch.dict("os.environ", {"OPENAI_API_KEY": "fixture"})
    def test_usage_survives_incomplete_compression(self):
        calls = []
        failure = {"id": "fixture", "model": "fixture", "status": "incomplete",
                   "usage": {"output_tokens": 100}}
        with patch.object(compare, "urlopen", return_value=io.BytesIO(json.dumps(failure).encode())):
            with self.assertRaisesRegex(RuntimeError, "incomplete"):
                compare.answer(*synthetic_case(), "summary", "fixture", calls=calls)
        self.assertEqual([(r["stage"], r["usage"]) for r in calls], [("compress", {"output_tokens": 100})])


if __name__ == "__main__":
    unittest.main()
