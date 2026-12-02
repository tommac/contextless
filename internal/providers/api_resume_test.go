package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/iotest"
)

// The direct APIs send a one-shot brief. Capture actual request bodies when a
// stored brief is first used and when identical bytes are restored elsewhere.
func TestDirectResumeRequestBytes(t *testing.T) {
	prefix := "# Rules\nUse the source.\n"
	suffix := "\n## Supplied records\nRead result\nline 1\r\nÉrable\n\nline 3 \"<&>\"\n"
	answer := "Érable."
	for _, tc := range []struct{ kind, stream string }{
		{"anthropic-api", "data: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":30}}}\n" +
			"data: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"thinking_delta\",\"thinking\":\"internal\"}}\n" +
			"data: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"Érable.\"}}\n" +
			"data: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":12800}}\ndata: {\"type\":\"message_stop\"}\n"},
		{"openai-api", "data: {\"choices\":[{\"delta\":{\"content\":\"Érable.\"}}]}\n" +
			"data: {\"choices\":[],\"usage\":{\"prompt_tokens\":30,\"completion_tokens\":12800,\"completion_tokens_details\":{\"reasoning_tokens\":12750}}}\ndata: [DONE]\n"},
		{"gemini-api", "data: {\"candidates\":[{\"finishReason\":\"STOP\",\"content\":{\"parts\":[{\"thought\":true,\"text\":\"internal\"},{\"text\":\"Érable.\"}]}}],\"usageMetadata\":{\"promptTokenCount\":30,\"candidatesTokenCount\":50,\"thoughtsTokenCount\":12750}}\n"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			var bodies [][]byte
			client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				raw, err := io.ReadAll(req.Body)
				if err != nil {
					return nil, err
				}
				bodies = append(bodies, raw)
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(tc.stream))}, nil
			})}
			body := []byte(prefix + suffix)
			for i := 0; i < 2; i++ {
				ws := t.TempDir()
				path := filepath.Join(ws, "brief.md")
				if err := os.WriteFile(path, body, 0600); err != nil {
					t.Fatal(err)
				}
				adapter := DirectAPIAdapter{Kind: tc.kind, APIKey: "fixture", Client: client}
				inv := Invocation{Workspace: ws, RunDir: ws, BriefPath: path,
					Profile: Profile{Model: "fixture", RateOut: 1}}
				out, err := Run(context.Background(), adapter, inv, false, nil)
				if err != nil {
					t.Fatal(err)
				}
				actual, err := os.ReadFile(out.StdoutPath)
				if err != nil || string(actual) != answer {
					t.Fatalf("visible stdout %q: %v", actual, err)
				}
				buf, err := os.ReadFile(out.UsagePath)
				if err != nil {
					t.Fatal(err)
				}
				var u Usage
				if err = json.Unmarshal(buf, &u); err != nil {
					t.Fatal(err)
				}
				if u.VisibleOutputBytes == nil || *u.VisibleOutputBytes != len(answer) || u.OutputTokens != 12800 || u.InputTokens != 30 || u.TokenCountsMissing || !u.HasUSD || u.USDReported != 0.0128 {
					t.Fatalf("visible and billed units: %+v", u)
				}
				if tc.kind != "anthropic-api" && u.ReasoningTokens != 12750 {
					t.Errorf("reasoning: %+v", u)
				}
				body, err = os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
			}
			if len(bodies) != 2 || !bytes.Equal(bodies[0], bodies[1]) {
				t.Fatal("resumed request bytes changed")
			}
			var req map[string]any
			if err := json.Unmarshal(bodies[0], &req); err != nil {
				t.Fatal(err)
			}
			pre, post := map[string]any{"text": prefix}, map[string]any{"text": suffix}
			var got, want any
			switch tc.kind {
			case "openai-api":
				got = req["messages"]
				want = []any{map[string]any{"role": "system", "content": prefix}, map[string]any{"role": "user", "content": suffix}}
			case "anthropic-api":
				pre["type"], post["type"] = "text", "text"
				pre["cache_control"] = map[string]any{"type": "ephemeral"}
				got, want = req["messages"], []any{map[string]any{"role": "user", "content": []any{pre, post}}}
			case "gemini-api":
				got, want = req["contents"], []any{map[string]any{"role": "user", "parts": []any{pre, post}}}
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("wire text changed role or block boundaries: %#v", got)
			}
		})
	}
}

func TestDirectUsagePresence(t *testing.T) {
	for _, tc := range []struct {
		name, stream              string
		missingAll, missingCounts bool
	}{
		{"absent", "data: {\"type\":\"message_stop\"}", true, true},
		{"empty", "data: {\"type\":\"message_delta\",\"usage\":{}}", true, true},
		{"partial", "data: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":12}}}", false, true},
		{"zero", "data: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":0}}}\ndata: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":0}}", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ws := t.TempDir()
			path := filepath.Join(ws, "brief.md")
			if err := os.WriteFile(path, []byte("Test"), 0600); err != nil {
				t.Fatal(err)
			}
			client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(tc.stream + "\ndata: {\"type\":\"message_stop\"}\n"))}, nil
			})}
			ad := DirectAPIAdapter{Kind: "anthropic-api", APIKey: "fixture", Client: client}
			out, err := Run(context.Background(), ad, Invocation{Workspace: ws, BriefPath: path, RunDir: ws, Profile: Profile{Model: "fixture", RateOut: 1}}, false, nil)
			if err != nil {
				t.Fatal(err)
			}
			if out.UsageMissing != tc.missingAll || out.Usage.TokenCountsMissing != tc.missingCounts || out.Usage.HasUSD == tc.missingCounts {
				t.Fatalf("inconsistent usage status %+v, missing %v", out.Usage, out.UsageMissing)
			}
		})
	}
}

// A resident context gauge and a partial billable counter must survive a
// missing-field response independently. An explicit zero remains a measurement.
func TestCLIUsagePresence(t *testing.T) {
	for _, tc := range []struct {
		name, envelope string
		adapter        Adapter
	}{
		{"codex", `{"type":"turn.completed","usage":%s}`, CodexAdapter{}},
		{"claude", `{"type":"result","usage":%s}`, ClaudeAdapter{}},
		{"gemini", `{"type":"result","stats":%s}`, GeminiAdapter{}},
		{"grok", `{"usage":%s}`, GrokAdapter{}},
		{"agy", `{"event":"result","result":{"usage":%s}}`, AgyAdapter{}},
		{"kimi", `{"usage":%s}`, KimiAdapter{}},
		{"muse", `{"usage":%s}`, MuseAdapter{}},
		{"muse-envelope", `{"payload":{"kind":"run_usage","models":[%s]}}`, MuseAdapter{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, fields := range []string{`{"input_tokens":7}`, `{"input_tokens":7,"output_tokens":0}`} {
				input := fmt.Sprintf(tc.envelope, fields)
				u, err := tc.adapter.FinalUsage([]byte(input), nil)
				if err != nil || u.InputTokens != 7 || u.OutputTokens != 0 || u.TokenCountsMissing != !strings.Contains(fields, "output_tokens") {
					t.Fatalf("%s: %+v, error %v", fields, u, err)
				}
			}
		})
	}
	for _, ad := range []Adapter{ClaudeAdapter{}, KimiAdapter{}} {
		u, err := ad.FinalUsage(nil, []Event{{Kind: KindUsage, ContextTokens: 12345}})
		if err != nil || u.PeakContext != 12345 || u.InputTokens != 0 || !u.TokenCountsMissing {
			t.Fatalf("%s context gauge used for billing: %+v, %v", ad.Provider(), u, err)
		}
	}
}

func TestDirectInterruptedStreamKeepsPartialReceipt(t *testing.T) {
	for _, tc := range []struct {
		name string
		tail io.Reader
	}{
		{"early EOF", strings.NewReader("")},
		{"read failure", iotest.ErrReader(io.ErrUnexpectedEOF)},
		{"provider error", strings.NewReader("data: {\"error\":{\"message\":\"internal error\"}}\n")},
		{"malformed event", strings.NewReader("data: {broken\n")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ws := t.TempDir()
			path := filepath.Join(ws, "brief.md")
			if err := os.WriteFile(path, []byte("Read the source"), 0600); err != nil {
				t.Fatal(err)
			}
			text := `{"status":"completed","answer":"Érable"}`
			quoted, _ := json.Marshal(text)
			first := fmt.Sprintf("data: {\"choices\":[{\"delta\":{\"content\":%s}}],\"usage\":{\"prompt_tokens\":20,\"completion_tokens\":8}}\n", quoted)
			client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 200, Body: io.NopCloser(io.MultiReader(strings.NewReader(first), tc.tail))}, nil
			})}
			adapter := DirectAPIAdapter{Kind: "openai-api", APIKey: "fixture", Client: client}
			out, err := Run(context.Background(), adapter, Invocation{Workspace: ws, RunDir: ws, BriefPath: path, Profile: Profile{Model: "fixture", RateOut: 1}}, false, nil)
			if err != nil || out.ExitClass != Crash || out.HandoffAdopted || !out.Usage.TokenCountsMissing || out.Usage.HasUSD || out.Usage.OutputTokens != 8 || out.Usage.VisibleOutputBytes == nil || *out.Usage.VisibleOutputBytes != len(text) {
				t.Fatalf("interrupted run: %+v, %v", out, err)
			}
			if b, err := os.ReadFile(out.StdoutPath); err != nil || string(b) != text {
				t.Fatalf("partial stdout %q: %v", b, err)
			}
		})
	}
}
