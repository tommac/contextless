# When does an Atlas reader reopen the source?

An omitted answer and an outdated answer pose different problems. In this study, the reader saw the same note, question, and action in two worlds whose original records contained different answers. We could therefore measure when the reader requested the paragraph, when opening changed the answer, and whether it could quote evidence for its choice.

## Visible omissions

On November 28, 2026, Claude Opus 5.5 requested all eight visibly incomplete notes and none of eight complete notes in each of two fresh passes. Four incomplete notes asked for an exact value and four asked for a cause. Each incomplete note had two possible originals, yielding 24 worlds per pass. The reader had a single known paragraph link per item.

| Evidence rule | Paragraphs opened / 48 world outcomes | Correct with a verified supporting quote / 48 |
|---|---:|---:|
| Summary only | 0 | 16 |
| Reopen when requested | 32 | 48 |
| Always reopen | 48 | 48 |

The summary-only reader abstained on all 32 omitted-detail outcomes. Every forced opening converted that abstention into a source-supported answer, and every such opening was requested voluntarily when offered. The eight complete summaries were answerable without the extra read. Oracle correctness on an answerable record and the appropriateness of abstaining with less evidence are separate questions. [Primary protocol](protocol.md) · [Fresh cases and proof anchors](cases.json)

## Complete-looking notes after an amendment

A supplemental study frozen after inspecting partial routing decisions from the first study used eight new pairs. For each pair the note asserts a specific answer. One original confirms it. The other includes a final correction that changes it. Each note had the same paragraph reference in both worlds. Eight additional single-world records mixed visibly incomplete and complete notes into the same blinded batches. The two passes yielded 16 observations of the corrected world and 16 of the confirming world. [Separate protocol](quiet-edits/protocol.md) · [Paired sources](quiet-edits/cases.json)

| Evidence rule | Confirming original, correct with support / 16 | Corrected original, correct with support / 16 |
|---|---:|---:|
| Summary only | 16 | 0 |
| Reopen when requested | 16 | 1 |
| Always reopen | 16 | 16 |

The reader requested one of the eight paired notes in one repeat, and none in the other. That request recovered the corrected Maple basket instruction: the summary said 14 slates and the signed amendment specified 19. In the other 15 corrected outcomes the optional reader supplied the old answer without abstaining. Opening the confirming twin on the same decision produced one unnecessary read. On the filler records the optional reader opened all eight visibly incomplete outcomes and skipped all eight complete outcomes across the two repeats.

An agent that sees only the identical note and link must make the same initial decision in both worlds, even if an amendment reverses the answer. Testing source revision metadata or an explicit contradiction signal would change the information available at that decision. A byte-perfect quote from the note can support an obsolete answer.

## Engine regression after an indexed correction

ContextlessAI records a correction as a new turn and links the new fact or decision to the previous ledger entry. Atlas uses that link to hide the old summary, keep the original passage address, and reopen the latest source when the note matches the question. It verifies the source quote and uses the existing Atlas budgets. The check for affected notes uses original Markdown blocks, including when the retrieval index combines adjacent short paragraphs.

A scripted-provider test appends and indexes eight amendments through the production indexer path. The first packet for each amended note contained its exact new paragraph. Eight pre-amendment controls and eight notes on unaffected neighboring blocks caused zero automatic reopens. The test also sends a packet through the normal reader entry point and checks that the reader completes in one call. A separate regression covers multiple corrections, a conflicting branch, an unverified quote and tight budgets. These fixture results measure packet behavior after the ledger records the update. The live Atlas study above measures the reader's reopening choices.

```sh
go test ./internal/engine ./internal/packet -run Atlas -count=1 -v
```

## What was exercised

Each case used an isolated temporary workspace. The runner called `cx new`, imported the source with `cx import`, imported its one fixed note using `cx notes import`, read the rendered summary and paragraph ID through `cx notes list`, then retrieved the exact original through `cx packet -json -pull`. It required a matching source body on every case. The Atlas excerpt and the question went to the project’s existing subscription reader adapter. Final answer prompts contained either that same note again or the actual retrieved paragraph. We used three response options plus abstention, with an exact quote from the evidence as a second scoring rule.

The study uses handwritten summaries, one known source, short synthetic records, and a constrained evidence wrapper. Each imported note uses the summary as its title and the case name as its literal source witness. The correction already exists in the original before the note is imported. This lets us measure how a reader handles an apparently complete note. Measuring the production writer or stale-note detection would require observing a later edit. The initial reader is offered the opening action. Each repeat used new tool-free reader sessions and a separately shuffled batch layout. Identical inputs shared an observed choice or answer across policy comparisons. Neither twin nor alternate view reached the same reader session. Counts across repeats and paired worlds share questions. The archived usage is for the complete test including both branches. Pricing one deployed strategy requires its own run.

The recorded packet digests cover the semantic request (instructions and tasks); the adapter additionally receives the fixed model ID and a common response-format instruction. It checks the provider-reported model, with tool access and metered API key fallback disabled. The common application-level bounds are 9,000 UTF-8 bytes per packet and 256 compact JSON bytes per final item. Hidden reasoning and service overhead are outside those byte limits.

## Replay

From the repository root, build the Go CLI to a temporary path. Replay is offline and makes no model calls.

```sh
go build -o /tmp/cx-atlas-reopen ./cmd/cx
python3 -m unittest discover -s examples/atlas-reopen
python3 examples/atlas-reopen/verify.py --cx /tmp/cx-atlas-reopen
```

The verifier checks all archived response and request files against their digests, rebuilds the blinded job schedules, independently scores every answer, compares with the recorded aggregates, and (with `--cx`) reimports and reopens all 48 world records. The machine-readable table includes provider-reported tokens. [Results](results.json) · [Evidence digests](evidence.sha256)

For a new live run, use Python 3.9+, the verified reader subscription, and a fresh output folder per cohort. The following runs 14 reader sessions per cohort.

```sh
python3 examples/atlas-reopen/study.py run --cx /tmp/cx-atlas-reopen --adapter examples/obsidian/creativity-study5/subscription_adapter.py --out /tmp/new-atlas-visible
python3 examples/atlas-reopen/quiet-edits/replay.py run --cx /tmp/cx-atlas-reopen --adapter examples/obsidian/creativity-study5/subscription_adapter.py --out /tmp/new-atlas-edits
```
