package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Hermetic, Snapshot-Pinned Read-Only SQL + FTS5 Sandbox ("The Bitter Lesson for Agent Memory").
//
// Gives agents and MCP clients full relational + SQLite FTS5 query power over
// sessions, turns, paragraph atoms, raw tool events, key_history, facts,
// decisions, and Atlas notes while mathematically guaranteeing:
//   1. Strict temporal snapshot isolation: rows after maxSeq physically do not
//      exist in the in-memory SQLite instance, preventing future leakage and
//      read-boundary skew even under complex joins, CTEs, or FTS5 subqueries.
//   2. Host & runtime isolation: internal tables (runs, provider_health, host
//      paths) are absent; PRAGMA query_only=ON + trusted_schema=OFF + lexical
//      statement validation block writes, DDL, PRAGMA, ATTACH, and multi-statement
//      chaining.
//   3. Bounded execution: wall-clock context timeout, row count cap, per-cell
//      byte truncation, and total payload byte cap prevent context blowup.

var forbiddenSQLKeywords = map[string]bool{
	"insert":         true,
	"update":         true,
	"delete":         true,
	"replace":        true,
	"drop":           true,
	"alter":          true,
	"create":         true,
	"attach":         true,
	"detach":         true,
	"vacuum":         true,
	"reindex":        true,
	"analyze":        true,
	"pragma":         true,
	"savepoint":      true,
	"release":        true,
	"begin":          true,
	"commit":         true,
	"rollback":       true,
	"load_extension": true,
}

// ValidateReadOnlySQL enforces that query is a single read-only SELECT, WITH,
// or EXPLAIN statement with zero mutating, DDL, PRAGMA, or ATTACH tokens
// outside string/identifier literals.
func ValidateReadOnlySQL(query string) (string, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return "", errors.New("sql: query is empty")
	}
	// Strip comments and replace quoted literals with spaces so lexical checks
	// inspect only active SQL syntax tokens.
	var stripped strings.Builder
	stripped.Grow(len(q))
	i := 0
	for i < len(q) {
		ch := q[i]
		// Line comment: -- ... \n
		if ch == '-' && i+1 < len(q) && q[i+1] == '-' {
			i += 2
			for i < len(q) && q[i] != '\n' {
				i++
			}
			stripped.WriteByte(' ')
			continue
		}
		// Block comment: /* ... */
		if ch == '/' && i+1 < len(q) && q[i+1] == '*' {
			end := strings.Index(q[i+2:], "*/")
			if end < 0 {
				return "", errors.New("sql: unterminated block comment")
			}
			i += 2 + end + 2
			stripped.WriteByte(' ')
			continue
		}
		// Quoted string or identifier: '...', "...", `...`
		if ch == '\'' || ch == '"' || ch == '`' {
			quote := ch
			i++
			closed := false
			for i < len(q) {
				if q[i] == quote {
					if i+1 < len(q) && q[i+1] == quote {
						i += 2
						continue
					}
					i++
					closed = true
					break
				}
				i++
			}
			if !closed {
				return "", errors.New("sql: unterminated quoted literal")
			}
			stripped.WriteString(" '' ")
			continue
		}
		// Bracketed identifier: [...]
		if ch == '[' {
			end := strings.IndexByte(q[i+1:], ']')
			if end < 0 {
				return "", errors.New("sql: unterminated bracketed identifier")
			}
			i += 1 + end + 1
			stripped.WriteString(" id ")
			continue
		}
		stripped.WriteByte(ch)
		i++
	}

	clean := strings.TrimSpace(stripped.String())
	for strings.HasSuffix(clean, ";") {
		clean = strings.TrimSpace(strings.TrimSuffix(clean, ";"))
	}
	if clean == "" {
		return "", errors.New("sql: query contains no executable statement")
	}
	if strings.ContainsRune(clean, ';') {
		return "", errors.New("sql: multi-statement queries are forbidden; execute one SELECT at a time")
	}

	// Tokenize unquoted words.
	var words []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			words = append(words, strings.ToLower(string(cur)))
			cur = cur[:0]
		}
	}
	for _, r := range clean {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			cur = append(cur, r)
		} else {
			flush()
		}
	}
	flush()
	if len(words) == 0 {
		return "", errors.New("sql: query contains no SQL keywords")
	}
	switch words[0] {
	case "select", "with", "explain":
	default:
		return "", fmt.Errorf("sql: only read-only SELECT, WITH, or EXPLAIN queries are permitted (got %q)", strings.ToUpper(words[0]))
	}
	for _, w := range words {
		if forbiddenSQLKeywords[w] {
			return "", fmt.Errorf("sql: keyword %q is forbidden in read-only memory queries", strings.ToUpper(w))
		}
	}
	// Strip trailing semicolons from original query before execution.
	execSQL := strings.TrimSpace(q)
	for strings.HasSuffix(execSQL, ";") {
		execSQL = strings.TrimSpace(strings.TrimSuffix(execSQL, ";"))
	}
	return execSQL, nil
}

// SnapshotTurnRow is one turn projected into a snapshot SQL database.
type SnapshotTurnRow struct {
	Seq       int
	ID        string
	SessionID string
	Role      string
	Author    string
	ReplyTo   string
	Created   string
	Bytes     int
	AtomCount int
	Preview   string
	TopTerms  string
	BodySHA   string
	Body      string
}

// SnapshotAtomRow is one paragraph atom projected into a snapshot SQL database.
type SnapshotAtomRow struct {
	ID        string
	TurnID    string
	TurnSeq   int
	AtomK     int
	SessionID string
	Role      string
	Bytes     int
	Text      string
	Card      string
}

// SnapshotLedgerRow is one point-in-time fact or decision row at maxSeq.
type SnapshotLedgerRow struct {
	ID         string
	TurnSeq    int
	Source     string
	Status     string
	Statement  string
	Quote      string
	Supersedes string
}

// SnapshotNoteRow is one quote-verified Atlas pointer note visible at maxSeq.
type SnapshotNoteRow struct {
	ID       string
	Kind     string
	Topics   string
	FirstSeq int
	LastSeq  int
	Spans    string
	Title    string
}

// SnapshotEdgeRow is one directed graph edge visible at maxSeq.
type SnapshotEdgeRow struct {
	Src   string
	Dst   string
	Field string
}

// SnapshotBuildInput holds all point-in-time records <= MaxSeq used to populate
// an isolated in-memory SQLite + FTS5 query database.
type SnapshotBuildInput struct {
	MaxSeq       int
	SnapshotRoot string
	Sessions     []SessionSummary
	Turns        []SnapshotTurnRow
	Atoms        []SnapshotAtomRow
	Events       []EventRow
	KeyHistory   []KeyStateRow
	Facts        []SnapshotLedgerRow
	Decisions    []SnapshotLedgerRow
	Notes        []SnapshotNoteRow
	Edges        []SnapshotEdgeRow
}

// SnapshotDB is an immutable, read-only in-memory SQLite + FTS5 database
// containing strictly records at or before MaxSeq.
type SnapshotDB struct {
	DB           *sql.DB
	MaxSeq       int
	SnapshotRoot string
	EventCount   int
	LedgerSig    string
}

// Close releases the in-memory SQLite database.
func (s *SnapshotDB) Close() error {
	if s == nil || s.DB == nil {
		return nil
	}
	return s.DB.Close()
}

const snapshotSQLSchema = `
CREATE TABLE schema_tables (
  name TEXT PRIMARY KEY,
  kind TEXT NOT NULL,
  columns TEXT NOT NULL,
  description TEXT NOT NULL
);
CREATE TABLE sessions (
  session_id TEXT PRIMARY KEY,
  kind TEXT NOT NULL,
  started_at TEXT NOT NULL,
  ended_at TEXT NOT NULL,
  first_seq INTEGER NOT NULL,
  last_seq INTEGER NOT NULL,
  first_turn TEXT NOT NULL,
  last_turn TEXT NOT NULL,
  turn_count INTEGER NOT NULL,
  event_count INTEGER NOT NULL,
  total_bytes INTEGER NOT NULL,
  preview TEXT NOT NULL,
  top_terms TEXT NOT NULL
);
CREATE TABLE turns (
  seq INTEGER PRIMARY KEY,
  id TEXT NOT NULL UNIQUE,
  session_id TEXT NOT NULL,
  role TEXT NOT NULL,
  author TEXT NOT NULL,
  reply_to TEXT NOT NULL,
  created TEXT NOT NULL,
  bytes INTEGER NOT NULL,
  atom_count INTEGER NOT NULL,
  preview TEXT NOT NULL,
  top_terms TEXT NOT NULL,
  body_sha TEXT NOT NULL,
  body TEXT NOT NULL
);
CREATE INDEX turns_session ON turns(session_id, seq);
CREATE VIRTUAL TABLE turns_fts USING fts5(
  id UNINDEXED,
  session_id UNINDEXED,
  role,
  author,
  body,
  tokenize='porter unicode61'
);
CREATE TABLE atoms (
  id TEXT PRIMARY KEY,
  turn_id TEXT NOT NULL,
  turn_seq INTEGER NOT NULL,
  atom_k INTEGER NOT NULL,
  session_id TEXT NOT NULL,
  role TEXT NOT NULL,
  bytes INTEGER NOT NULL,
  text TEXT NOT NULL,
  card TEXT NOT NULL
);
CREATE INDEX atoms_turn ON atoms(turn_seq, atom_k);
CREATE VIRTUAL TABLE atoms_fts USING fts5(
  id UNINDEXED,
  turn_id UNINDEXED,
  session_id UNINDEXED,
  text,
  card,
  tokenize='porter unicode61'
);
CREATE TABLE events (
  seq INTEGER PRIMARY KEY,
  id TEXT NOT NULL UNIQUE,
  session_id TEXT NOT NULL,
  turn_seq INTEGER NOT NULL,
  turn_id TEXT NOT NULL,
  kind TEXT NOT NULL,
  tool_name TEXT NOT NULL,
  call_id TEXT NOT NULL,
  exit_code INTEGER NOT NULL,
  has_exit INTEGER NOT NULL,
  timestamp TEXT NOT NULL,
  bytes INTEGER NOT NULL,
  body_sha TEXT NOT NULL,
  content TEXT NOT NULL
);
CREATE INDEX events_turn ON events(turn_seq);
CREATE INDEX events_sess ON events(session_id, turn_seq);
CREATE VIRTUAL TABLE events_fts USING fts5(
  id UNINDEXED,
  session_id UNINDEXED,
  turn_id UNINDEXED,
  kind,
  tool_name,
  content,
  tokenize='porter unicode61'
);
CREATE TABLE key_history (
  key TEXT NOT NULL,
  turn_seq INTEGER NOT NULL,
  turn_id TEXT NOT NULL,
  atom_k INTEGER NOT NULL,
  raw_value TEXT NOT NULL,
  status TEXT NOT NULL,
  valid_from_seq INTEGER NOT NULL,
  valid_until_seq INTEGER NOT NULL,
  superseded_by_seq INTEGER NOT NULL,
  quote TEXT NOT NULL,
  PRIMARY KEY (key, turn_seq, atom_k)
);
CREATE INDEX key_history_key ON key_history(key, valid_from_seq);
CREATE TABLE facts (
  id TEXT PRIMARY KEY,
  turn_seq INTEGER NOT NULL,
  source TEXT NOT NULL,
  status TEXT NOT NULL,
  statement TEXT NOT NULL,
  quote TEXT NOT NULL,
  supersedes TEXT NOT NULL
);
CREATE TABLE decisions (
  id TEXT PRIMARY KEY,
  turn_seq INTEGER NOT NULL,
  source TEXT NOT NULL,
  status TEXT NOT NULL,
  statement TEXT NOT NULL,
  quote TEXT NOT NULL,
  supersedes TEXT NOT NULL
);
CREATE TABLE notes (
  id TEXT PRIMARY KEY,
  kind TEXT NOT NULL,
  topics TEXT NOT NULL,
  first_seq INTEGER NOT NULL,
  last_seq INTEGER NOT NULL,
  spans TEXT NOT NULL,
  title TEXT NOT NULL
);
CREATE TABLE edges (
  src TEXT NOT NULL,
  dst TEXT NOT NULL,
  field TEXT NOT NULL,
  PRIMARY KEY (src, dst, field)
);
`

var snapshotTableCatalog = [][4]string{
	{"sessions", "table", "session_id, kind, started_at, ended_at, first_seq, last_seq, first_turn, last_turn, turn_count, event_count, total_bytes, preview, top_terms", "L1 session directory (explicit session_id or 30m temporal episodes)"},
	{"turns", "table", "seq, id, session_id, role, author, reply_to, created, bytes, atom_count, preview, top_terms, body_sha, body", "Immutable verbatim conversation turns <= snapshot cutoff"},
	{"turns_fts", "fts5", "rowid(=seq), id, session_id, role, author, body", "Porter-stemmed FTS5 over whole turns (supports MATCH, bm25, snippet, NEAR)"},
	{"atoms", "table", "id, turn_id, turn_seq, atom_k, session_id, role, bytes, text, card", "Lossless paragraph-level atoms (tNNNNNN#aK) <= snapshot cutoff"},
	{"atoms_fts", "fts5", "id, turn_id, session_id, text, card", "Porter-stemmed FTS5 over paragraph atoms + turn cards"},
	{"events", "table", "seq, id, session_id, turn_seq, turn_id, kind, tool_name, call_id, exit_code, has_exit, timestamp, bytes, body_sha, content", "L2 raw tool calls, tool results, shell commands, and errors"},
	{"events_fts", "fts5", "rowid(=seq), id, session_id, turn_id, kind, tool_name, content", "Porter-stemmed FTS5 over raw tool calls, outputs, and errors"},
	{"key_history", "table", "key, turn_seq, turn_id, atom_k, raw_value, status, valid_from_seq, valid_until_seq, superseded_by_seq, quote", "Point-in-time key=value assertion timeline (status: active | superseded)"},
	{"facts", "table", "id, turn_seq, source, status, statement, quote, supersedes", "Quote-verified extracted facts at snapshot cutoff"},
	{"decisions", "table", "id, turn_seq, source, status, statement, quote, supersedes", "Quote-verified decisions at snapshot cutoff"},
	{"notes", "table", "id, kind, topics, first_seq, last_seq, spans, title", "Quote-verified Atlas pointer notes at snapshot cutoff"},
	{"edges", "table", "src, dst, field", "Directed provenance/mention/thread links visible at snapshot cutoff"},
	{"schema_tables", "table", "name, kind, columns, description", "Self-describing catalog of queryable tables and FTS5 indices"},
}

// OpenSnapshotDB builds and seals a read-only in-memory SQLite + FTS5 snapshot.
func OpenSnapshotDB(in SnapshotBuildInput) (*SnapshotDB, error) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(snapshotSQLSchema); err != nil {
		db.Close()
		return nil, fmt.Errorf("snapshot sql schema: %w", err)
	}

	tx, err := db.Begin()
	if err != nil {
		db.Close()
		return nil, err
	}
	rollback := func(e error) (*SnapshotDB, error) {
		_ = tx.Rollback()
		db.Close()
		return nil, e
	}

	stCat, err := tx.Prepare(`INSERT INTO schema_tables(name,kind,columns,description) VALUES(?,?,?,?)`)
	if err != nil {
		return rollback(err)
	}
	for _, row := range snapshotTableCatalog {
		if _, err := stCat.Exec(row[0], row[1], row[2], row[3]); err != nil {
			stCat.Close()
			return rollback(err)
		}
	}
	stCat.Close()

	stSess, err := tx.Prepare(`INSERT INTO sessions(session_id,kind,started_at,ended_at,first_seq,last_seq,first_turn,last_turn,turn_count,event_count,total_bytes,preview,top_terms) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return rollback(err)
	}
	for _, s := range in.Sessions {
		if _, err := stSess.Exec(s.SessionID, s.Kind, s.StartedAt, s.EndedAt, s.FirstSeq, s.LastSeq, s.FirstTurn, s.LastTurn, s.TurnCount, s.EventCount, s.TotalBytes, s.Preview, strings.Join(s.TopTerms, ", ")); err != nil {
			stSess.Close()
			return rollback(err)
		}
	}
	stSess.Close()

	stTurn, err := tx.Prepare(`INSERT INTO turns(seq,id,session_id,role,author,reply_to,created,bytes,atom_count,preview,top_terms,body_sha,body) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return rollback(err)
	}
	stTurnFTS, err := tx.Prepare(`INSERT INTO turns_fts(rowid,id,session_id,role,author,body) VALUES(?,?,?,?,?,?)`)
	if err != nil {
		stTurn.Close()
		return rollback(err)
	}
	for _, t := range in.Turns {
		if _, err := stTurn.Exec(t.Seq, t.ID, t.SessionID, t.Role, t.Author, t.ReplyTo, t.Created, t.Bytes, t.AtomCount, t.Preview, t.TopTerms, t.BodySHA, t.Body); err != nil {
			stTurn.Close()
			stTurnFTS.Close()
			return rollback(err)
		}
		if _, err := stTurnFTS.Exec(t.Seq, t.ID, t.SessionID, t.Role, t.Author, t.Body); err != nil {
			stTurn.Close()
			stTurnFTS.Close()
			return rollback(err)
		}
	}
	stTurn.Close()
	stTurnFTS.Close()

	stAtom, err := tx.Prepare(`INSERT INTO atoms(id,turn_id,turn_seq,atom_k,session_id,role,bytes,text,card) VALUES(?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return rollback(err)
	}
	stAtomFTS, err := tx.Prepare(`INSERT INTO atoms_fts(rowid,id,turn_id,session_id,text,card) VALUES(?,?,?,?,?,?)`)
	if err != nil {
		stAtom.Close()
		return rollback(err)
	}
	for idx, a := range in.Atoms {
		if _, err := stAtom.Exec(a.ID, a.TurnID, a.TurnSeq, a.AtomK, a.SessionID, a.Role, a.Bytes, a.Text, a.Card); err != nil {
			stAtom.Close()
			stAtomFTS.Close()
			return rollback(err)
		}
		if _, err := stAtomFTS.Exec(idx+1, a.ID, a.TurnID, a.SessionID, a.Text, a.Card); err != nil {
			stAtom.Close()
			stAtomFTS.Close()
			return rollback(err)
		}
	}
	stAtom.Close()
	stAtomFTS.Close()

	stEv, err := tx.Prepare(`INSERT INTO events(seq,id,session_id,turn_seq,turn_id,kind,tool_name,call_id,exit_code,has_exit,timestamp,bytes,body_sha,content) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return rollback(err)
	}
	stEvFTS, err := tx.Prepare(`INSERT INTO events_fts(rowid,id,session_id,turn_id,kind,tool_name,content) VALUES(?,?,?,?,?,?,?)`)
	if err != nil {
		stEv.Close()
		return rollback(err)
	}
	for _, ev := range in.Events {
		he := 0
		if ev.HasExit {
			he = 1
		}
		if _, err := stEv.Exec(ev.Seq, ev.ID, ev.SessionID, ev.TurnSeq, ev.TurnID, ev.Kind, ev.ToolName, ev.CallID, ev.ExitCode, he, ev.Timestamp, ev.Bytes, ev.BodySHA, ev.Content); err != nil {
			stEv.Close()
			stEvFTS.Close()
			return rollback(err)
		}
		if _, err := stEvFTS.Exec(ev.Seq, ev.ID, ev.SessionID, ev.TurnID, ev.Kind, ev.ToolName, ev.Content); err != nil {
			stEv.Close()
			stEvFTS.Close()
			return rollback(err)
		}
	}
	stEv.Close()
	stEvFTS.Close()

	stKV, err := tx.Prepare(`INSERT OR REPLACE INTO key_history(key,turn_seq,turn_id,atom_k,raw_value,status,valid_from_seq,valid_until_seq,superseded_by_seq,quote) VALUES(?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return rollback(err)
	}
	for _, kv := range in.KeyHistory {
		status := "active"
		if kv.ValidUntilSeq > 0 {
			status = "superseded"
		}
		tid := fmt.Sprintf("t%06d", kv.TurnSeq)
		if _, err := stKV.Exec(kv.Key, kv.TurnSeq, tid, kv.AtomK, kv.RawValue, status, kv.ValidFromSeq, kv.ValidUntilSeq, kv.SupersededBySeq, kv.Quote); err != nil {
			stKV.Close()
			return rollback(err)
		}
	}
	stKV.Close()

	stFact, err := tx.Prepare(`INSERT OR REPLACE INTO facts(id,turn_seq,source,status,statement,quote,supersedes) VALUES(?,?,?,?,?,?,?)`)
	if err != nil {
		return rollback(err)
	}
	for _, f := range in.Facts {
		if _, err := stFact.Exec(f.ID, f.TurnSeq, f.Source, f.Status, f.Statement, f.Quote, f.Supersedes); err != nil {
			stFact.Close()
			return rollback(err)
		}
	}
	stFact.Close()

	stDec, err := tx.Prepare(`INSERT OR REPLACE INTO decisions(id,turn_seq,source,status,statement,quote,supersedes) VALUES(?,?,?,?,?,?,?)`)
	if err != nil {
		return rollback(err)
	}
	for _, d := range in.Decisions {
		if _, err := stDec.Exec(d.ID, d.TurnSeq, d.Source, d.Status, d.Statement, d.Quote, d.Supersedes); err != nil {
			stDec.Close()
			return rollback(err)
		}
	}
	stDec.Close()

	stNote, err := tx.Prepare(`INSERT OR REPLACE INTO notes(id,kind,topics,first_seq,last_seq,spans,title) VALUES(?,?,?,?,?,?,?)`)
	if err != nil {
		return rollback(err)
	}
	for _, n := range in.Notes {
		if _, err := stNote.Exec(n.ID, n.Kind, n.Topics, n.FirstSeq, n.LastSeq, n.Spans, n.Title); err != nil {
			stNote.Close()
			return rollback(err)
		}
	}
	stNote.Close()

	stEdge, err := tx.Prepare(`INSERT OR IGNORE INTO edges(src,dst,field) VALUES(?,?,?)`)
	if err != nil {
		return rollback(err)
	}
	for _, e := range in.Edges {
		if _, err := stEdge.Exec(e.Src, e.Dst, e.Field); err != nil {
			stEdge.Close()
			return rollback(err)
		}
	}
	stEdge.Close()

	if err := tx.Commit(); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec(`PRAGMA trusted_schema = OFF; PRAGMA query_only = ON;`); err != nil {
		db.Close()
		return nil, err
	}
	return &SnapshotDB{
		DB:           db,
		MaxSeq:       in.MaxSeq,
		SnapshotRoot: in.SnapshotRoot,
		EventCount:   len(in.Events),
	}, nil
}

// SQLQueryOptions bounds execution time and output size for a snapshot query.
type SQLQueryOptions struct {
	MaxRows       int
	MaxCellBytes  int
	MaxTotalBytes int
	Timeout       time.Duration
}

// SQLResult is the bounded, deterministic result of a read-only SQL query.
type SQLResult struct {
	Query          string           `json:"query"`
	SnapshotSeq    int              `json:"snapshot_seq"`
	SnapshotRoot   string           `json:"snapshot_root"`
	Columns        []string         `json:"columns"`
	Rows           [][]any          `json:"rows"`
	RowMaps        []map[string]any `json:"row_maps,omitempty"`
	RowCount       int              `json:"row_count"`
	Truncated      bool             `json:"truncated,omitempty"`
	TruncateReason string           `json:"truncate_reason,omitempty"`
	ReferencedIDs  []string         `json:"referenced_ids,omitempty"`
	Markdown       string           `json:"markdown"`
	WallMs         int64            `json:"wall_ms"`
}

var refCoordinateRe = regexp.MustCompile(`^t\d{6,}(?:#(?:a\d+(?:-\d+)?|p\d+))?$`)

// Query validates and executes a single read-only SQL/FTS5 query against the
// snapshot database under strict row, byte, and timeout limits.
func (s *SnapshotDB) Query(ctx context.Context, rawSQL string, opt SQLQueryOptions) (SQLResult, error) {
	start := time.Now()
	execSQL, err := ValidateReadOnlySQL(rawSQL)
	if err != nil {
		return SQLResult{}, err
	}
	if opt.MaxRows <= 0 {
		opt.MaxRows = 50
	}
	if opt.MaxRows > 250 {
		opt.MaxRows = 250
	}
	if opt.MaxCellBytes <= 0 {
		opt.MaxCellBytes = 1200
	}
	if opt.MaxCellBytes > 8000 {
		opt.MaxCellBytes = 8000
	}
	if opt.MaxTotalBytes <= 0 {
		opt.MaxTotalBytes = 16384
	}
	if opt.MaxTotalBytes > 65536 {
		opt.MaxTotalBytes = 65536
	}
	if opt.Timeout <= 0 {
		opt.Timeout = 2 * time.Second
	}

	qctx, cancel := context.WithTimeout(ctx, opt.Timeout)
	defer cancel()

	rows, err := s.DB.QueryContext(qctx, execSQL)
	if err != nil {
		return SQLResult{}, fmt.Errorf("sql: %w", err)
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		return SQLResult{}, err
	}
	res := SQLResult{
		Query:        execSQL,
		SnapshotSeq:  s.MaxSeq,
		SnapshotRoot: s.SnapshotRoot,
		Columns:      cols,
	}

	totalBytes := 0
	seenRef := map[string]bool{}
	rawVals := make([]any, len(cols))
	scanPtrs := make([]any, len(cols))
	for i := range rawVals {
		scanPtrs[i] = &rawVals[i]
	}

	for rows.Next() {
		if len(res.Rows) >= opt.MaxRows {
			res.Truncated = true
			res.TruncateReason = fmt.Sprintf("row limit reached (%d rows); refine WHERE or increase LIMIT", opt.MaxRows)
			break
		}
		if err := rows.Scan(scanPtrs...); err != nil {
			return res, err
		}
		rowOut := make([]any, len(cols))
		rowMap := make(map[string]any, len(cols))
		rowBytes := 0
		for ci, v := range rawVals {
			val, str := normalizeSQLCell(v, opt.MaxCellBytes)
			rowOut[ci] = val
			rowMap[cols[ci]] = val
			rowBytes += len(str) + len(cols[ci]) + 4
			if refCoordinateRe.MatchString(str) && !seenRef[str] {
				seenRef[str] = true
				res.ReferencedIDs = append(res.ReferencedIDs, str)
			}
		}
		if len(res.Rows) > 0 && totalBytes+rowBytes > opt.MaxTotalBytes {
			res.Truncated = true
			res.TruncateReason = fmt.Sprintf("payload cap reached (%d bytes across %d rows); select narrower columns or snippet()", opt.MaxTotalBytes, len(res.Rows))
			break
		}
		totalBytes += rowBytes
		res.Rows = append(res.Rows, rowOut)
		res.RowMaps = append(res.RowMaps, rowMap)
	}
	if err := rows.Err(); err != nil {
		return res, fmt.Errorf("sql: %w", err)
	}
	res.RowCount = len(res.Rows)
	res.WallMs = time.Since(start).Milliseconds()
	res.Markdown = formatSQLMarkdown(res)
	return res, nil
}

func normalizeSQLCell(v any, maxBytes int) (any, string) {
	switch x := v.(type) {
	case nil:
		return nil, "NULL"
	case int64:
		return x, strconv.FormatInt(x, 10)
	case float64:
		return x, strconv.FormatFloat(x, 'g', 8, 64)
	case bool:
		if x {
			return true, "true"
		}
		return false, "false"
	case []byte:
		s := truncateUTF8(string(x), maxBytes)
		return s, s
	case string:
		s := truncateUTF8(x, maxBytes)
		return s, s
	default:
		s := truncateUTF8(fmt.Sprint(x), maxBytes)
		return s, s
	}
}

func truncateUTF8(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && (s[cut]&0xC0) == 0x80 {
		cut--
	}
	return s[:cut] + "…[truncated]"
}

func formatSQLMarkdown(r SQLResult) string {
	if len(r.Columns) == 0 {
		return "(no columns)"
	}
	if len(r.Rows) == 0 {
		return fmt.Sprintf("0 rows returned (snapshot <= t%06d).", r.SnapshotSeq)
	}
	var b strings.Builder
	escapeCell := func(s string) string {
		s = strings.ReplaceAll(s, "\r\n", "\n")
		s = strings.ReplaceAll(s, "\n", " ⏎ ")
		s = strings.ReplaceAll(s, "|", "\\|")
		return s
	}
	b.WriteString("| ")
	for i, c := range r.Columns {
		if i > 0 {
			b.WriteString(" | ")
		}
		b.WriteString(escapeCell(c))
	}
	b.WriteString(" |\n|")
	for range r.Columns {
		b.WriteString(" --- |")
	}
	b.WriteByte('\n')
	for _, row := range r.Rows {
		b.WriteString("| ")
		for i, cell := range row {
			if i > 0 {
				b.WriteString(" | ")
			}
			if cell == nil {
				b.WriteString("NULL")
			} else {
				b.WriteString(escapeCell(fmt.Sprint(cell)))
			}
		}
		b.WriteString(" |\n")
	}
	if r.Truncated && r.TruncateReason != "" {
		fmt.Fprintf(&b, "\n*(%s)*", r.TruncateReason)
	}
	return strings.TrimSpace(b.String())
}

var (
	explicitFTSSyntaxRe  = regexp.MustCompile(`\b(?:AND|OR|NOT|NEAR)\b|["*^:]`)
	strictFTSBooleanOpRe = regexp.MustCompile(`\b(?:AND|NOT|NEAR)\b`)
	versionedRecordIDRe  = regexp.MustCompile(`^(?:t\d{6,}|ev-\d{6,}|fa-|de-|dec-|dc-|no-)`)
)

// SafeFTSQuery preserves explicit FTS5 operators (AND, OR, NOT, NEAR(...),
// "phrase", prefix*, col:term) when syntactically valid, while routing plain
// multi-word natural-language queries (and 0-hit quoted guesses without
// explicit AND/NOT/NEAR) to Porter-stemmed BM25 OR matching so extra query
// words never collapse multi-term searches to zero hits.
func SafeFTSQuery(db *sql.DB, table, raw string) string {
	q := strings.TrimSpace(raw)
	if q == "" {
		return ""
	}
	if explicitFTSSyntaxRe.MatchString(q) && db != nil && table != "" {
		var dummy int
		err := db.QueryRow(`SELECT rowid FROM `+table+` WHERE `+table+` MATCH ? LIMIT 1`, q).Scan(&dummy)
		if err == nil {
			return q
		}
		if errors.Is(err, sql.ErrNoRows) && strictFTSBooleanOpRe.MatchString(q) {
			return q
		}
	}
	if mq := matchQuery(q); mq != "" {
		return mq
	}
	if db != nil && table != "" {
		var dummy int
		err := db.QueryRow(`SELECT rowid FROM `+table+` WHERE `+table+` MATCH ? LIMIT 1`, q).Scan(&dummy)
		if err == nil || errors.Is(err, sql.ErrNoRows) {
			return q
		}
	}
	return ""
}

// AllKeyHistoryAsOf returns every key_history assertion at or before asOfSeq
// (0 = all), reconstructing point-in-time validity when superseded after asOfSeq.
func (s *Store) AllKeyHistoryAsOf(asOfSeq int) ([]KeyStateRow, error) {
	if asOfSeq < 0 {
		return nil, fmt.Errorf("views: -as-of sequence must be >= 0 (got %d)", asOfSeq)
	}
	q := `SELECT key, turn_seq, atom_k, raw_value, valid_from_seq, valid_until_seq, superseded_by_seq, quote FROM key_history`
	var args []any
	if asOfSeq > 0 {
		q += ` WHERE turn_seq <= ?`
		args = append(args, asOfSeq)
	}
	q += ` ORDER BY turn_seq ASC, atom_k ASC, key ASC`
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []KeyStateRow
	for rows.Next() {
		var r KeyStateRow
		if err := rows.Scan(&r.Key, &r.TurnSeq, &r.AtomK, &r.RawValue, &r.ValidFromSeq, &r.ValidUntilSeq, &r.SupersededBySeq, &r.Quote); err != nil {
			return nil, err
		}
		if asOfSeq > 0 && r.SupersededBySeq > asOfSeq {
			r.ValidUntilSeq = 0
			r.SupersededBySeq = 0
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// AllEdgesVisible returns edges whose source record is visible at maxSeq and
// whose destination is either unversioned (entity/thread) or also visible at maxSeq.
func (s *Store) AllEdgesVisible(visible map[string]bool) ([]SnapshotEdgeRow, error) {
	if len(visible) == 0 {
		return nil, nil
	}
	rows, err := s.DB.Query(`SELECT src, dst, field FROM edges ORDER BY src, field, dst`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SnapshotEdgeRow
	for rows.Next() {
		var r SnapshotEdgeRow
		if err := rows.Scan(&r.Src, &r.Dst, &r.Field); err != nil {
			return nil, err
		}
		srcBase := strings.SplitN(r.Src, "#", 2)[0]
		if !visible[srcBase] {
			continue
		}
		dstBase := strings.SplitN(r.Dst, "#", 2)[0]
		if versionedRecordIDRe.MatchString(dstBase) && !visible[dstBase] {
			continue
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
