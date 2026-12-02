"""Whole-dialogue paired resampling for the balanced follow-up panel."""
from collections import defaultdict
import random


def dialogue_intervals(short, long, per_dialogue=4):
    groups = defaultdict(list)
    if short.keys() != long.keys():
        raise ValueError("unpaired questions")
    for qid in sorted(short):
        groups[qid.split(":")[0]].append((int(long[qid]) - int(short[qid]), int(short[qid] != long[qid])))
    if len(groups) != 10 or any(len(rows) != per_dialogue for rows in groups.values()):
        raise ValueError(f"expected ten dialogues of {per_dialogue} cases each")
    scale = 100 / len(short)
    totals = {k: tuple(map(sum, zip(*rows))) for k,rows in groups.items()}
    keys = sorted(totals)
    rng = random.Random(20261128)
    deltas, reversals = [], []
    for _ in range(10000):
        sample = [totals[k] for k in rng.choices(keys,k=len(keys))]
        delta, flips = map(sum,zip(*sample))
        deltas.append(scale*delta)
        reversals.append(scale*flips)
    def bounds(values):
        values.sort()
        def percentile(p):
            pos = (len(values)-1)*p
            low = int(pos)
            return values[low]+(pos-low)*(values[low+1]-values[low])
        return [percentile(.025),percentile(.975)]
    delta_total, flip_total = map(sum,zip(*totals.values()))
    return {"net_long_minus_short_pp":scale*delta_total, "net_ci95_pp":bounds(deltas),
            "flip_percent":scale*flip_total,"flip_ci95_percent":bounds(reversals),
            "dialogues":{k:{"long_correct_minus_short_correct":v[0],"flips":v[1]} for k,v in totals.items()}}
