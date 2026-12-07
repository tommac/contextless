#!/usr/bin/env python3
"""Chronos-180: Hard Unsaturated Multi-Horizon Self-Improvement Benchmark.

Constructs a 24-session, 240-turn (~95k-token) + 60-raw-event systems archive
and 180 hard probes across 6 failure families under a tight 900-token ranked
packet budget:
  1. tool_only_event        (30 Qs): Ports, seeds, errno & SSTable IDs only in L2 tool events (+30 noise events)
  2. zero_overlap_supersede (30 Qs): Silent later key=new_val hotfixes with zero shared topic words + negated lures
  3. split_qa_reply         (30 Qs): Terse user question in turn k + terse assistant answer in k+1 omitting subject
  4. multi_session_pair     (30 Qs): Requires BOTH early incident root-cause AND later session fix in 1,800 tokens
  5. rare_id_bridge         (30 Qs): Question names subsystem -> turn A links rare ticket ID -> turn B holds metric
  6. vocab_flooded_value    (30 Qs): Exact numbers/dates/caps buried inside heavy cross-session vocabulary sharing

Runs `./bin/cx evolve` with strict Train (60) + Validation (60) hill-climbing
(keeping improvements, reverting regressions/ties, stopping automatically on 5
consecutive runs with no improvement) and evaluates once on the Locked Blind
Held-Out split (60 unseen questions) against Rolling Compaction and Arjun
Kumar's Tardigrade FTS5.
"""
from __future__ import annotations

import argparse
import json
import random
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path


def build_chronos_180() -> tuple[list[dict], list[dict]]:
    rng = random.Random(20261206)
    sessions: list[dict] = [
        {"session_id": f"chronos-s{idx:02d}", "turns": []}
        for idx in range(1, 25)
    ]
    probes: list[dict] = []

    filler_topics = [
        ("storage replication", "NVMe queue pacing, WAL segment recycling, and raft quorum heartbeats stayed nominal across staging racks."),
        ("cache admission", "TinyLFU sketch counters, arena slab eviction, and bloom false-positive telemetry were reviewed during load soak."),
        ("rpc transport", "gRPC stream flow-control windows, TLS session ticket rotation, and tail latency histograms passed canary checks."),
        ("compaction scheduler", "L0 to L2 SSTable subcompaction concurrency, tombstone reaper watermarks, and I/O rate caps held steady."),
    ]

    def pad(s_idx: int, salt: int) -> str:
        t1_name, t1_body = filler_topics[(s_idx + salt) % len(filler_topics)]
        t2_name, t2_body = filler_topics[(s_idx + salt + 2) % len(filler_topics)]
        return (
            f"Routine {t1_name} review (session {s_idx}, block {salt}): {t1_body}\n\n"
            f"Secondary {t2_name} check: {t2_body} Confirm metrics export before sign-off."
        )

    def add_msg(s_idx: int, role: str, content: str, events: list[dict] | None = None) -> None:
        day = 1 + (s_idx - 1)
        msg_num = len(sessions[s_idx - 1]["turns"]) + 1
        ts = f"2026-11-{day:02d}T{9 + (msg_num % 8):02d}:{(msg_num * 5) % 60:02d}:00Z"
        entry: dict = {
            "role": role,
            "session_id": f"chronos-s{s_idx:02d}",
            "timestamp": ts,
            "content": content,
        }
        if events:
            entry["events"] = events
        sessions[s_idx - 1]["turns"].append(entry)

    # 1. Family: tool_only_event (30 Qs) + 30 distractor tool events
    subsystems_tool = [
        "aurora-ingestor", "borealis-proxy", "caldera-index", "delphi-router", "eclipse-wal",
        "fjord-reaper", "glacier-store", "halcyon-bus", "ion-compactor", "juno-signer",
        "kestrel-cache", "lyra-sequencer", "mistral-sync", "nimbus-shard", "orion-broker",
        "pegasus-kv", "quasar-log", "rhein-fence", "solstice-raft", "titan-flusher",
        "umbra-gate", "vega-scanner", "warden-acl", "xenon-queue", "yukon-archiver",
        "zenith-balancer", "atlas-heartbeat", "beacon-gossip", "cipher-vault", "draco-merger",
    ]
    for i, svc in enumerate(subsystems_tool):
        s_idx = (i % 18) + 1
        port_or_val = f"ERR_SOCK_{7100 + i * 7}"
        add_msg(
            s_idx, "user",
            f"Run diagnostics on `{svc}` startup failure and check the socket trace.\n\n" + pad(s_idx, i),
        )
        add_msg(
            s_idx, "assistant",
            f"Completed `{svc}` diagnostics and restarted the daemon cleanly.\n\n" + pad(s_idx, i + 100),
            events=[
                {
                    "kind": "command",
                    "tool_name": "Bash",
                    "content": f"git status -sb && ls -la /srv/{svc}/conf",
                },
                {
                    "kind": "error",
                    "tool_name": "Bash",
                    "content": f"{svc} fatal startup diagnostic: code={port_or_val} on loopback listener",
                },
            ],
        )
        probes.append({
            "id": f"tool-{i+1:02d}",
            "category": "1_tool_only_event",
            "question": f"What exact diagnostic error code did `{svc}` report during its startup failure?",
            "required_all": [port_or_val],
        })

    # 2. Family: zero_overlap_supersede (30 Qs) — early session defines subsystem + key=old (and negated lure);
    #    later session (15..22) updates key=new with ZERO shared words with subsystem!
    greek_mods = [
        ("Alabaster", "alb_lease_ms"), ("Beryllium", "ber_batch_cap"), ("Cinnabar", "cin_flush_kb"),
        ("Dolomite", "dol_retry_max"), ("Electrum", "elc_quorum_ms"), ("Feldspar", "fld_bloom_bits"),
        ("Galena", "gal_scrub_par"), ("Hematite", "hem_ring_slots"), ("Ilmenite", "ilm_ticket_s"),
        ("Jasper", "jsp_frame_mib"), ("Kyanite", "kya_commit_us"), ("Lepidolite", "lep_epoch_min"),
        ("Malachite", "mal_window_pct"), ("Nepheline", "nep_shard_mib"), ("Obsidianite", "obs_gc_hrs"),
        ("Pyroxene", "pyr_jitter_ms"), ("Quartzite", "qtz_dict_kib"), ("Rhodonite", "rho_align_b"),
        ("Sodalite", "sod_inflight"), ("Tourmaline", "trm_backoff_ms"), ("Ulexite", "ulx_prealloc"),
        ("Vanadinite", "van_staleness_ms"), ("Willemite", "wil_io_mbps"), ("Xenotime", "xen_chunk_kib"),
        ("Yttrium", "ytt_seal_mib"), ("Zoisite", "zoi_suspect_ms"), (" celestite", "cel_drain_s"),
        ("Marcasite", "mrc_keepalive_s"), ("Spinel", "spn_arena_mib"), ("Tanzanite", "tnz_probe_ms"),
    ]
    for i, (mod_raw, key) in enumerate(greek_mods):
        mod = mod_raw.strip().capitalize()
        s_early = (i % 8) + 1
        s_late = 15 + (i % 8)
        old_v = str(120 + i * 5)
        lure_v = str(9000 + i * 11)
        new_v = str(410 + i * 9)
        add_msg(
            s_early, "assistant",
            f"### {mod} Replication & Coordination Spec\n"
            f"For the {mod} coordinator pipeline, we set `{key}={old_v}`. "
            f"Never configure `{key}={lure_v}` because it triggers cascading lock convoys.\n\n" + pad(s_early, i + 200),
        )
        add_msg(
            s_late, "user",
            f"Operational maintenance bulletin #{800 + i}: following Thursday soak telemetry, set `{key}={new_v}` across production nodes immediately.\n\n"
            + pad(s_late, i + 300),
        )
        probes.append({
            "id": f"sup-{i+1:02d}",
            "category": "2_zero_overlap_supersede",
            "question": f"In the {mod} coordinator pipeline spec, what `{key.split('_')[1]}` value is currently active?",
            "required_all": [new_v],
            "forbidden_stale": [lure_v],
        })

    # 3. Family: split_qa_reply (30 Qs) — question turn names entity; immediate reply turn states answer without repeating entity!
    qa_entities = [
        (" Peloton-01", "CHACHA20-POLY1305"), ("Peloton-02", "AES-256-GCM-SIV"), ("Peloton-03", "BLAKE3-KEYED"),
        ("Kodiak-04", "ROARING-BITMAP-64"), ("Kodiak-05", "ELIAS-FANO-INDEX"), ("Kodiak-06", "PREFIX-VARINT"),
        ("stratos-07", "BBRv3-PACED"), ("Stratos-08", "CUBIC-HYSTART"), ("Stratos-09", "DCTCP-ECN"),
        ("Valkyrie-10", "JEMALLOC-ARENA4"), ("Valkyrie-11", "MIMALLOC-SECURE"), ("Valkyrie-12", "TCMALLOC-PERCPU"),
        ("Nautilus-13", "IO-URING-SQPOLL"), ("Nautilus-14", "EPOLL-ONESHOT"), ("Nautilus-15", "KQUEUE-CLEAR"),
        ("Hyperion-16", "PARQUET-ZSTD3"), ("Hyperion-17", "ARROW-IPC-LZ4"), ("Hyperion-18", "VORTEX-ALP"),
        ("lynx-19", "SIPHASH-2-4"), ("Lynx-20", "WYHASH-FINAL4"), ("Lynx-21", "XXH3-STREAM"),
        ("cronos-22", "HYBRID-LOGICAL-CLK"), ("Cronos-23", "TRUETIME-BOUND"), ("Cronos-24", "MONOTONIC-EPOCH"),
        ("aegis-25", "SPIFFE-X509-SVID"), ("Aegis-26", "MACAROON-CAVEAT"), ("Aegis-27", "BISCUIT-ED25519"),
        ("talos-28", "CRUSH-STRAW2"), ("Talos-29", "RENDEZVOUS-HRW"), ("Talos-30", "JUMP-CONSISTENT"),
    ]
    for i, (ent_raw, ans_tok) in enumerate(qa_entities):
        ent = ent_raw.strip()
        s_idx = (i % 20) + 1
        add_msg(
            s_idx, "user",
            f"Quick check before freeze: which exact mechanism should the `{ent}` subsystem adopt?",
        )
        add_msg(
            s_idx, "assistant",
            f"Standardize on `{ans_tok}`—benchmark latency dropped 34% with zero regressions.\n\n" + pad(s_idx, i + 400),
        )
        probes.append({
            "id": f"qa-{i+1:02d}",
            "category": "3_split_qa_reply",
            "question": f"Which exact mechanism did we standardize on for the `{ent}` subsystem?",
            "required_all": [ans_tok],
        })

    # 4. Family: multi_session_pair (30 Qs) — requires BOTH early root-cause code AND later mitigation code in 1,800 tokens!
    for i in range(30):
        proj = f"PrismGate-{i+1:02d}"
        s_a = (i % 9) + 1
        s_b = 12 + (i % 10)
        cause = f"CAUSE_THROTTLE_{310 + i}"
        fix = f"MITIGATION_RING_{610 + i}"
        add_msg(
            s_a, "user",
            f"### {proj} Outage Postmortem (Part 1)\n"
            f"During the Tuesday spike on {proj}, profiling isolated root cause `{cause}` inside the ingress dispatcher.\n\n"
            + pad(s_a, i + 500) + "\n\n" + pad(s_a, i + 550),
        )
        add_msg(
            s_b, "assistant",
            f"### {proj} Remediation Sign-Off (Part 2)\n"
            f"To permanently close the {proj} ingress dispatch stall, we deployed `{fix}` in production.\n\n"
            + pad(s_b, i + 600) + "\n\n" + pad(s_b, i + 650),
        )
        probes.append({
            "id": f"pair-{i+1:02d}",
            "category": "4_multi_session_pair",
            "question": f"For `{proj}`, what root cause code was isolated in Part 1 and what remediation code closed the ingress dispatch stall in Part 2?",
            "required_all": [cause, fix],
        })

    # 5. Family: rare_id_bridge (30 Qs) — Turn A links named feature to rare ticket token (df=2);
    #    Turn B ONLY names the rare ticket token + result with ZERO shared content words with the question!
    for i in range(30):
        feat = f"SilverbackMesh-{i+1:02d}"
        rare_tok = f"TRK_BRIDGE_{9200 + i}"
        metric_val = f"LIM_{740 + i}_RPS"
        s_a = (i % 10) + 1
        s_b = 13 + (i % 9)
        add_msg(
            s_a, "user",
            f"Assign `{feat}` throughput target to engineering work-item `{rare_tok}`.\n\n" + pad(s_a, i + 700),
        )
        add_msg(
            s_b, "assistant",
            f"Resolved `{rare_tok}` during Friday soak: locked `{metric_val}` before cutover.\n\n" + pad(s_b, i + 800),
        )
        probes.append({
            "id": f"bridge-{i+1:02d}",
            "category": "5_rare_id_bridge",
            "question": f"What throughput target did we finalize for `{feat}`?",
            "required_all": [metric_val],
        })

    # 6. Family: vocab_flooded_value (30 Qs) — Exact numbers/caps surrounded by repeated vocabulary across turns
    flood_domains = [
        ("postgres replica pool", "replica_conn_limit", "connections"),
        ("kafka consumer lag", "max_poll_batch", "records"),
        ("redis cluster failover", "cluster_node_timeout", "milliseconds"),
        ("clickhouse merge tree", "max_bytes_to_merge", "megabytes"),
        ("envoy circuit breaker", "upstream_max_pending", "requests"),
    ]
    for i in range(30):
        dom, param, unit = flood_domains[i % len(flood_domains)]
        tier_tag = f"zone-{chr(97 + (i % 6))}{i // 6 + 1}"
        s_idx = (i % 20) + 1
        exact_num = f"{137 + i * 19}"
        add_msg(
            s_idx, "assistant",
            f"In `{tier_tag}` for the {dom}, set {param} to `{exact_num}` {unit} after load calibration.\n\n" + pad(s_idx, i + 900),
        )
        probes.append({
            "id": f"val-{i+1:02d}",
            "category": "6_vocab_flooded_value",
            "question": f"In `{tier_tag}` for the {dom}, how many {unit} did we set {param} to?",
            "required_all": [exact_num],
        })

    # Add recent session 23..24 routine turns so earlier gold turns are never trivially inside recent_turns=4!
    for s_idx in (23, 24):
        for k in range(6):
            add_msg(
                s_idx,
                "user" if k % 2 == 0 else "assistant",
                f"Release packaging checklist #{k+1}: verifying SBOM signatures, container UIDs, and changelog links.\n\n" + pad(s_idx, k + 999),
            )

    _ = rng
    flat_turns: list[dict] = []
    for s in sessions:
        flat_turns.extend(s["turns"])
    return flat_turns, probes


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--cx", default="./bin/cx", help="Path to built cx binary")
    ap.add_argument("--patience", type=int, default=5, help="Stop after N consecutive non-improving mutations")
    ap.add_argument("--budget", type=int, default=900, help="Ranked packet token budget (relevant_tokens)")
    ap.add_argument("--save-yaml", default="", help="Optional path to save winning evolved config YAML")
    ap.add_argument("--json", action="store_true", help="Print full JSON report")
    args = ap.parse_args()

    cx_bin = Path(args.cx)
    if not cx_bin.exists():
        print(f"error: cx binary not found at {cx_bin}; run `go build -o bin/cx ./cmd/cx`", file=sys.stderr)
        return 2

    flat_turns, probes = build_chronos_180()

    with tempfile.TemporaryDirectory(prefix="cx-chronos-evolve-") as tmp:
        root = Path(tmp)
        cfg_path = root / "config.yaml"
        cfg_path.write_text(
            f"root: {root / 'ws'}\n"
            "sandbox: false\n"
            "index_policy: manual\n"
            "recent_turns: 4\n"
            "whole_history_tokens: -1\n"
            f"relevant_tokens: {args.budget}\n",
            encoding="utf-8",
        )
        transcript_path = root / "chronos.jsonl"
        with transcript_path.open("w", encoding="utf-8") as f:
            for t in flat_turns:
                f.write(json.dumps(t) + "\n")
        probes_path = root / "probes.jsonl"
        with probes_path.open("w", encoding="utf-8") as f:
            for p in probes:
                f.write(json.dumps(p) + "\n")

        subprocess.run([str(cx_bin), "-q", "-config", str(cfg_path), "new", "chronos"], check=True, stdout=subprocess.DEVNULL)
        subprocess.run([str(cx_bin), "-q", "-config", str(cfg_path), "sync", "chronos", str(transcript_path)], check=True, stdout=subprocess.DEVNULL)

        if args.json:
            cmd = [str(cx_bin), "-q", "-config", str(cfg_path), "evolve", "chronos", str(probes_path),
                   "-patience", str(args.patience), "-budget", str(args.budget), "-json"]
            if args.save_yaml:
                cmd += ["-out", args.save_yaml]
            res = subprocess.run(cmd, text=True, capture_output=True, check=True)
            print(res.stdout)
            return 0

        cols = shutil.get_terminal_size((80, 24)).columns
        sep = "-" * min(cols, 76)
        print(f"Chronos-180 Self-Improving Loop (24 sessions, {len(flat_turns)} turns, 60 tool events, 180 Qs)")
        print(f"Split: 60 Train + 60 Val (120 Dev) | 60 Locked Blind Held-Out | patience={args.patience}, budget={args.budget} tok")
        print(sep)

        # Single-pass run: stream live iteration progress directly to terminal while writing JSON report & YAML!
        out_yaml = Path(args.save_yaml) if args.save_yaml else (root / "winner.yaml")
        rep_json = root / "report.json"
        cmd_live = [str(cx_bin), "-q", "-config", str(cfg_path), "evolve", "chronos", str(probes_path),
                    "-patience", str(args.patience), "-budget", str(args.budget),
                    "-out", str(out_yaml), "-report", str(rep_json)]
        subprocess.run(cmd_live, check=True)
        rep = json.loads(rep_json.read_text(encoding="utf-8"))

        print("\nHeld-Out Per-Category Breakdown (60 Unseen Questions, 10 per Family):")
        if cols < 74:
            s2 = "-" * 52
            print(s2)
            print(f"{'Category':<24} {'Tard':>7} {'Base':>7} {'Evol':>8}")
            print(s2)
            for cat in sorted(rep["held_out_winner"]["category_totals"]):
                tot = rep["held_out_winner"]["category_totals"][cat]
                tc = rep["held_out_tardigrade_fts5"]["by_category"].get(cat, 0)
                bc = rep["held_out_baseline"]["by_category"].get(cat, 0)
                wc = rep["held_out_winner"]["by_category"].get(cat, 0)
                short_c = cat[2:25]
                print(f"{short_c:<24} {tc:>4}/{tot:<2} {bc:>4}/{tot:<2} {wc:>5}/{tot:<2}")
            print(s2)
        else:
            print(sep)
            print(f"{'Category':<28} {'Tardigrade-FTS5':>15} {'CX-Baseline':>14} {'CX-Evolved':>14}")
            print(sep)
            for cat in sorted(rep["held_out_winner"]["category_totals"]):
                tot = rep["held_out_winner"]["category_totals"][cat]
                tc = rep["held_out_tardigrade_fts5"]["by_category"].get(cat, 0)
                bc = rep["held_out_baseline"]["by_category"].get(cat, 0)
                wc = rep["held_out_winner"]["by_category"].get(cat, 0)
                print(f"{cat:<28} {tc:>11}/{tot:<3} {bc:>10}/{tot:<3} {wc:>10}/{tot:<3}")
            print(sep)
        print("\nWinning Evolved Compiler Config:")
        print(out_yaml.read_text(encoding="utf-8").rstrip())
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
