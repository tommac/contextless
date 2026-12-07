# Bitter Lesson Multi-Session & Snapshot SQL Benchmark

This directory provides a **100% Apache-2.0 redistributable, zero-API-key** benchmark testing the mechanisms of Arjun Kumar's *"The Bitter Lesson for Agent Memory"* (Hatchery / Tardigrade, December 2026) inside **ContextlessAI (`cx`)**, and measuring where snapshot-isolated SQL + negation-aware `key_history` improve upon unscoped raw FTS5.

## Quickstart (Zero Model Calls, \$0 Spend)

```sh
go build -o bin/cx ./cmd/cx
python3 examples/bitter-lesson-bench/study.py --cx ./bin/cx
python3 examples/bitter-lesson-bench/compare_helios.py --cx ./bin/cx
python3 examples/bitter-lesson-bench/evolve_bench.py --cx ./bin/cx
python3 -m unittest discover -s examples/bitter-lesson-bench

# Optional: materialize the 12-session workspace into /tmp/cx-bitter-demo to explore interactively
python3 examples/bitter-lesson-bench/study.py --cx ./bin/cx --seed /tmp/cx-bitter-demo
./bin/cx -config /tmp/cx-bitter-demo/config.yaml sessions bitterbench list
./bin/cx -config /tmp/cx-bitter-demo/config.yaml sessions bitterbench search "EADDRINUSE OR crc_seed"
./bin/cx -config /tmp/cx-bitter-demo/config.yaml sql bitterbench "SELECT session_id, kind, tool_name, bytes FROM events ORDER BY seq DESC LIMIT 5"
./bin/cx -config /tmp/cx-bitter-demo/config.yaml sql bitterbench -as-of 10 "SELECT key, raw_value, status FROM key_history WHERE status='active'"
```

## What Is Measured (Model-Free Retrieval & Query Accuracy)

`study.py` generates 12 multi-agent engineering sessions (6 Claude Code `.jsonl` logs with `tool_use`/`tool_result` blocks and 6 Codex rollout `.jsonl` logs with `function_call`/`function_call_output` items), syncs them via `cx sync` under `index_policy: manual` (`0` write-time LLM calls), and evaluates **24 deterministic queries** across four categories, **6 adversarial SQL/snapshot-isolation checks**, and a **12-check Beyond-FTS5 Four-Pillar Suite**:

1. **`tool_only_fact` (`6` tasks)**: Exact ports (`7441`), `commit_index` values, CRC seeds, SSTable filenames (`000817.sst`), and gRPC frame byte counts recorded exclusively inside raw tool calls/outputs while assistant prose only states that the issue was resolved.
   - `prose_compacted` (`0/6`) and `prose_search` (`0/6`) lose every answer at ingest/selection time; `raw_fts_unscoped` (`6/6`) and `cx_bitter_lesson` (`6/6`) recover all 6 via `events_fts`.
2. **`relational_sql_agg` (`6` tasks)**: Exact cross-session counts, tool-kind aggregations, and session joins (`SELECT COUNT(DISTINCT session_id) FROM events WHERE tool_name = 'Bash'`).
   - `cx_bitter_lesson` (`cx sql`) recovers **6/6** deterministically.
3. **`negated_and_superseded` (`6` tasks)**: Parameters updated across sessions alongside explicit negated cautions (`"Do not set gateway_workers=64"`, `"Avoid raft_election_ms=9999"`).
   - Unscoped top-1 FTS5 (`raw_fts_unscoped`) is lured by negated/stale mentions (`0/6`), whereas `ContextlessAI`'s clause-negation-filtered `key_history` table inside `cx sql` recovers **6/6**.
4. **`temporal_as_of_cutoff` (`6` tasks)**: Point-in-time historical queries (`-as-of SEQ`) prior to later hotfixes.
   - Unscoped live SQL/FTS leaks later sessions (`0/6`), whereas `cx sql -as-of SEQ` physically omits rows `> SEQ` and reconstructs point-in-time active status (**6/6**).
5. **Adversarial SQL & Snapshot Isolation (`6/6` checks)**: Verifies rejection of `DROP`, `ATTACH`, `PRAGMA`, and multi-statement `;` chaining, absence of internal `runs`/`provider_health` tables from `sqlite_master`, and zero future `events_fts` leakage at `-as-of`.
6. **Beyond-FTS5 Four-Pillar Verification (`12/12` checks)**:
   - *Negation & silent supersession (`3/3`)*: `"never set X=999"` in an early subsystem spec vs. a later `"set X=128"` with zero shared topic words (plus contrastive `"instead of pool_cap=444, set pool_cap=64"`), verified across `key_history` SQL and 1-pass `cx packet` (`key_supersede_tokens`).
   - *Time-travel / fork isolation (`3/3`)*: `cx packet -as-of`, `cx fork -as-of`, and negative `-as-of` rejection without read-boundary skew.
   - *Byte-verified quotes & stale-answer invalidation (`3/3`)*: SHA-256 `cx watch -offline` anchor verification, zero false alerts on negated cautions (`"never set X=777"`), automatic staleness on zero-overlap updates (`"set X=512"`) while `-as-of` receipts stay `current`, and SHA-256 tamper detection on disk edits.
   - *Autoresearch-style `$0` compiler self-tuning (`3/3`)*: `cx evolve` strict 3-way `Train / Val / Held-Out` split across singleton categories, `5-miss` convergence stop, and duplicate probe-ID rejection.

## Autonomous Self-Improving Compiler Loop (`cx evolve` / `evolve_bench.py`)

`evolve_bench.py` (`Chronos-180`) builds a 24-session, 342-turn, 60-tool-event systems archive and **180 hard unsaturated questions** across 6 families (`tool_only_event`, `zero_overlap_supersede`, `split_qa_reply`, `multi_session_pair`, `rare_id_bridge`, `vocab_flooded_value`) under a strict **900-token** ranked packet cap (`relevant_tokens = 900`, `0` model calls):

- Deterministic stratified 3-way split: **60 Train + 60 Validation (`120` Dev)** for hill-climbing, and **60 Locked Blind Held-Out** evaluated once at the end.
- Each step proposes one compiler mutation around the current incumbent, **keeps** strictly improving mutations without validation regression (resetting the miss counter to `0`), **reverts** flat/regressing tweaks, and **stops automatically after 5 consecutive non-improving runs** (`-patience 5`).
- On `Chronos-180` (`cap = 900` tokens), `cx evolve` converges after 15 steps (6 improvements kept, 9 reverted), raising Blind Held-Out clean recovery from **`20/60` (`33.3%`, `703` tok)** on pre-evolve baseline and **`30/60` (`50.0%`, `859` tok)** on Tardigrade 1-pass FTS5 to **`60/60` (`100.0%`, `790` tok)** (up from `59/60` prior to the `KeySupersedeTokens` score-boost eviction fix).

## Live Blind-Judged Model Answer Verification ([`reports/2026-12-06-bitter-lesson-live-answers/`](../../reports/2026-12-06-bitter-lesson-live-answers/README.md))

The live end-to-end evaluation (`gpt-5.4-2026-03-05` reader across all arms; cross-family Moonshot `kimi-code/k3.1-pro-highspeed` primary blind judge + `gpt-4o-2024-08-06` secondary blind judge, exact judge agreement `1.000`, Cohen's $\kappa = 1.000$ across all `600` `Chronos-180` answers) confirmed 1-for-1 transfer from offline retrieval to live answers on the **60 Locked Blind Held-Out questions**:

- **Token-matched 1-call arms (`$0` write LLM)**: `cx_base_900` **`0.333`** (`20/60`, `1,125` tok) $\to$ `tardigrade_fts5` **`0.500`** (`30/60`, `1,288` tok) $\to$ `cx_evolved_900` **`0.983`** (`59/60`, `1,179` tok; $p_{\text{Holm}} = 1.12 \times 10^{-8}$ vs. `tardigrade_fts5`, $p_{\text{Holm}} = 1.46 \times 10^{-11}$ vs. `cx_base_900`).
- **Against real iterative LLM compaction (`compacted_llm`)**: `cx_evolved_900` beat `gpt-5.4` rolling compaction **`0.983` vs. `0.833`** (`9W / 0L`, $p_{\text{Holm}} = 0.00391$) at `4.7x` fewer reader input tokens (`1,179` vs. `5,592`) and `0` vs. `85,639` write-time compaction tokens (`compacted_llm` scored `0/10` on zero-overlap supersessions).
- **Against multi-step live Tardigrade SQL (`tardigrade_sql` & 5-round `tardigrade_sql_r5`)**: `cx_full` (`1.000`, `60/60`, `1.05` calls) beat 2-round `tardigrade_sql` (`0.683`, `41/60`, `2.23` calls) by **`+0.317`** (`19W / 0L`, $p_{\text{Holm}} = 7.63 \times 10^{-6}$) and 5-round `tardigrade_sql_r5` (`0.767`, `46/60`, `2.23` calls) by **`+0.233`** (`14W / 0L`, $p = 1.22 \times 10^{-4}$).

Verify all committed live results and statistical tests offline (`$0` spend):

```sh
python3 reports/2026-12-06-bitter-lesson-live-answers/scripts/run_live_eval.py --verify-results
```
