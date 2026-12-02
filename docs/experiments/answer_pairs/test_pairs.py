import argparse
import hashlib
import json
from pathlib import Path
import tempfile
import unittest

import pairs
from pilot import packets, check_value
from locomo import evidence


class TestPairs(unittest.TestCase):
    def test_every_pair_counted_and_unpaired_or_ambiguous_input_rejected(self):
        left = dict(a=True, b=True, c=False, d=False)
        right = dict(a=True, b=False, c=True, d=False)
        result = pairs.compare(left, right)
        self.assertEqual((result["n"], result["counts"], result["left_only"], result["right_only"]),
                         (4, dict(both_correct=1, left_only=1, right_only=1, both_wrong=1), ["b"], ["c"]))
        for bad in (dict(a=True), dict(left, a="false")):
            with self.assertRaises(ValueError):
                pairs.compare(left, bad)

    def test_evidence_bytes_and_answer_checked_before_blinding(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            text = "café\n"
            cell = dict(question_id="q", hypothesis="a", reader_evidence=text,
                        reader_bytes=6, reader_evidence_sha256=hashlib.sha256(text.encode()).hexdigest())
            def put(record):
                (root / "q.json").write_text(json.dumps(record))
            put(cell)
            self.assertEqual(pairs.auditable_cell("q", cell, root)["passages"], text)
            with self.assertRaises(ValueError):
                pairs.auditable_cell("q", {"hypothesis":"other"}, root)
            for bad in (dict(cell, reader_bytes=5), dict(cell, reader_evidence="forged"),
                        {k:v for k,v in cell.items() if k != "reader_evidence"}):
                put(bad)
                with self.assertRaises(ValueError):
                    pairs.auditable_cell("q", cell, root)
            put(dict(question_id="q", hypothesis="a", reader_bytes=6))
            self.assertEqual(pairs.auditable_cell("q",cell,root)["evidence_status"], "unavailable")

    def test_native_blind_report_uses_checked_records(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            qs = [dict(question_id=q, question=f"Q{q}", answer=q) for q in ("1","2","3","4")]
            (root/"data").write_text(json.dumps(qs))
            for i, side in enumerate(("left","right")):
                directory=root/side
                directory.mkdir()
                judgments=[]
                for j,item in enumerate(qs):
                    q=item["question_id"]
                    record = dict(question_id=q,hypothesis="reply-"+q,autoeval_label={"model":"same-judge","label":bool((i+j)%2)})
                    judgments.append(json.dumps(record))
                    text = f"passage {q}"
                    cell=dict(question_id=q,hypothesis=record["hypothesis"],reader_evidence=text,
                              reader_evidence_sha256=pairs.sha(text.encode()), reader_bytes=len(text))
                    (directory/(q+".json")).write_text(json.dumps(cell))
                (root/(side+".jsonl")).write_text("\n".join(judgments))
            opts=argparse.Namespace(audit_out=root/"audit",left_cells=root/"left",right_cells=root/"right",
                                    questions=root/"data",per_direction=1)
            result=pairs.native(root/"left.jsonl",root/"right.jsonl",opts)
            key=json.loads((opts.audit_out/"private-key.json").read_text())
            blind=json.loads((opts.audit_out/"review.json").read_text())
            self.assertEqual(set(key),set(blind))
            self.assertEqual(result["review_evidence_status"],{"captured":4})
            self.assertEqual({k for row in blind.values() for k in row},{"answer","evidence_status","passages","question","reference"})
            self.assertEqual(len({v["id"] for v in key.values()}),2)
            with self.assertRaises(FileExistsError):
                pairs.native(root/"left.jsonl",root/"right.jsonl",opts)
            dup=(root/"left.jsonl").read_text()
            (root/"left.jsonl").write_text(dup+"\n"+dup)
            with self.assertRaises(ValueError):
                pairs.load_judgments(root/"left.jsonl")

    def test_checksum_and_ungraded_questions(self):
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder)
            bad = root / "data"
            bad.write_bytes(b"modified")
            with self.assertRaisesRegex(ValueError, "pinned"):
                pairs.vendor(bad)
            rows = [{"question_id":"i", "hypothesis":"a", "autoeval_label":{"model":"j","label":True}}]
            verdicts = root / "judged"
            verdicts.write_text(json.dumps(rows[0])+"\n")
            questions = root / "questions"
            questions.write_text(json.dumps([{"question_id":"i"},{"question_id":"missing"}]))
            opts = argparse.Namespace(audit_out=None, questions=questions)
            report = pairs.native(verdicts, verdicts, opts)
            self.assertEqual((report["n"],report["cohort_n"],report["unjudged_in_both"]),(1,2,["missing"]))

    def test_no_dialogue_repeated_in_one_request(self):
        keys = [(f"{d}:{i}", arm) for d in ("alpha","beta") for i in range(2) for arm in ("short","long")]
        groups=list(packets(keys,"reader"))
        self.assertEqual(sorted(x for group in groups for x in group),sorted(keys))
        self.assertTrue(all(len({q.split(":")[0] for q,_ in g})==len(g) for g in groups))

    def test_source_ranges_and_citations(self):
        entries = {"D1:1":("15 May",{"text":"café","dia_id":"D1:1","speaker":"Jane"})}
        self.assertEqual(evidence([{"id":"D1:1","start":3,"end":5}],entries),"[D1:1 15 May Jane] é\n")
        with self.assertRaises(ValueError):
            evidence([{"id":"D1:1","start":3,"end":6}],entries)
        with self.assertRaises(ValueError):
            check_value("audit",{"reference_supported":True,"answer_type":"supported","supporting_turns":["D1:2"],"reason":"Seen."},"[D1:1 15 May Jane] é\n")


class ConfirmationChecks(unittest.TestCase):
    def test_locked_panels_distinct_and_balanced(self):
        from collections import Counter
        here = Path(__file__).resolve().parent
        first = json.loads((here / "cases.json").read_text())
        follow = json.loads((here / "confirmation/cases.json").read_text())
        self.assertEqual(len(first["cases"]), 23)
        self.assertTrue(first["cases"].keys().isdisjoint(follow["cases"]))
        self.assertEqual(set(Counter(q.split(":")[0] for q in follow["cases"]).values()), {4})
        self.assertEqual(len(follow["cases"]),40)
        for panel,path in ((first,here),(follow,here/"confirmation")):
            self.assertEqual(panel["protocol_sha256"], pairs.sha((path/"protocol.md").read_bytes()))

    def test_cluster_resampling_keeps_all_four_cases_together(self):
        from inference import dialogue_intervals
        short = {f"{d}:{i}": d != 0 for d in range(10) for i in range(4)}
        long = {q:True for q in short}
        interval=dialogue_intervals(short,long)
        self.assertEqual(interval["net_long_minus_short_pp"],10)
        self.assertEqual(interval["net_ci95_pp"],[0,30])
        self.assertEqual(interval["net_ci95_pp"],interval["flip_ci95_percent"])
        with self.assertRaises(ValueError):
            dialogue_intervals({"a":False},{"a":True})


class FreshPanelChecks(unittest.TestCase):
    def test_fresh_commitment_precedes_outcome_selection(self):
        from locomo import DATA_SHA, PRIOR, fresh_lock, source_views
        from collections import Counter
        base = Path(__file__).resolve().parent
        lock = json.loads((base / "fresh/panel.json").read_text())
        questions = lock["ids"]
        self.assertEqual(lock, fresh_lock(questions))
        self.assertEqual(lock["dataset_sha256"], DATA_SHA)
        self.assertEqual(len(questions), len(set(questions)))
        self.assertEqual(Counter(q.split(":")[0] for q in questions).most_common()[0][1], 8)
        case_record = json.loads((base / "fresh/cases.json").read_text())
        self.assertEqual(set(questions), set(case_record["cases"]))
        self.assertEqual(case_record["protocol_sha256"], lock["protocol_sha256"])
        self.assertTrue(set(questions).isdisjoint(PRIOR))
        for old in (base / "cases.json", base / "confirmation/cases.json"):
            self.assertTrue(set(questions).isdisjoint(json.loads(old.read_text())["cases"]))
        corpus = [{"sample_id": "conv", "conversation": {
            "session_1": [{"dia_id": "D1:1"}], "session_1_date_time": "day"},
            "qa": [{"question": str(i), "answer": "A", "evidence": ["D1:1"], "category": 4}
                   for i in range(30)]}]
        old_pool = source_views(corpus)
        fresh = source_views(corpus, fresh=True)
        self.assertEqual(len(old_pool), 16)
        self.assertEqual(len(fresh), 8)
        self.assertTrue(set(fresh).isdisjoint(old_pool))
        for row in corpus[0]["qa"]:
            row.update(question="different words", answer="different answer")
        self.assertEqual(set(fresh), set(source_views(corpus, fresh=True)))

    def test_eight_case_clusters_keep_their_scale(self):
        from inference import dialogue_intervals
        short = {f"{d}:{i}": d != 0 for d in range(10) for i in range(8)}
        measured = dialogue_intervals(short, dict.fromkeys(short, True), per_dialogue=8)
        self.assertEqual(measured["net_long_minus_short_pp"], 10)
        self.assertEqual(measured["net_ci95_pp"], [0, 30])
        self.assertEqual(measured["flip_ci95_percent"], [0, 30])
