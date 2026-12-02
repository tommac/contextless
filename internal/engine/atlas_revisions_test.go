package engine

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/tommac/contextless/internal/packet"
	"github.com/tommac/contextless/internal/vault"
)

func TestAtlasReopensIndexedCorrectionsOnlyForMatchingNotes(t *testing.T) {
	h := newHarness(t, 200_000, nil)
	e := h.e
	e.Cfg.NoRanked, e.Cfg.RecentTurns, e.Cfg.RecentEpoch = true, 1, 0
	e.Cfg.Review = "off"
	names := []string{"Maple", "Elm", "Linden", "Birch", "Cedar", "Pine", "Alder", "Spruce"}
	type record struct {
		name, oldTitle, oldQuote, newQuote, newParagraph string
		old, current                                     vault.Turn
		id                                               string
	}
	var records []record
	var notes []IdeaNote
	appendTurn := func(body string) vault.Turn {
		t.Helper()
		turn, err := e.V.AppendTurn(vault.RoleUser, "", "", "", body)
		if err != nil {
			t.Fatal(err)
		}
		return turn
	}
	var initial packet.IndexHandoff
	for i, name := range names {
		r := record{name: name, oldTitle: name + " needs 14 slates", oldQuote: name + " uses 14 slates",
			newQuote: fmt.Sprintf("Use %d Érable slates", 20+i)}
		r.old = appendTurn(r.oldQuote + " for the display.\n\n" + name + " signature code is preserved.")
		r.newParagraph = r.newQuote + ". " + atlasPara2
		records = append(records, r)
		notes = append(notes,
			IdeaNote{Title: r.oldTitle, Topics: []string{name}, Evidence: []NoteEvidence{{Turn: r.old.ID, Quote: r.oldQuote}}},
			IdeaNote{Title: name + " signature remains documented", Topics: []string{name + " signature"},
				Evidence: []NoteEvidence{{Turn: r.old.ID, Quote: name + " signature code is preserved"}}})
		if i%2 == 0 {
			initial.Facts = append(initial.Facts, packet.FactOp{Source: r.old.ID, Statement: r.oldTitle, Quote: r.oldQuote})
		} else {
			initial.Decisions = append(initial.Decisions, packet.DecisionOp{Source: r.old.ID, Statement: r.oldTitle, Quote: r.oldQuote})
		}
		initial.Cards = append(initial.Cards, packet.IndexCard{Turn: r.old.ID, Summary: name + " worksheet"})
	}
	var originals []vault.Turn
	for _, r := range records {
		originals = append(originals, r.old)
	}
	e.applyIndex(originals, initial, "initial")
	if result, err := e.ImportNotes(notes, nil); err != nil || result.New != 16 {
		t.Fatalf("import %+v: %v", result, err)
	}
	ids := map[string]string{}
	for _, f := range e.V.Facts() {
		ids[f.Source] = f.ID
	}
	for _, d := range e.V.Decisions() {
		ids[d.Source] = d.ID
	}
	check := func(sized packet.Sized, expected *record, title string) {
		t.Helper()
		n, titleShown := 0, false
		for _, it := range sized.Items {
			titleShown = titleShown || it.Key == packet.KeyMap && strings.Contains(it.Text, title)
			if it.Key != packet.KeyAtlasSource {
				continue
			}
			n++
			if expected == nil || it.Text != expected.newParagraph ||
				it.ID != expected.current.ID+"#a2" || it.SHA != vault.SHA(it.Text) {
				t.Errorf("unexpected reopened source %+v", it)
			}
		}
		if expected == nil && (n != 0 || !titleShown) {
			t.Fatalf("unchanged note: %d reopens, title shown %t", n, titleShown)
		}
		if expected != nil && (n != 1 || titleShown || !strings.Contains(sized.Brief, "(superseded note)")) {
			t.Fatalf("corrected note: %d reopens, old title shown %t", n, titleShown)
		}
	}
	dry := func(question string) packet.Sized {
		t.Helper()
		sized, err := e.DryPacket(question)
		if err != nil {
			t.Fatal(err)
		}
		return sized
	}
	for _, r := range records {
		check(dry(r.name), nil, r.oldTitle)
	}

	var updated packet.IndexHandoff
	for i := range records {
		r := &records[i]
		r.id = ids[r.old.ID]
		r.current = appendTurn(atlasPara1 + "\n\n" + r.newParagraph + "\n\n" + atlasPara3)
		if i%2 == 0 {
			updated.Facts = append(updated.Facts, packet.FactOp{Source: r.current.ID, Statement: r.newQuote,
				Quote: r.newQuote, Supersedes: []string{r.id}})
		} else {
			updated.Decisions = append(updated.Decisions, packet.DecisionOp{Source: r.current.ID, Statement: r.newQuote,
				Quote: r.newQuote, Supersedes: []string{r.id}})
		}
		updated.Cards = append(updated.Cards, packet.IndexCard{Turn: r.current.ID, Summary: "Signed worksheet"})
	}
	appendTurn("Unrelated filler at the archive tail.")
	h.reply = func(c call) any {
		updated.RunID, updated.Status = c.RunID, packet.StatusCompleted
		return updated
	}
	if n, err := e.IndexPending(context.Background()); err != nil || n != len(names) {
		t.Fatalf("indexed %d corrections: %v", n, err)
	}
	if err := e.Reindex(); err != nil {
		t.Fatal(err)
	}
	for i := range records {
		r := &records[i]
		sized := dry(r.name)
		check(sized, r, r.oldTitle)
		if !strings.Contains(sized.Brief, r.name+" signature remains documented") {
			t.Fatalf("another paragraph in the old turn became stale for %s", r.name)
		}
	}
	// An unrelated question still sees the map, without fetching amendments.
	for _, it := range dry("Astronomy").Items {
		if it.Key == packet.KeyAtlasSource {
			t.Fatalf("unnecessary reopen for an unrelated question: %s", it.ID)
		}
	}
	extras := func(target string) []packet.Item {
		_, got, _ := e.ExecuteRecallOps([]packet.RecallOp{{Op: "notes", Target: target}}, e.nextTurn(""), nil)
		return got
	}
	for i := range records {
		r := &records[i]
		items := extras(r.name + " signature")
		if len(items) != 1 || !strings.Contains(items[0].Text, r.name+" signature remains documented") {
			t.Fatalf("unnecessary reopen for an unaffected paragraph: %+v", items)
		}
	}
	items := extras(names[0])
	if len(items) != 2 || items[1].Text != records[0].newParagraph || strings.Contains(items[0].Text, records[0].oldTitle) {
		t.Fatalf("notes recall did not follow the revision: %+v", items)
	}
	// An as-of packet before the first amendment keeps the historical note.
	focus := vault.Turn{ID: records[0].current.ID, Seq: records[0].current.Seq, Body: names[0]}
	earlier, err := packet.Select(e.V, e.S, focus, packet.SelectOptions{NoRanked: true, MapTokens: 4000})
	if err != nil {
		t.Fatal(err)
	}
	check(packet.Sized{Items: earlier}, nil, records[0].oldTitle)
	for _, it := range earlier {
		if it.Key == packet.KeyDecision && strings.Contains(it.Text, "Érable") {
			t.Fatalf("historical packet contains a decision from after its cutoff: %s", it.Text)
		}
	}
	h.reply = func(c call) any {
		if c.Kind == packet.KindIndex {
			return packet.IndexHandoff{RunID: c.RunID, Status: packet.StatusCompleted}
		}
		if !strings.Contains(c.Brief, records[0].newParagraph) {
			t.Error("the first reader call did not receive the revised paragraph")
		}
		return done(c, records[0].newQuote)
	}
	reply, err := e.Ask(context.Background(), names[0])
	e.Wait()
	if err != nil || reply.Assistant.Body != records[0].newQuote || len(reply.Runs) != 1 {
		t.Fatalf("read after revision: %+v %v", reply, err)
	}
	t.Log("8/8 indexed corrections reopened, 0/8 unchanged controls reopened")
}
