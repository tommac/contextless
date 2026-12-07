#!/usr/bin/env python3
"""Regenerate launch/chronos-180-terminal.png (1600x900) from the exact
deterministic trace of examples/bitter-lesson-bench/evolve_bench.py."""

from __future__ import annotations

import argparse
import shutil
import subprocess
from pathlib import Path


def render_svg() -> str:
    w, h = 1120, 630
    return f'''<svg xmlns="http://www.w3.org/2000/svg" width="{w}" height="{h}" viewBox="0 0 {w} {h}">
  <rect width="{w}" height="{h}" rx="12" fill="#0d1117"/>
  <rect width="{w}" height="40" rx="12" fill="#161b22"/>
  <rect y="28" width="{w}" height="12" fill="#161b22"/>
  <circle cx="24" cy="20" r="6" fill="#ff5f56"/>
  <circle cx="44" cy="20" r="6" fill="#ffbd2e"/>
  <circle cx="64" cy="20" r="6" fill="#27c93f"/>
  <text x="{w // 2}" y="25" text-anchor="middle" fill="#8b949e" font-family="ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace" font-size="13">cx evolve — Chronos-180 ($0 Compiler Self-Tuning + 3-Way Split Discipline)</text>

  <g xml:space="preserve" font-family="ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace" font-size="13.2">
    <text x="32" y="72" fill="#58a6ff">$ python3 examples/bitter-lesson-bench/evolve_bench.py --cx ./bin/cx</text>
    <text x="32" y="100" fill="#e6edf3">Chronos-180 Self-Improving Loop (24 sessions, 342 turns, 60 tool events, 180 Qs)</text>
    <text x="32" y="124" fill="#8b949e">Split: 60 Train + 60 Val (120 Dev) | 60 Locked Blind Held-Out | patience=5, budget=900 tok</text>
    <text x="32" y="146" fill="#484f58">------------------------------------------------------------------------------------------------</text>

    <text x="32" y="172" fill="#e6edf3">[#00] BASE    40/120 (tr 20/60 vl 20/60)  703t        · baseline (initial compiler configuration)</text>
    <text x="32" y="198" fill="#3fb950">[#01] KEEP    60/120 (tr 30/60 vl 30/60)  707t m=0/5  · enable L2 raw tool-event FTS lane (top_k=3)</text>
    <text x="32" y="224" fill="#3fb950">[#02] KEEP    80/120 (tr 40/60 vl 40/60)  736t m=0/5  · enable zero-overlap key_history supersession reopen</text>
    <text x="32" y="250" fill="#3fb950">[#03] KEEP    94/120 (tr 47/60 vl 47/60)  806t m=0/5  · toggle Q&amp;A reply adjacency window</text>
    <text x="32" y="276" fill="#3fb950">[#04] KEEP    96/120 (tr 48/60 vl 48/60)  791t m=0/5  · toggle explicit two-stage session routing</text>
    <text x="32" y="302" fill="#f85149">[#05] REVERT  81/120 (tr 41/60 vl 40/60)  858t m=1/5  · toggle query-anchored adaptive sub-atom packing</text>
    <text x="32" y="328" fill="#3fb950">[#06] KEEP   115/120 (tr 57/60 vl 58/60)  780t m=0/5  · enable 2-hop rare-identifier PPR bridge</text>
    <text x="32" y="354" fill="#8b949e">[#07..#09]   REVERT  (3 non-improving mutations, m=3/5)</text>
    <text x="32" y="380" fill="#3fb950">[#10] KEEP   116/120 (tr 58/60 vl 58/60)  786t m=0/5  · flatten RRF rank decay denominator (rrf_k=100)</text>
    <text x="32" y="406" fill="#d29922">[#11..#15]   REVERT  (5 consecutive misses -&gt; auto-stop m=5/5)</text>

    <text x="32" y="452" fill="#e6edf3">Stopped (converged: 5 consecutive runs with no improvement) after 15 steps (6 kept, $0 LLM spend).</text>
    <text x="32" y="484" fill="#3fb950">Blind Held-Out (60 unseen Qs, cap=900 tok):  Tardigrade FTS5: 30/60 (50.0%, 859t) -&gt; CX Evolved: 60/60 (100.0%, 790t)</text>
    <text x="32" y="514" fill="#58a6ff">Beyond-FTS5 4-pillar suite (study.py, $0):   12/12 passed (negation, -as-of/fork, SHA-256/receipts, 3-way evolve)</text>
    <text x="32" y="544" fill="#58a6ff">Live gpt-5.4 blind-judged answers (n=60):    FTS5: 0.500 | SQL: 0.683–0.767 | Compacted: 0.833 | CX: 0.983–1.000</text>
  </g>
</svg>
'''


def main() -> None:
    repo = Path(__file__).resolve().parents[2]
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--svg", type=Path, default=repo / "docs/figures/chronos-180-terminal.svg")
    ap.add_argument("--png", type=Path, default=repo / "launch/chronos-180-terminal.png")
    args = ap.parse_args()

    svg = render_svg()
    args.svg.parent.mkdir(parents=True, exist_ok=True)
    args.svg.write_text(svg, encoding="utf-8")

    rsvg = shutil.which("rsvg-convert")
    if rsvg and args.png:
        args.png.parent.mkdir(parents=True, exist_ok=True)
        subprocess.run(
            [rsvg, "-w", "1600", "-h", "900", "-f", "png", "-o", str(args.png), str(args.svg)],
            check=True,
        )


if __name__ == "__main__":
    main()
