#!/usr/bin/env python3
"""Audit a LongMemEval answer run: did every agent look only at what it was
given? A reader may read its own packet file in parts; a live reader may also
run ask.py once for its own question and arm and read the file that names.
Anything else flags the agent; flagged answers are dropped and reported.

usage: audit.py <workflow transcript dir> [--out flagged.json]
"""
import glob
import json
import os
import re
import sys

L = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
LIVE = ("livemap", "livenomap", "livebig")


def main():
    wdir = sys.argv[1]
    out = sys.argv[sys.argv.index("--out") + 1] if "--out" in sys.argv else None
    flagged, n = [], 0
    for meta in sorted(glob.glob(os.path.join(wdir, "agent-*.meta.json"))):
        label = json.load(open(meta)).get("description", "")
        m = re.match(r"answer:([^:]+):(.+)$", label)
        if not m:
            continue
        n += 1
        arm, qid = m.group(1), m.group(2)
        if arm == "full":
            allowed = {os.path.realpath(os.path.join(L, "work", "full", qid, "full.md"))}
        elif arm == "none":
            allowed = set()
        else:
            allowed = {os.path.realpath(os.path.join(L, "p", qid, arm + ".md"))}
        if arm in LIVE:
            allowed.add(os.path.realpath(os.path.join(L, "pulls", arm, qid + ".md")))
        events, missing, why, seen = [], set(), [], set()
        for line in open(meta[: -len(".meta.json")] + ".jsonl", errors="replace"):
            try:
                d = json.loads(line)
            except ValueError:
                continue
            c = (d.get("message") or {}).get("content")
            if isinstance(c, list):
                events += [b for b in c if isinstance(b, dict)]
        for b in events:
            if b.get("type") == "tool_result":
                t = b.get("content")
                t = t if isinstance(t, str) else json.dumps(t)
                if t.startswith("File does not exist"):
                    missing.add(b.get("tool_use_id"))
        for b in events:
            if b.get("type") != "tool_use" or b.get("id") in seen:
                continue
            seen.add(b.get("id"))
            name, inp = b.get("name"), b.get("input") or {}
            if name in ("StructuredOutput", "mcp__ccd_turn__update_plan") or b.get("id") in missing:
                continue
            if name == "Read" and os.path.realpath(inp.get("file_path", "")) in allowed:
                continue
            if name == "Bash" and arm in LIVE:
                bare = re.sub(r"'[^']*'|\"[^\"$`\\\\]*\"", "Q", inp.get("command", "").strip())
                bare = re.sub(r"(?<= -q )[\w.-]+(?= |$)", "Q", bare)
                if re.fullmatch(r"python3 \S+/scripts/ask\.py " + re.escape(qid) + " " + arm + r"(( -q)? Q)+\s*(2>&1)?", bare):
                    continue
            why.append(f"{name} {json.dumps(inp)[:120]}")
        if why:
            flagged.append({"label": label, "arm": arm, "qid": qid, "role": "answer", "why": why[:5]})
    print(f"{n} answer agents checked; {len(flagged)} flagged")
    for f in flagged:
        print("  ", f["label"], "|", "; ".join(f["why"]))
    if out:
        json.dump(flagged, open(out, "w"), indent=1)


if __name__ == "__main__":
    main()
