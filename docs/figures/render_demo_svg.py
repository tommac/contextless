#!/usr/bin/env python3
"""Render a crisp, Retina-sharp vector terminal card (SVG) of `./bin/cx demo`."""

from __future__ import annotations

import argparse
import html
from pathlib import Path
import subprocess


def colorize_line(line: str) -> str:
    esc = html.escape(line)
    if line.startswith("$ "):
        return f'<tspan fill="#38bdf8" font-weight="600">{esc[:2]}</tspan><tspan fill="#f8fafc" font-weight="600">{esc[2:]}</tspan>'
    if line.startswith("==="):
        return f'<tspan fill="#38bdf8" font-weight="700">{esc}</tspan>'
    if line[:3] in ("1. ", "2. ", "3. ", "4. "):
        return f'<tspan fill="#f8fafc" font-weight="700">{esc}</tspan>'
    if "[ACTIVE]" in line or "status=current" in line or "SHA-verified=true" in line:
        return f'<tspan fill="#34d399">{esc}</tspan>'
    if "[SUPERSEDED]" in line or "status=stale" in line or "- [superseded]" in line:
        return f'<tspan fill="#fbbf24">{esc}</tspan>'
    if line.startswith("- [active]"):
        return f'<tspan fill="#34d399">{esc}</tspan>'
    return f'<tspan fill="#cbd5e1">{esc}</tspan>'


def build_svg(lines: list[str]) -> str:
    width = 920
    line_h = 19
    pad_top = 54
    pad_bottom = 22
    height = pad_top + len(lines) * line_h + pad_bottom

    text_rows = []
    for idx, raw in enumerate(lines):
        y = pad_top + (idx + 1) * line_h - 4
        text_rows.append(
            f'  <text x="24" y="{y}" xml:space="preserve">{colorize_line(raw)}</text>'
        )

    body = "\n".join(text_rows)
    return f'''<svg xmlns="http://www.w3.org/2000/svg" width="{width}" height="{height}" viewBox="0 0 {width} {height}" role="img" aria-label="Terminal output of make demo showing ContextlessAI Context Query Planner, Living Answer invalidation, Typed Recall Verbs, and Key-Value Views">
  <rect width="{width}" height="{height}" rx="12" fill="#0f172a" stroke="#1e293b" stroke-width="1.5"/>
  <rect width="{width}" height="38" rx="12" fill="#1e293b"/>
  <rect y="26" width="{width}" height="12" fill="#1e293b"/>
  <circle cx="22" cy="19" r="6" fill="#ef4444"/>
  <circle cx="42" cy="19" r="6" fill="#f59e0b"/>
  <circle cx="62" cy="19" r="6" fill="#10b981"/>
  <text x="{width // 2}" y="23" text-anchor="middle" fill="#94a3b8" font-family="ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace" font-size="12">cx demo: deterministic, no API keys</text>
  <g font-family="ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace" font-size="12.2">
{body}
  </g>
</svg>
'''


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--cx", type=Path, default=Path("./bin/cx"))
    p.add_argument("--out", type=Path, default=Path("docs/figures/make-demo.svg"))
    args = p.parse_args()

    res = subprocess.run([str(args.cx), "demo"], capture_output=True, text=True, check=True)
    raw_lines = ["$ make demo"]
    for ln in res.stdout.rstrip().splitlines():
        if len(ln) > 106:
            ln = ln[:105] + "…"
        raw_lines.append(ln)

    args.out.parent.mkdir(parents=True, exist_ok=True)
    args.out.write_text(build_svg(raw_lines), encoding="utf-8")


if __name__ == "__main__":
    main()
