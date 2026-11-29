#!/usr/bin/env python3
"""Fixed split of the 500 questions into stage 1 (100, in proportion to
question type) and stage 2 (the other 400). Order within a type is by the
SHA-256 of the question id, so the split depends on nothing but the ids."""
import hashlib
import json
import sys

data = json.load(open(sys.argv[1]))
by = {}
for q in data:
    by.setdefault(q["question_type"], []).append(q["question_id"])
quota = {t: round(100 * len(v) / len(data)) for t, v in by.items()}
while sum(quota.values()) > 100:
    quota[max(quota, key=lambda t: quota[t])] -= 1
while sum(quota.values()) < 100:
    quota[max(quota, key=lambda t: len(by[t]) / 5 - quota[t])] += 1
s1 = []
for t, ids in sorted(by.items()):
    s1 += sorted(ids, key=lambda x: hashlib.sha256(x.encode()).hexdigest())[:quota[t]]
s2 = [q["question_id"] for q in data if q["question_id"] not in set(s1)]
json.dump({"stage1": s1, "stage2": s2, "quota": quota}, open(sys.argv[2], "w"), indent=1)
print("stage 1:", len(s1), quota, "| stage 2:", len(s2), "| abstention in stage 1:", sum(x.endswith("_abs") for x in s1))
