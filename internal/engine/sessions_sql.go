package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/tommac/contextless/internal/packet"
	"github.com/tommac/contextless/internal/store"
	"github.com/tommac/contextless/internal/vault"
)

// SessionsListResult is returned by Tardigrade-style sessions_list calls.
type SessionsListResult struct {
	SnapshotSeq  int                    `json:"snapshot_seq"`
	SnapshotRoot string                 `json:"snapshot_root"`
	Total        int                    `json:"total"`
	Sessions     []store.SessionSummary `json:"sessions"`
}

// SessionsSearchResult is returned by Tardigrade-style sessions_search calls.
type SessionsSearchResult struct {
	Query        string                   `json:"query"`
	SessionID    string                   `json:"session_id,omitempty"`
	Scope        string                   `json:"scope"`
	SnapshotSeq  int                      `json:"snapshot_seq"`
	SnapshotRoot string                   `json:"snapshot_root"`
	Hits         []store.SessionSearchHit `json:"hits"`
}

// SessionReadTurn is one verbatim turn returned by sessions_read.
type SessionReadTurn struct {
	Seq       int              `json:"seq"`
	ID        string           `json:"id"`
	SessionID string           `json:"session_id"`
	Role      string           `json:"role"`
	Author    string           `json:"author,omitempty"`
	Created   string           `json:"created,omitempty"`
	BodySHA   string           `json:"body_sha"`
	Bytes     int              `json:"bytes"`
	Body      string           `json:"body"`
	Events    []store.EventRow `json:"events,omitempty"`
}

// SessionsReadResult is returned by Tardigrade-style sessions_read calls.
type SessionsReadResult struct {
	SessionID    string            `json:"session_id,omitempty"`
	SnapshotSeq  int               `json:"snapshot_seq"`
	SnapshotRoot string            `json:"snapshot_root"`
	FromSeq      int               `json:"from_seq"`
	ToSeq        int               `json:"to_seq"`
	HasMore      bool              `json:"has_more,omitempty"`
	NextSeq      int               `json:"next_seq,omitempty"`
	Turns        []SessionReadTurn `json:"turns"`
}

// EnsureTurnMetaIndexed backfills SQLite turn_meta rows from immutable turns/
// files when state.db was absent or incomplete (e.g. after git clone), ensuring
// SnapshotRoot, SessionsList, and -as-of cutoffs have zero read-boundary skew.
func (e *Engine) EnsureTurnMetaIndexed() error {
	if e.S == nil || e.S.ReadOnly {
		return nil
	}
	lastSeq, err := e.V.LastSeq()
	if err != nil || lastSeq == 0 {
		return err
	}
	if lastMeta, ok, merr := e.S.LastTurnMeta(); merr == nil && ok && lastMeta.Seq >= lastSeq {
		return nil
	}
	turns, err := e.V.Turns()
	if err != nil {
		return err
	}
	existing, _ := e.S.TurnMetaBefore(0)
	have := make(map[int]bool, len(existing))
	for _, m := range existing {
		have[m.Seq] = true
	}
	var batch []store.TurnMeta
	for _, t := range turns {
		if have[t.Seq] {
			continue
		}
		batch = append(batch, store.TurnMeta{
			Seq:       t.Seq,
			ID:        t.ID,
			SessionID: t.SessionID,
			Role:      t.Role,
			Author:    t.Author,
			ReplyTo:   t.ReplyTo,
			Created:   t.Created,
			BodySHA:   t.BodySHA,
			Bytes:     len(t.Body),
			Preview:   packet.PreviewLine(t),
			TopTerms:  packet.TopTerms(t.Body, 4),
			AtomCount: len(packet.AtomsOf(t)),
			PartCount: len(vault.Parts(t.Body)),
		})
	}
	if len(batch) == 0 {
		return nil
	}
	return e.S.BatchWrite(nil, nil, nil, batch, nil)
}

// EnsureEventsIndexed backfills SQLite events + events_fts if events/events.jsonl
// on disk has records not yet reflected in state.db (e.g., manual file drop).
func (e *Engine) EnsureEventsIndexed() error {
	if e.S == nil || e.S.ReadOnly {
		return nil
	}
	evs, err := e.V.Events()
	if err != nil || len(evs) == 0 {
		return err
	}
	if e.S.EventCount(0) >= len(evs) {
		return nil
	}
	rows := make([]store.EventRow, 0, len(evs))
	for _, ev := range evs {
		ec, hasExit := 0, false
		if ev.ExitCode != nil {
			ec, hasExit = *ev.ExitCode, true
		}
		rows = append(rows, store.EventRow{
			Seq:       ev.Seq,
			ID:        ev.ID,
			SessionID: ev.SessionID,
			TurnSeq:   ev.TurnSeq,
			TurnID:    ev.TurnID,
			Kind:      ev.Kind,
			ToolName:  ev.ToolName,
			CallID:    ev.CallID,
			ExitCode:  ec,
			HasExit:   hasExit,
			Timestamp: ev.Timestamp,
			Bytes:     ev.Bytes,
			BodySHA:   ev.BodySHA,
			Content:   ev.Content,
		})
	}
	return e.S.BatchWriteEvents(rows)
}

func (e *Engine) resolveCutoff(asOfSeq int) (int, string) {
	lastSeq, _ := e.V.LastSeq()
	maxSeq := lastSeq
	if asOfSeq > 0 && asOfSeq < maxSeq {
		maxSeq = asOfSeq
	}
	snapRoot := ""
	if e.S != nil {
		if sq, r, err := e.S.SnapshotRoot(maxSeq); err == nil {
			if sq > 0 {
				maxSeq = sq
			}
			snapRoot = r
		}
	}
	return maxSeq, snapRoot
}

func computeSnapshotLedgerSig(facts []vault.Fact, decs []vault.Decision, notes []vault.Note, cards map[string]vault.Card, edgeCount int) string {
	h := sha256.New()
	writeField := func(s string) {
		h.Write([]byte(s))
		h.Write([]byte{0})
	}
	writeField(strconv.Itoa(edgeCount))
	for _, f := range facts {
		writeField("F")
		writeField(f.ID)
		writeField(f.Source)
		writeField(f.Status)
		writeField(f.Statement)
		writeField(f.Quote)
		writeField(strings.Join(f.Supersedes, ","))
	}
	for _, d := range decs {
		writeField("D")
		writeField(d.ID)
		writeField(d.Source)
		writeField(d.Status)
		writeField(d.Statement)
		writeField(d.Quote)
		writeField(strings.Join(d.Supersedes, ","))
	}
	for _, n := range notes {
		writeField("N")
		writeField(n.ID)
		writeField(n.Kind)
		writeField(strconv.Itoa(n.Seq))
		writeField(strconv.Itoa(n.Last))
		writeField(n.Title)
		writeField(strings.Join(n.Topics, ","))
		writeField(strconv.Itoa(len(n.Evidence)))
	}
	if len(cards) > 0 {
		cids := make([]string, 0, len(cards))
		for id := range cards {
			cids = append(cids, id)
		}
		sort.Strings(cids)
		for _, id := range cids {
			c := cards[id]
			writeField("C")
			writeField(id)
			writeField(c.BodySHA)
			writeField(c.Summary)
			writeField(strings.Join(c.Threads, ","))
			writeField(strings.Join(c.Mentions, ","))
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// ensureSnapshotDBLocked builds or reuses a cached read-only in-memory SQLite
// + FTS5 projection strictly bounded to turns/events/facts <= maxSeq.
// Caller MUST hold e.sqlMu.
func (e *Engine) ensureSnapshotDBLocked(asOfSeq int) (*store.SnapshotDB, error) {
	if asOfSeq < 0 {
		return nil, fmt.Errorf("snapshot: -as-of sequence must be >= 0 (got %d)", asOfSeq)
	}
	_ = e.EnsureTurnMetaIndexed()
	_ = e.EnsureViewsIndexed()
	_ = e.EnsureEventsIndexed()

	maxSeq, snapRoot := e.resolveCutoff(asOfSeq)
	evCount := 0
	edgeCount := 0
	if e.S != nil {
		evCount = e.S.EventCount(maxSeq)
		_ = e.S.DB.QueryRow(`SELECT COUNT(*) FROM edges`).Scan(&edgeCount)
	}
	allFacts := e.V.Facts()
	allDecs := e.V.Decisions()
	allNotes := e.V.Notes()
	cards := e.V.Cards()
	ledgerSig := computeSnapshotLedgerSig(allFacts, allDecs, allNotes, cards, edgeCount)
	if e.sqlSnap != nil && e.sqlSnap.MaxSeq == maxSeq && e.sqlSnap.SnapshotRoot == snapRoot && e.sqlSnap.EventCount == evCount && e.sqlSnap.LedgerSig == ledgerSig {
		return e.sqlSnap, nil
	}

	turns, err := e.V.Turns()
	if err != nil {
		return nil, err
	}

	var keptTurns []vault.Turn
	metas := make([]store.TurnMeta, 0, len(turns))
	for _, t := range turns {
		if maxSeq > 0 && t.Seq > maxSeq {
			break
		}
		keptTurns = append(keptTurns, t)
		metas = append(metas, store.TurnMeta{
			Seq:       t.Seq,
			ID:        t.ID,
			SessionID: t.SessionID,
			Role:      t.Role,
			Author:    t.Author,
			ReplyTo:   t.ReplyTo,
			Created:   t.Created,
			BodySHA:   t.BodySHA,
			Bytes:     len(t.Body),
			Preview:   packet.PreviewLine(t),
			TopTerms:  packet.TopTerms(t.Body, 4),
		})
	}
	seqToSess, explicit := store.EffectiveTurnSessions(metas)

	// Build point-in-time sessions summary directly from metas + events <= maxSeq.
	var evRows []store.EventRow
	if e.S != nil {
		evRows, _ = e.S.EventsBefore(maxSeq + 1)
	}
	if len(evRows) == 0 {
		if diskEvs, derr := e.V.Events(); derr == nil {
			for _, ev := range diskEvs {
				if maxSeq > 0 && ev.TurnSeq > maxSeq {
					continue
				}
				ec, hasExit := 0, false
				if ev.ExitCode != nil {
					ec, hasExit = *ev.ExitCode, true
				}
				evRows = append(evRows, store.EventRow{
					Seq: ev.Seq, ID: ev.ID, SessionID: ev.SessionID, TurnSeq: ev.TurnSeq,
					TurnID: ev.TurnID, Kind: ev.Kind, ToolName: ev.ToolName, CallID: ev.CallID,
					ExitCode: ec, HasExit: hasExit, Timestamp: ev.Timestamp, Bytes: ev.Bytes,
					BodySHA: ev.BodySHA, Content: ev.Content,
				})
			}
		}
	}
	for i := range evRows {
		if strings.TrimSpace(evRows[i].SessionID) == "" {
			evRows[i].SessionID = seqToSess[evRows[i].TurnSeq]
		}
	}

	sessByID := map[string]*store.SessionSummary{}
	var sessOrder []string
	sessTerms := map[string]map[string]int{}
	for _, m := range metas {
		sid := seqToSess[m.Seq]
		sum, ok := sessByID[sid]
		if !ok {
			kind := "temporal"
			if explicit[sid] {
				kind = "explicit"
			}
			sum = &store.SessionSummary{
				SessionID: sid, Kind: kind, FirstSeq: m.Seq, LastSeq: m.Seq,
				FirstTurn: m.ID, LastTurn: m.ID, Preview: m.Preview,
			}
			if !m.Created.IsZero() {
				sum.StartedAt = m.Created.UTC().Format(time.RFC3339)
			}
			sessByID[sid] = sum
			sessOrder = append(sessOrder, sid)
			sessTerms[sid] = map[string]int{}
		}
		if m.Seq > sum.LastSeq {
			sum.LastSeq = m.Seq
			sum.LastTurn = m.ID
		}
		if !m.Created.IsZero() {
			ts := m.Created.UTC().Format(time.RFC3339)
			if sum.StartedAt == "" || ts < sum.StartedAt {
				sum.StartedAt = ts
			}
			if sum.EndedAt == "" || ts > sum.EndedAt {
				sum.EndedAt = ts
			}
		}
		sum.TurnCount++
		sum.TotalBytes += m.Bytes
		for _, tok := range m.TopTerms {
			if tok != "" {
				sessTerms[sid][tok]++
			}
		}
	}
	for _, ev := range evRows {
		if sum, ok := sessByID[ev.SessionID]; ok {
			sum.EventCount++
			sum.TotalBytes += ev.Bytes
		}
	}
	sessions := make([]store.SessionSummary, 0, len(sessOrder))
	for _, sid := range sessOrder {
		sum := sessByID[sid]
		type kv struct {
			k string
			n int
		}
		var list []kv
		for k, n := range sessTerms[sid] {
			list = append(list, kv{k, n})
		}
		sort.Slice(list, func(i, j int) bool {
			if list[i].n != list[j].n {
				return list[i].n > list[j].n
			}
			return list[i].k < list[j].k
		})
		for i := 0; i < len(list) && i < 6; i++ {
			sum.TopTerms = append(sum.TopTerms, list[i].k)
		}
		sessions = append(sessions, *sum)
	}

	visibleIDs := map[string]bool{}
	turnRows := make([]store.SnapshotTurnRow, 0, len(keptTurns))
	var atomRows []store.SnapshotAtomRow
	for _, t := range keptTurns {
		visibleIDs[t.ID] = true
		sid := seqToSess[t.Seq]
		created := ""
		if !t.Created.IsZero() {
			created = t.Created.UTC().Format(time.RFC3339)
		}
		var cPtr *vault.Card
		if c, ok := cards[t.ID]; ok && c.BodySHA == t.BodySHA {
			cc := c
			cPtr = &cc
		}
		ct := cardText(cPtr)
		atoms := packet.AtomsOf(t)
		turnRows = append(turnRows, store.SnapshotTurnRow{
			Seq:       t.Seq,
			ID:        t.ID,
			SessionID: sid,
			Role:      t.Role,
			Author:    t.Author,
			ReplyTo:   t.ReplyTo,
			Created:   created,
			Bytes:     len(t.Body),
			AtomCount: len(atoms),
			Preview:   packet.PreviewLine(t),
			TopTerms:  strings.Join(packet.TopTerms(t.Body, 4), ", "),
			BodySHA:   t.BodySHA,
			Body:      t.Body,
		})
		for _, a := range atoms {
			txt := a.Text(t.Body)
			atomRows = append(atomRows, store.SnapshotAtomRow{
				ID:        a.ID(),
				TurnID:    t.ID,
				TurnSeq:   t.Seq,
				AtomK:     a.K,
				SessionID: sid,
				Role:      t.Role,
				Bytes:     len(txt),
				Text:      txt,
				Card:      ct,
			})
		}
	}

	var kvHistory []store.KeyStateRow
	if e.S != nil {
		kvHistory, _ = e.S.AllKeyHistoryAsOf(maxSeq)
	}

	// Point-in-time facts & decisions at maxSeq.
	factVisible := func(source string) (int, bool) {
		if strings.TrimSpace(source) == "" {
			return 0, true
		}
		sq, ok := vault.SourceSeq(source)
		if !ok {
			return 0, false
		}
		if maxSeq > 0 && sq > maxSeq {
			return sq, false
		}
		return sq, true
	}
	supFact := map[string]bool{}
	for _, f := range allFacts {
		if _, ok := factVisible(f.Source); !ok {
			continue
		}
		for _, old := range f.Supersedes {
			supFact[old] = true
		}
	}
	var factRows []store.SnapshotLedgerRow
	for _, f := range allFacts {
		sq, ok := factVisible(f.Source)
		if !ok {
			continue
		}
		visibleIDs[f.ID] = true
		st := f.Status
		if st == "" {
			st = "active"
		}
		if maxSeq > 0 && st != "retracted" {
			if supFact[f.ID] {
				st = "superseded"
			} else if st == "superseded" {
				st = "active"
			}
		}
		factRows = append(factRows, store.SnapshotLedgerRow{
			ID: f.ID, TurnSeq: sq, Source: f.Source, Status: st,
			Statement: f.Statement, Quote: f.Quote, Supersedes: strings.Join(f.Supersedes, ", "),
		})
	}

	supDec := map[string]bool{}
	for _, d := range allDecs {
		if _, ok := factVisible(d.Source); !ok {
			continue
		}
		for _, old := range d.Supersedes {
			supDec[old] = true
		}
	}
	var decRows []store.SnapshotLedgerRow
	for _, d := range allDecs {
		sq, ok := factVisible(d.Source)
		if !ok {
			continue
		}
		visibleIDs[d.ID] = true
		st := d.Status
		if st == "" {
			st = "active"
		}
		if maxSeq > 0 && st != "retracted" {
			if supDec[d.ID] {
				st = "superseded"
			} else if st == "superseded" {
				st = "active"
			}
		}
		decRows = append(decRows, store.SnapshotLedgerRow{
			ID: d.ID, TurnSeq: sq, Source: d.Source, Status: st,
			Statement: d.Statement, Quote: d.Quote, Supersedes: strings.Join(d.Supersedes, ", "),
		})
	}

	turnSHA := map[string]string{}
	for _, t := range keptTurns {
		turnSHA[t.ID] = t.BodySHA
	}
	usableNotes, _ := packet.UsableNotes(allNotes, maxSeq+1, func(turn, sha string) bool {
		return turnSHA[turn] != "" && turnSHA[turn] == sha
	})
	noteRows := make([]store.SnapshotNoteRow, 0, len(usableNotes))
	for _, n := range usableNotes {
		visibleIDs[n.ID] = true
		noteRows = append(noteRows, store.SnapshotNoteRow{
			ID:       n.ID,
			Kind:     n.Kind,
			Topics:   strings.Join(n.Topics, ", "),
			FirstSeq: n.Seq,
			LastSeq:  n.Last,
			Spans:    strings.Join(n.Atoms(), ", "),
			Title:    n.Title,
		})
	}

	var edgeRows []store.SnapshotEdgeRow
	if e.S != nil {
		edgeRows, _ = e.S.AllEdgesVisible(visibleIDs)
	}

	snap, err := store.OpenSnapshotDB(store.SnapshotBuildInput{
		MaxSeq:       maxSeq,
		SnapshotRoot: snapRoot,
		Sessions:     sessions,
		Turns:        turnRows,
		Atoms:        atomRows,
		Events:       evRows,
		KeyHistory:   kvHistory,
		Facts:        factRows,
		Decisions:    decRows,
		Notes:        noteRows,
		Edges:        edgeRows,
	})
	if err != nil {
		return nil, err
	}
	snap.LedgerSig = ledgerSig
	if e.sqlSnap != nil {
		_ = e.sqlSnap.Close()
	}
	e.sqlSnap = snap
	return snap, nil
}

// RunSnapshotSQL executes a single validated read-only SQL/FTS5 query inside a
// snapshot-isolated in-memory SQLite database capped at asOfSeq (0 = latest).
func (e *Engine) RunSnapshotSQL(ctx context.Context, sqlQuery string, asOfSeq, maxRows int) (store.SQLResult, error) {
	e.sqlMu.Lock()
	defer e.sqlMu.Unlock()
	snap, err := e.ensureSnapshotDBLocked(asOfSeq)
	if err != nil {
		return store.SQLResult{}, err
	}
	return snap.Query(ctx, sqlQuery, store.SQLQueryOptions{MaxRows: maxRows})
}

// SessionsList returns the chronological L1 session directory up to asOfSeq.
func (e *Engine) SessionsList(asOfSeq, limit int) (SessionsListResult, error) {
	if asOfSeq < 0 {
		return SessionsListResult{}, fmt.Errorf("sessions_list: -as-of sequence must be >= 0 (got %d)", asOfSeq)
	}
	_ = e.EnsureTurnMetaIndexed()
	_ = e.EnsureEventsIndexed()
	maxSeq, snapRoot := e.resolveCutoff(asOfSeq)
	var list []store.SessionSummary
	if e.S != nil {
		var err error
		list, err = e.S.ListSessions(maxSeq)
		if err != nil {
			return SessionsListResult{}, err
		}
	}
	total := len(list)
	if limit > 0 && len(list) > limit {
		list = list[len(list)-limit:]
	}
	return SessionsListResult{
		SnapshotSeq:  maxSeq,
		SnapshotRoot: snapRoot,
		Total:        total,
		Sessions:     list,
	}, nil
}

// SessionsSearch executes Porter-stemmed SQLite FTS5 BM25 search across prose
// paragraph atoms and raw L2 tool/command events inside the snapshot DB.
func (e *Engine) SessionsSearch(ctx context.Context, query, sessionID, scope string, asOfSeq, limit int) (SessionsSearchResult, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return SessionsSearchResult{}, fmt.Errorf("sessions_search: query is required")
	}
	if limit <= 0 {
		limit = 12
	}
	if limit > 60 {
		limit = 60
	}
	scope = strings.ToLower(strings.TrimSpace(scope))
	if scope == "" {
		scope = "all"
	}
	sessionID = strings.TrimSpace(sessionID)

	e.sqlMu.Lock()
	defer e.sqlMu.Unlock()
	snap, err := e.ensureSnapshotDBLocked(asOfSeq)
	if err != nil {
		return SessionsSearchResult{}, err
	}

	out := SessionsSearchResult{
		Query:        q,
		SessionID:    sessionID,
		Scope:        scope,
		SnapshotSeq:  snap.MaxSeq,
		SnapshotRoot: snap.SnapshotRoot,
	}

	var atomHits, eventHits []store.SessionSearchHit
	if scope == "all" || scope == "turns" || scope == "atoms" {
		mq := store.SafeFTSQuery(snap.DB, "atoms_fts", q)
		if mq != "" {
			sqlQ := `SELECT a.id, a.turn_id, a.turn_seq, a.session_id, a.role, -bm25(atoms_fts), snippet(atoms_fts, 3, '[', ']', '…', 24)
				FROM atoms_fts JOIN atoms a ON a.id = atoms_fts.id WHERE atoms_fts MATCH ?`
			args := []any{mq}
			if sessionID != "" {
				sqlQ += ` AND a.session_id = ?`
				args = append(args, sessionID)
			}
			sqlQ += ` ORDER BY bm25(atoms_fts), a.turn_seq DESC LIMIT ?`
			args = append(args, limit)
			rows, qerr := snap.DB.QueryContext(ctx, sqlQ, args...)
			if qerr == nil {
				for rows.Next() {
					var h store.SessionSearchHit
					if rows.Scan(&h.ID, &h.TurnID, &h.TurnSeq, &h.SessionID, &h.Kind, &h.Score, &h.Snippet) == nil {
						h.Source = "turn_atom"
						atomHits = append(atomHits, h)
					}
				}
				rows.Close()
			}
		}
	}

	if scope == "all" || scope == "events" || scope == "tools" {
		mq := store.SafeFTSQuery(snap.DB, "events_fts", q)
		if mq != "" {
			sqlQ := `SELECT ev.id, ev.turn_id, ev.turn_seq, ev.session_id, ev.kind, ev.tool_name, -bm25(events_fts), snippet(events_fts, 5, '[', ']', '…', 24)
				FROM events_fts JOIN events ev ON ev.seq = events_fts.rowid WHERE events_fts MATCH ?`
			args := []any{mq}
			if sessionID != "" {
				sqlQ += ` AND ev.session_id = ?`
				args = append(args, sessionID)
			}
			sqlQ += ` ORDER BY bm25(events_fts), ev.seq DESC LIMIT ?`
			args = append(args, limit)
			rows, qerr := snap.DB.QueryContext(ctx, sqlQ, args...)
			if qerr == nil {
				for rows.Next() {
					var h store.SessionSearchHit
					if rows.Scan(&h.ID, &h.TurnID, &h.TurnSeq, &h.SessionID, &h.Kind, &h.ToolName, &h.Score, &h.Snippet) == nil {
						h.Source = "tool_event"
						eventHits = append(eventHits, h)
					}
				}
				rows.Close()
			}
		}
	}

	// When both prose atoms and raw tool events match (which have very different
	// corpus sizes N and therefore uncalibrated raw IDF scales), calibrate scores
	// via within-table peak normalization + RRF rank so #1 tool events compete
	// fairly with #1 prose atoms.
	if len(atomHits) > 0 && len(eventHits) > 0 {
		maxA := max(atomHits[0].Score, 1e-6)
		for i := range atomHits {
			atomHits[i].Score = 10.0/float64(10+i+1) + 2.0*(atomHits[i].Score/maxA)
		}
		maxE := max(eventHits[0].Score, 1e-6)
		for i := range eventHits {
			eventHits[i].Score = 10.0/float64(10+i+1) + 2.0*(eventHits[i].Score/maxE)
		}
	}
	out.Hits = append(out.Hits, atomHits...)
	out.Hits = append(out.Hits, eventHits...)

	sort.SliceStable(out.Hits, func(i, j int) bool {
		if out.Hits[i].Score != out.Hits[j].Score {
			return out.Hits[i].Score > out.Hits[j].Score
		}
		return out.Hits[i].TurnSeq > out.Hits[j].TurnSeq
	})
	if len(out.Hits) > limit {
		out.Hits = out.Hits[:limit]
	}
	return out, nil
}

// SessionsRead pulls an exact, SHA-verified window of verbatim turns (and
// optional raw tool events) from a targeted session or sequence range <= asOfSeq.
func (e *Engine) SessionsRead(sessionID string, fromSeq, toSeq, asOfSeq, maxTurns, maxBytes int, includeEvents bool) (SessionsReadResult, error) {
	if asOfSeq < 0 {
		return SessionsReadResult{}, fmt.Errorf("sessions_read: -as-of sequence must be >= 0 (got %d)", asOfSeq)
	}
	_ = e.EnsureTurnMetaIndexed()
	_ = e.EnsureEventsIndexed()
	maxSeq, snapRoot := e.resolveCutoff(asOfSeq)
	sessionID = strings.TrimSpace(sessionID)
	if maxTurns <= 0 {
		maxTurns = 12
	}
	if maxTurns > 100 {
		maxTurns = 100
	}
	if maxBytes <= 0 {
		maxBytes = 24000
	}
	if maxBytes > 120000 {
		maxBytes = 120000
	}

	var metas []store.TurnMeta
	if e.S != nil {
		metas, _ = e.S.TurnMetaBefore(maxSeq + 1)
	}
	if len(metas) == 0 {
		turns, err := e.V.Turns()
		if err != nil {
			return SessionsReadResult{}, err
		}
		for _, t := range turns {
			if maxSeq > 0 && t.Seq > maxSeq {
				break
			}
			metas = append(metas, store.TurnMeta{Seq: t.Seq, ID: t.ID, SessionID: t.SessionID, Created: t.Created})
		}
	}
	seqToSess, _ := store.EffectiveTurnSessions(metas)

	var evByTurn map[int][]store.EventRow
	if includeEvents {
		evByTurn = map[int][]store.EventRow{}
		var evs []store.EventRow
		if e.S != nil {
			evs, _ = e.S.EventsBefore(maxSeq + 1)
		}
		for _, ev := range evs {
			if strings.TrimSpace(ev.SessionID) == "" {
				ev.SessionID = seqToSess[ev.TurnSeq]
			}
			if sessionID != "" && ev.SessionID != sessionID {
				continue
			}
			evByTurn[ev.TurnSeq] = append(evByTurn[ev.TurnSeq], ev)
		}
	}

	var candSeqs []int
	for _, m := range metas {
		sid := seqToSess[m.Seq]
		if sessionID != "" && sid != sessionID {
			continue
		}
		if fromSeq > 0 && m.Seq < fromSeq {
			continue
		}
		if toSeq > 0 && m.Seq > toSeq {
			continue
		}
		candSeqs = append(candSeqs, m.Seq)
	}
	if len(candSeqs) == 0 && sessionID != "" {
		return SessionsReadResult{}, fmt.Errorf("sessions_read: no turns found for session %q at snapshot <= t%06d", sessionID, maxSeq)
	}

	out := SessionsReadResult{
		SessionID:    sessionID,
		SnapshotSeq:  maxSeq,
		SnapshotRoot: snapRoot,
	}
	usedBytes := 0
	for i, sq := range candSeqs {
		if len(out.Turns) >= maxTurns {
			out.HasMore = true
			out.NextSeq = sq
			break
		}
		t, err := e.V.Turn(vault.TurnID(sq))
		if err != nil {
			return out, err
		}
		cost := len(t.Body)
		if includeEvents {
			for _, ev := range evByTurn[sq] {
				cost += len(ev.Content)
			}
		}
		if i > 0 && usedBytes+cost > maxBytes {
			out.HasMore = true
			out.NextSeq = sq
			break
		}
		usedBytes += cost
		created := ""
		if !t.Created.IsZero() {
			created = t.Created.UTC().Format(time.RFC3339)
		}
		rt := SessionReadTurn{
			Seq:       t.Seq,
			ID:        t.ID,
			SessionID: seqToSess[t.Seq],
			Role:      t.Role,
			Author:    t.Author,
			Created:   created,
			BodySHA:   t.BodySHA,
			Bytes:     len(t.Body),
			Body:      t.Body,
		}
		if includeEvents {
			rt.Events = evByTurn[sq]
		}
		if out.FromSeq == 0 {
			out.FromSeq = sq
		}
		out.ToSeq = sq
		out.Turns = append(out.Turns, rt)
	}
	return out, nil
}

// parseSessionReadTarget parses "sess-id", "sess-id:10-20", or "10-20" for the
// sessions_read recall_op.
func parseSessionReadTarget(target string, after int) (sessionID string, fromSeq, toSeq int) {
	raw := strings.TrimSpace(target)
	if after > 0 {
		fromSeq = after
	}
	parseRange := func(s string) (int, int, bool) {
		s = strings.TrimSpace(s)
		if a, b, ok := strings.Cut(s, "-"); ok {
			lo, err1 := strconv.Atoi(strings.TrimPrefix(strings.TrimSpace(a), "t"))
			hi, err2 := strconv.Atoi(strings.TrimPrefix(strings.TrimSpace(b), "t"))
			if err1 == nil && err2 == nil && lo > 0 && hi >= lo {
				return lo, hi, true
			}
		}
		if single, err := strconv.Atoi(strings.TrimPrefix(s, "t")); err == nil && single > 0 {
			return single, single, true
		}
		return 0, 0, false
	}
	if lo, hi, ok := parseRange(raw); ok {
		if fromSeq < lo {
			fromSeq = lo
		}
		return "", fromSeq, hi
	}
	if idx := strings.LastIndexByte(raw, ':'); idx > 0 {
		if lo, hi, ok := parseRange(raw[idx+1:]); ok {
			if fromSeq < lo {
				fromSeq = lo
			}
			return strings.TrimSpace(raw[:idx]), fromSeq, hi
		}
	}
	return raw, fromSeq, 0
}
