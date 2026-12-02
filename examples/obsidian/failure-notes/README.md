# Can a failed experiment help an agent design a better retrieval policy?

A note about a past failure helped the agent avoid a familiar mistake. Across 12 design briefs, replacing one of two success notes with a failure note reduced repeated mistakes by **16.25 percentage points**. It also reduced recovery of both required passages by **1.78 points**. The protocol required at least five points fewer mistakes with no loss of recovery. These notes missed that threshold. [Frozen protocol](protocol.md) · [All designs and reader usage](run.json) · [Results by brief](results.json)

| Information given to the designer or fixed selection rule | Both passages recovered | Repeated mistake on misleading queries |
|---|---:|---:|
| One success and one failure | 63.76% | 23.43% |
| Two successes, one shared with the first condition | 65.54% | 39.68% |
| No notes | 64.45% | 25.29% |
| Literal text search | 43.75% | 12.19% |
| Brief's specialist ranking alone | 26.48% | 96.60% |
| Five rankings combined with equal weights | **74.83%** | 19.75% |

The strongest complete-set score came from a fixed rule that weighted literal text, session, adjacent replies, numeric matches and recency equally. All 72 generated designs passed the easier requirement of recovering more complete sets than text search and making fewer repeated mistakes than the specialist alone. For example, the session-routing failure note brought errors down from 62.65% to 23.37% while recovery fell from 60.76% to 57.64%. With the recency notes, errors rose from 7.28% to 8.47%. [Results by family](results.json)

The no-note control explains much of the 16.25-point contrast. Two successes increased repeated mistakes by 14.40 points compared with no notes. The mixed pair reduced them by only 1.85 points and lowered recovery by 0.69 points. An arm containing the shared success alone would isolate the value of adding each second card.

## What the agent had to do

Each brief required an executable rule for selecting three, four or five passages from ranked candidates. For example, an oral-history editor needed both a reminiscence and its corroborating entry. A session can supply both, or it can fill the budget with similar statements from the wrong interview. On 96 unseen synthetic queries per brief the simulator knew the two required sources. On a misleading query, selecting the specialist's tempting wrong passage while missing a required source counted as a repeated mistake. Every design for the same brief encountered the same queries. [Design briefs](briefs.json) · [Simulator](trial.py)

The inputs used 12 quoted passages from the Obsidian vault, selected by hand across four mechanisms. Each three-brief family ran twice in each of the three conditions, giving 24 fresh, tool-free Codex subscription sessions. The adapter explicitly requested GPT-6.1 Sol at high effort. The CLI reported usage without a separate resolved-model identifier. Each session had the same acceptance ceiling of 5,000 reported output tokens. All 24 responses were accepted. The note field occupied 512 UTF-8 bytes in every condition, including space padding. Across eight sessions per condition, the provider reported 53,856 input and 6,337 output tokens with failure notes, 53,671 and 6,220 with two successes, and 51,864 and 6,240 without notes. Note selection took at most 4 minutes 49 seconds, measured from the start of setup through the last selection. That interval includes design work. [Exact selections and source paths](cards.json)

The experiment measures whether an idea works within a fixed family of ranking rules. Four handpicked note contrasts and one reader give limited evidence about other note choices or writers. The outcomes measure retrieval and provide no human rating of imagination.

## Transfer to public conversations

Before inspecting design scores, we froze a second test applying every submitted rule unchanged to original LoCoMo turns. There were **119 questions across ten dialogues**, from categories 1 and 3, disjoint from the paired answer audit. Each question counted only if every annotated turn fit in the selected passages. The table weights each dialogue equally. [Transfer protocol](transfer-protocol.md) · [Per-dialogue results and question IDs](transfer-results.json) · [Paired answer audit](../../../docs/experiments/answer_pairs/README.md)

| Selector | All annotated turns recovered |
|---|---:|
| One success and one failure | 6.63% |
| Two successes | 6.45% |
| No notes | 5.92% |
| Literal text search | **6.99%** |
| Five rankings combined with equal weights | 5.83% |

Literal text search led the public transfer at 6.99%. The small apparent edge for failure notes over two successes was 0.18 points. The synthetic winner, equal weighting, finished last here. Some public questions require more passages than the budget permits. Even a selector told the gold turns could fit all of them on only 69.77%, 89.92% and 95.00% of questions at three, four and five slots, respectively, with equal dialogue weights. These descriptive ceilings use the archived question IDs. The test measured annotated-turn coverage. A reader could sometimes answer from an alternative passage. The same public conversations feature in earlier project experiments, and two supplied notes cite earlier LoCoMo measurements.

On **98 of 119 questions, every tested policy missed at least one annotated turn**. Relative to two successes, more mixed-note designs recovered complete evidence on 12 questions, the same number did on 102, and fewer did on five. Two post-hoc examples illustrate both directions. On Joanna's summer destination (`conv-42:73`), mixed notes recovered the source in 20 of 24 designs against 17 of 24. On Anthony's identity (`conv-43:15`), that fell to 6 of 24 against 10 of 24. The ledger lists every successful design ID per question and the slot allowance for all 72 generated designs and 24 fixed baselines. [Per-question outcomes](transfer-outcomes.json)

## Replay

From the repository root, Python 3.9+ can verify the saved requests and designs against their original commitments and rerun the synthetic workloads locally.

```sh
python3 -B -m unittest discover -s examples/obsidian/failure-notes
python3 -B examples/obsidian/failure-notes/study.py replay
python3 -B examples/obsidian/failure-notes/transfer.py --ledger-only
```

To replay transfer, supply a local copy of the digest-pinned LoCoMo data. The loader checks its SHA-256 before scoring. The public source and measurements derived from it retain CC BY-NC 4.0 terms. [Maharana et al., ACL 2024](https://aclanthology.org/2024.acl-long.747/) · [Pinned source and license](https://github.com/snap-research/locomo/tree/3eb6f2c585f5e1699204e3c3bdf7adc5c28cb376)

```sh
python3 -B examples/obsidian/failure-notes/transfer.py /path/to/locomo10.json
```
