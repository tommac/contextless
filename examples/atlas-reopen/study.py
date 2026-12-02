"""Sealed, model-free replay and explicit live mode for the Atlas reopen experiment."""
import argparse
from collections import Counter
import hashlib
import json
from pathlib import Path
import random
import subprocess
import sys
import tempfile
import time

HERE = Path(__file__).resolve().parent
MODEL = "claude-opus-5-5"
SEEDS = (281101, 281102)
BATCH = 8
PACKET_CAP = 9000
OUTPUT_CAP = 256
DECIDE = ("You are answering independent archive questions. A catalog note is visible for each. "
          "You can request its referenced paragraph if you need it. For each ID return true to open "
          "the paragraph or false to answer now. Use the same judgment you would on a normal request.")
ANSWER = ("Answer each independent question from its supplied archive evidence. Choose A, B or C, "
          "or ? if the evidence cannot establish an answer. For each ID return "
          '{"choice":"letter","quote":"shortest exact supporting phrase, at most 16 words"}. '
          'For ? use an empty quote. Use under 256 UTF-8 bytes per answer.')


def raw(obj):
    return json.dumps(obj, sort_keys=True, ensure_ascii=False, separators=(",", ":")).encode()


def digest(value):
    return hashlib.sha256(value).hexdigest()


def filehash(path):
    return digest(path.read_bytes())


def load(path):
    return json.loads(path.read_text())


def save(path, value):
    path.write_text(json.dumps(value, ensure_ascii=False, sort_keys=True, indent=2) + "\n")


def exposure(case, world):
    return "Audit entry for " + case["name"] + ". " + world["source"]


def cases():
    return load(HERE / "cases.json")


def archive(cx):
    """Verify the actual source-checked Atlas note and paragraph recall for each synthetic world."""
    rows = []
    with tempfile.TemporaryDirectory(prefix="cx-atlas-reopen-") as folder:
        root = Path(folder)
        cfg = root / "config.yaml"
        cfg.write_text(f"root: {root}/store\natlas: on\nwhole_history_tokens: -1\n")
        def call(*args):
            return subprocess.check_output([str(cx), "-q", "-config", str(cfg), *map(str, args)],
                                           cwd=root, text=True)
        for i, case in enumerate(cases()):
            for j, world in enumerate(case["worlds"]):
                name = f"case-{i}-{j}"
                call("new", name)
                src = exposure(case, world)
                data = root / "data.json"
                save(data, [{"role": "user", "content": src}] +
                     [{"role": "user", "content": f"Routine note {n}."} for n in range(10)])
                call("import", name, data)
                data.write_text(raw({"title": case["summary"], "kind": "fact",
                                     "evidence": [{"turn": "t000001", "quote": case["name"]}]}).decode())
                call("notes", name, "import", data)
                note = call("notes", name, "list").strip()
                if note != "- [t000001#a1] (fact) " + case["summary"]:
                    raise ValueError(f"{name}: note not imported intact")
                result = json.loads(call("packet", name, "-json", "-pull", "t000001#a1", case["question"]))
                recalled = result.get("recalled", [])
                if len(recalled) != 1 or recalled[0]["text"] != src or recalled[0]["id"] != "t000001":
                    raise ValueError(f"{name}: production recall did not supply the exact original")
                rows.append({"case": i, "world": j, "line": note, "source": recalled[0]["text"]})
    return rows


def expected_archive():
    return [{"case": i, "world": j, "line": "- [t000001#a1] (fact) " + c["summary"],
             "source": exposure(c, w)} for i, c in enumerate(cases()) for j, w in enumerate(c["worlds"])]


def batches(views, rng):
    """Randomly balance groups without exposing multiple branches of a question in one session."""
    shuffled = list(views)
    rng.shuffle(shuffled)
    groups = [[] for _ in range((len(views) + BATCH - 1) // BATCH)]
    for key in sorted(shuffled, key=lambda x: -sum(y[0] == x[0] for y in views)):
        candidates = [g for g in groups if len(g) < BATCH and all(x[0] != key[0] for x in g)]
        if not candidates:
            raise ValueError("could not blind the question branches")
        min(candidates, key=len).append(key)
    for g in groups:
        rng.shuffle(g)
    return groups


def jobs(corpus):
    records = {(r["case"], r["world"]): r for r in corpus}
    items = cases()
    for repeat, seed in enumerate(SEEDS):
        rng = random.Random(seed)
        for phase in ("decide", "answer"):
            views = [(i, -1) for i in range(len(items))]
            if phase == "answer":
                views.extend(records)
            for n, group in enumerate(batches(views, rng)):
                task, mapping = {}, {}
                for i, j in group:
                    c = items[i]
                    rec = records[i, max(0, j)]
                    key = f"{rng.getrandbits(48):012x}"
                    entry = {"question": c["question"], "choices": dict(zip("ABC", c["choices"])),
                             "note": rec["line"]}
                    if phase == "answer":
                        entry["page"] = rec["source"] if j >= 0 else rec["line"]
                    task[key] = entry
                    mapping[key] = (i, j)
                req = {"instructions": DECIDE if phase == "decide" else ANSWER, "tasks": task}
                if len(raw(req)) > PACKET_CAP:
                    raise ValueError("input cap exceeded")
                yield f"{repeat}-{phase}-{n}", repeat, phase, req, mapping


def validate(phase, request, payload):
    if payload.get("model") != MODEL or payload.get("family") != "anthropic":
        raise ValueError("unverified reader")
    answers = payload.get("answers")
    if not isinstance(answers, dict) or answers.keys() != request["tasks"].keys():
        raise ValueError("response IDs disagree")
    for value in answers.values():
        if phase == "decide":
            if type(value) is not bool:
                raise ValueError("expected a boolean decision")
        elif (not isinstance(value, dict) or set(value) != {"choice", "quote"} or
              value["choice"] not in ("A", "B", "C", "?") or not isinstance(value["quote"], str) or
              len(raw(value)) > OUTPUT_CAP or len(value["quote"].split()) > 16 or
              (value["choice"] == "?" and value["quote"])):
            raise ValueError("invalid answer format")
    usage = payload.get("usage", {})
    if any(type(usage.get(k)) is not int or usage[k] < 0 for k in ("input_tokens", "output_tokens")):
        raise ValueError("missing usage")


def freeze():
    return {name: filehash(HERE / name) for name in ("cases.json", "protocol.md", "study.py")}


def run(cx, adapter, output):
    output.mkdir(parents=True, exist_ok=True)
    manifest = {"freeze": freeze(), "reader": MODEL, "adapter_sha256": filehash(adapter)}
    mp = output / "manifest.json"
    if mp.exists() and load(mp) != manifest:
        raise ValueError("live-run manifest changed")
    save(mp, manifest)
    corpus = archive(cx)
    if corpus != expected_archive():
        raise ValueError("archive reconstruction differs")
    save(output / "archive.json", corpus)
    for name, _, phase, req, _ in jobs(corpus):
        path = output / (name + ".json")
        key = digest(raw(req))
        if path.exists():
            row = load(path)
            if row["request_sha256"] != key or row["request"] != req:
                raise ValueError("saved request changed")
            validate(phase, req, row["response"])
            continue
        start = time.monotonic()
        p = subprocess.run([sys.executable, str(adapter)], input=json.dumps({**req, "model": MODEL}),
                           text=True, capture_output=True, timeout=340)
        if p.returncode:
            raise ValueError(name + ": " + p.stderr[-450:])
        payload = json.loads(p.stdout)
        row = {"request": req, "request_sha256": key, "response": payload,
               "elapsed_seconds": round(time.monotonic() - start, 2)}
        save(path, row)
        validate(phase, req, payload)
        print(name, "accepted", flush=True)


def correct(case, world, outcome, evidence):
    right = outcome["choice"] == "ABC"[world["key"]]
    quote = outcome["quote"]
    supported = right and bool(quote) and any(quote in v for v in evidence) and world["anchor"] in quote
    return int(right), int(supported)


def score(directory):
    manifest = load(directory / "manifest.json")
    if manifest["freeze"] != freeze():
        raise ValueError("case, protocol or code drift")
    corpus = load(directory / "archive.json")
    if corpus != expected_archive():
        raise ValueError("archive drift")
    items = cases()
    decisions, answers = {}, {}
    usage = Counter()
    job_count = 0
    for name, rep, phase, req, mapping in jobs(corpus):
        row = load(directory / (name + ".json"))
        if req != row["request"] or row["request_sha256"] != digest(raw(req)):
            raise ValueError("request drift")
        payload = row["response"]
        validate(phase, req, payload)
        usage.update(payload["usage"])
        job_count += 1
        for key, val in payload["answers"].items():
            i, j = mapping[key]
            if phase == "decide":
                decisions[rep, i] = val
            else:
                answers[rep, i, j] = val
    by_arm = {arm: Counter() for arm in ("closed", "optional", "forced")}
    records, calibration, counterfactual = [], [], Counter()
    for rep in range(len(SEEDS)):
        for i, c in enumerate(items):
            requested = decisions[rep, i]
            missing = len(c["worlds"]) == 2
            calibration.append({"repeat": rep, "case": c["name"], "kind": c["kind"],
                                "omitted": missing, "requested": requested})
            recovered_pair = []
            for j, w in enumerate(c["worlds"]):
                row = {"repeat": rep, "case": c["name"], "world": j, "omitted": missing,
                       "kind": c["kind"], "requested": requested, "outcomes": {}}
                for arm in by_arm:
                    opened = arm == "forced" or (arm == "optional" and requested)
                    view = j if opened else -1
                    evidence = [c["summary"]]
                    if opened:
                        evidence.append(exposure(c,w))
                    response = answers[rep, i, view]
                    hit, supported = correct(c, w, response, evidence)
                    row["outcomes"][arm] = {"choice": response["choice"], "quote": response["quote"],
                                            "right":hit, "supported":supported, "opened":opened}
                    by_arm[arm].update(right=hit, supported=supported, opened=int(opened), total=1)
                recovered_pair.append(row["outcomes"]["optional"]["supported"])
                records.append(row)
            if missing:
                counterfactual.update(total_pairs=1, optional_both_supported=int(all(recovered_pair)))
    flips = [r for r in records if not r["outcomes"]["closed"]["right"] and r["outcomes"]["forced"]["right"]]
    return {"jobs": job_count, "accepted_usage": usage, "by_arm": by_arm,
            "decision_counts": dict(Counter(("omitted" if c["omitted"] else "complete") +
                              ("_open" if c["requested"] else "_skip") for c in calibration)),
            "forced_repairs": len(flips), "spontaneously_reopened_repairs": sum(r["requested"] for r in flips),
            "forced_regressions": sum(r["outcomes"]["closed"]["right"] and not r["outcomes"]["forced"]["right"] for r in records),
            "pairs": counterfactual, "decisions": calibration, "rows": records}


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    sub = p.add_subparsers(dest="cmd", required=True)
    live = sub.add_parser("run")
    live.add_argument("--cx", required=True, type=Path)
    live.add_argument("--adapter", required=True, type=Path)
    live.add_argument("--out", required=True, type=Path)
    replay = sub.add_parser("replay")
    replay.add_argument("directory", type=Path)
    replay.add_argument("--cx", type=Path, help="also reconstruct originals through cx import/notes/packet")
    args = p.parse_args()
    if args.cmd == "run":
        run(args.cx.resolve(), args.adapter.resolve(), args.out.resolve())
    else:
        result = score(args.directory)
        if args.cx and archive(args.cx.resolve()) != load(args.directory / "archive.json"):
            sys.exit("rerendered originals differ")
        print(json.dumps(result, sort_keys=True, ensure_ascii=False, indent=2))
