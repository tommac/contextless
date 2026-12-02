# Does searching the full archive help on 80 fresh questions?

Searching the full history raised answers judged correct from **30/80 (37.5%) to 39/80 (48.75%)** with the same four-excerpt allowance. Ten questions became correct and one became wrong. The net gain was **11.25 percentage points** (95% paired whole-dialogue bootstrap interval +2.5 to +20.0). Across all questions 13.75% changed correctness (7.5–21.25%). The full history gained across six dialogues, lost one answer in a seventh and tied on the other three.

The source-availability breakdown below is descriptive.

| Where the annotated turn exists | Both correct | Short only | Long only | Both wrong | Total |
|---|---:|---:|---:|---:|---:|
| Both archives | 28 | 1 | 0 | 15 | 44 |
| Only the full archive | 1 | 0 | 10 | 25 | 36 |
| All questions | 29 | 1 | 10 | 40 | 80 |

Every full-history gain retrieved an annotated turn from before the short archive's cutoff. Among the 44 questions whose annotated source was available to both rankers, the short archive answered 29 correctly and the full archive answered 28. Where only the full archive held the annotated source, the short arm answered 1/36 correctly and the full arm answered 11/36. In the single short-only win, the September 17 turn about the previous day's free gardening class had been in the short packet. Older messages displaced it from the full packet. Five of the 40 questions missed by both readers still contained their annotated turn in the full packet.

Blind evidence review inspected both reader packets for the one short-only reversal and three of the ten long-only reversals. The reviewer found support for the reference in each winning packet, a supported winning answer, and an appropriate abstention in each losing packet. One successful answer combined a January statement about a festival performance “next month” with an early-February retrospective. The other full-history wins in the reviewed sample recovered a basketball goal and a training workshop.

The 80 questions were selected by hash before running the new rankings. Each of the ten public LoCoMo conversations contributed eight questions. All 160 previously screened questions and the eight reserved development cases were excluded. This panel contains 24 category-2 and 56 category-4 questions, each with one strict evidence annotation. All 80 had appeared in the project's earlier 1,533-question, model-free retrieval evaluation. The same dialogues underlie all three answer panels. [Locked IDs](panel.json) · [Prospective protocol](protocol.md) · [Earlier retrieval evaluation](../../locomo/README.md)

Both arms ran the same Go ranker. The short archive held the last half of sessions, rounded up. Median searchable history grew from 323.5 to 646 messages. Every reader packet contained four excerpts under the same 2,400-byte ceiling. Median reader packet size was 676 bytes in the short arm and 662 in the long arm. A tool-free GPT-6.1 Sol reader answered every packet, and fresh Claude Opus 5.5 sessions graded each answer against the reference without arm labels or passages. The evidence reviewer used fresh sessions of that same judge family, with the passages and no verdicts. Accepted provider telemetry (input/output tokens) was 278,131/3,444 across 40 reader batches, 43,109/4,372 across 41 accuracy batches and 4,655/1,362 across two audit batches.

One reader model generated one answer per cell, and one automated judge model graded it. The dialogue bootstrap describes the spread in this sample of ten conversations. The result is specific to this archive cut, these eligible question categories, retrieval policy and byte budget. The evidence annotations can omit alternative passages that establish an answer. [Per-case answers, verdicts and selected evidence reviews](recorded/report.json) · [Accepted model responses](recorded/batches.json) · [LoCoMo source, attribution and CC BY-NC 4.0 terms](../README.md)

## Replay

Use the pinned public LoCoMo data download in the [parent report](../README.md). The following commands replay the recorded answers, regenerate all source packets with the Go ranker, and recount the descriptive source and usage totals.

```sh
study=docs/experiments/answer_pairs
python3 "$study/pilot.py" "$work/locomo10.json" "$study/fresh/recorded" --fresh
python3 "$study/locomo.py" "$work/locomo10.json" "$work/fresh-cases.json" --fresh
cmp "$work/fresh-cases.json" "$study/fresh/cases.json"
python3 "$study/fresh_diagnostics.py" "$work/locomo10.json" "$study/fresh/recorded"
python3 -m unittest discover -s "$study"
```
