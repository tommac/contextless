"""Recount source availability and accepted request usage on the fresh archive panel."""
import argparse
from collections import Counter, defaultdict
import json
from pathlib import Path

from locomo import locked_views
from pilot import read

HERE = Path(__file__).resolve().parent / "fresh"


def describe(data, records):
    views = locked_views(data, fresh=True)
    cases = read(HERE / "cases.json")["cases"]
    outcomes = read(records / "report.json")["selected_correctness_by_case"]
    if set(cases) != set(views) or set(outcomes) != set(views):
        raise ValueError("diagnostics require the complete frozen panel")
    groups = defaultdict(Counter)
    strata = {name: dict.fromkeys(("both_correct", "short_only", "long_only", "both_wrong",
                                   "short_correct", "long_correct", "questions"), 0)
              for name in ("both_archives", "full_archive_only")}
    for qid, verdict in outcomes.items():
        qa, sessions, _ = views[qid]
        gold = qa["evidence"][0]
        short_contains = any(turn["dia_id"] == gold for session in sessions[len(sessions)//2:] for turn in session)
        group = {(False, False): "both_wrong", (True, True): "both_correct",
                 (True, False): "short_only", (False, True): "long_only"}[verdict["short"], verdict["long"]]
        stratum = strata["both_archives" if short_contains else "full_archive_only"]
        stratum[group] += 1
        stratum["questions"] += 1
        stratum["short_correct"] += verdict["short"]
        stratum["long_correct"] += verdict["long"]
        counts = groups[group]
        counts["questions"] += 1
        counts["annotated_in_short_archive"] += short_contains
        for arm in ("short", "long"):
            packet = cases[qid]["arms"][arm]
            found = gold in {span["id"] for span in packet["passages"]}
            if found != packet["annotated_in_packet"] or (arm == "short" and found and not short_contains):
                raise ValueError(f"inconsistent source records for {qid}/{arm}")
            counts[f"annotated_in_{arm}_packet"] += found
    usage = defaultdict(Counter)
    for name, batch in read(records / "batches.json").items():
        counts = usage[name.split("-", 1)[0]]
        counts["batches"] += 1
        counts["cells"] += len(batch["answers"])
        counts.update(batch["usage"])
    return {"source_counts_by_accuracy": dict(groups), "paired_accuracy_by_source_availability": strata,
            "accepted_provider_usage": dict(usage)}


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("data", type=Path)
    parser.add_argument("records", type=Path)
    args = parser.parse_args()
    print(json.dumps(describe(args.data, args.records), indent=2, sort_keys=True))
