package ui

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tommac/contextless/internal/config"
	"github.com/tommac/contextless/internal/engine"
	"github.com/tommac/contextless/internal/store"
	"github.com/tommac/contextless/internal/vault"
)

// localReq is a request as the dashboard's own page sends it.
func localReq(method, path string, body io.Reader) *http.Request {
	r := httptest.NewRequest(method, "http://127.0.0.1:8787"+path, body)
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", "http://127.0.0.1:8787")
	}
	return r
}

func TestWorkbenchDemoFlagsOneLiveAnswerAndOpensExactEvidence(t *testing.T) {
	cfg := config.Default()
	cfg.Root = t.TempDir()
	e, err := engine.Create(cfg, "demo", "Test demo", "Synthetic test workspace")
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	if err := e.SeedWorkbenchDemo(); err != nil {
		t.Fatal(err)
	}
	h := guard(newMux(e, true), allowedHosts(""))
	request := func(method, path string, body io.Reader, code int, out any) {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, localReq(method, path, body))
		if w.Code != code {
			t.Fatalf("%s %s: got %d, want %d (%s)", method, path, w.Code, code, w.Body.String())
		}
		if out != nil {
			if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	var list struct{ Receipts []store.ReceiptSummary }
	request("GET", "/api/receipts?summary=1", nil, http.StatusOK, &list)
	if len(list.Receipts) != 3 {
		t.Fatalf("want three saved answers, got %+v", list.Receipts)
	}
	for _, r := range list.Receipts {
		if r.Status != "current" {
			t.Fatalf("pre-update receipt should be current: %+v", r)
		}
	}
	var result struct {
		Alerts []engine.StaleAlert `json:"stale_alerts"`
	}
	update, err := json.Marshal(map[string]string{"body": engine.WorkbenchDemoUpdate})
	if err != nil {
		t.Fatal(err)
	}
	request("POST", "/api/append-turn", strings.NewReader(`{"body":"another update"}`), http.StatusBadRequest, nil)
	request("POST", "/api/append-turn", bytes.NewReader(update), http.StatusOK, &result)
	if len(result.Alerts) != 1 || result.Alerts[0].Question != "What is the database pool limit?" {
		t.Fatalf("expected just the live database answer to be flagged, got %+v", result.Alerts)
	}
	if keys := result.Alerts[0].MatchedKeys; len(keys) != 1 || keys[0] != "key_value:pool_size" {
		t.Fatalf("the silent update should match its cited setting without topic-word overlap, got %v", keys)
	}
	request("POST", "/api/append-turn", bytes.NewReader(update), http.StatusConflict, nil)
	for _, r := range list.Receipts {
		path := "/api/receipt/" + r.ID
		var diff engine.ReceiptDiff
		request("GET", path+"/diff", nil, http.StatusOK, &diff)
		if !diff.OriginalVerified || !diff.SnapshotMatch || len(diff.VerifiedSpans) != 1 {
			t.Fatalf("original should verify: %+v", diff)
		}
		if r.ID == result.Alerts[0].ReceiptID {
			if diff.Receipt.Status != "stale" || len(diff.DeltaTurns) != 1 || diff.DeltaTurns[0].Body != engine.WorkbenchDemoUpdate ||
				len(diff.Receipt.StaleTurns) != 1 || diff.Receipt.StaleTurns[0] != diff.DeltaTurns[0].ID {
				t.Fatalf("expected a recorded trigger containing the update: %+v", diff)
			}
		} else if diff.Receipt.Status != "current" || len(diff.Receipt.StaleTurns) != 0 || (r.AsOfSeq > 0 && len(diff.DeltaTurns) != 0) {
			t.Fatalf("control should retain its answer status: %+v", diff)
		}
		var evidence struct{ Text string }
		request("GET", path+"/evidence/0", nil, http.StatusOK, &evidence)
		if evidence.Text != diff.Receipt.AnswerText {
			t.Fatalf("expected only the cited passage, got %q", evidence.Text)
		}
		request("GET", path+"/evidence/1", nil, http.StatusNotFound, nil)
	}
}

// Another site's page cannot read the conversation or run a query through
// the browser: the dashboard answers only under its own name, to its own
// origin, and takes a body only as JSON.
func TestUIRefusesOtherSites(t *testing.T) {
	cfg := config.Default()
	cfg.Root = t.TempDir()
	cfg.Sandbox = false
	e, err := engine.Create(cfg, "guard", "Guard", "")
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	_, _ = e.V.AppendTurn(vault.RoleUser, "user", "", "", "The vault code is 31-7-22.")
	_ = e.Reindex()
	h := NewHandler(e)
	do := func(r *http.Request) int {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code == http.StatusForbidden && strings.Contains(w.Body.String(), "31-7-22") {
			t.Errorf("a refused request still returned conversation text")
		}
		return w.Code
	}
	rebind := httptest.NewRequest("GET", "http://attacker.example:8787/api/turns", nil)
	if c := do(rebind); c != http.StatusForbidden {
		t.Errorf("a request under another host name got %d", c)
	}
	form := httptest.NewRequest("POST", "http://127.0.0.1:8787/api/ledger-query", strings.NewReader(`{"spec":{"kind":"decisions"}}`))
	form.Header.Set("Content-Type", "text/plain")
	if c := do(form); c != http.StatusForbidden {
		t.Errorf("a text/plain POST (what a cross-site form sends) got %d", c)
	}
	cross := localReq("POST", "/api/ledger-query", strings.NewReader(`{"spec":{"kind":"decisions"}}`))
	cross.Header.Set("Origin", "https://attacker.example")
	if c := do(cross); c != http.StatusForbidden {
		t.Errorf("a POST from another origin got %d", c)
	}
	fetched := localReq("GET", "/api/turns", nil)
	fetched.Header.Set("Sec-Fetch-Site", "cross-site")
	if c := do(fetched); c != http.StatusForbidden {
		t.Errorf("a cross-site GET of the API got %d", c)
	}
	traversal := localReq("POST", "/api/ledger-query", strings.NewReader(`{"resume_id":"../../../session"}`))
	if c := do(traversal); c != http.StatusBadRequest {
		t.Errorf("a resume id that is a path got %d", c)
	}
	if c := do(localReq("GET", "/api/turns", nil)); c != http.StatusOK {
		t.Errorf("the dashboard's own request got %d", c)
	}
	own := httptest.NewRequest("GET", "http://localhost:8787/", nil)
	if c := do(own); c != http.StatusOK {
		t.Errorf("the page itself under localhost got %d", c)
	}
}

func TestUIEndpoints(t *testing.T) {
	cfg := config.Default()
	cfg.Root = t.TempDir()
	cfg.Sandbox = false
	cfg.WholeHistoryTokens = -1

	e, err := engine.Create(cfg, "uitest", "UI Test Vault", "Exercise all dashboard endpoints")
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()

	t1, _ := e.V.AppendTurn(vault.RoleUser, "user", "", "", "Set canary pool_size=20 in us-east-1.")
	_, _ = e.V.AppendTurn(vault.RoleAssistant, "test", "", "", "Confirmed pool_size=20.")
	_ = e.Reindex()

	rcpt, err := e.CreateReceipt("What is pool_size?", t1.ID, "pool_size=20", 0, []store.ReceiptEvidence{{
		Turn: t1.ID, BodySHA: t1.BodySHA, Start: 0, End: len(t1.Body), Seg: vault.AtomSeg, Quote: t1.Body,
	}}, nil, "", "")
	if err != nil {
		t.Fatal(err)
	}

	h := NewHandler(e)

	// GET /
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, localReq("GET", "/", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "packet inspector") {
		t.Fatalf("GET / failed: code=%d", rec.Code)
	}

	// GET /api/overview, /api/turns, /api/turn/t000001, /api/receipts, /api/receipt/{id}/diff, /api/runs, /api/stats
	for _, path := range []string{
		"/api/overview",
		"/api/turns",
		"/api/turns?q=pool_size",
		"/api/turn/t000001",
		"/api/receipts",
		"/api/receipt/" + rcpt.ID + "/diff",
		"/api/runs",
		"/api/stats",
		"/api/sessions",
		"/api/sessions/search?q=pool_size",
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, localReq("GET", path, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s returned %d: %s", path, w.Code, w.Body.String())
		}
		var js map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &js); err != nil {
			t.Fatalf("GET %s returned invalid JSON: %v", path, err)
		}
	}

	// POST /api/explain with adaptive + drop
	body := bytes.NewBufferString(`{"query":"What is pool_size?","adaptive":true,"drop_ids":["t000001"]}`)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, localReq("POST", "/api/explain", body))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"plan"`) {
		t.Fatalf("POST /api/explain failed: %d %s", w.Code, w.Body.String())
	}

	// POST /api/recall grep
	rbody := bytes.NewBufferString(`{"op":"grep","target":"pool_size="}`)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, localReq("POST", "/api/recall", rbody))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "t000001") {
		t.Fatalf("POST /api/recall failed: %d %s", w.Code, w.Body.String())
	}

	// POST /api/ledger-query
	lqBody := bytes.NewBufferString(`{"spec":{"kind":"turns","op":"count","filter":"pool_size","strict":true}}`)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, localReq("POST", "/api/ledger-query", lqBody))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"verdict":"exact"`) {
		t.Fatalf("POST /api/ledger-query failed: %d %s", w.Code, w.Body.String())
	}

	// GET /api/views (active + key history)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, localReq("GET", "/api/views?key=pool_size", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"20"`) {
		t.Fatalf("GET /api/views failed: %d %s", w.Code, w.Body.String())
	}

	// POST /api/sql (valid SELECT succeeds; mutating SQL rejected with 400)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, localReq("POST", "/api/sql", bytes.NewBufferString(`{"sql":"SELECT id, role FROM turns WHERE seq = 1"}`)))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "t000001") {
		t.Fatalf("POST /api/sql SELECT failed: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, localReq("POST", "/api/sql", bytes.NewBufferString(`{"sql":"DROP TABLE turns"}`)))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("POST /api/sql DROP TABLE expected 400, got %d %s", w.Code, w.Body.String())
	}

	// Seed an Atlas note on t1 + a silent key=value update in t3 + a superseded decision, then verify GET /api/atlas
	_ = e.V.PutNote(vault.Note{
		ID:     "no-canary-pool",
		Kind:   "reference",
		Title:  "Canary pool_size configured to 20 in us-east-1",
		Topics: []string{"canary", "pool_size"},
		Seq:    1,
		Last:   1,
		Evidence: []vault.NoteEvidence{{
			Turn: t1.ID, BodySHA: t1.BodySHA, A: 1, B: 1, Start: 0, End: len(t1.Body),
		}},
	})
	_ = e.V.PutDecision(vault.Decision{
		ID:        "d-0001",
		Statement: "Pitfall: avoid unbounded retry storm on canary pool",
		Source:    t1.ID,
		Quote:     "canary pool_size=20",
		Status:    "superseded",
	})
	_, _ = e.V.AppendTurn(vault.RoleUser, "user", "", "", "Update: set pool_size=64 after load spike.")
	_, _ = e.V.AppendTurn(vault.RoleUser, "user", "", "", "Separate unmapped memo: deployment freeze starts Friday.")
	_ = e.Reindex()

	w = httptest.NewRecorder()
	h.ServeHTTP(w, localReq("GET", "/api/atlas?uncovered=1", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/atlas failed: %d %s", w.Code, w.Body.String())
	}
	atlasBody := w.Body.String()
	if !strings.Contains(atlasBody, "newer update candidate in t000003") {
		t.Fatalf("expected Delta-Guard flag in /api/atlas response, got: %s", atlasBody)
	}
	if !strings.Contains(atlasBody, "pool_size=64") {
		t.Fatalf("expected auto-reopened t000003 span in /api/atlas response, got: %s", atlasBody)
	}
	if !strings.Contains(atlasBody, "unmapped turn") {
		t.Fatalf("expected uncovered turn fallback in /api/atlas?uncovered=1, got: %s", atlasBody)
	}
	if !strings.Contains(atlasBody, "failures_and_reversals") || !strings.Contains(atlasBody, "retry storm") {
		t.Fatalf("expected failure/reversal entry in /api/atlas response, got: %s", atlasBody)
	}

	// POST /api/append-turn on writable engine
	appendBody := bytes.NewBufferString(`{"role":"user","author":"tester","body":"Set pool_size=96 for benchmark."}`)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, localReq("POST", "/api/append-turn", appendBody))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"t000005"`) {
		t.Fatalf("POST /api/append-turn failed: %d %s", w.Code, w.Body.String())
	}
}
