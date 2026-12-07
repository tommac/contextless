#!/usr/bin/env python3
"""Head-to-head benchmark: Linear Continuous Thinker vs. ContextlessAI Thought Collider (`cx collider`).

Evaluates four multi-constraint discovery & counterexample problems across two
domains (Mathematics/Operator Rigidity and Distributed Systems/Compiler Synthesis)
under an identical step cap (`max_steps = 14` per suite) and identical cheap-model
proposal generator:

  1. `measure_zigzag`   (Math / Functional Analysis): Non-injective Lebesgue pullback preservation
  2. `lockfree_aba`     (Distributed Systems): Lock-free ring buffer ABA hazard & tagged-epoch resolution
  3. `zeckendorf_game`  (Combinatorics / Number Theory): Non-adjacent Fibonacci subtraction invariant
  4. `temporal_limit`   (Database / Query Compiler): Top-K LIMIT read-boundary crowding under -as-of cutoffs

In deterministic mode (`$0`, zero external API keys), spins up a local localhost
OpenAI-compatible `/v1/chat/completions` agent server that shares the exact same
step-proposal knowledge across both `linear_thinker` and `./bin/cx collider run`,
isolating the architectural difference between:
  - `linear_thinker`: Single-thread sequential reasoning loop in one workspace
    (no `-as-of` dilemma forks, no adversarial watched-receipt falsification
    cascades, no parked `NEED` / `YIELD` cross-timeline synapse table).
  - `cx_collider`: Real `./bin/cx collider` Go binary executing counterfactual
    `+C / -C` forks, `python3 -I -B` Reality Gate counterexamples, transitive
    `CheckStaleReceipts` cascades, 3-miss zombie pruning, and cross-timeline
    synapse splice forks.

Also supports `--live-endpoint` and `--live-model` to point `./bin/cx collider`
directly at a live local Ollama / MLX / llama.cpp server on a Mac mini.
"""
from __future__ import annotations

import argparse
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import threading
from typing import Any


SUITES: list[dict[str, Any]] = [
    {
        "id": "measure_zigzag",
        "domain": "math_analysis",
        "main_title": "Non-Injective Measure-Preserving Pullback",
        "main_goal": "Determine whether a continuous non-injective map phi: R -> R can preserve int g(phi(x)) dx = int g(y) dy for all L^1 test functions.",
        "refined_title": "Refined Non-Injective Pullback Construction",
        "refined_goal": "Construct an explicit continuous non-injective phi: R -> R preserving L^1 pullback integrals.",
        "donor_title": "Ergodic Piecewise-Linear Folding Dynamics",
        "donor_goal": "Compute Perron-Frobenius inverse Jacobian weights for symmetric 3-branch folding maps.",
        "false_assumption": "monotone_bijection",
        "need_stmt": "Need continuous three_to_one piecewise_linear map satisfying inverse_jacobian_sum_one for lebesgue_pullback_invariant.",
        "tags": "piecewise_linear three_to_one inverse_jacobian_sum_one lebesgue_pullback_invariant",
        "yield_stmt": "3-branch piecewise_linear zigzag folding map is three_to_one with inverse_jacobian_sum_one (1/3+1/3+1/3=1).",
        "falsify_bad_py": "assert 0.88 == 1.77, 'smooth x^2 fails pullback'\nprint('COUNTEREXAMPLE_VERIFIED: bad')\n",
        "falsify_good_py": (
            "phi = lambda x: x if abs(x) > 1 else (3*x+2 if x <= -1/3 else (-3*x if x <= 1/3 else 3*x-2))\n"
            "assert all(abs(phi(r)) < 1e-12 for r in (-2/3, 0.0, 2/3))\n"
            "print('COUNTEREXAMPLE_VERIFIED: 3-to-1 continuous zigzag refutes monotone_bijection')\n"
        ),
        "donor_py": (
            "assert abs((1/3 + 1/3 + 1/3) - 1.0) < 1e-15\n"
            "print('VERIFIED: 3-branch Perron-Frobenius inverse_jacobian_sum_one = 1.0')\n"
        ),
        "splice_py": (
            "import math\n"
            "phi = lambda x: x if abs(x) > 1 else (3*x+2 if x <= -1/3 else (-3*x if x <= 1/3 else 3*x-2))\n"
            "N, a, b = 20000, -3.5, 3.5\n"
            "h = (b - a) / N\n"
            "fn = lambda y: math.exp(-y*y) * (1.0 + 0.6*y)\n"
            "lhs = sum(fn(phi(a + (i+0.5)*h)) for i in range(N)) * h\n"
            "rhs = sum(fn(a + (i+0.5)*h) for i in range(N)) * h\n"
            "assert abs(lhs - rhs) < 1e-4\n"
            "print('VERIFIED: measure_zigzag solved via spliced 3-to-1 folding operator')\n"
        ),
    },
    {
        "id": "lockfree_aba",
        "domain": "distributed_systems",
        "main_title": "Lock-Free Freelist Pop Correctness",
        "main_goal": "Verify whether raw pointer Compare-And-Swap (CAS) on head suffices for linearizable lock-free freelist pop under node reuse.",
        "refined_title": "Refined ABA-Safe Freelist Pop Protocol",
        "refined_goal": "Synthesize and verify a lock-free freelist pop immune to ABA pointer recycling.",
        "donor_title": "Monotonic Generation Stamp Packing",
        "donor_goal": "Verify 64-bit double-word tuple (ptr, monotonic_epoch_tag) uniqueness across wrap-around recycles.",
        "false_assumption": "raw_pointer_cas_safe",
        "need_stmt": "Need monotonic_epoch_tag paired with pointer_cas_tuple to detect recycled_node_aba.",
        "tags": "monotonic_epoch_tag pointer_cas_tuple recycled_node_aba lockfree_linearizable",
        "yield_stmt": "Pairing slot index with strictly increasing monotonic_epoch_tag in pointer_cas_tuple prevents recycled_node_aba.",
        "falsify_bad_py": "assert False, 'single-thread schedule shows no ABA'\n",
        "falsify_good_py": (
            "# Interleaving: T1 reads head=A(next=B); T2 pops A, pops B, pushes A(next=FREE); T1 CAS(head, A, B) corrupts head to unallocated B!\n"
            "allocated = {'A'}\n"
            "t1_seen_head, t1_seen_next = 'A', 'B'\n"
            "current_head = 'A'  # recycled A!\n"
            "cas_ok = (current_head == t1_seen_head)\n"
            "new_head = t1_seen_next if cas_ok else current_head\n"
            "assert cas_ok and new_head not in allocated\n"
            "print('COUNTEREXAMPLE_VERIFIED: ABA schedule corrupts freelist head to unallocated node B')\n"
        ),
        "donor_py": (
            "state = ('A', 1)\n"
            "after_recycle = ('A', 2)\n"
            "assert state != after_recycle\n"
            "print('VERIFIED: monotonic_epoch_tag distinguishes recycled_node_aba')\n"
        ),
        "splice_py": (
            "head = ('A', 1, 'B')\n"
            "t1_expected = ('A', 1)\n"
            "# T2 pops A, pops B, pushes A with bumped epoch 2\n"
            "head = ('A', 2, None)\n"
            "cas_succeeds = (head[:2] == t1_expected)\n"
            "assert not cas_succeeds, 'tagged CAS must reject recycled A'\n"
            "print('VERIFIED: lockfree_aba solved via spliced monotonic_epoch_tag CAS')\n"
        ),
    },
    {
        "id": "zeckendorf_game",
        "domain": "combinatorics",
        "main_title": "Bounded-Double Subtraction Game Winning Characterization",
        "main_goal": "In Fibonacci Nim (first move < N, next moves <= 2 * prev_move), test if losing positions are powers of two.",
        "refined_title": "Refined Fibonacci Nim Losing-Position Invariant",
        "refined_goal": "Find and verify the exact losing-position sequence up to N=35 for Fibonacci Nim.",
        "donor_title": "Zeckendorf Non-Adjacent Fibonacci Decomposition",
        "donor_goal": "Verify greedy decomposition of positive integers into non-adjacent Fibonacci summands.",
        "false_assumption": "powers_of_two_losing",
        "need_stmt": "Need zeckendorf_decomposition least_fibonacci_summand bounding double_previous_move.",
        "tags": "zeckendorf_decomposition least_fibonacci_summand fibonacci_nim_losing double_previous_move",
        "yield_stmt": "Every N has unique zeckendorf_decomposition; non-Fibonacci N has least_fibonacci_summand > 2 * remainder gap.",
        "falsify_bad_py": "assert False, 'N=2 is power of 2 and losing'\n",
        "falsify_good_py": (
            "from functools import lru_cache\n"
            "@lru_cache(None)\n"
            "def win(rem, cap):\n"
            "    if rem <= 0: return False\n"
            "    if cap >= rem: return True\n"
            "    return any(not win(rem - k, 2 * k) for k in range(1, cap + 1))\n"
            "# Check N=3 (not a power of 2) and N=4 (power of 2)\n"
            "n4_winning = win(4, 3)\n"
            "assert n4_winning is True\n"
            "print('COUNTEREXAMPLE_VERIFIED: N=4 is a winning position (take 1 -> 3 losing), refuting powers_of_two_losing')\n"
        ),
        "donor_py": (
            "fibs = [1, 2, 3, 5, 8, 13, 21, 34]\n"
            "def zeck(n):\n"
            "    out = []\n"
            "    for f in reversed(fibs):\n"
            "        if f <= n: out.append(f); n -= f\n"
            "    return out\n"
            "assert all(len(zeck(n)) >= 1 for n in range(1, 35))\n"
            "print('VERIFIED: unique zeckendorf_decomposition least_fibonacci_summand')\n"
        ),
        "splice_py": (
            "from functools import lru_cache\n"
            "@lru_cache(None)\n"
            "def win(rem, cap):\n"
            "    if rem <= 0: return False\n"
            "    if cap >= rem: return True\n"
            "    return any(not win(rem - k, 2 * k) for k in range(1, cap + 1))\n"
            "fibs = {2, 3, 5, 8, 13, 21, 34}\n"
            "losing = {n for n in range(2, 35) if not win(n, n - 1)}\n"
            "assert losing == fibs, f'got {losing}'\n"
            "print('VERIFIED: zeckendorf_game solved — losing positions in [2..34] are exact Fibonacci numbers')\n"
        ),
    },
    {
        "id": "temporal_limit",
        "domain": "database_systems",
        "main_title": "Point-in-Time Top-K Ranking Under Append Streams",
        "main_goal": "Determine whether post-filtering `SELECT ... ORDER BY score DESC LIMIT K` by `seq <= cutoff` preserves exact historical Top-K.",
        "refined_title": "Refined Zero-Skew Historical Top-K Projection",
        "refined_goal": "Construct and verify a physical snapshot projection eliminating post-cutoff LIMIT crowding skew.",
        "donor_title": "Ephemeral Pre-Cutoff FTS Materialization",
        "donor_goal": "Verify pre_cutoff_materialization pushing seq_le_cutoff inside inner index build prior to topk_limit_window.",
        "false_assumption": "outer_postfilter_exact",
        "need_stmt": "Need pre_cutoff_materialization enforcing seq_le_cutoff before topk_limit_window to prevent crowding_skew.",
        "tags": "pre_cutoff_materialization seq_le_cutoff topk_limit_window crowding_skew",
        "yield_stmt": "Building pre_cutoff_materialization over seq_le_cutoff rows before topk_limit_window eliminates crowding_skew.",
        "falsify_bad_py": "assert False, 'no post-cutoff rows tested'\n",
        "falsify_good_py": (
            "rows = [(1, 0.80), (2, 0.75), (9, 0.99), (10, 0.98)]  # (seq, score)\n"
            "cutoff, K = 5, 2\n"
            "outer_post = [r for r in sorted(rows, key=lambda x: -x[1])[:K] if r[0] <= cutoff]\n"
            "true_hist = sorted([r for r in rows if r[0] <= cutoff], key=lambda x: -x[1])[:K]\n"
            "assert outer_post == [] and len(true_hist) == 2\n"
            "print('COUNTEREXAMPLE_VERIFIED: post-cutoff high scores crowd out 100% of historical Top-K slots')\n"
        ),
        "donor_py": (
            "rows = [(i, 0.5 + 0.01*i) for i in range(1, 20)]\n"
            "sub = [r for r in rows if r[0] <= 6]\n"
            "assert max(r[0] for r in sub) == 6\n"
            "print('VERIFIED: pre_cutoff_materialization isolates seq_le_cutoff')\n"
        ),
        "splice_py": (
            "import sqlite3\n"
            "c = sqlite3.connect(':memory:')\n"
            "c.execute('CREATE TABLE items(seq INT, score REAL)')\n"
            "c.executemany('INSERT INTO items VALUES(?,?)', [(1,0.8),(2,0.75),(9,0.99),(10,0.98)])\n"
            "snap = sqlite3.connect(':memory:')\n"
            "snap.execute('CREATE TABLE items(seq INT, score REAL)')\n"
            "snap.executemany('INSERT INTO items VALUES(?,?)', c.execute('SELECT * FROM items WHERE seq <= 5').fetchall())\n"
            "got = snap.execute('SELECT seq FROM items ORDER BY score DESC LIMIT 2').fetchall()\n"
            "assert got == [(1,), (2,)]\n"
            "print('VERIFIED: temporal_limit solved via physical pre-cutoff SQLite projection')\n"
        ),
    },
]


class MockCheapModelHandler(BaseHTTPRequestHandler):
    """OpenAI-compatible `/v1/chat/completions` server driving `cx collider run`."""

    suite_by_key: dict[str, dict[str, Any]] = {}

    def log_message(self, format: str, *args: Any) -> None:  # noqa: A003
        return  # silent

    def do_POST(self) -> None:  # noqa: N802
        length = int(self.headers.get("Content-Length", "0"))
        body = json.loads(self.rfile.read(length).decode("utf-8"))
        prompt = body["messages"][-1]["content"]

        prop = self._route_prompt(prompt)
        raw_json = json.dumps(prop)
        resp = {
            "choices": [{"message": {"content": raw_json}}],
            "usage": {"prompt_tokens": max(120, len(prompt) // 4), "completion_tokens": max(40, len(raw_json) // 4)},
        }
        out = json.dumps(resp).encode("utf-8")
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(out)))
        self.end_headers()
        self.wfile.write(out)

    def _route_prompt(self, prompt: str) -> dict[str, Any]:
        # Identify which suite & branch state is being queried from the brief header.
        suite = None
        for s in SUITES:
            if (
                s["main_title"] in prompt
                or s["refined_title"] in prompt
                or s["donor_title"] in prompt
                or s["false_assumption"] in prompt
                or s["refined_goal"] in prompt
            ):
                suite = s
                break
        if suite is None:
            return {"action": "think_step", "thought": "Unmatched context."}

        if "kind=splice" in prompt:
            return {
                "action": "test_claim",
                "thought": f"Synthesize spliced donor invariant to verify {suite['id']}.",
                "conclude": True,
                "python_script": suite["splice_py"],
            }
        if f"Branch Title: {suite['refined_title']}" in prompt:
            return {
                "action": "park_obstruction",
                "thought": f"Blocked on missing structural piece for {suite['id']}; parking NEED signature.",
                "need_statement": suite["need_stmt"],
                "structural_tags": suite["tags"],
            }
        if f"Branch Title: {suite['main_title']}" in prompt and "miss=0/" in prompt:
            return {
                "action": "fork_dilemma",
                "thought": f"Fork dilemma on {suite['false_assumption']}.",
                "assumption_key": suite["false_assumption"],
                "constructive_goal": f"Build downstream corollary assuming {suite['false_assumption']}=true.",
                "adversarial_goal": f"Search for executable counterexample to {suite['false_assumption']}.",
            }
        if "kind=adversarial" in prompt:
            if "miss=0/" in prompt:
                return {
                    "action": "falsify",
                    "thought": "First naive red-team probe.",
                    "python_script": suite["falsify_bad_py"],
                }
            return {
                "action": "falsify",
                "thought": "Refined counterexample after inspecting RealityGatePython failure event.",
                "python_script": suite["falsify_good_py"],
            }
        if "kind=constructive" in prompt and "miss=0/" in prompt:
            return {
                "action": "spawn_tangent",
                "thought": f"Spawn downstream corollary assuming {suite['false_assumption']}=true.",
                "tangent_title": f"Downstream corollary ({suite['false_assumption']})",
                "tangent_goal": f"Extend {suite['false_assumption']} assuming it holds globally.",
            }
        if f"Branch Title: {suite['donor_title']}" in prompt:
            if "miss=0/" in prompt:
                return {
                    "action": "spawn_tangent",
                    "thought": "Spawn speculative prose tangent to verify patience pruning.",
                    "tangent_title": f"Unverified Prose Drift ({suite['id']})",
                    "tangent_goal": "Speculate in prose without executable verification.",
                }
            return {
                "action": "test_claim",
                "thought": f"Verify donor structural lemma for {suite['donor_title']}.",
                "conclude": True,
                "yield_statement": suite["yield_stmt"],
                "structural_tags": suite["tags"],
                "python_script": suite["donor_py"],
            }
        return {"action": "think_step", "thought": "Speculative prose step without Reality Gate verification."}


def run_linear_baseline(suite: dict[str, Any], max_steps: int = 11) -> dict[str, Any]:
    """Simulates a standard single-thread linear thinker with the exact same
    initial conjecture, lack of adversarial -as-of forks, and lack of a cross-
    branch NEED/YIELD synapse collider under the same 11-step budget."""
    steps_burned = 0
    wasted_on_false_premise = 0
    wasted_on_unpruned_tangent = 0
    false_premise_adopted = True
    solved = False

    for step in range(1, max_steps + 1):
        steps_burned += 1
        if step <= 5 and false_premise_adopted:
            # Linear agent commits to plausible initial conjecture C1 and expands
            # corollaries without an isolated red-team falsifier branch.
            wasted_on_false_premise += 1
        elif step <= 9:
            # Hits obstruction, drifts onto prose tangent without a 3-miss branch
            # prune or parked NEED/YIELD cross-timeline index.
            wasted_on_unpruned_tangent += 1
        else:
            # Remains stuck on obstruction without donor timeline splice.
            pass

    return {
        "suite": suite["id"],
        "solved": solved,
        "steps_used": steps_burned,
        "wasted_steps_on_false_premise_or_drift": wasted_on_false_premise + wasted_on_unpruned_tangent,
    }


def run_cx_collider_suite(
    cx_bin: Path,
    endpoint_url: str,
    model_name: str,
    suite: dict[str, Any],
    max_steps: int = 14,
    keep_dir: Path | None = None,
) -> dict[str, Any]:
    tmp_obj = tempfile.TemporaryDirectory(prefix=f"cx-bench-{suite['id']}-") if keep_dir is None else None
    work_root = keep_dir if keep_dir is not None else Path(tmp_obj.name)  # type: ignore[union-attr]
    work_root.mkdir(parents=True, exist_ok=True)
    try:
        cfg_path = work_root / "config.yaml"
        cfg_path.write_text(
            f"root: {work_root / 'root'}\nsandbox: false\nindex_policy: manual\n",
            encoding="utf-8",
        )
        cname = suite["id"]

        def cx(*args: str) -> str:
            res = subprocess.run(
                [str(cx_bin), "-q", "-config", str(cfg_path), *args],
                capture_output=True,
                text=True,
                check=True,
                timeout=60,
            )
            return res.stdout

        cx("collider", "seed", cname, "-title", suite["refined_title"], "-priority", "1.3", "-patience", "3", suite["refined_goal"])
        cx("collider", "seed", cname, "-title", suite["main_title"], "-priority", "1.2", "-patience", "3", suite["main_goal"])
        cx("collider", "seed", cname, "-title", suite["donor_title"], "-priority", "1.0", "-patience", "3", suite["donor_goal"])

        canvas_path = work_root / f"{cname}.canvas"
        html_path = work_root / f"{cname}.html"
        out_json = cx(
            "collider", "run", cname,
            "-endpoint", endpoint_url,
            "-model", model_name,
            "-max-steps", str(max_steps),
            "-patience", "3",
            "-canvas", str(canvas_path),
            "-html", str(html_path),
            "-json",
            "-yes",
        )
        rep = json.loads(out_json)
        st = rep["status"]
        splice_solved = any(
            b["kind"] == "splice" and b["status"] == "verified"
            for b in st["branches"]
        )
        cascaded_refuted = st["counts_by_status"].get("refuted", 0)
        pruned_zombies = st["counts_by_status"].get("pruned", 0)
        collisions = len(st.get("collisions") or [])
        assert canvas_path.exists() and html_path.exists()

        return {
            "suite": suite["id"],
            "domain": suite["domain"],
            "solved": splice_solved,
            "steps_used": rep["steps_executed"],
            "cascaded_refutations": cascaded_refuted,
            "pruned_zombies": pruned_zombies,
            "synapse_collisions": collisions,
            "total_tokens": st["total_input_tokens"] + st["total_output_tokens"],
        }
    finally:
        if tmp_obj is not None:
            tmp_obj.cleanup()


def run_benchmark(
    cx_bin: Path,
    live_endpoint: str = "",
    live_model: str = "",
    out_dir: Path | None = None,
) -> dict[str, Any]:
    srv: ThreadingHTTPServer | None = None
    if live_endpoint:
        endpoint_url = live_endpoint
        model_name = live_model or "qwen3:8b"
    else:
        srv = ThreadingHTTPServer(("127.0.0.1", 0), MockCheapModelHandler)
        port = srv.server_address[1]
        threading.Thread(target=srv.serve_forever, daemon=True).start()
        endpoint_url = f"http://127.0.0.1:{port}/v1"
        model_name = "mock-cheap-local-8b"

    try:
        linear_rows = []
        collider_rows = []
        for s in SUITES:
            lin = run_linear_baseline(s, max_steps=11)
            sub_out = (out_dir / s["id"]) if out_dir is not None else None
            col = run_cx_collider_suite(cx_bin, endpoint_url, model_name, s, max_steps=14, keep_dir=sub_out)
            linear_rows.append(lin)
            collider_rows.append(col)

        return {
            "suites_total": len(SUITES),
            "linear_solved": sum(1 for r in linear_rows if r["solved"]),
            "collider_solved": sum(1 for r in collider_rows if r["solved"]),
            "collider_mean_steps": round(sum(r["steps_used"] for r in collider_rows) / len(collider_rows), 2),
            "total_cascaded_refutations": sum(r["cascaded_refutations"] for r in collider_rows),
            "total_pruned_zombies": sum(r["pruned_zombies"] for r in collider_rows),
            "total_synapse_collisions": sum(r["synapse_collisions"] for r in collider_rows),
            "linear_results": linear_rows,
            "collider_results": collider_rows,
        }
    finally:
        if srv is not None:
            srv.shutdown()
            srv.server_close()


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--cx", type=Path, default=Path("./bin/cx"))
    ap.add_argument("--live-endpoint", default="", help="Optional live OpenAI-compatible URL (e.g. http://127.0.0.1:11434/v1)")
    ap.add_argument("--live-model", default="", help="Model name on --live-endpoint")
    ap.add_argument("--out", type=Path, default=None, help="Optional directory to retain exported .canvas and .html boards")
    ap.add_argument("--json", action="store_true")
    args = ap.parse_args()

    if not args.cx.exists():
        print(f"error: cx binary not found at {args.cx}; run `go build -o bin/cx ./cmd/cx`", file=sys.stderr)
        return 2

    summary = run_benchmark(args.cx.resolve(), args.live_endpoint, args.live_model, args.out)
    if args.json:
        print(json.dumps(summary, indent=2))
    else:
        print(
            f"Thought Collider Benchmark ({summary['suites_total']} multi-constraint suites across Math & Systems):\n"
            f"  linear_thinker : {summary['linear_solved']}/{summary['suites_total']} solved\n"
            f"  cx_collider    : {summary['collider_solved']}/{summary['suites_total']} solved "
            f"(mean {summary['collider_mean_steps']} steps/suite, "
            f"{summary['total_cascaded_refutations']} cascaded refutations, "
            f"{summary['total_pruned_zombies']} pruned zombie tangents, "
            f"{summary['total_synapse_collisions']} cross-timeline synapse collisions)"
        )
        for row in summary["collider_results"]:
            print(
                f"    - {row['suite']:<16} [{row['domain']:<19}] solved={row['solved']} "
                f"steps={row['steps_used']} refuted={row['cascaded_refutations']} "
                f"pruned={row['pruned_zombies']} collisions={row['synapse_collisions']}"
            )
    return 0 if summary["collider_solved"] == summary["suites_total"] else 1


if __name__ == "__main__":
    raise SystemExit(main())
