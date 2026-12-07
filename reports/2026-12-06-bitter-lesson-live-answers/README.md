# Live Blind-Judged Multi-Session Evaluation: Compaction vs. Tardigrade FTS5/SQL vs. ContextlessAI (`2026-12-06`)

This directory contains the pre-registered protocol ([rule.md](rule.md)), reproducible harness ([scripts/run_live_eval.py](scripts/run_live_eval.py)), unit tests ([scripts/test_live_eval.py](scripts/test_live_eval.py)), and complete answer/verdict logs (`results/`) closing the live reader gap between deterministic retrieval benchmarks and end-to-end LLM question answering across **100 held-out questions (`880` live answers)** on two public, 100% Apache-2.0 synthetic systems corpora:

1. **Study 1 — `Chronos-180` Locked Blind Held-Out ($N = 60$ unseen questions, `600` answers across `10` arms)**: 24 sessions, 342 turns, 60 raw L2 Bash/error tool events (`~95,000` tokens), 6 unsaturated failure families (`10` unseen questions each), strict `900`-token ranked budget. `cx evolve` tuned strictly on `Dev-120` (`60` Train + `60` Val, `0` LLM calls, `-patience 5`); only the `60` Locked Blind Held-Out questions entered live evaluation.
2. **Study 2 — `Helios-120` Pre-Registered Panel ($N = 40$ questions, `280` answers across `7` arms)**: 6 sessions, 120 turns (`~68,000` tokens), 5 pre-registered categories (`8` questions each; [examples/public-benchmark/protocol.md](../../examples/public-benchmark/protocol.md)).

---

## 0. In Plain English (No AI or Computer Science Background Needed)

Imagine hiring a smart assistant for a month-long project. Every Friday, to keep their desk tidy, they **shred the original emails, spreadsheets, and error logs** and replace them with a **one-page summary** written from memory. By week three, predictable mistakes creep in:

1. **Shredded receipts**: Exact port numbers, error codes, and settings that were inside raw computer logs disappear because they didn't seem important enough for the summary.
2. **Warnings confused with instructions**: A safety note saying *"Never set the limit to 999"* gets misread by basic keyword search because it has all the right topic words, while a brief Friday memo saying *"Change X to 128"* gets missed because it didn't repeat the project's full name.
3. **Outdated answers**: When a rule changes in week three, nobody tells you which week-one answers are now wrong—or what the rule actually was back on Tuesday if you need to audit a past decision.

**ContextlessAI (`cx`) takes a different approach—like an accountant's ledger paired with a self-improving librarian:**
- **Never shred the originals**: Every message and raw tool output is saved word-for-word in a local folder with a digital tamper-evident seal.
- **Read the room, not just keywords**: Plain software code (requiring **$0 in extra AI calls** while you work) separates *"do NOT use 999"* warnings from active rules, connects brief later updates to earlier plans, locks historical *"as-of Tuesday"* checks so future changes cannot leak backward, and flags saved answers when a later update makes them stale.
- **Practice on past questions (`cx evolve`)**: Before answering new questions, the search rules test small tweaks on practice questions—keeping changes that find more right passages, throwing away changes that do worse, and stopping automatically after 5 tries with no improvement.

In our blind test of **880 real AI answers** (where two independent AI judges from different companies graded every answer without knowing which system produced it, agreeing **600 out of 600 times** on the main 24-session test):
- Basic keyword search answered **50%** correctly (`30/60`).
- Multi-step database search answered **68%–77%** (`41–46/60`).
- Rolling AI summarization answered **83%** (`50/60`)—and got **0 out of 10** when settings were quietly updated in later sessions.
- **ContextlessAI answered 98.3% (`59/60`) in a single step—and 100% (`60/60`) when allowed to open one extra page—while spending $0 on background AI summaries.**

![Blind-judged answer accuracy on 60 locked held-out Chronos-180 questions](../../docs/figures/chronos-180-chart.svg)

![Chronos-180 cx evolve self-improvement terminal trace](../../docs/figures/chronos-180-terminal.svg)

---

## 1. Headline Findings for AI & Systems Engineers (Including Falsified Expectations)

- **1-for-1 Transfer from `$0` Compiler Evolution to Live Blind-Judged Answers (`Chronos-180`, $N = 60$)**: Under identical reader (`gpt-5.4-2026-03-05`), identical 1-call prompt shell, `$0` write-time LLM calls, and **fewer billed input tokens** (`1,179` vs. `1,288`), `cx_evolved_900` lifts blind cross-family accuracy from **`0.333` (`20/60`)** on `cx_base_900` ($p_{\text{Holm}} = 1.46 \times 10^{-11}$) and **`0.500` (`30/60`)** on `tardigrade_fts5` ($p_{\text{Holm}} = 1.12 \times 10^{-8}$) to **`0.983` (`59/60`)**—matching the offline deterministic retrieval curve (`20/60 -> 30/60 -> 59/60`) verbatim. Enabling live `needs_recall` (`cx_full`, `1.05` mean calls) reaches **`1.000` (`60/60`)**, beating both 2-round `tardigrade_sql` (`0.683`, `41/60`, `19W / 0L`, $p_{\text{Holm}} = 7.63 \times 10^{-6}$) and 5-round `tardigrade_sql_r5` (`0.767`, `46/60`, `14W / 0L`, $p = 1.22 \times 10^{-4}$).
- **Where Real Frontier LLM Compaction Holds Up vs. Where It Breaks (`compacted_llm`)**: Rather than using a heuristic compaction script, we ran **real question-blind iterative LLM compaction** with `gpt-5.4-2026-03-05` over both prose turns and raw tool events:
  - On 4-window / 120-turn **`Helios-120`** (`~40` total parameters), paying `24,615` write-time compaction tokens allowed `gpt-5.4` to maintain a complete parameter bullet list in `~2,500` tokens, scoring **`1.000` (`40/40`)**—tying `atlas_full` (`1.000`) and falsifying the heuristic `compacted_sim` prediction (`14/40`) at the 6-session scale.
  - On 7-window / 24-session **`Chronos-180`** (`180+` competing subsystems, codes, tickets, and terse `key=new_val` maintenance bulletins), the same real `gpt-5.4` rolling compactor (`85,639` write-time tokens) collapsed to **`0/10` (`0.000`)** on `zero_overlap_supersede` (`0.833` overall), losing to `$0`-write `cx_evolved_900` **`9W / 0L`** ($\Delta = +0.150$, $p_{\text{Holm}} = 0.00391$) at **`4.7x` fewer reader input tokens** (`1,179` vs. `5,592`) and **`0` write-time LLM tokens**.
- **Fair Tardigrade SQL Baseline & 5-Round Horizon Ablation (`tardigrade_sql` vs. `tardigrade_sql_r5`)**:
  - Fixing a `SafeFTSQuery` conjunctive-`AND` zero-hit bug ([rule.md §6](rule.md)) lifted `tardigrade_sql` on **`Helios-120`** from `0.750` (`30/40`) to **`0.875` (`35/40`)**—hitting `8/8` on `exact_parameter`, `multi_hop_evolution`, `negated_trap`, and `unmapped_detail`, and overturning an initially confounded `H3` claim (`cx_bitter_sql` `39/40 = 0.975` vs. `tardigrade_sql` `35/40 = 0.875` is `4W / 0L`, $\Delta = +0.100$, $p_{\text{Holm}} = 0.375$, inconclusive at $N = 40$, with all 4 misses in `silent_correction` `7/8` vs. `3/8`).
  - Raising the tool cap to `5` rounds (`tardigrade_sql_r5`) left `Helios-120` `silent_correction` unchanged at `3/8` (`33/40 = 0.825`) and lifted `Chronos-180` from `41/60` (`0.683`) to `46/60` (`0.767`, `2.23` mean calls): once the agent reads an authoritative early spec turn or scopes a ticket search to the originating session (`chronos-s07`), it voluntarily terminates early rather than scanning later sessions for unannounced `key=new_val` updates or cross-session ticket resolutions.
- **Cross-Family Blind Judge Reliability**: Moonshot `kimi-code/k3.1-pro-highspeed` (evaluating anonymized non-overlapping question strata with zero arm labels) and `gpt-4o-2024-08-06` (`temperature = 0`, isolated 1-item calls) achieved **`1.000` exact agreement (Cohen's $\kappa = 1.000$)** across all `600` `Chronos-180` answers and **`0.982` agreement ($\kappa = 0.945$)** across all `280` `Helios-120` answers (`0` dropped runs across `880` total evaluations; all `5/5` trust gates passed).

---

## 2. Study 1 Results: `Chronos-180` Locked Blind Held-Out ($N = 60$)

### 2.1 Overall Accuracy, Token Economics & Latency

| Arm | Primary Blind Judge (`kimi` K3.1-Pro) | Secondary Blind Judge (`gpt-4o`) | Deterministic Exact (`det_pass`) | Mean Reader Input Tokens | Mean Calls | Write-Time LLM Tokens |
|---|---:|---:|---:|---:|---:|---:|
| `none` *(Question only floor)* | $0.000$ ($0/60$) | $0.000$ ($0/60$) | $0.000$ | $60$ | $1.00$ | $0$ |
| `cx_base_900` *(Pre-evolve compiler, token-matched)* | $0.333$ ($20/60$) | $0.333$ ($20/60$) | $0.333$ | $1,125$ | $1.00$ | $0$ |
| `tardigrade_fts5` *(1-pass Porter FTS5, token-matched)* | $0.500$ ($30/60$) | $0.500$ ($30/60$) | $0.500$ | $1,288$ | $1.00$ | $0$ |
| `cx_baseline` *(Pre-evolve full `cx say`, 0 recall)* | $0.633$ ($38/60$) | $0.633$ ($38/60$) | $0.633$ | $16,876$ | $1.00$ | $0$ |
| `tardigrade_sql` *(Multi-step live FTS5 + raw SQL, $\le 2$ rounds)* | $0.683$ ($41/60$) | $0.683$ ($41/60$) | $0.700$ | $9,800$ | $2.23$ | $0$ |
| `tardigrade_sql_r5` *(Multi-step live FTS5 + raw SQL, $\le 5$ rounds)* | $0.767$ ($46/60$) | $0.767$ ($46/60$) | $0.750$ | $10,705$ | $2.23$ | $0$ |
| `compacted_llm` *(Iterative `gpt-5.4` rolling compaction, 7 windows)* | $0.833$ ($50/60$) | $0.833$ ($50/60$) | $0.833$ | $5,592$ | $1.00$ | $85,639$ |
| **`cx_evolved_900`** *(Post-`cx evolve`, token-matched)* | **$0.983$ ($59/60$)** | **$0.983$ ($59/60$)** | $0.950$ | **$1,179$** | **$1.00$** | **$0$** |
| **`cx_evolved`** *(Post-`cx evolve` full `cx say`, 0 recall)* | **$0.983$ ($59/60$)** | **$0.983$ ($59/60$)** | $0.883$ | $16,932$ | $1.00$ | $0$ |
| **`cx_full`** *(Post-`cx evolve` `cx say` + live recall)* | **$1.000$ ($60/60$)** | **$1.000$ ($60/60$)** | $0.983$ | $17,759$ *(12.0k cached)* | $1.05$ | $0$ |

### 2.2 Pre-Registered Hypothesis Tests & Secondary Contrasts

| Test | Contrast ($N = 60$) | Discordant ($W / L / T$) | Accuracy $\Delta$ ($95\%$ Bootstrap CI) | Exact $p$ | Holm $p_{\text{adj}}$ | Verdict ($\alpha = 0.05$) |
|---|---|---:|---:|---:|---:|---|
| **C1** | `cx_evolved_900` vs. `compacted_llm` | **$9\text{W} / 0\text{L} / 51\text{T}$** | **$+0.150$** ($[+0.067, +0.250]$) | $0.00391$ | **$0.00391$** | **Significant** (`4.7x` fewer reader tok, `$0` write) |
| **C2** | `cx_evolved_900` vs. `tardigrade_fts5` | **$29\text{W} / 0\text{L} / 31\text{T}$** | **$+0.483$** ($[+0.367, +0.617]$) | $3.73 \times 10^{-9}$ | **$1.12 \times 10^{-8}$** | **Significant** (`1,179` vs. `1,288` tok, `1.00` call) |
| **C3** | `cx_evolved_900` vs. `cx_base_900` | **$39\text{W} / 0\text{L} / 21\text{T}$** | **$+0.650$** ($[+0.533, +0.767]$) | $3.64 \times 10^{-12}$ | **$1.46 \times 10^{-11}$** | **Significant** (`cx evolve` held-out transfer) |
| **C4** | `cx_full` vs. `tardigrade_sql` | **$19\text{W} / 0\text{L} / 41\text{T}$** | **$+0.317$** ($[+0.200, +0.433]$) | $3.81 \times 10^{-6}$ | **$7.63 \times 10^{-6}$** | **Significant** (`1.05` vs. `2.23` calls) |
| *C1b* | `cx_evolved` vs. `compacted_llm` *(full `cx say`)* | $10\text{W} / 1\text{L} / 49\text{T}$ | $+0.150$ ($[+0.050, +0.250]$) | $0.0117$ | *(secondary)* | Consistent on full `cx say` (`59/60` vs. `50/60`) |
| *C2b* | `cx_evolved` vs. `tardigrade_fts5` *(full `cx say`)* | $29\text{W} / 0\text{L} / 31\text{T}$ | $+0.483$ ($[+0.367, +0.617]$) | $3.73 \times 10^{-9}$ | *(secondary)* | Consistent (`59/60` vs. `30/60`) |
| *C3b* | `cx_evolved` vs. `cx_baseline` *(full `cx say`)* | $22\text{W} / 1\text{L} / 37\text{T}$ | $+0.350$ ($[+0.217, +0.483]$) | $5.72 \times 10^{-6}$ | *(secondary)* | Consistent (`59/60` vs. `38/60`) |
| *C4_r5* | `cx_full` vs. `tardigrade_sql_r5` *(5-round cap)* | **$14\text{W} / 0\text{L} / 46\text{T}$** | **$+0.233$** ($[+0.133, +0.350]$) | $1.22 \times 10^{-4}$ | *(sensitivity)* | Advantage holds at 5-round Tardigrade horizon |

*(Identical win/loss counts and $p$-values hold under Secondary Blind Judge `gpt-4o-2024-08-06` since inter-judge agreement on `Chronos-180` is `600 / 600 = 1.000`.)*

### 2.3 Per-Category Breakdown (`Chronos-180` Held-Out, `10` Unseen Questions per Family)

| Failure Family (`n = 10` each) | `compacted_llm` | `tardigrade_fts5` | `tardigrade_sql` | `tardigrade_sql_r5` | `cx_base_900` | `cx_evolved_900` | `cx_full` |
|---|---:|---:|---:|---:|---:|---:|---:|
| `1_tool_only_event` *(raw L2 Bash/error logs)* | $10/10$ | $10/10$ | $10/10$ | $10/10$ | $0/10$ | **$10/10$** | **$10/10$** |
| `2_zero_overlap_supersede` *(silent `key=new` + negated lure)* | $0/10$ | $0/10$ | $1/10$ | $5/10$ | $0/10$ | **$9/10$** | **$10/10$** |
| `3_split_qa_reply` *(subjectless `t_{k+1}` answer)* | $10/10$ | $0/10$ | $10/10$ | $10/10$ | $0/10$ | **$10/10$** | **$10/10$** |
| `4_multi_session_pair` *(early cause + late fix)* | $10/10$ | $10/10$ | $10/10$ | $10/10$ | $10/10$ | **$10/10$** | **$10/10$** |
| `5_rare_id_bridge` *(2-hop ticket token bridge)* | $10/10$ | $0/10$ | $0/10$ | $1/10$ | $0/10$ | **$10/10$** | **$10/10$** |
| `6_vocab_flooded_value` *(numbers in shared vocabulary)* | $10/10$ | $10/10$ | $10/10$ | $10/10$ | $10/10$ | **$10/10$** | **$10/10$** |
| **Total (`N = 60`)** | **$50/60$** | **$30/60$** | **$41/60$** | **$46/60$** | **$20/60$** | **$59/60$** | **$60/60$** |

**Forensic Analysis of Misses on `Chronos-180`**:
- `cx_evolved_900|sup-18`: The single miss out of 60 (`59/60`) occurred on Rhodonite (`rho_align_b`), where the active superseding atom (`rho_align_b=563`) fell just past the strict `900`-token ceiling and the reader reported the initial `rho_align_b=205` while correctly noting `9187` was forbidden. In `cx_full`, `rho_align_b=563` was answered (`60/60`).
- `cx_evolved|qa-24`: With `recall_rounds: 0` on full `cx say`, `Cronos-24`'s reply atom was displaced and the model honestly abstained rather than guessing (`cx_full` recalled `t000075` cleanly for `60/60`).
- `tardigrade_sql_r5` on `5_rare_id_bridge` (`1/10`) and `2_zero_overlap_supersede` (`5/10`): Even with `max_rounds = 5` and BM25 `OR` fallback, `gpt-5.4` averaged `2.23` calls—either answering after seeing `"SilverbackMesh-XX assigned to TRK_BRIDGE_92YY"` without chasing a second hop, or passing `session_id="chronos-s07"` on the follow-up search (`bridge-27`) and missing the resolution in `chronos-s21` (`t000327`). By contrast, `cx`'s deterministic 2-hop bipartite PPR lane (`rare_bridge_top = 4`) and `key_history` supersession reopen (`key_supersede_tokens = 360`) assemble both hops in Round 1 (`10/10` and `9/10` in 1 call).

---

## 3. Study 2 Results: `Helios-120` Pre-Registered Public Benchmark ($N = 40$)

### 3.1 Overall Accuracy & Pre-Registered Contrasts

| Arm | Primary Blind Judge (`kimi` K3.1-Pro) | Secondary Blind Judge (`gpt-4o`) | Deterministic Exact (`det_pass`) | Mean Reader Input Tokens | Mean Calls | Write-Time LLM Tokens |
|---|---:|---:|---:|---:|---:|---:|
| `none` *(Question only floor)* | $0.000$ ($0/40$) | $0.025$ ($1/40$) | $0.000$ | $54$ | $1.00$ | $0$ |
| `tardigrade_sql_r5` *(Multi-step live FTS5 + raw SQL, $\le 5$ rounds)* | $0.825$ ($33/40$) | $0.825$ ($33/40$) | $0.850$ | $6,954$ | $2.10$ | $0$ |
| `tardigrade_sql` *(Multi-step live FTS5 + raw SQL, $\le 2$ rounds)* | $0.875$ ($35/40$) | $0.875$ ($35/40$) | $0.825$ | $6,339$ | $2.15$ | $0$ |
| `search_default` *(Default 1-pass `cx`, `atlas: off`)* | $0.950$ ($38/40$) | $0.875$ ($35/40$) | $0.750$ | $10,766$ | $1.00$ | $0$ |
| **`cx_bitter_sql`** *(`$0`-write `cx`, zero Atlas notes)* | **$0.975$ ($39/40$)** | **$0.950$ ($38/40$)** | $0.900$ | $10,310$ | $1.00$ | $0$ |
| **`atlas_full`** *(Atlas + `Delta-Guard` + `uncovered`)* | **$1.000$ ($40/40$)** | **$1.000$ ($40/40$)** | $0.900$ | $16,137$ | $1.00$ | *(notes)* |
| `compacted_llm` *(Iterative `gpt-5.4` rolling compaction, 4 windows)* | $1.000$ ($40/40$) | $1.000$ ($40/40$) | $0.950$ | $2,529$ | $1.00$ | $24,615$ |

| Test | Contrast ($N = 40$) | Discordant ($W / L / T$) | Accuracy $\Delta$ ($95\%$ CI) | Exact $p$ | Holm $p_{\text{adj}}$ | Verdict |
|---|---|---:|---:|---:|---:|---|
| **H1** | `atlas_full` vs. `compacted_llm` | $0\text{W} / 0\text{L} / 40\text{T}$ | $+0.000$ ($[+0.000, +0.000]$) | $1.000$ | $1.000$ | Tie at ceiling (`1.000` each; compaction spent `24.6k` write tok) |
| **H2** | `cx_bitter_sql` vs. `compacted_llm` | $0\text{W} / 1\text{L} / 39\text{T}$ | $-0.025$ ($[-0.075, +0.000]$) | $1.000$ | $1.000$ | Inconclusive (`0.975` vs. `1.000`; `$0` vs. `24.6k` write tok) |
| **H3** | `cx_bitter_sql` vs. `tardigrade_sql` | $4\text{W} / 0\text{L} / 36\text{T}$ | $+0.100$ ($[+0.025, +0.200]$) | $0.125$ | $0.375$ | Inconclusive at $N=40$ (`7/8` vs. `3/8` on `silent_correction`; `32/32` tied elsewhere) |
| *H3_r5* | `cx_bitter_sql` vs. `tardigrade_sql_r5` *(5-round cap)* | $6\text{W} / 0\text{L} / 34\text{T}$ | $+0.150$ ($[+0.050, +0.275]$) | $0.0312$ | *(sensitivity)* | Unadjusted $p < 0.05$ (`39/40` vs. `33/40`) |
| *H4* | `atlas_full` vs. `tardigrade_sql_r5` *(5-round cap)* | $7\text{W} / 0\text{L} / 33\text{T}$ | $+0.175$ ($[+0.075, +0.300]$) | $0.0156$ | *(sensitivity)* | `8/8` vs. `3/8` on `silent_correction` (`40/40` vs. `33/40`) |

### 3.2 Per-Category Breakdown (`Helios-120`, `8` Questions per Category)

| Category (`n = 8` each) | `compacted_llm` | `tardigrade_sql` | `tardigrade_sql_r5` | `search_default` | `cx_bitter_sql` | `atlas_full` |
|---|---:|---:|---:|---:|---:|---:|
| `exact_parameter` | $8/8$ | $8/8$ | $8/8$ | $8/8$ | **$8/8$** | **$8/8$** |
| `silent_correction` *(zero-overlap hotfix)* | $8/8$ | $3/8$ | $3/8$ | $6/8$ | **$7/8$** | **$8/8$** |
| `negated_trap` *(`do not set key=trap`)* | $8/8$ | $8/8$ | $6/8$ | $8/8$ | **$8/8$** | **$8/8$** |
| `multi_hop_evolution` *(v1 $\to$ outage $\to$ v2)* | $8/8$ | $8/8$ | $8/8$ | $8/8$ | **$8/8$** | **$8/8$** |
| `unmapped_detail` *(zero Atlas notes)* | $8/8$ | $8/8$ | $8/8$ | $8/8$ | **$8/8$** | **$8/8$** |
| **Total (`N = 40`)** | **$40/40$** | **$35/40$** | **$33/40$** | **$38/40$** | **$39/40$** | **$40/40$** |

---

## 4. Threats to Validity & Remaining Limits

1. **Synthetic Engineering Corpora**: Both `Chronos-180` and `Helios-120` are 100% redistributable deterministic systems-engineering corpora rather than organic multi-week human transcripts. While this guarantees zero privacy restrictions and exact mechanistic isolation across 11 diagnostic categories, organic transcripts contain messier coreference and prose-only revisions without `key=val` syntax.
2. **One Answering Model (`gpt-5.4-2026-03-05`)**: This evaluation adds a second frontier provider family beyond Claude Opus 5.5 (used in `README.md` §4.1–4.1b and LongMemEval Stage 1), and uses a strictly disjoint provider family (`kimi-code/k3.1-pro-highspeed`) as primary blind judge. Weaker or smaller open-weight models may author worse SQL in `tardigrade_sql` or trigger `needs_recall` differently in `cx_full`.
3. **Compaction Scale Dependency**: Study 2 (`Helios-120`, 4 windows) vs. Study 1 (`Chronos-180`, 7 windows, 24 sessions, 180+ competing facts) shows that LLM compaction degradation is a function of **entity/parameter density divided by summary cap**, not turn count alone.

---

## 5. Reproducing & Auditing

```sh
# 1. Zero-API-key verification of all committed answers, blind labels, kappa, CIs, trust gates & Holm p-values:
python3 -m unittest discover -v -s reports/2026-12-06-bitter-lesson-live-answers/scripts -p "test_*.py"
python3 reports/2026-12-06-bitter-lesson-live-answers/scripts/run_live_eval.py --verify-results

# 2. Full live rerun from scratch (requires OpenAI key + Kimi CLI and --yes-spend-credits):
go build -o bin/cx ./cmd/cx
python3 reports/2026-12-06-bitter-lesson-live-answers/scripts/run_live_eval.py --cx ./bin/cx --yes-spend-credits
```
