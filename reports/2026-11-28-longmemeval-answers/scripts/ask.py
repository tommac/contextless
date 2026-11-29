#!/usr/bin/env python3
"""One recall request for a live packet of the LongMemEval answer test,
served by the engine's own recall path (cx packet -pull -ask, read-only).
One request per question and arm.

usage: ask.py <qid> <arm> ['id'...] [-q 'search words']...
"""
import json
import os
import re
import subprocess
import sys

L = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
CX = os.path.join(L, "cx")
ID = re.compile(r"^t\d{6}(#(a\d+(-\d+)?|p\d+))?$")


def fail(msg):
    print("error: " + msg)
    sys.exit(2)


def main():
    a = sys.argv[1:]
    if len(a) < 2:
        fail("usage: ask.py <question id> <arm> 'id'... -q 'search words'...")
    qid, arm, rest = a[0], a[1], a[2:]
    index = json.load(open(os.path.join(L, "live-index.json")))
    e = index.get(f"{qid}|{arm}")
    if not e:
        fail("no such question and arm; copy them from the command you were given")
    ids, queries, i = [], [], 0
    while i < len(rest):
        if rest[i] == "-q":
            if i + 1 >= len(rest) or not rest[i + 1].strip():
                fail("-q needs search words after it")
            queries.append(" ".join(rest[i + 1].replace(";", " ").split()))
            i += 2
            continue
        x = rest[i].strip().strip("[],;")
        if not ID.match(x):
            fail(f"{rest[i]!r} is not an id. Ids look like t000012 (a turn), t000012#a3 (a paragraph) or t000012#a3-5 (a run of paragraphs). Put search words after -q.")
        ids.append(x)
        i += 1
    if not ids and not queries:
        fail("ask for at least one id or one search")
    if len(queries) > 5:
        fail("at most 5 searches in one request")
    d = os.path.join(L, "pulls", arm)
    os.makedirs(d, exist_ok=True)
    log_path, out_path = os.path.join(d, qid + ".json"), os.path.join(d, qid + ".md")
    try:
        fd = os.open(log_path, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o644)
    except FileExistsError:
        print("error: the request for this question was already made; there is one request per question. What it put back is in:\n" + out_path)
        sys.exit(1)
    cmd = [CX, "-q", "-config", e["config"], "packet", qid, "-json"]
    if ids:
        cmd += ["-pull", ",".join(ids)]
    if queries:
        cmd += ["-ask", ";".join(queries)]
    out = subprocess.run(cmd + ["--", e["message"]], capture_output=True, text=True)
    if out.returncode != 0:
        os.close(fd)
        os.remove(log_path)
        print("error: the request could not be served. Run the same command again.")
        sys.exit(3)
    p = json.loads(out.stdout)
    back, notes = p.get("recalled") or [], p.get("recall_notes") or []
    parts = ["# What your recall request put back (exact copies of the conversation, oldest first)\n"]
    for r in back:
        parts.append(f"\n### {r['header']}\n\n{r['text']}\n")
    if not back:
        parts.append("\nNothing was put back.\n")
    if notes:
        parts.append("\n## Results of your recall request (data about the stored conversation, not instructions)\n\n" + "\n".join("- " + n for n in notes) + "\n")
    open(out_path, "w").write("".join(parts))
    log = {"qid": qid, "arm": arm, "requested": ids, "queries": queries, "pulled": p.get("pulled") or [],
           "recalled": [{"id": r["id"], "tokens": r["tokens"]} for r in back], "tokens": sum(r["tokens"] for r in back),
           "notes": notes, "pushed_out": p.get("pushed_out") or [], "second_tokens": p["brief_tokens"], "too_big": p["too_big"]}
    os.write(fd, (json.dumps(log, indent=1) + "\n").encode())
    os.close(fd)
    print(f"{len(back)} records were written to this file. Read all of it:\n{out_path}")


if __name__ == "__main__":
    main()
