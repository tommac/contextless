# Which answers change with a longer archive?

In a diagnostic run of the ContextlessAI ranker on public LoCoMo conversations, a short and a long archive each produced 13 correct answers out of 23. They produced correct answers on different questions. Opening the longer history recovered six answers and lost six. An independent blind inspection of six reversals found that the reference detail appeared in the winning packet in every case. Each losing reader answered “unknown.”

| Recorded paired verdicts | Both correct | Short only | Long only | Both wrong |
|---|---:|---:|---:|---:|
| LongMemOS, released LongMemEval-S and M, 500 matched questions | 448 | 29 | 14 | 9 |
| ContextlessAI, coverage-enriched LoCoMo slice, 23 matched questions | 7 | 6 | 6 | 4 |
| ContextlessAI, four further questions per dialogue, 40 matched questions | 12 | 0 | 6 | 22 |
| ContextlessAI, eight fresh questions per dialogue outside the screened pool, 80 matched questions | 29 | 1 | 10 | 40 |

In a separate follow-up with selection independent of packet coverage among the remaining eligible questions, the longer archive gained six answers across three dialogues. The original sample had consumed all five known short-only annotated-turn cases. The panels stay separate. [Follow-up protocol, uncertainty and misses](confirmation/README.md)

The final 80-question panel excluded all 160 previously screened IDs before ranking. Full history answered 39 correctly versus 30 under the short archive. All ten gains retrieved a source outside the short archive, and the one loss displaced an available source. [Fresh sample, uncertainty and evidence review](fresh/README.md)

The vendor and project rows describe different readers, judges and datasets.

## What the reader actually received

The ContextlessAI Go fused atom ranker searched either the last half of each LoCoMo conversation (rounded up) or its full history. Both arms could return four excerpts in 2,400 UTF-8 bytes including dates, turn IDs and speaker names. Starting from 16 questions per dialogue across all 10 dialogues, we deliberately sampled by whether each packet contained the annotated turn. Gold annotations determined the diagnostic **sample**, while the ranker saw only dialogue and question. The initial 160 cases yielded 50 with the turn in both packets, 5 in the short packet only, 35 in the long only and 70 in neither. The frozen rule selected six per group where available. This enrichment prevents interpreting 12 flips in 23 cases as a flip rate for the full benchmark.

| Annotated turn in selected packets | Selected cases | Both correct | Short only | Long only | Both wrong |
|---|---:|---:|---:|---:|---:|
| Both | 6 | 6 | 0 | 0 | 0 |
| Short only | 5 | 0 | 5 | 0 | 0 |
| Long only | 6 | 0 | 0 | 6 | 0 |
| Neither | 6 | 1 | 1 | 0 | 4 |

Each reader input was frozen before generating answers. GPT-6.1 Sol at high effort answered 46 cells across 12 tool-free batches. A batch contained at most one question per dialogue. Claude Opus 5.5 at high effort graded each answer against its reference in 12 fresh batches, without passages or condition labels. Four additional independent Claude sessions received the exact packets for three hash-selected short-only and three long-only cases, also without arm names or verdicts. These are repeated sessions of the same judge family. The two archive lengths intentionally differ in which facts exist. All results concern these conversation histories and this four-excerpt policy.

- On `conv-48:176`, a short-archive packet supplied the retreat participant's reply in `D27:4` and follow-up in `D27:5`. Adding older sessions pushed that evidence out. The resulting packet still included a question about the retreat, and the reader abstained.
- On `conv-49:17`, the full archive retrieved Sam's July 27, 2023 statement referring to the previous Friday, `D4:1`. The reader resolved the date as July 21. The shorter archive began too late to include that statement.
- In two cases a reader matched the reference even without the annotated turn in its packet. A binary check for an annotated source and a judgment of the answer measure different outcomes.

Accepted provider telemetry (input/output tokens) was 83,678/953 for answering, 12,735/1,787 for accuracy grading and 7,778/1,735 for the evidence audit. A sandboxed launch could not reach the provider and produced no accepted answers. Token totals cover the successful batches. The stored responses, all request digests, paired flip IDs and audit decisions can be inspected offline. [Frozen method](protocol.md) · [Cases and span hashes](cases.json) · [Results and evidence reviews](recorded/report.json)

## Reproduce

From the repository root, use Python 3.9 or later. Rebuilding rankings also needs the project's Go toolchain and dependencies. The first download supplies a pinned, public copy of LoCoMo. Both replays verify their inputs.

```sh
study=docs/experiments/answer_pairs
work=$(mktemp -d)
curl -fsSL https://raw.githubusercontent.com/snap-research/locomo/3eb6f2c585f5e1699204e3c3bdf7adc5c28cb376/data/locomo10.json -o "$work/locomo10.json"
python3 "$study/pilot.py" "$work/locomo10.json" "$study/recorded"
python3 "$study/locomo.py" "$work/locomo10.json" "$work/cases.json"
cmp "$work/cases.json" "$study/cases.json"
curl -fsSL https://raw.githubusercontent.com/LongmemOS/longmemos-benchmarks/167847b203d0f74084ad016133f76a0124ed9a3c/public-audit-kit/longmemeval/predictions_and_judgments.sanitized.jsonl -o "$work/vendor.jsonl"
python3 "$study/pairs.py" vendor "$work/vendor.jsonl" > "$work/vendor-pairs.json"
cmp "$work/vendor-pairs.json" "$study/vendor.json"
python3 -m unittest discover -s "$study"
```

The LoCoMo replay reconstructs each final passage from its native turn and UTF-8 byte bounds, verifies the exact reader bytes, recomputes the blind request digests and verifies the saved responses and report. To inspect a fresh model run, repeat the pilot command with a new empty records directory and `--live`. It uses the study's explicitly pinned subscription adapter. Offline replay makes no model calls.

The vendor calculation checks the released file's SHA-256 and validates all 1,000 verdicts before joining the two sets of 500 IDs. LongMemOS released sanitized predictions and the earlier judge's verdicts. It did not release each reader's exact evidence or an executable reproduction of retrieval and inference. Both directions are enumerated in [the recount](vendor.json). [Vendor release](https://github.com/LongmemOS/longmemos-benchmarks/releases/tag/v2.0.5-audit-20261127) · [Benchmark submission](https://github.com/xiaowu0162/LongMemEval/issues/60)

## Report future ContextlessAI comparisons

Supply the scored hypothesis JSONL files written by the upstream LongMemEval judge. The report rejects duplicated IDs, differing ID sets, mixed judge models and non-Boolean verdicts. Supply the expected question file to identify questions left unjudged in both arms. A local blind audit can join those verdicts to the original ContextlessAI cell files. It checks that the answer matches the graded hypothesis and validates the saved evidence's SHA-256 and UTF-8 byte count. Old cells without saved evidence are marked unavailable. The full candidate pool cannot tell a reviewer what the reader received.

```sh
python3 docs/experiments/answer_pairs/pairs.py native \
  "$left/hypotheses.jsonl.eval-results-gpt-4o" "$right/hypotheses.jsonl.eval-results-gpt-4o" \
  --left-cells "$left" --right-cells "$right" --questions "$dataset" \
  --audit-out "$work/blind-audit" --per-direction 3
```

Give the reviewer only `review.json`. Keep the generated `private-key.json` for unblinding afterward. Both files can contain benchmark-derived material. For private runs keep them local.

The LoCoMo corpus is by Maharana et al. (ACL 2024). The addresses, recorded answers, reviews and measurements derived from it in this directory retain **CC BY-NC 4.0** terms. The packet text is rebuilt locally from the upstream corpus. [Source and license](https://github.com/snap-research/locomo/blob/3eb6f2c585f5e1699204e3c3bdf7adc5c28cb376/LICENSE.txt) · [Paper](https://aclanthology.org/2024.acl-long.747/)
