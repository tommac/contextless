"""Prepare and reopen source-addressed evidence for the paired LoCoMo history pilot."""
import argparse
from collections import defaultdict
from hashlib import sha256
import json
from pathlib import Path
import re
import subprocess
import tempfile

ROOT = Path(__file__).resolve().parents[3]
DATA_SHA = "79fa87e90f04081343b8c8debecb80a9a6842b76a7aa537dc9fdf651ea698ff4"
PRIOR = {"conv-50:175", "conv-42:222", "conv-48:152", "conv-49:173", "conv-43:209",
         "conv-26:107", "conv-26:106", "conv-26:139"}
ARMS = ("short", "long")


def digest(text):
    return sha256(text.encode()).hexdigest()


def load_data(path):
    raw = path.read_bytes()
    if sha256(raw).hexdigest() != DATA_SHA:
        raise ValueError("unexpected LoCoMo corpus")
    return json.loads(raw)


def source_views(corpus, fresh=False):
    result = {}
    for dialog in corpus:
        conv = dialog["conversation"]
        sessions = [conv[name] for name in sorted(
            (k for k in conv if re.fullmatch("session_[0-9]+", k)), key=lambda k: int(k[8:]))]
        dates = [conv[f"session_{i+1}_date_time"] for i in range(len(sessions))]
        entries = {t["dia_id"]: (date, t) for date, sess in zip(dates, sessions) for t in sess}
        candidates = []
        for i, qa in enumerate(dialog["qa"]):
            qid = f"{dialog['sample_id']}:{i}"
            evidence = qa.get("evidence", [])
            if (qid not in PRIOR and qa["category"] in (2, 4) and qa.get("question")
                    and qa.get("answer") and len(evidence) == 1 and evidence[0] in entries):
                candidates.append((qid, qa))
        reserved = sorted(candidates, key=lambda item: digest("pool28/" + item[0]))[:16]
        selected = reserved
        if fresh:
            excluded = {qid for qid, _ in reserved}
            remaining = [item for item in candidates if item[0] not in excluded]
            selected = sorted(remaining, key=lambda item: (digest("fresh-archive-pairs28/" + item[0]), item[0]))[:8]
            if len(selected) != 8:
                raise ValueError("fewer than eight fresh questions in a dialogue")
        for qid, qa in selected:
            result[qid] = (qa, sessions, entries)
    return result


def evidence(addresses, entries):
    parts = []
    for addr in addresses:
        date, turn = entries[addr["id"]]
        body = turn["text"].encode()
        start, end = addr["start"], addr["end"]
        if not 0 <= start < end <= len(body):
            raise ValueError("invalid saved byte range")
        parts.append(f"[{turn['dia_id']} {date} {turn['speaker']}] " + body[start:end].decode() + "\n")
    return "".join(parts)


def fresh_lock(views):
    panel = Path(__file__).with_name("fresh")
    counts = defaultdict(int)
    for qid in views:
        counts[qid.split(":")[0]] += 1
    if len(counts) != 10 or set(counts.values()) != {8}:
        raise ValueError("expected eight fresh questions per dialogue")
    return {"dataset_sha256": DATA_SHA, "ids": sorted(views),
            "protocol_sha256": sha256((panel / "protocol.md").read_bytes()).hexdigest()}


def locked_views(path, fresh):
    views = source_views(load_data(path), fresh)
    if fresh:
        panel = Path(__file__).with_name("fresh") / "panel.json"
        if fresh_lock(views) != json.loads(panel.read_text()):
            raise ValueError("fresh panel differs from the pre-retrieval commitment")
    return views


def prepare(path, out, confirmation=False, fresh=False):
    views = locked_views(path, fresh)
    inputs = []
    for qid, (qa, sessions, _) in views.items():
        for arm in ARMS:
            subset = sessions[len(sessions)//2:] if arm == "short" else sessions
            inputs.append({"question_id": qid+"/"+arm, "question": qa["question"],
                "haystack_sessions": [[{"Role": m["speaker"], "Content": m["text"]} for m in s] for s in subset]})
    # Override only the two frozen dataset guards, keeping the real ranker and store.
    with tempfile.TemporaryDirectory() as temp:
        temp = Path(temp)
        encoded = json.dumps(inputs, ensure_ascii=False, separators=(",", ":")).encode()
        data = temp / "data.json"
        data.write_bytes(encoded)
        driver = ROOT / "docs/experiments/longmem/main.go"
        original = driver.read_text()
        old = "d6f21ea9d60a0d56f34a05b609c79c88a451d2ae03597821ea3d5a9678c3a442"
        if original.count(old) != 1 or original.count("count != 500") != 1:
            raise ValueError("unexpected rank-driver guards")
        override = temp / "rank.go"
        override.write_text(original.replace(old, sha256(encoded).hexdigest()).replace("count != 500", f"count != {len(inputs)}"))
        overlay = temp / "overlay.json"
        overlay.write_text(json.dumps({"Replace": {str(driver): str(override)}}))
        binary = temp / "rank"
        subprocess.run(["go", "build", "-overlay", str(overlay), "-o", str(binary), "./docs/experiments/longmem"], cwd=ROOT, check=True)
        ranked = subprocess.check_output([str(binary), "-data", str(data)]).splitlines()
    by_case = defaultdict(dict)
    for row in map(json.loads, ranked):
        qid, arm = row["QID"].split("/")
        qa, sessions, entries = views[qid]
        subset = sessions[len(sessions)//2:] if arm == "short" else sessions
        addresses = []
        for hit in row["Contextless"] or []:
            turn = subset[hit["Session"]][hit["Message"]]
            address = {"id":turn["dia_id"], "start":hit["Start"], "end":hit["End"]}
            if len(evidence(addresses + [address], entries).encode()) <= 2400:
                addresses.append(address)
            if len(addresses) == 4:
                break
        text = evidence(addresses, entries)
        by_case[qid][arm] = {"passages":addresses, "reader_evidence_sha256":digest(text),
            "reader_bytes":len(text.encode()), "archive_sessions":len(subset),
            "archive_messages":sum(map(len,subset)), "annotated_in_packet":qa["evidence"][0] in {x["id"] for x in addresses}}
    groups = defaultdict(list)
    for qid, arms in by_case.items():
        flags = tuple(arms[a]["annotated_in_packet"] for a in ARMS)
        groups[{(True,True):"both", (False,False):"neither", (True,False):"short_only", (False,True):"long_only"}[flags]].append(qid)
    selected = {}
    protocol = Path(__file__).with_name("protocol.md")
    if fresh:
        selected = {qid: {"arms": by_case[qid]} for qid in views}
        protocol = protocol.parent / "fresh/protocol.md"
    else:
        for group, ids in sorted(groups.items()):
            for qid in sorted(ids, key=lambda q: digest("sample28/"+q))[:6]:
                selected[qid] = {"stratum":group,"arms":by_case[qid]}
    if confirmation:
        first = json.loads(Path(__file__).with_name("cases.json").read_text())
        if selected != first["cases"]:
            raise ValueError("the original panel changed")
        other = defaultdict(list)
        for qid in views.keys() - selected.keys():
            other[qid.split(":")[0]].append(qid)
        if len(other) != 10 or any(len(ids) < 4 for ids in other.values()):
            raise ValueError("not enough untouched questions per dialogue")
        selected = {}
        for ids in other.values():
            for qid in sorted(ids, key=lambda q: (digest("unstratified-pairs28/"+q), q))[:4]:
                selected[qid] = {"arms":by_case[qid]}
        protocol = protocol.parent / "confirmation/protocol.md"
    record = {"dataset_sha256":DATA_SHA, "protocol_sha256":sha256(protocol.read_bytes()).hexdigest(),
              "driver_sha256":digest(original),"available":{g:len(ids) for g,ids in groups.items()},"cases":selected}
    out.write_text(json.dumps(record, sort_keys=True, indent=2) + "\n")


def reopen(path, selection, fresh=False):
    views = locked_views(path, fresh)
    if fresh and (set(selection["cases"]) != set(views) or
                  selection["protocol_sha256"] != fresh_lock(views)["protocol_sha256"] or
                  selection["dataset_sha256"] != DATA_SHA):
        raise ValueError("case selection differs from the frozen fresh panel")
    cases = {}
    for qid, row in selection["cases"].items():
        qa, _, entries = views[qid]
        for arm, cell in row["arms"].items():
            text = evidence(cell["passages"], entries)
            if digest(text) != cell["reader_evidence_sha256"] or len(text.encode()) != cell["reader_bytes"]:
                raise ValueError(f"evidence mismatch {qid}/{arm}")
            cases[qid,arm] = {"question":qa["question"], "gold":str(qa["answer"]), "evidence":text}
    return cases


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("data", type=Path)
    parser.add_argument("out", type=Path)
    panel = parser.add_mutually_exclusive_group()
    panel.add_argument("--fresh", action="store_true", help="rank the separately locked 80 questions")
    panel.add_argument("--confirmation", action="store_true", help="freeze the separate outcome-blind sample")
    args = parser.parse_args()
    prepare(args.data, args.out, args.confirmation, args.fresh)
