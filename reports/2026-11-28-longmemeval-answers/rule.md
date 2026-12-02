# LongMemEval-S answer test, fixed 2026-11-26 before any of its answers exist

Public, rerunnable test of the engine end to end: the notes and cards are
written by the engine's own indexer (`cx index`, `atlas: on`), the packets
are built by `cx`, and answers are scored by the benchmark's own judge.

## Data

LongMemEval-S, cleaned release, revision 98d7416 (SHA-256 d6f21ea9...a442),
all 500 questions: 470 answerable, 30 abstention. Each question has its own
history (mean 494 messages, about 122k tokens). Sessions are put in date
order (211 histories were not); a turn's time is its session's time, the
only time the release gives. No gold field (answer, answer_session_ids) is
written where the indexer or a reader can see it.

Stages: stage 1 is 100 questions in proportion to question type, chosen by
the SHA-256 of the question id (scripts/stages.py); stage 2 is the other
400. Stage 1 runs first so that the real cost is known before stage 2 runs.
The rule below is applied to all 500 once both stages are judged. Stage 1 is
also reported alone, as described only.

## Indexer

`cx index` with `atlas: on`, `index_batch_max: 120`, indexer
kimi/kimi-code/k3.1-pro-highspeed/high only (codex, the default first
choice, was out of quota). The batch size was set by a pilot on one
question (e47becba) for time and cost only; no answer existed then. A
history whose indexing fails is still answered: its packets have whatever
cards and notes were written, and the failure is reported.

## Arms

Reader: Claude Opus 5.5 at medium effort, one call per question and arm,
in workflow agents. Every arm's message is "Current date: <question date>"
then the question.

- none: the question alone. A floor, not a test.
- full: the whole history, every session with its date, word for word.
- livenomap: the packet `cx` builds with `atlas: off` (cards, recent turns,
  8,000 tokens of ranked paragraphs), then one recall request through the
  engine (ids and up to 5 searches; at most 20 ids are put back).
- livemap: the same engine with the map of the indexer's checked notes, then
  one recall request (up to 8,000 tokens put back).
- livebig: `atlas: off` with `relevant_tokens` raised, per question, by the
  difference between that question's livemap and livenomap first packets,
  so that its packet is the map packet's size; then one request as in
  livenomap.

## Scoring

The upstream judge: the prompt templates of evaluate_qa.py at revision
9e0b455, read from the file, gpt-4o-2024-08-06, temperature 0, at most 10
tokens, correct when the reply contains "yes". Abstention questions use the
abstention template. The judge sees question, reference and answer, never
the arm. Score: accuracy.

## Tests

Two tests, each a two-sided exact McNemar test (sign test on the questions
where exactly one arm is correct), Holm-adjusted across the two, alpha 0.05,
on all 500 questions. The accuracy difference is reported with a 95%
bootstrap interval over questions.

- T1: livemap against livenomap. THE MAP HELPS THE ENGINE if livemap is
  ahead at adjusted p below 0.05; THE MAP HURTS if livenomap is; otherwise
  inconclusive, read as no gain worth having if the interval lies wholly
  below +0.03.
- T2: livemap against livebig. SELECTION, NOT SIZE if livemap is ahead at
  adjusted p below 0.05; SIZE EXPLAINS IT if livebig is ahead or the
  interval lies wholly below +0.03; otherwise inconclusive.

Trusted only if all hold:
1. none scores at most 0.15;
2. every judged row reports gpt-4o-2024-08-06;
3. the audit drops no more than 5 percent of either arm's answers;
4. indexing failed for no more than 5 percent of histories.

Described only: livemap and livenomap against full (difference and
interval; "level with full" when the interval contains 0 and its lower end
is above -0.05); accuracy by question type; abstention accuracy; packet
tokens; indexer calls, tokens and time; how many requests used searches;
stage 1 alone.

Published scores used other readers, mostly GPT-4o. They are quoted as
context, never as a comparison this run makes.

Do not change questions, arms, packets, prompts or this rule after seeing
any answer.

## Clarification before any answer (2026-11-26)

livebig: the paragraph budget is raised until the packet is within 3 percent
of that question's livemap packet, or until a larger budget adds nothing
(search has run out of paragraphs matching the question). Its packet can
therefore be smaller than the map packet; the achieved sizes are reported.
On the pilot history the map packet was 68,048 tokens and search stopped at
61,185.

## Harness check (2026-11-26, before any scored answer)

One question (e47becba, stage 2), all five arms, no judging: 5 agents, all
Opus 5.5, the audit passed all 5. Each reader read its whole file in parts.
No engine-arm reader made a request; the prompt lets a reader skip it when
the packet already holds what it needs. Only tool calls were inspected, not
answers. That question is answered again, fresh, in stage 2. The check used
625k reader tokens for one question, so all 500 come to about 300M; stage 2
waits for the measured cost of stage 1.

## Indexer changed before any engine-arm answer (2026-11-26)

Kimi reached its five-hour usage limit after 26 minutes (about 1.3M indexer
tokens), with 2 of the 100 stage-1 histories indexed; stage 1 needs about
25M. With the user's agreement the indexer is now
claude/claude-haiku-5-5/low only, the engine's second default choice, and
every history is indexed again from scratch with it, so that one model
writes every card and note. The Kimi workspaces are kept apart
(root-kimi/, index-runs-kimi/) and are not used. The batch size stays 120.
At this point the question-alone and whole-history answers of stage 1
existed; none had been judged or read, and they do not depend on the
indexer.

## Stage 1 audit (2026-11-28, before judging)

The audit flagged 21 of the 300 engine-arm answers (livebig 8, livenomap 8,
livemap 5): those readers ran grep, sed or tail on their own packet file
instead of reading it with the Read tool. None looked at anything but its
own packet and its request. One more livemap answer (gpt4_7f6b06db) was
written mostly by claude-opus-4-8 after a fallback, not the declared reader.
All 22 are dropped from the official scores, as the rule says; the result
with all of them kept is reported beside it. The question-alone and
whole-history answers: none flagged, all by claude-opus-5-5.

## Stage 1 result (2026-11-28; described only, the rule's verdict needs all 500)

Judge: gpt-4o-2024-08-06 on every row (500 calls, 114k prompt tokens).
Official (22 flagged answers dropped): none 0.120 (abstention only),
full 0.960 (100), livenomap 0.989 (92), livebig 0.978 (92), livemap 1.000
(94). T1 livemap vs livenomap: 1 to 0 on discordant questions, p 1. T2
livemap vs livebig: 2 to 0, p 1. Not trusted for stage 1: the audit dropped
8 percent of livenomap and livebig. With the 22 kept: livenomap 0.990,
livebig 0.980, livemap 0.990, full 0.960; T1 1 to 1, T2 2 to 1.

Reading: the benchmark is at its ceiling for this reader. Every engine arm
and the whole history score 0.96 to 1.00; the arms differ on 1 to 4
questions of 100, far too few for either test to decide anything at 500.
The engine's packets (about 41k to 46k tokens with the request) did at
least as well as the whole history (about 122k): the whole history missed
4 (two knowledge updates, two multi-session counts), the engine without
the map 1.

Weekly Claude usage reached 97 percent at this point (reset 2026-12-02),
so stage 2 cannot run this week in any form.

## Stage 2 plan (2026-11-28, decided by the user after stage 1 was judged)

Stage 2 does not fit one week of Claude quota with all five arms (about 140
points of 100). With the user's decision, the whole-history arm (full) is
not run in stage 2. Neither declared test uses it; it stays described only,
on the 100 stage-1 questions. Everything else is unchanged: the same 400
questions, the same Haiku indexer and batch size, the same packets, the
same reader prompts (even though 21 stage-1 readers ran commands on their
own packet), the same judge and the same rule. T1 and T2 are decided on all
500 questions as fixed. Stage 2 starts after the weekly reset on
2026-12-02.

## Correction (2026-11-29, no change to the rule)

The stage 1 result above calls the question-alone score "abstention only".
That is wrong. Stage 1 has 8 abstention questions and the question-alone
arm got all 8 right, plus 4 answerable ones (3 single-session-assistant, 1
single-session-user): 12 of 100.
