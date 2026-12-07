package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tommac/contextless/internal/packet"
	"github.com/tommac/contextless/internal/store"
	"github.com/tommac/contextless/internal/vault"
)

func TestPillar1NegationAndZeroOverlapSilentSupersession(t *testing.T) {
	h := newHarness(t, 200_000, nil)
	ctx := context.Background()
	h.e.Cfg.WholeHistoryTokens = -1
	h.e.Cfg.RecentTurns = 1
	h.e.Cfg.RelevantTokens = 600
	h.e.Cfg.KeySupersedeTokens = 260

	t0 := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	seq := 0
	mustTurn := func(sess, role, body string) vault.Turn {
		t.Helper()
		seq++
		tr, err := h.e.V.AppendTurnInSession(sess, role, role, "", "", body, t0.Add(time.Duration(seq*10)*time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		return tr
	}

	// Turn 1: ONLY a negated caution for single-char key X in "Atlas Ingress Router" (no positive X=...).
	t1 := mustTurn("sess-01", vault.RoleAssistant,
		"### Atlas Ingress Router Specification\nIn the Atlas Ingress Router, never set X=999 under burst traffic because queue pinning stalls workers.")
	// Turn 2: Coordinate negated list + post-predicate negations + fenced code block & bullet list negations (all must be rejected).
	mustTurn("sess-02", vault.RoleAssistant,
		"Safety checklist: never set X=888, Y=777, or Z=666. Also X=555 is forbidden in staging, and pool_cap=444 must never be used.\n\n"+
			"Do NOT apply the deprecated snippet below:\n```env\nX=333\nfence_cap: 222\n```\n\n"+
			"Never configure any of these bullet overrides:\n- bullet_k=111\n- bullet_yaml: 909")
	// Turn 3: Contrastive comma resets ("Instead of ..., set ..." and "Do not ..., instead set ...").
	mustTurn("sess-03", vault.RoleUser,
		"Instead of pool_cap=444, set pool_cap=64. Do not set retry_ms=9000, instead set retry_ms=250.")
	// Turn 4..11: Heavy vocabulary distractors on "Atlas Ingress Router" crowding out unlinked turns.
	for d := 1; d <= 8; d++ {
		mustTurn(fmt.Sprintf("sess-dist-%d", d), vault.RoleAssistant,
			fmt.Sprintf("Atlas Ingress Router canary soak #%d: TLS handshakes, latency histograms, and worker queues remained nominal.", d))
	}
	// Turn 12: Zero-shared-topic-word silent update for X (shares ZERO words with question below, not even "set" or "Atlas")!
	tUpdate := mustTurn("sess-ops", vault.RoleUser,
		"Thursday maintenance bulletin #412: apply X=128 immediately.")
	// Turn 13: Routine tail turn so recent_turns=1 holds neither t1 nor tUpdate.
	mustTurn("sess-tail", vault.RoleAssistant,
		"Completed routine changelog verification.")

	if err := h.e.Reindex(); err != nil {
		t.Fatal(err)
	}

	// 1. Raw unscoped FTS5 on topic words finds t1 + distractors and completely misses tUpdate ("apply X=128").
	rawTopicFTS, err := h.e.RunSnapshotSQL(ctx,
		`SELECT id, body FROM turns_fts WHERE turns_fts MATCH '"Atlas" AND "Ingress" AND "Router"' ORDER BY bm25(turns_fts) LIMIT 12`, 0, 15)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rawTopicFTS.Rows {
		if strings.Contains(fmt.Sprint(row[1]), "128") {
			t.Fatalf("expected raw topic FTS5 to miss zero-overlap X=128 update, got %+v", rawTopicFTS.Rows)
		}
	}

	// 2. Materialized key_history rejects all negated lures (999, 888, 777, 666, 555, 444, 9000)
	//    while preserving X=128, pool_cap=64, and retry_ms=250.
	xHist, err := h.e.RunSnapshotSQL(ctx, `SELECT raw_value, status, turn_id FROM key_history WHERE key = 'x'`, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if xHist.RowCount != 1 || xHist.Rows[0][0] != "128" || xHist.Rows[0][1] != "active" || xHist.Rows[0][2] != tUpdate.ID {
		t.Fatalf("expected single active X=128 row in key_history, got %+v", xHist.Rows)
	}
	yzHist, err := h.e.RunSnapshotSQL(ctx, `SELECT key, raw_value FROM key_history WHERE key IN ('y', 'z', 'fence_cap', 'bullet_k', 'bullet_yaml')`, 0, 10)
	if err != nil || yzHist.RowCount != 0 {
		t.Fatalf("negated coordinate/fenced/bullet keys leaked into key_history: %+v (err=%v)", yzHist.Rows, err)
	}
	contrastRes, err := h.e.RunSnapshotSQL(ctx, `SELECT key, raw_value FROM key_history WHERE key IN ('pool_cap', 'retry_ms') AND status = 'active' ORDER BY key`, 0, 10)
	if err != nil || contrastRes.RowCount != 2 ||
		contrastRes.Rows[0][1] != "64" || contrastRes.Rows[1][1] != "250" {
		t.Fatalf("expected contrastive positive clauses pool_cap=64 and retry_ms=250, got %+v (err=%v)", contrastRes.Rows, err)
	}

	// 3. 1-pass compiler (KeySupersedeTokens) bridges negated caution in t1 ("never set X=999")
	//    to zero-overlap active tUpdate ("apply X=128") even when the question shares ZERO words with tUpdate!
	pkt, err := h.e.DryPacket("In the Atlas Ingress Router specification, what value is configured under burst traffic?")
	if err != nil {
		t.Fatal(err)
	}
	evText, _ := extractSelectedEvidence(pkt)
	if !strings.Contains(evText, "X=128") || !strings.Contains(evText, "active update x=128") {
		t.Fatalf("expected 1-pass compiler to bridge negated X=999 caution to zero-overlap X=128, got:\n%s", evText)
	}

	// 4. Delta-Guard bridges an Atlas note recording only the negated caution ("never set X=999")
	//    to the later unindexed zero-overlap X=128 turn!
	turns, _ := h.e.V.Turns()
	quote := "never set X=999"
	qStart := strings.Index(t1.Body, quote)
	note := vault.Note{
		ID:    "no-ingress-x",
		Title: "Atlas Ingress Router: never set X=999",
		Kind:  "decision",
		Seq:   t1.Seq,
		Last:  t1.Seq,
		Evidence: []vault.NoteEvidence{{
			Turn: t1.ID, BodySHA: t1.BodySHA, Quote: quote,
			Start: qStart, End: qStart + len(quote), A: 1, B: 1,
		}},
	}
	deltas := packet.DetectUnindexedNoteUpdates([]vault.Note{note}, packet.AtlasRevisions{}, turns, 0)
	dc, ok := deltas[note.ID]
	if !ok || len(dc.Refs) == 0 || !strings.HasPrefix(dc.Refs[0], tUpdate.ID) {
		t.Fatalf("expected Delta-Guard to flag zero-overlap X=128 update on negated note, got %+v", deltas)
	}

	// 5. Chronological retraction safety: if an earlier turn sets legacy_k=77 and a LATER turn
	//    explicitly forbids legacy_k=77 ("never set legacy_k=77"), KeySupersedeTokens must NOT
	//    re-inject the earlier turn claiming it supersedes the later rollback!
	mustTurn("sess-ret-1", vault.RoleAssistant, "Legacy Canary Subsystem initial config: set legacy_k=77.")
	mustTurn("sess-ret-2", vault.RoleUser, "Emergency rollback for Legacy Canary Subsystem: never set legacy_k=77 in production!")
	mustTurn("sess-ret-3", vault.RoleAssistant, "Acknowledged routine status.")
	if err := h.e.Reindex(); err != nil {
		t.Fatal(err)
	}
	retPkt, err := h.e.DryPacket("What happened in the Emergency rollback for Legacy Canary Subsystem?")
	if err != nil {
		t.Fatal(err)
	}
	retEv, _ := extractSelectedEvidence(retPkt)
	if strings.Contains(retEv, "active update legacy_k=77") || strings.Contains(retEv, "active setting legacy_k=77") {
		t.Fatalf("KeySupersedeTokens falsely promoted earlier legacy_k=77 over later rollback prohibition:\n%s", retEv)
	}
}

func TestPillar2AsOfSnapshotAndForkWithoutReadBoundarySkew(t *testing.T) {
	h := newHarness(t, 200_000, nil)
	ctx := context.Background()
	h.e.Cfg.WholeHistoryTokens = -1
	h.e.Cfg.RecentTurns = 1
	h.e.Cfg.RelevantTokens = 800
	h.e.Cfg.WorkingSetWindow = 4

	t0 := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	mustTurn := func(sess, role, body string, minOff int) vault.Turn {
		t.Helper()
		tr, err := h.e.V.AppendTurnInSession(sess, role, role, "", "", body, t0.Add(time.Duration(minOff)*time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		return tr
	}

	// Historical timeline (Turns 1..3 in sess-early)
	t1 := mustTurn("sess-early", vault.RoleUser, "Configure primary database cache.", 0)
	t2 := mustTurn("sess-early", vault.RoleAssistant, "Configured database X=20 with Redis.", 5)
	t3 := mustTurn("sess-early", vault.RoleAssistant, "Verified early database listener.", 10)

	_ = h.e.V.PutEntity(vault.Entity{ID: "en-redis", Name: "Redis", Kind: "system", Body: "Early database cache"})
	_ = h.e.V.PutCard(vault.Card{Turn: t2.ID, BodySHA: t2.BodySHA, Summary: "Early Redis config", Mentions: []string{"en-redis"}})
	// Atom-anchored early fact ("t000002#a1")!
	_ = h.e.V.PutFact(vault.Fact{
		ID: "fa-early", Source: t2.ID + "#a1", Status: "superseded",
		Statement: "Database cache uses Redis with X=20", Quote: "Configured database X=20 with Redis.",
		Entities: []string{"en-redis"},
	})
	_ = h.e.V.PutDecision(vault.Decision{
		ID: "de-early", Source: t2.ID + "#a1", Status: "superseded",
		Statement: "Keep database X=20 for initial rollout", Quote: "Configured database X=20",
	})

	// Future timeline (Turns 4..6 in sess-future) — must be 100% invisible at -as-of 3!
	t4 := mustTurn("sess-future", vault.RoleUser, "Migrate database cache to QuantumKV.", 90)
	t5 := mustTurn("sess-future", vault.RoleAssistant, "Switched database X=128 on QuantumKV.", 95)
	t6 := mustTurn("sess-future", vault.RoleAssistant, "Future cutover complete.", 100)
	_ = t1
	_ = t4

	_ = h.e.V.PutEntity(vault.Entity{ID: "en-quantum", Name: "QuantumKV", Kind: "system", Body: "Future database engine"})
	_ = h.e.V.PutEntity(vault.Entity{ID: "en-unlinked-fut", Name: "UnlinkedFutureDB", Kind: "system", Body: "Standalone future database cache entity with zero incoming edges"})
	// Seed 10 future entities matching "database cache" to test Entity FTS LIMIT=6 crowding skew!
	var futEntIDs []string
	futEntIDs = append(futEntIDs, "en-quantum")
	for i := 1; i <= 10; i++ {
		eid := fmt.Sprintf("en-fut-%02d", i)
		futEntIDs = append(futEntIDs, eid)
		_ = h.e.V.PutEntity(vault.Entity{ID: eid, Name: fmt.Sprintf("FutureDatabaseCache%02d", i), Kind: "system", Body: "Future database cache entity"})
	}
	_ = h.e.V.PutCard(vault.Card{Turn: t5.ID, BodySHA: t5.BodySHA, Summary: "Future QuantumKV cutover", Mentions: futEntIDs})
	// Seed 10 future atom-anchored facts matching "database" to test FTS LIMIT=8 crowding skew!
	for i := 1; i <= 10; i++ {
		fid := fmt.Sprintf("fa-fut-%02d", i)
		var sup []string
		if i == 1 {
			sup = []string{"fa-early"}
		}
		_ = h.e.V.PutFact(vault.Fact{
			ID: fid, Source: t5.ID + "#a1", Status: "active",
			Statement:  fmt.Sprintf("Future database QuantumKV shard %d uses X=128", i),
			Quote:      "Switched database X=128 on QuantumKV.",
			Entities:   []string{"en-quantum"},
			Supersedes: sup,
		})
	}
	_ = h.e.V.PutDecision(vault.Decision{
		ID: "de-future", Source: t5.ID + "#a1", Status: "active",
		Statement: "Adopt QuantumKV with X=128", Quote: "Switched database X=128 on QuantumKV.",
		Supersedes: []string{"de-early"},
	})
	_, _ = h.e.V.AppendEvents([]vault.Event{
		{SessionID: "sess-early", TurnSeq: t3.Seq, TurnID: t3.ID, Kind: vault.EventCommand, ToolName: "bash", Content: "redis-cli -p 6379 ping"},
		{SessionID: "sess-future", TurnSeq: t6.Seq, TurnID: t6.ID, Kind: vault.EventCommand, ToolName: "bash", Content: "quantumctl --port=9449 status"},
	})

	if err := h.e.Reindex(); err != nil {
		t.Fatal(err)
	}
	// Inject a de-* edge and future atom_signals to test edge & working-set isolation at -as-of 3!
	_ = h.e.S.SetEdges("de-early", "superseded_by", []string{"de-future"})
	_ = h.e.S.LogSignals([]store.AtomSignal{
		{FocusTurn: t6.ID, AtomID: t5.ID + "#a1", Signal: "recalled", Lane: "recall"},
		{FocusTurn: t6.ID, AtomID: t3.ID + "#a1", Signal: "cited_verified", Lane: "respond"},
	})

	// 1. Negative -as-of must be rejected everywhere (never treated as 0 = latest!).
	if _, err := h.e.RunSnapshotSQL(ctx, "SELECT 1", -1, 5); err == nil {
		t.Fatal("expected RunSnapshotSQL to reject negative asOfSeq")
	}
	if _, err := h.e.SessionsList(-1, 5); err == nil {
		t.Fatal("expected SessionsList to reject negative asOfSeq")
	}
	if _, err := h.e.SessionsSearch(ctx, "database", "", "all", -1, 5); err == nil {
		t.Fatal("expected SessionsSearch to reject negative asOfSeq")
	}
	if _, err := h.e.SessionsRead("", 0, 0, -1, 5, 4000, true); err == nil {
		t.Fatal("expected SessionsRead to reject negative asOfSeq")
	}
	if _, err := h.e.DryPacketAsOf("database", -1); err == nil {
		t.Fatal("expected DryPacketAsOf to reject negative asOfSeq")
	}
	if _, err := h.e.ExplainAsOf("database", nil, -1); err == nil {
		t.Fatal("expected ExplainAsOf to reject negative asOfSeq")
	}
	if _, err := ForkWorkspace(h.e.Cfg, h.e.Name, "bad-fork", ForkOptions{AsOfSeq: -1}); err == nil {
		t.Fatal("expected ForkWorkspace to reject negative AsOfSeq")
	}
	if _, err := h.e.S.QueryKeyHistory("x", -1); err == nil {
		t.Fatal("expected QueryKeyHistory to reject negative asOfSeq")
	}
	if _, err := h.e.S.ListActiveKeys("", -1, 10); err == nil {
		t.Fatal("expected ListActiveKeys to reject negative asOfSeq")
	}
	if _, err := h.e.S.AllKeyHistoryAsOf(-1); err == nil {
		t.Fatal("expected AllKeyHistoryAsOf to reject negative asOfSeq")
	}

	// 2. Snapshot SQL at -as-of 3: zero future atom-anchored facts/decisions/edges/events!
	fSQL, err := h.e.RunSnapshotSQL(ctx, `SELECT id, status FROM facts`, 3, 20)
	if err != nil || fSQL.RowCount != 1 || fSQL.Rows[0][0] != "fa-early" || fSQL.Rows[0][1] != "active" {
		t.Fatalf("expected only fa-early (active) at asOf=3, got %+v (err=%v)", fSQL.Rows, err)
	}
	dSQL, err := h.e.RunSnapshotSQL(ctx, `SELECT id, status FROM decisions`, 3, 20)
	if err != nil || dSQL.RowCount != 1 || dSQL.Rows[0][0] != "de-early" || dSQL.Rows[0][1] != "active" {
		t.Fatalf("expected only de-early (active) at asOf=3, got %+v (err=%v)", dSQL.Rows, err)
	}
	eSQL, err := h.e.RunSnapshotSQL(ctx, `SELECT src, dst FROM edges WHERE dst LIKE 'de-%' OR src LIKE 'fa-fut-%'`, 3, 20)
	if err != nil || eSQL.RowCount != 0 {
		t.Fatalf("future de-* or fa-fut-* edges leaked at asOf=3: %+v (err=%v)", eSQL.Rows, err)
	}

	// 3. DryPacketAsOf(..., 3) eliminates read-boundary skew:
	//    - fa-early is NOT crowded out by the 10 future fa-fut-* facts
	//    - en-quantum (future entity) and de-future are absent
	//    - WorkingSetAtomsBefore(4, 4, 8) returns 0 future signals from t000006
	wsAt3, err := h.e.S.WorkingSetAtomsBefore(4, 4, 8)
	if err != nil || len(wsAt3) != 0 {
		t.Fatalf("future atom_signals from t000006 leaked into WorkingSetAtomsBefore(before=4): %+v (err=%v)", wsAt3, err)
	}
	pktAt3, err := h.e.DryPacketAsOf("What database cache entity, fact, and X value are active?", 3)
	if err != nil {
		t.Fatal(err)
	}
	evAt3, _ := extractSelectedEvidence(pktAt3)
	if !strings.Contains(evAt3, "fa-early") || !strings.Contains(evAt3, "de-early") || !strings.Contains(evAt3, "Redis") {
		t.Fatalf("historical packet at asOf=3 lost early fact/decision/entity due to read-boundary skew:\n%s", evAt3)
	}
	for _, forbidden := range []string{"QuantumKV", "en-quantum", "en-fut-", "en-unlinked-fut", "UnlinkedFutureDB", "fa-fut-", "de-future", "X=128", "9449"} {
		if strings.Contains(evAt3, forbidden) {
			t.Fatalf("future token %q leaked into DryPacketAsOf(3):\n%s", forbidden, evAt3)
		}
	}

	// 3b. ExplainAsOf(3) and timeline recall at seq=4 must have zero future leakage, and
	//     in-place ledger retraction at the same turn seq must invalidate SnapshotDB cache immediately!
	expAt3, err := h.e.ExplainAsOf("What database cache entity is active?", nil, 3)
	if err != nil {
		t.Fatal(err)
	}
	for _, kv := range expAt3.ActiveKeyViews {
		if kv.TurnSeq > 3 || kv.RawValue == "128" {
			t.Fatalf("future ActiveKeyViews leaked into ExplainAsOf(3): %+v", expAt3.ActiveKeyViews)
		}
	}
	_, tlExtras, _ := h.e.ExecuteRecallOps([]packet.RecallOp{{Op: "timeline", Target: "database"}}, vault.Turn{ID: "t000004", Seq: 4}, nil)
	if len(tlExtras) != 1 || strings.Contains(tlExtras[0].Text, "QuantumKV") || strings.Contains(tlExtras[0].Text, "fa-fut-") || !strings.Contains(tlExtras[0].Text, "[active] fact fa-early") {
		t.Fatalf("timeline recall_op leaked future atom-anchored records or failed to reconstruct active status at seq<4: %+v", tlExtras)
	}
	// Mutate de-future in-place to retracted without adding any new turn; LedgerSig MUST invalidate cached SnapshotDB!
	_ = h.e.V.PutDecision(vault.Decision{
		ID: "de-future", Source: t5.ID + "#a1", Status: "retracted",
		Statement: "Adopt QuantumKV with X=128", Quote: "Switched database X=128 on QuantumKV.",
		Supersedes: []string{"de-early"},
	})
	dLiveAfterRetract, err := h.e.RunSnapshotSQL(ctx, `SELECT status FROM decisions WHERE id = 'de-future'`, 0, 5)
	if err != nil || dLiveAfterRetract.RowCount != 1 || dLiveAfterRetract.Rows[0][0] != "retracted" {
		t.Fatalf("in-place ledger retraction failed to invalidate SnapshotDB cache: %+v (err=%v)", dLiveAfterRetract.Rows, err)
	}
	// Restore de-future to active for fork check below.
	_ = h.e.V.PutDecision(vault.Decision{
		ID: "de-future", Source: t5.ID + "#a1", Status: "active",
		Statement: "Adopt QuantumKV with X=128", Quote: "Switched database X=128 on QuantumKV.",
		Supersedes: []string{"de-early"},
	})

	// 4. Time-travel fork at AsOfSeq=3 prunes atom-anchored future facts/decisions/entities!
	fk, err := ForkWorkspace(h.e.Cfg, h.e.Name, "fork-at-3", ForkOptions{AsOfSeq: 3})
	if err != nil {
		t.Fatal(err)
	}
	if fk.TurnsCopied != 3 || fk.FactsKept != 1 || fk.DecisionsKept != 1 || fk.EventsCopied != 1 {
		t.Fatalf("unexpected time-travel fork counts at asOf=3: %+v", fk)
	}

	// 5. Fresh git-clone simulation (no .cx/state.db) opened read-only backfills turn_meta cleanly.
	cfg := h.e.Cfg
	wsName := h.e.Name
	dbPath := filepath.Join(h.e.V.Dir, ".cx", "state.db")
	_ = h.e.Close()
	_ = os.Remove(dbPath)
	_ = os.Remove(dbPath + "-wal")
	_ = os.Remove(dbPath + "-shm")

	ro, err := OpenReadOnly(cfg, wsName)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	sl3, err := ro.SessionsList(3, 10)
	if err != nil || len(sl3.Sessions) != 1 || sl3.Sessions[0].SessionID != "sess-early" || sl3.SnapshotRoot == "" {
		t.Fatalf("fresh read-only open failed to reconstruct SessionsList(3) + SnapshotRoot: %+v (err=%v)", sl3, err)
	}
}

func TestPillar3ByteVerifiedQuotesAndWatchedReceipts(t *testing.T) {
	h := newHarness(t, 200_000, nil)
	t1, _ := h.e.V.AppendTurn(vault.RoleUser, "user", "", "", "For the billing ledger pipeline, set batch_limit=50.")
	_, _ = h.e.V.AppendTurn(vault.RoleAssistant, "claude", "", t1.ID, "Confirmed billing ledger setting.")
	if err := h.e.Reindex(); err != nil {
		t.Fatal(err)
	}

	// Pin SHA-256 verified evidence spans and create:
	//   1) A live watched receipt whose answer is natural prose ("The limit is 50." — no `=` sign!)
	//   2) A historical receipt pinned at -as-of 2
	evs := h.e.PinReceiptEvidence("In the billing ledger pipeline, what is batch_limit?", 2, 2)
	if len(evs) == 0 {
		t.Fatal("expected PinReceiptEvidence to pin t000001")
	}
	liveRcpt, err := h.e.CreateReceipt(
		"In the billing ledger pipeline, what is batch_limit?",
		"", "The limit is 50.", 0, evs, nil, "", "",
	)
	if err != nil {
		t.Fatal(err)
	}
	histRcpt, err := h.e.CreateReceipt(
		"As of turn 2, what was batch_limit?",
		"", "batch_limit=50", 2, evs, nil, "", "",
	)
	if err != nil {
		t.Fatal(err)
	}

	// Step A: Append a NEGATED caution sharing all topic words ("never set batch_limit=9999").
	// Must produce ZERO false-positive stale alerts!
	tNeg, _ := h.e.V.AppendTurn(vault.RoleUser, "user", "", "", "In the billing ledger pipeline, never set batch_limit=9999.")
	_ = h.e.Reindex()
	negAlerts, err := h.e.CheckStaleReceipts(tNeg, nil, nil)
	if err != nil || len(negAlerts) != 0 {
		t.Fatalf("negated caution falsely invalidated watched receipt: %+v (err=%v)", negAlerts, err)
	}

	// Step B: Append a ZERO-TOPIC-OVERLAP silent supersession ("set batch_limit=250").
	// Live receipt MUST become stale; historical -as-of=2 receipt MUST remain current!
	tSup, _ := h.e.V.AppendTurn(vault.RoleUser, "user", "", "", "Nightly ops hotfix: set batch_limit=250.")
	_ = h.e.Reindex()
	supAlerts, err := h.e.CheckStaleReceipts(tSup, nil, nil)
	if err != nil || len(supAlerts) != 1 || supAlerts[0].ReceiptID != liveRcpt.ID {
		t.Fatalf("expected zero-overlap silent supersession to invalidate live receipt %s, got alerts=%+v (err=%v)", liveRcpt.ID, supAlerts, err)
	}
	gotLive, _, _ := h.e.S.GetReceipt(liveRcpt.ID)
	gotHist, _, _ := h.e.S.GetReceipt(histRcpt.ID)
	if gotLive.Status != "stale" || gotHist.Status != "current" {
		t.Fatalf("expected live=stale and hist=current, got live=%s hist=%s", gotLive.Status, gotHist.Status)
	}

	// Step B2: Single-letter English article collision guard ("a=1" in unrelated turn must NOT
	//          falsely attach key_value a=1 to a prose Q&A containing "a" and "1")!
	_, _ = h.e.V.AppendTurn(vault.RoleUser, "user", "", "", "Matrix calibration constant: set a=1 and i=2.")
	_ = h.e.Reindex()
	articleRcpt, err := h.e.CreateReceipt(
		"How many standby nodes are in a failover group?",
		"", "There is 1 standby node in the group.", 0, nil, nil, "", "",
	)
	if err != nil {
		t.Fatal(err)
	}
	tMatrixUpdate, _ := h.e.V.AppendTurn(vault.RoleUser, "user", "", "", "Matrix calibration hotfix: set a=9.")
	_ = h.e.Reindex()
	articleAlerts, err := h.e.CheckStaleReceipts(tMatrixUpdate, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, al := range articleAlerts {
		if al.ReceiptID == articleRcpt.ID {
			t.Fatalf("unrelated single-letter key a=1 -> a=9 falsely invalidated English prose receipt: %+v", al)
		}
	}

	// Step B3: Explicitly negating/prohibiting the CURRENTLY WATCHED value ("never set batch_limit=250")
	//          MUST invalidate a receipt asserting batch_limit=250!
	evs250 := h.e.PinReceiptEvidence("In the billing ledger pipeline, what is batch_limit?", 0, 2)
	rcpt250, err := h.e.CreateReceipt(
		"In the billing ledger pipeline, what is batch_limit now?",
		"", "It is 250.", 0, evs250, nil, "", "",
	)
	if err != nil {
		t.Fatal(err)
	}
	tForbidActive, _ := h.e.V.AppendTurn(vault.RoleUser, "user", "", "", "Emergency advisory: never set batch_limit=250 in production!")
	_ = h.e.Reindex()
	forbidAlerts, err := h.e.CheckStaleReceipts(tForbidActive, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	found250 := false
	for _, al := range forbidAlerts {
		if al.ReceiptID == rcpt250.ID {
			found250 = true
		}
	}
	if !found250 {
		t.Fatalf("explicit prohibition of watched value batch_limit=250 failed to invalidate receipt %s: %+v", rcpt250.ID, forbidAlerts)
	}

	// Step C: Verify cryptographic SHA-256 anchor AND on-disk SnapshotRoot checks pass before tampering,
	//         and BOTH fail on 1-byte tamper (even on an uncited turn inside 1..SnapshotSeq)!
	diffOK, err := h.e.DiffReceiptSince(liveRcpt.ID)
	if err != nil || !diffOK.OriginalVerified || !diffOK.SnapshotMatch {
		t.Fatalf("expected intact SHA-256 verification before tamper, got %+v (err=%v)", diffOK, err)
	}
	// First tamper uncited t000002.md (inside liveRcpt.SnapshotSeq=2): SnapshotMatch MUST fail!
	t2Path := filepath.Join(h.e.V.Dir, vault.TurnPath("t000002"))
	origT2, err := os.ReadFile(t2Path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(t2Path, []byte(strings.Replace(string(origT2), "Confirmed", "Corrupted", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	diffUncitedTamper, err := h.e.DiffReceiptSince(liveRcpt.ID)
	_ = os.WriteFile(t2Path, origT2, 0o644)
	if err != nil || diffUncitedTamper.SnapshotMatch {
		t.Fatalf("expected DiffReceiptSince SnapshotMatch=false when uncited turn in snapshot was tampered on disk, got %+v (err=%v)", diffUncitedTamper, err)
	}

	t1Path := filepath.Join(h.e.V.Dir, vault.TurnPath(t1.ID))
	origBytes, err := os.ReadFile(t1Path)
	if err != nil {
		t.Fatal(err)
	}
	tampered := strings.Replace(string(origBytes), "batch_limit=50", "batch_limit=51", 1)
	if err := os.WriteFile(t1Path, []byte(tampered), 0o644); err != nil {
		t.Fatal(err)
	}
	defer os.WriteFile(t1Path, origBytes, 0o644)

	if _, terr := h.e.V.Turn(t1.ID); terr == nil {
		t.Fatal("expected vault.Turn to fail SHA-256 check after 1-byte edit on disk")
	}
	diffTampered, err := h.e.DiffReceiptSince(liveRcpt.ID)
	if err != nil || diffTampered.OriginalVerified || diffTampered.SnapshotMatch {
		t.Fatalf("expected DiffReceiptSince to detect SHA-256 tamper on both OriginalVerified and SnapshotMatch, got %+v (err=%v)", diffTampered, err)
	}
}

func TestPillar4EvolveStrictThreeWaySplitDiscipline(t *testing.T) {
	h := newHarness(t, 200_000, nil)
	h.e.Cfg.IndexPolicy = "manual"
	h.e.Cfg.WholeHistoryTokens = -1
	h.e.Cfg.RecentTurns = 1

	for i := 1; i <= 8; i++ {
		_, _ = h.e.V.AppendTurn(vault.RoleUser, "user", "", "", fmt.Sprintf("Subsystem-%d uses token VAL_%d.", i, 100+i))
	}
	_ = h.e.Reindex()

	// 1. Duplicate probe IDs must be rejected so Train/Val/Held-Out cannot overlap.
	dupProbes := []EvolveProbe{
		{ID: "p1", Category: "c1", Question: "Subsystem-1?", RequiredAll: []string{"VAL_101"}},
		{ID: "p2", Category: "c2", Question: "Subsystem-2?", RequiredAll: []string{"VAL_102"}},
		{ID: "p3", Category: "c3", Question: "Subsystem-3?", RequiredAll: []string{"VAL_103"}},
		{ID: "p4", Category: "c4", Question: "Subsystem-4?", RequiredAll: []string{"VAL_104"}},
		{ID: "p5", Category: "c5", Question: "Subsystem-5?", RequiredAll: []string{"VAL_105"}},
		{ID: "p1", Category: "c6", Question: "Subsystem-6?", RequiredAll: []string{"VAL_106"}},
	}
	if _, err := h.e.Evolve(dupProbes, EvolveOptions{Patience: 5, RelevantTokens: 400}); err == nil {
		t.Fatal("expected duplicate probe ID across splits to be rejected")
	}

	// 1b. Duplicate normalized Questions across splits (even with distinct IDs!) must be rejected
	//     so identical queries cannot leak from Train/Val into Locked Blind Held-Out!
	dupQuestionProbes := []EvolveProbe{
		{ID: "q1", Category: "c1", Question: "What token does Subsystem-1 use?", RequiredAll: []string{"VAL_101"}},
		{ID: "q2", Category: "c2", Question: "What token does Subsystem-2 use?", RequiredAll: []string{"VAL_102"}},
		{ID: "q3", Category: "c3", Question: "  what token does   subsystem-1 use? ", RequiredAll: []string{"VAL_101"}},
	}
	if _, err := h.e.Evolve(dupQuestionProbes, EvolveOptions{Patience: 5, RelevantTokens: 400}); err == nil {
		t.Fatal("expected duplicate question across Train and Held-Out splits to be rejected")
	}

	// 1c. Explicit TrainProbes / ValProbes / HeldOutProbes work for 3 probes (1/1/1) and reject cross-split leaks!
	explicitRep, err := h.e.Evolve(nil, EvolveOptions{
		Patience:       5,
		RelevantTokens: 400,
		TrainProbes:    []EvolveProbe{{ID: "ex-tr", Question: "What token does Subsystem-1 use?", RequiredAll: []string{"VAL_101"}}},
		ValProbes:      []EvolveProbe{{ID: "ex-vl", Question: "What token does Subsystem-2 use?", RequiredAll: []string{"VAL_102"}}},
		HeldOutProbes:  []EvolveProbe{{ID: "ex-ho", Question: "What token does Subsystem-3 use?", RequiredAll: []string{"VAL_103"}}},
	})
	if err != nil || explicitRep.TrainCount != 1 || explicitRep.ValCount != 1 || explicitRep.HeldOutCount != 1 {
		t.Fatalf("explicit 1/1/1 splits failed: rep=%+v err=%v", explicitRep, err)
	}

	// 1d. Local-window negation check in scoreTextAgainstProbe: an unrelated "never" in a far-away
	//     paragraph must NOT excuse an unnegated ForbiddenStale value!
	farAwayNoise := strings.Repeat("Routine shard telemetry remained nominal across all regional racks. ", 6) + "Worker queues never stalled."
	rawOK, cleanOK, _, _ := scoreTextAgainstProbe(
		"Subsystem-1 active config: pool_size=999 and token VAL_101.\n\n"+farAwayNoise,
		EvolveProbe{Question: "Subsystem-1?", RequiredAll: []string{"VAL_101"}, ForbiddenStale: []string{"999"}},
	)
	if !rawOK || cleanOK {
		t.Fatalf("expected far-away 'never' not to excuse affirmative ForbiddenStale=999 (raw=%v clean=%v)", rawOK, cleanOK)
	}

	// 2. Singleton categories (6 probes across 6 distinct categories) must populate
	//    Train (2), Val (2), AND Locked Blind Held-Out (2) evenly instead of starving Held-Out!
	singletonProbes := []EvolveProbe{
		{ID: "s1", Category: "unique-1", Question: "What token does Subsystem-1 use?", RequiredAll: []string{"VAL_101"}},
		{ID: "s2", Category: "unique-2", Question: "What token does Subsystem-2 use?", RequiredAll: []string{"VAL_102"}},
		{ID: "s3", Category: "unique-3", Question: "What token does Subsystem-3 use?", RequiredAll: []string{"VAL_103"}},
		{ID: "s4", Category: "unique-4", Question: "What token does Subsystem-4 use?", RequiredAll: []string{"VAL_104"}},
		{ID: "s5", Category: "unique-5", Question: "What token does Subsystem-5 use?", RequiredAll: []string{"VAL_105"}},
		{ID: "s6", Category: "unique-6", Question: "What token does Subsystem-6 use?", RequiredAll: []string{"VAL_106"}},
	}
	origRelevant := h.e.Cfg.RelevantTokens
	rep, err := h.e.Evolve(singletonProbes, EvolveOptions{Patience: 5, RelevantTokens: 400, Seed: 7})
	if err != nil {
		t.Fatal(err)
	}
	if rep.TrainCount != 2 || rep.ValCount != 2 || rep.HeldOutCount != 2 || rep.HeldOutWinner.Total != 2 {
		t.Fatalf("expected 2/2/2 Train/Val/HeldOut split on 6 singleton categories, got tr=%d vl=%d ho=%d",
			rep.TrainCount, rep.ValCount, rep.HeldOutCount)
	}
	if h.e.Cfg.RelevantTokens != origRelevant {
		t.Fatalf("Evolve mutated engine config: got %d, want %d", h.e.Cfg.RelevantTokens, origRelevant)
	}
	if runs := h.e.S.RecentRuns(10); len(runs) != 0 {
		t.Fatalf("expected $0 / 0 LLM runs during cx evolve, found %+v", runs)
	}
}

func TestPillar2WatchQuestionAsOfIsolatesModelPrompt(t *testing.T) {
	var seenBrief string
	h := newHarness(t, 200_000, func(c call) any {
		if c.Kind == packet.KindIndex {
			return packet.IndexHandoff{RunID: c.RunID, Status: "completed"}
		}
		seenBrief = c.Brief
		return done(c, "At turn 2, X was 20.")
	})
	h.e.Cfg.WholeHistoryTokens = -1
	h.e.Cfg.RecentTurns = 2
	_, _ = h.e.V.AppendTurn(vault.RoleUser, "user", "", "", "Configure early cache.")
	_, _ = h.e.V.AppendTurn(vault.RoleAssistant, "alpha", "", "", "Early cache set X=20.")
	_, _ = h.e.V.AppendTurn(vault.RoleUser, "user", "", "", "Future secret migration.")
	_, _ = h.e.V.AppendTurn(vault.RoleAssistant, "alpha", "", "", "Future secret set X=9999 on QuantumVault.")
	_ = h.e.Reindex()

	rcpt, _, err := h.e.WatchQuestion(context.Background(), "What was X in early cache?", 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	if rcpt.AsOfSeq != 2 || rcpt.SnapshotSeq != 2 {
		t.Fatalf("expected historical receipt pinned at seq 2, got %+v", rcpt)
	}
	if !strings.Contains(seenBrief, "X=20") || strings.Contains(seenBrief, "QuantumVault") || strings.Contains(seenBrief, "9999") {
		t.Fatalf("WatchQuestion(asOf=2) leaked future turns into model brief:\n%s", seenBrief)
	}
}
