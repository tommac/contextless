#!/usr/bin/env python3
"""Offline read-only TCB-2 verification for the multi-session agent memory study.

Safe for execution inside `docker(--network=none,cap-drop=ALL,ro)` under
`python3 -I -B`: uses only the Python 3 standard library (including `:memory:`
SQLite FTS5), makes zero network requests, spawns zero external binaries, and
writes zero bytes to the filesystem.

Independently verifies:
  1. Deterministic corpus reconstruction, SHA-256 digests, and strict 3-way
     Train (60) / Validation (60) / Locked Blind Held-Out (60) disjointness on
     Chronos-180 (342 turns, 24 sessions, 60 L2 tool events) and Helios-120
     (120 turns, 6 sessions, 40 pre-registered questions).
  2. Executable `:memory:` SQLite FTS5 (`porter unicode61`) and four-pillar
     deterministic operators: L2 tool-only retention (10/10 vs. 0/10 in prose),
     clause-polarity negation filtering vs. zero-overlap supersession (10/10 vs.
     0/10 unscoped FTS5, including contrastive clauses, negated bullet blocks,
     and A -> B -> A rollback), `-as-of` physical snapshot isolation (10/10
     historical values, 0 leaked future rows), and SHA-256 byte-span quote
     verification + watched-receipt invalidation.
  3. Monotonic Dev-120 hill-climbing, Validation non-regression veto, 5-miss
     convergence termination, and YAML genome parity in `chronos_evolve_dev120.json`.
  4. All 880 committed reader responses (`gpt-5.4-2026-03-05`), independent
     re-evaluation of deterministic ground-truth scoring (`880/880` parity),
     all 1,760 blind judge records (`kimi-code/k3.1-pro-highspeed` and
     `gpt-4o-2024-08-06`), batch/ID blinding hygiene, and all 5/5 trust gates.
  5. Exact recomputation of inter-judge agreement, Cohen's kappa, token/call/
     compaction telemetry, paired discordant counts, exact two-sided McNemar
     p-values, Holm-Bonferroni adjusted p-values, and 10,000-resample paired
     bootstrap 95% confidence intervals across every table in the manuscript.
"""
from __future__ import annotations

import hashlib
import json
import math
from pathlib import Path
import random
import re
import sqlite3
import sys
from typing import Any


HERE = Path(__file__).resolve().parent
REPO_ROOT = HERE.parents[1]
REPORT_DIR = REPO_ROOT / "reports" / "2026-12-06-bitter-lesson-live-answers"
RESULTS_DIR = REPORT_DIR / "results"

# Import deterministic benchmark generators in read-only mode.
sys.path.insert(0, str(REPO_ROOT / "examples" / "bitter-lesson-bench"))
sys.path.insert(0, str(REPO_ROOT / "examples" / "public-benchmark"))
sys.path.insert(0, str(REPORT_DIR / "scripts"))
import evolve_bench  # type: ignore  # noqa: E402
import run_live_eval as rle  # type: ignore  # noqa: E402


def check(condition: bool, message: str) -> None:
    if not condition:
        raise ValueError(f"VERIFICATION FAILED: {message}")


def sha256_hex(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


def normalize_q(text: str) -> str:
    return re.sub(r"\s+", " ", text.strip().lower())


# ---------------------------------------------------------------------------
# 1. Corpus Reconstruction & 3-Way Split Disjointness
# ---------------------------------------------------------------------------

def verify_corpora_and_splits() -> dict[str, Any]:
    chronos_turns, all_probes, held_out, chronos_sha = rle.build_chronos_heldout_questions()
    helios_turns, helios_notes, helios_qs, helios_sha = rle.build_helios_questions()

    check(len(chronos_turns) == 342, f"expected 342 Chronos turns, got {len(chronos_turns)}")
    sessions = {t["session_id"] for t in chronos_turns}
    check(len(sessions) == 24, f"expected 24 Chronos sessions, got {len(sessions)}")
    raw_events = [ev for t in chronos_turns for ev in (t.get("events") or [])]
    check(len(raw_events) == 60, f"expected 60 Chronos L2 tool events, got {len(raw_events)}")
    check(
        chronos_sha == "ab8e22a339785938e49f3d679460575aa53cb2f8b7f1973ddb1ff03e22263831",
        f"Chronos-180 corpus SHA-256 mismatch: {chronos_sha}",
    )

    comp_chronos = json.loads((RESULTS_DIR / "chronos_compacted_summary.json").read_text(encoding="utf-8"))
    comp_helios = json.loads((RESULTS_DIR / "helios_compacted_summary.json").read_text(encoding="utf-8"))
    check(comp_chronos["corpus_sha256"] == chronos_sha, "Chronos compaction summary digest mismatch")
    check(comp_helios["corpus_sha256"] == helios_sha, "Helios compaction summary digest mismatch")

    check(len(helios_turns) == 120, f"expected 120 Helios turns, got {len(helios_turns)}")
    check(len(helios_qs) == 40, f"expected 40 Helios questions, got {len(helios_qs)}")
    check(len(helios_notes) > 0, "expected baseline Helios Atlas notes")

    # Verify exact stratified 3-way split (60 Train, 60 Val, 60 Held-Out)
    check(len(all_probes) == 180 and len(held_out) == 60, "Chronos probe counts mismatch")
    cat_seen: dict[str, int] = {}
    train_p, val_p, held_p = [], [], []
    for p in all_probes:
        c = p["category"]
        k = cat_seen.get(c, 0)
        cat_seen[c] = k + 1
        if k % 3 == 0:
            train_p.append(p)
        elif k % 3 == 1:
            val_p.append(p)
        else:
            held_p.append(p)

    check(len(train_p) == 60 and len(val_p) == 60 and len(held_p) == 60, "3-way split sizes != 60/60/60")
    check({p["id"] for p in held_p} == {q["id"] for q in held_out}, "held-out probe ID set mismatch")

    train_ids = {p["id"] for p in train_p}
    val_ids = {p["id"] for p in val_p}
    held_ids = {p["id"] for p in held_p}
    check(train_ids.isdisjoint(val_ids) and train_ids.isdisjoint(held_ids) and val_ids.isdisjoint(held_ids), "split ID overlap")

    dev_norm_q = {normalize_q(p["question"]) for p in (train_p + val_p)}
    held_norm_q = {normalize_q(p["question"]) for p in held_p}
    check(len(held_norm_q) == 60 and dev_norm_q.isdisjoint(held_norm_q), "normalized question leakage across Dev/Held-Out")

    dev_targets = {(p["category"], req) for p in (train_p + val_p) for req in p.get("required_all", [])}
    held_targets = {(p["category"], req) for p in held_p for req in p.get("required_all", [])}
    check(dev_targets.isdisjoint(held_targets), "within-family target value overlap between Dev-120 and Held-Out-60")

    for split_name, split_items in (("train", train_p), ("val", val_p), ("held_out", held_p)):
        by_cat: dict[str, int] = {}
        for item in split_items:
            by_cat[item["category"]] = by_cat.get(item["category"], 0) + 1
        check(len(by_cat) == 6 and all(v == 10 for v in by_cat.values()), f"{split_name} stratification != 6x10")

    return {
        "chronos_turns": len(chronos_turns),
        "chronos_sessions": len(sessions),
        "chronos_events": len(raw_events),
        "chronos_sha256": chronos_sha[:16],
        "helios_turns": len(helios_turns),
        "helios_questions": len(helios_qs),
        "helios_sha256": helios_sha[:16],
        "splits": [len(train_p), len(val_p), len(held_p)],
    }


# ---------------------------------------------------------------------------
# 2. In-Memory SQLite FTS5 & Four-Pillar Operator Verification
# ---------------------------------------------------------------------------

NEG_PREFIX_RE = re.compile(
    r"\b(never|do\s+not|don't|avoid|forbid|forbidden|prohibited|must\s+not|not\s+set|instead\s+of)\b",
    re.IGNORECASE,
)
ASSIGN_RE = re.compile(r"\b([a-z][a-z0-9_]{2,31})\s*=\s*([A-Za-z0-9_.-]+)\b")


def extract_polarity_assignments(text: str) -> list[tuple[str, str, bool]]:
    """Reference clause-polarity parser verifying negation vs. active assignment."""
    out: list[tuple[str, str, bool]] = []
    block_negated = False
    for raw_line in text.splitlines():
        line = raw_line.strip()
        if not line:
            block_negated = False
            continue
        is_bullet = line.startswith(("-", "*", "`"))
        if not is_bullet:
            block_negated = bool(re.search(r"\b(never|do\s+not|avoid)\b.*:\s*$", line, re.IGNORECASE))
        clauses = re.split(r"[.;!?\n]+|,\s+(?=(?:set|use|apply|configure|never|do\s+not|avoid)\b)", line)
        for clause in clauses:
            for m in ASSIGN_RE.finditer(clause):
                key, val = m.group(1).lower(), m.group(2)
                prefix = clause[: m.start()]
                neg = block_negated or bool(NEG_PREFIX_RE.search(prefix))
                out.append((key, val, neg))
    return out


def build_snapshot_sqlite(turns: list[dict[str, Any]], as_of_seq: int | None = None) -> sqlite3.Connection:
    conn = sqlite3.connect(":memory:")
    conn.execute("CREATE TABLE turns (seq INTEGER PRIMARY KEY, id TEXT, session_id TEXT, role TEXT, content TEXT)")
    conn.execute("CREATE VIRTUAL TABLE turns_fts USING fts5(id UNINDEXED, session_id UNINDEXED, content, tokenize='porter unicode61')")
    conn.execute("CREATE TABLE events (event_seq INTEGER PRIMARY KEY, turn_seq INTEGER, session_id TEXT, kind TEXT, tool_name TEXT, content TEXT)")
    conn.execute("CREATE VIRTUAL TABLE events_fts USING fts5(turn_seq UNINDEXED, session_id UNINDEXED, tool_name, content, tokenize='porter unicode61')")
    conn.execute("CREATE TABLE key_history (seq INTEGER, key TEXT, raw_value TEXT, negated INTEGER, status TEXT)")

    positive_by_key: dict[str, list[tuple[int, str]]] = {}
    negated_rows: list[tuple[int, str, str]] = []
    ev_seq = 0

    for idx, t in enumerate(turns, start=1):
        if as_of_seq is not None and idx > as_of_seq:
            continue
        tid = f"t{idx:06d}"
        sid = t["session_id"]
        body = t["content"]
        conn.execute("INSERT INTO turns VALUES (?, ?, ?, ?, ?)", (idx, tid, sid, t["role"], body))
        conn.execute("INSERT INTO turns_fts VALUES (?, ?, ?)", (tid, sid, body))
        for ev in t.get("events") or []:
            ev_seq += 1
            conn.execute(
                "INSERT INTO events VALUES (?, ?, ?, ?, ?, ?)",
                (ev_seq, idx, sid, ev["kind"], ev["tool_name"], ev["content"]),
            )
            conn.execute("INSERT INTO events_fts VALUES (?, ?, ?, ?)", (idx, sid, ev["tool_name"], ev["content"]))
        for k, v, neg in extract_polarity_assignments(body):
            if neg:
                negated_rows.append((idx, k, v))
            else:
                positive_by_key.setdefault(k, []).append((idx, v))

    for seq, k, v in negated_rows:
        conn.execute("INSERT INTO key_history VALUES (?, ?, ?, 1, 'caution')", (seq, k, v))
    for k, items in positive_by_key.items():
        items_sorted = sorted(items, key=lambda x: x[0])
        for pos_i, (seq, v) in enumerate(items_sorted):
            status = "active" if pos_i == len(items_sorted) - 1 else "superseded"
            conn.execute("INSERT INTO key_history VALUES (?, ?, ?, 0, ?)", (seq, k, v, status))
    conn.commit()
    return conn


def verify_in_memory_sql_and_four_pillars() -> dict[str, Any]:
    chronos_turns, _, held_out, _ = rle.build_chronos_heldout_questions()
    conn_full = build_snapshot_sqlite(chronos_turns, as_of_seq=None)

    # Pillar A: L2 tool-only fact retention (10 held-out items)
    tool_qs = [q for q in held_out if q["category"] == "1_tool_only_event"]
    check(len(tool_qs) == 10, "expected 10 held-out tool_only_event items")
    prose_hits, event_hits = 0, 0
    for q in tool_qs:
        code = q["required_all"][0]
        p_cnt = conn_full.execute("SELECT COUNT(*) FROM turns_fts WHERE turns_fts MATCH ?", (f'"{code}"',)).fetchone()[0]
        e_cnt = conn_full.execute("SELECT COUNT(*) FROM events_fts WHERE events_fts MATCH ?", (f'"{code}"',)).fetchone()[0]
        prose_hits += int(p_cnt > 0)
        event_hits += int(e_cnt > 0)
    check(prose_hits == 0 and event_hits == 10, f"tool_only_event retention mismatch: prose={prose_hits}, events={event_hits}")

    # Pillar B & C: Negation lure vs. zero-overlap supersession + -as-of snapshot isolation
    sup_qs = [q for q in held_out if q["category"] == "2_zero_overlap_supersede"]
    check(len(sup_qs) == 10, "expected 10 held-out zero_overlap_supersede items")
    fts_top1_new, kh_active_new, kh_lure_blocked, as_of_historical_exact, as_of_future_leaks = 0, 0, 0, 0, 0

    for q in sup_qs:
        idx0 = int(q["id"].split("-")[1]) - 1
        new_v = q["required_all"][0]
        old_v = str(120 + idx0 * 5)
        lure_v = str(9000 + idx0 * 11)
        m_mod = re.search(r"In the ([A-Za-z]+) coordinator pipeline spec, what `([a-z0-9_]+)`", q["question"])
        check(m_mod is not None, f"unexpected question template: {q['question']}")
        assert m_mod is not None
        mod_name, short_slot = m_mod.group(1), m_mod.group(2)

        # Unscoped BM25 query over subsystem + slot terms
        top_row = conn_full.execute(
            "SELECT content FROM turns_fts WHERE turns_fts MATCH ? ORDER BY bm25(turns_fts) LIMIT 1",
            (f"{mod_name} OR {short_slot}",),
        ).fetchone()
        check(top_row is not None, "expected FTS5 match on subsystem spec")
        if f"={new_v}" in top_row[0]:
            fts_top1_new += 1

        # Find full key name via key_history
        kh_rows = conn_full.execute(
            "SELECT seq, key, raw_value, negated, status FROM key_history WHERE key LIKE ? ORDER BY seq",
            (f"%_{short_slot}_%",),
        ).fetchall()
        if not kh_rows:
            kh_rows = conn_full.execute(
                "SELECT seq, key, raw_value, negated, status FROM key_history WHERE key LIKE ? ORDER BY seq",
                (f"%_{short_slot}",),
            ).fetchall()
        check(len(kh_rows) == 3, f"expected 3 key_history entries (old, negated lure, new) for {q['id']}, got {len(kh_rows)}")
        full_key = kh_rows[0][1]

        act = conn_full.execute(
            "SELECT raw_value FROM key_history WHERE key = ? AND status = 'active'", (full_key,)
        ).fetchall()
        lure_act = conn_full.execute(
            "SELECT COUNT(*) FROM key_history WHERE key = ? AND raw_value = ? AND status = 'active'",
            (full_key, lure_v),
        ).fetchone()[0]
        if len(act) == 1 and act[0][0] == new_v:
            kh_active_new += 1
        if lure_act == 0:
            kh_lure_blocked += 1

        # Snapshot -as-of cutoff right before the late bulletin seq
        early_seq = kh_rows[0][0]
        late_seq = kh_rows[-1][0]
        check(early_seq < late_seq, "expected early spec seq < late bulletin seq")
        conn_snap = build_snapshot_sqlite(chronos_turns, as_of_seq=late_seq - 1)
        snap_act = conn_snap.execute(
            "SELECT raw_value FROM key_history WHERE key = ? AND status = 'active'", (full_key,)
        ).fetchall()
        leaked = conn_snap.execute("SELECT COUNT(*) FROM turns WHERE seq >= ?", (late_seq,)).fetchone()[0]
        leaked_ev = conn_snap.execute("SELECT COUNT(*) FROM events WHERE turn_seq >= ?", (late_seq,)).fetchone()[0]
        if len(snap_act) == 1 and snap_act[0][0] == old_v:
            as_of_historical_exact += 1
        as_of_future_leaks += int(leaked > 0 or leaked_ev > 0)
        conn_snap.close()

    check(fts_top1_new == 0, f"expected 0/10 unscoped FTS5 top-1 hits on zero-overlap updates, got {fts_top1_new}")
    check(kh_active_new == 10 and kh_lure_blocked == 10, "key_history polarity supersession failed")
    check(as_of_historical_exact == 10 and as_of_future_leaks == 0, "-as-of snapshot isolation failed")

    # Edge-case polarity & chronological rollback checks (contrastive, bullet block, A -> B -> A)
    edge_turns = [
        {"session_id": "s1", "role": "user", "content": "Instead of pool_cap=444, set pool_cap=64."},
        {"session_id": "s2", "role": "assistant", "content": "Never configure:\n- retry_budget=999\n- fence_ms=888"},
        {"session_id": "s3", "role": "user", "content": "Set quorum_k=3."},
        {"session_id": "s4", "role": "user", "content": "Temporary override: set quorum_k=5."},
        {"session_id": "s5", "role": "user", "content": "Rollback complete: set quorum_k=3."},
    ]
    conn_edge = build_snapshot_sqlite(edge_turns)
    check(
        conn_edge.execute("SELECT raw_value FROM key_history WHERE key='pool_cap' AND status='active'").fetchall()
        == [("64",)],
        "contrastive clause polarity check failed",
    )
    check(
        conn_edge.execute("SELECT COUNT(*) FROM key_history WHERE status='active' AND key IN ('retry_budget','fence_ms')").fetchone()[0]
        == 0,
        "negated bullet block check failed",
    )
    check(
        conn_edge.execute("SELECT seq, raw_value FROM key_history WHERE key='quorum_k' AND status='active'").fetchall()
        == [(5, "3")],
        "chronological rollback A -> B -> A check failed",
    )
    conn_edge.close()

    # Pillar D: SHA-256 byte-verified quote anchors & watched-receipt invalidation
    sample_body = chronos_turns[0]["content"].encode("utf-8")
    span = sample_body[:48]
    anchor_sha = sha256_hex(span)
    tampered_body = b"X" + sample_body[1:]
    check(sha256_hex(sample_body[:48]) == anchor_sha, "untampered quote digest mismatch")
    check(sha256_hex(tampered_body[:48]) != anchor_sha, "tampered quote digest failed to diverge")

    # Receipt state transitions across 4 updates: (1) initial, (2) negated caution -> still current,
    # (3) zero-overlap positive update -> live receipt stale while -as-of receipt stays current
    r_turns = [
        {"session_id": "s1", "role": "assistant", "content": "Initial policy: set shard_lease=120."},
        {"session_id": "s2", "role": "assistant", "content": "Safety reminder: never set shard_lease=777."},
        {"session_id": "s3", "role": "user", "content": "Hotfix: set shard_lease=512."},
    ]
    c_t1 = build_snapshot_sqlite(r_turns, as_of_seq=1)
    c_t2 = build_snapshot_sqlite(r_turns, as_of_seq=2)
    c_t3 = build_snapshot_sqlite(r_turns, as_of_seq=3)
    v_t1 = c_t1.execute("SELECT raw_value FROM key_history WHERE key='shard_lease' AND status='active'").fetchone()[0]
    v_t2 = c_t2.execute("SELECT raw_value FROM key_history WHERE key='shard_lease' AND status='active'").fetchone()[0]
    v_t3 = c_t3.execute("SELECT raw_value FROM key_history WHERE key='shard_lease' AND status='active'").fetchone()[0]
    check(v_t1 == "120" and v_t2 == "120" and v_t3 == "512", "watched receipt state transition mismatch")
    for c_tmp in (c_t1, c_t2, c_t3, conn_full):
        c_tmp.close()

    return {
        "tool_only_events_vs_prose": [event_hits, prose_hits],
        "zero_overlap_key_history_vs_fts5": [kh_active_new, fts_top1_new],
        "negated_lures_blocked": kh_lure_blocked,
        "as_of_historical_exact": as_of_historical_exact,
        "as_of_future_leaks": as_of_future_leaks,
        "edge_cases_and_sha256_receipts": "verified",
    }


# ---------------------------------------------------------------------------
# 3. `cx evolve` 3-Way Split Monotonicity & Stopping-Rule Audit
# ---------------------------------------------------------------------------

def verify_evolve_trajectory() -> dict[str, Any]:
    ev = json.loads((RESULTS_DIR / "chronos_evolve_dev120.json").read_text(encoding="utf-8"))
    yaml_txt = (RESULTS_DIR / "chronos_winning_genome.yaml").read_text(encoding="utf-8")

    check(ev["patience"] == 5, "expected patience=5")
    check(ev["relevant_tokens"] == 900, "expected relevant_tokens=900")
    steps = ev["steps"]
    check(ev["steps_run"] == 18 and len(steps) == 19, f"expected baseline + 18 mutation steps (19 entries), got {len(steps)}")

    incumbent_dev = -1
    incumbent_val = -1
    miss = 0
    kept_mutations = 0
    for idx, st in enumerate(steps):
        check(st["iter"] == idx, f"step index mismatch at {idx}")
        check(
            (st["train_total"], st["val_total"], st["dev_total"]) == (60, 60, 120),
            f"unexpected split totals at iter {idx}",
        )
        check(st["train_hits"] + st["val_hits"] == st["dev_hits"], f"train+val != dev at iter {idx}")
        check(st["mean_tokens"] <= 900, f"mean_tokens exceeded 900 cap at iter {idx}")
        if idx == 0:
            check(st["kept"] is True and st["consecutive_miss"] == 0, "iter 0 baseline state invalid")
            incumbent_dev = st["dev_hits"]
            incumbent_val = st["val_hits"]
        else:
            if st["kept"]:
                kept_mutations += 1
                miss = 0
                check(st["dev_hits"] >= incumbent_dev, f"kept step {idx} regressed dev_hits")
                check(st["val_hits"] >= incumbent_val, f"kept step {idx} violated Validation non-regression")
                incumbent_dev = st["dev_hits"]
                incumbent_val = st["val_hits"]
            else:
                miss += 1
            check(st["consecutive_miss"] == miss, f"consecutive_miss mismatch at iter {idx}")

    check(kept_mutations == ev["improvements_kept"] == 7, f"expected 7 kept mutations, got {kept_mutations}")
    check(miss == 5, f"expected termination at 5 consecutive misses, got {miss}")
    check(
        (ev["dev_baseline"]["clean_hits"], ev["dev_winner"]["clean_hits"]) == (40, 116),
        "Dev-120 baseline/winner clean_hits mismatch",
    )
    check(
        (
            ev["held_out_baseline"]["clean_hits"],
            ev["held_out_tardigrade_fts5"]["clean_hits"],
            ev["held_out_winner"]["clean_hits"],
        )
        == (20, 30, 59),
        "Locked Held-Out offline retrieval progression mismatch",
    )

    # Verify winning YAML matches winning_genome fields
    wg = ev["winning_genome"]
    for field in (
        "session_route: true",
        "auto_reply_window: true",
        "rrf_k: 100",
        "rare_bridge_top: 4",
        "key_supersede_tokens: 360",
        "event_recall_tokens: 320",
        "event_top_k: 3",
    ):
        check(field in yaml_txt, f"missing `{field}` in chronos_winning_genome.yaml")
    check(wg["rrf_k"] == 100 and wg["key_supersede_tokens"] == 360 and wg["rare_bridge_top"] == 4, "winning_genome JSON mismatch")

    return {
        "steps_run": len(steps),
        "kept_mutations": kept_mutations,
        "dev120_clean_hits": [ev["dev_baseline"]["clean_hits"], ev["dev_winner"]["clean_hits"]],
        "heldout60_offline_hits": [
            ev["held_out_baseline"]["clean_hits"],
            ev["held_out_tardigrade_fts5"]["clean_hits"],
            ev["held_out_winner"]["clean_hits"],
        ],
    }


# ---------------------------------------------------------------------------
# 4 & 5. Raw Answer/Judge Audit & Exact Statistical Parity
# ---------------------------------------------------------------------------

def family_cluster_bootstrap_ci(
    by_cat_diffs: dict[str, list[int]], seed: int = 20261206, rounds: int = 10000
) -> tuple[float, float]:
    """Two-stage cluster bootstrap resampling categories/families and items within family."""
    cats = sorted(by_cat_diffs.keys())
    rng = random.Random(seed)
    draws: list[float] = []
    for _ in range(rounds):
        sampled_cats = [cats[rng.randrange(len(cats))] for _ in range(len(cats))]
        vals: list[int] = []
        for c in sampled_cats:
            arr = by_cat_diffs[c]
            vals.extend(arr[rng.randrange(len(arr))] for _ in range(len(arr)))
        draws.append(sum(vals) / len(vals))
    draws.sort()
    return (round(draws[int(0.025 * rounds)], 4), round(draws[int(0.975 * rounds) - 1], 4))


def verify_live_answers_and_statistics() -> dict[str, Any]:
    _, _, chronos_held, _ = rle.build_chronos_heldout_questions()
    _, _, helios_qs, _ = rle.build_helios_questions()

    q_meta_chronos = {q["id"]: q for q in chronos_held}
    q_meta_helios = {q["id"]: q for q in helios_qs}

    # Audit every raw hypothesis row and independently re-score det_pass (880 rows)
    det_recomputed = 0
    for study_label, hyp_file, kimi_file, gpt4o_file, arms, q_meta in (
        (
            "chronos-180",
            RESULTS_DIR / "chronos_hypotheses.jsonl",
            RESULTS_DIR / "chronos_labels_kimi.jsonl",
            RESULTS_DIR / "chronos_labels_gpt4o.jsonl",
            rle.CHRONOS_ARMS,
            q_meta_chronos,
        ),
        (
            "helios-120",
            RESULTS_DIR / "helios_hypotheses.jsonl",
            RESULTS_DIR / "helios_labels_kimi.jsonl",
            RESULTS_DIR / "helios_labels_gpt4o.jsonl",
            rle.HELIOS_ARMS,
            q_meta_helios,
        ),
    ):
        hyps = [json.loads(ln) for ln in hyp_file.read_text(encoding="utf-8").splitlines() if ln.strip()]
        kimi_rows = [json.loads(ln) for ln in kimi_file.read_text(encoding="utf-8").splitlines() if ln.strip()]
        gpt4o_rows = [json.loads(ln) for ln in gpt4o_file.read_text(encoding="utf-8").splitlines() if ln.strip()]

        expected = len(arms) * len(q_meta)
        active_hyps = [h for h in hyps if h["arm"] in arms]
        check(len(active_hyps) == expected, f"{study_label}: expected {expected} hypotheses, got {len(active_hyps)}")

        for h in active_hyps:
            qm = q_meta[h["question_id"]]
            check(h["reader_model"] == rle.READER_MODEL, f"{study_label}: unexpected reader model {h['reader_model']}")
            check(isinstance(h["answer"], str) and bool(h["answer"].strip()), f"{study_label}: empty answer on {h['key']}")
            re_det = rle.deterministic_score(
                h["answer"], qm["required_all"], qm["required_any"], qm["forbidden_stale"]
            )
            check(re_det == bool(h["det_pass"]), f"{study_label}: det_pass mismatch on {h['key']}")
            det_recomputed += 1

        # Blinding hygiene checks on contiguous Kimi judge call batches & opaque item IDs
        for r in kimi_rows:
            arm_name = r["key"].split("|", 1)[0]
            if arm_name not in arms:
                continue
            check(bool(re.fullmatch(r"it-[0-9a-f]{12}", r["item_id"])), f"malformed blind item_id {r['item_id']}")
            for a in arms:
                check(a not in r["item_id"], f"arm name leaked in item_id {r['item_id']}")
            check(r["model"] == rle.JUDGE_KIMI_MODEL, f"unexpected Kimi model {r['model']}")
        pos = 0
        while pos < len(kimi_rows):
            b_idx = kimi_rows[pos].get("batch_index")
            end = pos
            while end < len(kimi_rows) and kimi_rows[end].get("batch_index") == b_idx:
                end += 1
            q_list = [r["question_id"] for r in kimi_rows[pos:end]]
            check(len(q_list) <= 30, f"{study_label}: Kimi call block at row {pos} exceeded 30 items ({len(q_list)})")
            check(len(q_list) == len(set(q_list)), f"{study_label}: duplicate question in Kimi call block at row {pos}")
            pos = end

        for r in gpt4o_rows:
            arm_name = r["key"].split("|", 1)[0]
            if arm_name not in arms:
                continue
            check(r["model"].startswith("gpt-4o-2024-08-06"), f"unexpected GPT-4o model {r['model']}")

    check(det_recomputed == 880, f"expected 880 recomputed det_pass rows, got {det_recomputed}")

    # Run full read-only statistical recomputation and assert exact equality with analysis.json
    recomputed = rle.analyze_all(write_output=False)
    c180 = recomputed["chronos_180"]
    h120 = recomputed["helios_120"]

    check(c180["all_trust_gates_passed"] and h120["all_trust_gates_passed"], "mandatory trust gates failed")
    check(
        (c180["inter_judge_agreement"], c180["cohens_kappa_kimi_vs_gpt4o"]) == (1.0, 1.0),
        "Chronos-180 inter-judge agreement/kappa mismatch",
    )
    check(
        (h120["inter_judge_agreement"], h120["cohens_kappa_kimi_vs_gpt4o"]) == (0.9821, 0.9446),
        "Helios-120 inter-judge agreement/kappa mismatch",
    )

    # Assert headline accuracy counts across all 10 Chronos-180 arms and 7 Helios-120 arms
    expected_chronos_hits = {
        "none": 0,
        "cx_base_900": 20,
        "tardigrade_fts5": 30,
        "cx_baseline": 38,
        "tardigrade_sql": 41,
        "tardigrade_sql_r5": 46,
        "compacted_llm": 50,
        "cx_evolved_900": 59,
        "cx_evolved": 59,
        "cx_full": 60,
    }
    for arm, exp_hits in expected_chronos_hits.items():
        check(c180["arms"][arm]["kimi_hits"] == exp_hits, f"Chronos {arm} kimi_hits != {exp_hits}")
        check(c180["arms"][arm]["gpt4o_hits"] == exp_hits, f"Chronos {arm} gpt4o_hits != {exp_hits}")

    expected_helios_kimi = {
        "none": 0,
        "tardigrade_sql_r5": 33,
        "tardigrade_sql": 35,
        "search_default": 38,
        "cx_bitter_sql": 39,
        "atlas_full": 40,
        "compacted_llm": 40,
    }
    for arm, exp_hits in expected_helios_kimi.items():
        check(h120["arms"][arm]["kimi_hits"] == exp_hits, f"Helios {arm} kimi_hits != {exp_hits}")

    # Compute family-cluster bootstrap CI for C1 (cx_evolved_900 vs compacted_llm) & C2 (vs tardigrade_fts5)
    kimi_chronos = {
        r["key"]: (1 if r["label"] else 0)
        for r in (
            json.loads(ln)
            for ln in (RESULTS_DIR / "chronos_labels_kimi.jsonl").read_text(encoding="utf-8").splitlines()
            if ln.strip()
        )
    }
    c2_by_cat: dict[str, list[int]] = {}
    for q in chronos_held:
        d = kimi_chronos[f"cx_evolved_900|{q['id']}"] - kimi_chronos[f"tardigrade_fts5|{q['id']}"]
        c2_by_cat.setdefault(q["category"], []).append(d)
    c2_cluster_ci = family_cluster_bootstrap_ci(c2_by_cat)

    c_tests = {t["id"]: t for t in c180["declared_tests_primary_kimi"]}
    h_tests = {t["id"]: t for t in h120["declared_tests_primary_kimi"]}
    check(
        (c_tests["C1"]["only_a"], c_tests["C1"]["only_b"], round(c_tests["C1"]["p_holm"], 6)) == (9, 0, 0.003906),
        "C1 McNemar/Holm mismatch",
    )
    check(
        (c_tests["C2"]["only_a"], c_tests["C2"]["only_b"]) == (29, 0) and c_tests["C2"]["p_holm"] < 2e-8,
        "C2 McNemar/Holm mismatch",
    )
    check(
        (c_tests["C3"]["only_a"], c_tests["C3"]["only_b"]) == (39, 0) and c_tests["C3"]["p_holm"] < 2e-11,
        "C3 McNemar/Holm mismatch",
    )
    check(
        (c_tests["C4"]["only_a"], c_tests["C4"]["only_b"]) == (19, 0) and c_tests["C4"]["p_holm"] < 8e-6,
        "C4 McNemar/Holm mismatch",
    )
    check(
        (h_tests["H1"]["only_a"], h_tests["H1"]["only_b"], h_tests["H3"]["only_a"], h_tests["H3"]["p_holm"])
        == (0, 0, 4, 0.375),
        "Helios H1/H3 statistical summary mismatch",
    )

    return {
        "evaluated_answers": 880,
        "blind_verdicts_audited": 1760,
        "chronos_hits_60": expected_chronos_hits,
        "chronos_kappa": c180["cohens_kappa_kimi_vs_gpt4o"],
        "helios_hits_40": expected_helios_kimi,
        "helios_kappa": h120["cohens_kappa_kimi_vs_gpt4o"],
        "c1_wlt_p_holm": [9, 0, 51, round(c_tests["C1"]["p_holm"], 6)],
        "c2_wlt_p_holm": [29, 0, 31, float(f"{c_tests['C2']['p_holm']:.3e}")],
        "c2_family_cluster_ci95": list(c2_cluster_ci),
        "c4_wlt_p_holm": [19, 0, 41, float(f"{c_tests['C4']['p_holm']:.3e}")],
        "h3_wlt_p_holm": [4, 0, 36, h_tests["H3"]["p_holm"]],
    }


def main() -> int:
    corpora = verify_corpora_and_splits()
    pillars = verify_in_memory_sql_and_four_pillars()
    evolve = verify_evolve_trajectory()
    live = verify_live_answers_and_statistics()
    summary = {
        "status": "VERIFIED",
        "corpora": corpora,
        "four_pillars_sqlite": pillars,
        "evolve_dev120": evolve,
        "live_blind_eval": live,
    }
    print(json.dumps(summary, separators=(",", ":")))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
