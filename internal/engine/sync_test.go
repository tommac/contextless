package engine

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSyncTranscriptIncrementalIdempotenceAndStaleTrigger(t *testing.T) {
	h := newHarness(t, 200_000, nil)
	sessionFile := filepath.Join(t.TempDir(), "claude-session.jsonl")

	// Initial 2-turn Claude Code session (with harness noise that must be stripped).
	initial := `{"type":"user","timestamp":"2026-11-30T10:00:00Z","message":{"role":"user","content":"<system-reminder>ignore</system-reminder>Configure cache_ttl=120s for staging."}}
{"type":"assistant","timestamp":"2026-11-30T10:00:05Z","message":{"role":"assistant","model":"claude-opus","content":[{"type":"thinking","text":"..."},{"type":"text","text":"Set cache_ttl=120s."}]}}
`
	if err := os.WriteFile(sessionFile, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}

	r1, err := h.e.SyncTranscript(sessionFile)
	if err != nil {
		t.Fatal(err)
	}
	if r1.TurnsAdded != 2 {
		t.Fatalf("expected 2 initial synced turns, got %+v", r1)
	}

	// Re-syncing unchanged file MUST add 0 turns!
	r2, err := h.e.SyncTranscript(sessionFile)
	if err != nil {
		t.Fatal(err)
	}
	if r2.TurnsAdded != 0 {
		t.Fatalf("expected 0 turns on idempotent re-sync, got %+v", r2)
	}

	// Create a watched Living Answer receipt on cache_ttl, then append 2 new lines to the session file!
	rcpt, err := h.e.CreateReceipt("What is staging cache_ttl?", "t000002", "cache_ttl is 120s", 0, nil, nil, "", "")
	if err != nil {
		t.Fatal(err)
	}

	appended := initial + `{"type":"user","timestamp":"2026-11-30T10:05:00Z","message":{"role":"user","content":"Update staging cache_ttl=600s after benchmark."}}
{"type":"assistant","timestamp":"2026-11-30T10:05:04Z","message":{"role":"assistant","model":"claude-opus","content":[{"type":"text","text":"Updated cache_ttl=600s."}]}}
`
	if err := os.WriteFile(sessionFile, []byte(appended), 0o644); err != nil {
		t.Fatal(err)
	}

	r3, err := h.e.SyncTranscript(sessionFile)
	if err != nil {
		t.Fatal(err)
	}
	if r3.TurnsAdded != 2 {
		t.Fatalf("expected only 2 delta turns added on incremental sync, got %+v", r3)
	}
	turns, _ := h.e.V.Turns()
	if len(turns) != 4 {
		t.Fatalf("expected 4 total turns in vault, got %d", len(turns))
	}
	gotRcpt, _, _ := h.e.S.GetReceipt(rcpt.ID)
	if gotRcpt.Status != "stale" {
		t.Fatalf("expected incremental sync to mark watched receipt stale, got %s", gotRcpt.Status)
	}
	kvs, _ := h.e.S.ListActiveKeys("cache_ttl", 0, 10)
	if len(kvs) != 1 || kvs[0].RawValue != "600s" {
		t.Fatalf("expected synced materialized key cache_ttl=600s, got %+v", kvs)
	}
}
