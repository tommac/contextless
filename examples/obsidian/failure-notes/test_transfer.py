import sqlite3
import unittest

import transfer
import trial


class TransferRankingTests(unittest.TestCase):
    def setUp(self):
        self.db = sqlite3.connect(":memory:")
        self.addCleanup(self.db.close)
        self.db.execute("CREATE VIRTUAL TABLE docs USING fts5(body, tokenize='porter unicode61')")
        self.turns = []

    def index(self, rows):
        for session, content in rows:
            rowid = len(self.turns)
            self.turns.append((session, {"role": "A", "content": content}))
            self.db.execute("INSERT INTO docs(rowid,body) VALUES (?,?)", (rowid, "A " + content))

    def rank(self, question):
        lanes = transfer.rankings(self.db, self.turns, question)
        self.assertEqual(set(lanes), set(trial.LANES))
        for lane, ids in lanes.items():
            with self.subTest(lane=lane):
                self.assertEqual(sorted(ids), list(range(len(self.turns))))
        return lanes

    def test_lexical_matches_neighbors_values_and_session_order(self):
        self.index([(0, "Orchid?"), (0, "Noon arrived."), (0, "Door?"),
                    (1, "Orchids two"), (1, "Orchid?"), (1, "Glass"),
                    (2, "99 cloudy"), (2, "Running.")])
        lanes = self.rank("Orchid The RUN runs")
        # Porter finds the inflected terms. Equal hits 0 and 4 retain their source order.
        self.assertEqual(lanes["text"], [7, 0, 4, 3, 1, 2, 5, 6])
        # The session with the best individual hit loses on its three combined positions.
        self.assertEqual(lanes["thread"], [0, 1, 2, 4, 3, 5, 7, 6])
        # Turn 2 ends its session, so turn 3 cannot be its reply.
        self.assertEqual(lanes["reply"], [1, 5, 7, 0, 4, 3, 2, 6])
        # The numeric nonmatch at position 6 receives no boost.
        self.assertEqual(lanes["value"], [3, 7, 0, 4, 1, 2, 5, 6])
        self.assertEqual(lanes["recent"], list(reversed(range(8))))

    def test_empty_query_no_match_and_empty_corpus(self):
        self.assertTrue(all(not ids for ids in self.rank("orchids").values()))
        self.index([(0, "Could we meet?"), (0, "Two"), (1, "Three")])
        for query in ("", "The a !?", "unmatched"):
            with self.subTest(query=query):
                lanes = self.rank(query)
                self.assertEqual(lanes["text"], [0, 1, 2])
                self.assertEqual(lanes["value"], [0, 1, 2])
                self.assertEqual(lanes["reply"], [1, 0, 2])


class TransferLedgerTests(unittest.TestCase):
    def test_archived_ledger_reconciles_and_rejects_missing_or_reassigned_hits(self):
        ledger = transfer.study.load(transfer.LEDGER)
        published = transfer.study.load(transfer.study.HERE / "transfer-results.json")
        briefs = transfer.study.load(transfer.study.HERE / "briefs.json")
        transfer.check_ledger(ledger, published, briefs)
        self.assertEqual(len(ledger["complete"]), 119)
        self.assertEqual(len(ledger["slots"]), 96)
        qid = next(qid for qid, ids in ledger["complete"].items() if ids)
        winners = ledger["complete"][qid]
        ledger["complete"][qid] = winners[1:]
        with self.assertRaisesRegex(ValueError, "published rates"):
            transfer.check_ledger(ledger, published, briefs)
        ledger["complete"][qid] = winners + [winners[-1]]
        with self.assertRaisesRegex(ValueError, "invalid successful design"):
            transfer.check_ledger(ledger, published, briefs)
        del ledger["complete"][qid]
        with self.assertRaisesRegex(ValueError, "question IDs"):
            transfer.check_ledger(ledger, published, briefs)


if __name__ == "__main__":
    unittest.main()
