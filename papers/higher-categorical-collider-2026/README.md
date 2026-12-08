# Beyond Reasoning Graphs: Relational 2-Cells, Sheaf Overlap Gluing, and Falsification Cascades (`papers/higher-categorical-collider-2026`)

Companion `TCB-2` technical manuscript and zero-write offline verification package for **ContextlessAI Thought Collider (`cx collider` v2)** — operationalizing 2D higher-categorical computational shapes (simplicial 2-horns $\Delta^2$ with quadratic $\binom{k}{2}$ Catalan-blowup deduplication, cubical 2-squares $\square$, globular parallel 2-cells $\mathbb{G}_2$, and local-to-global sheaf Čech overlap gluing $\mathcal{F}(\mathcal{U})$) in pure Go + SQLite + isolated `python3 -I -B` Reality Gate verification.

## Files in This Directory

- `manuscript.tex` — Canonical LaTeX manuscript source.
- `manuscript.pdf` — Compiled PDF (`tectonic --only-cached manuscript.tex`).
- `references.bib` — 20 machine-verified BibTeX references (`0` unresolved, `0` mismatch, `0` ghost DOIs).
- `results/macmini_self_improvement_trace.json` — Complete, path-sanitized archival trace of the live Apple M4 Mac mini `kimi-code/k3.1-pro` Recursive Self-Improvement showdown (Arm A 0D single-shot vs. Arm B 12-step 2D `cx collider`).
- `verify_higher_collider.py` — Standalone read-only Python 3 `TCB-2` verification entrypoint (`--network=none`, `--read-only`, zero external packages, zero disk writes).

## Verification Boundary

1. **Tier A — Container-Sandboxed Offline Python Replay (`TCB-2`, 0 network, 0 writes, 0 Go toolchain needed)**:
   ```sh
   python3 -I -B papers/higher-categorical-collider-2026/verify_higher_collider.py
   ```
   Or inside an isolated read-only Docker container matching certXiv's `container-sandbox`:
   ```sh
   docker run --rm --network=none --cap-drop=ALL --read-only \
     -v "$PWD:/work:ro" -w /work python:3.12-slim \
     python3 -I -B papers/higher-categorical-collider-2026/verify_higher_collider.py
   ```
   Extracts `colliderHyperSchema` verbatim from `internal/engine/collider_hyper.go` into `:memory:` SQLite; verifies `open_horns_v` quadratic $\binom{k}{2}$ bound ($1, 3, 6, 10, 15$ for $k = 2..6$, saving $42 \to 15$ at $k = 6$), `open_squares_v`, `open_globes_v`, `open_sheaf_covers_v`, and fixed-point functorial falsification; replays all `26` Reality Gate scripts across the 8-suite 3-way benchmark (`0/8` vs. `4/8` vs. `8/8`); and replays the archived Apple M4 `kimi-code/k3.1-pro` self-improvement run (`3/7` v0 vs. `0/7` raw 0D vs. `4/7` syntax-patched 0D vs. `7/7` self-discovered 2D v2).

2. **Tier B — Local Compiled Go Engine & 3-Way Suite (`$0`, no API keys)**:
   ```sh
   go test -race ./internal/engine -run TestCollider
   python3 examples/thought-collider/test_study.py
   ```
