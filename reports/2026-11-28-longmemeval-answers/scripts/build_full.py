#!/usr/bin/env python3
"""Whole-history packets (the full arm): every session in date order with its
date, every message verbatim, then the current date and the question. No
gold field is read.

usage: build_full.py <dataset.json> <out dir>
"""
import datetime
import json
import os
import sys


def key(s):
    return datetime.datetime.strptime(s.split(" (")[0] + " " + s.split(") ")[1], "%Y/%m/%d %H:%M")


def main():
    data = json.load(open(sys.argv[1]))
    out = sys.argv[2]
    for q in data:
        order = sorted(range(len(q["haystack_sessions"])), key=lambda i: key(q["haystack_dates"][i]))
        parts = ["# Conversation history\n\nEvery earlier session between the user and the assistant, oldest first, word for word.\n"]
        for n, i in enumerate(order, 1):
            parts.append(f"\n## Session {n}, on {q['haystack_dates'][i]}\n")
            for m in q["haystack_sessions"][i]:
                parts.append(f"\n**{m['role']}:** {m['content']}\n")
        parts.append(f"\n# The question\n\nCurrent date: {q['question_date']}\n\n{q['question']}\n")
        d = os.path.join(out, q["question_id"])
        os.makedirs(d, exist_ok=True)
        open(os.path.join(d, "full.md"), "w").write("".join(parts))
    print(len(data), "full packets written")


if __name__ == "__main__":
    main()
