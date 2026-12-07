import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

from study import evaluate


class TestBitterLessonBenchmark(unittest.TestCase):
    def test_offline_benchmark_reaches_full_score_and_isolation(self) -> None:
        repo_root = Path(__file__).resolve().parents[2]
        with tempfile.TemporaryDirectory() as tmp:
            cx_bin = repo_root / "bin" / "cx"
            if not cx_bin.exists():
                cx_bin = Path(tmp) / "cx"
                subprocess.run(
                    ["go", "build", "-o", str(cx_bin), "./cmd/cx"],
                    cwd=repo_root,
                    check=True,
                )
            rep = evaluate(cx_bin)
            self.assertEqual(rep["write_time_llm_calls"], 0)
            self.assertEqual(rep["turns_synced"], 24)
            self.assertEqual(rep["events_synced"], 24)
            self.assertEqual(rep["scores"]["prose_compacted"]["tool_only_fact"], 0)
            self.assertEqual(rep["scores"]["prose_search"]["tool_only_fact"], 0)
            self.assertEqual(rep["scores"]["raw_fts_unscoped"]["tool_only_fact"], 6)
            self.assertEqual(rep["totals"]["cx_bitter_lesson"], 24)
            self.assertEqual(rep["adversarial_isolation_passed"], 6)
            self.assertEqual(rep["four_pillars_passed"], 12)
            self.assertEqual(rep["four_pillars"]["negation_silent_supersession"], 3)
            self.assertEqual(rep["four_pillars"]["as_of_fork_isolation"], 3)
            self.assertEqual(rep["four_pillars"]["sha256_watched_receipts"], 3)
            self.assertEqual(rep["four_pillars"]["evolve_3way_split"], 3)

            # Also verify Chronos-180 self-improving evolve loop stops after 5 misses
            # and generalizes cleanly to the locked blind Held-Out split within budget.
            evolve_script = repo_root / "examples" / "bitter-lesson-bench" / "evolve_bench.py"
            ev_proc = subprocess.run(
                [sys.executable, str(evolve_script), "--cx", str(cx_bin), "--patience", "5", "--budget", "900", "--json"],
                cwd=repo_root,
                text=True,
                capture_output=True,
                check=True,
            )
            ev_rep = json.loads(ev_proc.stdout)
            self.assertIn("5 consecutive runs with no improvement", ev_rep["stopped_reason"])
            self.assertEqual(ev_rep["steps"][-1]["consecutive_miss"], 5)
            self.assertLessEqual(ev_rep["held_out_winner"]["mean_tokens"], 900)
            self.assertGreater(ev_rep["held_out_winner"]["clean_hits"], ev_rep["held_out_baseline"]["clean_hits"])
            self.assertGreater(ev_rep["held_out_winner"]["clean_hits"], ev_rep["held_out_tardigrade_fts5"]["clean_hits"])
            self.assertGreaterEqual(ev_rep["held_out_winner"]["clean_hits"], 55)


if __name__ == "__main__":
    unittest.main()
