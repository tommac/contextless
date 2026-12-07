package packet

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/tommac/contextless/internal/providers"
	"github.com/tommac/contextless/internal/vault"
)

// KeyAtlasSource identifies verbatim evidence automatically reopened by Atlas.
const KeyAtlasSource = "atlas_source"

type atlasLedgerEntry struct {
	id, source, quote, status string
	supersedes                []string
}

type atlasRevision struct {
	heads      []string
	refs       []string
	incomplete bool
}

// AtlasRevisions holds the replacement sources of notes affected at one turn
// cutoff. The note titles are kept for navigation but omitted from reader text.
type AtlasRevisions struct {
	notes  map[string]atlasRevision
	deltas map[string]DeltaCandidate
	source func(string) (Item, bool)
}

// HasUpdates reports whether any note has an explicit ledger supersession or a
// deterministic Delta-Guard unindexed update candidate.
func (r AtlasRevisions) HasUpdates() bool {
	return len(r.notes) > 0 || len(r.deltas) > 0
}

// AttachDeltaGuard augments explicit ledger revisions with deterministic
// zero-LLM detection of newer key=value mutations and revision cues.
func (r *AtlasRevisions) AttachDeltaGuard(usable []vault.Note, turns []vault.Turn, beforeSeq int) {
	if r == nil {
		return
	}
	r.deltas = DetectUnindexedNoteUpdates(usable, *r, turns, beforeSeq)
}

// ReviewAtlas follows explicit supersession edges in the fact and decision
// ledgers. Source turns stay immutable. A note depends on a ledger entry when
// its checked evidence overlaps the Markdown blocks holding that entry's quote.
func ReviewAtlas(notes []vault.Note, facts []vault.Fact, decisions []vault.Decision, before int, load func(string) (vault.Turn, error)) AtlasRevisions {
	if len(notes) == 0 {
		return AtlasRevisions{}
	}
	entries := make(map[string]atlasLedgerEntry, len(facts)+len(decisions))
	for _, f := range facts {
		entries[f.ID] = atlasLedgerEntry{f.ID, f.Source, f.Quote, f.Status, f.Supersedes}
	}
	for _, d := range decisions {
		entries[d.ID] = atlasLedgerEntry{d.ID, d.Source, d.Quote, d.Status, d.Supersedes}
	}
	next := map[string][]string{}
	byTurn := map[string][]string{}
	for _, newer := range entries {
		seq, ok := vault.SourceSeq(newer.source)
		if !ok || (before > 0 && seq >= before) {
			continue
		}
		for _, old := range newer.supersedes {
			entry, exists := entries[old]
			oldSeq, valid := vault.SourceSeq(entry.source)
			if !exists || !valid || oldSeq < 1 || oldSeq >= seq {
				continue
			}
			oldTurn := strings.SplitN(entry.source, "#", 2)[0]
			if len(next[old]) == 0 {
				byTurn[oldTurn] = append(byTurn[oldTurn], old)
			}
			next[old] = append(next[old], newer.id)
		}
	}
	if len(next) == 0 {
		return AtlasRevisions{}
	}
	type source struct {
		turn  vault.Turn
		norm  string
		at    []int
		atoms []vault.Atom
	}
	loaded := map[string]source{}
	type anchor struct {
		source     source
		a, b       int
		start, end int
	}
	anchors := map[string]anchor{}
	resolve := func(id string) anchor {
		if a, ok := anchors[id]; ok {
			return a
		}
		entry := entries[id]
		turnID := strings.SplitN(entry.source, "#", 2)[0]
		s, ok := loaded[turnID]
		if !ok {
			t, err := load(turnID)
			if err == nil && t.ID == turnID {
				s.turn, s.atoms = t, AtomsOf(t)
				s.norm, s.at = vault.NormalizeWithOffsets(t.Body, 0)
			}
			loaded[turnID] = s
		}
		a := anchor{source: s}
		q := strings.Join(strings.Fields(entry.quote), " ")
		i := strings.Index(s.norm, q)
		// An ambiguous witness cannot identify a particular source span.
		if len(q) >= 3 && i >= 0 && i == strings.LastIndex(s.norm, q) {
			start, end := s.at[i], s.at[i+len(q)-1]+1
			first := sort.Search(len(s.atoms), func(k int) bool { return s.atoms[k].End > start })
			last := sort.Search(len(s.atoms), func(k int) bool { return s.atoms[k].End >= end })
			if first <= last && last < len(s.atoms) {
				a.a, a.b = first+1, last+1
				a.start, a.end = vault.MarkdownBlockBounds(s.turn.Body, start, end)
			}
		}
		anchors[id] = a
		return a
	}
	revisions := AtlasRevisions{notes: map[string]atlasRevision{}}
	revisions.source = func(id string) (Item, bool) {
		a := resolve(id)
		if a.a == 0 || entries[id].status == "retracted" {
			return Item{}, false
		}
		t, atoms := a.source.turn, a.source.atoms
		ref := vault.AtomRangeID(t.ID, a.a, a.b)
		text := vault.SpanText(t.Body[atoms[a.a-1].Start:atoms[a.b-1].End])
		header := AtomHeader(t, a.a, a.b, len(atoms), nil)
		if a.a == 1 && a.b == len(atoms) {
			ref, text, header = t.ID, t.Body, TurnHeader(t)
		}
		return Item{Key: KeyAtlasSource, ID: ref, Seq: t.Seq, Sub: atoms[a.a-1].Start + 1,
			Header: header, Text: text, SHA: vault.SHA(text)}, true
	}
	for _, n := range notes {
		var pending []string
		affected := false
		revision := atlasRevision{}
		for _, ev := range n.Evidence {
			for _, id := range byTurn[ev.Turn] {
				old := resolve(id)
				if old.a == 0 || ev.BodySHA != old.source.turn.BodySHA {
					affected, revision.incomplete = true, true
					continue
				}
				overlap := ev.A <= old.b && old.a <= ev.B // legacy notes without byte bounds
				if ev.Start >= 0 && ev.End > ev.Start && ev.End <= len(old.source.turn.Body) {
					overlap = ev.Start < old.end && old.start < ev.End
				}
				if overlap {
					affected = true
					pending = append(pending, next[id]...)
				}
			}
		}
		if !affected {
			continue
		}
		seen := map[string]bool{}
		for len(pending) > 0 {
			id := pending[len(pending)-1]
			pending = pending[:len(pending)-1]
			if seen[id] {
				continue
			}
			seen[id] = true
			if chain := next[id]; len(chain) > 0 {
				pending = append(pending, chain...)
				continue
			}
			revision.heads = append(revision.heads, id)
			revision.refs = append(revision.refs, entries[id].source)
		}
		sort.Strings(revision.heads)
		sort.Strings(revision.refs)
		revision.refs = slices.Compact(revision.refs)
		revisions.notes[n.ID] = revision
	}
	return revisions
}

// Line keeps the historic link, withholds obsolete titles on explicit ledger
// supersessions, and flags unindexed Delta-Guard update candidates.
func (r AtlasRevisions) Line(n vault.Note) string {
	if rev, ok := r.notes[n.ID]; ok {
		line := fmt.Sprintf("[%s] (superseded note)", strings.Join(n.Atoms(), ", "))
		if rev.incomplete {
			line += " A revision witness could not be verified"
		} else {
			line += " Check updated evidence [" + strings.Join(rev.refs, ", ") + "]"
		}
		return line + "."
	}
	if dc, ok := r.deltas[n.ID]; ok && len(dc.Refs) > 0 {
		return fmt.Sprintf("%s [newer update candidate in %s: verify]", MapLine(n), strings.Join(dc.Refs, ", "))
	}
	return MapLine(n)
}

// Open supplies complete sets of verified replacement passages in note order.
// The caller gives it only notes matching the task or explicitly requested.
func (r AtlasRevisions) Open(notes []vault.Note, budget int) ([]Item, int) {
	var out []Item
	used := 0
	opened := map[string]bool{}
	for _, n := range notes {
		if used >= budget {
			break
		}
		if rev, changed := r.notes[n.ID]; changed {
			if rev.incomplete {
				continue
			}
			var more []Item
			var refs []string
			queued := map[string]bool{}
			cost := 0
			for _, id := range rev.heads {
				it, ok := r.source(id)
				if !ok {
					rev.incomplete = true
					break
				}
				refs = append(refs, it.ID)
				if !opened[it.ID] && !queued[it.ID] {
					queued[it.ID] = true
					more = append(more, it)
					cost += Tokens(providers.Profile{}, len(it.Header)+len(it.Text)+16)
				}
			}
			sort.Strings(refs)
			rev.refs = slices.Compact(refs)
			r.notes[n.ID] = rev
			if rev.incomplete || used+cost > budget {
				continue
			}
			used += cost
			for _, it := range more {
				opened[it.ID] = true
			}
			out = append(out, more...)
			continue
		}
		if dc, hasDelta := r.deltas[n.ID]; hasDelta && len(dc.Items) > 0 {
			for _, it := range dc.Items {
				if opened[it.ID] {
					continue
				}
				cost := Tokens(providers.Profile{}, len(it.Header)+len(it.Text)+16)
				if used+cost > budget {
					continue
				}
				used += cost
				opened[it.ID] = true
				out = append(out, it)
			}
		}
	}
	return out, used
}
