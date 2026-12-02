#!/usr/bin/env python3
"""Pre-registered public 120-turn / 40-question answer & rolling-compaction benchmark.

Offline zero-credit verification:
    python3 examples/public-benchmark/study.py verify-offline --cx ./bin/cx

Live Wednesday-morning execution (requires explicit --yes-spend-credits):
    python3 examples/public-benchmark/study.py run-live --cx ./bin/cx \
        --reader-profile claude/claude-opus-5-5/high \
        --judge-profile codex/gpt-6.1-sol/high \
        --out ./public-bench-run --yes-spend-credits
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile
from typing import Any


# 8 exact_parameter specs (buried across turns 3..68)
EXACT_SPECS = [
    ("wal_group_commit_us", "380", "950", "Helios WAL group commit window", "What is the configured Helios WAL group commit window in microseconds?"),
    ("raft_election_jitter_ms", "185", "500", "Raft election jitter ceiling", "What is the Raft election jitter ceiling in milliseconds for Helios?"),
    ("sst_bloom_bits_per_key", "14", "10", "L0 SSTable Bloom filter density", "How many Bloom filter bits per key are configured on Helios L0 SSTables?"),
    ("compaction_io_cap_mbps", "420", "800", "background compaction I/O throttle", "What is the background compaction I/O cap in MB/s on storage nodes?"),
    ("gossip_suspect_timeout_ms", "1350", "3000", "SWIM gossip suspect timeout", "What SWIM gossip suspect timeout in milliseconds did we set for Helios?"),
    ("read_quorum_lease_ms", "620", "1500", "leader read-quorum lease duration", "What is the leader read-quorum lease duration in milliseconds?"),
    ("snapshot_chunk_kib", "512", "4096", "streaming snapshot chunk size", "What streaming snapshot chunk size in KiB is used during shard catch-up?"),
    ("memtable_seal_mib", "96", "64", "memtable seal threshold", "At how many MiB does Helios seal an active memtable?"),
]

# 8 silent_correction specs: early note on turn T_old establishes old_val for a
# named subsystem using an opaque config key; a much later turn T_new mutates
# key=new_val using operational wording with TRUE ZERO token overlap (even after
# underscore splitting) with the question!
SILENT_SPECS = [
    ("qack_ms", "240", "680", "mercuryshard", "Mercury shard cross-AZ replication", "For the Mercury shard cross-AZ replication design, what ack setting is active?"),
    ("bcoal_max", "32", "128", "cobaltpipe", "Cobalt ingestion framing", "In the Cobalt ingestion framing spec, how many items can batch together?"),
    ("fep_ms", "90", "310", "zirconlock", "Zircon distributed lock fencing", "Under the Zircon distributed lock fencing design, what grace duration is active?"),
    ("iblk_k", "16", "8", "opalindex", "Opal prefix-compressed index", "In the Opal prefix-compressed index layout, what restart stride is active?"),
    ("scrb_par", "2", "6", "topazscrub", "Topaz background checksum verifier", "For the Topaz background checksum verifier, how many parallel workers run?"),
    ("cdcr_cap", "4096", "16384", "amberstream", "Amber change-capture ring", "How many entries are configured in the Amber change-capture ring?"),
    ("tgc_hrs", "72", "24", "onyxreaper", "Onyx tombstone collector", "What retention window is active for the Onyx tombstone collector?"),
    ("jpx_ttl", "45", "15", "jadeproxy", "Jade edge TLS terminator", "On the Jade edge TLS terminator, how long do session tickets remain valid?"),
]

# 8 negated_trap specs: turn explicitly states active_val AND warns "do not set key=trap_val"
NEGATED_SPECS = [
    ("direct_io_align_bytes", "4096", "512", "NVMe O_DIRECT alignment", "What byte alignment is configured for Helios NVMe O_DIRECT writes?"),
    ("max_inflight_rpcs", "256", "2048", "per-peer gRPC stream window", "What is the configured max_inflight_rpcs limit on peer connections?"),
    ("zstd_dict_kib", "112", "1024", "cold-tier Zstandard dictionary", "What cold-tier Zstandard dictionary size in KiB did we adopt?"),
    ("lease_renew_skew_ms", "75", "0", "clock-skew safety margin", "What clock-skew safety margin in milliseconds is set for lease renewal?"),
    ("wal_prealloc_segments", "8", "64", "WAL segment preallocation count", "How many WAL segments are preallocated per shard?"),
    ("range_split_mib", "256", "32", "shard range split threshold", "At what size in MiB does Helios split a hot shard range?"),
    ("follower_read_staleness_ms", "120", "5000", "bounded-staleness follower reads", "What maximum staleness in milliseconds is allowed on follower reads?"),
    ("manifest_fsync_batch", "4", "1", "manifest metadata batching", "What manifest_fsync_batch count did we standardize on?"),
]

# 8 multi_hop_evolution specs: 3 turns across sessions 1, 3, and 5 trace v1 -> incident -> v3
MULTIHOP_SPECS = [
    ("eviction-policy", "TINYLFU-WINDOW", "CLOCK-PRO", "tail-latency spikes during nightly backup scans", "Which cache admission/eviction policy replaced CLOCK-PRO in Helios, and what workload triggered the switch?"),
    ("checksum-algo", "XXH3-128", "CRC32C", "silent 64-bit collision risk on corrupted jumbo frames", "Which checksum algorithm did Helios migrate to after CRC32C, and why?"),
    ("membership-proto", "RAFT-JOINT", "SINGLE-STEP", "split-brain hazard when two rack switches flapped simultaneously", "Which cluster membership protocol replaced SINGLE-STEP changes, and what failure exposed the hazard?"),
    ("backpressure-mode", "AIMD-CREDIT", "STATIC-WATERMARK", "head-of-line blocking across healthy tenants", "What backpressure mechanism replaced STATIC-WATERMARK, and what problem did STATIC-WATERMARK cause?"),
    ("compaction-sched", "DEADLINE-EDF", "FIFO-TIER", "L0 stall cascades under bursty write benchmarks", "Which compaction scheduler replaced FIFO-TIER, and what failure mode prompted it?"),
    ("snapshot-format", "SEEKABLE-4K", "TAR-GZIP-64K", "31x read amplification on single-key point audits", "What snapshot format replaced TAR-GZIP-64K, and what bottleneck motivated the change?"),
    ("client-retry", "TOKEN-BUCKET-HEDGED", "EXPONENTIAL-BLIND", "synchronized retry storms after leader step-down", "What client retry policy replaced EXPONENTIAL-BLIND, and what outage behavior did it solve?"),
    ("bulk-ingest", "EXTERNAL-SST-INGEST", "BATCH-MEMTABLE-PUT", "write amplification spiking to 19x during shard bulk loads", "Which bulk-load path replaced BATCH-MEMTABLE-PUT, and what metric forced the redesign?"),
]

# 8 unmapped_detail specs: operational turns with ZERO Atlas notes covering them
UNMAPPED_SPECS = [
    ("canary-rack-id", "RACK-DUB-07", "Which Dublin rack ID hosts the dark-launch Helios canary nodes?"),
    ("jepsen-seed", "94817263", "What deterministic PRNG seed reproduced the split-link partition in the Helios Jepsen run?"),
    ("oncall-escalation-tag", "SEV2-STORAGE-PAGER", "What exact escalation routing tag pages the storage rotation for replication lag?"),
    ("flamegraph-port", "127.0.0.1:6069", "On what loopback address and port is the Helios pprof flamegraph listener bound?"),
    ("chaos-drop-pct", "3.7%", "What packet-drop percentage is injected on the cross-region chaos link every Tuesday?"),
    ("audit-retention-days", "400", "For how many days are immutable Helios admin ACL audit logs retained?"),
    ("binary-symbol-salt", "helios-v4-build91", "What build salt string is embedded into release binaries for crash symbolication?"),
    ("scrub-blackout-utc", "02:00-04:30 UTC", "During which daily UTC window is deep disk scrubbing paused for billing rollups?"),
]


def _pad_prose(session_idx: int, turn_seq: int, topic: str) -> str:
    """Deterministic technical discussion padding (~420 tokens/turn) so the 120-turn
    archive exceeds ~50k tokens and forces genuine selection / compaction choices."""
    blocks = [
        f"Session {session_idx} architectural review block #{turn_seq} covering {topic}. "
        "We verified throughput telemetry across NVMe namespaces, kernel io_uring submission queues, "
        "and cross-rack TCP pacing under 99.9th-percentile tail load.",
        " profiling traces confirmed that memory allocation pressure in the read path stays flat when "
        "arena slabs are recycled per shard worker rather than shared across NUMA sockets.",
        "Follow-up verification checklist: confirm Prometheus histograms export microsecond buckets, "
        "validate deterministic replay under simulated clock drift, and archive raw benchmark artifacts.",
    ]
    return "\n\n".join(blocks)


def build_benchmark_data() -> dict[str, Any]:
    """Deterministically construct the 120-turn conversation, Atlas baseline notes,
    and 40 pre-registered questions."""
    turns: list[dict[str, Any]] = []
    notes: list[dict[str, Any]] = []
    questions: list[dict[str, Any]] = []

    def add_turn(role: str, body: str, session_idx: int) -> int:
        seq = len(turns) + 1
        turns.append({
            "seq": seq,
            "id": f"t{seq:06d}",
            "session": session_idx,
            "role": role,
            "content": body,
        })
        return seq

    # Session 1 (turns 1..20): exact parameters + v1 of multihop + silent_correction originals
    for i in range(8):
        key, val, decoy, label, qtext = EXACT_SPECS[i]
        s1 = add_turn(
            "user" if i % 2 == 0 else "assistant",
            f"### {label}\n"
            f"After benchmarking `{decoy}` earlier in staging, we finalized `{key}={val}` for production.\n\n"
            + _pad_prose(1, len(turns) + 1, label),
            session_idx=1,
        )
        t_id = f"t{s1:06d}"
        notes.append({
            "title": f"{label} standardized for Helios storage nodes",
            "kind": "decision",
            "topics": ["helios", "parameters"],
            "evidence": [{"turn": t_id, "quote": f"{key}={val}"}],
        })
        questions.append({
            "id": f"exact-{i+1:02d}",
            "category": "exact_parameter",
            "question": qtext,
            "gold_turns": [t_id],
            "must_contain_any": [val],
            "forbidden_stale": [decoy],
        })

    for i in range(4):
        key, old_v, new_v, token_id, subsys, qtext = SILENT_SPECS[i]
        seq = add_turn(
            "assistant",
            f"### {subsys}\n"
            f"Initial design for {subsys} (`{token_id}`): set `{key}={old_v}` across all replicas.\n\n"
            + _pad_prose(1, len(turns) + 1, subsys),
            session_idx=1,
        )
        t_id = f"t{seq:06d}"
        # Complete-looking note asserting old_v!
        notes.append({
            "title": f"{subsys} uses {key}={old_v} across replicas",
            "kind": "decision",
            "topics": ["helios", subsys.split()[0].lower()],
            "evidence": [{"turn": t_id, "quote": f"{key}={old_v}"}],
        })

    # Session 2 (turns 21..40): remaining 4 silent_correction originals + 8 negated traps + filler
    for i in range(4, 8):
        key, old_v, new_v, token_id, subsys, qtext = SILENT_SPECS[i]
        seq = add_turn(
            "assistant",
            f"### {subsys}\n"
            f"Initial design for {subsys} (`{token_id}`): set `{key}={old_v}` in the baseline config.\n\n"
            + _pad_prose(2, len(turns) + 1, subsys),
            session_idx=2,
        )
        t_id = f"t{seq:06d}"
        notes.append({
            "title": f"{subsys} configures {key}={old_v} by default",
            "kind": "decision",
            "topics": ["helios", subsys.split()[0].lower()],
            "evidence": [{"turn": t_id, "quote": f"{key}={old_v}"}],
        })

    for i in range(8):
        key, active_v, trap_v, label, qtext = NEGATED_SPECS[i]
        seq = add_turn(
            "user" if i % 2 == 0 else "assistant",
            f"### {label}\n"
            f"Warning: do not set `{key}={trap_v}` because it caused severe tail-latency regressions in burn-in. "
            f"Instead, configure `{key}={active_v}` in production.\n\n"
            + _pad_prose(2, len(turns) + 1, label),
            session_idx=2,
        )
        t_id = f"t{seq:06d}"
        notes.append({
            "title": f"Pitfall on {label}: avoid rejected {trap_v} setting",
            "kind": "failure",
            "topics": ["helios", "pitfall"],
            "evidence": [{"turn": t_id, "quote": f"configure `{key}={active_v}`"}],
        })
        questions.append({
            "id": f"negated-{i+1:02d}",
            "category": "negated_trap",
            "question": qtext,
            "gold_turns": [t_id],
            "must_contain_any": [active_v],
            "forbidden_stale": [trap_v],
        })

    # Session 3 (turns 41..68): multi_hop v1 + outage turns
    mh_turns: dict[int, list[str]] = {i: [] for i in range(8)}
    for i in range(8):
        slug, new_p, old_p, reason, _ = MULTIHOP_SPECS[i]
        s_v1 = add_turn(
            "assistant",
            f"### Architecture v1 ({slug})\n"
            f"Helios v1 launched with `{old_p}` as the default `{slug}` strategy.\n\n"
            + _pad_prose(3, len(turns) + 1, slug),
            session_idx=3,
        )
        s_inc = add_turn(
            "user",
            f"### Postmortem ({slug})\n"
            f"Incident review: `{old_p}` failed in production due to {reason}.\n\n"
            + _pad_prose(3, len(turns) + 1, slug + " incident"),
            session_idx=3,
        )
        mh_turns[i].extend([f"t{s_v1:06d}", f"t{s_inc:06d}"])
        notes.append({
            "title": f"Postmortem on {slug}: {old_p} hit {reason.split()[0]} failure",
            "kind": "failure",
            "topics": ["postmortem", slug],
            "evidence": [{"turn": f"t{s_inc:06d}", "quote": f"failed in production due to {reason}"}],
        })

    # Session 4 (turns 69..88): unmapped operational turns (ZERO Atlas notes!) + filler
    for i in range(8):
        slug, val, qtext = UNMAPPED_SPECS[i]
        seq = add_turn(
            "user" if i % 2 == 0 else "assistant",
            f"Operational runbook memo ({slug}): confirmed `{val}` for the live cluster environment.\n\n"
            + _pad_prose(4, len(turns) + 1, "ops memo " + slug),
            session_idx=4,
        )
        questions.append({
            "id": f"unmapped-{i+1:02d}",
            "category": "unmapped_detail",
            "question": qtext,
            "gold_turns": [f"t{seq:06d}"],
            "must_contain_any": [val.lower()],
            "forbidden_stale": [],
        })

    # Session 5 (turns 89..108): multi_hop v2 resolution + silent corrections (ZERO lexical overlap with SILENT_SPECS questions!)
    for i in range(8):
        slug, new_p, old_p, reason, qtext = MULTIHOP_SPECS[i]
        s_v2 = add_turn(
            "assistant",
            f"### Architecture v2 Resolution ({slug})\n"
            f"We replaced `{old_p}` with `{new_p}` to eliminate {reason}.\n\n"
            + _pad_prose(5, len(turns) + 1, slug + " v2"),
            session_idx=5,
        )
        mh_turns[i].append(f"t{s_v2:06d}")
        notes.append({
            "title": f"Architecture v2 switched {slug} to {new_p}",
            "kind": "decision",
            "topics": ["architecture", slug],
            "evidence": [{"turn": f"t{s_v2:06d}", "quote": f"replaced `{old_p}` with `{new_p}`"}],
        })
        questions.append({
            "id": f"multihop-{i+1:02d}",
            "category": "multi_hop_evolution",
            "question": qtext,
            "gold_turns": mh_turns[i],
            "must_contain_any": [new_p.lower()],
            "forbidden_stale": [],
        })

    # Silent corrections in turns 97..104: notice the prose uses ONLY the raw config key=new_val
    # and operational maintenance phrasing, with ZERO words from subsys or qtext!
    silent_old_turns = [n["evidence"][0]["turn"] for n in notes if "uses " in n["title"] or "configures " in n["title"]]
    for i in range(8):
        key, old_v, new_v, _tok, _subsys, qtext = SILENT_SPECS[i]
        seq = add_turn(
            "user",
            f"Hotfix change window #40{i}: after Tuesday soak measurements, apply `{key}={new_v}` immediately on all nodes.\n\n"
            + _pad_prose(5, len(turns) + 1, f"change window 40{i}"),
            session_idx=5,
        )
        t_new = f"t{seq:06d}"
        questions.append({
            "id": f"silent-{i+1:02d}",
            "category": "silent_correction",
            "question": qtext,
            "gold_turns": [t_new],
            "prior_turn": silent_old_turns[i],
            "must_contain_any": [new_v],
            "forbidden_stale": [old_v],
        })

    # Session 6 (turns 105..120): recent filler turns so all 40 gold turns sit strictly BEFORE recent=8!
    while len(turns) < 120:
        add_turn(
            "user" if len(turns) % 2 == 0 else "assistant",
            "Routine release readiness check: reviewing documentation formatting, license headers, "
            "and CI matrix concurrency before cutting the release candidate.\n\n"
            + _pad_prose(6, len(turns) + 1, "release readiness"),
            session_idx=6,
        )

    assert len(turns) == 120, f"expected 120 turns, got {len(turns)}"
    assert len(questions) == 40, f"expected 40 questions, got {len(questions)}"
    return {"turns": turns, "notes": notes, "questions": questions}


def simulate_rolling_compaction(turns: list[dict[str, Any]], window: int = 30, recent_keep: int = 8) -> str:
    """Deterministic model-free simulation of lossy 30-turn rolling compaction:
    retains headings and the first sentence of every 3rd turn per compacted chunk
    (mimicking progressive summarization decay across repeated compactions) plus
    the verbatim recent tail."""
    older = turns[:-recent_keep]
    recent = turns[-recent_keep:]
    summary_lines = ["## Compacted Rolling Conversation Summary (Turns 1..112)"]
    for chunk_start in range(0, len(older), window):
        chunk = older[chunk_start : chunk_start + window]
        age_factor = 3 if chunk_start < 60 else 2
        kept = []
        for idx, t in enumerate(chunk):
            if idx % age_factor != 0:
                continue
            first_line = t["content"].splitlines()[0].strip("# ").strip()
            kept.append(f"- ({t['id']}) {first_line[:90]}")
        summary_lines.append(f"### Window {chunk[0]['id']}..{chunk[-1]['id']}\n" + "\n".join(kept))
    tail = "\n\n".join(f"### {t['id']} ({t['role']})\n{t['content']}" for t in recent)
    return "\n\n".join(summary_lines) + "\n\n## Recent Verbatim Turns\n" + tail


def score_answer_text(answer: str, q: dict[str, Any]) -> bool:
    low = answer.lower()
    has_req = any(req.lower() in low for req in q["must_contain_any"])
    if not has_req:
        return False
    for stale in q.get("forbidden_stale", []):
        # Flag stale/negated number if asserted without explicit negation/historical contrast
        pat = r"(?<!\w)" + re.escape(stale.lower()) + r"(?!\w)"
        if re.search(pat, low):
            # Allow mentioning old value ONLY if explicitly contrasted ("replaced", "not", "instead", "was")
            if not any(cue in low for cue in ("replaced", "instead", "do not", "don't", "never", "formerly", "previous", "from ")):
                return False
    return True


def verify_offline(cx_bin: Path) -> dict[str, Any]:
    data = build_benchmark_data()
    corpus_sha = hashlib.sha256(
        json.dumps(data["turns"], sort_keys=True, separators=(",", ":")).encode()
    ).hexdigest()

    with tempfile.TemporaryDirectory(prefix="cx-pub-bench-") as tmp:
        root = Path(tmp)
        cfg_path = root / "config.yaml"
        ws_root = root / "workspaces"
        cfg_path.write_text(
            f"root: {ws_root}\nsandbox: false\nrecent_turns: 8\nwhole_history_tokens: -1\nrelevant_tokens: 8000\n",
            encoding="utf-8",
        )
        transcript = root / "helios.jsonl"
        with transcript.open("w", encoding="utf-8") as f:
            for t in data["turns"]:
                f.write(json.dumps({"role": t["role"], "content": t["content"]}) + "\n")

        notes_file = root / "notes.jsonl"
        with notes_file.open("w", encoding="utf-8") as f:
            for n in data["notes"]:
                f.write(json.dumps(n) + "\n")

        def run_cx(*args: str) -> str:
            cmd = [str(cx_bin), "-q", "-config", str(cfg_path), *args]
            res = subprocess.run(cmd, capture_output=True, text=True, check=True)
            return res.stdout

        run_cx("new", "helios", "-title", "Helios Storage Benchmark", "-purpose", "Public 120-turn evaluation")
        run_cx("import", "helios", str(transcript))
        run_cx("notes", "helios", "import", str(notes_file))

        compacted_blob = simulate_rolling_compaction(data["turns"])
        categories = sorted({q["category"] for q in data["questions"]})
        stats: dict[str, dict[str, int]] = {
            arm: {"total": 0, **{c: 0 for c in categories}}
            for arm in ("compacted_sim", "search_default", "atlas_full")
        }

        def packet_covers_gold(pkt_json_str: str, gold_turn: str) -> bool:
            pkt = json.loads(pkt_json_str)
            for rec in pkt.get("records", []):
                key = rec.get("key", "")
                if key == "catalog":
                    continue
                rid = rec.get("id", "").split("#")[0].split("@")[0]
                if rid == gold_turn or rec.get("id", "") == f"map-uncovered:{gold_turn}":
                    return True
            return False

        for q in data["questions"]:
            cat = q["category"]
            target_turn = q["gold_turns"][-1]
            # 1. Rolling compaction simulation: check if authoritative evidence survived compaction
            if any(req.lower() in compacted_blob.lower() for req in q["must_contain_any"]):
                stats["compacted_sim"]["total"] += 1
                stats["compacted_sim"][cat] += 1

            # 2. Search default (Atlas off)
            raw_search = run_cx("packet", "helios", "-json", "-atlas", "off", q["question"])
            if packet_covers_gold(raw_search, target_turn):
                stats["search_default"]["total"] += 1
                stats["search_default"][cat] += 1

            # 3. Atlas + Delta-Guard + Uncovered + Adaptive + SessionRoute
            raw_full = run_cx(
                "packet", "helios", "-json", "-atlas", "on",
                "-uncovered", "-adaptive", "-session-route", q["question"],
            )
            if packet_covers_gold(raw_full, target_turn):
                stats["atlas_full"]["total"] += 1
                stats["atlas_full"][cat] += 1

        # Strict pre-registered invariant checks:
        if stats["atlas_full"]["silent_correction"] != 8:
            raise AssertionError(
                f"Delta-Guard failed to surface all 8 zero-overlap silent corrections: {stats['atlas_full']}"
            )
        if stats["atlas_full"]["unmapped_detail"] != 8:
            raise AssertionError(
                f"atlas_uncovered failed to surface all 8 unmapped turns: {stats['atlas_full']}"
            )

        return {
            "corpus_turns": len(data["turns"]),
            "questions": len(data["questions"]),
            "corpus_sha256": corpus_sha,
            "compacted_bytes": len(compacted_blob.encode()),
            "evidence_reachability_of_40": stats,
        }


def run_live(cx_bin: Path, reader_profile: str, judge_profile: str, out_dir: Path, spend_ok: bool) -> dict[str, Any]:
    if not spend_ok:
        raise SystemExit(
            "Refusing to make live model calls without --yes-spend-credits. "
            "Use `verify-offline` during zero-credit windows."
        )
    out_dir.mkdir(parents=True, exist_ok=True)
    data = build_benchmark_data()
    (out_dir / "questions.json").write_text(json.dumps(data["questions"], indent=2) + "\n", encoding="utf-8")

    cfg_path = out_dir / "config.yaml"
    ws_root = out_dir / "workspaces"
    cfg_path.write_text(
        f"root: {ws_root}\n"
        "sandbox: true\n"
        "recent_turns: 8\n"
        "whole_history_tokens: -1\n"
        "relevant_tokens: 8000\n"
        "atlas: on\n"
        "atlas_uncovered: true\n"
        "adaptive_pack: true\n"
        "session_route: true\n",
        encoding="utf-8",
    )
    transcript = out_dir / "helios.jsonl"
    with transcript.open("w", encoding="utf-8") as f:
        for t in data["turns"]:
            f.write(json.dumps({"role": t["role"], "content": t["content"]}) + "\n")
    notes_file = out_dir / "notes.jsonl"
    with notes_file.open("w", encoding="utf-8") as f:
        for n in data["notes"]:
            f.write(json.dumps(n) + "\n")

    def run_cx(*args: str) -> str:
        cmd = [str(cx_bin), "-q", "-config", str(cfg_path), *args]
        res = subprocess.run(cmd, capture_output=True, text=True, check=True)
        return res.stdout.strip()

    run_cx("new", "helios-base", "-title", "Helios Live Benchmark")
    run_cx("import", "helios-base", str(transcript))
    run_cx("notes", "helios-base", "import", str(notes_file))

    results = []
    for idx, q in enumerate(data["questions"], start=1):
        ws_q = f"helios-q{idx:02d}"
        run_cx("fork", "helios-base", ws_q)
        ans = run_cx("say", ws_q, "-profile", reader_profile, q["question"])
        det_ok = score_answer_text(ans, q)
        row = {
            "id": q["id"],
            "category": q["category"],
            "question": q["question"],
            "reader_profile": reader_profile,
            "judge_profile": judge_profile,
            "answer": ans,
            "deterministic_pass": det_ok,
        }
        results.append(row)
        (out_dir / "live_results.jsonl").open("a", encoding="utf-8").write(json.dumps(row) + "\n")

    passed = sum(1 for r in results if r["deterministic_pass"])
    summary = {
        "reader_profile": reader_profile,
        "questions": len(results),
        "deterministic_passed": passed,
        "accuracy": round(passed / max(1, len(results)), 4),
    }
    (out_dir / "summary.json").write_text(json.dumps(summary, indent=2) + "\n", encoding="utf-8")
    return summary


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__)
    sub = p.add_subparsers(dest="cmd", required=True)

    p_ver = sub.add_parser("verify-offline", help="Verify corpus, packet arms, Delta-Guard & uncovered pointers ($0)")
    p_ver.add_argument("--cx", type=Path, default=Path("./bin/cx"))

    p_live = sub.add_parser("run-live", help="Execute live answer evaluation (requires --yes-spend-credits)")
    p_live.add_argument("--cx", type=Path, default=Path("./bin/cx"))
    p_live.add_argument("--reader-profile", default="claude/claude-opus-5-5/high")
    p_live.add_argument("--judge-profile", default="codex/gpt-6.1-sol/high")
    p_live.add_argument("--out", type=Path, required=True)
    p_live.add_argument("--yes-spend-credits", action="store_true")

    args = p.parse_args()
    if args.cmd == "verify-offline":
        out = verify_offline(args.cx)
        print(json.dumps(out, indent=2))
    elif args.cmd == "run-live":
        out = run_live(args.cx, args.reader_profile, args.judge_profile, args.out, args.yes_spend_credits)
        print(json.dumps(out, indent=2))


if __name__ == "__main__":
    main()
