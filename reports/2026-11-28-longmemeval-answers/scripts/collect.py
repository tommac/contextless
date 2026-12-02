#!/usr/bin/env python3
"""Rebuild the answers of one or more answer runs from their journals into
one hypotheses file for the judge, dropping answers the audit flagged.
Rows from later runs replace earlier ones for the same question and arm.

usage: collect.py <out hypotheses.jsonl> <flagged.json or -> <workflow dir>...
"""
import hashlib
import json
import os
import sys


def main():
    out, flagged_path, wdirs = sys.argv[1], sys.argv[2], sys.argv[3:]
    drop = set()
    if flagged_path != "-":
        drop = {(f["arm"], f["qid"]) for f in json.load(open(flagged_path))}
    rows = {}
    for w in wdirs:
        labels = {}
        for line in open(os.path.join(w, "journal.jsonl")):
            d = json.loads(line)
            if d.get("type") == "started":
                labels[d["key"]] = d.get("label", "")
            elif d.get("type") == "result":
                lab = labels.get(d.get("key"), "")
                if not lab.startswith("answer:"):
                    continue
                _, arm, qid = lab.split(":", 2)
                r = d.get("result") or {}
                rows[(arm, qid)] = str(r.get("answer", "")) if isinstance(r, dict) else ""
    # the judge's order says nothing about the arm
    keys = sorted(rows, key=lambda k: hashlib.sha256(("|".join(k)).encode()).hexdigest())
    n = empty = 0
    with open(out, "w") as f:
        for arm, qid in keys:
            if (arm, qid) in drop:
                continue
            h = rows[(arm, qid)]
            empty += h.strip() == ""
            f.write(json.dumps({"key": f"{arm}|{qid}", "question_id": qid, "hypothesis": h}) + "\n")
            n += 1
    print(f"{n} answers written ({empty} empty), {len(drop & set(rows))} dropped by the audit")


if __name__ == "__main__":
    main()
