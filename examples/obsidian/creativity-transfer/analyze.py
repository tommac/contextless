"""Extract the frozen designs and score their transfer to independently collected traces."""
import argparse
from collections import Counter
import gzip
import hashlib
import json
from math import fsum
from pathlib import Path
import random
from statistics import mean

HERE = Path(__file__).resolve().parent
BUNDLE = HERE.parent / "creativity-study5" / "2026-11-27-run.json.gz"
BUNDLE_SHA = "22a4d971b0f2399dc68c535cb00f403cfc27aef4f0f59f02d10f98e8de694d01"
ARMS = ("free", "search", "random", "neutral", "labeled")
BASES = ("lru", "2q")
BRIEFS = tuple("C%02d" % i for i in range(1, 9))
REPEATS = (0, 1)
TEST_N = 20000


def read(path):
    return json.loads(path.read_bytes())


def write(path, obj):
    path.write_text(json.dumps(obj, indent=2, sort_keys=True, allow_nan=False) + "\n")


def digest(data):
    return hashlib.sha256(data).hexdigest()


def design_id(brief, repeat, arm):
    return f"{brief}:{repeat}:{arm}"


def frozen_designs():
    compressed = BUNDLE.read_bytes()
    if digest(compressed) != BUNDLE_SHA:
        raise ValueError("unexpected Round 5 bundle SHA-256")
    data = json.loads(gzip.decompress(compressed))
    policies, originality = {}, {}
    for row in data["results"]["rows"]:
        brief, rep, arm = row["case"], row["repeat"], row["arm"]
        if brief not in BRIEFS:
            continue
        ident = design_id(brief, rep, arm)
        matches = []
        for batch in range(4):
            job = f"revise-{rep}-{arm}-{batch}"
            key = digest((job + brief).encode())[:12]
            answers = data["responses"][job]["response"]["answers"]
            if key in answers:
                matches.append(answers[key]["policy"])
        if len(matches) != 1 or ident in policies or len(row["ratings"]) != 3:
            raise ValueError(f"missing or ambiguous frozen proposal or ratings for {ident}")
        policies[ident] = matches[0]
        originality[ident] = sum(r[0] for r in row["ratings"].values())  # same three raters per proposal
    expected = {design_id(b, r, a) for b in BRIEFS for r in REPEATS for a in ARMS}
    if set(policies) != expected:
        raise ValueError("incomplete candidate pool")
    return policies, originality


def choose(menu, scores, brief, rep):
    return min(menu, key=lambda name: (-scores[name], digest(design_id(brief, rep, name).encode())))


def crossed_interval(grid):
    # Entries are the paired differences in percentage points, averaged over both drafts.
    rng = random.Random(20261127)
    n, m = len(grid), len(grid[0])
    samples = []
    for _ in range(10000):
        clusters = rng.choices(range(n), k=n)
        briefs = rng.choices(range(m), k=m)
        samples.append(fsum(grid[i][j] for i in clusters for j in briefs) / (n * m))
    samples.sort()
    def quantile(p):
        pos = p * (len(samples) - 1)
        i = int(pos)
        return samples[i] + (pos - i) * (samples[i + 1] - samples[i])
    return [quantile(.025), quantile(.975)]


def contrast(series):
    clusters = sorted(series)
    grid = [[mean(series[t][b]) * 100 / TEST_N for b in BRIEFS] for t in clusters]
    cluster_deltas = dict(zip(clusters, map(mean, grid)))
    brief_deltas = dict(zip(BRIEFS, map(mean, zip(*grid))))
    def outcomes(values):
        return {label: sum(predicate(x) for x in values) for label, predicate in
                (("win", lambda x: x > 0), ("tie", lambda x: x == 0), ("loss", lambda x: x < 0))}
    return {"difference_pp": mean(cluster_deltas.values()), "ci95_pp": crossed_interval(grid),
            "cluster_wtl": outcomes(cluster_deltas.values()), "brief_wtl": outcomes(brief_deltas.values()),
            "cluster_differences_pp": cluster_deltas, "brief_differences_pp": brief_deltas}


def score(rows, traces, cap, policies, originality):
    eligible = [r for r in rows if r["capacity"] == cap]
    values = {(r["trace"], r["policy"]): r for r in eligible}
    expected = {(t, k) for t in traces for k in (*policies, *BASES)}
    if len(values) != len(eligible) or set(values) != expected:
        raise ValueError("incomplete or duplicate evaluation rows")
    for row in eligible:
        for field, n in (("warm_hits", 5000), ("validation_hits", 5000), ("test_hits", TEST_N)):
            if type(row[field]) is not int or not 0 <= row[field] <= n:
                raise ValueError("invalid hit count")
    totals = Counter()
    selections = {k: Counter() for k in ("trial", "judge", "trial_with_baselines", "trial_baselines_only")}
    ties = Counter()
    primary, secondary, incremental = {}, {}, {}
    for trace in traces:
        primary[trace], secondary[trace], incremental[trace] = {}, {}, {}
        for brief in BRIEFS:
            primary[trace][brief], secondary[trace][brief], incremental[trace][brief] = [], [], []
            for rep in REPEATS:
                keys = {arm: design_id(brief, rep, arm) for arm in ARMS}
                keys.update({name: name for name in BASES})
                test = {a: values[trace, key]["test_hits"] for a, key in keys.items()}
                validation = {a: values[trace, key]["validation_hits"] for a, key in keys.items()}
                grading = {a: originality[keys[a]] for a in ARMS}
                for name in keys:
                    totals[name] += test[name]
                for name, menu, selector in (("trial", ARMS, validation), ("judge", ARMS, grading),
                                              ("trial_with_baselines", tuple(keys), validation),
                                              ("trial_baselines_only", BASES, validation)):
                    choice = choose(menu, selector, brief, rep)
                    selections[name][choice] += 1
                    top = selector[choice]
                    ties[name] += sum(selector[a] == top for a in menu) > 1
                    totals[name] += test[choice]
                    if name == "trial":
                        trial = choice
                    elif name == "judge":
                        judge = choice
                    elif name == "trial_with_baselines":
                        mixed = choice
                    else:
                        baseline = choice
                incremental[trace][brief].append(test[mixed] - test[baseline])
                totals["mean_candidate"] += sum(test[a] for a in ARMS) / len(ARMS)
                totals["hindsight_best_candidate"] += max(test[a] for a in ARMS)
                primary[trace][brief].append(test["labeled"] - test["free"])
                secondary[trace][brief].append(test[trial] - test[judge])
    count = len(traces) * len(BRIEFS) * len(REPEATS)
    vectors = {tuple(values[t, key]["test_hits"] for t in traces) for key in policies}
    return {"hit_rate_percent": {k: v * 100 / (count * TEST_N) for k, v in totals.items()},
            "labeled_minus_free": contrast(primary), "trial_minus_judge": contrast(secondary),
            "exploratory_trial_mixed_minus_baselines": contrast(incremental),
            "tie_resolutions": ties, "selection_counts": selections,
            "distinct_test_hit_count_vectors": len(vectors)}


def main():
    ap = argparse.ArgumentParser(description=__doc__)
    sub = ap.add_subparsers(dest="command", required=True)
    make = sub.add_parser("policies")
    make.add_argument("out", type=Path)
    analyze = sub.add_parser("score")
    for field in ("hits", "manifest", "out"):
        analyze.add_argument(field, type=Path)
    args = ap.parse_args()
    policies, ratings = frozen_designs()
    if args.command == "policies":
        write(args.out, policies)
        return
    hits, manifest = read(args.hits), read(args.manifest)
    traces = sorted(Path(x["file"]).stem for x in manifest["clusters"])
    if len(traces) != len(set(traces)) or not traces:
        raise ValueError("bad cluster manifest")
    if [hits.get(k) for k in ("warm_requests", "validation_requests", "test_requests")] != [5000, 5000, TEST_N]:
        raise ValueError("unexpected split")
    results = {cap: score(hits["rows"], traces, cap, policies, ratings) for cap in (64, 8)}
    primary = results[64]["labeled_minus_free"]
    write(args.out, {"protocol_sha256": digest((HERE / "protocol.md").read_bytes()),
                     "trace_manifest_sha256": digest(args.manifest.read_bytes()),
                     "round5_bundle_sha256": BUNDLE_SHA, "clusters": len(traces), "candidates": len(policies),
                     "unique_policy_objects": len({json.dumps(p, sort_keys=True) for p in policies.values()}),
                     "meets_curation_threshold": primary["difference_pp"] >= .5 and primary["ci95_pp"][0] > 0,
                     "capacities": results})


if __name__ == "__main__":
    main()
