import copy
import tempfile
import unittest
from collections import Counter, defaultdict
from pathlib import Path

import study
import trial


class DesignStudyTests(unittest.TestCase):
    def test_blinding_and_budget(self):
        packets, mapping = study.packets()
        groups = defaultdict(dict)
        cases = Counter()
        for job, packet in packets.items():
            for opaque, name, rep, arm in mapping[job]:
                body = packet["tasks"][opaque]
                note = body["notes"]
                self.assertEqual(len(note.encode()), 512)
                self.assertEqual(bool(note.strip()), arm != "no_notes")
                self.assertNotIn(arm, repr(body))
                self.assertNotIn(name, opaque)
                groups[name, rep][arm] = body
                cases[arm] += 1
        self.assertEqual(cases, {a: 24 for a in trial.ARMS})
        self.assertEqual(len(groups), 24)
        self.assertEqual(len(packets), 24)
        for arms in groups.values():
            self.assertEqual(set(arms), set(trial.ARMS))
            self.assertEqual(len({row["brief"] for row in arms.values()}), 1)
            pair = [set(arms[a]["notes"].strip().splitlines()) for a in trial.ARMS[:2]]
            self.assertEqual(len(pair[0] & pair[1]), 1)

    def test_fixtures_are_reproducible_and_secret_seed_matters(self):
        for brief in study.load(study.HERE / "briefs.json"):
            cases = list(trial.cases("one", brief))
            self.assertEqual(len(cases), 96)
            self.assertEqual(cases, list(trial.cases("one", brief)))
            self.assertNotEqual(cases, list(trial.cases("two", brief)))
            for _, rankings, gold, decoy, trap in cases:
                self.assertNotIn(decoy, gold)
                self.assertEqual(len(gold), 2)
                self.assertTrue(all(set(ids) == set(range(24)) for ids in rankings.values()))
                specialist = rankings[brief[1]][0]
                self.assertTrue(specialist == decoy if trap else specialist in gold)

    def test_executable_plans_and_resource_limit(self):
        rankings = {l: list(range(24)) for l in trial.LANES}
        rankings["value"] = list(reversed(rankings["value"]))
        rule = {"reserve": ["value", "value"], "weights": trial.TEXT["weights"]}
        self.assertEqual(trial.select(rule, rankings, 3), {22, 23, 0})
        self.assertTrue(trial.validate(trial.constant(rule)))
        cases = [("broad", rankings, {0, 22}, 23, True),
                 ("specific", rankings, {0, 4}, 23, True)]
        self.assertEqual(trial.score_policy(trial.constant(rule), cases, 3),
                         {"valid": True, "complete": 1, "repeat_error": 1, "traps": 2})
        for bad in (None, {}, trial.constant(dict(rule, reserve=["bad"])),
                    trial.constant(dict(rule, weights={"text": 3})), trial.constant(dict(rule, reserve=3))):
            self.assertEqual(trial.score_policy(bad, cases, 3),
                             {"valid": False, "complete": 0, "repeat_error": 2, "traps": 2})

    def test_freeze_refuses_changed_input(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            study.prepare(root)
            freeze = study.load(root / "freeze.json")
            seed = (root / "seed").read_text()
            packets, _ = study.packets()
            study.check(freeze, packets, seed)
            with self.assertRaises(ValueError):
                study.prepare(root)
            with self.assertRaises(ValueError):
                study.check(freeze, packets, seed + "other")
            bad = copy.deepcopy(packets)
            bad[next(iter(bad))]["instructions"] = "changed"
            with self.assertRaises(ValueError):
                study.check(freeze, bad, seed)

    def test_transfer_is_bound_to_published_designs_and_question_set(self):
        public = study.load(study.HERE / "transfer-results.json")
        self.assertEqual(public["design_run_sha256"], study.digest((study.HERE / "run.json").read_bytes()))
        self.assertEqual(public["protocol_sha256"], study.digest((study.HERE / "transfer-protocol.md").read_bytes()))
        groups = [d["ids"] for d in public["by_dialogue"].values()]
        self.assertEqual(sorted(map(len, groups)), [11] + [12] * 9)
        self.assertEqual(len({q for group in groups for q in group}), public["questions"])


if __name__ == "__main__":
    unittest.main()
