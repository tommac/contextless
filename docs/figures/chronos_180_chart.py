#!/usr/bin/env python3
"""Regenerate the Chronos-180 blind-judged answer accuracy chart (SVG + 1600x900 PNG)
directly from reports/2026-12-06-bitter-lesson-live-answers/results/analysis.json."""

from __future__ import annotations

import argparse
import html
import json
import shutil
import subprocess
from pathlib import Path


def render_svg(analysis: dict) -> str:
    c = analysis["chronos_180"]
    arms = c["arms"]

    rows_spec = [
        ("cx + live recall (post-evolve)", "cx_full", True),
        ("cx evolved (1 call, 900-tok cap)", "cx_evolved_900", True),
        ("Real gpt-5.4 rolling compaction", "compacted_llm", False),
        ("Tardigrade multi-step FTS5 + SQL (≤5 rds)", "tardigrade_sql_r5", False),
        ("Tardigrade multi-step FTS5 + SQL (≤2 rds)", "tardigrade_sql", False),
        ("Tardigrade 1-pass FTS5 (matched)", "tardigrade_fts5", False),
        ("cx baseline (pre-evolve, matched)", "cx_base_900", False),
        ("Question only (control)", "none", False),
    ]

    w, h = 1040, 585
    x0, bar_w = 365, 410
    rows = []
    for idx, (label, key, hi) in enumerate(rows_spec):
        a = arms[key]
        val = float(a["consensus_accuracy"])
        r_tok = f"{round(a['mean_input_tokens']):,}"
        w_tok = f"{a['write_input_tokens'] + a['write_output_tokens']:,}"
        y = 138 + idx * 44
        bw = max(0, int(round(bar_w * val)))
        fill = "#1d70e8" if hi else "#c4c3bb"
        weight = "600" if hi else "400"
        fg = "#111827" if hi else "#4b5563"
        bar_rect = f'<rect x="{x0}" y="{y - 16}" width="{bw}" height="22" rx="4" fill="{fill}"/>' if bw > 0 else ""
        rows.append(
            f'  <text x="{x0 - 14}" y="{y}" text-anchor="end" fill="{fg}" font-weight="{weight}" font-size="13.5">{html.escape(label)}</text>\n'
            f'  {bar_rect}\n'
            f'  <text x="{x0 + bw + 8}" y="{y}" fill="#111827" font-weight="{weight}" font-size="13.5">{val:.3f}</text>\n'
            f'  <text x="915" y="{y}" text-anchor="end" fill="{fg}" font-weight="{weight}" font-size="13.5">{r_tok}</text>\n'
            f'  <text x="1000" y="{y}" text-anchor="end" fill="{fg}" font-weight="{weight}" font-size="13.5">{w_tok}</text>'
        )

    grid = "\n".join(
        f'  <line x1="{x0 + int(bar_w * g)}" y1="112" x2="{x0 + int(bar_w * g)}" y2="466" stroke="#e5e7eb" stroke-width="1"/>'
        f'\n  <text x="{x0 + int(bar_w * g)}" y="486" text-anchor="middle" fill="#6b7280" font-size="12">{lbl}</text>'
        for g, lbl in [(0.0, "0"), (0.25, "0.25"), (0.50, "0.50"), (0.75, "0.75"), (1.0, "1.00")]
    )
    total_ans = int(c["total_answers"])
    kappa = float(c["cohens_kappa_kimi_vs_gpt4o"])
    body = "\n".join(rows)
    return f'''<svg xmlns="http://www.w3.org/2000/svg" width="{w}" height="{h}" viewBox="0 0 {w} {h}">
  <rect width="{w}" height="{h}" fill="#fcfcfb"/>
  <g font-family="-apple-system, BlinkMacSystemFont, 'Segoe UI', Helvetica, Arial, sans-serif">
    <text x="44" y="48" fill="#111827" font-size="24" font-weight="600">Multi-session agent memory: 24 sessions, 342 turns, 60 raw tool events</text>
    <text x="44" y="76" fill="#4b5563" font-size="14">Blind-judged answer accuracy on 60 locked held-out questions (Chronos-180, ~95,000 tokens).</text>
    <text x="{x0}" y="103" fill="#6b7280" font-size="12">blind-judged accuracy (n = 60)</text>
    <text x="915" y="103" text-anchor="end" fill="#6b7280" font-size="12">reader tok</text>
    <text x="1000" y="103" text-anchor="end" fill="#6b7280" font-size="12">write LLM tok</text>
{grid}
{body}
    <text x="44" y="522" fill="#6b7280" font-size="11.5">Reader: {html.escape(c["reader_model"])} across all arms. Blind judges: Moonshot Kimi K3.1-Pro (disjoint vendor) and gpt-4o (exact agreement {total_ans}/{total_ans}, kappa = {kappa:.3f}).</text>
    <text x="44" y="541" fill="#6b7280" font-size="11.5">Public Apache-2.0 synthetic engineering corpus; cx evolve tuned on 120 dev questions ($0 model spend, 3-way split). On 6-session Helios-120, rolling compaction tied at 1.000.</text>
    <text x="44" y="561" fill="#374151" font-size="11.5">github.com/tommac/contextless</text>
  </g>
</svg>
'''


def main() -> None:
    repo = Path(__file__).resolve().parents[2]
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument(
        "--analysis",
        type=Path,
        default=repo / "reports/2026-12-06-bitter-lesson-live-answers/results/analysis.json",
    )
    ap.add_argument("--svg", type=Path, default=repo / "docs/figures/chronos-180-chart.svg")
    ap.add_argument("--png", type=Path, default=repo / "launch/chronos-180-chart.png")
    args = ap.parse_args()

    analysis = json.loads(args.analysis.read_text(encoding="utf-8"))
    svg = render_svg(analysis)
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
