#!/usr/bin/env python3
from __future__ import annotations

from pathlib import Path
import subprocess
import sys
import unittest

HERE = Path(__file__).resolve().parent
REPO_ROOT = HERE.parents[1]
sys.path.insert(0, str(HERE))
import study  # noqa: E402


class ThoughtColliderStudyTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls) -> None:
        cls.cx_bin = REPO_ROOT / "bin" / "cx"
        if not cls.cx_bin.exists():
            subprocess.run(["go", "build", "-o", str(cls.cx_bin), "./cmd/cx"], cwd=REPO_ROOT, check=True)

    def test_three_way_0d_linear_vs_1d_graph_vs_2d_hyperdata_separation(self) -> None:
        summary = study.run_benchmark(self.cx_bin)
        self.assertEqual(summary["suites_total"], 8)
        self.assertEqual(summary["linear_0d_solved"], 0)
        self.assertEqual(summary["collider_1d_graph_solved"], 4)
        self.assertEqual(summary["collider_2d_hyper_solved"], 8)
        self.assertEqual(summary["total_cascaded_refutations"], 8)
        self.assertEqual(summary["total_pruned_zombies"], 4)
        self.assertGreaterEqual(summary["total_2_cells"], 5)
        self.assertEqual(summary["total_glued_sheaves"], 1)


if __name__ == "__main__":
    unittest.main()
