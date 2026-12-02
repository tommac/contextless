#!/usr/bin/env python3
"""Import and index the histories of the given stage with the engine's own
indexer (cx index, atlas on), several workspaces at a time. Resumable: a
history with a done marker is skipped. Writes index-runs/<qid>.json.

usage: index_all.py <stage1|stage2|qid,qid> [parallel]
"""
import concurrent.futures
import json
import os
import subprocess
import sys
import time

L = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
CX = os.path.join(L, "cx")
CFG = os.path.join(L, "configs", "index.yaml")


def run(qid):
    out = os.path.join(L, "index-runs", qid + ".json")
    if os.path.exists(out) and json.load(open(out)).get("ok"):
        return qid, "skipped"
    ws = os.path.join(L, "root", "workspaces", qid)
    t0 = time.time()
    log = []
    if not os.path.isdir(os.path.join(ws, "turns")):
        for cmd in ([CX, "-q", "-config", CFG, "new", qid], [CX, "-q", "-config", CFG, "import", qid, os.path.join(L, "work", "imports", qid + ".json")]):
            p = subprocess.run(cmd, capture_output=True, text=True)
            log.append(p.stdout[-300:] + p.stderr[-300:])
            if p.returncode != 0:
                json.dump({"qid": qid, "ok": False, "stage": "import", "log": log}, open(out, "w"), indent=1)
                return qid, "import failed"
    p = subprocess.run([CX, "-config", CFG, "index", qid], capture_output=True, text=True)
    ok = p.returncode == 0
    cards = len(os.listdir(os.path.join(ws, "cards"))) if os.path.isdir(os.path.join(ws, "cards")) else 0
    notes = len(os.listdir(os.path.join(ws, "notes"))) if os.path.isdir(os.path.join(ws, "notes")) else 0
    turns = len(os.listdir(os.path.join(ws, "turns")))
    json.dump({"qid": qid, "ok": ok, "seconds": round(time.time() - t0), "turns": turns, "cards": cards, "notes": notes,
               "calls": p.stderr.count("→ index"), "stderr_tail": p.stderr[-1500:]}, open(out, "w"), indent=1)
    return qid, f"{'ok' if ok else 'FAILED'} {turns} turns, {cards} cards, {notes} notes, {round(time.time() - t0)} s"


def main():
    os.makedirs(os.path.join(L, "index-runs"), exist_ok=True)
    st = json.load(open(os.path.join(L, "work", "stages.json")))
    qids = st[sys.argv[1]] if sys.argv[1] in st else sys.argv[1].split(",")
    par = int(sys.argv[2]) if len(sys.argv) > 2 else 4
    with concurrent.futures.ThreadPoolExecutor(par) as ex:
        for qid, msg in ex.map(run, qids):
            print(qid, msg, flush=True)


if __name__ == "__main__":
    main()
