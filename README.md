# ContextlessAI

ContextlessAI (`cx`) is a command-line program, written in Go, for long conversations with language models. It keeps every message word for word in a local Git repository and never summarizes old messages to make room. Before each model call, Go code builds a packet from the stored text: the paragraphs that match the question, the decisions still in force, and a list of what was left out. A model that needs something that was left out asks for it by id and gets the original text.

It can also split a request across several vendors' command-line tools (Claude, Codex, Kimi, Gemini, Grok and Muse), check every quoted claim against the stored text, have a model from a different vendor review the answer, and make code changes in a separate Git worktree.

This is one author's research system, not a product. The design is in [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) and [docs/CONTEXT-COMPILER.md](docs/CONTEXT-COMPILER.md). Plans and known defects are in [docs/ROADMAP.md](docs/ROADMAP.md).

![Bar chart of the confirming answer test: the share of needed passages the model stated, by what it was given. Only the exact needed paragraphs 0.982; ContextlessAI packet with its map of notes 0.882; the whole conversation 0.810; note lines then requested paragraphs 0.762; ContextlessAI packet without the map 0.706; search results of the same size 0.672; the question only 0.000.](docs/figures/confirming-test.png)

The chart is the confirming answer test, drawn by `docs/figures/confirming_test.py` from the table under [Measurements](#measurements). Its limits are in the next section.

## In plain language (no AI or computer science background needed)

Most AI chat and coding tools lose track of details on multi-week projects because of **summarization ("compaction")**: once a project grows long, the tool quietly replaces older conversations and work logs with a short summary to save space—like an assistant shredding original receipts every Friday and keeping a hasty sticky note. Exact numbers and error codes disappear, warnings such as *"never set the limit to 999"* get confused with active rules, and brief follow-up updates get forgotten.

Swapping summaries for **ordinary keyword search** only solves half the problem: a keyword search for *"router limit"* pulls up *"never set router limit to 999"* because the words match, misses a terse later note saying *"apply X=128"* that did not repeat the word *"router,"* and gives no warning when a saved answer becomes outdated.

ContextlessAI (`cx`) keeps every original record and addresses those four blind spots in plain Go code (with **$0 in background AI summarization calls**):

1. **Nothing is shredded**: Every message and raw tool output is saved word for word in a local Git folder with a digital tamper-evident fingerprint.
2. **Warnings vs. silent updates**: Local code separates *"never set X=999"* cautions from active settings, connects brief later updates back to earlier plans, and lets you ask *"what was true as of Tuesday?"* (`-as-of`) without later changes leaking backward.
3. **Checked quotes & stale-answer alerts**: Every cited quote is checked character for character against the original file, and "watched" answers automatically flag themselves **stale** when a later session changes a fact they depend on.
4. **Self-improving search (`cx evolve`)**: Before answering new questions, `cx` tests small tweaks to its search rules on practice questions—keeping gains, reverting losses, and stopping automatically after 5 tries with no improvement. Across 60 unseen held-out questions on a 24-session project ([report](reports/2026-12-06-bitter-lesson-live-answers/README.md)), blind-judged answer accuracy rose from **50%** (keyword search) and **83%** (rolling AI summaries, which scored **0/10** on quiet later updates) to **98.3%–100%**.

## What is shown, and what is not

Read every claim in this file at the level of evidence given here.

| Claim | Evidence | Level |
|---|---|---|
| A model that reads a map of checked notes and asks for paragraphs answers better than one given the same tokens of search results | Two blind-judged answer tests (30 and 120 held-out questions). The second was confirmatory, with its rule fixed first | Measured on answers, two private conversations |
| The engine's packet with the map answers better than the same engine without it | Confirmatory test, 120 questions: 0.882 against 0.706 | Measured on answers. The packets differ in size; see the limits |
| A small exact packet beats sending the whole conversation | Both tests: +0.161 and +0.172. Described, not the contrast the rule tested | Observed twice, not a declared test |
| Paragraph-sized pieces put the answer in the packet about as often as whole turns, in smaller packets | 150 probe runs, no model | Retrieval only |
| On public LongMemEval-S questions, the engine's packets answer at least as well as the whole history at about a third of the tokens | Stage 1 of a test with a fixed rule: 100 of 500 questions, the engine's own indexer, the benchmark's own judge | Observed on 100 public questions. Every arm is at the benchmark's ceiling, so the declared tests are undecided |
| Session routing and reply adjacency raise source coverage on LongMemEval-S and LoCoMo | Replay scripts on public data, no model. On LongMemEval-S the Go engine's port of routing and query-grown packing gives the same count | Retrieval only |
| Quote checking, independent review, worktree isolation, sizing and omission accounting behave as specified | The test suite, with scripted stand-ins for the model tools | Behaviour tested. Effect on answer quality not measured |
| Keeping raw tool events, snapshot-isolated read-only SQL/FTS5 (`cx sql`, `cx sessions`), and `cx evolve` 3-way split tuning improve both 1-pass retrieval and live answers over raw FTS5 and multi-step SQL | `Chronos-180` blind held-out (60 unseen questions): offline clean retrieval 20/60 (`cx` baseline) and 30/60 (FTS5) to **60/60** (`cx evolve`, 790 tok, 0 model calls); live blind-judged answers 0.333 (`cx_base_900`) and 0.500 (`tardigrade_fts5`) to **0.983** (`cx_evolved_900`, Holm p 1.1e-8) at 1,179 input tokens; `cx_full` **1.000** against 0.683 2-round `tardigrade_sql` (Holm p 7.6e-6) and 0.767 5-round `tardigrade_sql_r5` (p 1.2e-4) | Measured on blind-judged answers, two public synthetic corpora |
| Zero-write `cx` beats iterative LLM compaction once cross-session supersession density outgrows the summary | `Chronos-180` (24 sessions, 60 held-out questions): `cx_evolved_900` 0.983 (0 write tokens) against 0.833 for real `gpt-5.4` rolling compaction (85,639 write tokens, Holm p 0.0039). On 6-session `Helios-120` (40 questions), rolling compaction (24,615 write tokens) tied `atlas_full` at 1.000 | Measured on blind-judged answers, synthetic engineering corpora; organic multi-week logs not tested yet |

The two tests of the map used two private conversations. Their questions, packets and transcripts are not in this repository, so an outside reader cannot rerun them. The LongMemEval-S answer test uses public data: its rule, scripts, answers and judgments are in [reports/2026-11-28-longmemeval-answers/](reports/2026-11-28-longmemeval-answers/README.md) and can be rerun. The multi-session tool-event, SQL and compaction answer tests use redistributable Apache-2.0 fixtures: their rule, scripts, answers and blind judgments are in [reports/2026-12-06-bitter-lesson-live-answers/](reports/2026-12-06-bitter-lesson-live-answers/README.md) and [examples/bitter-lesson-bench/](examples/bitter-lesson-bench/README.md) and can be rerun too.

## How this repository was written

The code and most of the documents were written with AI coding agents, directed and reviewed by the author, in November 2026. That is a reason to check the claims. This is what there is to check them with:

- `go test ./...` runs the engine against scripted stand-ins for the model tools. It makes no model call and needs no key. CI runs it on Linux and macOS.
- Each number under [Measurements](#measurements) names the script or report it came from.
- For both answer tests the questions, the arms and the pass rule were written down before the run. The first test's rule failed, and that result is reported first.
- The code added on 2026-11-24 was reviewed twice, independently, and each review had to reproduce the defects it reported. The fixes have tests. The defects still open are under [Known defects](#known-defects).
- Claude, Codex and Gemini each wrote parts. Gemini (Antigravity) wrote the fixes of 2026-11-30 for most of those defects, `cx sync`, the Delta-Guard check, the container recipe, the Go port of the routed packer and the synthetic benchmark, on 2026-11-30 and 2026-12-01, without model calls. That work was done in the private repository and moved here on 2026-12-02; the Living Answers demo (`cx demo workbench`), raw tool-event sync, snapshot SQL/FTS5 (`cx sql`, `cx sessions`), `cx evolve` and the 2026-12-06 multi-session benchmarks followed in December 2026. Their descriptions are in [docs/ROADMAP.md](docs/ROADMAP.md).

Some folders hold reading material written with model assistance. They are sources and data, not findings: `research_notes/`, the two literature reports in `reports/`, the notes in `idea-vault/`, and the design proposals in the Obsidian study, which are that study's data. The [repository map](#repository-map) says which is which.

## Run it without a model

You need macOS or Linux and Go 1.26 or later. The replay scripts need Python 3.9 or later. The binary is pure Go, with no cgo.

```sh
git clone https://github.com/tommac/contextless
cd contextless
make demo                   # builds bin/cx, then walks the engine through a scripted conversation
go test ./... -count=1      # the whole suite: no model calls, no keys
```

To install the binary alone, without the repository:

```sh
go install github.com/tommac/contextless/cmd/cx@latest
```

To try an editable design experiment, run `bin/cx demo creativity -out ./cache-workshop` after building. Open the directory in Obsidian, change a source assumption, then replay the old and new cache policies. The board retains the exact passage behind each revision. [Five-minute walkthrough](examples/creativity-demo/README.md) · [Working-prototype study](examples/obsidian/creativity-study5/README.md). To inspect how a silent source correction flags a watched live answer while leaving an earlier snapshot receipt intact, run `bin/cx demo workbench` and open the local URL it prints.

The replays below also start no model. The Go API replay downloads three public Go API files.

```sh
# Raw tool-event sync, 4-pillar suite (24/24 + 12/12) and Chronos-180 cx evolve (30/60 -> 60/60, $0)
python3 examples/bitter-lesson-bench/study.py --cx ./bin/cx
python3 examples/bitter-lesson-bench/evolve_bench.py --cx ./bin/cx

# Verify all 880 committed Chronos-180 & Helios-120 blind-judged answers, kappa and Holm p-values ($0)
python3 reports/2026-12-06-bitter-lesson-live-answers/scripts/run_live_eval.py --verify-results

# A scripted conversation in which a meeting is moved, with quote checks
python3 examples/replay/run.py

# One million events: a count that is resumed after corrections, and withheld when a record cannot be read
python3 docs/experiments/coverage/bench.py --records 1000000

# One million omitted turns named through a paged catalog
go run ./docs/experiments/packet_scale -catalog

# Which stored answers change between Go 1.24, 1.25 and 1.26 (1,128 queries)
api=$(mktemp -d)
for v in 24 25 26; do
  curl -fsSL "https://raw.githubusercontent.com/golang/go/go1.26.0/api/go1.$v.txt" -o "$api/go1.$v.txt"
done
python3 examples/answer_watch/replay.py "$api"
```

The LongMemEval-S, LoCoMo, ContextBench and value-postings measurements are rerun from the upstream datasets. The steps are in [docs/experiments/longmem/README.md](docs/experiments/longmem/README.md) and [reports/2026-11-20-large-memory/README.md](reports/2026-11-20-large-memory/README.md).

## Before you run it with real models

The demo, the tests and the replays above start no model. The commands that call a model (`chat`, `say`, `retry`, `index`, `compare -yes`, and anything driven through `cx serve -mcp` or `cx ui`) are different:

- **Permission prompts are bypassed.** A run with no terminal cannot answer a prompt, so each adapter passes the vendor tool's own bypass switch (`--permission-mode bypassPermissions` for `claude`, `approval_policy="never"` for `codex`, `--approval-mode yolo` for `gemini`, and the equivalents for the others). Inside its run a model can read, write and execute whatever the process is allowed to.
- **macOS: a sandbox contains each run, on by default.** The Seatbelt profile lets a run write only to its packet and run directories, read the system and the tool's own configuration, and reach the network only through the hosts its vendor needs. The `researcher` role is given the open network.
- **Linux: there is no sandbox.** `cx` refuses to start a vendor tool and says why. It runs only after you set `sandbox: false`, and then the tools are unconfined: a model can touch anything your user account can. `cx` prints a warning each time it runs this way. Use a container, a virtual machine or a throwaway account.
- **Windows is not supported.** The code does not build there.
- **Your conversation is sent to the vendors you enable.** Every packet holds text from the workspace word for word. Restrict vendors with `enable:` in the configuration, and keep anything you would not send to a vendor out of the workspace.
- **Code changes stay in a worktree.** A coder edits a fresh `git worktree`, a change outside the path allowlist is rejected, and nothing is merged for you. The verify command you configure runs outside the sandbox.

[SECURITY.md](SECURITY.md) has the same list, with the dashboard and the MCP server, and says how to report a vulnerability.

## Using it

```sh
bin/cx init-config > ~/.contextless/config.yaml   # optional: look at or change the model lists

# A new workspace (a Git repository under ~/.contextless/workspaces/), then a chat
bin/cx new arch-review -purpose "Storage engine design and benchmarks"
bin/cx chat arch-review

# Import a Claude Code session file, a JSONL file or a Markdown transcript, word for word
bin/cx import arch-review ~/transcripts/session.jsonl

# Or keep importing what is new in a session file or folder (Claude Code, Codex, JSONL or Markdown)
bin/cx sync arch-review ~/.claude/projects/my-repo -watch

# See the packet a question would get, why each part is in it, or query sessions and raw tool events by SQL (no model call)
bin/cx packet arch-review -brief "What did we decide about WAL group commit latency?"
bin/cx explain arch-review "What did we decide about WAL group commit latency?"
bin/cx sessions arch-review list
bin/cx sessions arch-review search "EADDRINUSE OR wal"
bin/cx sql arch-review "SELECT session_id, COUNT(*) AS errs FROM events WHERE kind='error' GROUP BY session_id"

# Import notes, list them, and try a request for paragraphs by hand
bin/cx notes arch-review import notes.jsonl
bin/cx notes arch-review
bin/cx packet arch-review -pull t000012#a3,t000040#a1-2 -ask "cache policy;eviction" "How did the cache policy change?"

# Let coder runs change a repository, inside an allowlist and behind a test command
bin/cx attach arch-review storage ~/code/storage -verify "go test ./..." -allow "internal/**,cmd/**"

# Serve the workspace to other tools over MCP, or open the local inspection page
bin/cx serve arch-review -mcp
bin/cx ui arch-review -addr 127.0.0.1:8787

# Or run the demo in the Linux container
docker build -t contextlessai . && docker run --rm contextlessai demo
```

| Area | Commands |
|---|---|
| Conversation | `new`, `chat`, `say`, `retry`, `show`, `import`, `sync` (`-watch`), `list`, `fork` (`-as-of` is experimental) |
| Packets and notes | `packet` (`-brief`, `-adaptive`, `-pull`, `-ask`, `-json`), `explain`, `notes`, `index`, `reindex`, `pack` |
| Stored queries and SQL | `sql` (`-as-of`), `sessions` (`list\|search\|read`), `query` (`-strict`, `-as-of`, `-resume`), `views` (experimental), `watch`, `stale`, `receipt`, `refresh` |
| Measurement | `probe`, `floor`, `zoom`, `pull`, `compare` (`-yes`), `cache`, `gaps`, `tune`, `evolve`, `runs`, `stats`, `demo` (`creativity`, `workbench`) |
| Repositories and other tools | `attach`, `merge`, `resume`, `providers`, `serve -mcp`, `ui`, `obsidian export\|brief` |

## How it works

### What is stored

```text
~/.contextless/workspaces/<name>/        a Git repository
├── session.md          standing instructions and attached repositories
├── turns/tNNNNNN.md    every message, word for word, never rewritten (+ session_id)
├── events/events.jsonl raw tool calls, shell outputs and errors, hash-checked
├── cards/tNNNNNN.md    a one-line catalog entry per turn, pinned to the turn's hash
├── decisions/de-*.md   decisions in force and the ones they replaced, each with a quote
├── facts/fa-*.md       stated facts, each with a quote, and which fact replaced which
├── notes/no-*.md       notes for the map, each kept only through quotes found in the turns
└── .cx/state.db        SQLite search index (FTS5, sessions, events_fts, views), rebuilt from the files above
```

The engine keeps five rules:

1. A turn is stored word for word and is never shortened or rewritten.
2. A packet is sized before the model starts, to 60 to 70 percent of the model's window. If it does not fit, the engine moves to a model with a larger window (200k, then 500k, then 1M tokens) before it drops anything. It drops in a fixed order: the catalog, then thread turns, then ranked paragraphs and facts, then the oldest recent turns. Session notes, the question, recalled text and active decisions are never dropped.
3. Everything left out is named: by its card, by a digest line for each block of 50 turns, or through a paged catalog file.
4. Records written by a model (cards, threads, facts, notes) are pointers and search keys only. Evidence is always sent as exact bytes of a turn, and a quote written by the indexer is checked against the turn before it is saved.
5. The vendor tools run with session persistence and compaction turned off. A run that reports compaction, or passes 85 to 90 percent of its window, is thrown away and retried on a larger model.

### Paragraph addresses

Each turn is cut into paragraph-sized pieces, called atoms, at blank lines outside code blocks. Short pieces are joined up to 200 bytes. Pieces over 2,400 bytes are split at blank lines, line breaks or sentence ends. A piece has an address such as `t000012#a3`, a range is `t000012#a3-5`, and joining a turn's pieces gives the turn back byte for byte. Turns over 24 KB also have coarser parts, `t000012#p2`.

When the whole earlier history is under 60,000 tokens and fits the model, nothing is selected: the history is sent whole, in order.

### Ranking

Candidates come from three searches. None uses embeddings or a model call.

- **exact**: phrase match, newest first, so the latest value of a setting comes before the ones it replaced.
- **full text**: SQLite FTS5 with Porter stemming and BM25, over the paragraph together with its turn's card.
- **value**: numbers, dates, paths and identifiers within four tokens of a query word in the same sentence. For paragraphs only its top two hits are used, because number-near-topic matches are common across thousands of short paragraphs.

The three lists are combined by reciprocal rank fusion: a paragraph's score is the sum, over the lists it appears in, of `weight / (60 + rank)`. Each list's top hit is kept. Selected paragraphs from the same turn are merged when adjacent, carry a header (turn id, span, speaker, and the start of the prompt being answered), and are packed up to 8,000 tokens by default.

Four extras are off by default: session routing (`-session-route`), reply adjacency (`-auto-reply`), a smallest window that covers several query terms, and a two-hop walk over rare identifiers. Their only measurements are packet coverage from the replay scripts. None has an answer test, and the Go versions of session routing and reply adjacency have not been benchmarked.

### The map of notes

Search does badly on a question whose evidence is spread over many turns, such as "how did the cache design change, and why?". For those the packet can carry a map, which the code calls the Atlas:

1. A note is a short statement with a kind, topic tags and quotes. The engine keeps a note only through the quotes that code finds in the cited turn, ignoring whitespace, and records the byte range of each.
2. When notes exist, the packet lists them after the active decisions, one line per note with its paragraph address, up to 40,000 tokens. If the map does not fit, the lines closest to the question are shown and the rest are counted per topic.
3. The model is told that the lines are pointers, not evidence. It asks for the paragraphs it wants, and the engine sends them word for word, up to 8,000 tokens a round.

The results are under [Measurements](#measurements).

### Order of a packet

Vendors bill a cached prompt prefix at a fraction of the input price, so cutting tokens and cutting cost are different things. A packet is therefore ordered from what changes least to what changes most: session notes, decisions and facts, the map and the catalog, then ranked paragraphs, recent turns and the question. Run ids and timestamps go last. `cx cache` and `cx gaps` estimate prefix reuse and cost from recorded runs. Whether the vendor tools reuse the prefix in practice has not been measured, so the cached figures are an upper bound on the saving.

### Several models, checked claims and review

A request that splits into parts runs as a plan. Each part goes to a role, and each role has an ordered list of models:

| Role | Default order |
|---|---|
| `responder` | `claude` (Opus 5.5), `codex` (GPT-6.1-Sol), `kimi` (K3.1-Pro), `agy` (Gemini 4 Argon) |
| `coder` | `codex`, `claude` (Opus), `kimi` |
| `researcher` | `grok` (4.7, with network), `codex` |
| `long_reader` | `kimi` (1M window), `agy` (1M window), `codex` |
| `editor` | `muse`, `claude` (Sonnet, then Opus) |
| `reviewer` | `codex`, `claude` (Opus), `kimi` (Highspeed), `muse`, minus whoever wrote the draft |
| `assembler` | `claude` (Opus), `codex`, `kimi` |
| `indexer` | `codex` (medium effort), `claude` (Haiku), `kimi` (Highspeed) |

A part does not hand back free prose. It returns a record: its claims, each with evidence ids, a quote and a stated level of support, plus its assumptions, open questions and conflicts. Before the parts are combined, code looks up every quote in the stored text, records where it was found, marks a claim down when its quote is missing or not found, and flags parts that contradict each other. Where a checked quote meets an unchecked statement, the quote wins. The combined answer has to account for every claim.

An answer built from several parts, or every answer under `review: always`, is then read by a model from a vendor that wrote none of it. A criticism is dropped unless it quotes the draft exactly or names a missing requirement. What survives leads to at most one revision.

A lock shared by every `cx` process on the machine limits concurrent runs per vendor. A vendor that reports a rate limit is rested, and the next model in the list is tried with a note of what failed.

Whether plans or review improve answers has not been measured. `cx compare` exists for that and has not been run on real messages.

### Code changes

`cx attach <workspace> <repo> <path> -verify "<command>" -allow "<globs>"` lets coder runs change a repository:

1. Each coder works in a new `git worktree` on a branch named `cx/<run>`. The agent may not run `git`.
2. After the run the engine diffs against the base commit, rejects the run if any changed path is outside the allowlist or under `.git`, commits, and runs the verify command outside the sandbox.
3. Your working tree is not touched. `cx merge` runs the verify command again on the current `HEAD` before merging. It merges as you, so your git identity has to be set.

### Other parts

These were added late, none has a retrieval or answer measurement, and several have defects listed below.

- `cx explain` shows, for a question, which search proposed which paragraph, how the token budget was split, and how much of the prefix would be reused.
- `cx query`, `sql`, `sessions`, `watch`, `stale`, `refresh`, `views` and `fork` store a question with the condition its answer depends on, answer scoped count and history questions by code, and run read-only, snapshot-isolated SQLite/FTS5 queries (`-as-of`) over sessions, turns, paragraphs, raw tool events and negation-filtered `key_history`.
- `cx serve <workspace> -mcp` is an MCP server over stdio with 18 tools, including session/SQL queries (`cx_sessions_*`), the map of notes (`cx_atlas_map`) and notes about past failures (`cx_failure_notes`). `cx ui` is a local page for inspecting packets, watched answers and the map, limited to its own address and origin; `-writable` lets it append turns. `cx sync` imports newly appended turns and raw tool events from Claude Code, Codex, JSONL or Markdown transcripts, once or with `-watch`, and `index_policy: manual|off` runs with zero write-time model calls. `cx obsidian` exports a workspace to an Obsidian vault and builds a packet from a canvas. There are also body packs (`cx pack`), weight tuning (`cx tune`), 3-way split hill-climbing selector optimization (`cx evolve`), and opt-in HTTP adapters for three vendor APIs.
- `apps/macos` is a small SwiftUI window over the `cx` binary.

## Measurements

The [revised research paper and reproducible reader study](papers/2612.00022/v2/README.md) report final answers on LoCoMo, review of amended evidence, and verification against historical time-zone releases.

Two kinds of number appear below and they are kept apart. Packet coverage asks whether the needed text reached the prompt. Answer quality asks whether a model then stated it.

### Answer test, 30 questions (2026-11-25)

The questions, the arms and the pass rule were fixed in a private runbook on 2026-11-18, a week before the run. This was not registered with a third party ([docs/CONTEXT-COMPILER.md section 2e](docs/CONTEXT-COMPILER.md)).

There were 30 held-out questions, each needing passages from several places in one of two long conversations: 18 on a conversation never used for tuning, and 12 newly written. Claude Opus 5.5 at medium effort wrote the answers. Two judges, the answering model and a second model, gave 965 passage verdicts with the arm labels hidden and the order counterbalanced. They agreed on 0.936 of verdicts (Cohen's kappa 0.889). Of 255 model runs, none was dropped.

| Arm | What the reader was given | Share of needed passages stated | Mean input tokens |
|---|---|---:|---:|
| `none` | The question only (negative control) | 0.000 | 130 |
| `search` | Ranked paragraphs, default budget | 0.314 | 7,961 |
| `searchbig` | Ranked paragraphs, as many tokens as the map arms | 0.546 | 34,776 |
| `catpull` | A code-built line per turn, then the paragraphs the model asked for | 0.545 | 23,111 |
| `pull` | A map of checked notes, then the paragraphs the model asked for | 0.726 | 31,001 |
| `full` | The whole conversation (15 of the questions) | 0.839 | 247,856 |
| `oracle` | Only the exact needed paragraphs (positive control) | 0.997 | 1,209 |

- **The one hypothesis the rule tested failed.** A code-built line per turn plus the model's own request (`catpull`) did not beat search of the same size (`searchbig`): difference -0.001, 95% interval -0.125 to +0.122; 12 won, 12 lost, 6 tied.
- **Checked notes read as a map did better, in a comparison the rule had not named.** `pull` beat `searchbig` by +0.180 (interval +0.080 to +0.281; 18 won, 5 lost, 7 tied; adjusted p 0.032) and `catpull` by +0.181 (21 won, 7 lost; adjusted p 0.032). It was within noise of the whole conversation at one eighth of the tokens (-0.070, p 0.29, on 15 questions). Because the rule did not test this, it was a lead until the second run, which found half the effect.
- **The exact paragraphs beat the whole conversation.** 1,209 tokens of the needed text scored +0.161 over 247,856 tokens of everything (interval +0.059 to +0.286; 8 won, 0 lost). Sending the whole conversation is not the ceiling. The run does not show why.
- **A pointer was worth about a third of the passage.** A needed passage that was in the packet word for word was stated in 0.92 to 1.00 of verdicts (0.83 when the whole conversation was sent). One that a note line pointed to, without its paragraph, was stated in 0.33 to 0.38. One neither present nor pointed to was stated in 0.09 to 0.28.

### Confirming test, the other 120 questions (2026-11-25)

The rule was written before any packet or answer of this run existed ([docs/CONTEXT-COMPILER.md section 2f](docs/CONTEXT-COMPILER.md)). It named two tests, adjusted together for multiple comparisons (Holm). The first repeats `pull` against `searchbig` with the same binary, packets and prompts. The second sets the engine's own packet with the map against the same engine with `atlas: off`, each allowed one request for more text. The answering model and judges were the same as before. There were 810 model runs with no errors, and Cohen's kappa was 0.840.

| Arm | What the reader was given | n | Share of needed passages stated | Mean input tokens |
|---|---|---:|---:|---:|
| `none` | The question only (negative control) | 30 | 0.000 | 130 |
| `searchbig` | Ranked paragraphs, as many tokens as the note lines | 120 | 0.672 | 34,768 |
| `livenomap` | The engine's packet, `atlas: off`, one request | 119 | 0.706 | 28,984 |
| `pull` | Note lines, then requested paragraphs | 120 | 0.762 | 31,415 |
| `full` | The whole conversation | 30 | 0.810 | 247,854 |
| `livemap` | The engine's packet with the map, one request | 119 | 0.882 | 58,517 |
| `oracle` | Only the exact needed paragraphs (positive control) | 30 | 0.982 | 1,214 |

- **The earlier lead held, at half its size.** `pull` beat `searchbig` by +0.090 (interval +0.037 to +0.141; 57 won, 30 lost; adjusted p 0.005).
- **The map helped the engine.** `livemap` beat `livenomap` by +0.175 (interval +0.137 to +0.215; 66 won, 4 lost; adjusted p below 0.0001). On the 29 questions that also have a whole-conversation answer it was level with `full` (+0.035, interval -0.039 to +0.118) at under a quarter of the tokens.
- **Where the gain came from.** Before any request, both engine packets held 0.327 of the needed passages word for word. After one request the packet with the map held 0.840 and the one without held 0.614.
- **Limits.** The map packet is twice the size of the map-off packet, and no arm fills those tokens with search results. The notes came from separate writers, not the engine's indexer. The request was offered to the model as a step. Both conversations are one author's. All 150 held-out questions are now spent.

### LongMemEval-S answers, stage 1 of 2 (2026-11-28)

The first answer test on public data, and the first in which the engine's own indexer wrote the notes (Claude Haiku 5.5, 8,665 notes over 100 histories, none failed). The rule was fixed on 2026-11-26, before any answer existed, and decides its two tests on all 500 questions; stage 2 runs after 2026-12-02. Reader Claude Opus 5.5, judged by the benchmark's own prompts on `gpt-4o-2024-08-06` ([report, rule, scripts and every answer](reports/2026-11-28-longmemeval-answers/README.md)).

| Arm | What the reader was given | n | Accuracy | Mean packet tokens |
|---|---|---:|---:|---:|
| `none` | The question only | 100 | 0.120 | |
| `full` | The whole history | 100 | 0.960 | about 122,000 |
| `livebig` | The engine without the map, paragraph budget raised to the map packet's size, one request | 92 | 0.978 | 44,106 |
| `livenomap` | The engine without the map, one request | 92 | 0.989 | 40,862 |
| `livemap` | The engine with the map, one request | 94 | 1.000 | 44,559 |

- **At the ceiling.** Every arm that sees the conversation scores 0.96 to 1.00. The map against no map was 1 to 0 on the questions where the arms differ, and the map against a packet of the same size 2 to 0. Neither test is decided, and at this accuracy 500 questions are unlikely to decide them.
- **Smaller than the whole history, and no worse.** The engine's packets, about a third of the tokens, missed 0 to 2 questions. The whole history missed 4.
- **Limits.** The audit dropped 22 answers whose readers ran `grep` or `sed` on their own packet, or whose answer came from a fallback model: 8 percent of two arms, above the 5 percent the rule allows, so stage 1 would not be trusted on its own. Counting those answers changes no conclusion. One reader, and a benchmark that this reader nearly saturates.

### Multi-session tool logs, compaction and selector tuning (2026-12-06)

Two public Apache-2.0 synthetic multi-session engineering corpora test raw tool-event sync, snapshot-isolated SQL/FTS5, `cx evolve` compiler optimization, and real iterative LLM compaction ([protocol, scripts and all 880 answers](reports/2026-12-06-bitter-lesson-live-answers/README.md); [zero-model benchmark](examples/bitter-lesson-bench/README.md)). `Chronos-180` has 24 sessions, 342 turns, 60 raw Bash/error tool events (about 95,000 tokens) and 180 questions across six failure families under a 900-token ranked cap: `cx evolve` tuned strictly on 60 Train + 60 Validation questions (0 model calls, stopping after 5 non-improving mutations), and only the 60 Locked Blind Held-Out questions entered live answer evaluation. `Helios-120` has 6 sessions, 120 turns (about 68,000 tokens) and 40 questions. Every live arm used `gpt-5.4-2026-03-05` as reader and was graded blind by Moonshot `kimi-code/k3.1-pro-highspeed` (disjoint vendor family) and `gpt-4o-2024-08-06`, which agreed on 600 of 600 `Chronos-180` verdicts (kappa 1.000) and 0.982 of `Helios-120` verdicts (kappa 0.945), with 0 dropped runs.

![Bar chart of Chronos-180 blind-judged answer accuracy across 60 locked held-out questions: cx + live recall 1.000; cx evolved 0.983; real gpt-5.4 rolling compaction 0.833; Tardigrade multi-step FTS5 + SQL up to 5 rounds 0.767 and up to 2 rounds 0.683; Tardigrade 1-pass FTS5 0.500; cx baseline 0.333; question only 0.000.](docs/figures/chronos-180-chart.svg)

| Study and arm | What the reader was given | n | Blind accuracy (`kimi` / `gpt-4o`) | Mean reader tokens | Mean calls | Write LLM tokens |
|---|---|---:|---:|---:|---:|---:|
| `Chronos-180` · `none` | The question only | 60 | 0.000 / 0.000 | 60 | 1.00 | 0 |
| `cx_base_900` | Pre-evolve compiler, 900-token ranked cap | 60 | 0.333 / 0.333 | 1,125 | 1.00 | 0 |
| `tardigrade_fts5` | 1-pass Porter FTS5 `sessions_search`, token-matched | 60 | 0.500 / 0.500 | 1,288 | 1.00 | 0 |
| `tardigrade_sql` | Multi-step live `sessions_search`, `sessions_read` and raw SQL (up to 2 rounds) | 60 | 0.683 / 0.683 | 9,800 | 2.23 | 0 |
| `tardigrade_sql_r5` | Multi-step live `sessions_search`, `sessions_read` and raw SQL (up to 5 rounds) | 60 | 0.767 / 0.767 | 10,705 | 2.23 | 0 |
| `compacted_llm` | Real iterative `gpt-5.4` rolling compaction (7 windows) | 60 | 0.833 / 0.833 | 5,592 | 1.00 | 85,639 |
| `cx_evolved_900` | Post-`cx evolve` compiler, 900-token ranked cap | 60 | 0.983 / 0.983 | 1,179 | 1.00 | 0 |
| `cx_full` | Post-`cx evolve` `cx say` with live `needs_recall` | 60 | 1.000 / 1.000 | 17,759 | 1.05 | 0 |
| `Helios-120` · `tardigrade_sql_r5` | Multi-step live `sessions_search`, `sessions_read` and raw SQL (up to 5 rounds) | 40 | 0.825 / 0.825 | 6,954 | 2.10 | 0 |
| `tardigrade_sql` | Multi-step live `sessions_search`, `sessions_read` and raw SQL (up to 2 rounds) | 40 | 0.875 / 0.875 | 6,339 | 2.15 | 0 |
| `cx_bitter_sql` | Zero-write `cx` with `key_supersede_tokens`, no notes | 40 | 0.975 / 0.950 | 10,310 | 1.00 | 0 |
| `atlas_full` | Atlas notes, Delta-Guard and uncovered-turn lines | 40 | 1.000 / 1.000 | 16,137 | 1.00 | notes |
| `compacted_llm` | Real iterative `gpt-5.4` rolling compaction (4 windows) | 40 | 1.000 / 1.000 | 2,529 | 1.00 | 24,615 |

- **Offline tuning transferred 1-for-1 to held-out answers.** On the snapshot fed to live evaluation, `cx evolve` lifted offline held-out clean recovery from 20/60 (baseline) and 30/60 (Tardigrade FTS5) to 59/60 (60/60 at 790 tokens after exact header-byte accounting in `select.go`). Live blind-judged answers matched 59/60 at fewer input tokens (1,179 against 1,288; 29 won, 0 lost against `tardigrade_fts5`, Holm p 1.12e-8). Allowing live recall (`cx_full`, 1.05 calls) reached 60/60, beating both 2-round `tardigrade_sql` (41/60, 19 won, 0 lost, Holm p 7.63e-6) and 5-round `tardigrade_sql_r5` (46/60, 14 won, 0 lost, p 1.22e-4). On `Helios-120`, fixing a conjunctive-`AND` fallback in `SafeFTSQuery` raised `tardigrade_sql` to 35/40 (8/8 on four categories, 3/8 on zero-overlap `silent_correction` against 7/8 for `cx_bitter_sql` and 8/8 for `atlas_full`; `cx_bitter_sql` against `tardigrade_sql` is 4 won, 0 lost, Holm p 0.375, inconclusive at n=40).
- **Where real LLM compaction holds up, and where it breaks.** On 6-session `Helios-120` (about 40 settings), real `gpt-5.4` rolling compaction spent 24,615 write tokens to maintain a 2,500-token bullet list and scored 40/40, tying `atlas_full` and falsifying the earlier 14/40 heuristic simulation at that scale. On 24-session `Chronos-180` (over 180 competing subsystems, error codes, tickets and terse `key=new_val` maintenance updates), the same rolling compactor spent 85,639 write tokens and dropped to 0/10 on zero-overlap supersessions (50/60 overall), losing 9 to 0 to zero-write `cx_evolved_900` (Holm p 0.00391) at 4.7 times fewer reader tokens.
- **Model-free SQL, snapshot isolation and 4-pillar checks.** `examples/bitter-lesson-bench/study.py` verifies 24 deterministic queries across 12 Claude Code and Codex session files (6/6 tool-only facts, 6/6 cross-session SQL counts, 6/6 negated-lure supersessions, 6/6 `-as-of` historical cutoffs) against 6/24 for unscoped FTS5, 6/6 adversarial SQL and snapshot-isolation checks, and 12/12 four-pillar checks (negation polarity, `-as-of`/fork isolation, on-disk SHA-256 tamper & watched-receipt invalidation, and 3-way split `cx evolve`).
- **Limits.** Both corpora are synthetic engineering archives rather than organic multi-week human transcripts, so their failure families are cleaner than messy real logs. One answering model (`gpt-5.4-2026-03-05`) wrote the answers in this run, and models did the judging.

### Retrieval only, on public data

These rows count whether source text reached an 8,000-byte packet. No model ran. They come from the Python replay scripts in `docs/experiments/`, not from the Go engine ([reports/2026-11-20-large-memory/](reports/2026-11-20-large-memory/README.md), [fixed-window-results.md](reports/2026-11-20-large-memory/fixed-window-results.md)).

| Data | What was counted | Baseline ranking | With routing | Notes |
|---|---|---:|---:|---|
| LongMemEval-S, 470 answerable questions | Every annotated source message in the packet | 343 (73.0%) | 380 (80.9%) | 37 won, 0 lost, from session routing plus growing excerpts around the query. In 108 of the 127 baseline misses a needed message was outside the top 24 of both rankers, so finding candidates, not ranking them, is the limit there |
| LongMemEval-S, 157 questions with a literal answer | The reference answer string in the packet | 137 (87.3%) | 139 (88.5%) | 6 won, 4 lost. Covering 7.9 points more source messages did not put 7.9 points more answers in the packet |
| LoCoMo-10, 1,533 eligible questions | Every annotated source turn in the packet | 890 (58.1%) | 958 (62.5%) | 84 won, 16 lost, a gain in each of the 10 dialogues. The literal answer was kept for 361 against 330 of 478 |
| ContextBench, 8 histories of 12,800 log rows, 192 questions | Exact counts and id lookups | 192 by scanning 203.8 MB | 192 by reading 5,738 bytes | The index was built in one pass over 11.4 MB using the published record grammar. In the warm replay the scan took about 75 ms and the index about 120 ms, so the saving is in bytes read, not time |

The Go engine's port of session routing and query-grown packing (`internal/packet`, run with `go run ./docs/experiments/longmem -data <file> -eval-pack`) reproduces the LongMemEval-S row: 343 to 380 of 470, 37 won and 0 lost. On the literal answer it keeps 151 of 170 against 145 (10 won, 4 lost), and 139 against 137 of the 157 whose answer is not in the question. Rerun on 2026-12-02 over all 500 histories in 76 seconds.

A speaker-attribution check on LoCoMo is in [docs/experiments/locomo/](docs/experiments/locomo/README.md).

### Paragraphs against whole turns

150 probe runs (120 distinct questions, 60 written without sight of the source wording) over three developer sessions of 140 to 299 turns, with no index and no model ([docs/CONTEXT-COMPILER.md sections 2 to 2c](docs/CONTEXT-COMPILER.md)):

- Walking down the ranked list until the answer appears takes a median of 267 to 339 tokens with paragraphs and 1,718 to 2,077 with whole turns, about six times fewer.
- Inside a fixed budget that advantage shrinks to a tie. Paragraphs at 8,000 tokens put the answer in the packet for 107 of 120 questions (median packet 25,900 tokens); six whole turns did so for 103 of 120 (31,000 tokens; paired sign test p 0.48). The packets were 6 to 44 percent smaller. Four times the paragraph budget added 6 answers (113 of 120, p 0.03). The whole transcript, at a median of 297,500 tokens, had all 120.
- On these 120 probes the exact and value searches changed no packet outcome over stemmed full-text search alone. On a synthetic 800-turn test built so that many turns share vocabulary (`TestProbesRecoverPlantedFacts`), the tier order plus fusion with the value search raised planted facts found word for word from 3 of 14 to 13 of 14.
- Value postings computed at index time gave the same scores as computing them per query on all 568,887 query and paragraph pairs from LongMemEval-S, and cut lookup time from 6.283 s to 15.2 ms after an 8.759 s build over 500 histories.

### Stored answers and storage

- **Which stored answers to reopen** ([reports/2026-11-20-answer-updates.md](reports/2026-11-20-answer-updates.md)). Replaying the Go 1.24, 1.25 and 1.26 API files with 1,128 queries: watching the bytes an answer had cited missed all 204 answers that changed; reopening by package reopened 198 that had not; recomputing everything redid 924 unchanged answers. Storing the query's condition (presence, absence or a scoped count, with the snapshot it was read at) reopened exactly the 204.
- **A million events** ([docs/experiments/coverage/](docs/experiments/coverage/bench.py)). Reading 1,000,000 events (49.9 MB) took 4.95 s. Keeping a count current after 10,000 unrelated appends took 0.80 ms and matched a full scan through backdated corrections. When a record of unknown scope could not be read, the count was withheld.
- **Naming a million omitted turns.** Written inline they take 880,001 bytes, about 264,000 tokens. Through paged catalog files of 4,096 ids, the handle in the packet is 213 to 217 bytes.
- **Compression that can still be cited.** Compressing 246,750 LongMemEval messages in 4 KiB blocks took 250.37 MB to 113.26 MB. 2,000 random 96-byte citation reads then expanded 8.40 MB, against 131.14 MB with 64 KiB blocks.
- **Recall latency.** Five recall searches over 2,048 turns took 797 ms, then 240 ms (both in the report), and about 4 ms in `BenchmarkRecallRequest` on synthetic turns, once candidates were prefiltered in SQLite and each turn was checked once.

### Notes linked on an Obsidian canvas (exploratory)

This study was rated by models, not people. It has 8 distinct problems, about 54 comparisons with no correction for their number, and rater agreement of 0.19 on originality in round 3. Read it as a lead and nothing more.

Across four rounds, 144 design proposals written by models were scored with their source hidden ([round 1](examples/obsidian/creativity-study/README.md), [round 2](examples/obsidian/creativity-study2/README.md), [round 3](examples/obsidian/creativity-study3/README.md), [round 4](examples/obsidian/creativity-study4/README.md)). Proposals written from notes that a person had linked on a canvas, with labels such as `constrains` and `falsifies`, were rated higher on feasibility and on how well their tests discriminate than proposals written from search or from no notes. Revising a draft with the linked notes raised its originality rating in 12 of 16 pairs. It did not fix weak test designs in the draft.

### Smaller studies, 2026-11-27 and 28

Each has its protocol, data and a model-free replay in its folder. Each is small, and each used one reader.

- **When a reader reopens the source** ([examples/atlas-reopen/](examples/atlas-reopen/README.md)). In eight pairs of short synthetic records, the same note could describe an unchanged original or one with a later silent correction. Across two repeats, reopening when the reader chose to recovered 1 of 16 corrected answers; always opening the source recovered 16 of 16. In a separate panel, the reader asked for every visibly missing detail.
- **Notes about a failure** ([examples/obsidian/failure-notes/](examples/obsidian/failure-notes/README.md)). Across 72 executable selection rules written by a model, a note about a failed approach cut repeated mistakes by 16.25 points and lowered complete evidence recovery by 1.78 points, short of the rule set before the run. On a separate 119-question LoCoMo transfer, literal text search led.
- **A longer archive** ([docs/experiments/answer_pairs/](docs/experiments/answer_pairs/fresh/README.md)). On 80 LoCoMo questions chosen before ranking, searching the whole conversation answered 39 correctly against 30 for the recent half, with four excerpts each. All ten gains found evidence older than the cutoff.
- **Originality and real traffic** ([examples/obsidian/creativity-transfer/](examples/obsidian/creativity-transfer/README.md)). 80 frozen cache policies replayed on 54 public cache traces: drafts revised with selected notes scored 26.11% held-out hits, drafts revised without notes 26.22%. Choosing a proposal by a short trial gained 2.17 points over choosing by its originality rating.
- **Finding stored answers an announcement changes** ([examples/answer_watch/tzdb/confirmation/](examples/answer_watch/tzdb/confirmation/README.md)). Six IANA time-zone announcements changed the UTC times of 61 scheduled local noons. Matching old place names found 50 after checking 77 locations; full-text search found the same 50 after checking 226. Both missed Vancouver and Edmonton, where the bulletins used province names.

## Known defects

From the audit in [docs/ROADMAP.md](docs/ROADMAP.md). The security defects that audit found (path traversal through ids, a dashboard that answered any origin, a non-atomic plan checkpoint, quotes counted as verified when absent) are fixed, each with a test.

Most of the correctness defects were fixed on 2026-11-28 and 2026-11-30, each with a test (the `TestAuditFixes` tests in `internal/engine/audit_fixes_test.go`, among others): `cx views` now reads negation and rebuilds a key's history in order; `cx fork -as-of` trims threads and entities and keeps retractions; `cx explain -drop` selects again without the dropped items; the plan gate is off unless `plan_topology_gate` is set; a receipt's own question no longer marks it stale, and all its condition kinds are evaluated; resuming a count compares every matched record; `cx merge` says when nothing verified it; `cx tune` reports on probes it did not choose with; excerpts close an open Markdown fence; the direct HTTP adapters report a stream's error event or a missing end; and a malformed body pack is refused without a crash. These are open:

- **`cx views`** (experimental) tracks one time axis, not two.
- **`cx explain`.** Its coverage score is measured against a stand-in objective, not the selector that built the packet. Its cost is a price table times token counts.
- **Packets.** A reviewer cannot ask for more text.
- **Others.** The direct HTTP adapters still count an answer that stopped at its length limit as complete. The body pack is read by nothing. None of the fixes above has been measured on answers.

## Limits of the evidence

- **Two conversations, one author.** Both tests of the map draw on the same two long private conversations. Nothing here shows the map's gain on another person's work, another domain or another language. The public LongMemEval-S test has not repeated it, because every arm there is at the ceiling.
- **The map's gain is not independently reproducible yet.** The data of the two tests that showed it is private. The LongMemEval-S test can be rerun by anyone, but it is too easy for this reader to separate the arms. A harder public set is the missing piece.
- **Models judging models.** In the private map tests, the answers and the first judge were the same model, and the second judge was a sibling (kappa 0.889 and 0.840). In the 2026-12-06 multi-session tests, the primary blind judge (`kimi-code/k3.1-pro-highspeed`) comes from a disjoint vendor family from the reader (`gpt-5.4-2026-03-05`) and agreed with `gpt-4o-2024-08-06` at kappa 1.000 and 0.945. Even so, no person graded an answer.
- **One answering model per study.** The private map tests and LongMemEval-S used Claude Opus 5.5; the 2026-12-06 multi-session tests used `gpt-5.4-2026-03-05`. Smaller or open-weight models may use maps, SQL or recall differently.
- **The notes were written apart.** In the two private tests of the map and `Helios-120` `atlas_full`, separate writers or fixtures supplied the notes. The engine's own indexer wrote the notes in the LongMemEval-S test, where the arms did not separate; `Chronos-180`'s zero-write arms use no notes and test unprompted `cx say` recall.
- **Size and selection in the map tests.** In the private map tests, the map packet is about twice the size of the map-off packet, and no arm there holds 58,000 tokens of search results. The `Chronos-180` `cx_evolved_900` test fixes this for the zero-write selector by matching input tokens below 1,200.
- **The held-out questions are spent.** All 150 private questions and the 100 multi-session questions of 2026-12-06 have been answered, so future changes need fresh held-out data.
- **Compaction tested on synthetic logs only.** The 2026-12-06 evaluation compares zero-write `cx` head-to-head against real iterative `gpt-5.4` rolling compaction on 6-session and 24-session synthetic engineering corpora, but no run yet compares against a vendor CLI's built-in compactor on organic multi-week human sessions.

## Related work

The numbers in this table are the cited papers' own and were not rerun here.

| Work | What it does | Relation to this project |
|---|---|---|
| [LCM](https://arxiv.org/abs/2605.04050) (Ehrlich and Blackman, 2026) | An immutable store with a graph of summaries and tools to search and expand it | Same immutable source and recall by search. Here a model's summary never stands in for the text |
| [ARC](https://arxiv.org/abs/2607.25066) (Dang et al., 2026) | An append-only store of tool observations, a view rebuilt before each call, recall by address under a budget | Same recall by address, and the refusal of a recall that does not fit |
| [LANTERN](https://arxiv.org/abs/2606.05182) (Subramani, 2026) | Archives every turn, hybrid retrieval with rank fusion, probe questions, and a failure analysis that found a blind spot for configuration values | The fusion constant, the value search and model-free probes (`cx probe`) follow it |
| [CogCanvas](https://arxiv.org/abs/2601.00821) (An, 2026) | Version 2 extracts decisions, facts and reminders grounded in quotes. Version 5, retitled "Fidelity Before Structure", reports that verbatim chunks beat extracted records | Its stated gaps prompted facts that replace facts here. Its later result agrees with keeping the text |
| [GrepMem](https://arxiv.org/abs/2611.25123) (Yang et al., 2026) and [Folio](https://arxiv.org/abs/2611.16627) (Ruan et al., 2026) | An append-only log read back by regular expression; bounded reading with handles to the source | Close in aim. This project adds ranked packets built by code, the checked map, and stored queries |
| [LEDGER](https://arxiv.org/abs/2611.20927) (Islam et al., 2026) and [Read Boundaries in Agent Memory](https://arxiv.org/abs/2611.19264) (2026) | Facts that change, each with its source and period; reads that mix revisions | Packets, catalogs and stored queries are pinned to a turn number, and a replaced fact keeps its link |
| [TallyMem](https://arxiv.org/abs/2610.19474) (Yang et al., 2026), [Evergreen](https://arxiv.org/abs/2604.26180) (Lee et al., 2026) and [DBToaster](https://arxiv.org/abs/1207.0137) (Ahmad et al., 2012) | Counting by code over a kept source log; checking claims about aggregates; keeping views current incrementally | `cx query` answers scoped counts by code and withholds an answer when the index lags or a record's scope is unknown |
| [Dense X](https://arxiv.org/abs/2312.06648) (Chen et al., 2023), [RAPTOR](https://arxiv.org/abs/2401.18059) (Sarthi et al., 2024) and [HippoRAG](https://arxiv.org/abs/2405.14831) (Gutiérrez et al., 2024) | Smaller retrieval units, a tree of summaries, a graph walked with personalized PageRank | Paragraphs here are exact byte ranges, not rewritten propositions. The upper levels (cards, the map) only point |
| [Don't Break the Cache](https://arxiv.org/abs/2601.06007) (Lumer et al., 2026) and [Token Reduction Is Not Cost Reduction](https://arxiv.org/abs/2607.12161) (Weinberger and Hozez, 2026) | Prompt caching cut cost by 27.8 to 81.4 percent across the models and strategies in the first paper's Table 2. In the second, compressing tool output cut tokens and raised the bill | The packet order described above, and cost reported with cache reads counted |
| [The Bitter Lesson for Agent Memory / Tardigrade](https://hatchery.build/blog/the-bitter-lesson-for-agent-memory) (Kumar / Hatchery, Dec 2026) | Append-only raw SQLite event log plus query-time `sessions_list`, `sessions_search`, `sessions_read` and `sessions_query` (SQL and FTS5) with zero write-time LLM calls (85.7% at \$4.73 against 70.7% at \$96.21 on DolphinBench) | `cx` adopts lossless tool-event sync (`events/events.jsonl` + `events_fts`), all four session/SQL primitives (`cx sql`, `cx sessions`, `sql` recall, MCP `cx_sessions_*`) and `index_policy: manual\|off`, and adds `seq <= cutoff` snapshot SQLite isolation, negation-aware `key_history`, and `cx evolve` compiler tuning |

More sources, with their context, are in [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) and [reports/2026-11-20-large-memory/README.md](reports/2026-11-20-large-memory/README.md).

## Tests

```sh
go test ./... -count=1
```

The suite runs the engine against scripted stand-ins for the vendor tools, as real processes, with no model call. It covers the cutting of turns into paragraphs and their byte addresses, stemmed search and fusion with the value search, quote checks on notes and requests bounded by tokens, a 1,200-turn history (about 1.3M tokens) in which every turn must be either sent or named, a 400 KB message split into parts, plans across vendors with quote checks, failover on rate limits, review by another vendor, the worktree allowlist, and the 800-turn planted-fact test.

## Repository map

| Path | What it is |
|---|---|
| `cmd/cx`, `internal/` | The `cx` binary and the engine |
| `docs/` | The architecture, the packet builder's design and measurements, the roadmap, and the experiment scripts |
| `reports/` | Dated experiment reports with their result files. The two files with titles in place of dates are literature reports written with model assistance |
| `examples/` | The model-free replays, and the Obsidian study with its model-written proposals |
| `idea-vault/` | One note per idea or result, kept with model assistance. Each evidence line quotes the file it cites, and `docs/experiments/vault_graph.py` checks every quote |
| `research_notes/` | Literature notes written with model assistance while designing the system. Their citations were not all checked against the sources. Treat them as leads, not as a survey |
| `apps/macos` | A small SwiftUI window over the `cx` binary |

## License, credit and citation

ContextlessAI was designed and developed by Tom Maciejewski.

The code and documents are released under the [Apache License 2.0](LICENSE): you may use, change and redistribute them, including commercially, provided you keep the copyright and [NOTICE](NOTICE) and say what you changed. Result files derived from third-party benchmarks keep their sources' terms, including a non-commercial condition for LoCoMo ([THIRD_PARTY.md](THIRD_PARTY.md)).

If you use the software or its results in research, please cite it. [CITATION.cff](CITATION.cff) has the entry, and GitHub shows it under "Cite this repository". Each release is archived on Zenodo: [10.5281/zenodo.24576849](https://doi.org/10.5281/zenodo.24576849) resolves to the latest version, and version 0.1.0 is [10.5281/zenodo.24576850](https://doi.org/10.5281/zenodo.24576850). Contributions are welcome under the same license ([CONTRIBUTING.md](CONTRIBUTING.md)).

## Lineage

The vendor adapters, the sandbox, the sizing rules and the routing tables were generalized from two earlier private projects by the same author, BookWriter v2 and MultiAIWorkspace.
