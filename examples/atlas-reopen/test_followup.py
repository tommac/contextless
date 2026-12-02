import json
from pathlib import Path
import unittest

import verify


class Followup(unittest.TestCase):
    def test_confirmed_and_corrected_worlds_share_an_identical_note(self):
        cases=json.loads((Path(__file__).parent/"quiet-edits/cases.json").read_text())
        pairs=[c for c in cases if len(c["worlds"])==2]
        self.assertEqual(len(pairs),8)
        for c in pairs:
            old,new=c["worlds"]
            self.assertIn(old["anchor"],c["summary"])
            self.assertNotIn(new["anchor"],c["summary"])
            self.assertNotEqual(old["key"],new["key"])
            self.assertIn(new["anchor"],new["source"])
        self.assertEqual(sorted(c["kind"] for c in pairs),["cause"]*4+["exact"]*4)

    def test_report_excludes_single_world_fillers_from_pair_endpoints(self):
        def row(omitted, world, value):
            return dict(paired=omitted,world=world,outcomes={arm:{"right":value,"supported":value,
                        "opened":arm=="forced","choice":"A" if value else "?"}
                        for arm in ("closed","optional","forced")})
        mock=dict(by_arm={"closed":{},"optional":{},"forced":{}},rows=[row(True,0,1),row(True,1,0),
                  row(False,0,1)],decisions=[],pairs={},accepted_usage={})
        result=verify.compare(mock,mock)["complete_looking_notes"]
        self.assertEqual(result["corrected"]["closed"]["right"],0)
        self.assertEqual(result["corrected"]["closed"]["abstained"],1)
        self.assertEqual(result["confirmed"]["closed"]["total"],1)
        self.assertEqual(result["filler_outcomes"]["closed"]["total"],1)
