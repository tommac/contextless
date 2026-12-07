package store

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// EventRow mirrors vault.Event inside SQLite without coupling store to vault.
type EventRow struct {
	Seq       int    `json:"seq"`
	ID        string `json:"id"`
	SessionID string `json:"session_id,omitempty"`
	TurnSeq   int    `json:"turn_seq"`
	TurnID    string `json:"turn_id"`
	Kind      string `json:"kind"`
	ToolName  string `json:"tool_name,omitempty"`
	CallID    string `json:"call_id,omitempty"`
	ExitCode  int    `json:"exit_code,omitempty"`
	HasExit   bool   `json:"has_exit,omitempty"`
	Timestamp string `json:"timestamp,omitempty"`
	Bytes     int    `json:"bytes"`
	BodySHA   string `json:"body_sha"`
	Content   string `json:"content"`
}

// SessionSummary describes one explicit or inferred conversational session up
// to a given turn cutoff (L1 session directory for sessions_list / SQL).
type SessionSummary struct {
	SessionID  string   `json:"session_id"`
	Kind       string   `json:"kind"` // explicit | temporal
	StartedAt  string   `json:"started_at,omitempty"`
	EndedAt    string   `json:"ended_at,omitempty"`
	FirstSeq   int      `json:"first_seq"`
	LastSeq    int      `json:"last_seq"`
	FirstTurn  string   `json:"first_turn"`
	LastTurn   string   `json:"last_turn"`
	TurnCount  int      `json:"turn_count"`
	EventCount int      `json:"event_count"`
	TotalBytes int      `json:"total_bytes"`
	Preview    string   `json:"preview,omitempty"`
	TopTerms   []string `json:"top_terms,omitempty"`
}

// SessionSearchHit is one ranked match returned by SearchSessionsFTS across
// both prose atoms and raw tool/command events.
type SessionSearchHit struct {
	Source    string  `json:"source"` // turn_atom | tool_event
	ID        string  `json:"id"`     // t000012#a2 or ev-000004
	TurnID    string  `json:"turn_id"`
	TurnSeq   int     `json:"turn_seq"`
	SessionID string  `json:"session_id"`
	Kind      string  `json:"kind,omitempty"`
	ToolName  string  `json:"tool_name,omitempty"`
	Score     float64 `json:"score"`
	Snippet   string  `json:"snippet"`
}

const temporalSessionGap = 30 * time.Minute

// BatchWriteEvents upserts raw L2 events and their Porter-stemmed FTS5 index
// rows in a single SQLite transaction.
func (s *Store) BatchWriteEvents(events []EventRow) error {
	if len(events) == 0 {
		return nil
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	insEv, err := tx.Prepare(`INSERT INTO events(seq,id,session_id,turn_seq,turn_id,kind,tool_name,call_id,exit_code,has_exit,timestamp,bytes,body_sha,content)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(seq) DO UPDATE SET id=excluded.id, session_id=excluded.session_id, turn_seq=excluded.turn_seq,
		turn_id=excluded.turn_id, kind=excluded.kind, tool_name=excluded.tool_name, call_id=excluded.call_id,
		exit_code=excluded.exit_code, has_exit=excluded.has_exit, timestamp=excluded.timestamp,
		bytes=excluded.bytes, body_sha=excluded.body_sha, content=excluded.content`)
	if err != nil {
		return err
	}
	defer insEv.Close()

	delFTS, err := tx.Prepare(`DELETE FROM events_fts WHERE rowid=?`)
	if err != nil {
		return err
	}
	defer delFTS.Close()

	insFTS, err := tx.Prepare(`INSERT INTO events_fts(rowid,id,session_id,turn_id,kind,tool_name,content) VALUES(?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer insFTS.Close()

	for _, ev := range events {
		hasExit := 0
		if ev.HasExit {
			hasExit = 1
		}
		if _, err := insEv.Exec(ev.Seq, ev.ID, ev.SessionID, ev.TurnSeq, ev.TurnID, ev.Kind, ev.ToolName, ev.CallID, ev.ExitCode, hasExit, ev.Timestamp, ev.Bytes, ev.BodySHA, ev.Content); err != nil {
			return err
		}
		if _, err := delFTS.Exec(ev.Seq); err != nil {
			return err
		}
		if _, err := insFTS.Exec(ev.Seq, ev.ID, ev.SessionID, ev.TurnID, ev.Kind, ev.ToolName, ev.Content); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// EventsBefore returns raw events whose parent turn_seq is strictly before
// beforeSeq (or all events when beforeSeq <= 0), ordered by event seq.
func (s *Store) EventsBefore(beforeSeq int) ([]EventRow, error) {
	q := `SELECT seq,id,session_id,turn_seq,turn_id,kind,tool_name,call_id,exit_code,has_exit,timestamp,bytes,body_sha,content FROM events`
	var args []any
	if beforeSeq > 0 {
		q += ` WHERE turn_seq < ?`
		args = append(args, beforeSeq)
	}
	q += ` ORDER BY seq ASC`
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EventRow
	for rows.Next() {
		var r EventRow
		var hasExit int
		if err := rows.Scan(&r.Seq, &r.ID, &r.SessionID, &r.TurnSeq, &r.TurnID, &r.Kind, &r.ToolName, &r.CallID, &r.ExitCode, &hasExit, &r.Timestamp, &r.Bytes, &r.BodySHA, &r.Content); err != nil {
			return nil, err
		}
		r.HasExit = hasExit != 0
		out = append(out, r)
	}
	return out, rows.Err()
}

// EventCount returns total indexed raw events with turn_seq <= maxSeq (0 = all).
func (s *Store) EventCount(maxSeq int) int {
	var n int
	if maxSeq > 0 {
		_ = s.DB.QueryRow(`SELECT count(*) FROM events WHERE turn_seq <= ?`, maxSeq).Scan(&n)
	} else {
		_ = s.DB.QueryRow(`SELECT count(*) FROM events`).Scan(&n)
	}
	return n
}

// SearchEventsFTS runs a Porter-stemmed FTS5 BM25 query over raw L2 tool,
// command, and error events strictly before beforeSeq (0 = all).
func (s *Store) SearchEventsFTS(query string, beforeSeq, limit int) ([]EventRow, error) {
	mq := matchQuery(query)
	if mq == "" || limit <= 0 {
		return nil, nil
	}
	q := `SELECT ev.seq,ev.id,ev.session_id,ev.turn_seq,ev.turn_id,ev.kind,ev.tool_name,ev.call_id,ev.exit_code,ev.has_exit,ev.timestamp,ev.bytes,ev.body_sha,ev.content
		FROM events_fts JOIN events ev ON ev.seq = events_fts.rowid WHERE events_fts MATCH ?`
	args := []any{mq}
	if beforeSeq > 0 {
		q += ` AND ev.turn_seq < ?`
		args = append(args, beforeSeq)
	}
	q += ` ORDER BY bm25(events_fts), CASE WHEN ev.kind='error' THEN 0 ELSE 1 END, ev.seq DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EventRow
	for rows.Next() {
		var r EventRow
		var hasExit int
		if err := rows.Scan(&r.Seq, &r.ID, &r.SessionID, &r.TurnSeq, &r.TurnID, &r.Kind, &r.ToolName, &r.CallID, &r.ExitCode, &hasExit, &r.Timestamp, &r.Bytes, &r.BodySHA, &r.Content); err != nil {
			return nil, err
		}
		r.HasExit = hasExit != 0
		out = append(out, r)
	}
	return out, rows.Err()
}

// EffectiveTurnSessions maps every turn seq (< beforeSeq, or all when <= 0)
// to either its explicit SessionID or a deterministic temporal episode ID
// (ep-0001, ep-0002, ...) cut at 30-minute idle boundaries. This ensures
// sessions_list, sessions_read, and SQL queries work uniformly on both
// multi-file synced transcripts and single-stream chat histories.
func EffectiveTurnSessions(metas []TurnMeta) (seqToSession map[int]string, explicit map[string]bool) {
	seqToSession = make(map[int]string, len(metas))
	explicit = map[string]bool{}
	epIdx := 0
	var lastTime time.Time
	inEp := 0
	for _, m := range metas {
		if s := strings.TrimSpace(m.SessionID); s != "" {
			seqToSession[m.Seq] = s
			explicit[s] = true
			inEp = 0
			lastTime = time.Time{}
			continue
		}
		newEp := false
		if inEp == 0 {
			newEp = true
		} else if !lastTime.IsZero() && !m.Created.IsZero() && m.Created.Sub(lastTime) >= temporalSessionGap {
			newEp = true
		} else if lastTime.IsZero() && inEp >= 20 {
			newEp = true
		}
		if newEp {
			epIdx++
			inEp = 0
		}
		inEp++
		if !m.Created.IsZero() {
			lastTime = m.Created
		}
		seqToSession[m.Seq] = fmt.Sprintf("ep-%04d", epIdx)
	}
	return seqToSession, explicit
}

// ListSessions builds the chronological L1 session directory strictly up to
// maxSeq (0 = all turns).
func (s *Store) ListSessions(maxSeq int) ([]SessionSummary, error) {
	before := 0
	if maxSeq > 0 {
		before = maxSeq + 1
	}
	metas, err := s.TurnMetaBefore(before)
	if err != nil {
		return nil, err
	}
	if len(metas) == 0 {
		return nil, nil
	}
	evs, _ := s.EventsBefore(before)
	seqToSess, explicit := EffectiveTurnSessions(metas)

	byID := map[string]*SessionSummary{}
	var order []string
	termCounts := map[string]map[string]int{}

	for _, m := range metas {
		sid := seqToSess[m.Seq]
		sum, ok := byID[sid]
		if !ok {
			kind := "temporal"
			if explicit[sid] {
				kind = "explicit"
			}
			sum = &SessionSummary{
				SessionID: sid,
				Kind:      kind,
				FirstSeq:  m.Seq,
				LastSeq:   m.Seq,
				FirstTurn: m.ID,
				LastTurn:  m.ID,
				Preview:   m.Preview,
			}
			if !m.Created.IsZero() {
				sum.StartedAt = m.Created.UTC().Format(time.RFC3339)
			}
			byID[sid] = sum
			order = append(order, sid)
			termCounts[sid] = map[string]int{}
		}
		if m.Seq < sum.FirstSeq {
			sum.FirstSeq = m.Seq
			sum.FirstTurn = m.ID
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
		for _, t := range m.TopTerms {
			if t != "" {
				termCounts[sid][t]++
			}
		}
	}

	for _, ev := range evs {
		sid := strings.TrimSpace(ev.SessionID)
		if sid == "" {
			sid = seqToSess[ev.TurnSeq]
		}
		if sum, ok := byID[sid]; ok {
			sum.EventCount++
			sum.TotalBytes += ev.Bytes
		}
	}

	out := make([]SessionSummary, 0, len(order))
	for _, sid := range order {
		sum := byID[sid]
		type kv struct {
			k string
			n int
		}
		var list []kv
		for k, n := range termCounts[sid] {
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
		out = append(out, *sum)
	}
	return out, nil
}
