package packet

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/tommac/contextless/internal/store"
	"github.com/tommac/contextless/internal/vault"
)

// Delta-Guard (Zero-LLM Unindexed Silent-Correction Detector) & Hybrid
// Uncovered-Turn Atlas Spine.
//
// Motivation:
//  1. Section 4.6 (`examples/atlas-reopen`) showed that when an Atlas note looks
//     self-contained, a reader optionally reopens the source only 1/16 times on
//     silent corrections (vs 16/16 when reopened). `ReviewAtlas` handles
//     corrections that already have explicit `supersedes` links in the indexed
//     fact/decision ledgers, but misses corrections in unindexed turns or turns
//     where the indexer omitted a `supersedes` edge.
//     `DetectUnindexedNoteUpdates` deterministically scans turns newer than a
//     note's evidence for (a) non-negated mutations to the same structured
//     `key=value` parameter or (b) shared rare technical identifiers paired
//     with explicit revision cues, annotating the map line and auto-reopening
//     the newer verbatim atom within the Atlas budget.
//  2. ROADMAP.md §Next #5 noted that 34/56 missed passages in the Atlas pull
//     evaluation had zero Atlas notes covering their turn. `UncoveredTurnMapItems`
//     emits compact deterministic pointer lines strictly for turns outside the
//     recent window that have zero checked Atlas notes.

var revisionCueRe = regexp.MustCompile(`(?i)\b(actually|instead|revert\w*|switch\w*|chang\w+|updat\w+|replac\w+|bump\w*|rais\w+|lower\w+|deprecat\w*|override\w*|overrode|scratch\s+that|correction|no\s+longer|moved\s+to|now\s+uses)\b`)

// DeltaCandidate describes a newer atom that appears to update or revise an
// earlier Atlas note without an explicit ledger `supersedes` edge yet.
type DeltaCandidate struct {
	NoteID string   `json:"note_id"`
	Refs   []string `json:"refs"`   // e.g. ["t000018#a2"]
	Reason string   `json:"reason"` // e.g. "key pool_size changed"
	Items  []Item   `json:"-"`
}

func isInterrogativeOnly(body string) bool {
	lines := strings.Split(strings.TrimSpace(body), "\n")
	saw := false
	for _, ln := range lines {
		s := strings.TrimSpace(ln)
		if s == "" {
			continue
		}
		if strings.HasSuffix(s, "?") {
			saw = true
			continue
		}
		return false
	}
	return saw
}

// DetectUnindexedNoteUpdates inspects usable notes not already superseded in
// revisions against newer turns (`note.Last < turn.Seq < beforeSeq`) and returns
// deterministic update candidates by note ID.
func DetectUnindexedNoteUpdates(usable []vault.Note, existing AtlasRevisions, turns []vault.Turn, beforeSeq int) map[string]DeltaCandidate {
	if len(usable) == 0 || len(turns) == 0 {
		return nil
	}
	turnByID := make(map[string]vault.Turn, len(turns))
	var ordered []vault.Turn
	for _, t := range turns {
		if beforeSeq > 0 && t.Seq >= beforeSeq {
			continue
		}
		turnByID[t.ID] = t
		ordered = append(ordered, t)
	}
	if len(ordered) == 0 {
		return nil
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].Seq < ordered[j].Seq })

	// Pre-extract structured assertions, rare identifiers, content stems, and
	// revision cues for each turn atom once so scanning N notes is O(N + T).
	type atomSig struct {
		turn     vault.Turn
		atom     vault.Atom
		numAtoms int
		text     string
		kvs      map[string]string // key -> lower(raw_value)
		rare     map[string]bool
		words    map[string]bool
		hasCue   bool
	}
	var sigs []atomSig
	for _, t := range ordered {
		if t.Role == vault.RoleUser && isInterrogativeOnly(t.Body) {
			continue
		}
		atoms := atomsOf(t)
		for _, a := range atoms {
			txt := a.Text(t.Body)
			if strings.TrimSpace(txt) == "" {
				continue
			}
			kvs := map[string]string{}
			for _, ka := range store.ExtractKeyAssertions(t.Seq, a.K, txt) {
				kvs[ka.Key] = strings.ToLower(ka.RawValue)
			}
			rare := map[string]bool{}
			for _, rk := range store.ExtractRareTokens(t.Seq, a.K, txt) {
				rare[rk.Token] = true
			}
			hasCue := revisionCueRe.MatchString(txt)
			if len(kvs) == 0 && !hasCue {
				continue
			}
			sigs = append(sigs, atomSig{
				turn:     t,
				atom:     a,
				numAtoms: len(atoms),
				text:     txt,
				kvs:      kvs,
				rare:     rare,
				words:    ContentWords(txt),
				hasCue:   hasCue,
			})
		}
	}
	if len(sigs) == 0 {
		return nil
	}

	out := map[string]DeltaCandidate{}
	for _, n := range usable {
		if _, already := existing.notes[n.ID]; already {
			continue
		}
		maxSeq := n.Last
		if maxSeq <= 0 {
			maxSeq = n.Seq
		}
		// Gather baseline keys (both affirmative and negated cautions) & rare tokens
		// from the note's title and cited evidence atoms.
		noteKeys := map[string]string{}
		noteNegatedKeys := map[string]bool{}
		noteRare := map[string]bool{}
		recordRefKey := func(rk store.ReferencedKey) {
			if !rk.Negated {
				noteKeys[rk.Key] = strings.ToLower(rk.RawValue)
				delete(noteNegatedKeys, rk.Key)
			} else if _, hasPos := noteKeys[rk.Key]; !hasPos {
				noteNegatedKeys[rk.Key] = true
			}
		}
		for _, rk := range store.ExtractReferencedKeys(n.Title) {
			recordRefKey(rk)
		}
		for _, rk := range store.ExtractRareTokens(maxSeq, 1, n.Title) {
			noteRare[rk.Token] = true
		}
		for _, ev := range n.Evidence {
			t, ok := turnByID[ev.Turn]
			if !ok {
				continue
			}
			atoms := atomsOf(t)
			lo := max(1, ev.A)
			hi := min(len(atoms), max(lo, ev.B))
			for k := lo; k <= hi; k++ {
				txt := atoms[k-1].Text(t.Body)
				for _, rk := range store.ExtractReferencedKeys(txt) {
					recordRefKey(rk)
				}
				for _, rk := range store.ExtractRareTokens(t.Seq, k, txt) {
					noteRare[rk.Token] = true
				}
			}
		}
		titleWords := ContentWords(n.Title)

		var keyRefs []string
		var keyItems []Item
		var keyReasons []string
		var cueRefs []string
		var cueItems []Item
		var cueReasons []string
		seenRef := map[string]bool{}

		for _, s := range sigs {
			if s.turn.Seq <= maxSeq {
				continue
			}
			isKeyMatch := false
			reason := ""
			// Rule 1 (High Precision): Deterministic key=value mutation (or active
			// assignment after a negated caution) on a key referenced in the note.
			for k, oldVal := range noteKeys {
				if newVal, exists := s.kvs[k]; exists && newVal != oldVal {
					reason = fmt.Sprintf("key %s updated", k)
					isKeyMatch = true
					break
				}
			}
			if reason == "" {
				for k := range noteNegatedKeys {
					if _, exists := s.kvs[k]; exists {
						reason = fmt.Sprintf("key %s set", k)
						isKeyMatch = true
						break
					}
				}
			}
			// Rule 2: Shared rare identifier (snake_case, camelCase, path, flag, ticket)
			// co-occurring with an explicit revision cue on the same line/clause.
			if reason == "" && s.hasCue {
				for _, line := range strings.Split(s.text, "\n") {
					if !revisionCueRe.MatchString(line) {
						continue
					}
					lineLow := strings.ToLower(line)
					for rk := range noteRare {
						if len(rk) >= 4 && strings.Contains(lineLow, rk) {
							reason = fmt.Sprintf("revision cue on %s", rk)
							break
						}
					}
					if reason != "" {
						break
					}
					if len(noteKeys) == 0 && len(titleWords) >= 3 {
						lw := ContentWords(line)
						shared := 0
						for w := range titleWords {
							if lw[w] {
								shared++
							}
						}
						if shared >= 3 {
							reason = "revision cue on note topic"
							break
						}
					}
				}
			}
			if reason == "" {
				continue
			}
			ref := s.atom.ID()
			hdr := AtomHeader(s.turn, s.atom.K, s.atom.K, s.numAtoms, nil)
			txt := vault.SpanText(s.turn.Body[s.atom.Start:s.atom.End])
			if s.numAtoms == 1 {
				ref = s.turn.ID
				hdr = TurnHeader(s.turn)
				txt = s.turn.Body
			}
			if !seenRef[ref] {
				seenRef[ref] = true
				it := Item{
					Key:    KeyAtlasSource,
					ID:     ref,
					Tier:   0,
					Seq:    s.turn.Seq,
					Sub:    s.atom.Start + 1,
					Header: hdr,
					Text:   txt,
					SHA:    vault.SHA(txt),
				}
				if isKeyMatch {
					keyRefs = append(keyRefs, ref)
					keyItems = append(keyItems, it)
					keyReasons = append(keyReasons, reason)
				} else {
					cueRefs = append(cueRefs, ref)
					cueItems = append(cueItems, it)
					cueReasons = append(cueReasons, reason)
				}
			}
		}
		// Exact key=value mutations always take priority over heuristic revision cues;
		// within each tier keep the 2 newest updates so the map stays compact.
		matchedRefs := keyRefs
		matchedItems := keyItems
		reasons := keyReasons
		if len(matchedRefs) > 2 {
			matchedRefs = matchedRefs[len(matchedRefs)-2:]
			matchedItems = matchedItems[len(matchedItems)-2:]
			reasons = reasons[len(reasons)-2:]
		}
		if len(matchedRefs) < 2 && len(cueRefs) > 0 {
			if len(cueRefs) > 2-len(matchedRefs) {
				off := len(cueRefs) - (2 - len(matchedRefs))
				cueRefs = cueRefs[off:]
				cueItems = cueItems[off:]
				cueReasons = cueReasons[off:]
			}
			matchedRefs = append(matchedRefs, cueRefs...)
			matchedItems = append(matchedItems, cueItems...)
			reasons = append(reasons, cueReasons...)
		}
		if len(matchedRefs) > 0 {
			reasons = slices.Compact(reasons)
			out[n.ID] = DeltaCandidate{
				NoteID: n.ID,
				Refs:   matchedRefs,
				Reason: reasons[len(reasons)-1],
				Items:  matchedItems,
			}
		}
	}
	return out
}

// mapUncoveredPrefix names deterministic fallback map lines for turns without notes.
const mapUncoveredPrefix = "map-uncovered:"

// UncoveredTurnMapItems builds compact 1-line deterministic pointers strictly
// for turns before recentStartSeq that have zero usable Atlas notes pointing at
// them (closing the 34/56 uncovered-turn gap identified in ROADMAP.md #5).
func UncoveredTurnMapItems(usable []vault.Note, turns []vault.Turn, metas []store.TurnMeta, cards map[string]vault.Card, query string, recentStartSeq, beforeSeq, budget int) ([]Item, int) {
	if budget <= 0 {
		return nil, 0
	}
	covered := map[string]bool{}
	for _, n := range usable {
		for _, ev := range n.Evidence {
			covered[ev.Turn] = true
		}
	}
	type cand struct {
		id    string
		seq   int
		line  string
		score float64
		cost  int
	}
	qw := ContentWords(query)
	scoreText := func(s string) float64 {
		if len(qw) == 0 {
			return 0
		}
		sw := ContentWords(s)
		hits := 0.0
		for w := range qw {
			if sw[w] {
				hits += 1.0
			}
		}
		return hits
	}

	var cands []cand
	limitSeq := beforeSeq
	if recentStartSeq > 0 && recentStartSeq < limitSeq {
		limitSeq = recentStartSeq
	}
	if len(metas) > 0 {
		for _, m := range metas {
			if m.Seq >= limitSeq || covered[m.ID] {
				continue
			}
			summary := m.Preview
			if c, ok := cards[m.ID]; ok && c.BodySHA == m.BodySHA && strings.TrimSpace(c.Summary) != "" {
				summary = fmt.Sprintf("%s %s: %s", m.ID, m.Role, oneLine(c.Summary, 140))
			}
			spanLabel := m.ID
			if m.AtomCount > 1 {
				spanLabel = fmt.Sprintf("%s#a1-%d", m.ID, m.AtomCount)
			}
			line := fmt.Sprintf("[%s] (unmapped turn) %s", spanLabel, oneLine(summary, 140))
			cands = append(cands, cand{
				id:    m.ID,
				seq:   m.Seq,
				line:  line,
				score: scoreText(summary),
				cost:  mapTokens(line),
			})
		}
	} else {
		for _, t := range turns {
			if t.Seq >= limitSeq || covered[t.ID] {
				continue
			}
			atoms := atomsOf(t)
			spanLabel := t.ID
			if len(atoms) > 1 {
				spanLabel = fmt.Sprintf("%s#a1-%d", t.ID, len(atoms))
			}
			summary := fmt.Sprintf("%s: %s", t.Role, oneLine(t.Body, 120))
			if c, ok := cards[t.ID]; ok && c.BodySHA == t.BodySHA && strings.TrimSpace(c.Summary) != "" {
				summary = fmt.Sprintf("%s: %s", t.Role, oneLine(c.Summary, 140))
			}
			line := fmt.Sprintf("[%s] (unmapped turn) %s", spanLabel, summary)
			cands = append(cands, cand{
				id:    t.ID,
				seq:   t.Seq,
				line:  line,
				score: scoreText(t.Body + " " + summary),
				cost:  mapTokens(line),
			})
		}
	}
	if len(cands) == 0 {
		return nil, 0
	}

	totalCost := 0
	for _, c := range cands {
		totalCost += c.cost
	}
	chosen := cands
	if totalCost > budget {
		// Prioritize query-matching uncovered turns first, then newest turns.
		ranked := append([]cand(nil), cands...)
		sort.SliceStable(ranked, func(i, j int) bool {
			if ranked[i].score != ranked[j].score {
				return ranked[i].score > ranked[j].score
			}
			return ranked[i].seq > ranked[j].seq
		})
		var picked []cand
		spent := 0
		for _, c := range ranked {
			if spent+c.cost <= budget {
				spent += c.cost
				picked = append(picked, c)
			}
		}
		sort.Slice(picked, func(i, j int) bool { return picked[i].seq < picked[j].seq })
		chosen = picked
	}

	var items []Item
	spent := 0
	for _, c := range chosen {
		spent += c.cost
		items = append(items, Item{
			Key:  KeyMap,
			ID:   mapUncoveredPrefix + c.id,
			Tier: 0,
			Seq:  c.seq,
			Sub:  9000,
			Text: c.line,
		})
	}
	return items, spent
}
