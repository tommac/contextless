"""Evaluate the unchanged three-arm designs on a separate public conversation workload."""
import argparse
from collections import Counter, defaultdict
from contextlib import closing
from pathlib import Path
import re
import sqlite3
from statistics import mean
import sys

import study
import trial

sys.path.insert(0, str(study.HERE.parents[2] / "docs/experiments/locomo"))
import adapter as locomo

PROTOCOL = "d6179d33fac5147a66813e5b043199f17d058ed523ede3d45124e2d2168aa28e"
STOP = set("the that this are and did for from was were does with what have had can has would could they their her him she his".split())
NUM = re.compile(r"\d|\b(?:one|two|three|four|five|six|seven|eight|nine|ten|hundred|thousand)\b", re.I)
SPECIFIC = re.compile(r"\d|\b(?:who|where|when|which|how (?:many|much|long|old))\b", re.I)
LEDGER = study.HERE / "transfer-outcomes.json"
INPUT_HASHES = ("dataset_sha256", "protocol_sha256", "design_run_sha256")


def rankings(db, turns, question):
    terms = sorted({w for w in re.findall(r"[^\W_]+", question.lower()) if len(w) >= 3 and w not in STOP})
    query = " OR ".join('"' + w + '"' for w in terms)
    if query:
        hits = [row[0] for row in db.execute("SELECT rowid FROM docs WHERE docs MATCH ? ORDER BY rank,rowid", (query,))]
    else:
        hits = []
    found = set(hits)
    text = hits + [i for i in range(len(turns)) if i not in found]
    ranks = {i: r for r, i in enumerate(text, 1)}
    by_session = defaultdict(list)
    for i in text:
        by_session[turns[i][0]].append(i)
    def session_key(s):
        return -sum(1 / (2 + ranks[i]) for i in by_session[s][:3]), s
    thread = [i for sess in sorted(by_session, key=session_key) for i in by_session[sess]]
    neighbors = [i + 1 for i in text if i + 1 < len(turns) and turns[i][0] == turns[i+1][0]
                 and "?" in turns[i][1]["content"]]
    near = set(neighbors)
    numeric = [i for i in hits if NUM.search(turns[i][1]["content"])]
    numbers = set(numeric)
    return {"text": text, "thread": thread, "reply": neighbors + [i for i in text if i not in near],
            "value": numeric + [i for i in text if i not in numbers], "recent": list(reversed(range(len(turns))))}


def evaluate(data, *, ledger=None):
    if study.digest((study.HERE / "transfer-protocol.md").read_bytes()) != PROTOCOL:
        raise ValueError("changed transfer protocol")
    bundle = study.load(study.HERE / "run.json")
    requests, mapping = study.packets()
    study.check(bundle["freeze"], requests, bundle["seed"])
    briefs = {b[0]: b for b in study.load(study.HERE / "briefs.json")}
    designs = []
    # Reuse the primary scorer's validity and output-ceiling decisions exactly.
    primary = study.evaluate(bundle)
    valid = {(r["brief"], r["repeat"], r["arm"]): r["valid"] for r in primary["rows"]}
    for job, entries in mapping.items():
        for opaque, name, rep, arm in entries:
            policy = bundle["sessions"][job]["response"]["answers"].get(opaque) if valid[name,rep,arm] else None
            designs.append((arm, f"{arm}/{name}/{rep}", briefs[name][2], policy))
    for name, _, cap, _ in briefs.values():
        designs.extend((a, f"{a}/{name}", cap, trial.constant(rule))
                       for a, rule in (("text", trial.TEXT), ("equal", trial.EQUAL)))
    selected = defaultdict(list)
    for qid, view, qa, evidence, status in locomo.cases(data):
        if qa["category"] in (1, 3) and status == "strict" and evidence and qa["question"].strip():
            selected[qid.split(":")[0]].append((qid, view, evidence))
    results, complete = {}, {}
    for dialogue, pool in sorted(selected.items()):
        sample = sorted(pool, key=lambda r: study.digest(("notes28-transfer/" + r[0]).encode()))[:12]
        sessions = sample[0][1]["haystack_sessions"]
        turns = [(s, m) for s, turns_in_session in enumerate(sessions) for m in turns_in_session]
        addresses = [(s, i) for s, ms in enumerate(sessions) for i in range(len(ms))]
        counts = defaultdict(list)
        with closing(sqlite3.connect(":memory:")) as db:
            db.execute("CREATE VIRTUAL TABLE docs USING fts5(body, tokenize='porter unicode61')")
            db.executemany("INSERT INTO docs(rowid,body) VALUES (?,?)",
                           [(i, m["role"] + " " + m["content"]) for i, (_, m) in enumerate(turns)])
            for qid, view, gold in sample:
                question = view["question"]
                ranks = rankings(db, turns, question)
                kind = "specific" if SPECIFIC.search(question) else "broad"
                winners = []
                for arm, design_id, cap, policy in designs:
                    chosen = trial.select(policy[kind], ranks, cap) if policy else set()
                    hit = gold <= {addresses[i] for i in chosen}
                    counts[arm].append(hit)
                    if hit:
                        winners.append(design_id)
                complete[qid] = sorted(winners)
        results[dialogue] = {"ids": [r[0] for r in sample],
                             "complete_pct": {k: 100*mean(v) for k,v in counts.items()}}
    if len(results) != 10:
        raise ValueError("incomplete dialogue panel")
    measured = {"dataset_sha256": locomo.DATA_SHA, "protocol_sha256": PROTOCOL,
            "design_run_sha256": study.digest((study.HERE / "run.json").read_bytes()),
            "questions": sum(len(r["ids"]) for r in results.values()), "by_dialogue": results,
            "complete_pct": {arm: mean(r["complete_pct"][arm] for r in results.values())
                             for arm in (*trial.ARMS, "text", "equal")}}
    if ledger is not None:
        ledger.update(inputs={k: measured[k] for k in INPUT_HASHES},
                      slots={key: cap for _, key, cap, _ in designs}, complete=complete)
    return measured


def check_ledger(ledger, published, briefs):
    """Validate every design ID and reconstruct every dialogue's five published fractions."""
    if ledger["inputs"] != {k: published[k] for k in INPUT_HASHES}:
        raise ValueError("ledger inputs differ")
    slots = {}
    designs_per_arm = Counter()
    for name, _, cap, _ in briefs:
        for arm in (*trial.ARMS, "text", "equal"):
            variants = ([f"{arm}/{name}/{r}" for r in range(trial.REPEATS)]
                        if arm in trial.ARMS else [f"{arm}/{name}"])
            slots.update(dict.fromkeys(variants, cap))
            designs_per_arm[arm] += len(variants)
    if ledger["slots"] != slots:
        raise ValueError("ledger design inventory differs")
    complete = ledger["complete"]
    questions = [qid for row in published["by_dialogue"].values() for qid in row["ids"]]
    if len(questions) != published["questions"] or len(complete) != len(questions) or set(complete) != set(questions):
        raise ValueError("ledger question IDs differ")
    for dialogue, row in published["by_dialogue"].items():
        counts = Counter()
        for qid in row["ids"]:
            winners = complete[qid]
            if winners != sorted(set(winners)) or any(key not in slots for key in winners):
                raise ValueError(f"{qid}: invalid successful design IDs")
            counts.update(key.split("/", 1)[0] for key in winners)
        rates = {arm: 100 * (counts[arm] / (len(row["ids"]) * n)) for arm, n in designs_per_arm.items()}
        if rates != row["complete_pct"]:
            raise ValueError(f"{dialogue}: ledger outcomes differ from published rates")


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("data", nargs="?", type=Path, help="pinned original LoCoMo-10 JSON")
    mode = p.add_mutually_exclusive_group()
    mode.add_argument("--save", type=Path, help="write a new result instead of verifying the saved result")
    mode.add_argument("--save-ledger", type=Path, help="write per-question outcomes after checking published rates")
    mode.add_argument("--ledger-only", action="store_true", help="verify the archived ledger's dialogue rates without the dataset")
    args = p.parse_args()
    if args.ledger_only and args.data:
        p.error("--ledger-only reads the saved outcomes without a dataset")
    if not args.ledger_only and not args.data:
        p.error("provide the dataset to replay, or use --ledger-only")
    published = study.load(study.HERE / "transfer-results.json")
    briefs = study.load(study.HERE / "briefs.json")
    if args.ledger_only:
        check_ledger(study.load(LEDGER), published, briefs)
        print("Verified per-question outcomes against every published dialogue rate.")
    else:
        ledger = {}
        measured = evaluate(args.data, ledger=ledger)
        if args.save:
            study.save(args.save, measured)
        elif measured != published:
            raise SystemExit("transfer replay differs")
        else:
            check_ledger(ledger, published, briefs)
            if args.save_ledger:
                study.save(args.save_ledger, ledger)
            elif ledger != study.load(LEDGER):
                raise SystemExit("per-question outcomes differ")
        print(measured["questions"], "questions", measured["complete_pct"])
