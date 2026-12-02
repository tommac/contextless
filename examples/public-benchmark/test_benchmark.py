import pathlib
import subprocess
import unittest

from study import build_benchmark_data, score_answer_text, simulate_rolling_compaction, verify_offline


class PublicBenchmarkTest(unittest.TestCase):
    def test_deterministic_corpus_and_categories(self):
        d1 = build_benchmark_data()
        d2 = build_benchmark_data()
        self.assertEqual(d1, d2)
        self.assertEqual(len(d1["turns"]), 120)
        self.assertEqual(len(d1["questions"]), 40)
        by_cat = {}
        for q in d1["questions"]:
            by_cat[q["category"]] = by_cat.get(q["category"], 0) + 1
        self.assertEqual(
            by_cat,
            {
                "exact_parameter": 8,
                "multi_hop_evolution": 8,
                "negated_trap": 8,
                "silent_correction": 8,
                "unmapped_detail": 8,
            },
        )

    def test_scorer_rejects_stale_and_negated_values(self):
        q = {
            "must_contain_any": ["4096"],
            "forbidden_stale": ["512"],
        }
        self.assertTrue(score_answer_text("Production uses 4096-byte alignment.", q))
        self.assertTrue(score_answer_text("We chose 4096 instead of 512.", q))
        self.assertFalse(score_answer_text("The alignment is 512 bytes (or 4096).", q))
        self.assertFalse(score_answer_text("I do not know.", q))

    def test_offline_cx_packet_verification(self):
        repo_root = pathlib.Path(__file__).resolve().parents[2]
        cx_bin = repo_root / "bin" / "cx"
        if not cx_bin.exists():
            subprocess.run(["go", "build", "-o", str(cx_bin), "./cmd/cx"], cwd=repo_root, check=True)
        rep = verify_offline(cx_bin)
        reach = rep["evidence_reachability_of_40"]
        self.assertEqual(reach["atlas_full"]["total"], 40)
        self.assertEqual(reach["atlas_full"]["silent_correction"], 8)
        self.assertEqual(reach["atlas_full"]["unmapped_detail"], 8)
        self.assertLess(reach["compacted_sim"]["total"], reach["atlas_full"]["total"])
        self.assertLess(reach["search_default"]["silent_correction"], reach["atlas_full"]["silent_correction"])


if __name__ == "__main__":
    unittest.main()
