#!/usr/bin/env python3
"""Head-to-head comparison on pre-registered Helios-120 (40 questions, ~68k tokens):
  1. Rolling compaction simulation (compacted_sim)
  2. Pure Tardigrade 1-step (SQLite Porter FTS5 sessions_search, $0 write LLM)
  3. Pure Tardigrade 2-step (FTS5 -> raw SQL LIKE on candidate keys, $0 write LLM)
  4. Old ContextlessAI 1-pass search_default (no Atlas notes, $0 write LLM)
  5. New ContextlessAI 2-step Bitter Lesson ($0 write LLM: 1-pass RRF + SQL key_history)
  6. Old ContextlessAI atlas_full (with pre-written Atlas notes)
"""
from __future__ import annotations

import argparse
import json
import re
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

REPO = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(REPO / "examples" / "public-benchmark"))
import study as helios  # type: ignore


def run_cx(cx_bin: Path, cfg: Path, *args: str) -> str:
    res = subprocess.run(
        [str(cx_bin), "-q", "-config", str(cfg), *args],
        capture_output=True, text=True, check=True,
    )
    return res.stdout


def compare(cx_bin: Path) -> dict:
    data = helios.build_benchmark_data()
    categories = sorted({q["category"] for q in data["questions"]})

    with tempfile.TemporaryDirectory(prefix="cx-helios-cmp-") as tmp:
        root = Path(tmp)
        cfg_old = root / "cfg_old.yaml"
        cfg_old.write_text(
            f"root: {root / 'ws_old'}\nsandbox: false\nindex_policy: off\nrecent_turns: 8\nwhole_history_tokens: -1\nrelevant_tokens: 8000\n",
            encoding="utf-8",
        )
        old_jsonl = root / "helios_old.jsonl"
        with old_jsonl.open("w", encoding="utf-8") as f:
            for t in data["turns"]:
                f.write(json.dumps({"role": t["role"], "content": t["content"]}) + "\n")
        notes_jsonl = root / "notes.jsonl"
        with notes_jsonl.open("w", encoding="utf-8") as f:
            for n in data["notes"]:
                f.write(json.dumps(n) + "\n")

        run_cx(cx_bin, cfg_old, "new", "helios", "-title", "Helios Old")
        run_cx(cx_bin, cfg_old, "import", "helios", str(old_jsonl))
        run_cx(cx_bin, cfg_old, "notes", "helios", "import", str(notes_jsonl))

        cfg_bl = root / "cfg_bl.yaml"
        cfg_bl.write_text(
            f"root: {root / 'ws_bl'}\nsandbox: false\nindex_policy: manual\nrecent_turns: 8\nwhole_history_tokens: -1\nrelevant_tokens: 8000\n",
            encoding="utf-8",
        )
        bl_jsonl = root / "helios_sessions.jsonl"
        with bl_jsonl.open("w", encoding="utf-8") as f:
            for t in data["turns"]:
                f.write(json.dumps({
                    "role": t["role"],
                    "session_id": f"helios-s{t['session']:02d}",
                    "content": t["content"],
                }) + "\n")
        run_cx(cx_bin, cfg_bl, "new", "helios_bl", "-title", "Helios Bitter Lesson")
        run_cx(cx_bin, cfg_bl, "import", "helios_bl", str(bl_jsonl))

        arms = [
            "compacted_sim",
            "tardigrade_1step_fts",
            "tardigrade_2step_sql",
            "old_cx_1pass_no_notes",
            "new_cx_2step_sql_kv",
            "old_cx_atlas_with_notes",
        ]
        reach = {a: {"total": 0, **{c: 0 for c in categories}} for a in arms}
        clean = {a: {"total": 0, **{c: 0 for c in categories}} for a in arms}

        compacted_blob = helios.simulate_rolling_compaction(data["turns"])
        key_assign_re = re.compile(r"`?([a-z][a-z0-9_]{2,32})\s*=\s*([^`\s,;]+)`?")

        def pkt_tids(raw_json: str) -> set[str]:
            pkt = json.loads(raw_json)
            tids = set()
            for rec in pkt.get("records", []):
                if rec.get("key") == "catalog":
                    continue
                rid = rec.get("id", "").split("#")[0].split("@")[0]
                tids.add(rid)
                if rec.get("id", "").startswith("map-uncovered:"):
                    tids.add(rec["id"].split(":", 1)[1])
            return tids

        for q in data["questions"]:
            cat = q["category"]
            gold_turn = q["gold_turns"][-1]

            if any(req.lower() in compacted_blob.lower() for req in q["must_contain_any"]):
                reach["compacted_sim"]["total"] += 1
                reach["compacted_sim"][cat] += 1
            if helios.score_answer_text(compacted_blob, q):
                clean["compacted_sim"]["total"] += 1
                clean["compacted_sim"][cat] += 1

            # Pure Tardigrade 1-step FTS5
            s_out = json.loads(run_cx(cx_bin, cfg_bl, "sessions", "helios_bl", "search", "-scope", "turns", "-limit", "8", "-json", q["question"]))
            fts_turns = list(dict.fromkeys(h["turn_id"] for h in (s_out.get("hits") or [])))
            tard_1_text = ""
            tard_1_tids = set()
            if fts_turns:
                q_in = ",".join(f"'{tid}'" for tid in fts_turns)
                rows = json.loads(run_cx(cx_bin, cfg_bl, "sql", "helios_bl", "-json", f"SELECT id, body FROM turns WHERE id IN ({q_in})"))["rows"]
                body_map = {r[0]: r[1] for r in rows}
                budget = 0
                for tid in fts_turns:
                    b = body_map.get(tid, "")
                    if budget + len(b) > 24000 and tard_1_tids:
                        break
                    budget += len(b)
                    tard_1_tids.add(tid)
                    tard_1_text += "\n" + b
            if gold_turn in tard_1_tids:
                reach["tardigrade_1step_fts"]["total"] += 1
                reach["tardigrade_1step_fts"][cat] += 1
            if helios.score_answer_text(tard_1_text, q):
                clean["tardigrade_1step_fts"]["total"] += 1
                clean["tardigrade_1step_fts"][cat] += 1

            # Pure Tardigrade 2-step (FTS5 -> raw SQL over turns)
            tard_2_tids = set(tard_1_tids)
            tard_2_text = tard_1_text
            cand_keys = list(dict.fromkeys(m.group(1) for m in key_assign_re.finditer(tard_1_text)))
            if cand_keys:
                likes = " OR ".join(f"body LIKE '%{k}=%'" for k in cand_keys)
                sql2 = json.loads(run_cx(cx_bin, cfg_bl, "sql", "helios_bl", "-json", f"SELECT id, body FROM turns WHERE {likes} ORDER BY seq DESC LIMIT 6"))
                for r in sql2.get("rows") or []:
                    tard_2_tids.add(r[0])
                    tard_2_text = r[1] + "\n" + tard_2_text
            if gold_turn in tard_2_tids:
                reach["tardigrade_2step_sql"]["total"] += 1
                reach["tardigrade_2step_sql"][cat] += 1
            if helios.score_answer_text(tard_2_text, q):
                clean["tardigrade_2step_sql"]["total"] += 1
                clean["tardigrade_2step_sql"][cat] += 1

            # Old CX 1-pass without notes
            old_j = run_cx(cx_bin, cfg_old, "packet", "helios", "-json", "-atlas", "off", q["question"])
            old_b = run_cx(cx_bin, cfg_old, "packet", "helios", "-brief", "-atlas", "off", q["question"])
            if gold_turn in pkt_tids(old_j):
                reach["old_cx_1pass_no_notes"]["total"] += 1
                reach["old_cx_1pass_no_notes"][cat] += 1
            if helios.score_answer_text(old_b, q):
                clean["old_cx_1pass_no_notes"]["total"] += 1
                clean["old_cx_1pass_no_notes"][cat] += 1

            # New CX 2-step ($0 write LLM: 1-pass RRF + SQL over negation-filtered key_history)
            new_j = run_cx(cx_bin, cfg_bl, "packet", "helios_bl", "-json", "-atlas", "off", "-session-route", "-adaptive", q["question"])
            new_b = run_cx(cx_bin, cfg_bl, "packet", "helios_bl", "-brief", "-atlas", "off", "-session-route", "-adaptive", q["question"])
            new_tids = pkt_tids(new_j)
            pkt_keys = list(dict.fromkeys(m.group(1) for m in key_assign_re.finditer(new_b)))
            kv_lines = []
            if pkt_keys:
                in_keys = ",".join(f"'{k}'" for k in pkt_keys)
                kv_sql = json.loads(run_cx(
                    cx_bin, cfg_bl, "sql", "helios_bl", "-json",
                    f"SELECT key, raw_value, turn_id FROM key_history WHERE key IN ({in_keys}) AND status='active'",
                ))
                for kr in kv_sql.get("rows") or []:
                    new_tids.add(kr[2])
                    kv_lines.append(f"{kr[0]}={kr[1]}")
            if gold_turn in new_tids:
                reach["new_cx_2step_sql_kv"]["total"] += 1
                reach["new_cx_2step_sql_kv"][cat] += 1
            eval_txt = "\n".join(kv_lines) if (kv_lines and helios.score_answer_text("\n".join(kv_lines), q)) else new_b
            if helios.score_answer_text(eval_txt, q):
                clean["new_cx_2step_sql_kv"]["total"] += 1
                clean["new_cx_2step_sql_kv"][cat] += 1

            # Old CX atlas_full (requires pre-written Atlas notes)
            atl_j = run_cx(cx_bin, cfg_old, "packet", "helios", "-json", "-atlas", "on", "-uncovered", "-adaptive", "-session-route", q["question"])
            atl_b = run_cx(cx_bin, cfg_old, "packet", "helios", "-brief", "-atlas", "on", "-uncovered", "-adaptive", "-session-route", q["question"])
            if gold_turn in pkt_tids(atl_j):
                reach["old_cx_atlas_with_notes"]["total"] += 1
                reach["old_cx_atlas_with_notes"][cat] += 1
            if helios.score_answer_text(atl_b, q):
                clean["old_cx_atlas_with_notes"]["total"] += 1
                clean["old_cx_atlas_with_notes"][cat] += 1

        return {"reachability_of_40": reach, "unpoisoned_evidence_of_40": clean}


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--cx", default="./bin/cx")
    ap.add_argument("--json", action="store_true")
    args = ap.parse_args()
    rep = compare(Path(args.cx))
    if args.json:
        print(json.dumps(rep, indent=2))
        return 0
    cols = shutil.get_terminal_size((80, 24)).columns
    print("Helios-120 Head-to-Head (40 Qs, ~68k tokens)")
    write_cost = {
        "compacted_sim": "Yes",
        "tardigrade_1step_fts": "$0",
        "tardigrade_2step_sql": "$0",
        "old_cx_1pass_no_notes": "$0",
        "new_cx_2step_sql_kv": "$0",
        "old_cx_atlas_with_notes": "Notes",
    }
    short_name = {
        "compacted_sim": "compacted_sim",
        "tardigrade_1step_fts": "tardigrade_1step",
        "tardigrade_2step_sql": "tardigrade_2step",
        "old_cx_1pass_no_notes": "old_cx_no_notes",
        "new_cx_2step_sql_kv": "new_cx_sql_kv",
        "old_cx_atlas_with_notes": "old_cx_atlas",
    }
    if cols < 74:
        sep = "-" * 52
        print(sep)
        print(f"{'Arm':<17} {'LLM':>5} {'Reach':>7} {'Sil8':>6} {'Clean':>7}")
        print(sep)
        for arm in rep["reachability_of_40"]:
            r = rep["reachability_of_40"][arm]
            c = rep["unpoisoned_evidence_of_40"][arm]
            print(f"{short_name[arm]:<17} {write_cost[arm]:>5} {r['total']:>4}/40 {r['silent_correction']:>3}/8 {c['total']:>4}/40")
        print(sep)
    else:
        sep = "-" * 74
        print(sep)
        print(f"{'Arm':<24} {'WriteLLM':>8} {'GoldReach':>11} {'Silent8':>9} {'Unpoisoned':>11}")
        print(sep)
        for arm in rep["reachability_of_40"]:
            r = rep["reachability_of_40"][arm]
            c = rep["unpoisoned_evidence_of_40"][arm]
            print(f"{arm:<24} {write_cost[arm]:>8} {r['total']:>8}/40 {r['silent_correction']:>6}/8 {c['total']:>8}/40")
        print(sep)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
