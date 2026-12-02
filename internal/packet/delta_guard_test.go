package packet

import (
	"strings"
	"testing"

	"github.com/tommac/contextless/internal/vault"
)

func TestDeltaGuardCatchesZeroOverlapUnindexedSilentCorrection(t *testing.T) {
	// Turn 1 establishes pool_size=20 for "canary aurora cluster".
	// Turn 5 (unindexed, shares ZERO words with "canary aurora cluster"!) mutates pool_size=96.
	// Turn 6 asks a pure question "Is pool_size=999 safe?" (must NOT false-trigger!).
	// Turn 7 says "Do not use pool_size=500" (negated, must NOT false-trigger!).
	t1Body := "For the canary aurora cluster deployment, configure pool_size=20."
	t5Body := "After afternoon load testing, bump pool_size=96 immediately."
	t6Body := "Wait, what if pool_size=999?"
	t7Body := "Reminder: do not set pool_size=500 under any circumstance."

	turns := []vault.Turn{
		{ID: "t000001", Seq: 1, Role: vault.RoleUser, Body: t1Body, BodySHA: vault.SHA(t1Body)},
		{ID: "t000005", Seq: 5, Role: vault.RoleUser, Body: t5Body, BodySHA: vault.SHA(t5Body)},
		{ID: "t000006", Seq: 6, Role: vault.RoleUser, Body: t6Body, BodySHA: vault.SHA(t6Body)},
		{ID: "t000007", Seq: 7, Role: vault.RoleAssistant, Body: t7Body, BodySHA: vault.SHA(t7Body)},
	}
	notes := []vault.Note{{
		ID:     "no-canary",
		Title:  "Canary aurora cluster uses initial pool configuration",
		Kind:   "decision",
		Topics: []string{"canary"},
		Seq:    1,
		Last:   1,
		Evidence: []vault.NoteEvidence{{
			Turn: "t000001", BodySHA: turns[0].BodySHA, A: 1, B: 1, Start: 0, End: len(t1Body),
		}},
	}}

	items, _ := buildMap(notes, func(turn, sha string) bool { return true }, 10, "canary aurora cluster", 8000, 4000, func(usable []vault.Note) AtlasRevisions {
		revs := ReviewAtlas(usable, nil, nil, 10, func(id string) (vault.Turn, error) {
			for _, tr := range turns {
				if tr.ID == id {
					return tr, nil
				}
			}
			return vault.Turn{}, nil
		})
		revs.AttachDeltaGuard(usable, turns, 10)
		return revs
	})

	var sawFlaggedMapLine, sawReopenedT5 bool
	for _, it := range items {
		if it.Key == KeyMap && it.ID == "no-canary" {
			if strings.Contains(it.Text, "t000005") && !strings.Contains(it.Text, "t000006") && !strings.Contains(it.Text, "t000007") {
				sawFlaggedMapLine = true
			}
		}
		if it.Key == KeyAtlasSource && it.ID == "t000005" && strings.Contains(it.Text, "pool_size=96") {
			sawReopenedT5 = true
		}
	}
	if !sawFlaggedMapLine {
		t.Fatalf("expected map line to flag newer update candidate in t000005 (and ignore question t6 / negation t7), got %+v", items)
	}
	if !sawReopenedT5 {
		t.Fatalf("expected Delta-Guard to auto-reopen verbatim t000005 into KeyAtlasSource despite zero lexical overlap with query, got %+v", items)
	}
}

func TestUncoveredTurnMapItemsFillsCoverageGapsOnly(t *testing.T) {
	turns := []vault.Turn{
		{ID: "t000001", Seq: 1, Role: vault.RoleUser, Body: "Covered turn with an Atlas note."},
		{ID: "t000002", Seq: 2, Role: vault.RoleUser, Body: "Uncovered turn discussing envoy mTLS rotation schedule."},
		{ID: "t000003", Seq: 3, Role: vault.RoleUser, Body: "Recent window turn (already verbatim in recent)."},
	}
	usable := []vault.Note{{
		ID:       "no-1",
		Title:    "Covered turn",
		Seq:      1,
		Last:     1,
		Evidence: []vault.NoteEvidence{{Turn: "t000001", A: 1, B: 1}},
	}}
	items, spent := UncoveredTurnMapItems(usable, turns, nil, nil, "envoy mTLS", 3, 4, 1000)
	if len(items) != 1 || spent <= 0 {
		t.Fatalf("expected exactly 1 uncovered map item (t000002), got %d items: %+v", len(items), items)
	}
	if !strings.Contains(items[0].Text, "[t000002]") || !strings.Contains(items[0].Text, "unmapped turn") {
		t.Fatalf("unexpected uncovered map line: %q", items[0].Text)
	}
}
