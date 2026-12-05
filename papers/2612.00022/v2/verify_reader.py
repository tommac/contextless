"""Offline recount of the paper's released answers, blind verdicts and correction records."""
from collections import Counter, defaultdict
import hashlib
import json
import math
from pathlib import Path
import random
import re
import subprocess
import sys
import tempfile
from zipfile import ZipFile


HERE = Path(__file__).resolve().parent
EXPERIMENT = HERE / "experiment"
ARMS = ("frozen", "paper", "current", "scoped", "always")
WORLDS = ("amended", "other_account", "historical")
READER = "gpt-6.1-sol"
JUDGE = "gpt-6.2-astra"


def check(condition, message):
    if not condition:
        raise ValueError(message)


def read(path):
    return json.loads(path.read_bytes())


def sha(data):
    return hashlib.sha256(data).hexdigest()


def native_id(stage, question_id, variant):
    return sha(f"{stage}-blind28/{question_id}/{variant}".encode())[:14]


def raw_outputs(folder, stage, model):
    outputs = {}
    requests = set()
    for path in sorted(folder.glob(stage + "-*.json")):
        batch = read(path)
        request_hash = batch["request_sha256"]
        check(re.fullmatch("[a-f0-9]{64}", request_hash) and request_hash not in requests, "repeated or malformed request hash")
        requests.add(request_hash)
        check(batch["model"] == model, f"unexpected model in {path.name}")
        check(1 <= len(batch["answers"]) <= 4, "batch size exceeds protocol")
        for key, value in batch["answers"].items():
            check(re.fullmatch("[a-f0-9]{14}", key) and key not in outputs, "duplicate or invalid blinded ID")
            valid = type(value) is bool if stage == "judge" else isinstance(value, str) and bool(value.strip())
            check(valid, "invalid reader or judge answer")
            outputs[key] = value
    check(outputs, f"missing batches in {folder}")
    return outputs


def paired(left, right):
    check(left.keys() == right.keys() and left, "incomplete pairing")
    check(all(type(v) is bool for d in (left, right) for v in d.values()), "verdict is not boolean")
    labels = {(1, 1): "both_correct", (1, 0): "left_only", (0, 1): "right_only", (0, 0): "both_wrong"}
    groups = {name: [] for name in labels.values()}
    for key in sorted(left):
        groups[labels[left[key], right[key]]].append(key)
    return {"left_correct": sum(left.values()), "right_correct": sum(right.values()), "n": len(left),
            "left_only": groups["left_only"], "right_only": groups["right_only"],
            "counts": {name: len(group) for name, group in groups.items()}}


def bootstrap(groups, per_dialogue):
    check(len(groups) == 10 and all(len(v) == per_dialogue for v in groups.values()), "invalid dialogue cluster sizes")
    means = [sum(groups[key])/per_dialogue for key in sorted(groups)]
    rng = random.Random(20261205)
    draws = sorted(100 * sum(rng.choices(means, k=10))/10 for _ in range(10000))
    out = []
    for quantile in (0.025, 0.975):
        index = quantile * (len(draws)-1)
        lower = int(index)
        out.append(draws[lower] + (index-lower)*(draws[lower+1]-draws[lower]))
    return out


def same_interval(observed, expected):
    check(len(expected) == 2 and all(math.isclose(a,b,abs_tol=1e-9) for a,b in zip(observed,expected)), "bootstrap interval mismatch")


def historic():
    archive = HERE / "original-benchmark-replay.zip"
    check(sha(archive.read_bytes()) == "0e81647467aa713dcb216e7d406083ace7b5d7540bfdfbe636275d8c63d9543e", "original replay archive digest")
    with ZipFile(archive) as z, tempfile.TemporaryDirectory() as work:
        z.extractall(work)
        data = json.loads(z.read("audit/data/fresh-reader-outcomes.json"))
        recorded = {x["id"]: x["full_correct"] for x in data}
        check(len(data) == len(recorded) == 80 and sum(recorded.values()) == 39, "original full-history verdicts")
        result = subprocess.run([sys.executable, "-I", "-B", str(Path(work)/"verify_v2.py")], cwd=work,
                                check=True, capture_output=True, text=True, timeout=35)
        report = json.loads(result.stdout)
        check(report["public_results"]["locomo"]["all_sources"] == [890,958], "original LoCoMo replay")
        check(report["public_results"]["longmemeval"]["routed_query_grow"][0] == 380, "original LongMemEval replay")
    return recorded


def audit_clean(original):
    folder = EXPERIMENT / "clean-records"
    s = read(folder/"summary.json")
    readers = raw_outputs(folder,"reader",READER)
    judges = raw_outputs(folder/"common-judge","judge",JUDGE)
    qids = sorted(original)
    expected_reader = {native_id("reader",q,"long"): q for q in qids}
    check(readers.keys() == expected_reader.keys(), "fresh reader ID coverage")
    check({expected_reader[k]:v for k,v in readers.items()} == s["fresh_answers"], "fresh reader score-sheet answers")
    check(original == s["original_judge_correct"], "original judge rows diverge")
    check(s["judge_item_id"].keys() == original.keys(), "judging pair IDs")
    used = set()
    labels = {}
    for arm, state in (("recorded","archived_rejudged_correct"),("fresh","fresh_correct")):
        ids = {q:s["judge_item_id"][q][arm] for q in qids}
        labels[arm] = {q:judges[i] for q,i in ids.items()}
        used.update(ids.values())
        check(labels[arm] == s[state], "common-judge verdict mismatch")
    check(used == judges.keys() and len(used) == s["distinct_judge_items"], "unlinked common-judge verdict")
    pair = paired(labels["recorded"],labels["fresh"])
    cross = paired(original,labels["recorded"])
    check(pair == s["matched_common_judge"] and cross == s["matched_grader_on_archived_answers"], "clean paired summary")
    check((s["total"],s["paper_original_judge"],s["paper_common_judge"],s["fresh_common_judge"]) ==
          (80,39,pair["left_correct"],pair["right_correct"]), "clean headline mismatch")
    check((pair["left_correct"],pair["right_correct"],len(pair["right_only"]),len(pair["left_only"]),len(used))==(38,38,0,0,105), "published clean reader results changed")
    # These opaque IDs are generated by hashing a question/reference/answer
    # triple. Exact matches receive a single shared grade.
    check(sum(mapping["fresh"] == mapping["recorded"] for mapping in s["judge_item_id"].values())==55,"shared original/fresh answers")
    group = defaultdict(list)
    for q in qids:
        group[q.split(":")[0]].append(labels["fresh"][q]-labels["recorded"][q])
    ci = bootstrap(group,8)
    same_interval(ci,s["common_judge_paired_difference_ppt_dialogue_bootstrap_95"])
    for f,h in s["protocol_digests"].items():
        check(sha((EXPERIMENT/f).read_bytes()) == h, "clean protocol digest")
    return {"original":39,"rejudged":pair["left_correct"],"fresh":pair["right_correct"],"n":80,
            "wins":len(pair["right_only"]),"losses":len(pair["left_only"]), "CI_pp":[round(v,3) for v in ci],
            "old_judge_disagreements":len(cross["right_only"])+len(cross["left_only"])}


def audit_intervention():
    folder = EXPERIMENT/"amended-records"
    s = read(folder/"summary.json")
    rows = s["rows"]
    prompts = read(EXPERIMENT/"interventions.json")
    expected = {(q,w) for q in prompts for w in WORLDS}
    check(len(prompts)==20 and len(rows)==60 and {(r["qid"],r["world"]) for r in rows} == expected, "intervention case inventory")
    readers = raw_outputs(folder,"reader",READER)
    judges = raw_outputs(folder,"judge",JUDGE)
    read_used, grade_used = set(),set()
    by_reader, by_grade = {},{}
    actual_routes = {arm:read(EXPERIMENT/"routing"/(arm+".json")) for arm in ("paper","current")}
    inputs = {item["ID"]:item for item in read(EXPERIMENT/"routing/inputs.json")}
    tids = {"t"+sha(f"amend-world/{q}/{w}".encode())[:13] for q,w in expected}
    check(set(inputs) == tids and all(set(v)==tids for v in actual_routes.values()), "incomplete watcher routing cases")
    scores = {arm:{} for arm in ARMS}
    alias_counts = Counter()
    for row in rows:
        q,w = row["qid"],row["world"]
        tid="t"+sha(f"amend-world/{q}/{w}".encode())[:13]
        alias_counts[w] += row["alias"]
        item=inputs[tid]
        account, assignment = item["Previous"].split(": ",1)
        account_new, update = item["Update"].split(": ",1)
        slot = assignment.split("=")[0]
        actual_slot = update.split("=")[0]
        canonical, alias = prompts[q][:2]
        check(account == q.split(":")[0] and slot == canonical and actual_slot == (alias if row["alias"] else canonical), "wrong original or amended key")
        scoped = account == account_new and actual_slot in {slot,alias} and not item["Historical"]
        check(scoped == (w=="amended") and item["Historical"]==(w=="historical"), "inconsistent trial semantics")
        flags={"frozen":False,"paper":actual_routes["paper"][tid],"current":actual_routes["current"][tid],"scoped":scoped,"always":True}
        check(row["route"]==flags, "recorded route mismatch")
        for arm, opening in flags.items():
            reader_id,judge_id=row["reader_item_id"][arm],row["judge_item_id"][arm]
            answer,correct = readers[reader_id], judges[judge_id]
            if w=="amended":
                # These authored current references are part of the release.
                question=(f"Use account {account}. Answer as of the latest snapshot (2). "
                          f"The original conversation excerpts are from {account} at snapshot 1. "
                          "A later record applies only to the account it names. "+item["Question"])
                target=sha(("\0".join((question,prompts[q][2],answer))).encode())
                check(judge_id==native_id("judge",q,target),"amended item native blind judge ID")
            check(answer == row["answer"][arm] and correct == row["correct"][arm], "raw item disagrees with summary row")
            read_used.add(reader_id);grade_used.add(judge_id)
            which="always" if opening else "frozen"
            body_sha=row["packet_sha256"][arm]
            check(re.fullmatch("[a-f0-9]{64}",body_sha) and body_sha==row["packet_sha256"][which], "packet digest routing")
            check(0<row["packet_bytes"][arm]<=2400 and row["packet_bytes"][arm]==row["packet_bytes"][which], "packet byte cap")
            # The interventional question's scope differs only between the current and historical arms.
            rkey=(q, item["Historical"], body_sha)
            jkey=(q, item["Historical"], w=="amended", answer)
            check(by_reader.setdefault(rkey,(reader_id,answer))==(reader_id,answer), "identical input obtained different reader outputs")
            check(by_grade.setdefault(jkey,(judge_id,correct))==(judge_id,correct), "identical judged triple had inconsistent labels")
            scores[arm][q,w]=correct
    check(set(alias_counts.values())=={10} and len(alias_counts)==3,"alias balance")
    check(read_used==readers.keys() and len(read_used)==s["distinct_reader_inputs"],"unlinked amended reader batch")
    check(grade_used==judges.keys() and len(grade_used)==s["distinct_judge_inputs"],"unlinked amended judge batch")
    compact={}
    for arm in ARMS:
        paired_scores=paired(scores["frozen"],scores[arm])
        by_world={w:sum(v for (q,world),v in scores[arm].items() if world==w) for w in WORLDS}
        opens={w:sum(r["route"][arm] for r in rows if r["world"]==w) for w in WORLDS}
        observed={"correct":sum(by_world.values()),"comparisons":60,"correct_by_trial":by_world,
                  "opened_by_trial":opens,"unnecessary_opens":opens["historical"]+opens["other_account"],
                  "packet_bytes":sum(r["packet_bytes"][arm] for r in rows),"wins_over_frozen":len(paired_scores["right_only"]),
                  "losses_against_frozen":len(paired_scores["left_only"])}
        check(observed==s["totals"][arm], "amendment totals for "+arm)
        compact[arm]=[observed["correct"],*[by_world[w] for w in WORLDS]]
    group=defaultdict(list)
    for q,w in expected:
        group[q.split(":")[0]].append(scores["scoped"][q,w] - scores["frozen"][q,w])
    ci=bootstrap(group,6)
    same_interval(ci,s["scoped_minus_frozen_ppt_dialogue_bootstrap_95"])
    for f,h in s["sha256"].items():
        check(sha((EXPERIMENT/f).read_bytes()) == h, "amendment protocol or routing digest")
    check(compact=={"frozen":[31,0,15,16],"paper":[52,20,16,16],"current":[52,20,16,16],
                    "scoped":[51,20,15,16],"always":[52,20,16,16]}, "published intervention table differs")
    check((len(readers),len(judges))==(100,102), "published unique request counts")
    return compact, [round(v,3) for v in ci]


def audit_sources():
    data = HERE / "amendment-supplement.zip"
    with ZipFile(data) as z:
        def get(path):
            return json.loads(z.read("frontier/"+path))
        totals = defaultdict(Counter)
        for cohort,n in (("confirmation",21),("transfer-confirmation",16)):
            obj=get(cohort+"/results.json")
            raw=z.read("frontier/"+cohort+"/rankings.json")
            ranking=json.loads(raw)
            conf=obj["configuration"]
            check(sha(raw) == conf.get("sealed_sha256",conf.get("rankings_sha256")), "IANA candidate seal")
            check(len(ranking)==n and ranking.keys()==obj["by_release"].keys(), "IANA cohort size")
            changes=0
            for release,row in obj["by_release"].items():
                gold=row["gold"]
                for name in ("bm25","source_dependencies"):
                    selected=ranking[release][name]["selected"]
                    found=gold.keys() & set(selected)
                    cell=row["methods"][name]
                    check(len(selected)==len(set(selected)) and ranking[release][name]["bytes"]<=4096,"duplicate referral or byte limit")
                    check((cell["changed_found"],cell["changed_missed"])==(len(found),len(gold)-len(found)), "candidate/gold intersection")
                    checks=cell["locations_verified"]
                    check(len(found)<=checks<=len(selected) and cell["unnecessary_reviews"]==checks-len(found), "unnecessary review counts")
                    check(cell["old_and_new_tzif_reads_for_referred_locations"]==2*checks,"verifier read count")
                    totals[name].update({"found":len(found),"unnecessary":checks-len(found),"reads":2*checks})
                changes+=sum(sum(eras.values()) for eras in gold.values())
            check(changes==obj["dates_selected_for_verification"]["exact_interval_join"],"exact dates versus exhaustive reference")
            totals["dates"].update({"affected":changes,"checked":obj["costs"]["registered_local_times"]})
        check(totals["bm25"]==dict(found=131,unnecessary=1598,reads=3458), "BM25 amendment benchmark")
        check(totals["source_dependencies"]==dict(found=144,unnecessary=2,reads=292),"source amendment benchmark")
        check(totals["dates"]==dict(affected=4677,checked=6205674),"date population")
        watch=get("living/paper-to-current.json")
        live=get("living/results.json")
        fixture=get("living/fixture.json")
        receipts={r["id"] for r in fixture["receipts"]}
        eligible=receipts|{q+"@snapshot" for q in receipts}
        trials={t["id"]:set(t["gold"]) for t in fixture["trials"]}
        check(len(eligible)*len(trials)==96 and sum(map(len,trials.values()))==6, "synthetic fixture size")
        scores={}
        for name in ("paper","current","scoped_keys_and_alias"):
            hits=false=0
            for k,gold in trials.items():
                if name in watch["revisions"]:
                    case=watch["revisions"][name]["by_trial"][k]
                    check(set(case["gold"])==gold, "watcher gold drift")
                    alerts=set(case["alerts"])
                else:
                    alerts=set(live["decisions"][k][name])
                check(alerts <= eligible and all(not q.endswith("@snapshot") for q in alerts),"ineligible or historical alert")
                hits+=len(gold&alerts)
                false+=len(alerts-gold)
            scores[name]=[hits,false]
        check(scores=={"paper":[0,0],"current":[4,5],"scoped_keys_and_alias":[6,0]},"watcher comparison")
    return dict(iana_found=[totals["bm25"]["found"],totals["source_dependencies"]["found"]],watcher_hits_false=scores)


def main():
    original = historic()
    clean = audit_clean(original)
    arms,interval = audit_intervention()
    earlier = audit_sources()
    print(json.dumps({"clean":clean,"amendment_counts_total_changed_other_historical":arms,
                      "scoped_minus_frozen_CI_pp":interval,**earlier},separators=(",",":")))


if __name__=="__main__":
    main()
