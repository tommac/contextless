"""Verify the archived public packets, reconstruct both arms, and print the paired results."""
import argparse
from collections import Counter
import hashlib
import json
from pathlib import Path
import subprocess
import sys

HERE = Path(__file__).resolve().parent


def check_files():
    expected = {}
    for line in (HERE / "evidence.sha256").read_text().splitlines():
        digest, path = line.split("  ", 1)
        if path in expected or Path(path).is_absolute() or ".." in Path(path).parts:
            raise ValueError("invalid manifest path")
        expected[path] = digest
    names = {str(p.relative_to(HERE)) for folder in (HERE, HERE / "quiet-edits")
             for p in (folder / "observed").glob("*.json")}
    if names != set(expected):
        raise ValueError("archived file set changed")
    for path, digest in expected.items():
        if hashlib.sha256((HERE / path).read_bytes()).hexdigest() != digest:
            raise ValueError("archive checksum changed: " + path)


def compact(report):
    return {k:v for k,v in report.items() if k not in ("rows", "decisions")}


def by_world(records, arm):
    tally = Counter()
    for record in records:
        x = record["outcomes"][arm]
        tally.update(total=1, right=x["right"], supported=x["supported"],
                     abstained=int(x["choice"]=="?"), opened=int(x["opened"]))
    return dict(tally)


def compare(primary,supplement):
    first = compact(primary)
    second = {}
    for world,name in enumerate(("confirmed","corrected")):
        rows = [r for r in supplement["rows"] if r["paired"] and r["world"] == world]
        second[name] = {arm:by_world(rows,arm) for arm in supplement["by_arm"]}
    second["accepted_usage_including_fillers"] = supplement["accepted_usage"]
    second["optional_supported_in_both_worlds"] = supplement["pairs"]
    second["filler_outcomes"] = {arm:by_world([r for r in supplement["rows"] if not r["paired"]],arm)
                                 for arm in supplement["by_arm"]}
    first["closed_abstentions"] = by_world(primary["rows"],"closed")["abstained"]
    return {"visible_omissions":first,"complete_looking_notes":second}


def replay(folder, script, cx):
    cmd = [sys.executable, str(script), "replay", str(folder / "observed")]
    if cx:
        cmd += ["--cx",str(cx.resolve())]
    return json.loads(subprocess.check_output(cmd))


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--cx", type=Path, help="also reimport and reopen all 48 source worlds offline")
    args=p.parse_args()
    check_files()
    result = compare(replay(HERE,HERE/"study.py",args.cx),
                     replay(HERE/"quiet-edits",HERE/"quiet-edits/replay.py",args.cx))
    if result != json.loads((HERE/"results.json").read_text()):
        sys.exit("recomputed scores differ from the archived results")
    print(json.dumps(result, indent=2))
