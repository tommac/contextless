package packet

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/tommac/contextless/internal/vault"
)

func TestAtlasRevisionChainAndBudget(t *testing.T) {
	text := []string{"The hall opens at eleven.", "The hall opens at twelve.", "The hall opens at one.",
		"A second signed record says the hall opens at two."}
	var sources []string
	load := func(id string) (vault.Turn, error) {
		sources = append(sources, id)
		seq, ok := vault.TurnSeq(id)
		if !ok || seq < 1 || seq > len(text) {
			return vault.Turn{}, fmt.Errorf("missing turn %s", id)
		}
		body := text[seq-1]
		return vault.Turn{ID: id, BodySHA: vault.SHA(body), Body: body, Seq: seq}, nil
	}
	note := mapNote("no-hall", "Hall opens at eleven", "hours", 1, 1, 1)
	note.Evidence[0].BodySHA = vault.SHA(text[0])
	clone := note
	clone.ID = "no-hours"
	notes := []vault.Note{note, clone}
	ledger := []vault.Fact{
		{ID: "fa-one", Source: vault.TurnID(1), Quote: "opens at eleven"},
		{ID: "fa-two", Source: vault.TurnID(2), Quote: "opens at twelve", Supersedes: []string{"fa-one"}},
		{ID: "fa-three", Source: vault.TurnID(3), Quote: "opens at one", Supersedes: []string{"fa-two"}},
		{ID: "fa-four", Source: vault.TurnID(4), Quote: "opens at two", Supersedes: []string{"fa-two"}},
	}
	review := func(before int) AtlasRevisions { return ReviewAtlas(notes, ledger, nil, before, load) }
	atStart := review(2)
	if atStart.Line(note) != MapLine(note) || len(sources) != 0 {
		t.Fatalf("future link affected historical map: %+v", sources)
	}
	atSecond := review(3)
	items, _ := atSecond.Open(notes, 1000)
	if len(items) != 1 || items[0].Text != text[1] {
		t.Fatalf("historical branch or duplicate: %+v", items)
	}

	sources = nil
	current := review(5)
	if !slices.Equal(sources, []string{vault.TurnID(1)}) {
		t.Fatalf("review loaded successor bodies before the task matched: %v", sources)
	}
	items, cost := current.Open(notes, 1000)
	got := []string{}
	for _, it := range items {
		got = append(got, it.ID)
	}
	slices.Sort(got)
	if !slices.Equal(got, []string{vault.TurnID(3), vault.TurnID(4)}) {
		t.Fatalf("expected both latest sources, got %v", got)
	}
	items, spent := current.Open(notes, cost-1)
	if len(items) != 0 || spent != 0 || !strings.Contains(current.Line(note), "t000003, t000004") ||
		strings.Contains(current.Line(note), note.Title) {
		t.Fatalf("partial read or unsafe fallback: %+v, %q", items, current.Line(note))
	}
	ledger[3].Quote = "a nonexistent quote"
	unverified := review(5)
	items, _ = unverified.Open(notes, 1000)
	if len(items) != 0 || !strings.Contains(unverified.Line(note), "could not be verified") {
		t.Fatalf("unverified branch treated as complete: %+v, %q", items, unverified.Line(note))
	}
}
