#!/usr/bin/env python3
"""First packets of the live arms, built by `cx packet` (read-only) from the
indexed workspaces: livemap (map shown), livenomap (atlas off) and livebig
(atlas off, relevant_tokens raised by the map's share of that question's
livemap packet). Writes p/<qid>/<arm>.md and live-index.json.

usage: build_live.py <qid>...   (or "all")
"""
import json
import os
import subprocess
import sys

L = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
CX = os.path.join(L, "cx")
ROOT = os.path.join(L, "root")
BASE = "root: {root}\nsandbox: true\nreview: off\n"


def config(arm, qid, extra_tokens=0):
    d = os.path.join(L, "configs")
    os.makedirs(d, exist_ok=True)
    if arm == "livemap":
        path, text = os.path.join(d, "livemap.yaml"), BASE + "atlas: auto\n"
    elif arm == "livenomap":
        path, text = os.path.join(d, "livenomap.yaml"), BASE + "atlas: off\n"
    else:
        path, text = os.path.join(d, f"livebig-{qid}.yaml"), BASE + f"atlas: off\nrelevant_tokens: {8000 + extra_tokens}\n"
    text = text.format(root=ROOT)
    if not os.path.exists(path) or open(path).read() != text:
        open(path, "w").write(text)
    return path


def packet(cfg, qid, message):
    out = subprocess.run([CX, "-q", "-config", cfg, "packet", qid, "-json", "-brief", "--", message], capture_output=True, text=True)
    if out.returncode != 0:
        raise RuntimeError(f"{qid}: cx packet failed: {out.stderr[-300:]}")
    return json.loads(out.stdout)


def main():
    qs = {q["qid"]: q for q in json.load(open(os.path.join(L, "work", "questions.json")))}
    want = list(qs) if sys.argv[1:] == ["all"] else sys.argv[1:]
    ipath = os.path.join(L, "live-index.json")
    index = json.load(open(ipath)) if os.path.exists(ipath) else {}
    for qid in want:
        q = qs[qid]
        made = {}
        for arm in ("livemap", "livenomap"):
            cfg = config(arm, qid)
            made[arm] = (cfg, packet(cfg, qid, q["message"]))
        p_map, p_off = made["livemap"][1], made["livenomap"][1]
        # raise the paragraph budget until the packet is the map packet's size
        # (within 3 percent): more budget does not add as many packet tokens,
        # because turns put in verbatim leave the catalog
        target, base = p_map["brief_tokens"], p_off["brief_tokens"]
        extra, last = max(0, target - base), None
        for _ in range(6):
            cfg = config("livebig", qid, extra)
            p_big = packet(cfg, qid, q["message"])
            got = p_big["brief_tokens"]
            # matched, or search has run out of paragraphs that match the question
            if abs(got - target) <= 0.03 * target or got <= base or (last is not None and got <= last * 1.005):
                break
            last = got
            extra = max(0, int(extra * (target - base) / max(1, got - base)))
        made["livebig"] = (cfg, p_big)
        for arm, (cfg, p) in made.items():
            if p["too_big"] or p["whole_history"]:
                raise RuntimeError(f"{qid} {arm}: too big or whole history")
            d = os.path.join(L, "p", qid)
            os.makedirs(d, exist_ok=True)
            open(os.path.join(d, arm + ".md"), "w").write(p["brief"])
            keys = {}
            for r in p["records"]:
                keys[r["key"]] = keys.get(r["key"], 0) + 1
            index[f"{qid}|{arm}"] = {"qid": qid, "arm": arm, "config": cfg, "message": q["message"], "tokens": p["brief_tokens"], "keys": keys,
                                     "target": target if arm == "livebig" else None,
                                     "omitted": len(p.get("omitted") or []), "profile": p["profile"]}
        json.dump(index, open(ipath, "w"), indent=1)
    for arm in ("livemap", "livenomap", "livebig"):
        t = [v["tokens"] for v in index.values() if v["arm"] == arm]
        if t:
            print(f"{arm}: {len(t)} packets, mean {sum(t)/len(t):.0f} tokens, min {min(t)}, max {max(t)}")


if __name__ == "__main__":
    main()
