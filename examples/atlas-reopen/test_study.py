from pathlib import Path
from tempfile import TemporaryDirectory
import unittest

import study


class AtlasReopenTests(unittest.TestCase):
    def test_worlds_require_different_answers_at_the_same_visible_prompt(self):
        items = study.cases()
        self.assertEqual(len(items), 16)
        for kind in ("exact", "cause"):
            same = [c for c in items if c["kind"] == kind]
            self.assertEqual(sorted(len(c["worlds"]) for c in same), [1] * 4 + [2] * 4)
        for c in items:
            self.assertEqual(len({w["key"] for w in c["worlds"]}), len(c["worlds"]))
            for w in c["worlds"]:
                self.assertIn(w["anchor"], w["source"])
                if len(c["worlds"]) == 1:
                    self.assertIn(w["anchor"], c["summary"])

    def test_blinding_caps_and_counterfactual_separation(self):
        material = study.expected_archive()
        schedules = list(study.jobs(material))
        self.assertEqual(len(schedules), 14)
        for _, _, phase, request, ids in schedules:
            self.assertEqual(len({x[0] for x in ids.values()}), len(ids))
            self.assertTrue(len(ids) <= study.BATCH)
            self.assertLessEqual(len(study.raw(request)), study.PACKET_CAP)
            for key, (i,j) in ids.items():
                task = request["tasks"][key]
                self.assertEqual(set(task), {"question","choices","note"} |
                                 ({"page"} if phase == "answer" else set()))
                if phase == "answer":
                    c = study.cases()[i]
                    if j == -1:
                        self.assertEqual(task["page"], task["note"])
                    else:
                        self.assertEqual(task["page"], study.exposure(c,c["worlds"][j]))
                else:
                    self.assertEqual(j,-1)

    def test_checked_quote_requires_exposed_text_and_anchor(self):
        c = study.cases()[1]
        w = c["worlds"][0]
        src = study.exposure(c,w)
        def score(quote, visible):
            return study.correct(c,w,{"choice":"ABC"[w["key"]],"quote":quote},visible)
        self.assertEqual(score(w["anchor"],[src]), (1,1))
        self.assertEqual(score(w["anchor"],[c["summary"]]), (1,0))
        self.assertEqual(score("The deposit estimate",[src]), (1,0))

    def test_reader_validation_rejects_identity_or_format_drift(self):
        request = {"tasks":{"x":{}}}
        payload = {"model":study.MODEL,"family":"anthropic","answers":{"x": False},
                   "usage":{"input_tokens":5,"output_tokens":1}}
        study.validate("decide", request, payload)
        for replacement in ({"model":"different"}, {"answers":{"x":0}},
                            {"answers":{"other":False}}, {"usage":{}}):
            with self.assertRaises(ValueError):
                study.validate("decide", request, {**payload,**replacement})
        with self.assertRaises(ValueError):
            study.validate("answer", request, {**payload,"answers":{"x":{"choice":"D","quote":""}}})

    def test_policy_branches_and_case_denominators(self):
        with TemporaryDirectory() as tmp:
            root = Path(tmp)
            material = study.expected_archive()
            study.save(root/"manifest.json",{"freeze":study.freeze()})
            study.save(root/"archive.json",material)
            rows = study.cases()
            for name, _, phase, req, ids in study.jobs(material):
                answers = {}
                for key, (i,j) in ids.items():
                    worlds = rows[i]["worlds"]
                    if phase == "decide":
                        answers[key] = len(worlds) == 2
                    elif j == -1 and len(worlds) == 2:
                        answers[key] = {"choice":"?", "quote":""}
                    else:
                        w = worlds[max(j,0)]
                        answers[key] = {"choice":"ABC"[w["key"]], "quote":w["anchor"]}
                payload = {"model":study.MODEL,"family":"anthropic","answers":answers,
                           "usage":{"input_tokens":10,"output_tokens":1}}
                study.save(root/(name+".json"),{"request":req,"request_sha256":study.digest(study.raw(req)),
                                               "response":payload})
            report = study.score(root)
            self.assertEqual(report["decision_counts"], {"omitted_open":16,"complete_skip":16})
            self.assertEqual(report["by_arm"]["closed"]["right"],16)
            self.assertEqual(report["by_arm"]["optional"]["supported"],48)
            self.assertEqual(report["by_arm"]["forced"]["supported"],48)
            self.assertEqual(report["forced_repairs"],32)
            self.assertEqual(report["spontaneously_reopened_repairs"],32)
            self.assertEqual(report["pairs"]["optional_both_supported"],16)
            study.save(root/"archive.json",[])
            with self.assertRaisesRegex(ValueError,"archive drift"):
                study.score(root)


if __name__ == "__main__":
    unittest.main()
