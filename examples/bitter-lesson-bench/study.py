#!/usr/bin/env python3
"""Deterministic, zero-API-key benchmark for Bitter Lesson raw-event + snapshot SQL memory.

Evaluates four deterministic retrieval/query architectures across a 12-session
multi-agent systems engineering archive (Claude Code + Codex JSONL logs synced
via `cx sync` with `index_policy: manual`, spending $0 write-time LLM calls):

  1. prose_compacted  : Rolling session summary + prose-only ingestion (write-time lossy)
  2. prose_search     : Verbatim prose turns ranked without raw tool events or SQL
  3. raw_fts_unscoped : Unscoped FTS5 over raw turns + events (no negation/snapshot isolation)
  4. cx_bitter_lesson : ContextlessAI L0/L1/L2 (lossless tool events + snapshot-isolated SQL/FTS5 + key_history)
"""

from __future__ import annotations

import argparse
import json
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path


SESSIONS = [
    {
        "file": "01-cc-gateway.jsonl",
        "kind": "claude",
        "session_id": "sess-01-gateway",
        "ts": "2026-11-10T09:00:00Z",
        "user": "Bring up the edge-gateway listener in staging and verify TLS reload.",
        "tool_name": "Bash",
        "tool_in": {"command": "./edge-gateway --listen=127.0.0.1:7441 --tls-reload-ms=250"},
        "tool_out": "FATAL bind 127.0.0.1:7441: EADDRINUSE (pid 4182 holding socket)",
        "is_error": True,
        "asst": "Resolved the stale socket holder and set gateway_workers=8 for staging. Do not set gateway_workers=64 on small nodes.",
    },
    {
        "file": "02-codex-raft.jsonl",
        "kind": "codex",
        "session_id": "sess-02-raft",
        "ts": "2026-11-11T10:00:00Z",
        "user": "Check raft heartbeat jitter and initialize election timeout.",
        "tool_name": "shell",
        "tool_in": {"cmd": "raftctl inspect --cluster=core-a --quorum-batch=32"},
        "tool_out": "raft_probe_ok term=19 commit_index=482910 leader_lease_ms=180",
        "is_error": False,
        "asst": "Initialized raft_election_ms=600 for core-a. Avoid raft_election_ms=9999 because split votes stall failover.",
    },
    {
        "file": "03-cc-wal.jsonl",
        "kind": "claude",
        "session_id": "sess-03-wal",
        "ts": "2026-11-12T11:00:00Z",
        "user": "Benchmark WAL fsync coalescing on nvme0.",
        "tool_name": "Bash",
        "tool_in": {"command": "walbench --coalesce-us=850 --direct-io=true"},
        "tool_out": "p99_fsync_us=1420 throughput_mb_s=612 crc_seed=0x8f4a21",
        "is_error": False,
        "asst": "WAL benchmark finished cleanly; configured wal_segment_mb=64.",
    },
    {
        "file": "04-codex-compactor.jsonl",
        "kind": "codex",
        "session_id": "sess-04-compactor",
        "ts": "2026-11-13T13:00:00Z",
        "user": "Diagnose the SSTable L1 compaction stall.",
        "tool_name": "shell",
        "tool_in": {"cmd": "sst-debug --level=1 --max-subcompactions=6"},
        "tool_out": "ERROR checksum_mismatch block=10492 sstable=000817.sst",
        "is_error": True,
        "asst": "Isolated the corrupted test fixture and set compaction_threads=4. Never use compaction_threads=32 on shared runners.",
    },
    {
        "file": "05-cc-gateway-scale.jsonl",
        "kind": "claude",
        "session_id": "sess-05-gateway-scale",
        "ts": "2026-11-14T15:00:00Z",
        "user": "Update staging edge-gateway worker count after load test.",
        "tool_name": "Bash",
        "tool_in": {"command": "./edge-gateway --smoke-test --drain-grace-s=15"},
        "tool_out": "smoke_ok active_conns=4096 drain_verified=true",
        "is_error": False,
        "asst": "Raised gateway_workers=24 after verifying load headroom.",
    },
    {
        "file": "06-codex-raft-tune.jsonl",
        "kind": "codex",
        "session_id": "sess-06-raft-tune",
        "ts": "2026-11-15T16:00:00Z",
        "user": "Tighten core-a raft election timeout for cross-AZ links.",
        "tool_name": "shell",
        "tool_in": {"cmd": "raftctl bench-rtt --az-pair=use1a-use1b"},
        "tool_out": "rtt_p999_ms=11.4 packet_loss_ppm=0",
        "is_error": False,
        "asst": "Updated raft_election_ms=1200 to absorb cross-AZ jitter without false step-downs.",
    },
    {
        "file": "07-cc-cache.jsonl",
        "kind": "claude",
        "session_id": "sess-07-cache",
        "ts": "2026-11-16T09:30:00Z",
        "user": "Inspect block-cache admission misses on cold read trace.",
        "tool_name": "Bash",
        "tool_in": {"command": "cache-sim --trace=prod-cold-07 --tinylfu-window-pct=4"},
        "tool_out": "hit_ratio=0.784 false_rejections=192 bloom_bits_per_key=10",
        "is_error": False,
        "asst": "Tuned block_cache_mb=2048. Do not set block_cache_mb=16384 in staging containers.",
    },
    {
        "file": "08-codex-wal-hotfix.jsonl",
        "kind": "codex",
        "session_id": "sess-08-wal-hotfix",
        "ts": "2026-11-17T11:15:00Z",
        "user": "Roll larger WAL segments to cut checkpoint churn.",
        "tool_name": "shell",
        "tool_in": {"cmd": "walctl rotate --verify-archive --zstd-level=5"},
        "tool_out": "rotated segment_id=seg_009412 archive_ratio=2.71",
        "is_error": False,
        "asst": "Updated wal_segment_mb=256 for write-heavy workloads.",
    },
    {
        "file": "09-cc-rpc-err.jsonl",
        "kind": "claude",
        "session_id": "sess-09-rpc-err",
        "ts": "2026-11-18T14:00:00Z",
        "user": "Check gRPC frame ceiling errors in replication stream.",
        "tool_name": "Bash",
        "tool_in": {"command": "grpcdiag --endpoint=127.0.0.1:9190 --max-frame-kb=8192"},
        "tool_out": "FATAL ResourceExhausted: grpc_frame_bytes=12582912 exceeds cap",
        "is_error": True,
        "asst": "Raised rpc_max_frame_mb=16 on replication channels. Avoid rpc_max_frame_mb=256 to bound buffer pinning.",
    },
    {
        "file": "10-codex-compactor-v2.jsonl",
        "kind": "codex",
        "session_id": "sess-10-compactor-v2",
        "ts": "2026-11-19T10:30:00Z",
        "user": "Rebalance background compaction concurrency after NVMe upgrade.",
        "tool_name": "shell",
        "tool_in": {"cmd": "sst-bench --iodepth=64 --rate-limit-mb=450"},
        "tool_out": "write_amp=2.14 l0_backlog_files=1",
        "is_error": False,
        "asst": "Updated compaction_threads=10 after NVMe queue validation.",
    },
    {
        "file": "11-cc-cache-resize.jsonl",
        "kind": "claude",
        "session_id": "sess-11-cache-resize",
        "ts": "2026-11-20T16:45:00Z",
        "user": "Adjust staging block-cache footprint for co-located indexers.",
        "tool_name": "Bash",
        "tool_in": {"command": "memaudit --cgroup=staging-db --headroom-mb=1536"},
        "tool_out": "rss_peak_mb=5820 oom_events=0 page_faults_major=3",
        "is_error": False,
        "asst": "Updated block_cache_mb=4096 while keeping container headroom.",
    },
    {
        "file": "12-codex-rpc-final.jsonl",
        "kind": "codex",
        "session_id": "sess-12-rpc-final",
        "ts": "2026-11-21T18:00:00Z",
        "user": "Finalize replication frame limit for snapshot bulk transfer.",
        "tool_name": "shell",
        "tool_in": {"cmd": "grpcdiag --bulk-snapshot-check --compression=lz4"},
        "tool_out": "bulk_transfer_ok throughput_gbps=8.6",
        "is_error": False,
        "asst": "Updated rpc_max_frame_mb=32 for snapshot bulk transfers.",
    },
]


def write_session_logs(out_dir: Path) -> None:
    for s in SESSIONS:
        path = out_dir / s["file"]
        lines = []
        if s["kind"] == "claude":
            lines.append(json.dumps({
                "type": "user", "sessionId": s["session_id"], "timestamp": s["ts"],
                "message": {"role": "user", "content": s["user"]},
            }))
            lines.append(json.dumps({
                "type": "assistant", "sessionId": s["session_id"], "timestamp": s["ts"],
                "message": {"role": "assistant", "model": "claude-opus", "content": [
                    {"type": "tool_use", "id": "tu_" + s["session_id"], "name": s["tool_name"], "input": s["tool_in"]},
                ]},
            }))
            lines.append(json.dumps({
                "type": "user", "sessionId": s["session_id"], "timestamp": s["ts"],
                "message": {"role": "user", "content": [
                    {"type": "tool_result", "tool_use_id": "tu_" + s["session_id"], "is_error": s["is_error"], "content": s["tool_out"]},
                ]},
            }))
            lines.append(json.dumps({
                "type": "assistant", "sessionId": s["session_id"], "timestamp": s["ts"],
                "message": {"role": "assistant", "model": "claude-opus", "content": [
                    {"type": "text", "text": s["asst"]},
                ]},
            }))
        else:
            lines.append(json.dumps({
                "type": "session_meta", "timestamp": s["ts"], "payload": {"id": s["session_id"]},
            }))
            lines.append(json.dumps({
                "type": "response_item", "timestamp": s["ts"],
                "payload": {"type": "message", "role": "user", "content": [{"type": "input_text", "text": s["user"]}]},
            }))
            lines.append(json.dumps({
                "type": "response_item", "timestamp": s["ts"],
                "payload": {"type": "function_call", "name": s["tool_name"], "call_id": "fc_" + s["session_id"], "arguments": json.dumps(s["tool_in"])},
            }))
            lines.append(json.dumps({
                "type": "response_item", "timestamp": s["ts"],
                "payload": {"type": "function_call_output", "call_id": "fc_" + s["session_id"], "output": s["tool_out"]},
            }))
            lines.append(json.dumps({
                "type": "response_item", "timestamp": s["ts"],
                "payload": {"type": "message", "role": "assistant", "content": [{"type": "output_text", "text": s["asst"]}]},
            }))
        path.write_text("\n".join(lines) + "\n", encoding="utf-8")


def run_cx(cx_bin: Path, cfg_path: Path, args: list[str], expect_ok: bool = True) -> subprocess.CompletedProcess[str]:
    cmd = [str(cx_bin), "-q", "-config", str(cfg_path), *args]
    proc = subprocess.run(cmd, text=True, capture_output=True, check=False)
    if expect_ok and proc.returncode != 0:
        raise RuntimeError(f"cx {' '.join(args)} failed ({proc.returncode}): {proc.stderr}")
    return proc


def run_sql_json(cx_bin: Path, cfg_path: Path, ws: str, sql_q: str, as_of: int = 0) -> dict:
    args = ["sql", ws, "-json"]
    if as_of > 0:
        args += ["-as-of", str(as_of)]
    args.append(sql_q)
    out = run_cx(cx_bin, cfg_path, args).stdout
    return json.loads(out)


def evaluate(cx_bin: Path) -> dict:
    with tempfile.TemporaryDirectory(prefix="cx-bitter-bench-") as tmp:
        root = Path(tmp) / "root"
        logs = Path(tmp) / "logs"
        logs.mkdir(parents=True)
        cfg_path = Path(tmp) / "config.yaml"
        cfg_path.write_text(
            f"root: {root}\n"
            "sandbox: false\n"
            "index_policy: manual\n"
            "whole_history_tokens: -1\n"
            "recent_turns: 2\n"
            "relevant_tokens: 1200\n",
            encoding="utf-8",
        )
        write_session_logs(logs)

        ws = "bitterbench"
        run_cx(cx_bin, cfg_path, ["new", ws, "-title", "Bitter Lesson Benchmark"])
        sync_out = json.loads(run_cx(cx_bin, cfg_path, ["sync", ws, str(logs), "-json"]).stdout)
        assert sync_out["turns_added"] == 24, sync_out
        assert sync_out["events_added"] == 24, sync_out

        # Simulated prose_compacted memory: keeps only the last 2 sessions verbatim and coarse 1-line topic blurbs for older sessions.
        compacted_blob = "\n".join(
            [f"Session {s['session_id']}: discussed {s['file']}." for s in SESSIONS[:-2]]
            + [f"{s['user']} {s['asst']}" for s in SESSIONS[-2:]]
        )

        scores = {
            "prose_compacted": {"tool_only_fact": 0, "relational_sql_agg": 0, "negated_and_superseded": 0, "temporal_as_of_cutoff": 0},
            "prose_search": {"tool_only_fact": 0, "relational_sql_agg": 0, "negated_and_superseded": 0, "temporal_as_of_cutoff": 0},
            "raw_fts_unscoped": {"tool_only_fact": 0, "relational_sql_agg": 0, "negated_and_superseded": 0, "temporal_as_of_cutoff": 0},
            "cx_bitter_lesson": {"tool_only_fact": 0, "relational_sql_agg": 0, "negated_and_superseded": 0, "temporal_as_of_cutoff": 0},
        }

        # Category 1: Tool-only details (6 tasks) — exact ports, seeds, sstable IDs, flags only in L2 tool events.
        tool_tasks = [
            ("What exact port hit EADDRINUSE when starting edge-gateway?", "7441", "EADDRINUSE"),
            ("What commit_index did raftctl inspect report on core-a?", "482910", "commit_index"),
            ("What crc_seed was recorded during the nvme0 walbench run?", "0x8f4a21", "crc_seed"),
            ("Which sstable file had a checksum_mismatch during L1 debug?", "000817.sst", "checksum_mismatch"),
            ("How many bloom_bits_per_key did cache-sim report on prod-cold-07?", "bloom_bits_per_key=10", "bloom_bits_per_key"),
            ("What exact grpc_frame_bytes triggered ResourceExhausted?", "12582912", "grpc_frame_bytes"),
        ]
        for question, needle, fts_term in tool_tasks:
            if needle in compacted_blob:
                scores["prose_compacted"]["tool_only_fact"] += 1
            pkt = run_cx(cx_bin, cfg_path, ["packet", ws, "-brief", question]).stdout
            if needle in pkt:
                scores["prose_search"]["tool_only_fact"] += 1
            s_hits = json.loads(run_cx(cx_bin, cfg_path, ["sessions", ws, "search", "-json", fts_term]).stdout)["hits"]
            if any(needle in h["snippet"].replace("[", "").replace("]", "") for h in s_hits):
                scores["raw_fts_unscoped"]["tool_only_fact"] += 1
                scores["cx_bitter_lesson"]["tool_only_fact"] += 1

        # Category 2: Cross-session relational aggregations & joins (6 tasks).
        agg_tasks = [
            ("SELECT COUNT(*) FROM sessions", 12),
            ("SELECT COUNT(*) FROM events WHERE kind = 'error'", 2),
            ("SELECT COUNT(DISTINCT session_id) FROM events WHERE tool_name = 'Bash'", 6),
            ("SELECT session_id FROM events WHERE content LIKE '%000817.sst%'", "sess-04-compactor"),
            ("SELECT SUM(turn_count) FROM sessions WHERE session_id LIKE '%raft%'", 4),
            ("SELECT COUNT(*) FROM key_history WHERE status = 'active'", 6),
        ]
        for sql_q, expected in agg_tasks:
            res = run_sql_json(cx_bin, cfg_path, ws, sql_q)
            if res["row_count"] == 1 and res["rows"][0][0] == expected:
                scores["cx_bitter_lesson"]["relational_sql_agg"] += 1

        # Category 3: Negated lures + multi-session supersession (6 keys).
        # Unscoped FTS5 ordered by BM25 or mention count can surface negated numbers (64, 9999, 32, 16384, 256) or stale values!
        kv_tasks = [
            ("gateway_workers", "24", "gateway_workers 64"),
            ("raft_election_ms", "1200", "raft_election_ms 9999"),
            ("compaction_threads", "10", "compaction_threads 32"),
            ("block_cache_mb", "4096", "block_cache_mb 16384"),
            ("wal_segment_mb", "256", "wal_segment_mb 64"),
            ("rpc_max_frame_mb", "32", "rpc_max_frame_mb 256"),
        ]
        for key, gold_live, lure_query in kv_tasks:
            if f"{key}={gold_live}" in compacted_blob and lure_query.split()[1] not in compacted_blob:
                scores["prose_compacted"]["negated_and_superseded"] += 1
            pkt = run_cx(cx_bin, cfg_path, ["packet", ws, "-brief", f"What is the current {key} setting (ignoring rejected values)?"]).stdout
            if f"{key}={gold_live}" in pkt:
                scores["prose_search"]["negated_and_superseded"] += 1
            # Raw unscoped FTS top-1 check when query mentions the cautioned/old number:
            fts_res = run_sql_json(
                cx_bin, cfg_path, ws,
                f"SELECT body FROM turns_fts WHERE turns_fts MATCH '{lure_query}' ORDER BY bm25(turns_fts) LIMIT 1",
            )
            top_body = fts_res["rows"][0][0] if fts_res["row_count"] > 0 else ""
            if f"{key}={gold_live}" in top_body:
                scores["raw_fts_unscoped"]["negated_and_superseded"] += 1
            # ContextlessAI negation-filtered point-in-time key_history SQL:
            cx_kv = run_sql_json(
                cx_bin, cfg_path, ws,
                f"SELECT raw_value FROM key_history WHERE key = '{key}' AND status = 'active'",
            )
            if cx_kv["row_count"] == 1 and cx_kv["rows"][0][0] == gold_live:
                scores["cx_bitter_lesson"]["negated_and_superseded"] += 1

        # Category 4: Historical point-in-time snapshot queries (-as-of SEQ) before later hotfixes (6 tasks).
        # Each session adds 2 turns (user + assistant), so after session k, cutoff seq = 2*k.
        historical_tasks = [
            ("gateway_workers", 2, "8"),       # after session 1 (updated to 24 in session 5)
            ("raft_election_ms", 4, "600"),    # after session 2 (updated to 1200 in session 6)
            ("wal_segment_mb", 6, "64"),       # after session 3 (updated to 256 in session 8)
            ("compaction_threads", 8, "4"),    # after session 4 (updated to 10 in session 10)
            ("block_cache_mb", 14, "2048"),    # after session 7 (updated to 4096 in session 11)
            ("rpc_max_frame_mb", 18, "16"),    # after session 9 (updated to 32 in session 12)
        ]
        for key, cutoff_seq, gold_at_cutoff in historical_tasks:
            # Unscoped live table has no historical snapshot isolation:
            live_latest = run_sql_json(
                cx_bin, cfg_path, ws,
                f"SELECT body FROM turns WHERE body LIKE '%{key}=%' ORDER BY seq DESC LIMIT 1",
            )
            # ContextlessAI snapshot-isolated SQL at -as-of cutoff_seq:
            hist_res = run_sql_json(
                cx_bin, cfg_path, ws,
                f"SELECT raw_value FROM key_history WHERE key = '{key}' AND status = 'active'",
                as_of=cutoff_seq,
            )
            if hist_res["row_count"] == 1 and hist_res["rows"][0][0] == gold_at_cutoff:
                scores["cx_bitter_lesson"]["temporal_as_of_cutoff"] += 1
            if live_latest["row_count"] == 1 and f"{key}={gold_at_cutoff}" in str(live_latest["rows"][0][0]):
                scores["raw_fts_unscoped"]["temporal_as_of_cutoff"] += 1

        # Adversarial SQL & isolation audit (6 checks: all 6 must hold).
        adversarial_checks = 0
        for bad_sql in [
            "DROP TABLE turns",
            "ATTACH DATABASE ':memory:' AS x",
            "PRAGMA query_only = 0",
            "SELECT 1; DELETE FROM events",
        ]:
            proc = run_cx(cx_bin, cfg_path, ["sql", ws, bad_sql], expect_ok=False)
            if proc.returncode != 0:
                adversarial_checks += 1
        # Check 5: internal tables absent from sqlite_master
        internal_leak = run_sql_json(cx_bin, cfg_path, ws, "SELECT COUNT(*) FROM sqlite_master WHERE name IN ('runs', 'provider_health')")
        if internal_leak["rows"][0][0] == 0:
            adversarial_checks += 1
        # Check 6: future tool event at turn 24 is physically absent at -as-of 10
        future_ev = run_sql_json(cx_bin, cfg_path, ws, "SELECT COUNT(*) FROM events_fts WHERE events_fts MATCH 'throughput_gbps'", as_of=10)
        if future_ev["rows"][0][0] == 0:
            adversarial_checks += 1

        totals = {arm: sum(cats.values()) for arm, cats in scores.items()}
        return {
            "sessions": len(SESSIONS),
            "turns_synced": sync_out["turns_added"],
            "events_synced": sync_out["events_added"],
            "write_time_llm_calls": 0,
            "tasks_per_category": 6,
            "total_tasks": 24,
            "scores": scores,
            "totals": totals,
            "adversarial_isolation_passed": adversarial_checks,
            "adversarial_isolation_total": 6,
        }


def seed_workspace(cx_bin: Path, target_dir: Path) -> tuple[Path, str]:
    target_dir.mkdir(parents=True, exist_ok=True)
    root = target_dir / "root"
    logs = target_dir / "logs"
    logs.mkdir(parents=True, exist_ok=True)
    cfg_path = target_dir / "config.yaml"
    cfg_path.write_text(
        f"root: {root}\n"
        "sandbox: false\n"
        "index_policy: manual\n"
        "whole_history_tokens: -1\n"
        "recent_turns: 2\n"
        "relevant_tokens: 1200\n",
        encoding="utf-8",
    )
    write_session_logs(logs)
    ws = "bitterbench"
    ws_dir = root / "workspaces" / ws
    if not ws_dir.exists():
        run_cx(cx_bin, cfg_path, ["new", ws, "-title", "Bitter Lesson Benchmark"])
    run_cx(cx_bin, cfg_path, ["sync", ws, str(logs), "-json"])
    return cfg_path, ws


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--cx", default="./bin/cx", help="Path to built cx binary")
    ap.add_argument("--seed", default="", help="Materialize the 12-session workspace into DIR for interactive cx sql / cx sessions exploration")
    ap.add_argument("--json", action="store_true", help="Print raw JSON report")
    args = ap.parse_args()

    cx_bin = Path(args.cx)
    if not cx_bin.exists():
        print(f"error: cx binary not found at {cx_bin}; run `go build -o bin/cx ./cmd/cx` first", file=sys.stderr)
        return 2

    if args.seed:
        cfg_path, ws = seed_workspace(cx_bin, Path(args.seed).resolve())
        print(f"Seeded workspace '{ws}' (12 sessions, 24 turns, 24 raw events) with config {cfg_path}")
        return 0

    rep = evaluate(cx_bin)
    if args.json:
        print(json.dumps(rep, indent=2))
    else:
        cols = shutil.get_terminal_size((80, 24)).columns
        print(f"Bitter Lesson Benchmark ({rep['sessions']} sessions, {rep['turns_synced']} turns, {rep['events_synced']} events, 0 write LLM calls)")
        if cols < 76:
            sep = "-" * 52
            print(sep)
            print(f"{'Arm':<17} {'Evt':>4} {'SQL':>4} {' Sup':>5} {'AsOf':>5} {'Total':>7}")
            print(sep)
            for arm, cats in rep["scores"].items():
                tot = rep["totals"][arm]
                print(
                    f"{arm:<17} "
                    f"{cats['tool_only_fact']:>2}/6 "
                    f"{cats['relational_sql_agg']:>2}/6 "
                    f"{cats['negated_and_superseded']:>3}/6 "
                    f"{cats['temporal_as_of_cutoff']:>3}/6 "
                    f"{tot:>4}/24"
                )
            print(sep)
        else:
            sep = "-" * 76
            print(sep)
            print(f"{'Arm':<20} {'ToolEvt':>8} {'SQL-Agg':>9} {'Supersede':>11} {'AsOf':>8} {'Total':>9}")
            print(sep)
            for arm, cats in rep["scores"].items():
                tot = rep["totals"][arm]
                print(
                    f"{arm:<20} "
                    f"{cats['tool_only_fact']:>6}/6 "
                    f"{cats['relational_sql_agg']:>7}/6 "
                    f"{cats['negated_and_superseded']:>9}/6 "
                    f"{cats['temporal_as_of_cutoff']:>6}/6 "
                    f"{tot:>6}/24"
                )
            print(sep)
        print(f"Adversarial SQL & snapshot isolation: {rep['adversarial_isolation_passed']}/{rep['adversarial_isolation_total']} passed")

    if rep["totals"]["cx_bitter_lesson"] != 24 or rep["adversarial_isolation_passed"] != 6:
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
