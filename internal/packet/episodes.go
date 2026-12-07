package packet

import (
	"database/sql"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/tommac/contextless/internal/store"
	"github.com/tommac/contextless/internal/vault"
)

// routingStop is the fixed stopword set used by two-stage Porter-FTS5 session
// and message routing (matching docs/experiments/longmem/session_routing.py).
var routingStop = func() map[string]bool {
	words := strings.Fields(`the and for that this with you are was but not have has can what how why
when who which will would should could from into about there their then than them they
your our its also just like any all out use using want need please`)
	m := make(map[string]bool, len(words))
	for _, w := range words {
		m[w] = true
	}
	return m
}()

// SessionTurnInput represents one turn within a grouped session/episode for
// Porter-stemmed FTS5 two-stage candidate routing.
type SessionTurnInput struct {
	Session int
	Message int
	Role    string
	Body    string
}

// SessionGroupInput represents one timestamped or thread-grouped episode.
type SessionGroupInput struct {
	Date  string
	Turns []SessionTurnInput
}

// routingWords extracts Unicode word tokens (\w{3,}) not in routingStop, in
// first-seen order.
func routingWords(text string) []string {
	low := strings.ToLower(text)
	var out []string
	seen := map[string]bool{}
	var cur []rune
	flush := func() {
		if len(cur) >= 3 {
			w := string(cur)
			if !routingStop[w] && !seen[w] {
				seen[w] = true
				out = append(out, w)
			}
		}
		cur = cur[:0]
	}
	for _, r := range low {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			cur = append(cur, r)
		} else {
			flush()
		}
	}
	flush()
	return out
}

// RoutingWordSet returns the distinct non-stopword \w{3,} terms of text.
func RoutingWordSet(text string) map[string]bool {
	ws := routingWords(text)
	m := make(map[string]bool, len(ws))
	for _, w := range ws {
		m[w] = true
	}
	return m
}

func ftsOrQuery(query string, maxTerms int) string {
	ws := routingWords(query)
	if len(ws) == 0 {
		return ""
	}
	if maxTerms > 0 && len(ws) > maxTerms {
		ws = ws[:maxTerms]
	}
	parts := make([]string, len(ws))
	for i, w := range ws {
		parts[i] = `"` + strings.ReplaceAll(w, `"`, `""`) + `"`
	}
	return strings.Join(parts, " OR ")
}

// RouteSessionsFTS executes two-stage Porter-stemmed FTS5 BM25 session routing:
//  1. Indexes whole session documents (date + role + content) and individual
//     messages in an ephemeral in-memory FTS5 store (porter unicode61).
//  2. Selects the top topSessions sessions by BM25.
//  3. Ranks individual messages from those sessions using whole-corpus message
//     BM25 IDF, returning both the unfiltered flat ranking and the session-routed
//     ranking as (session, message) pairs.
func RouteSessionsFTS(groups []SessionGroupInput, query string, topSessions int) (flat [][2]int, routed [][2]int) {
	q := ftsOrQuery(query, 32)
	if q == "" || len(groups) == 0 {
		return nil, nil
	}
	if topSessions <= 0 {
		topSessions = 3
	}
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return nil, nil
	}
	defer db.Close()

	if _, err := db.Exec(`
		CREATE VIRTUAL TABLE sessions USING fts5(body, tokenize='porter unicode61');
		CREATE VIRTUAL TABLE turns USING fts5(sid UNINDEXED, body, tokenize='porter unicode61');
	`); err != nil {
		return nil, nil
	}

	tx, err := db.Begin()
	if err != nil {
		return nil, nil
	}
	insSess, err := tx.Prepare(`INSERT INTO sessions(rowid, body) VALUES(?, ?)`)
	if err != nil {
		_ = tx.Rollback()
		return nil, nil
	}
	insTurn, err := tx.Prepare(`INSERT INTO turns(rowid, sid, body) VALUES(?, ?, ?)`)
	if err != nil {
		insSess.Close()
		_ = tx.Rollback()
		return nil, nil
	}

	var addrs [][2]int
	for sid, g := range groups {
		lines := make([]string, 0, len(g.Turns)+1)
		if g.Date != "" {
			lines = append(lines, g.Date)
		}
		for _, t := range g.Turns {
			row := len(addrs) + 1
			addrs = append(addrs, [2]int{t.Session, t.Message})
			txt := t.Role + " " + t.Body
			lines = append(lines, txt)
			if _, err := insTurn.Exec(row, sid, txt); err != nil {
				insSess.Close()
				insTurn.Close()
				_ = tx.Rollback()
				return nil, nil
			}
		}
		if _, err := insSess.Exec(sid+1, strings.Join(lines, "\n")); err != nil {
			insSess.Close()
			insTurn.Close()
			_ = tx.Rollback()
			return nil, nil
		}
	}
	insSess.Close()
	insTurn.Close()
	if err := tx.Commit(); err != nil {
		return nil, nil
	}

	var best []any
	sRows, err := db.Query(`SELECT rowid FROM sessions WHERE sessions MATCH ? ORDER BY bm25(sessions), rowid LIMIT ?`, q, topSessions)
	if err == nil {
		for sRows.Next() {
			var rid int
			if sRows.Scan(&rid) == nil && rid >= 1 {
				best = append(best, rid-1)
			}
		}
		sRows.Close()
	}

	fRows, err := db.Query(`SELECT rowid FROM turns WHERE turns MATCH ? ORDER BY bm25(turns), rowid`, q)
	if err == nil {
		for fRows.Next() {
			var rid int
			if fRows.Scan(&rid) == nil && rid >= 1 && rid <= len(addrs) {
				flat = append(flat, addrs[rid-1])
			}
		}
		fRows.Close()
	}

	if len(best) > 0 {
		ph := make([]string, len(best))
		args := make([]any, 0, len(best)+1)
		args = append(args, q)
		for i, b := range best {
			ph[i] = "?"
			args = append(args, b)
		}
		qSQL := `SELECT rowid FROM turns WHERE turns MATCH ? AND sid IN (` + strings.Join(ph, ",") + `) ORDER BY bm25(turns), rowid`
		rRows, err := db.Query(qSQL, args...)
		if err == nil {
			for rRows.Next() {
				var rid int
				if rRows.Scan(&rid) == nil && rid >= 1 && rid <= len(addrs) {
					routed = append(routed, addrs[rid-1])
				}
			}
			rRows.Close()
		}
	}
	return flat, routed
}

// InterleaveExcerptSources alternates primary atom candidates with secondary
// whole-turn candidates (up to limit), enforcing mutual non-overlap: a whole
// turn is accepted only if none of its atoms has been selected yet, and
// selecting a whole turn suppresses subsequent atoms of that turn.
func InterleaveExcerptSources(atoms, whole []ExcerptSource, limit int) []ExcerptSource {
	if limit <= 0 {
		limit = 24
	}
	opened := map[string]bool{}
	full := map[string]bool{}
	out := make([]ExcerptSource, 0, limit)
	ai, wi := 0, 0
	for len(out) < limit {
		prev := len(out)
		for ai < len(atoms) {
			cand := atoms[ai]
			ai++
			if !full[cand.Addr] {
				out = append(out, cand)
				opened[cand.Addr] = true
				break
			}
		}
		if len(out) == limit {
			break
		}
		for wi < len(whole) {
			cand := whole[wi]
			wi++
			if !opened[cand.Addr] {
				out = append(out, cand)
				full[cand.Addr] = true
				opened[cand.Addr] = true
				break
			}
		}
		if len(out) == prev {
			break
		}
	}
	return out
}

// episodeGap groups turns into conversational sessions when thread cards are
// absent (30-minute idle boundary, matching natural multi-session histories).
const episodeGap = 30 * time.Minute

// RouteEpisodeTurns implements the empirically validated two-stage session /
// thread candidate router from reports/2026-11-20-large-memory/fixed-window-results.md:
//
//  1. Group earlier turns into episodes by primary thread (when indexed) or
//     by 30-minute conversational session boundaries (fallback: 20-turn windows).
//  2. Build each episode's lexical bag over text/previews, card keywords,
//     author/speaker names, and ISO dates (YYYY-MM-DD).
//  3. Score episodes by IDF-weighted query-term overlap and pick the top
//     topEpisodes (default 3) episodes.
//  4. Rank turns inside those episodes and return up to maxTurns turn IDs so
//     the caller can interleave them with primary atom candidates before packing.
//
// Works in both full-turn mode and metadata-only lazy mode (when
// only metas + cards are in memory).
func RouteEpisodeTurns(turns []vault.Turn, metas []store.TurnMeta, cards map[string]vault.Card, query string, beforeSeq, topEpisodes, maxTurns int) []string {
	qw := ContentWords(query)
	// Also include raw lowercased short tokens (speaker names, YYYY-MM-DD dates)
	// so speaker and date queries match episodes cleanly.
	extraToks := map[string]bool{}
	for _, tok := range tokens(query) {
		low := strings.ToLower(tok.text)
		if len(low) >= 2 && !valueStop[low] {
			extraToks[low] = true
		}
	}
	if len(qw) == 0 && len(extraToks) == 0 {
		return nil
	}
	if topEpisodes <= 0 {
		topEpisodes = 3
	}
	if maxTurns <= 0 {
		maxTurns = 12
	}

	type turnStub struct {
		id        string
		seq       int
		sessionID string
		author    string
		created   time.Time
		text      string
	}
	var stubs []turnStub
	if len(metas) > 0 {
		for _, m := range metas {
			if beforeSeq > 0 && m.Seq >= beforeSeq {
				continue
			}
			txt := m.Preview + " " + strings.Join(m.TopTerms, " ")
			if c, ok := cards[m.ID]; ok {
				txt += " " + c.Summary + " " + strings.Join(c.Keywords, " ")
			}
			stubs = append(stubs, turnStub{id: m.ID, seq: m.Seq, sessionID: m.SessionID, author: m.Author, created: m.Created, text: txt})
		}
	} else {
		for _, t := range turns {
			if beforeSeq > 0 && t.Seq >= beforeSeq {
				continue
			}
			txt := t.Body
			if c, ok := cards[t.ID]; ok {
				txt += " " + c.Summary + " " + strings.Join(c.Keywords, " ")
			}
			stubs = append(stubs, turnStub{id: t.ID, seq: t.Seq, sessionID: t.SessionID, author: t.Author, created: t.Created, text: txt})
		}
	}
	if len(stubs) == 0 {
		return nil
	}
	sort.Slice(stubs, func(i, j int) bool { return stubs[i].seq < stubs[j].seq })

	// Group turns into episodes: primary thread if present, else temporal session.
	type episode struct {
		key   string
		turns []turnStub
		terms map[string]bool
		score float64
	}
	epIndex := map[string]int{}
	var episodes []*episode
	sessionIdx := 0
	var lastTime time.Time
	turnsInSess := 0

	addToEp := func(key string, st turnStub) {
		idx, ok := epIndex[key]
		if !ok {
			idx = len(episodes)
			epIndex[key] = idx
			episodes = append(episodes, &episode{key: key, terms: map[string]bool{}})
		}
		ep := episodes[idx]
		ep.turns = append(ep.turns, st)
		for w := range ContentWords(st.text) {
			ep.terms[w] = true
		}
		for _, tok := range tokens(st.text) {
			low := strings.ToLower(tok.text)
			if extraToks[low] {
				ep.terms[low] = true
			}
		}
		if st.author != "" {
			ep.terms[strings.ToLower(st.author)] = true
		}
		if !st.created.IsZero() {
			ep.terms[st.created.Format("2006-01-02")] = true
		}
	}

	for _, st := range stubs {
		if strings.TrimSpace(st.sessionID) != "" {
			addToEp("sess:"+strings.TrimSpace(st.sessionID), st)
			turnsInSess = 0
			lastTime = time.Time{}
			continue
		}
		if c, ok := cards[st.id]; ok && len(c.Threads) > 0 {
			addToEp("th:"+c.Threads[0], st)
			continue
		}
		newSess := false
		if turnsInSess == 0 {
			newSess = true
		} else if !lastTime.IsZero() && !st.created.IsZero() && st.created.Sub(lastTime) >= episodeGap {
			newSess = true
		} else if turnsInSess >= 20 {
			newSess = true
		}
		if newSess {
			sessionIdx++
			turnsInSess = 0
		}
		turnsInSess++
		if !st.created.IsZero() {
			lastTime = st.created
		}
		addToEp(fmt.Sprintf("sess:%d", sessionIdx), st)
	}
	if len(episodes) == 0 {
		return nil
	}

	// Primary path: Porter-stemmed SQLite FTS5 BM25 two-stage session routing
	// (matching docs/experiments/longmem/session_routing.py). Falls back to
	// in-memory IDF overlap only when query contains solely 2-char extra tokens.
	groups := make([]SessionGroupInput, len(episodes))
	idGrid := make([][]string, len(episodes))
	for ei, ep := range episodes {
		dateStr := ""
		if len(ep.turns) > 0 && !ep.turns[0].created.IsZero() {
			dateStr = ep.turns[0].created.Format("2006-01-02")
		}
		g := SessionGroupInput{Date: dateStr, Turns: make([]SessionTurnInput, len(ep.turns))}
		idGrid[ei] = make([]string, len(ep.turns))
		for ti, st := range ep.turns {
			role := st.author
			if role == "" {
				role = "turn"
			}
			g.Turns[ti] = SessionTurnInput{Session: ei, Message: ti, Role: role, Body: st.text}
			idGrid[ei][ti] = st.id
		}
		groups[ei] = g
	}
	if _, ftsRouted := RouteSessionsFTS(groups, query, topEpisodes); len(ftsRouted) > 0 {
		out := make([]string, 0, min(maxTurns, len(ftsRouted)))
		seen := map[string]bool{}
		for _, pair := range ftsRouted {
			s, m := pair[0], pair[1]
			if s >= 0 && s < len(idGrid) && m >= 0 && m < len(idGrid[s]) {
				id := idGrid[s][m]
				if !seen[id] {
					seen[id] = true
					out = append(out, id)
					if len(out) >= maxTurns {
						break
					}
				}
			}
		}
		if len(out) > 0 {
			return out
		}
	}

	// Fallback IDF over episodes (for 2-char initials/dates omitted by \w{3,}).
	allQuery := map[string]bool{}
	for w := range qw {
		allQuery[w] = true
	}
	for w := range extraToks {
		allQuery[w] = true
	}
	df := map[string]int{}
	for _, ep := range episodes {
		for w := range allQuery {
			if ep.terms[w] {
				df[w]++
			}
		}
	}
	idf := map[string]float64{}
	for w := range allQuery {
		idf[w] = 1 + math.Log(float64(1+len(episodes))/float64(1+df[w]))
	}
	for _, ep := range episodes {
		sc := 0.0
		for w, wt := range idf {
			if ep.terms[w] {
				sc += wt
			}
		}
		ep.score = sc
	}
	sort.SliceStable(episodes, func(i, j int) bool {
		if episodes[i].score != episodes[j].score {
			return episodes[i].score > episodes[j].score
		}
		return episodes[i].turns[len(episodes[i].turns)-1].seq > episodes[j].turns[len(episodes[j].turns)-1].seq
	})

	// Pull highest-scoring turns from the top episodes in round-robin order.
	type scoredTurn struct {
		id    string
		seq   int
		score float64
	}
	var perEp [][]scoredTurn
	for i := 0; i < len(episodes) && i < topEpisodes; i++ {
		if episodes[i].score <= 0 {
			break
		}
		var list []scoredTurn
		for _, st := range episodes[i].turns {
			tw := ContentWords(st.text)
			sc := 0.0
			for w, wt := range idf {
				if tw[w] || strings.Contains(strings.ToLower(st.text), w) {
					sc += wt
				}
			}
			if sc > 0 {
				list = append(list, scoredTurn{id: st.id, seq: st.seq, score: sc})
			}
		}
		sort.SliceStable(list, func(a, b int) bool {
			if list[a].score != list[b].score {
				return list[a].score > list[b].score
			}
			return list[a].seq > list[b].seq
		})
		if len(list) > 0 {
			perEp = append(perEp, list)
		}
	}

	var out []string
	seen := map[string]bool{}
	for pass := 0; len(out) < maxTurns; pass++ {
		added := false
		for _, list := range perEp {
			if pass < len(list) {
				id := list[pass].id
				if !seen[id] {
					seen[id] = true
					out = append(out, id)
					if len(out) >= maxTurns {
						break
					}
				}
				added = true
			}
		}
		if !added {
			break
		}
	}
	return out
}

// NeedsReplyWindow reports whether turn t looks like a question or split-Q&A
// anchor whose actual answer likely lives in the immediately following turn
// (seq+1). Pairing such anchors with their immediate reply closed 4/4 speaker-
// attribution and split-Q&A failures on LoCoMo while rejecting 4/4 speaker-
// swapped lures.
func NeedsReplyWindow(t vault.Turn) bool {
	body := strings.TrimSpace(t.Body)
	if body == "" || len(body) > 1200 {
		return false
	}
	// Find the last non-empty line.
	lines := strings.Split(body, "\n")
	last := ""
	for i := len(lines) - 1; i >= 0; i-- {
		if s := strings.TrimSpace(lines[i]); s != "" {
			last = s
			break
		}
	}
	if strings.HasSuffix(last, "?") {
		return true
	}
	// Short user prompts asking a question followed by a short parenthetical or quote.
	if t.Role == vault.RoleUser && strings.Contains(body, "?") && len(body) <= 320 {
		return true
	}
	return false
}
