#!/usr/bin/env python3
"""Score the LongMemEval answer test as RUNBOOK.md fixes it.

usage: analyze.py <labels.jsonl> [--flagged flagged.json] [--only stage1|stage2] [--json out.json]
"""
import json
import math
import os
import random
import sys
from collections import Counter, defaultdict

L = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
ARMS = ["none", "livenomap", "livebig", "livemap", "full"]
TESTS = [("livemap", "livenomap"), ("livemap", "livebig")]
DESCRIBED = [("livemap", "full"), ("livenomap", "full"), ("livebig", "livenomap"), ("full", "none")]


def mcnemar(b, c):
    n = b + c
    if n == 0:
        return 1.0
    k = min(b, c)
    return min(1.0, 2 * sum(math.comb(n, i) for i in range(k + 1)) / 2 ** n)


def boot(diffs, seed=20261126, rounds=10000):
    rng = random.Random(seed)
    n = len(diffs)
    m = sorted(sum(diffs[rng.randrange(n)] for _ in range(n)) / n for _ in range(rounds))
    return m[int(0.025 * rounds)], m[int(0.975 * rounds) - 1]


def main():
    labels_path = sys.argv[1]
    arg = lambda k: sys.argv[sys.argv.index(k) + 1] if k in sys.argv else None
    qs = {q["qid"]: q for q in json.load(open(os.path.join(L, "work", "questions.json")))}
    stages = json.load(open(os.path.join(L, "work", "stages.json")))
    only = set(stages[arg("--only")]) if arg("--only") else None
    flagged = json.load(open(arg("--flagged"))) if arg("--flagged") else []
    drops = Counter(f["arm"] for f in flagged)
    dropped_keys = {(f["arm"], f["qid"]) for f in flagged}
    if "--keep-flagged" in sys.argv:
        drops = Counter()
    lab = defaultdict(dict)
    models = Counter()
    for line in open(labels_path):
        r = json.loads(line)
        arm, qid = r["key"].split("|", 1)
        if only and qid not in only:
            continue
        if (arm, qid) in dropped_keys and "--keep-flagged" not in sys.argv:
            continue
        lab[arm][qid] = 1 if r["label"] else 0
        models[r.get("model", "")] += 1
    allq = sorted(set().union(*[set(v) for v in lab.values()]))
    live = json.load(open(os.path.join(L, "live-index.json"))) if os.path.exists(os.path.join(L, "live-index.json")) else {}
    print(f"questions {len(allq)}; judge models {dict(models)}; audit drops {dict(drops)}")
    out = {"questions": len(allq), "models": dict(models), "drops": dict(drops), "arms": {}}
    print(f"\n{'arm':10} {'n':>4} {'accuracy':>8} {'abst.':>6} {'tokens':>8}")
    for arm in ARMS:
        have = [q for q in allq if q in lab[arm]]
        if not have:
            continue
        acc = sum(lab[arm][q] for q in have) / len(have)
        ab = [q for q in have if qs[q]["abstention"]]
        abacc = sum(lab[arm][q] for q in ab) / len(ab) if ab else float("nan")
        toks = []
        for q in have:
            e = live.get(f"{q}|{arm}")
            if e:
                t = e["tokens"]
                pl = os.path.join(L, "pulls", arm, q + ".json")
                if os.path.exists(pl):
                    t += json.load(open(pl))["tokens"]
                toks.append(t)
        tk = sum(toks) / len(toks) if toks else float("nan")
        out["arms"][arm] = dict(n=len(have), accuracy=acc, abstention=abacc, tokens=tk)
        print(f"{arm:10} {len(have):4d} {acc:8.3f} {abacc:6.3f} {tk:8.0f}")

    def compare(x, y):
        pair = [q for q in allq if q in lab[x] and q in lab[y]]
        if not pair:
            return None
        d = [lab[x][q] - lab[y][q] for q in pair]
        b, c = sum(v > 0 for v in d), sum(v < 0 for v in d)
        lo, hi = boot(d)
        return dict(a=x, b=y, n=len(pair), only_a=b, only_b=c, diff=sum(d) / len(pair), ci=[lo, hi], p=mcnemar(b, c))

    tests = [t for t in (compare(*p) for p in TESTS) if t]
    order = sorted(range(len(tests)), key=lambda i: tests[i]["p"])
    worst = 0.0
    for rank, i in enumerate(order):
        worst = max(worst, min(1.0, (len(tests) - rank) * tests[i]["p"]))
        tests[i]["holm"] = worst
    none = out["arms"].get("none", {}).get("accuracy", float("nan"))
    trust = {"none at most 0.15": none <= 0.15, "judge model gpt-4o-2024-08-06 on every row": set(models) == {"gpt-4o-2024-08-06"},
             "audit drops at most 5 percent": all(drops[a] <= 0.05 * max(1, out["arms"].get(a, {}).get("n", 1) + drops[a]) for a in drops)}
    ir = [json.load(open(os.path.join(L, "index-runs", f))) for f in os.listdir(os.path.join(L, "index-runs")) if f.endswith(".json")]
    ir = [r for r in ir if r["qid"] in set(allq)]
    trust["indexing failed for at most 5 percent"] = sum(not r.get("ok") for r in ir) <= 0.05 * max(1, len(ir))
    print("\ntrust:", {k: ("pass" if v else "FAIL") for k, v in trust.items()})
    print("\nThe two tests (exact McNemar, Holm across the two):")
    for t in tests:
        a, ahead = t["a"], t["only_a"] > t["only_b"]
        if t["holm"] < 0.05 and ahead:
            v = "THE MAP HELPS THE ENGINE" if t["b"] == "livenomap" else "SELECTION, NOT SIZE"
        elif t["holm"] < 0.05:
            v = "THE MAP HURTS" if t["b"] == "livenomap" else "SIZE EXPLAINS IT"
        elif t["ci"][1] < 0.03:
            v = "no gain worth having" if t["b"] == "livenomap" else "SIZE EXPLAINS IT"
        else:
            v = "inconclusive"
        if not all(trust.values()):
            v += " [NOT TRUSTED]"
        t["verdict"] = v
        print(f"  {t['a']} against {t['b']}: n {t['n']}, only {t['a']} right {t['only_a']}, only {t['b']} right {t['only_b']}, "
              f"difference {t['diff']:+.3f} (95% interval {t['ci'][0]:+.3f} to {t['ci'][1]:+.3f}), p {t['p']:.3g}, Holm {t['holm']:.3g}: {v}")
    out["tests"], out["trust"] = tests, trust
    print("\nDescribed only:")
    out["described"] = []
    for p in DESCRIBED:
        t = compare(*p)
        if not t:
            continue
        lvl = " (level with full)" if p[1] == "full" and t["ci"][0] <= 0 <= t["ci"][1] and t["ci"][0] > -0.05 else ""
        out["described"].append(t)
        print(f"  {t['a']} against {t['b']}: n {t['n']}, {t['only_a']}-{t['only_b']}, difference {t['diff']:+.3f} (95% interval {t['ci'][0]:+.3f} to {t['ci'][1]:+.3f}), p {t['p']:.3g}{lvl}")
    print("\nby question type (accuracy):")
    types = sorted({qs[q]["type"] for q in allq})
    show = [a for a in ARMS if a in out["arms"]]
    print("  " + f"{'type':26}{'n':>4} " + " ".join(f"{a:>9}" for a in show))
    out["by_type"] = {}
    for ty in types:
        tq = [q for q in allq if qs[q]["type"] == ty]
        cells = {a: sum(lab[a].get(q, 0) for q in tq if q in lab[a]) / max(1, sum(1 for q in tq if q in lab[a])) for a in show}
        out["by_type"][ty] = dict(n=len(tq), **cells)
        print("  " + f"{ty:26}{len(tq):4d} " + " ".join(f"{cells[a]:9.3f}" for a in show))
    if arg("--json"):
        json.dump(out, open(arg("--json"), "w"), indent=1)


if __name__ == "__main__":
    main()
