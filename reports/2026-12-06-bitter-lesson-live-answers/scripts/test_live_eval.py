#!/usr/bin/env python3
from __future__ import annotations

from pathlib import Path
import sys
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))
import run_live_eval as rle  # noqa: E402


class LiveEvalHarnessTests(unittest.TestCase):
    def test_mcnemar_and_holm_bonferroni(self) -> None:
        self.assertEqual(rle.exact_mcnemar_two_sided(0, 0), 1.0)
        # 10 wins, 0 losses -> 2 * (1 / 1024) = 0.001953125
        self.assertAlmostEqual(rle.exact_mcnemar_two_sided(10, 0), 2.0 / 1024.0)
        adj = rle.holm_bonferroni([0.04, 0.001, 0.20, 0.015])
        self.assertAlmostEqual(adj[1], 0.004)
        self.assertAlmostEqual(adj[3], 0.045)
        self.assertAlmostEqual(adj[0], 0.08)
        self.assertAlmostEqual(adj[2], 0.20)

    def test_cohens_kappa(self) -> None:
        self.assertEqual(rle.cohens_kappa([1, 0, 1, 0], [1, 0, 1, 0]), 1.0)
        k = rle.cohens_kappa([1, 1, 1, 0, 0, 0], [1, 1, 0, 1, 0, 0])
        self.assertAlmostEqual(k, 0.3333, places=3)

    def test_deterministic_scorer_handles_stale_and_contrasted_values(self) -> None:
        self.assertTrue(rle.deterministic_score("Active setting is 410.", ["410"], [], ["120", "9000"]))
        self.assertFalse(rle.deterministic_score("Active setting is 120.", ["410"], [], ["120", "9000"]))
        self.assertFalse(rle.deterministic_score("Values seen: 120 and 410.", ["410"], [], ["120", "9000"]))
        self.assertTrue(
            rle.deterministic_score("Active setting is 410 (which replaced 120; never set 9000).", ["410"], [], ["120", "9000"])
        )
        self.assertFalse(
            rle.deterministic_score("Root cause was CAUSE_312.", ["CAUSE_312", "MITIGATION_612"], [], [])
        )
        self.assertTrue(
            rle.deterministic_score("Root cause CAUSE_312; fixed via MITIGATION_612.", ["CAUSE_312", "MITIGATION_612"], [], [])
        )

    def test_blind_judge_strata_prevent_duplicate_questions_and_arm_leak(self) -> None:
        rows = []
        for arm in rle.CHRONOS_ARMS:
            for qi in range(60):
                qid = f"q-{qi:02d}"
                rows.append({
                    "key": f"{arm}|{qid}",
                    "arm": arm,
                    "question_id": qid,
                    "question": f"Question {qid}?",
                    "required_facts": {"mode": "ALL", "values": ["v1"]},
                    "forbidden_stale": [],
                    "answer": f"Answer for {qid}",
                })
        batches = rle.build_blind_judge_strata(rows, max_batch=30, seed="unit-test")
        seen_keys = set()
        for b in batches:
            self.assertLessEqual(len(b), 30)
            # Verify no two items in the same batch ask the same question
            qs_in_batch = [rle_q["question"] for rle_q in b]
            self.assertEqual(len(qs_in_batch), len(set(qs_in_batch)))
            for item in b:
                seen_keys.add(item["_key"])
                for arm in rle.CHRONOS_ARMS:
                    self.assertNotIn(arm, item["item_id"])
        self.assertEqual(len(seen_keys), len(rle.CHRONOS_ARMS) * 60)

    def test_chronos_heldout_split_and_tardigrade_sql_sandbox(self) -> None:
        turns, all_probes, held_out, sha = rle.build_chronos_heldout_questions()
        self.assertEqual(len(turns), 342)
        self.assertEqual(len(all_probes), 180)
        self.assertEqual(len(held_out), 60)
        self.assertEqual(len(sha), 64)
        # Exactly 10 per family, and every held-out ID ends in 03, 06, 09, ..., 30
        by_cat: dict[str, int] = {}
        for q in held_out:
            by_cat[q["category"]] = by_cat.get(q["category"], 0) + 1
            num = int(q["id"].split("-")[1])
            self.assertEqual((num - 1) % 3, 2)
            if q["category"] == "2_zero_overlap_supersede":
                self.assertEqual(len(q["forbidden_stale"]), 2)
        self.assertEqual(len(by_cat), 6)
        self.assertTrue(all(v == 10 for v in by_cat.values()))

        self.assertIsNone(rle.validate_tardigrade_sql("SELECT id, content FROM events WHERE events_fts MATCH 'ERR_SOCK'"))
        self.assertIsNotNone(rle.validate_tardigrade_sql("SELECT * FROM key_history WHERE status='active'"))
        self.assertIsNotNone(rle.validate_tardigrade_sql("SELECT * FROM notes"))

    def test_parse_json_object_repairs_markdown_escaped_backticks(self) -> None:
        raw = '{"status":"completed","answer":"Found `Assign \\`SilverbackMesh-18\\` to \\`TRK_BRIDGE_9217\\`.`"}'
        obj = rle.parse_json_object(raw)
        self.assertIsNotNone(obj)
        assert obj is not None
        self.assertEqual(obj["status"], "completed")
        self.assertIn("SilverbackMesh-18", obj["answer"])

    def test_duplicate_batch_question_detector(self) -> None:
        ok_rows = [
            {"batch_index": 0, "question_id": "q-01"},
            {"batch_index": 0, "question_id": "q-02"},
            {"batch_index": 1, "question_id": "q-01"},
        ]
        bad_rows = [
            {"batch_index": 0, "question_id": "q-01"},
            {"batch_index": 0, "question_id": "q-01"},
        ]
        self.assertTrue(rle.has_no_duplicate_batch_questions(ok_rows))
        self.assertFalse(rle.has_no_duplicate_batch_questions(bad_rows))


if __name__ == "__main__":
    unittest.main()
