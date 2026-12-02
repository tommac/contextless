"""Freeze blinded packets, collect subscription reader responses, or replay all designs offline."""
import argparse
from concurrent.futures import ThreadPoolExecutor
from datetime import datetime, timezone
import hashlib
import json
from pathlib import Path
import random
import secrets
import subprocess
import sys
import time

import trial

HERE = Path(__file__).resolve().parent
VAULT = HERE.parents[2] / "idea-vault"
ADAPTER = HERE.parent / "creativity-study5" / "subscription_adapter.py"
MODEL = "gpt-6.1-sol"
SOURCES = ("protocol.md", "cards.json", "briefs.json", "study.py", "trial.py")
RULE = """Design an executable evidence-selection policy for each brief. The same query needs two original source passages. Choose a small set using only five full rankings over the same candidates: text (literal relevance), thread (session routing), reply (near an exchange), value (number or unit near a query term), recent (recently recorded). A query is 'specific' when it gives a locator such as a named actor, identifier or field; otherwise 'broad'. You may condition on this distinction. For each of these two situations return a rule with reserve (zero, one, or two lane names; sequentially take that lane's highest remaining item) and weights (integers 0..6 for all five lanes, at least one positive). Remaining slots fill by descending sum of weight/(2 + one-based rank), tie by ascending numeric ID. Return each answer as {"specific":{"reserve":[...],"weights":{"text":...,"thread":...,"reply":...,"value":...,"recent":...}},"broad":{same fields},"prediction":"up to 80 words describing your mechanism and how it could lose to a simpler policy on new data"}. Optimize recovery of every needed passage while avoiding plausible decoys. Use only the brief and any notes supplied. No tools. Return only JSON."""


def load(path):
    return json.loads(path.read_text(encoding="utf-8"))


def save(path, value):
    path.write_text(json.dumps(value, indent=2, sort_keys=True, ensure_ascii=False, allow_nan=False) + "\n",
                    encoding="utf-8")


def digest(data):
    return hashlib.sha256(data).hexdigest()


def key(*parts):
    return digest("|".join(map(str, parts)).encode())


def source_hashes():
    return {f: digest((HERE / f).read_bytes()) for f in SOURCES}


def packets():
    briefs, cards = load(HERE / "briefs.json"), load(HERE / "cards.json")
    for triple in cards.values():
        for name, quote in triple:
            if quote not in (VAULT / name).read_text(encoding="utf-8"):
                raise ValueError(f"quoted card changed: {name}")
    requests, assignments = {}, {}
    for lane, triple in cards.items():
        for repeat in range(trial.REPEATS):
            for arm in trial.ARMS:
                quotes = [text for _, text in triple]
                second = 1 if arm == "two_successes" else 2
                selected = [quotes[0], quotes[second]]
                if repeat:
                    selected.reverse()
                note = "" if arm == "no_notes" else "\n".join(selected)
                width = 512
                if len(note.encode()) > width:
                    raise ValueError("notes exceed matched budget")
                note += " " * (width - len(note.encode()))
                job = key("session", lane, repeat, arm)[:12]
                tasks = {}
                assignments[job] = []
                group = [b for b in briefs if b[1] == lane]
                random.Random(key("order", lane, repeat)).shuffle(group)
                for name, _, cap, brief in group:
                    opaque = key("case", name, repeat, arm)[:12]
                    tasks[opaque] = {"brief": brief, "slots": cap, "notes": note}
                    assignments[job].append([opaque, name, repeat, arm])
                requests[job] = {"model": MODEL, "family": "openai", "instructions": RULE,
                                 "tasks": tasks, "max_output_tokens": 5000}
    return requests, assignments


def request_hash(req):
    return digest(json.dumps(req, sort_keys=True, ensure_ascii=False).encode())


def prepare(work):
    requests, _ = packets()
    work.mkdir(parents=True, exist_ok=True)
    if any(work.iterdir()):
        raise ValueError("freeze in an empty directory")
    seed = secrets.token_hex(16)
    (work / "seed").write_text(seed)
    order = sorted(requests)
    random.Random(891173).shuffle(order)
    save(work / "freeze.json", {"inputs": source_hashes(), "adapter_sha256": digest(ADAPTER.read_bytes()),
                                "workload_seed_sha256": digest(seed.encode()), "order": order,
                                "frozen_utc": datetime.now(timezone.utc).isoformat(),
                                "requests": {j: request_hash(req) for j, req in requests.items()}})


def check(freeze, requests, seed):
    if (freeze["inputs"] != source_hashes() or digest(seed.encode()) != freeze["workload_seed_sha256"]
            or freeze["requests"] != {j: request_hash(req) for j, req in requests.items()}
            or sorted(freeze["order"]) != sorted(requests)):
        raise ValueError("study inputs differ from commitment")


def collect(work):
    requests, _ = packets()
    freeze = load(work / "freeze.json")
    check(freeze, requests, (work / "seed").read_text())
    if freeze["adapter_sha256"] != digest(ADAPTER.read_bytes()):
        raise ValueError("adapter differs from generation-time pin")
    def invoke(job):
        result = work / (job + ".json")
        if result.exists():
            return
        start = time.monotonic()
        p = subprocess.run([sys.executable, str(ADAPTER)], input=json.dumps(requests[job]),
                           text=True, capture_output=True, timeout=330)
        seconds = round(time.monotonic() - start, 3)
        if p.returncode:
            print(job, "transport error:", p.stderr[-500:], flush=True)
            with (work / "errors.jsonl").open("a") as log:
                log.write(json.dumps({"job": job, "seconds": seconds, "error": p.stderr[-350:]}) + "\n")
            return
        response = json.loads(p.stdout)
        staged = result.with_suffix(".part")
        save(staged, {"request_sha256": request_hash(requests[job]), "elapsed_seconds": seconds,
                      "response": response})
        staged.replace(result)
        print(job, "recorded", seconds, flush=True)
    with ThreadPoolExecutor(max_workers=2) as pool:
        list(pool.map(invoke, freeze["order"]))


def evaluate(bundle):
    requests, mapping = packets()
    seed = bundle["seed"]
    check(bundle["freeze"], requests, seed)
    records = bundle["sessions"]
    if set(records) != set(requests):
        raise ValueError("incomplete generation")
    briefs = {b[0]: b for b in load(HERE / "briefs.json")}
    fixtures = {n: list(trial.cases(seed, b)) for n, b in briefs.items()}
    rows = []
    scores = {}
    for name, (_, lane, cap, _) in briefs.items():
        rules = {"text": trial.TEXT, "equal": trial.EQUAL,
                 "specialist": {"reserve": [], "weights": {l: int(l == lane) for l in trial.LANES}}}
        for arm, rule in rules.items():
            scores[name, arm] = trial.score_policy(trial.constant(rule), fixtures[name], cap)
    usage = {a: {"sessions": 0, "input_tokens": 0, "output_tokens": 0} for a in trial.ARMS}
    for job, record in records.items():
        req = requests[job]
        resp = record["response"]
        if (record["request_sha256"] != request_hash(req)
                or (resp["model"], resp["family"]) != (MODEL, "openai")):
            raise ValueError("wrong request or reader")
        tokens = resp["usage"]
        arm = mapping[job][0][-1]
        usage[arm]["sessions"] += 1
        for field in ("input_tokens", "output_tokens"):
            if type(tokens[field]) is not int or tokens[field] < 0:
                raise ValueError("missing provider usage")
            usage[arm][field] += tokens[field]
        for opaque, name, repeat, arm in mapping[job]:
            _, lane, cap, _ = briefs[name]
            proposal = resp["answers"].get(opaque) if tokens["output_tokens"] <= req["max_output_tokens"] else None
            scores[name, arm, repeat] = trial.score_policy(proposal, fixtures[name], cap)
    for name, (_, lane, _, _) in briefs.items():
        for arm in (*trial.ARMS, "text", "equal", "specialist"):
            for repeat in range(trial.REPEATS if arm in trial.ARMS else 1):
                s = scores[name, arm, repeat] if arm in trial.ARMS else scores[name, arm]
                passes = (s["valid"] and s["complete"] > scores[name, "text"]["complete"]
                          and s["repeat_error"] < scores[name, "specialist"]["repeat_error"])
                rows.append(dict(s, brief=name, lane=lane, arm=arm, repeat=repeat, passes=passes))
    return dict(trial.aggregate(rows), usage=usage, rows=rows)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=("prepare", "collect", "archive", "replay"))
    parser.add_argument("work", type=Path, nargs="?")
    args = parser.parse_args()
    if args.action != "replay" and args.work is None:
        parser.error("provide a run directory")
    if args.action == "prepare":
        prepare(args.work)
    elif args.action == "collect":
        collect(args.work)
    elif args.action == "archive":
        freeze = load(args.work / "freeze.json")
        bundle = {"seed": (args.work / "seed").read_text(), "freeze": freeze,
                  "sessions": {j: load(args.work / (j + ".json")) for j in freeze["order"]}}
        results = evaluate(bundle)
        save(args.work / "run.json", bundle)
        save(args.work / "results.json", results)
    else:
        results = evaluate(load(HERE / "run.json"))
        if results != load(HERE / "results.json"):
            raise ValueError("offline replay differs")
        print(json.dumps(results["by_arm"], indent=2))


if __name__ == "__main__":
    main()
