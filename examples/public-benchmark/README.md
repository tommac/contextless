# Public Reproducible Answer & Compaction Benchmark (`Helios-120`)

This directory provides a **100% Apache-2.0 redistributable**, deterministic 120-turn (`~68,000`-token) multi-session systems engineering conversation and **40 questions** addressing `docs/ROADMAP.md` Public Release #5 and Atlas #1–#5.

**Read this first.** Gemini (Antigravity) wrote the conversation, the 40 questions, the Delta-Guard detector and this harness together, in the same sessions. The questions are not held out from the feature's design, and the offline counts below show that the engine reaches evidence its own author planted. A blind-judged live run made on 2026-12-06 is reported below, including a tie with real rolling compaction that falsified the heuristic simulation at this 6-session scale.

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
- **Zero-Overlap Silent Corrections (`8` questions)**: Later hotfix turns mutate `key=new_val` with **zero topic-word overlap** with the question. In the December 5 replay, `search_default` surfaced **6/8** and `atlas_full` surfaced **8/8** verbatim update spans in the initial packet. This comparison changes several retrieval settings together.
- **Unmapped Operational Turns (`8` questions)**: Turns with zero Atlas notes are surfaced **8/8** via `atlas_uncovered` fallback pointers (`40/40` total reachability).

## Live Blind-Judged Results (`2026-12-06`, [`reports/2026-12-06-bitter-lesson-live-answers/`](../../reports/2026-12-06-bitter-lesson-live-answers/README.md))

Executed across all `40` pre-registered questions (`280` answers across `7` arms) with `gpt-5.4-2026-03-05` as reader and two blind judges (`kimi-code/k3.1-pro-highspeed` cross-family + `gpt-4o-2024-08-06`, exact agreement `0.982`, Cohen's $\kappa = 0.945$):

- **`atlas_full` (`1.000`, `40/40`)**, **`$0`-write `cx_bitter_sql` (`0.975`, `39/40`, zero Atlas notes)**, and **repaired `tardigrade_sql` (`0.875`, `35/40`, `2.15` calls; 5-round `tardigrade_sql_r5` `0.825`, `33/40`)**: `tardigrade_sql` hit `8/8` on `exact_parameter`, `multi_hop_evolution`, `negated_trap`, and `unmapped_detail`, while missing `5/8` (`3/8` accuracy at both 2 and 5 tool rounds) on zero-overlap `silent_correction` (`7/8` for `cx_bitter_sql`, `8/8` for `atlas_full`; `cx_bitter_sql` vs. `tardigrade_sql` `4W / 0L`, $\Delta = +0.100$, $p_{\text{Holm}} = 0.375$, inconclusive at $N = 40$).
- **Falsified Compaction Expectation at 6-Session Scale**: Unlike the heuristic `compacted_sim` baseline (`14/40`), **real iterative `gpt-5.4` rolling compaction** (`4` windows, spending `24,615` write-time tokens to maintain a `~2,500`-token summary) retained **`40/40` (`1.000`)** on `Helios-120`'s 120-turn clean prose history (`0W / 0L` vs. `atlas_full`), before breaking down (`50/60 = 0.833`, `0/10` on zero-overlap supersessions, $p_{\text{Holm}} = 0.00391$) on the denser 24-session `Chronos-180` archive.

## Running or Auditing the Live Evaluation

```sh
# Offline $0 verification of committed live answers, blind labels, kappa & Holm p-values:
python3 reports/2026-12-06-bitter-lesson-live-answers/scripts/run_live_eval.py --verify-results

# Standalone single-arm live runner (requires --yes-spend-credits):
python3 examples/public-benchmark/study.py run-live \
  --cx ./bin/cx \
  --reader-profile claude/claude-opus-5-5/high \
  --judge-profile codex/gpt-6.1-sol/high \
  --out ./outputs/public-bench-live \
  --yes-spend-credits
```
