# Public Reproducible Answer & Compaction Benchmark (`Helios-120`)

This directory provides a **100% Apache-2.0 redistributable**, deterministic 120-turn (`~68,000`-token) multi-session systems engineering conversation and **40 questions** addressing `docs/ROADMAP.md` Public Release #5 and Atlas #1–#5.

**Read this first.** Gemini (Antigravity) wrote the conversation, the 40 questions, the Delta-Guard detector and this harness together, in the same sessions. The questions are not held out, and the offline counts below show that the engine reaches evidence its own author planted, not that it answers better. No live run has been made. (Note added on 2026-12-02, when this folder moved here from the private repository.)

Unlike third-party conversational benchmarks with non-commercial clauses, every byte in `Helios-120` is generated deterministically by `study.py` and can be rerun, audited, forked, and redistributed freely.

## Quickstart (Zero Model Calls, \$0 Spend)

```sh
go build -o bin/cx ./cmd/cx
python3 -m unittest discover -s examples/public-benchmark
python3 examples/public-benchmark/study.py verify-offline --cx ./bin/cx
```

### Offline Evidence Reachability (`40` Questions)

`verify-offline` imports the 120-turn transcript and baseline Atlas notes into an isolated workspace and measures whether the authoritative ground-truth turn (`gold_turns`) is surfaced in the compiled packet across three deterministic arms:

- **`compacted_sim`**: Rolling 30-turn chunked summarization + 8-turn verbatim recent tail.
- **`search_default`**: Default lexical/value atom retrieval (`atlas: off`, `8,000` relevant tokens).
- **`atlas_full`**: `Atlas` + `Delta-Guard` silent-correction detector + `atlas_uncovered` fallback lines + `AdaptivePack` + `SessionRoute`.

Key diagnostic properties verified in CI:
- **Zero-Overlap Silent Corrections (`8` questions)**: Later hotfix turns mutate `key=new_val` with **zero topic-word overlap** with the question. `search_default` misses them (`0/8`), whereas `Delta-Guard` flags `[newer update candidate in tNNNNNN: verify]` and auto-reopens **8/8** verbatim update spans in the initial packet.
- **Unmapped Operational Turns (`8` questions)**: Turns with zero Atlas notes are surfaced **8/8** via `atlas_uncovered` fallback pointers (`40/40` total reachability).

## Running the Live Model Evaluation (Requires `--yes-spend-credits`)

See [protocol.md](protocol.md) for the pre-registered pass rules and arm definitions before running live model calls:

```sh
python3 examples/public-benchmark/study.py run-live \
  --cx ./bin/cx \
  --reader-profile claude/claude-opus-5-5/high \
  --judge-profile codex/gpt-6.1-sol/high \
  --out ./outputs/public-bench-live \
  --yes-spend-credits
```
