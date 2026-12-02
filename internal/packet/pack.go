package packet

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/tommac/contextless/internal/providers"
	"github.com/tommac/contextless/internal/store"
	"github.com/tommac/contextless/internal/vault"
)

// ExcerptSource is a candidate passage (an atom or a routed whole message) with
// exact UTF-8 byte offsets into its immutable source message.
type ExcerptSource struct {
	Addr     string // logical message key (e.g. turn ID or "s:m") for diversity & overlap checks
	TurnID   string // vault turn ID when backed by a vault.Turn
	AtomLo   int    // 1-based first atom (0 when whole turn)
	AtomHi   int    // 1-based last atom (0 when whole turn)
	Score    float64
	ID       string // rendered reference ID (e.g. "t000012#a2" or "t000012#full")
	Date     string
	Role     string
	Start    int    // UTF-8 byte offset of Text inside the source turn body
	Text     string // exact UTF-8 bytes of the candidate passage
	HeaderFn func(lo, hi int) string
}

// Header returns the framing prefix for byte sub-slice Text[lo:hi]. When the
// full candidate is selected (lo == 0 && hi == len(Text)), no @start:end byte
// suffix is needed; partial spans record exact UTF-8 byte coordinates.
func (s ExcerptSource) Header(lo, hi int) string {
	if s.HeaderFn != nil {
		return s.HeaderFn(lo, hi)
	}
	ref := s.ID
	if lo != 0 || hi != len(s.Text) {
		ref = fmt.Sprintf("%s@%d:%d", ref, s.Start+lo, s.Start+hi)
	}
	if s.Date != "" {
		return fmt.Sprintf("[%s %s %s] ", ref, s.Date, s.Role)
	}
	return fmt.Sprintf("[%s %s] ", ref, s.Role)
}

// Cost returns the rendered UTF-8 byte cost of Text[lo:hi], including its
// header and trailing newline.
func (s ExcerptSource) Cost(lo, hi int) int {
	return len(s.Header(lo, hi)) + (hi - lo) + 1
}

// ExcerptSlice is a selected verbatim sub-span Source.Text[Lo:Hi].
type ExcerptSlice struct {
	Source ExcerptSource
	Lo     int
	Hi     int
}

// RenderExcerpts renders selected slices into a single verbatim evidence block.
func RenderExcerpts(slices []ExcerptSlice) string {
	var b strings.Builder
	for _, sl := range slices {
		b.WriteString(sl.Source.Header(sl.Lo, sl.Hi))
		b.WriteString(sl.Source.Text[sl.Lo:sl.Hi])
		b.WriteByte('\n')
	}
	return b.String()
}

func isASCIIWhitespace(b byte) bool {
	switch b {
	case ' ', '\t', '\n', '\r', '\v', '\f':
		return true
	default:
		return false
	}
}

// ExcerptBoundaries partitions text into contiguous, non-overlapping UTF-8 byte
// intervals ending after newlines, sentence-ending punctuation (., !, ?), or 32
// non-whitespace tokens. Concatenating text[ends[i]:ends[i+1]] reconstructs
// every original byte identically.
func ExcerptBoundaries(text string) []int {
	ends := []int{0}
	words := 0
	n := len(text)
	i := 0
	for i < n {
		// Skip any leading whitespace (only possible at index 0; subsequent
		// iterations start right after the previous chunk's trailing whitespace).
		if isASCIIWhitespace(text[i]) {
			i++
			continue
		}
		start := i
		for i < n && !isASCIIWhitespace(text[i]) {
			i++
		}
		wordEnd := i
		hasNL := false
		for i < n && isASCIIWhitespace(text[i]) {
			if text[i] == '\n' {
				hasNL = true
			}
			i++
		}
		chunkEnd := i
		words++
		lastByte := text[wordEnd-1]
		isSentEnd := lastByte == '.' || lastByte == '!' || lastByte == '?'
		if words == 32 || hasNL || isSentEnd {
			_ = start
			ends = append(ends, chunkEnd)
			words = 0
		}
	}
	if ends[len(ends)-1] != n {
		ends = append(ends, n)
	}
	return ends
}

// RoundRobinExcerpts visits distinct source messages (by Addr) in first-hit
// order, emitting one candidate per message per pass.
func RoundRobinExcerpts(pool []ExcerptSource) []ExcerptSource {
	byAddr := map[string][]ExcerptSource{}
	var order []string
	for _, src := range pool {
		if _, ok := byAddr[src.Addr]; !ok {
			order = append(order, src.Addr)
		}
		byAddr[src.Addr] = append(byAddr[src.Addr], src)
	}
	out := make([]ExcerptSource, 0, len(pool))
	for pass := 0; len(out) < len(pool); pass++ {
		added := false
		for _, addr := range order {
			list := byAddr[addr]
			if pass < len(list) {
				out = append(out, list[pass])
				added = true
			}
		}
		if !added {
			break
		}
	}
	return out
}

// PackWholeExcerpts greedily packs whole candidates in rank order up to budgetBytes.
func PackWholeExcerpts(pool []ExcerptSource, budgetBytes int) []ExcerptSlice {
	var out []ExcerptSlice
	left := budgetBytes
	for _, src := range pool {
		c := src.Cost(0, len(src.Text))
		if c <= left {
			left -= c
			out = append(out, ExcerptSlice{Source: src, Lo: 0, Hi: len(src.Text)})
		}
	}
	return out
}

// GrowExcerpts implements source-diverse, query-anchored outward excerpt growth
// (ported from docs/experiments/longmem/excerpt_growth.py):
//  1. Visits distinct source messages in round-robin order.
//  2. Weights query terms by IDF across the candidate pool.
//  3. Buys one seed span per candidate (the span maximizing IDF-weighted query
//     overlap when useTerms is true, else the opening span).
//  4. Expands seeded spans outward left/right in balanced rounds until budgetBytes
//     is exhausted (naturally expanding to full 0..len(Text) when everything fits).
func GrowExcerpts(pool []ExcerptSource, query string, budgetBytes int, useTerms bool) []ExcerptSlice {
	if budgetBytes <= 0 || len(pool) == 0 {
		return nil
	}
	diverse := RoundRobinExcerpts(pool)
	qTerms := RoutingWordSet(query)
	counts := map[string]int{}
	for _, src := range diverse {
		for t := range RoutingWordSet(src.Text) {
			if qTerms[t] {
				counts[t]++
			}
		}
	}
	weights := make(map[string]float64, len(counts))
	for t, n := range counts {
		weights[t] = 1.0 + math.Log(float64(1+len(diverse))/float64(1+n))
	}

	type growEntry struct {
		src    ExcerptSource
		ends   []int
		anchor int
		lo     int
		hi     int
	}
	remaining := budgetBytes
	var chosen []*growEntry
	for _, src := range diverse {
		ends := ExcerptBoundaries(src.Text)
		if len(ends) < 2 {
			continue
		}
		best := 0
		if useTerms && len(weights) > 0 {
			bestScore := -1.0
			for i := 0; i < len(ends)-1; i++ {
				words := RoutingWordSet(src.Text[ends[i]:ends[i+1]])
				sc := 0.0
				for w := range words {
					if wt, ok := weights[w]; ok {
						sc += wt
					}
				}
				if sc > bestScore {
					bestScore = sc
					best = i
				}
			}
		}
		c := src.Cost(ends[best], ends[best+1])
		if c <= remaining {
			chosen = append(chosen, &growEntry{src: src, ends: ends, anchor: best, lo: best, hi: best + 1})
			remaining -= c
		}
	}

	type neighbor struct {
		dist  int
		lower int
		upper int
	}
	for {
		changed := false
		for _, entry := range chosen {
			var nb []neighbor
			if entry.lo > 0 {
				nb = append(nb, neighbor{dist: entry.anchor - entry.lo, lower: entry.lo - 1, upper: entry.hi})
			}
			if entry.hi < len(entry.ends)-1 {
				nb = append(nb, neighbor{dist: entry.hi - entry.anchor - 1, lower: entry.lo, upper: entry.hi + 1})
			}
			sort.Slice(nb, func(i, j int) bool {
				if nb[i].dist != nb[j].dist {
					return nb[i].dist < nb[j].dist
				}
				if nb[i].lower != nb[j].lower {
					return nb[i].lower < nb[j].lower
				}
				return nb[i].upper < nb[j].upper
			})
			oldCost := entry.src.Cost(entry.ends[entry.lo], entry.ends[entry.hi])
			for _, cand := range nb {
				added := entry.src.Cost(entry.ends[cand.lower], entry.ends[cand.upper]) - oldCost
				if added <= remaining {
					remaining -= added
					entry.lo = cand.lower
					entry.hi = cand.upper
					changed = true
					break
				}
			}
		}
		if !changed {
			break
		}
	}

	out := make([]ExcerptSlice, len(chosen))
	for i, e := range chosen {
		out[i] = ExcerptSlice{Source: e.src, Lo: e.ends[e.lo], Hi: e.ends[e.hi]}
	}
	return out
}

// PickAtomsAdaptive implements the empirically validated conditional packing
// policy from docs/experiments/longmem/excerpt_growth.py:
//
//  1. Rank candidate atoms across lanes (plus optional working-set locality)
//     and interleave thread/turn-level matches.
//  2. When the top candidate pool fits inside budget, deliver whole atoms
//     cleanly (preserving full context as on LoCoMo).
//  3. When the pool overflows budget, visit distinct source turns first in
//     round-robin order (source diversity), seed each turn with its highest
//     IDF-weighted query-term atom, and grow contiguous neighbor atoms
//     outward in alternating left/right rounds until budget is spent.
//
// Adjacent selected atoms of the same turn merge into single AtomRuns so
// headers are never duplicated and every byte remains 100% verbatim.
func PickAtomsAdaptive(turns []vault.Turn, s *store.Store, query string, beforeSeq, budget int, have func(turn string, k int) bool, opt CompileOptions) (runs []AtomRun, hit map[string]float64) {
	hit = map[string]float64{}
	if budget <= 0 {
		return nil, hit
	}
	byID := make(map[string]vault.Turn, len(turns))
	for _, t := range turns {
		byID[t.ID] = t
	}
	diag := RankAtomsDiag(turns, s, query, beforeSeq, max(atomCandidates, budget/40), opt)
	ranked := diag.Fused
	if len(ranked) == 0 {
		return nil, hit
	}
	tokens := func(n int) int { return Tokens(providers.Profile{}, n) }
	headerCost := func(t vault.Turn) int {
		var replyTo *vault.Turn
		if q, ok := byID[t.ReplyTo]; ok {
			replyTo = &q
		}
		return tokens(len(AtomHeader(t, 1, 1, len(atomsOf(t)), replyTo)) + 24)
	}

	// Build source-diverse candidate pool (round-robin across turns, up to
	// maxPool top candidates) and check whether the entire pool fits whole.
	maxPool := max(24, budget/250)
	byTurn := map[string][]RankedAtom{}
	var turnOrder []string
	seenText := map[string]bool{}
	for _, r := range ranked {
		if r.CardOnly {
			if _, ok := byTurn[r.Turn.ID]; !ok {
				turnOrder = append(turnOrder, r.Turn.ID)
			}
			byTurn[r.Turn.ID] = append(byTurn[r.Turn.ID], r)
			continue
		}
		txt := r.Atom.Text(r.Turn.Body)
		if have != nil && have(r.Turn.ID, r.Atom.K) {
			if r.Score > hit[r.Turn.ID] {
				hit[r.Turn.ID] = r.Score
			}
			continue
		}
		if len(txt) >= atomRepeatBytes && seenText[txt] {
			continue
		}
		seenText[txt] = true
		if _, ok := byTurn[r.Turn.ID]; !ok {
			turnOrder = append(turnOrder, r.Turn.ID)
		}
		byTurn[r.Turn.ID] = append(byTurn[r.Turn.ID], r)
	}

	// Round-robin interleave: one candidate per distinct turn per pass.
	var diverse []RankedAtom
	var diverseTurns []string
	inDiverse := map[string]bool{}
	for pass := 0; len(diverse) < maxPool; pass++ {
		added := false
		for _, tid := range turnOrder {
			list := byTurn[tid]
			if pass < len(list) {
				diverse = append(diverse, list[pass])
				if !inDiverse[tid] {
					inDiverse[tid] = true
					diverseTurns = append(diverseTurns, tid)
				}
				added = true
				if len(diverse) >= maxPool {
					break
				}
			}
		}
		if !added {
			break
		}
	}

	// Compute IDF weights of query terms across the candidate pool turns so
	// anchor seeding prioritizes distinctive terms over common ones.
	qw := ContentWords(query)
	df := map[string]int{}
	for _, tid := range diverseTurns {
		t := byID[tid]
		tw := ContentWords(t.Body)
		for w := range qw {
			if tw[w] {
				df[w]++
			}
		}
	}
	idf := map[string]float64{}
	for w := range qw {
		idf[w] = 1 + math.Log(float64(1+len(diverseTurns))/float64(1+df[w]))
	}
	atomRelevance := func(t vault.Turn, a vault.Atom) float64 {
		tw := ContentWords(a.Text(t.Body))
		sum := 0.0
		for w, wt := range idf {
			if tw[w] {
				sum += wt
			}
		}
		return sum
	}

	// Seed phase: pick one highest-utility anchor atom per distinct turn in
	// diverseTurns order so broad multi-turn questions never starve behind one
	// long turn (without seeding low-ranked tail turns outside maxPool).
	type spanState struct {
		turn  vault.Turn
		atoms []vault.Atom
		lo    int // 1-based inclusive
		hi    int // 1-based inclusive
		score float64
		step  int // alternates left/right outward growth
	}
	chosen := map[string]map[int]float64{}
	var states []*spanState
	stateByTurn := map[string]*spanState{}
	used := 0

	costAtom := func(t vault.Turn, a vault.Atom) int {
		c := tokens(len(a.Text(t.Body)) + 2)
		_, left := chosen[t.ID][a.K-1]
		_, right := chosen[t.ID][a.K+1]
		switch {
		case !left && !right:
			c += headerCost(t)
		case left && right:
			c -= headerCost(t)
		}
		return c
	}
	takeAtom := func(t vault.Turn, a vault.Atom, sc float64) bool {
		if have != nil && have(t.ID, a.K) {
			return false
		}
		if _, ok := chosen[t.ID][a.K]; ok {
			return false
		}
		c := costAtom(t, a)
		if used+c > budget {
			return false
		}
		used += c
		if chosen[t.ID] == nil {
			chosen[t.ID] = map[int]float64{}
		}
		chosen[t.ID][a.K] = sc
		return true
	}

	// Conditional whole-first policy: when every candidate in diverse fits whole
	// inside budget, include all of diverse immediately without slicing.
	wholePoolCost := 0
	simChosen := map[string]map[int]bool{}
	for _, r := range diverse {
		t := r.Turn
		if r.CardOnly {
			wholePoolCost += tokens(len(t.Body)) + headerCost(t)
			continue
		}
		c := tokens(len(r.Atom.Text(t.Body)) + 2)
		_, left := simChosen[t.ID][r.Atom.K-1]
		_, right := simChosen[t.ID][r.Atom.K+1]
		if !left && !right {
			c += headerCost(t)
		} else if left && right {
			c -= headerCost(t)
		}
		if simChosen[t.ID] == nil {
			simChosen[t.ID] = map[int]bool{}
		}
		simChosen[t.ID][r.Atom.K] = true
		wholePoolCost += c
	}
	if wholePoolCost <= budget {
		for _, r := range diverse {
			t := r.Turn
			if r.CardOnly {
				for _, a := range atomsOf(t) {
					takeAtom(t, a, r.Score)
				}
				continue
			}
			takeAtom(t, r.Atom, r.Score)
		}
	} else {
		// Pass 1: seed distinct turns in diverseTurns using their best query-anchored atom.
		for _, tid := range diverseTurns {
			t := byID[tid]
			atoms := atomsOf(t)
			if len(atoms) == 0 {
				continue
			}
			list := byTurn[tid]
			best := list[0]
			if best.CardOnly {
				whole := tokens(len(t.Body)) + headerCost(t)
				if used+whole <= budget {
					for _, a := range atoms {
						takeAtom(t, a, best.Score)
					}
					continue
				}
			}
			bestRel := atomRelevance(t, best.Atom)
			for _, cand := range list[1:] {
				if rel := atomRelevance(t, cand.Atom); rel > bestRel {
					bestRel = rel
					best = cand
				}
			}
			if takeAtom(t, best.Atom, best.Score) {
				st := &spanState{turn: t, atoms: atoms, lo: best.Atom.K, hi: best.Atom.K, score: best.Score}
				states = append(states, st)
				stateByTurn[tid] = st
			}
		}

		// Pass 2: add secondary high-ranked atoms from the round-robin pool if room remains.
		for _, r := range diverse {
			if r.CardOnly {
				continue
			}
			if takeAtom(r.Turn, r.Atom, r.Score) {
				if st := stateByTurn[r.Turn.ID]; st != nil {
					st.lo = min(st.lo, r.Atom.K)
					st.hi = max(st.hi, r.Atom.K)
				}
			}
		}

		// Pass 3: grow each seeded span outward (alternating left/right neighbors)
		// in rounds so cut-off answers and surrounding context are recovered without
		// any single turn monopolizing the budget.
		for len(states) > 0 {
			grew := false
			for _, st := range states {
				n := len(st.atoms)
				var tryOrder []int
				if st.step%2 == 0 {
					if st.lo > 1 {
						tryOrder = append(tryOrder, st.lo-1)
					}
					if st.hi < n {
						tryOrder = append(tryOrder, st.hi+1)
					}
				} else {
					if st.hi < n {
						tryOrder = append(tryOrder, st.hi+1)
					}
					if st.lo > 1 {
						tryOrder = append(tryOrder, st.lo-1)
					}
				}
				st.step++
				for _, k := range tryOrder {
					if takeAtom(st.turn, st.atoms[k-1], st.score*0.95) {
						if k < st.lo {
							st.lo = k
						}
						if k > st.hi {
							st.hi = k
						}
						grew = true
						break
					}
				}
			}
			if !grew {
				break
			}
		}
	}

	for id, ks := range chosen {
		t := byID[id]
		n := len(atomsOf(t))
		for _, x := range JoinAtoms(ks) {
			run := AtomRun{Turn: t, A: x[0], B: x[1], N: n}
			for k := x[0]; k <= x[1]; k++ {
				run.Score = max(run.Score, ks[k])
			}
			runs = append(runs, run)
		}
	}
	sort.Slice(runs, func(i, j int) bool {
		if runs[i].Turn.Seq != runs[j].Turn.Seq {
			return runs[i].Turn.Seq < runs[j].Turn.Seq
		}
		return runs[i].A < runs[j].A
	})
	return runs, hit
}

// SubAtomSelection represents a verbatim slice of a turn chosen by adaptive
// query-grown packing. When FullAtoms is true, A..B covers complete atoms;
// when false, Start..End is a narrower UTF-8 byte sub-span inside A..B.
type SubAtomSelection struct {
	Turn      vault.Turn
	A, B      int
	Start     int
	End       int
	FullAtoms bool
	Score     float64
}

// SelectSubAtomsAdaptive executes the complete LongMemEval-validated two-lane
// non-overlapping candidate interleaving + query-anchored sub-atom outward
// excerpt growth policy for production packet compilation:
//
//  1. Ranks primary candidate atoms without episode-RRF dilution.
//  2. When opt.SessionRoute is enabled, interleaves Porter-FTS5 session-routed
//     whole turns 1:1 with primary atoms using mutual non-overlap (up to maxPool).
//  3. When all candidates in the pool fit whole inside budgetTokens, returns
//     complete atom runs cleanly.
//  4. On overflow, runs GrowExcerpts over exact UTF-8 sentence/32-word boundaries
//     and merges overlapping/contiguous byte spans per turn so every candidate
//     source turn gets a query-anchored seed before any long turn monopolizes
//     the budget.
func SelectSubAtomsAdaptive(turns []vault.Turn, s *store.Store, query string, beforeSeq, budgetTokens int, have func(turn string, k int) bool, opt CompileOptions) (sels []SubAtomSelection, runs []AtomRun, hit map[string]float64) {
	hit = map[string]float64{}
	if budgetTokens <= 0 {
		return nil, nil, hit
	}
	byID := make(map[string]vault.Turn, len(turns))
	for _, t := range turns {
		byID[t.ID] = t
	}
	// Rank primary atoms without mixing EpisodeTurns into RRF (interleaving
	// happens explicitly via InterleaveExcerptSources below).
	primaryOpt := opt
	primaryOpt.EpisodeTurns = nil
	maxPool := max(24, budgetTokens/250)
	diag := RankAtomsDiag(turns, s, query, beforeSeq, max(atomCandidates, budgetTokens/40), primaryOpt)
	if len(diag.Fused) == 0 && len(opt.EpisodeTurns) == 0 {
		return nil, nil, hit
	}

	var atomPool []ExcerptSource
	seenText := map[string]bool{}
	for _, r := range diag.Fused {
		t := r.Turn
		if r.CardOnly {
			anyAvail := false
			for _, a := range atomsOf(t) {
				if have == nil || !have(t.ID, a.K) {
					anyAvail = true
					break
				}
			}
			if !anyAvail {
				if r.Score > hit[t.ID] {
					hit[t.ID] = r.Score
				}
				continue
			}
			dateStr := ""
			if !t.Created.IsZero() {
				dateStr = t.Created.Format("2006-01-02")
			}
			atomPool = append(atomPool, ExcerptSource{
				Addr: t.ID, TurnID: t.ID, ID: t.ID, Date: dateStr, Role: t.Role,
				Start: 0, Text: t.Body, Score: r.Score,
			})
		} else {
			if have != nil && have(t.ID, r.Atom.K) {
				if r.Score > hit[t.ID] {
					hit[t.ID] = r.Score
				}
				continue
			}
			txt := r.Atom.Text(t.Body)
			if len(txt) >= atomRepeatBytes && seenText[txt] {
				continue
			}
			seenText[txt] = true
			dateStr := ""
			if !t.Created.IsZero() {
				dateStr = t.Created.Format("2006-01-02")
			}
			atomPool = append(atomPool, ExcerptSource{
				Addr: t.ID, TurnID: t.ID, AtomLo: r.Atom.K, AtomHi: r.Atom.K,
				ID: r.Atom.ID(), Date: dateStr, Role: t.Role,
				Start: r.Atom.Start, Text: txt, Score: r.Score,
			})
		}
		if len(atomPool) >= maxPool {
			break
		}
	}

	pool := atomPool
	if opt.SessionRoute && len(opt.EpisodeTurns) > 0 {
		routedPool := make([]ExcerptSource, 0, len(opt.EpisodeTurns))
		topScore := 0.02
		if len(atomPool) > 0 {
			topScore = atomPool[0].Score * 0.9
		}
		for rank, tid := range opt.EpisodeTurns {
			t, ok := byID[tid]
			if !ok || strings.TrimSpace(t.Body) == "" {
				continue
			}
			// Skip if every atom of t is already held/excluded.
			atoms := atomsOf(t)
			allHeld := len(atoms) > 0
			for _, a := range atoms {
				if have == nil || !have(t.ID, a.K) {
					allHeld = false
					break
				}
			}
			if allHeld {
				continue
			}
			dateStr := ""
			if !t.Created.IsZero() {
				dateStr = t.Created.Format("2006-01-02")
			}
			routedPool = append(routedPool, ExcerptSource{
				Addr: t.ID, TurnID: t.ID, ID: t.ID + "#full", Date: dateStr, Role: t.Role,
				Start: 0, Text: t.Body, Score: topScore / float64(1+rank),
			})
			if len(routedPool) >= 48 {
				break
			}
		}
		pool = InterleaveExcerptSources(atomPool, routedPool, maxPool)
	}
	if len(pool) == 0 {
		return nil, nil, hit
	}

	// Convert token budget to UTF-8 byte budget (Tokens uses ~0.30 tokens/byte;
	// reserve ~12% for richer Markdown headers in Render).
	budgetBytes := max(int(float64(budgetTokens)*2.95), 256)
	slices := GrowExcerpts(pool, query, budgetBytes, true)
	if len(slices) == 0 {
		return nil, nil, hit
	}

	// Group & merge overlapping or contiguous byte intervals per turn.
	type rawSpan struct {
		start int
		end   int
		score float64
	}
	byTurnSpans := map[string][]rawSpan{}
	for _, sl := range slices {
		if sl.Hi <= sl.Lo {
			continue
		}
		absStart := sl.Source.Start + sl.Lo
		absEnd := sl.Source.Start + sl.Hi
		byTurnSpans[sl.Source.TurnID] = append(byTurnSpans[sl.Source.TurnID], rawSpan{
			start: absStart, end: absEnd, score: sl.Source.Score,
		})
	}

	for tid, list := range byTurnSpans {
		t, ok := byID[tid]
		if !ok {
			continue
		}
		atoms := atomsOf(t)
		if len(atoms) == 0 {
			continue
		}
		sort.Slice(list, func(i, j int) bool {
			if list[i].start != list[j].start {
				return list[i].start < list[j].start
			}
			return list[i].end < list[j].end
		})
		var merged []rawSpan
		for _, sp := range list {
			if n := len(merged); n > 0 && sp.start <= merged[n-1].end+2 {
				if sp.end > merged[n-1].end {
					merged[n-1].end = sp.end
				}
				if sp.score > merged[n-1].score {
					merged[n-1].score = sp.score
				}
				continue
			}
			merged = append(merged, sp)
		}
		for _, sp := range merged {
			a, b := 1, len(atoms)
			for idx, at := range atoms {
				if at.End > sp.start {
					a = idx + 1
					break
				}
			}
			for idx := a - 1; idx < len(atoms); idx++ {
				b = idx + 1
				if atoms[idx].End >= sp.end {
					break
				}
			}
			fullAtoms := sp.start <= atoms[a-1].Start && sp.end >= atoms[b-1].End
			if fullAtoms {
				sp.start = atoms[a-1].Start
				sp.end = atoms[b-1].End
			}
			sels = append(sels, SubAtomSelection{
				Turn: t, A: a, B: b, Start: sp.start, End: sp.end,
				FullAtoms: fullAtoms, Score: sp.score,
			})
			runs = append(runs, AtomRun{Turn: t, A: a, B: b, N: len(atoms), Score: sp.score})
		}
	}
	sort.Slice(sels, func(i, j int) bool {
		if sels[i].Turn.Seq != sels[j].Turn.Seq {
			return sels[i].Turn.Seq < sels[j].Turn.Seq
		}
		return sels[i].Start < sels[j].Start
	})
	sort.Slice(runs, func(i, j int) bool {
		if runs[i].Turn.Seq != runs[j].Turn.Seq {
			return runs[i].Turn.Seq < runs[j].Turn.Seq
		}
		return runs[i].A < runs[j].A
	})
	return sels, runs, hit
}
