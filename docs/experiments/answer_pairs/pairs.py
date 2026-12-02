"""Count paired correctness changes and prepare a blinded audit with exact reader evidence."""
import argparse
from collections import Counter
import hashlib
import json
from pathlib import Path

VENDOR_SHA = "a025a651a7358e64f470d634eb13e113df6da937c9754c242fc14ea8bbbeb851"


def sha(value):
    return hashlib.sha256(value).hexdigest()


def compare(left, right):
    if left.keys() != right.keys():
        raise ValueError(f"unpaired verdict IDs; absent at left {sorted(right.keys()-left.keys())}, absent at right {sorted(left.keys()-right.keys())}")
    if not left or any(type(v) is not bool for side in (left,right) for v in side.values()):
        raise ValueError("expected nonempty paired boolean verdicts")
    paired = {"both_correct":[], "left_only":[], "right_only":[], "both_wrong":[]}
    for q in sorted(left):
        label = {(True,True):"both_correct", (True,False):"left_only",
                 (False,True):"right_only", (False,False):"both_wrong"}[left[q],right[q]]
        paired[label].append(q)
    return {"n":len(left), "left_correct":sum(left.values()), "right_correct":sum(right.values()),
            "counts":{k:len(v) for k,v in paired.items()}, "left_only":paired["left_only"], "right_only":paired["right_only"]}


def insert(table, key, value):
    if not isinstance(key,str) or not key or key in table:
        raise ValueError(f"empty or duplicate question ID: {key!r}")
    table[key] = value


def vendor(path):
    raw = path.read_bytes()
    if sha(raw) != VENDOR_SHA:
        raise ValueError("vendor file differs from the pinned audit-kit digest")
    splits = {"S":{},"M":{}}
    for row in map(json.loads,raw.splitlines()):
        if row["judge_model"] != "gpt-4o-2024-08-06" or row["judge_verdict"] != row["judge_score"]:
            raise ValueError("inconsistent vendor judge metadata")
        insert(splits[row["split"]],row["item_id"],row["judge_verdict"])
    report = compare(splits["S"],splits["M"])
    if report["n"] != 500:
        raise ValueError("expected all 500 paired vendor questions")
    return {"left":"S","right":"M","source_sha256":VENDOR_SHA,"reader_evidence":"unavailable",**report}


def load_judgments(path):
    records = {}
    for line in path.read_text().splitlines():
        row = json.loads(line)
        grade = row["autoeval_label"]
        if type(grade["label"]) is not bool or not isinstance(grade["model"],str) or not grade["model"] or not isinstance(row["hypothesis"],str):
            raise ValueError("invalid upstream judgment")
        insert(records,row["question_id"],row)
    return records


def emit(obj):
    return json.dumps(obj,sort_keys=True,ensure_ascii=False,indent=2)+"\n"


def auditable_cell(qid, judge_row, directory):
    # Stable benchmark IDs must never resolve outside the specified output directory.
    if Path(qid).name != qid or qid in (".",".."):
        raise ValueError("invalid question ID")
    path = directory / (qid+".json")
    if not path.is_file():
        raise ValueError(f"missing reader cell {qid}")
    cell = json.loads(path.read_text())
    if cell.get("question_id") != qid or cell.get("hypothesis") != judge_row["hypothesis"]:
        raise ValueError(f"reader answer differs from graded answer for {qid}")
    text = cell.get("reader_evidence")
    if text is None:
        if "reader_evidence_sha256" in cell:
            raise ValueError(f"incomplete evidence record for {qid}")
        return {"evidence_status":"unavailable","answer":cell["hypothesis"]}
    if not isinstance(text,str) or sha(text.encode()) != cell["reader_evidence_sha256"] or len(text.encode()) != cell["reader_bytes"]:
        raise ValueError(f"reader evidence was changed for {qid}")
    return {"evidence_status":"captured","passages":text,"answer":cell["hypothesis"]}


def native(left, right, args):
    records = [load_judgments(p) for p in (left,right)]
    models = {row["autoeval_label"]["model"] for arm in records for row in arm.values()}
    if len(models) != 1:
        raise ValueError("a paired reader comparison requires one judge model")
    summary = compare(*[{q:r["autoeval_label"]["label"] for q,r in side.items()} for side in records])
    if args.questions:
        questions = {}
        for item in json.loads(args.questions.read_text()):
            insert(questions, item["question_id"], item)
        unexpected = records[0].keys() - questions.keys()
        if unexpected:
            raise ValueError(f"judgments contain IDs absent from expected cohort: {sorted(unexpected)}")
        missing = sorted(questions.keys() - records[0].keys())
        summary["cohort_n"] = len(questions)
        summary["unjudged_in_both"] = missing
    if args.audit_out:
        if not args.left_cells or not args.right_cells or not args.questions:
            raise ValueError("audit needs both reader-cell directories and the original questions")
        if args.per_direction < 1:
            raise ValueError("per-direction must be positive")
        groups = [summary["left_only"],summary["right_only"]]
        group_n = min([args.per_direction]+[len(g) for g in groups if g])
        key, blind = {}, {}
        for group in groups:
            choose = sorted(group, key=lambda q: sha(("paired-review28/"+q).encode()))[:group_n]
            for q in choose:
                for i, directory in enumerate((args.left_cells,args.right_cells)):
                    case = auditable_cell(q,records[i][q],directory)
                    opaque = sha(f"paired-cell28/{i}/{q}".encode())[:16]
                    key[opaque] = {"id":q,"side":("left","right")[i],"verdict":records[i][q]["autoeval_label"]["label"]}
                    blind[opaque] = {"question":questions[q]["question"],"reference":questions[q]["answer"],**case}
        args.audit_out.mkdir(parents=True,exist_ok=False)
        (args.audit_out/"review.json").write_text(emit(blind))
        (args.audit_out/"private-key.json").write_text(emit(key))
        summary["review_evidence_status"] = dict(Counter(row["evidence_status"] for row in blind.values()))
    return {"judge":models.pop(),**summary}


def main():
    ap=argparse.ArgumentParser(description=__doc__)
    sub=ap.add_subparsers(dest="cmd",required=True)
    v=sub.add_parser("vendor")
    v.add_argument("verdicts",type=Path)
    n=sub.add_parser("native")
    n.add_argument("left",type=Path)
    n.add_argument("right",type=Path)
    for field in ("left-cells","right-cells","questions","audit-out"):
        n.add_argument("--"+field,type=Path)
    n.add_argument("--per-direction",type=int,default=3)
    args=ap.parse_args()
    print(emit(vendor(args.verdicts) if args.cmd=="vendor" else native(args.left,args.right,args)),end="")


if __name__ == "__main__":
    main()
