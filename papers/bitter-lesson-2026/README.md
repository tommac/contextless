# Beyond Raw Event Logs in Agent Memory (`papers/bitter-lesson-2026`)

Companion `TCB-2` technical manuscript and offline verification bundle for **ContextlessAI (`cx`)**, evaluating append-only turn-and-event ingestion (`events/events.jsonl`), physical `-as-of` read-only SQLite/FTS5 snapshot projections, deterministic clause-polarity state supersession (`key_history`), SHA-256 byte-span watched answer receipts, and zero-model 3-way-split compiler self-tuning (`cx evolve`) against real iterative `gpt-5.4-2026-03-05` rolling compaction and multi-step FTS5/SQL baselines across `880` cross-family blind-judged answers.

## Files in This Directory

- `manuscript.tex` — Canonical LaTeX manuscript source.
- `manuscript.pdf` — Compiled PDF (`tectonic --only-cached manuscript.tex`, zero overfull boxes).
- `manuscript.md` — Markdown conversion of `manuscript.tex` for plain-text inspection.
- `references.bib` — 23 machine-verified BibTeX references (`0` unresolved, `0` mismatch, `0` ghost DOIs).
- `verify_bitter_lesson.py` — Standalone read-only Python 3 `TCB-2` verification entrypoint (`--network=none`, `--read-only`, zero external packages, zero writes to disk).

## Verification Boundary

1. **Tier A — Container-Sandboxed Offline Python Replay (`TCB-2`, 0 network, 0 writes, 0 Go toolchain needed)**:
   ```sh
   python3 -I -B papers/bitter-lesson-2026/verify_bitter_lesson.py
   ```
   Or inside an isolated read-only Docker container matching certXiv's `container-sandbox`:
   ```sh
   docker run --rm --network=none --cap-drop=ALL --read-only \
     -v "$PWD:/work:ro" -w /work python:3.12-slim \
     python3 -I -B papers/bitter-lesson-2026/verify_bitter_lesson.py
   ```
   Independently reconstructs `Chronos-180` (`342` turns, `24` sessions, `60` L2 tool events, SHA-256 `ab8e22a339785938...`) and `Helios-120` (`120` turns, `6` sessions, `40` questions, SHA-256 `96b3e30b8efd7314...`), verifies `60 / 60 / 60` split disjointness, executes `:memory:` SQLite FTS5 (`porter unicode61`) + clause-polarity `key_history` + `-as-of` snapshot isolation + SHA-256 receipt invalidation checks, audits the 18-mutation `cx evolve` trajectory (`results/chronos_evolve_dev120.json`), re-scores all `880` raw reader outputs (`results/*_hypotheses.jsonl`), audits blinding hygiene across all `1,760` blind judge verdicts (`results/*_labels_kimi.jsonl`, `results/*_labels_gpt4o.jsonl`), and recomputes every accuracy cell, token mean, Cohen's $\kappa$, exact two-sided McNemar $p$-value, Holm–Bonferroni $p_{\text{adj}}$, and item/cluster 10,000-draw bootstrap 95% confidence interval reported in Tables 1–5.

2. **Tier B — Local Compiled Go Engine & Four-Pillar Suite (`$0`, no API keys)**:
   ```sh
   go build -o bin/cx ./cmd/cx
   go test -race ./...
   python3 examples/bitter-lesson-bench/study.py --cx ./bin/cx
   python3 examples/bitter-lesson-bench/evolve_bench.py --cx ./bin/cx
   ```

3. **Tier C — Live Frontier Model & Cross-Family Blind Judge Rerun**:
   ```sh
   python3 reports/2026-12-06-bitter-lesson-live-answers/scripts/run_live_eval.py \
     --cx ./bin/cx --yes-spend-credits
   ```
