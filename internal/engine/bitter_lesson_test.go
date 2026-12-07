package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/tommac/contextless/internal/config"
	"github.com/tommac/contextless/internal/packet"
	"github.com/tommac/contextless/internal/store"
	"github.com/tommac/contextless/internal/vault"
)

func TestSnapshotSQLSecurityAndTemporalIsolation(t *testing.T) {
	h := newHarness(t, 200_000, nil)
	ctx := context.Background()

	t0 := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	mustTurn := func(sess, role, body string, minOffset int) vault.Turn {
		t.Helper()
		tr, err := h.e.V.AppendTurnInSession(sess, role, "user", "", "", body, t0.Add(time.Duration(minOffset)*time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		return tr
	}

	mustTurn("sess-alpha", vault.RoleUser, "Initialize staging service on region=us-east-1.", 0)
	tr2 := mustTurn("sess-alpha", vault.RoleAssistant, "Configured pool_size=20 and region=us-east-1.", 2)
	mustTurn("sess-alpha", vault.RoleUser, "Remember: do not use pool_size=999 under load.", 4)
	mustTurn("sess-beta", vault.RoleUser, "Scale staging pool for benchmark.", 90)
	mustTurn("sess-beta", vault.RoleAssistant, "Updated pool_size=128 after load test.", 92)
	tr6 := mustTurn("sess-beta", vault.RoleAssistant, "Restarted listener cleanly.", 95)

	exitZero := 0
	exitErr := 1
	if _, err := h.e.V.AppendEvents([]vault.Event{
		{
			SessionID: "sess-alpha", TurnSeq: tr2.Seq, TurnID: tr2.ID,
			Kind: vault.EventCommand, ToolName: "bash", ExitCode: &exitZero,
			Timestamp: "2026-11-20T09:02:00Z", Content: "pgbouncer --wal-group-commit=4ms --listen=6432",
		},
		{
			SessionID: "sess-beta", TurnSeq: tr6.Seq, TurnID: tr6.ID,
			Kind: vault.EventError, ToolName: "bash", ExitCode: &exitErr,
			Timestamp: "2026-11-20T10:35:00Z", Content: "bind EADDRINUSE 127.0.0.1:9099 (future-only secret port)",
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := h.e.Reindex(); err != nil {
		t.Fatal(err)
	}

	// 1. Adversarial SQL statements must all be rejected before or at execution.
	forbidden := []string{
		"",
		"DROP TABLE turns",
		"DELETE FROM turns WHERE seq = 1",
		"INSERT INTO turns(seq,id,session_id,role,author,reply_to,created,bytes,atom_count,preview,top_terms,body_sha,body) VALUES(99,'t000099','s','user','','','',1,1,'','','','x')",
		"UPDATE key_history SET raw_value='hacked'",
		"ATTACH DATABASE ':memory:' AS evil",
		"PRAGMA writable_schema = 1",
		"PRAGMA table_info('turns')",
		"VACUUM",
		"CREATE TABLE pwn(x INT)",
		"SELECT 1; DROP TABLE turns",
		"SELECT /* hidden */ 1; DELETE FROM events",
	}
	for _, bad := range forbidden {
		if _, err := h.e.RunSnapshotSQL(ctx, bad, 0, 20); err == nil {
			t.Fatalf("expected forbidden SQL %q to be rejected, but it succeeded", bad)
		}
	}

	// Keywords inside string literals MUST be permitted.
	litRes, err := h.e.RunSnapshotSQL(ctx, `SELECT COUNT(*) AS n FROM turns WHERE body LIKE '%DROP TABLE%' OR body LIKE '%pool_size%'`, 0, 10)
	if err != nil {
		t.Fatalf("quoted keyword literal falsely rejected: %v", err)
	}
	if litRes.RowCount != 1 || litRes.Rows[0][0] != int64(3) {
		t.Fatalf("expected 3 turns mentioning pool_size, got %+v", litRes.Rows)
	}

	// 2. Internal runtime tables (runs, provider_health) must not exist in the snapshot DB.
	sysRes, err := h.e.RunSnapshotSQL(ctx, `SELECT name FROM sqlite_master WHERE name IN ('runs', 'provider_health', 'meta')`, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if sysRes.RowCount != 0 {
		t.Fatalf("internal tables leaked into snapshot SQL sandbox: %+v", sysRes.Rows)
	}

	// 3. Strict temporal snapshot isolation at asOfSeq = 3:
	//    - Turns 4..6 and sess-beta do not exist
	//    - pool_size=20 is ACTIVE (not superseded by t000005, and negated 999 at t000003 was ignored!)
	//    - Event port 9099 at t000006 is invisible to both events and events_fts
	turnCnt3, err := h.e.RunSnapshotSQL(ctx, `SELECT COUNT(*) FROM turns`, 3, 10)
	if err != nil || turnCnt3.Rows[0][0] != int64(3) {
		t.Fatalf("expected 3 turns at asOf=3, got %+v (err=%v)", turnCnt3.Rows, err)
	}
	ftsFuture, err := h.e.RunSnapshotSQL(ctx, `SELECT COUNT(*) FROM turns_fts WHERE turns_fts MATCH '128'`, 3, 10)
	if err != nil || ftsFuture.Rows[0][0] != int64(0) {
		t.Fatalf("future FTS token '128' leaked at asOf=3: %+v (err=%v)", ftsFuture.Rows, err)
	}
	evFuture, err := h.e.RunSnapshotSQL(ctx, `SELECT COUNT(*) FROM events_fts WHERE events_fts MATCH '9099'`, 3, 10)
	if err != nil || evFuture.Rows[0][0] != int64(0) {
		t.Fatalf("future event '9099' leaked at asOf=3: %+v (err=%v)", evFuture.Rows, err)
	}
	kvAt3, err := h.e.RunSnapshotSQL(ctx, `SELECT raw_value, status, valid_until_seq FROM key_history WHERE key = 'pool_size'`, 3, 10)
	if err != nil || kvAt3.RowCount != 1 {
		t.Fatalf("expected 1 active pool_size row at asOf=3 (negated 999 excluded), got %+v (err=%v)", kvAt3.Rows, err)
	}
	if kvAt3.Rows[0][0] != "20" || kvAt3.Rows[0][1] != "active" || kvAt3.Rows[0][2] != int64(0) {
		t.Fatalf("unexpected point-in-time key_history at asOf=3: %+v", kvAt3.Rows[0])
	}

	// 4. Live snapshot (asOfSeq = 0) sees both sessions, superseded history, and FTS5 over tool events.
	kvLive, err := h.e.RunSnapshotSQL(ctx, `SELECT raw_value, status FROM key_history WHERE key = 'pool_size' ORDER BY turn_seq ASC`, 0, 10)
	if err != nil || kvLive.RowCount != 2 {
		t.Fatalf("expected 2 pool_size assertions live, got %+v (err=%v)", kvLive.Rows, err)
	}
	if kvLive.Rows[0][0] != "20" || kvLive.Rows[0][1] != "superseded" || kvLive.Rows[1][0] != "128" || kvLive.Rows[1][1] != "active" {
		t.Fatalf("unexpected live key_history: %+v", kvLive.Rows)
	}
	evLive, err := h.e.RunSnapshotSQL(ctx, `SELECT id, turn_id, tool_name FROM events WHERE seq IN (SELECT rowid FROM events_fts WHERE events_fts MATCH '"wal-group-commit" OR 9099') ORDER BY seq ASC`, 0, 10)
	if err != nil || evLive.RowCount != 2 {
		t.Fatalf("expected 2 FTS5 raw tool event hits live, got %+v (err=%v)", evLive.Rows, err)
	}
	if len(evLive.ReferencedIDs) == 0 || evLive.ReferencedIDs[0] != "t000002" {
		t.Fatalf("expected ReferencedIDs to capture t000002, got %+v", evLive.ReferencedIDs)
	}
}

func TestMultiSessionToolEventSyncTamperAndTimeTravelFork(t *testing.T) {
	h := newHarness(t, 200_000, nil)
	ctx := context.Background()
	logDir := t.TempDir()

	// Session 1: Claude Code JSONL where the port & flag live ONLY inside tool_use / tool_result!
	ccSession := `{"type":"user","sessionId":"cc-auth-01","timestamp":"2026-11-28T10:00:00Z","message":{"role":"user","content":"Check why auth-proxy failed to start and tune the WAL flag."}}
{"type":"assistant","sessionId":"cc-auth-01","timestamp":"2026-11-28T10:00:03Z","message":{"role":"assistant","model":"claude-opus","content":[{"type":"tool_use","id":"tu_1","name":"Bash","input":{"command":"./auth-proxy --check --wal-sync-batch=16"}}]}}
{"type":"user","sessionId":"cc-auth-01","timestamp":"2026-11-28T10:00:05Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"tu_1","is_error":true,"content":"FATAL listen tcp 0.0.0.0:8449: bind: address already in use"}]}}
{"type":"assistant","sessionId":"cc-auth-01","timestamp":"2026-11-28T10:00:09Z","message":{"role":"assistant","model":"claude-opus","content":[{"type":"text","text":"Found the conflict and tuned the startup batch flag."}]}}
`
	// Session 2: Codex rollout JSONL with function_call + function_call_output.
	codexSession := `{"type":"session_meta","timestamp":"2026-11-29T14:00:00Z","payload":{"id":"codex-mig-02"}}
{"type":"response_item","timestamp":"2026-11-29T14:00:02Z","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Run the schema migration check."}]}}
{"type":"response_item","timestamp":"2026-11-29T14:00:05Z","payload":{"type":"function_call","name":"shell","call_id":"call_9","arguments":"{\"cmd\":\"migrate -version 2026112904\"}"}}
{"type":"response_item","timestamp":"2026-11-29T14:00:07Z","payload":{"type":"function_call_output","call_id":"call_9","output":"applied migration_checksum=sha256:9f86d081884c"}}
{"type":"response_item","timestamp":"2026-11-29T14:00:10Z","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Schema migration completed cleanly."}]}}
`
	if err := os.WriteFile(filepath.Join(logDir, "01-claude.jsonl"), []byte(ccSession), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(logDir, "02-codex.jsonl"), []byte(codexSession), 0o644); err != nil {
		t.Fatal(err)
	}

	sr, err := h.e.SyncTranscript(logDir)
	if err != nil {
		t.Fatal(err)
	}
	if sr.TurnsAdded != 4 || sr.EventsAdded != 4 {
		t.Fatalf("expected 4 prose turns and 4 raw tool events synced, got %+v", sr)
	}

	// Idempotent re-sync must add 0 turns and 0 events.
	sr2, err := h.e.SyncTranscript(logDir)
	if err != nil || sr2.TurnsAdded != 0 || sr2.EventsAdded != 0 {
		t.Fatalf("expected idempotent re-sync (0/0), got %+v (err=%v)", sr2, err)
	}

	// Verify prose turns remained unpolluted while SessionsList and SessionsSearch find tool-only facts!
	t2, _ := h.e.V.Turn("t000002")
	if strings.Contains(t2.Body, "8449") || t2.SessionID != "cc-auth-01" {
		t.Fatalf("expected clean prose turn in session cc-auth-01, got %+v", t2)
	}

	slist, err := h.e.SessionsList(0, 10)
	if err != nil || len(slist.Sessions) != 2 {
		t.Fatalf("expected 2 explicit sessions, got %+v (err=%v)", slist, err)
	}
	if slist.Sessions[0].SessionID != "cc-auth-01" || slist.Sessions[0].EventCount != 2 ||
		slist.Sessions[1].SessionID != "codex-mig-02" || slist.Sessions[1].EventCount != 2 {
		t.Fatalf("unexpected session directory counts: %+v", slist.Sessions)
	}

	// Search for 8449 (only in Claude tool_result error) and 9f86d081884c (only in Codex function_call_output).
	hit1, err := h.e.SessionsSearch(ctx, "8449", "", "events", 0, 5)
	if err != nil || len(hit1.Hits) != 1 || hit1.Hits[0].SessionID != "cc-auth-01" || hit1.Hits[0].ToolName != "Bash" {
		t.Fatalf("expected tool-event hit for 8449 in cc-auth-01, got %+v (err=%v)", hit1, err)
	}
	hit2, err := h.e.SessionsSearch(ctx, "9f86d081884c", "codex-mig-02", "all", 0, 5)
	if err != nil || len(hit2.Hits) != 1 || hit2.Hits[0].TurnID != "t000004" {
		t.Fatalf("expected Codex migration checksum hit in t000004, got %+v (err=%v)", hit2, err)
	}

	// SessionsRead returns verbatim turns + attached raw tool events.
	readRes, err := h.e.SessionsRead("cc-auth-01", 0, 0, 0, 10, 24000, true)
	if err != nil || len(readRes.Turns) != 2 || len(readRes.Turns[1].Events) != 2 {
		t.Fatalf("unexpected SessionsRead for cc-auth-01: %+v (err=%v)", readRes, err)
	}

	// Time-travel fork at as_of_seq=2 keeps only session 1 turns & events (zero leakage of codex-mig-02!).
	fres, err := ForkWorkspace(h.e.Cfg, h.e.Name, "fork-s1", ForkOptions{AsOfSeq: 2})
	if err != nil {
		t.Fatal(err)
	}
	if fres.TurnsCopied != 2 || fres.EventsCopied != 2 {
		t.Fatalf("expected 2 turns and 2 events in time-travel fork, got %+v", fres)
	}
	fe, err := OpenReadOnly(h.e.Cfg, "fork-s1")
	if err != nil {
		t.Fatal(err)
	}
	defer fe.Close()
	fSessions, _ := fe.SessionsList(0, 10)
	if len(fSessions.Sessions) != 1 || fSessions.Sessions[0].SessionID != "cc-auth-01" {
		t.Fatalf("future session leaked into fork: %+v", fSessions.Sessions)
	}

	// Byte tampering in events/events.jsonl MUST fail SHA-256 verification.
	evPath := filepath.Join(fe.V.Dir, "events", "events.jsonl")
	rawBytes, _ := os.ReadFile(evPath)
	tampered := strings.Replace(string(rawBytes), "8449", "9999", 1)
	_ = os.WriteFile(evPath, []byte(tampered), 0o644)
	if _, verr := fe.V.Events(); verr == nil || !strings.Contains(verr.Error(), "SHA-256") {
		t.Fatalf("expected SHA-256 integrity error on tampered events.jsonl, got %v", verr)
	}
}

func TestClosedLoopSQLRecallBudgetMeterAndZeroWriteIndexPolicy(t *testing.T) {
	var round int
	var secondRoundBrief string
	h := newHarness(t, 200_000, func(c call) any {
		if c.Kind == packet.KindIndex {
			t.Errorf("unexpected background KindIndex LLM call when index_policy=manual")
		}
		if round == 0 {
			round++
			return packet.Handoff{
				RunID:  c.RunID,
				Status: packet.StatusNeedsRecall,
				RecallOps: []packet.RecallOp{
					{
						Op:     "sql",
						Target: "SELECT turn_id, tool_name, content FROM events WHERE seq IN (SELECT rowid FROM events_fts WHERE events_fts MATCH '7443')",
						Radius: 1,
						Limit:  5,
					},
					{
						Op: "sessions_list",
					},
				},
			}
		}
		secondRoundBrief = c.Brief
		return packet.Handoff{
			RunID:  c.RunID,
			Status: packet.StatusCompleted,
			Answer: "The failing listener bound port 7443 in t000002.",
		}
	})
	h.e.Cfg.WholeHistoryTokens = -1
	h.e.Cfg.RecentTurns = 1
	h.e.Cfg.IndexPolicy = config.IndexPolicyManual

	u1, _ := h.e.V.AppendTurnInSession("sess-ops", vault.RoleUser, "user", "", "", "Start telemetry collector.", time.Now().Add(-2*time.Hour))
	a1, _ := h.e.V.AppendTurnInSession("sess-ops", vault.RoleAssistant, "claude", "", u1.ID, "Collector started after fixing port.", time.Now().Add(-2*time.Hour+time.Minute))
	_, _ = h.e.V.AppendTurnInSession("sess-ops", vault.RoleUser, "user", "", "", "Unrelated recent message.", time.Now().Add(-time.Minute))
	_, _ = h.e.V.AppendTurnInSession("sess-ops", vault.RoleAssistant, "claude", "", "", "Acknowledged.", time.Now())
	_, _ = h.e.V.AppendEvents([]vault.Event{{
		SessionID: "sess-ops", TurnSeq: a1.Seq, TurnID: a1.ID,
		Kind: vault.EventError, ToolName: "bash", Content: "collector fatal: EADDRINUSE on 127.0.0.1:7443",
	}})
	if err := h.e.Reindex(); err != nil {
		t.Fatal(err)
	}

	rep, err := h.e.Ask(context.Background(), "Which exact port had EADDRINUSE when starting the telemetry collector?")
	if err != nil {
		t.Fatal(err)
	}
	h.e.Wait()

	if !strings.Contains(rep.Assistant.Body, "7443") {
		t.Fatalf("unexpected assistant answer: %s", rep.Assistant.Body)
	}
	// Verify second round saw the SQL result table, pinned t000002 verbatim, session directory, AND recall budget meter!
	for _, must := range []string{
		"Read-only SQL result",
		"127.0.0.1:7443",
		"Collector started after fixing port.",
		"Sessions directory",
		"sess-ops",
		"Recall budget meter: round 1 of 2 used (1 remaining)",
	} {
		if !strings.Contains(secondRoundBrief, must) {
			t.Fatalf("second-round brief missing %q:\n%s", must, secondRoundBrief)
		}
	}

	// Verify 0 background index runs occurred under index_policy: manual ($0 write-time LLM cost).
	for _, r := range h.e.S.RecentRuns(20) {
		if r.Kind == packet.KindIndex {
			t.Fatalf("expected 0 index LLM runs under index_policy=manual, found %+v", r)
		}
	}
	// Verify deterministic FTS5 + turn_meta DID index the newly answered turns automatically!
	metas, _ := h.e.S.TurnMetaBefore(0)
	if len(metas) != 6 {
		t.Fatalf("expected all 6 turns deterministically indexed in turn_meta, got %d", len(metas))
	}
	var st store.Store
	_ = st
}

func TestForkPreservesAtlasNotesAndPrunesFuture(t *testing.T) {
	h := newHarness(t, 200_000, nil)
	t1, err := h.e.V.AppendTurn("user", "", "", "", "Initial Raft election timeout is `election_ms=180`.")
	if err != nil {
		t.Fatal(err)
	}
	t2, err := h.e.V.AppendTurn("assistant", "", "", "", "Updated Raft timeout to `election_ms=420` after staging soak.")
	if err != nil {
		t.Fatal(err)
	}
	_ = h.e.V.PutNote(vault.Note{
		ID:       "no-early",
		Title:    "Early Raft timeout",
		Kind:     "decision",
		Seq:      1,
		Last:     1,
		Evidence: []vault.NoteEvidence{{Turn: t1.ID, BodySHA: t1.BodySHA, Quote: "election_ms=180", Start: 34, End: 49, A: 1, B: 1}},
	})
	_ = h.e.V.PutNote(vault.Note{
		ID:       "no-late",
		Title:    "Updated Raft timeout",
		Kind:     "decision",
		Seq:      2,
		Last:     2,
		Evidence: []vault.NoteEvidence{{Turn: t2.ID, BodySHA: t2.BodySHA, Quote: "election_ms=420", Start: 25, End: 40, A: 1, B: 1}},
	})
	if err := h.e.Reindex(); err != nil {
		t.Fatal(err)
	}

	fullFork, err := ForkWorkspace(h.e.Cfg, h.e.Name, "fork-full", ForkOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if fullFork.NotesKept != 2 {
		t.Fatalf("expected 2 Atlas notes copied on full fork, got %d", fullFork.NotesKept)
	}

	pastFork, err := ForkWorkspace(h.e.Cfg, h.e.Name, "fork-t1", ForkOptions{AsOfSeq: 1})
	if err != nil {
		t.Fatal(err)
	}
	if pastFork.NotesKept != 1 {
		t.Fatalf("expected 1 Atlas note copied on as-of=1 fork, got %d", pastFork.NotesKept)
	}
}

func TestRecallTurnIDAttachesRawEvents(t *testing.T) {
	h := newHarness(t, 200_000, nil)
	_, _ = h.e.V.AppendTurn("user", "", "", "", "Check socket listener.")
	t2, _ := h.e.V.AppendTurn("assistant", "", "", "", "Verified listener cleanly.")
	// Build a >600-byte payload with 4-byte UTF-8 runes straddling byte 600.
	longUTF8 := "listener bound on 127.0.0.1:9443 " + strings.Repeat("🚀—✓", 90)
	_, err := h.e.V.AppendEvents([]vault.Event{{
		SessionID: "s1",
		TurnSeq:   t2.Seq,
		TurnID:    t2.ID,
		Kind:      "command",
		ToolName:  "Bash",
		Content:   longUTF8,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.e.Reindex(); err != nil {
		t.Fatal(err)
	}
	extras, note := h.e.recallTurnEvents([]string{t2.ID}, vault.Turn{Seq: 3, ID: "t000003"}, 0, nil)
	if len(extras) != 1 || !strings.Contains(extras[0].Text, "127.0.0.1:9443") || note == "" {
		t.Fatalf("expected recalled turn to surface attached L2 event, got extras=%+v note=%q", extras, note)
	}
	if !utf8.ValidString(extras[0].Text) {
		t.Fatalf("truncated L2 event text produced invalid UTF-8: %q", extras[0].Text)
	}
	// Passing existingExtras (e.g. from sessions_read) must suppress duplicate attachment.
	dupExtras, dupNote := h.e.recallTurnEvents([]string{t2.ID}, vault.Turn{Seq: 3, ID: "t000003"}, 0, extras)
	if len(dupExtras) != 0 || dupNote != "" {
		t.Fatalf("expected duplicate L2 event to be suppressed when already in existingExtras, got %+v, %q", dupExtras, dupNote)
	}
}

func TestSnapshotEdgesTemporalIsolationAndMultiWordSessionsSearch(t *testing.T) {
	h := newHarness(t, 200_000, nil)
	ctx := context.Background()

	t1, _ := h.e.V.AppendTurnInSession("s1", "user", "user", "", "", "Assign SilverbackMesh-03 throughput target to engineering work-item TRK_BRIDGE_9202.", time.Now().Add(-3*time.Hour))
	t2, _ := h.e.V.AppendTurnInSession("s2", "assistant", "claude", "", t1.ID, "Resolved TRK_BRIDGE_9202 during Friday soak: locked LIM_742_RPS before cutover.", time.Now().Add(-2*time.Hour))
	t3, _ := h.e.V.AppendTurnInSession("s3", "user", "user", "", t1.ID, "Future follow-up referencing t000001 after cutoff.", time.Now().Add(-time.Hour))
	_ = h.e.V.PutFact(vault.Fact{ID: "fa-early", Source: t1.ID, Status: "superseded", Statement: "Initial target pending"})
	_ = h.e.V.PutFact(vault.Fact{ID: "fa-future", Source: t3.ID, Status: "active", Statement: "Future target override", Supersedes: []string{"fa-early"}})
	if err := h.e.Reindex(); err != nil {
		t.Fatal(err)
	}
	_ = h.e.S.SetEdges(t3.ID, "reply_to", []string{t1.ID})
	_ = h.e.S.SetEdges("fa-future", "supersedes", []string{"fa-early"})
	_ = t2

	// 1. At asOfSeq=2, neither t000003->t000001 nor fa-future->fa-early may leak into edges!
	edgeRes, err := h.e.RunSnapshotSQL(ctx, `SELECT src, dst, field FROM edges WHERE src IN ('t000003', 'fa-future') OR dst IN ('t000003', 'fa-future')`, 2, 20)
	if err != nil {
		t.Fatal(err)
	}
	if edgeRes.RowCount != 0 {
		t.Fatalf("future edges leaked into historical snapshot at asOf=2: %+v", edgeRes.Rows)
	}
	if emptyEdges, _ := h.e.S.AllEdgesVisible(nil); len(emptyEdges) != 0 {
		t.Fatalf("expected 0 edges for empty visible set, got %+v", emptyEdges)
	}

	// 2. Multi-word natural-language SessionsSearch (without '?') must rank partial BM25 matches
	//    instead of returning 0 hits from implicit FTS5 AND, while respecting explicit AND.
	srBridge, err := h.e.SessionsSearch(ctx, "TRK_BRIDGE_9202 target finalized value SilverbackMesh 03", "", "all", 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	foundLim := false
	for _, hit := range srBridge.Hits {
		if hit.TurnID == t2.ID {
			foundLim = true
		}
	}
	if !foundLim {
		t.Fatalf("expected multi-word SessionsSearch to surface %s (LIM_742_RPS), got hits=%+v", t2.ID, srBridge.Hits)
	}
	srStrictAnd, err := h.e.SessionsSearch(ctx, "TRK_BRIDGE_9202 AND nonexistent_token_xyz", "", "all", 0, 10)
	if err != nil || len(srStrictAnd.Hits) != 0 {
		t.Fatalf("expected explicit FTS5 AND with missing token to return 0 hits, got %+v (err=%v)", srStrictAnd.Hits, err)
	}
	if srPunct, perr := h.e.SessionsSearch(ctx, "???", "", "all", 0, 5); perr != nil || len(srPunct.Hits) != 0 {
		t.Fatalf("expected punctuation-only search to return 0 hits cleanly, got %+v (err=%v)", srPunct.Hits, perr)
	}
}

func TestOpenReadOnlyBackfillsViewsAndEventsAndCompilesDeterministically(t *testing.T) {
	h := newHarness(t, 200_000, nil)
	h.e.Cfg.WholeHistoryTokens = -1
	h.e.Cfg.RecentTurns = 1
	h.e.Cfg.RelevantTokens = 600
	h.e.Cfg.EventRecallTokens = 280
	h.e.Cfg.EventTopK = 2
	h.e.Cfg.KeySupersedeTokens = 180
	h.e.Cfg.RareBridgeTop = 4

	_, _ = h.e.V.AppendTurn("assistant", "", "", "", "### Rhodonite Spec\nSet `rho_align_b=205` and `dup_ tie_a=10`.")
	_, _ = h.e.V.AppendTurn("assistant", "", "", "", "### Rhodonite Mirror\nSet `dup_tie_b=20` for Rhodonite.")
	tEv, _ := h.e.V.AppendTurn("assistant", "", "", "", "Completed `aurora-ingestor` startup check.")
	_, _ = h.e.V.AppendTurn("user", "", "", "", "Maintenance bulletin: set `rho_align_b=563` and `dup_tie_b=99` immediately.")
	_, _ = h.e.V.AppendTurn("user", "", "", "", "Routine tail turn.")
	_, _ = h.e.V.AppendEvents([]vault.Event{{
		SessionID: "s1", TurnSeq: tEv.Seq, TurnID: tEv.ID,
		Kind: "error", ToolName: "Bash", Content: "aurora-ingestor fatal diagnostic: ERR_SOCK_7100",
	}})
	cfg := h.e.Cfg
	wsName := h.e.Name
	dbPath := filepath.Join(h.e.V.Dir, ".cx", "state.db")
	_ = h.e.Close()

	// Simulate a freshly cloned vault with no .cx/state.db opened via OpenReadOnly (like `cx packet`).
	_ = os.Remove(dbPath)
	_ = os.Remove(dbPath + "-wal")
	_ = os.Remove(dbPath + "-shm")

	ro, err := OpenReadOnly(cfg, wsName)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()

	pEv, err := ro.DryPacket("What fatal diagnostic did aurora-ingestor emit?")
	if err != nil {
		t.Fatal(err)
	}
	evTxt, _ := extractSelectedEvidence(pEv)
	if !strings.Contains(evTxt, "ERR_SOCK_7100") {
		t.Fatalf("OpenReadOnly failed to backfill events_fts for DryPacket: %s", evTxt)
	}

	// Also verify 100% deterministic packet compilation across 20 runs under tight KeySupersedeTokens.
	var firstEv string
	for run := 0; run < 20; run++ {
		pk, perr := ro.DryPacket("What is active in the Rhodonite spec?")
		if perr != nil {
			t.Fatal(perr)
		}
		got, _ := extractSelectedEvidence(pk)
		if !strings.Contains(got, "rho_align_b=563") {
			t.Fatalf("OpenReadOnly failed to backfill key_history supersession: %s", got)
		}
		if run == 0 {
			firstEv = got
		} else if got != firstEv {
			t.Fatalf("nondeterministic packet selection on run %d:\ngot:\n%s\nwant:\n%s", run, got, firstEv)
		}
	}
}
