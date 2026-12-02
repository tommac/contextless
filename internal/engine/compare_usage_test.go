package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tommac/contextless/internal/providers"
)

type meteredScript struct {
	scripted
	usage providers.Usage
}

func (s meteredScript) FinalUsage([]byte, []providers.Event) (providers.Usage, error) {
	return s.usage, nil
}

func TestTrialUsageCountsFailedAttempts(t *testing.T) {
	h := newHarness(t, 200000, nil)
	h.e.Cfg.Review = "off"
	h.e.Cfg.Attempts = 2
	visible := 111
	failed := meteredScript{scripted: scripted{name: "alpha", dir: h.e.Cfg.Root, mu: &h.mu, calls: &h.calls,
		reply: func(call) any { return fault{"fixture failed"} }},
		usage: providers.Usage{InputTokens: 7, TokenCountsMissing: true}}
	success := meteredScript{scripted: scripted{name: "beta", dir: h.e.Cfg.Root, mu: &h.mu, calls: &h.calls,
		reply: func(c call) any { return done(c, "Érable.") }},
		usage: providers.Usage{InputTokens: 20, CachedTokens: 5, OutputTokens: 12800,
			ReasoningTokens: 12750, VisibleOutputBytes: &visible, USDReported: .02, HasUSD: true}}
	h.e.R.SetAdapter("alpha", failed)
	h.e.R.SetAdapter("beta", success)
	got := h.e.Trial(context.Background(), "Where is the exhibit?", ArmSingle)
	if got.Error != "" || got.AccountingError != "" || got.Runs != 2 || got.MissingTokenRuns != 1 ||
		got.Input != 27 || got.Uncached != 22 || got.Output != 12800 || got.VisibleOutputBytes != 111 ||
		got.VisibleOutputRuns != 1 || got.AnswerBytes != 8 || got.USDRuns != 1 || got.USD != .02 {
		t.Fatalf("trial receipts %+v", got)
	}
	summary := CompareSummary([]CompareItem{{Trials: []TrialResult{got}}})
	if !strings.Contains(summary, "| 12800 | 1 | 111 (1) | 8 | 0.0200 (1) |") {
		t.Fatal(summary)
	}
}

// Even a valid-looking response body is tentative until the direct stream
// completes. A successful retry retains only its answer while the failed
// attempt still contributes observed text and counters.
func TestTrialUsageInterruptedStream(t *testing.T) {
	h := newHarness(t, 200000, nil)
	h.e.Cfg.Review = "off"
	h.e.Cfg.Attempts = 2
	var observed int
	client := &http.Client{Transport: resumeTransport(func(req *http.Request) (*http.Response, error) {
		body, err := io.ReadAll(req.Body)
		if err != nil {
			return nil, err
		}
		var payload struct{ Messages []struct{ Content string } }
		if err = json.Unmarshal(body, &payload); err != nil {
			return nil, err
		}
		msg := payload.Messages[len(payload.Messages)-1].Content
		m := hdrRe.FindStringSubmatch(msg)
		handoff, _ := json.Marshal(done(call{RunID: m[1]}, "interrupted evidence"))
		observed = len(handoff)
		encoded, _ := json.Marshal(string(handoff))
		stream := fmt.Sprintf("data: {\"choices\":[{\"delta\":{\"content\":%s}}],\"usage\":{\"prompt_tokens\":7,\"completion_tokens\":9}}\n", encoded)
		stream += "data: {\"error\":{\"message\":\"fixture upstream disconnected\"}}\n"
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(stream))}, nil
	})}
	h.e.R.SetAdapter("alpha", providers.DirectAPIAdapter{Kind: "openai-api", APIKey: "fixture", Client: client})
	h.reply = func(c call) any { return done(c, "final Érable.") }
	got := h.e.Trial(context.Background(), "Where is the exhibit?", ArmSingle)
	if got.Answer != "final Érable." || got.Runs != 2 || got.Output != 9 || got.Input != 7 || got.VisibleOutputBytes != observed || got.VisibleOutputRuns != 1 || got.MissingTokenRuns != 2 || got.AnswerBytes != len(got.Answer) || got.USDRuns != 0 {
		t.Fatalf("interrupted trial: %+v", got)
	}
}

func TestTrialUsageCoverageHistoricalReceipts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usage.json")
	for _, tc := range []struct {
		data     string
		complete bool
	}{
		{`{}`, false},
		{`{"input_tokens":10,"output_tokens":0}`, false},
		{`{"input_tokens":10,"token_counts_missing":false}`, false},
		{`{"input_tokens":10,"output_tokens":0,"token_counts_missing":true}`, false},
		{`{"input_tokens":0,"output_tokens":0,"token_counts_missing":false,"visible_output_bytes":0}`, true},
	} {
		if err := os.WriteFile(path, []byte(tc.data), 0600); err != nil {
			t.Fatal(err)
		}
		visible, complete := trialUsageCoverage(path)
		if complete != tc.complete || (visible != nil) != strings.Contains(tc.data, "visible_output_bytes") {
			t.Fatalf("historical receipt %s: %v, %v", tc.data, visible, complete)
		}
	}
}
