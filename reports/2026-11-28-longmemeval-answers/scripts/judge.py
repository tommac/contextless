#!/usr/bin/env python3
"""Score hypotheses with the LongMemEval judge: the upstream prompts (read
from the pinned evaluate_qa.py, not retyped), gpt-4o-2024-08-06, temperature
0, at most 10 tokens, label = "yes" in the reply. The judge sees question,
reference and hypothesis only, never the arm.

usage: judge.py <dataset.json> <upstream evaluate_qa.py.txt> <hypotheses.jsonl> <labels.jsonl>
Resumable: rows already in labels.jsonl are not judged again.
"""
import ast
import json
import os
import re
import sys
import time
import urllib.error
import urllib.request

MODEL = "gpt-4o-2024-08-06"


def templates(src):
    """The five template strings of get_anscheck_prompt, in source order."""
    tree = ast.parse(src)
    fn = next(n for n in ast.walk(tree) if isinstance(n, ast.FunctionDef) and n.name == "get_anscheck_prompt")
    found = []
    for n in ast.walk(fn):
        if isinstance(n, ast.Assign) and any(getattr(t, "id", "") == "template" for t in n.targets):
            found.append((n.lineno, n.value.value))
    # ast.walk is breadth first; source order is line order
    out = [v for _, v in sorted(found)]
    if len(out) != 5:
        sys.exit(f"expected 5 templates, found {len(out)}")
    return dict(zip(["fact", "temporal", "update", "preference", "abstention"], out))


def prompt(t, qtype, q, a, hyp, abstention):
    if abstention:
        return t["abstention"].format(q, a, hyp)
    key = {"single-session-user": "fact", "single-session-assistant": "fact", "multi-session": "fact",
           "temporal-reasoning": "temporal", "knowledge-update": "update", "single-session-preference": "preference"}[qtype]
    return t[key].format(q, a, hyp)


def api_key():
    """The key from ~/.contextless/openai.key (written by the user, mode 600),
    else OPENAI_API_KEY. Never printed."""
    path = os.path.expanduser("~/.contextless/openai.key")
    if os.path.exists(path):
        k = open(path).read().strip()
        if k:
            return k
    return os.environ.get("OPENAI_API_KEY", "")


def call(p):
    body = json.dumps({"model": MODEL, "messages": [{"role": "user", "content": p}], "n": 1, "temperature": 0, "max_tokens": 10}).encode()
    for attempt in range(8):
        req = urllib.request.Request("https://api.openai.com/v1/chat/completions", data=body,
                                     headers={"Authorization": "Bearer " + api_key(), "Content-Type": "application/json"})
        try:
            with urllib.request.urlopen(req, timeout=60) as r:
                d = json.load(r)
            return d["choices"][0]["message"]["content"].strip(), d.get("model", ""), d.get("usage", {})
        except urllib.error.HTTPError as e:
            if e.code in (401, 403):
                sys.exit(f"the judge API refused the key (HTTP {e.code}); nothing more was sent")
            if e.code in (429, 500, 502, 503) and attempt < 7:
                time.sleep(2 ** attempt)
                continue
            sys.exit(f"judge API error HTTP {e.code}")
        except urllib.error.URLError:
            time.sleep(2 ** attempt)
    sys.exit("judge API unreachable")


def main():
    data_path, up_path, hyp_path, out_path = sys.argv[1:5]
    t = templates(open(up_path).read())
    ref = {q["question_id"]: q for q in json.load(open(data_path))}
    done = set()
    if os.path.exists(out_path):
        done = {json.loads(l)["key"] for l in open(out_path) if l.strip()}
    rows = [json.loads(l) for l in open(hyp_path) if l.strip()]
    n = 0
    with open(out_path, "a") as out:
        for r in rows:
            if r["key"] in done:
                continue
            q = ref[r["question_id"]]
            reply, model, usage = call(prompt(t, q["question_type"], q["question"], q["answer"], r["hypothesis"], r["question_id"].endswith("_abs")))
            out.write(json.dumps({"key": r["key"], "question_id": r["question_id"], "label": "yes" in reply.lower(), "reply": reply,
                                  "model": model, "usage": usage}) + "\n")
            out.flush()
            n += 1
    print(f"judged {n} new rows, {len(done)} already done")


if __name__ == "__main__":
    main()
