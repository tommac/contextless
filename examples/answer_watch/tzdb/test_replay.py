"""Small offline checks for the no-edge referral experiment."""
from datetime import datetime
from pathlib import Path
import json
import struct
import unittest

import replay


def fixed_tzif(offset):
    name = b"XYZ\0"
    header = b"TZif\0" + b"\0" * 15 + struct.pack(">6I", 0, 0, 0, 0, 1, len(name))
    return header + struct.pack(">iBB", offset, 0, 0) + name


class ReleaseCheck(unittest.TestCase):
    def test_old_names_whole_phrases_and_bm25_uses_old_comments(self):
        locs = {"Continent/Town": {"country":"Exampleland","aliases":["Continent/Town"],"comment":"Red desert"},
                "Continent/York": {"country":"Testland","aliases":["Continent/York"],"comment":"Grass valley"}}
        ranks = replay.rankings(locs, "The red desert switched offsets. Yorkshire made a separate decision.")
        self.assertEqual(ranks["old-names"], [])
        self.assertIn("Continent/Town", ranks["bm25"])
        self.assertEqual(replay.rankings(locs, "TESTLAND decided.")["old-names"], ["Continent/York"])
        zone = "Continent/Town"
        n = len(replay.referral(zone, locs[zone]))
        self.assertEqual(replay.pack([zone], locs, n - 1), ([], 0))
        self.assertEqual(replay.pack([zone], locs, n), ([zone], n))

    def test_schedule_and_identical_verifier(self):
        days = replay.schedule(datetime(2024, 12, 10))
        forward = [d for era, d in days if era == "future"]
        self.assertEqual((len(forward), forward[0], forward[-1]),
                         (18, datetime(2025, 1, 15, 12), datetime(2026, 6, 15, 12)))
        probe = [("future", forward[0]), ("historical", datetime(1900, 10, 15, 12))]
        old, new = fixed_tzif(0), fixed_tzif(3600)
        changed, first, skipped = replay.verified_times(old, new, probe)
        self.assertEqual((changed, skipped), ({"future":1, "historical":1},0))
        self.assertEqual(first["future"][2],"2025-01-15T11:00:00+00:00")
        self.assertFalse(any(replay.verified_times(old, old, probe)[0].values()))

    def test_confirmation_hybrid_order(self):
        directory = Path(__file__).resolve().parent / "confirmation"
        ranks = json.loads((directory / "observed/rankings.json").read_bytes())
        self.assertEqual(tuple(ranks), replay.LATER_RELEASES[1:])
        self.assertEqual(replay.digest((directory / "protocol.md").read_bytes()), replay.LATER_PROTOCOL_SHA)
        for release in ranks.values():
            methods = release["ordered"]
            expected = list(dict.fromkeys(methods["old-names"] + methods["bm25"]))
            self.assertEqual(methods["names-then-bm25"], expected)

    def test_recorded_counts_reconcile_with_sealed_referrals(self):
        for base in (Path(__file__).resolve().parent, Path(__file__).resolve().parent / "confirmation"):
            self.check_recorded_counts(base / "observed")

    def check_recorded_counts(self, directory):
        raw = (directory / "rankings.json").read_bytes()
        orders = json.loads(raw)
        results = json.loads((directory / "results.json").read_bytes())
        self.assertEqual(replay.digest(raw), results["rankings_sha256"])
        self.assertEqual(replay.digest((directory.parent / "protocol.md").read_bytes()), results["protocol_sha256"])
        for release, row in results["releases"].items():
            for method, r in row["methods"].items():
                chosen = orders[release]["packed"][method]
                eligible = len(set(chosen)-set(row["removed"]))
                changed = set(chosen) & row["gold"].keys()
                self.assertEqual(chosen,orders[release]["ordered"][method][:r["packed"]])
                self.assertLessEqual(r["packet_bytes"],replay.LIMIT)
                self.assertEqual(r["cost"]["tzif_opens"], 2*eligible)
                self.assertEqual(r["confirmed_unchanged"], eligible-len(changed))
                for era in ("future","historical"):
                    self.assertEqual(r["after_ceiling"]["appointments_found"][era],
                                     sum(row["gold"][zone]["changed"][era] for zone in changed))


if __name__ == "__main__":
    unittest.main()
