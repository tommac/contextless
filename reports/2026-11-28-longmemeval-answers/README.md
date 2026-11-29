# LongMemEval-S answer test, stage 1 of 2 (2026-11-28)

This is the first answer test on public data. The engine ran end to end. Its own indexer (`cx index`, `atlas: on`) wrote the cards and notes, `cx` built the packets, one model answered, and the benchmark's own judge scored the answers. Everything a reader needs to check it is in this folder except the dataset, which is downloaded from its pinned release.

**Status.** The rule ([rule.md](rule.md)) was fixed on 2026-11-26, before any answer existed. It decides its two tests on all 500 questions. This stage covers 100 of them, so everything below is described, not decided. Stage 2 (the other 400) starts after 2026-12-02.

**Result in one line.** With a Claude Opus 5.5 reader, every arm that sees the conversation scores 0.96 to 1.00. The arms differ on 1 to 4 questions of 100, too few for either test to decide anything, even at 500.

## What ran

- **Data.** LongMemEval-S, cleaned release, revision `98d7416` (SHA-256 checked by the scripts). Each question has its own history of about 490 messages, roughly 122,000 tokens. Stage 1 is 100 questions in proportion to question type, chosen by the SHA-256 of the question id ([scripts/stages.py](scripts/stages.py), split in [results/stages.json](results/stages.json)). 8 of the 100 are abstention questions.
- **Indexer.** `cx index` with `atlas: on` and batches of up to 120 turns, on Claude Haiku 5.5 at low effort ([configs/index.yaml](configs/index.yaml)). An earlier start on Kimi hit its usage limit after 2 histories; those workspaces were set aside and every history was indexed again from scratch on Haiku, before any engine-arm answer existed.
- **Reader.** Claude Opus 5.5 at medium effort, one call per question and arm, each in its own agent ([scripts/answer-lme.js](scripts/answer-lme.js)). Every message is "Current date: <question date>" followed by the question. Answers are at most 150 words.
- **Judge.** The prompt templates of upstream `evaluate_qa.py` at revision `9e0b455`, read from that file rather than retyped, on `gpt-4o-2024-08-06` at temperature 0 with at most 10 tokens. An answer is correct when the reply contains "yes". The judge sees the question, the reference and the answer, never the arm ([scripts/judge.py](scripts/judge.py)).
- **Audit.** Every reader transcript was checked for tool use beyond its own packet file and its one request ([scripts/audit.py](scripts/audit.py)). Flagged answers are dropped from the official scores, and the scores with them kept are reported too.

## Arms

| Arm | What the reader was given | Mean packet tokens before the request |
|---|---|---:|
| `none` | The question only. A floor, not a test | |
| `full` | The whole history, every session with its date, word for word | about 122,000 |
| `livenomap` | The engine's packet with `atlas: off` (cards, recent turns, 8,000 tokens of ranked paragraphs), then one recall request | 40,862 |
| `livemap` | The same engine with the map of the indexer's checked notes, then one recall request | 44,559 |
| `livebig` | `atlas: off` with the paragraph budget raised per question until the packet is within 3 percent of that question's `livemap` packet, or until search runs out of matching paragraphs ([budgets](configs/livebig-relevant-tokens-stage1.json)) | 44,106 |

A recall request names paragraph ids, up to 5 searches, or both, and goes through the engine's own recall path (`cx packet -pull -ask`, read-only, [scripts/ask.py](scripts/ask.py)). The reader may skip it when the packet already holds the answer.

## Results

| Arm | n (flagged dropped) | Accuracy | Accuracy, all 100 kept |
|---|---:|---:|---:|
| `none` | 100 | 0.120 | 0.120 |
| `full` | 100 | 0.960 | 0.960 |
| `livebig` | 92 | 0.978 | 0.980 |
| `livenomap` | 92 | 0.989 | 0.990 |
| `livemap` | 94 | 1.000 | 0.990 |

Every arm got all 8 abstention questions right. The `none` arm's other 4 correct answers were 3 single-session-assistant questions and 1 single-session-user question that general knowledge can answer.

The rule's two tests, each a two-sided exact McNemar test with Holm adjustment across the two, on stage 1 alone:

| Test | Discordant questions | Difference (95% interval) | Holm p |
|---|---|---|---:|
| T1, `livemap` against `livenomap` | 1 to 0 | +0.011 (+0.000 to +0.034) | 1 |
| T2, `livemap` against `livebig` | 2 to 0 | +0.023 (+0.000 to +0.057) | 1 |
| T1, all answers kept | 1 to 1 | +0.000 (-0.030 to +0.030) | 1 |
| T2, all answers kept | 2 to 1 | +0.010 (-0.020 to +0.050) | 1 |

Both are inconclusive. Stage 1 would also fail one of the rule's trust conditions: the audit dropped 8 percent of the `livenomap` and `livebig` answers, above the 5 percent allowed. The other three held: `none` scored at most 0.15, every judged row reports `gpt-4o-2024-08-06`, and indexing failed for no history.

Described only, against the whole history: `livemap` +0.032 (+0.000 to +0.074) and `livenomap` +0.033 (+0.000 to +0.076), both "level with full" by the rule's definition. Accuracy by question type:

| Type | n | `none` | `livenomap` | `livebig` | `livemap` | `full` |
|---|---:|---:|---:|---:|---:|---:|
| knowledge-update | 16 | 0.188 | 1.000 | 1.000 | 1.000 | 0.875 |
| multi-session | 26 | 0.077 | 0.958 | 0.923 | 1.000 | 0.923 |
| single-session-assistant | 11 | 0.273 | 1.000 | 1.000 | 1.000 | 1.000 |
| single-session-preference | 6 | 0.000 | 1.000 | 1.000 | 1.000 | 1.000 |
| single-session-user | 14 | 0.214 | 1.000 | 1.000 | 1.000 | 1.000 |
| temporal-reasoning | 27 | 0.037 | 1.000 | 1.000 | 1.000 | 1.000 |

(Flagged answers dropped. The full output is [results/stage1-analysis.txt](results/stage1-analysis.txt), and with every answer kept [results/stage1-analysis-kept.txt](results/stage1-analysis-kept.txt).)

## Where answers were wrong

Seven answers to five questions were judged wrong:

- `full` missed 4: two knowledge-update questions (`07741c45`, `06db6396`) and two multi-session questions (`7405e8b1`, `0a995998`).
- `livenomap` missed 1 (`7405e8b1`) and `livebig` missed 2 (`7405e8b1`, `6456829e`), all multi-session.
- `livemap` missed none of its kept answers. Its one wrong answer (`gpt4_7f6b06db`, temporal reasoning) was among the flagged ones: most of it was written by a different model after a fallback, not the declared reader.

`7405e8b1` asks for a comparison across sessions. It was missed by the whole history and by both engine arms without the map, and answered by the arm with it. One question is an anecdote, not evidence.

## Reading

The benchmark is at its ceiling for this reader. When every arm that sees the conversation scores between 0.96 and 1.00, the tests have almost nothing to count: here 1 to 4 discordant questions per pair. Scaled to 500 that is about 5 to 20. With 20, an exact test after the Holm adjustment needs at least 16 to fall the same way. With 5, no split is enough. Stage 2 will run anyway, because the rule says the tests are decided on all 500, but it is not expected to separate the map from the map-off packet or from a packet of the same size.

What stage 1 does show:

- The engine's packets, about 41,000 to 46,000 tokens with the request, did at least as well as the whole history at about 122,000. The whole history missed 4, the engine without the map 1, the engine with it none of its kept answers.
- The indexer wrote usable notes on someone else's data at scale. That had not been tested before: in the two earlier answer tests the notes came from separate writers.
- Nothing here repeats the earlier gap between the map packet and the map-off packet (+0.175 on 120 private questions). That gap cannot appear when both are near 1.00.

To separate the arms in public, the questions have to be harder for the reader than LongMemEval-S is for Opus 5.5: longer histories, questions whose evidence is spread more thinly, or a weaker reader. The README's [limits](../../README.md#limits-of-the-evidence) still apply.

## Indexing and requests

| | |
|---|---|
| Histories indexed | 100 of 100, none failed |
| Turns, all with a card | 49,415 (443 to 616 per history) |
| Notes written | 8,665 (median 86.5 per history, range 48 to 141) |
| Indexer calls | 466 (2 to 6 per history, median 5) |
| Indexing time per history | median 498 s (122 to 755 s), four histories at a time |
| Judge | 500 calls, about 114,000 prompt tokens |

| Arm | Requests made | With searches | With ids | Mean tokens put back |
|---|---:|---:|---:|---:|
| `livemap` | 47 of 100 | 46 | 40 | 3,464 |
| `livebig` | 44 of 100 | 44 | 24 | 2,579 |
| `livenomap` | 32 of 100 | 31 | 17 | 2,884 |

Readers with the map asked for paragraphs by id more often (40 against 17 and 24), which is what the map is for. Per-question packet sizes, packet parts, and every request with what it put back are in [results/stage1-packets.jsonl](results/stage1-packets.jsonl).

Reader tokens were not metered per call. The 500 reader calls and the indexing together used most of one week of the author's Claude subscription quota, which is why stage 2 waits for the weekly reset and leaves out the `full` arm. The rule's [stage 2 plan](rule.md) records that decision. Neither test uses `full`.

## The audit

21 of the 300 engine-arm readers ran `grep`, `sed` or `tail` on their own packet file instead of reading it with the Read tool, which the prompt forbids. None of them looked at anything except its own packet and its request, so they saw no more than the others, but the rule drops them. One more answer was written mostly by a different model after a fallback. The 22 are listed with the command that flagged them in [results/stage1-flagged.json](results/stage1-flagged.json). Stage 2 uses the same prompts unchanged, as the rule requires, so the same thing may happen there.

## Files

| Path | What it is |
|---|---|
| [rule.md](rule.md) | The fixed rule, with every dated note added after it, as it stood when this was written |
| `scripts/` | Everything that built, ran, audited and scored the test |
| `configs/` | The indexer and packet configs. `EXP` stands for the working directory |
| [results/stages.json](results/stages.json) | Which questions are in which stage |
| [results/stage1-hypotheses-all.jsonl](results/stage1-hypotheses-all.jsonl) | All 500 stage-1 answers, keyed `arm\|question id` |
| [results/stage1-labels.jsonl](results/stage1-labels.jsonl) | The judge's reply, label, model and token use for each |
| [results/stage1-flagged.json](results/stage1-flagged.json) | The 22 answers the audit dropped |
| [results/stage1-analysis.json](results/stage1-analysis.json) | The scores and tests as `analyze.py` computed them |
| [results/stage1-index-runs.jsonl](results/stage1-index-runs.jsonl) | Indexing per history: time, turns, cards, notes, calls |
| [results/stage1-packets.jsonl](results/stage1-packets.jsonl) | Packet sizes and parts per question and arm, and each request |

The reader transcripts are not included. They are long and repeat the packets, which anyone can rebuild.

## Rerunning it

The packets were built by `cx` from the engine source of this repository's first commit, `82cfe6a`. Later commits changed packet code, so build from that commit to get the same packets. The scripts expect one working directory `W` holding `scripts/`, `configs/`, the `cx` binary, and the dataset under `download/data/`. Replace `EXP` in `configs/index.yaml` with `W`.

```sh
python3 -I W/scripts/build_ws.py W/download/data/longmemeval_s_cleaned.json W/work   # import files and questions, no gold fields
python3 -I W/scripts/stages.py W/download/data/longmemeval_s_cleaned.json W/work/stages.json
python3 -I W/scripts/build_full.py W/download/data/longmemeval_s_cleaned.json W/work/full
python3 -I W/scripts/index_all.py stage1 4                                         # model calls: the Haiku indexer
python3 -I W/scripts/build_live.py <stage-1 question ids>                          # the three engine packets per question
```

The answers ran as a Claude Code workflow (`answer-lme.js`), with `args` of the form `{ root, ask, arms, questions: [{ qid, message }], answerModel, effort }`, where `ask` is the command that runs `ask.py`. Any harness that gives each reader the same prompt, the Read tool and that one command will do. Then audit the transcripts, collect the answers, judge and score:

```sh
python3 -I W/scripts/audit.py <transcript dir> --out flagged.json
python3 -I W/scripts/collect.py hypotheses.jsonl flagged.json <transcript dir>
python3 -I W/scripts/judge.py W/download/data/longmemeval_s_cleaned.json evaluate_qa.py.txt hypotheses.jsonl labels.jsonl   # needs an OpenAI key
python3 -I W/scripts/analyze.py labels.jsonl --flagged flagged.json --only stage1
```

`judge.py` reads the key from `~/.contextless/openai.key` or `OPENAI_API_KEY` and never prints it. `evaluate_qa.py.txt` is the upstream file at revision `9e0b455`, read as text and never run. To rescore the answers published here, skip to `judge.py` with [results/stage1-hypotheses-all.jsonl](results/stage1-hypotheses-all.jsonl).
