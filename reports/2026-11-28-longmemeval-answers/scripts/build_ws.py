#!/usr/bin/env python3
"""Write each LongMemEval-S question's history as a cx import file, and its
question for the reader. No gold field (answer, answer_session_ids) is
written anywhere a reader or the indexer can see.

usage: build_ws.py <dataset.json> <out dir> [qid ...]
"""
import datetime
import hashlib
import json
import os
import sys

DIGEST = "d6f21ea9d60a0d56f34a05b609c79c88a451d2ae03597821ea3d5a9678c3a442"


def stamp(s):
    # "2023/05/20 (Sat) 02:21" -> RFC 3339; the release gives one time per session
    d = datetime.datetime.strptime(s.split(" (")[0] + " " + s.split(") ")[1], "%Y/%m/%d %H:%M")
    return d.strftime("%Y-%m-%dT%H:%M:00Z")


def main():
    path, out = sys.argv[1], sys.argv[2]
    want = set(sys.argv[3:])
    h = hashlib.sha256(open(path, "rb").read()).hexdigest()
    if h != DIGEST:
        sys.exit("dataset digest mismatch")
    data = json.load(open(path))
    os.makedirs(os.path.join(out, "imports"), exist_ok=True)
    qs = []
    for q in data:
        if want and q["question_id"] not in want:
            continue
        order = sorted(range(len(q["haystack_sessions"])), key=lambda i: stamp(q["haystack_dates"][i]))
        msgs = []
        for i in order:
            t = stamp(q["haystack_dates"][i])
            for m in q["haystack_sessions"][i]:
                msgs.append({"role": m["role"], "content": m["content"], "timestamp": t})
        json.dump(msgs, open(os.path.join(out, "imports", q["question_id"] + ".json"), "w"))
        qs.append({"qid": q["question_id"], "type": q["question_type"], "abstention": q["question_id"].endswith("_abs"),
                   "message": "Current date: " + q["question_date"] + "\n\n" + q["question"], "turns": len(msgs),
                   "sorted_already": order == list(range(len(order)))})
    json.dump(qs, open(os.path.join(out, "questions.json"), "w"), indent=1)
    print(len(qs), "questions written;", sum(q["sorted_already"] for q in qs), "had sessions already in date order")


if __name__ == "__main__":
    main()
