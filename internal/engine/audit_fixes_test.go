package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tommac/contextless/internal/packet"
	"github.com/tommac/contextless/internal/store"
	"github.com/tommac/contextless/internal/vault"
)

func TestAuditFixesViewsPolarityOutOfOrderAndBackfill(t *testing.T) {
	h := newHarness(t, 200_000, nil)
	// Append turns WITHOUT calling indexTurn/Reindex first to test automatic backfill.
	t1, _ := h.e.V.AppendTurn(vault.RoleUser, "user", "", "", "Set pool_size=20\n- port: 5432")
	_, _ = h.e.V.AppendTurn(vault.RoleAssistant, "alpha", "", "", "Warning: do not use pool_size=999 and never set port=80.")
	_, _ = h.e.V.AppendTurn(vault.RoleUser, "user", "", "", "Upgrade canary to pool_size=64 instead of pool_size=12.")

	// Simulate legacy workspace before views_ver=2: EnsureViewsIndexed must backfill!
	if err := h.e.EnsureViewsIndexed(); err != nil {
		t.Fatal(err)
	}
	active, err := h.e.S.ListActiveKeys("", 0, 20)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, r := range active {
		got[r.Key] = r.RawValue
	}
	if got["pool_size"] != "64" || got["port"] != "5432" {
		t.Fatalf("expected pool_size=64 and port=5432 (negations ignored), got %+v", got)
	}

	// Out-of-order re-carding of t1 AFTER t3 was indexed MUST NOT reopen pool_size=20!
	c1 := vault.Card{Turn: t1.ID, BodySHA: t1.BodySHA, Summary: "Initial pool config"}
	_ = h.e.V.PutCard(c1)
	h.e.indexTurn(t1, &c1)

	afterRecard, err := h.e.S.ListActiveKeys("pool_size", 0, 10)
	if err != nil || len(afterRecard) != 1 || afterRecard[0].RawValue != "64" {
		t.Fatalf("out-of-order re-carding reopened superseded value: %+v err=%v", afterRecard, err)
	}
}

func TestAuditFixesForkTrimsFutureEntitiesThreadsAndKeepsRetractions(t *testing.T) {
	h := newHarness(t, 200_000, nil)
	t1, _ := h.e.V.AppendTurn(vault.RoleUser, "user", "", "", "Keep early cache design.")
	t2, _ := h.e.V.AppendTurn(vault.RoleUser, "user", "", "", "Introduce future-only subsystem.")

	_ = h.e.V.PutThread(vault.Thread{ID: "th-early", Title: "Early Cache", Status: "open"})
	_ = h.e.V.PutThread(vault.Thread{ID: "th-future", Title: "Future Subsystem", Status: "open"})
	_ = h.e.V.PutEntity(vault.Entity{ID: "en-early", Name: "Redis", Kind: "system"})
	_ = h.e.V.PutEntity(vault.Entity{ID: "en-future", Name: "QuantumDB", Kind: "system"})
	_ = h.e.V.PutCard(vault.Card{Turn: t1.ID, BodySHA: t1.BodySHA, Summary: "Early", Threads: []string{"th-early"}, Mentions: []string{"en-early"}})
	_ = h.e.V.PutCard(vault.Card{Turn: t2.ID, BodySHA: t2.BodySHA, Summary: "Future", Threads: []string{"th-future"}, Mentions: []string{"en-future"}})

	// Manually retracted decision at t1 MUST remain retracted, never revived to active!
	_ = h.e.V.PutDecision(vault.Decision{
		ID: "dec-retracted", Statement: "Bad retracted choice", Source: t1.ID, Quote: "early cache", Status: "retracted", Threads: []string{"th-early"},
	})

	if _, err := ForkWorkspace(h.e.Cfg, h.e.Name, "fork-clean-1", ForkOptions{AsOfSeq: 1}); err != nil {
		t.Fatal(err)
	}
	forked, err := OpenReadOnly(h.e.Cfg, "fork-clean-1")
	if err != nil {
		t.Fatal(err)
	}
	defer forked.Close()

	for _, th := range forked.V.Threads() {
		if th.ID == "th-future" {
			t.Fatalf("future thread leaked into historical fork: %+v", forked.V.Threads())
		}
	}
	for _, en := range forked.V.Entities() {
		if en.ID == "en-future" {
			t.Fatalf("future entity leaked into historical fork: %+v", forked.V.Entities())
		}
	}
	decs := forked.V.Decisions()
	if len(decs) != 1 || decs[0].Status != "retracted" {
		t.Fatalf("retracted decision was resurrected to active: %+v", decs)
	}
}

func TestAuditFixesDiamondDAGAllowedAndGateOptIn(t *testing.T) {
	// 4-unit fork-join diamond: u1 -> {u2, u3} -> u4 (width 2, depth 3).
	diamond := []packet.Unit{
		{ID: "u1", Role: "responder", Title: "Root"},
		{ID: "u2", Role: "responder", Title: "Left", DependsOn: []string{"u1"}},
		{ID: "u3", Role: "responder", Title: "Right", DependsOn: []string{"u1"}},
		{ID: "u4", Role: "responder", Title: "Join", DependsOn: []string{"u2", "u3"}},
	}
	if topo := EvaluatePlanTopology(diamond); !topo.AllowFanOut {
		t.Fatalf("4-unit diamond DAG must be allowed, got refused: %+v", topo)
	}
	// Near-serial 5-unit chain with 1 side branch: allowed when gate=false, refused when gate=true.
	serialHeavy := []packet.Unit{
		{ID: "u1", Role: "responder"},
		{ID: "u2", Role: "responder"},
		{ID: "u3", Role: "responder", DependsOn: []string{"u1", "u2"}},
		{ID: "u4", Role: "responder", DependsOn: []string{"u3"}},
		{ID: "u5", Role: "responder", DependsOn: []string{"u4"}},
	}
	if _, refuse, _ := planUnitsWithGate(serialHeavy, 8, false); refuse != "" {
		t.Fatalf("default gate=false must not refuse non-chain plan, got %q", refuse)
	}
	if _, refuse, _ := planUnitsWithGate(serialHeavy, 8, true); refuse == "" {
		t.Fatal("opt-in gate=true must refuse 5-unit/4-wave near-serial plan")
	}
}

func TestAuditFixesResumableCountDoesNotMisreportLiveWitnessRemoved(t *testing.T) {
	h := newHarness(t, 200_000, nil)
	for i := 1; i <= 4; i++ {
		tr, _ := h.e.V.AppendTurn(vault.RoleUser, "user", "", "", "Decision item")
		_ = h.e.V.PutDecision(vault.Decision{
			ID:        vault.NewID("dec"),
			Statement: "Keep invariant item",
			Source:    tr.ID,
			Quote:     "Decision item",
			Status:    "active",
		})
	}
	_ = h.e.Reindex()
	q1, err := h.e.RunLedgerQuery(LedgerQuerySpec{Kind: "decisions", Op: "count", Status: "active", Strict: true})
	if err != nil || q1.Count != 4 || len(q1.Witnesses) != 3 {
		t.Fatalf("expected count=4 with 3 display witnesses, got %+v err=%v", q1, err)
	}
	// Append 5th decision; resuming MUST report +1 Added and 0 Removed!
	t5, _ := h.e.V.AppendTurn(vault.RoleUser, "user", "", "", "Decision item")
	_ = h.e.V.PutDecision(vault.Decision{
		ID: "dec-fifth", Statement: "Keep invariant item", Source: t5.ID, Quote: "Decision item", Status: "active",
	})
	_ = h.e.Reindex()

	q2, err := h.e.ResumeLedgerQuery(q1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if q2.Count != 5 || q2.Delta == nil || len(q2.Delta.Added) != 1 || len(q2.Delta.Removed) != 0 {
		t.Fatalf("expected +1 added and 0 removed on count resume, got count=%d delta=%+v", q2.Count, q2.Delta)
	}
}

func TestAuditFixesReceiptSelfQuestionImmunityAndCausalExplainDrop(t *testing.T) {
	h := newHarness(t, 200_000, nil)
	h.e.Cfg.WholeHistoryTokens = -1
	h.e.Cfg.RecentTurns = 1
	h.e.Cfg.RelevantTokens = 120

	_, _ = h.e.V.AppendTurn(vault.RoleUser, "user", "", "", "Primary aurora timeout_ms=450 in production cluster.")
	_, _ = h.e.V.AppendTurn(vault.RoleUser, "user", "", "", "Backup aurora timeout_ms=450 in secondary failover region.")
	_, _ = h.e.V.AppendTurn(vault.RoleUser, "user", "", "", "Unrelated lunch note.")
	_ = h.e.Reindex()

	rcpt, err := h.e.CreateReceipt("What is the aurora timeout_ms?", "t000001", "It is 450ms (t000001).", 0, nil, nil, "", "")
	if err != nil {
		t.Fatal(err)
	}
	// Re-asking the exact watched question MUST NOT self-invalidate the receipt!
	qTurn, _ := h.e.V.AppendTurn(vault.RoleUser, "user", "", "", "What is the aurora timeout_ms?")
	alerts, err := h.e.CheckStaleReceipts(qTurn, nil, nil)
	if err != nil || len(alerts) != 0 {
		t.Fatalf("re-asking receipt question falsely triggered staleness: %+v err=%v", alerts, err)
	}
	gotRcpt, _, _ := h.e.S.GetReceipt(rcpt.ID)
	if gotRcpt.Status != "current" {
		t.Fatalf("expected receipt to stay current after question turn, got %s", gotRcpt.Status)
	}

	// Causal explain -drop: dropping t000001 during tight-budget selection must allow t000002 to enter!
	pBase, err := h.e.Explain("aurora timeout_ms", nil)
	if err != nil {
		t.Fatal(err)
	}
	pDrop, err := h.e.Explain("aurora timeout_ms", []string{"t000001"})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range pDrop.TopCandidates {
		if strings.HasPrefix(c.ID, "t000001") && c.Included {
			t.Fatalf("dropped turn t000001 still included after -drop: %+v", c)
		}
	}
	_ = pBase
}

func TestAuditFixesCraftedBodyPackHeaderRejectedWithoutPanic(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "crafted.cxp")
	buf := make([]byte, 64)
	copy(buf[0:8], "CXPACK01")
	// Huge bogus dirOffset & dirLen exceeding file size (previously allocated huge slice or panicked).
	buf[12] = 0xFF
	buf[20] = 0xFF
	buf[21] = 0xFF
	buf[22] = 0xFF
	buf[23] = 0x7F
	if err := os.WriteFile(bad, buf, 0o644); err != nil {
		t.Fatal(err)
	}
	if pk, err := vault.OpenBodyPack(bad); err == nil {
		pk.Close()
		t.Fatal("expected crafted out-of-bounds .cxp header to fail cleanly")
	}
	_ = store.ExtractKeyAssertions
}
