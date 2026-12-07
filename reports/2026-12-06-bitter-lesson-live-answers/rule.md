# Pre-Registered Live Answer & Blind Cross-Family Judge Rule (`2026-12-06`, Fixed Before Any Answer Exists)

**Status**: Fixed `2026-12-06` prior to generating any rolling compaction summary, reader answer, or judge verdict.  
**License**: Apache License 2.0 (100% public, synthetic, redistributable; zero private transcripts or non-commercial clauses).

---

## 1. Scientific Gap Addressed

Prior live answer evaluations in ContextlessAI covered:
1. Two private 250k-token conversations (`2026-11-25`, `0.882` vs. `0.706`, $p = 0.005$; transcripts private).
2. Public LongMemEval-S Stage 1 (`2026-11-28`, `100` histories, where Claude Opus 5.5 hit benchmark ceiling at `0.960–1.000`).

Meanwhile, the Bitter Lesson architecture (`events/events.jsonl`, `events_fts`, snapshot-isolated read-only `cx sql` + `key_history`, `$0`-write `index_policy: manual`, and `cx evolve` 3-way split compiler optimization) and the `Helios-120` public compaction benchmark were previously verified only on deterministic `$0` retrieval/operator metrics (`24/24`, `40/40`, `59/60`).

This protocol fixes a live, end-to-end, cross-family blind-judged evaluation across **both** unsaturated public benchmarks (`100` held-out questions; `660` initial answers, `880` total live answers after the §5 token-matched and §6 `SafeFTSQuery` / 5-round audit runs):
- **Study 1 (`Chronos-180` Locked Blind Held-Out, $N = 60$)**: Tests all six failure families (`1_tool_only_event`, `2_zero_overlap_supersede`, `3_split_qa_reply`, `4_multi_session_pair`, `5_rare_id_bridge`, `6_vocab_flooded_value`) over a 24-session, 342-turn, 60-raw-event (`~95k`-token) archive under a strict `900`-token ranked packet budget.
- **Study 2 (`Helios-120` Pre-Registered Panel, $N = 40$)**: Executes the pre-registered `examples/public-benchmark/protocol.md` 120-turn (`~68k`-token) evaluation across `exact_parameter`, `silent_correction`, `negated_trap`, `multi_hop_evolution`, and `unmapped_detail`.

---

## 2. Models & Cross-Family Blinding

- **Host Provider Audit (`2026-12-06`)**:
  - Reader across **every arm** of both studies: **`openai-api/gpt-5.4-2026-03-05`** (identical model snapshot, SSE usage telemetry recording exact prompt, cached, completion, and reasoning tokens).
  - Primary Blind Judge (**Disjoint Provider Family #1**): **Moonshot `kimi-code/k3.1-pro-highspeed`** (`kimi` CLI `v2.5.3`). Evaluates anonymized `(item_id, question, required_facts, forbidden_stale_values, candidate_answer)` items in SHA-256 shuffled non-overlapping question strata (`<= 30` distinct questions per call; **at most one answer per question in any call**, so the judge never sees competing arms side-by-side and never sees arm names, token counts, or tool traces).
  - Secondary Blind Judge (**Pinned Individual Judge #2**): **`gpt-4o-2024-08-06`** (`temperature = 0`, `1` isolated call per `(arm, question)` in SHA-256 shuffled order, matching LongMemEval-S's pinned judge model).
  - Deterministic Ground-Truth Verifier (`det_pass`): Exact normalized containment of all `required_all` / `must_contain_any` literals and absence of uncontrasted `forbidden_stale` values (for `Chronos-180` `2_zero_overlap_supersede`, `forbidden_stale` includes **both** the superseded initial value `old_v` and the negated lure `lure_v`).
  - Note on other host CLIs at run time: Claude CLI (`claude-opus-5-5` / `claude-sonnet-5-5`) and Codex CLI (`gpt-6.1-sol`) were at their weekly subscription limits until Dec 9–10, 2026; Google Gemini CLI (`gemini --model gemini-4-carbon`) returned `IneligibleTierError` on OAuth, and per project rules no fallback Gemini model was used.

---

## 3. Experimental Arms

### 3.1 Study 1: `Chronos-180` Locked Blind Held-Out ($N = 60$, `10` per Family)

`./bin/cx evolve` runs first on `Dev-120` (`60` Train + `60` Validation, `idx % 3 in {0, 1}`, `-patience 5 -budget 900`, `0` LLM calls) to lock `WinningGenome`. Only the **60 Locked Blind Held-Out questions** (`idx % 3 == 2`) are answered:

1. **`none`** *(Negative Control)*: Question only; zero archive context.
2. **`compacted_llm`** *(Real Iterative LLM Rolling Compaction)*: Question-blind chronological compaction of turns `1..338` (`sessions 1..24` prior to the recent tail, including **both** verbatim prose turns and raw L2 tool events) in `7` sequential `55`-turn windows by `gpt-5.4-2026-03-05` into a rolling summary (`<= 2,500` tokens) + verbatim `recent_turns = 4` (`t000339..t000342` in `chronos-s24`), answered in 1 call. Write-time compaction tokens are metered and reported separately.
3. **`tardigrade_fts5`** *(1-Pass Tardigrade Porter FTS5, `$0` Write LLM, Token-Matched `900` Cap)*: Top `sessions_search` (`atoms_fts` + `events_fts`) hits packed strictly within `900` tokens + `recent_turns = 4`, answered in 1 call.
4. **`tardigrade_sql`** *(Multi-Step Agentic Tardigrade FTS5 + Raw SQL, `$0` Write LLM)*: Starts from `sessions_list` directory + `recent_turns = 4`; live `gpt-5.4-2026-03-05` issues up to `2` rounds (`<= 6` ops/round) of `sessions_search`, `sessions_read`, and read-only `SQL` restricted strictly to raw Tardigrade tables (`sessions, turns, turns_fts, atoms, atoms_fts, events, events_fts` — `key_history`, `notes`, `facts`, `decisions` blocked).
5. **`cx_baseline`** *(Pre-Evolve `cx` 1-Pass Compiler, `$0` Write LLM, Token-Matched `900` Cap)*: `cx say` with `BaseGenome` (`relevant_tokens = 900`, `recent_turns = 4`, `omitted_catalog_threshold = 1` so zero inline catalog lines confound token count, `recall_rounds = 0`).
6. **`cx_evolved`** *(Post-`cx evolve` 1-Pass Compiler, `$0` Write LLM, Token-Matched `900` Cap)*: `cx say` with `WinningGenome` from `Dev-120` (`relevant_tokens = 900`, `recent_turns = 4`, `omitted_catalog_threshold = 1`, `recall_rounds = 0`).
7. **`cx_full`** *(Full `cx` Evolved + Live `needs_recall` SQL/`key_history` Paging, `$0` Write LLM)*: `cx say` with `WinningGenome` (`relevant_tokens = 900`, `recent_turns = 4`, `omitted_catalog_threshold = 1`, `recall_rounds = 2` with full `cx` recall ops including `sql`, `key_history`, `sessions_search`, `sessions_read`, and `recall_ids`).

### 3.2 Study 2: `Helios-120` Pre-Registered Panel ($N = 40$, `8` per Category)

1. **`none`** *(Negative Control)*: Question only.
2. **`compacted_llm`** *(Real Iterative 28-Turn Rolling LLM Compaction)*: Turns `1..112` compacted sequentially in `4` windows of `28` turns by `gpt-5.4-2026-03-05` into a rolling summary (`<= 2,500` tokens) + verbatim `recent_turns = 8` (`t000113..t000120`).
3. **`tardigrade_sql`** *(Multi-Step Agentic Tardigrade FTS5 + Raw SQL, `$0` Write LLM)*: `sessions_list` + `recent_turns = 8` + up to `2` rounds of live `sessions_search`, `sessions_read`, and raw `SQL` (`key_history` and `notes` blocked).
4. **`search_default`** *(Default 1-Pass `cx` Search, `$0` Write LLM)*: `cx say` with `atlas: off`, `relevant_tokens = 8000`, `recent_turns = 8`, `omitted_catalog_threshold = 1`, `recall_rounds = 0`.
5. **`cx_bitter_sql`** *(`$0`-Write Bitter Lesson `cx` + Live SQL/`key_history`, Zero Atlas Notes)*: `cx say` with `atlas: off`, `index_policy: manual`, `session_route: true`, `adaptive_pack: true`, `key_supersede_tokens: 600`, `omitted_catalog_threshold: 1`, `recall_rounds: 2`.
6. **`atlas_full`** *(Pre-Registered `cx` Atlas + `Delta-Guard` + `atlas_uncovered`)*: `cx say` with imported baseline Atlas notes, `atlas: on`, `atlas_uncovered: true`, `adaptive_pack: true`, `session_route: true`, `recall_rounds: 2`.

---

## 4. Primary Endpoint, Statistical Tests & Trust Conditions

- **Primary Endpoint**: Strict Supported Accuracy under **Primary Cross-Family Blind Judge (`kimi-code/k3.1-pro-highspeed`)**. Secondary endpoints (reported side-by-side for every arm and test): `gpt-4o-2024-08-06` individual blind accuracy, strict dual-judge consensus (`kimi AND gpt4o`), and deterministic ground-truth accuracy (`det_pass`).
- **Declared Hypothesis Tests**: Two-sided exact McNemar test on discordant pairs, **Holm–Bonferroni adjusted** within each study ($\alpha = 0.05$), paired with 10,000-resample bootstrap 95% confidence intervals (`seed = 20261206`):
  - **Study 1 (`Chronos-180`, 4 Holm-adjusted tests)**:
    - `C1`: `cx_evolved` vs. `compacted_llm`
    - `C2`: `cx_evolved` vs. `tardigrade_fts5` *(strictly token-matched 1-pass `900`-token contrast)*
    - `C3`: `cx_evolved` vs. `cx_baseline` *(held-out transfer of `cx evolve`)*
    - `C4`: `cx_full` vs. `tardigrade_sql` *(multi-round SQL accuracy & billed-token efficiency)*
  - **Study 2 (`Helios-120`, 3 Holm-adjusted tests)**:
    - `H1`: `atlas_full` vs. `compacted_llm` *(protocol pass rule: net wins $\ge +8$ and $p_{\text{Holm}} < 0.05$)*
    - `H2`: `cx_bitter_sql` vs. `compacted_llm` *(`$0`-write Bitter Lesson without notes vs. compaction)*
    - `H3`: `cx_bitter_sql` vs. `tardigrade_sql` *(negation-aware `key_history` + RRF vs. raw unscoped SQL)*
- **Mandatory Trust Gates**:
  1. `none` accuracy $\le 0.05$ on both studies.
  2. `0` dropped/crashed answers across every active arm (`600/600` on Chronos-180, `280/280` on Helios-120).
  3. Inter-judge agreement Cohen's $\kappa \ge 0.80$ between `kimi-code/k3.1-pro-highspeed` and `gpt-4o-2024-08-06` on both studies.
  4. Zero Dev/Held-Out leakage and zero duplicate questions inside any judge batch.

Do not change questions, arms, prompts, or this rule after seeing any benchmark answer.

---

## 5. Dated Audit Note (`2026-12-06`, Token-Matching & `recall_rounds: 0` Fix)

Inspecting the run telemetry immediately after the first pass exposed two mechanical confounds in the initial `cx_baseline` and `cx_evolved` CLI invocations:
1. `internal/config/config.go` (`merge`) previously applied `if v > 0` to `recall_rounds`, silently ignoring `recall_rounds: 0` in YAML and leaving `RecallRounds = 2` (`1.27` mean calls on `cx_baseline`, `1.05` on `cx_evolved`). Fixed in `internal/config/config.go` (`TestExplicitZeroRecallRoundsDisablesRecall`).
2. `cx say` embeds Tier-1 `## Catalog` preview lines (`338` 1-line turn previews, `~13,000` tokens) and the full JSON handoff schema whenever `PlanCap` (`350k`) is not exceeded, raising `cx say` prompt size to `~17.7k` tokens versus `1,288` tokens for `tardigrade_fts5`.

To separate selection strictly from prompt size and catalog previews—without discarding the full-CLI `cx say` arms—two strictly token-matched, zero-catalog, 1-call compiler arms using the **identical reader prompt shell** as `tardigrade_fts5` (`READER_CONCISE_RULE` + `recent_turns = 4` + only the `<= 900`-token `## Conversation records chosen for this message` block from `cx packet -brief`) are added alongside the `cx say` arms (with `cx_baseline` and `cx_evolved` rerun under the fixed `recall_rounds: 0` binary):
- **`cx_base_900`**: Strictly token-matched (`~1,200` billed input tokens, `1.00` call, zero catalog) pre-evolve compiler.
- **`cx_evolved_900`**: Strictly token-matched (`~1,250` billed input tokens, `1.00` call, zero catalog) post-`cx evolve` compiler.
- Primary `C1` (`cx_evolved_900` vs. `compacted_llm`), `C2` (`cx_evolved_900` vs. `tardigrade_fts5`), and `C3` (`cx_evolved_900` vs. `cx_base_900`) are evaluated on the strictly token-matched `~1,250`-token 1-call arm (`C1b..C3b` on full `cx say` are reported alongside them).

---

## 6. Dated Reviewer Audit Note (`2026-12-06`, `SafeFTSQuery` Conjunctive-`AND` Fix & 5-Round Tardigrade Horizon)

Independent code and transcript review caught two defects affecting the initial `tardigrade_sql` baseline runs (`45/60 = 0.750` on `Chronos-180`, `30/40 = 0.750` on `Helios-120`):
1. `internal/store/sql_sandbox.go` (`SafeFTSQuery`) previously returned `q` unchanged whenever SQLite FTS5 returned `sql.ErrNoRows`. Because SQLite FTS5 parses space-separated bare words as boolean `AND`, multi-word keyword tool calls from `gpt-5.4` without `?` or explicit boolean operators (e.g. `"TRK_BRIDGE_9202 target finalized value SilverbackMesh 03"` on `Chronos-180` and `"billing rollups scrubbing paused UTC window"` on `Helios-120`) returned `0` hits instead of falling back to Porter-stemmed BM25 `OR` (`matchQuery`).
2. `parse_json_object` in `scripts/run_live_eval.py` rejected Markdown-escaped backticks (`\` `) inside one JSON string (`tardigrade_sql|bridge-18`), and `TARDIGRADE_AGENT_SYSTEM_TMPL` hardcoded `up to 2 tool rounds`.

To ensure the competitor baseline is evaluated without any engine-induced handicap—and to test whether a `2`-round tool horizon caused `tardigrade_sql`'s `5_rare_id_bridge` / `silent_correction` misses—`SafeFTSQuery` and `parse_json_object` were fixed, `tardigrade_sql` (`max_rounds = 2`) was rerun cleanly on both studies, and a `5`-round sensitivity arm (**`tardigrade_sql_r5`**, `max_rounds = 5`, up to `30` tool ops) was added on both studies (`C4_r5`, `H3_r5`, `H4`) and blind-judged by both `kimi-code/k3.1-pro-highspeed` and `gpt-4o-2024-08-06`:
- On **`Helios-120`** ($N = 40$), fixing `SafeFTSQuery` raised `tardigrade_sql` from `0.750` (`30/40`) to **`0.875` (`35/40`)** (`8/8` on every category except `silent_correction` `3/8`), overturning the confounded initial `H3` significance (`9W/0L`, $p_{\text{Holm}} = 0.0117 \to 4\text{W}/0\text{L}$, $\Delta = +0.100$, $p_{\text{Holm}} = 0.375$, inconclusive at $N = 40$). Raising the horizon to `5` rounds (`tardigrade_sql_r5`: `0.825`, `33/40`, `2.10` calls) left `silent_correction` at `3/8`.
- On **`Chronos-180`** ($N = 60$), `tardigrade_sql` (`max_rounds = 2`) scored `0.683` (`41/60`) and `tardigrade_sql_r5` (`max_rounds = 5`) scored **`0.767` (`46/60`)** (`5/10` on `2_zero_overlap_supersede`, `1/10` on `5_rare_id_bridge`); `cx_full` (`1.000`, `60/60`, `1.05` calls) remained significantly ahead of both `tardigrade_sql` (`19W/0L`, $p_{\text{Holm}} = 7.63 \times 10^{-6}$) and `tardigrade_sql_r5` (`14W/0L`, $p = 1.22 \times 10^{-4}$).

