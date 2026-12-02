package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/tommac/contextless/internal/config"
	"github.com/tommac/contextless/internal/packet"
	"github.com/tommac/contextless/internal/providers"
	"github.com/tommac/contextless/internal/vault"
)

type resumeTransport func(*http.Request) (*http.Response, error)

func (f resumeTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

// The actual assembler serializer runs on both sides of a full vault close and
// reopen. Only the evidence is invariant, since the Task gets a fresh run ID.
func TestResumePlanPreservesAssemblerEvidenceBytes(t *testing.T) {
	const firstResult = "Read exhibit\r\n\"Érable\" <&>\n\nline three"
	const secondResult = "Second source\n東京 — shelf 42\n\tcontinued"
	type evidence struct{ system, userBeforeTask string }
	var captures []evidence
	var assembleIDs []string
	var planID string
	var cfg config.Config
	client := &http.Client{Transport: resumeTransport(func(req *http.Request) (*http.Response, error) {
		var data struct {
			Messages []struct{ Role, Content string }
		}
		if err := json.NewDecoder(req.Body).Decode(&data); err != nil {
			return nil, err
		}
		if len(data.Messages) != 2 || data.Messages[0].Role != "system" || data.Messages[1].Role != "user" {
			return nil, fmt.Errorf("unexpected message roles: %#v", data.Messages)
		}
		user := data.Messages[1].Content
		m := hdrRe.FindStringSubmatch(user)
		if len(m) != 4 {
			return nil, fmt.Errorf("missing run header")
		}
		h := done(call{RunID: m[1]}, "Assembled.")
		switch m[2] {
		case packet.KindRespond:
			planID = m[1]
			h = packet.Handoff{RunID: planID, Status: packet.StatusPlan, Units: []packet.Unit{
				{ID: "u1", Role: "researcher", Title: "Exhibit", Instructions: "Read the exhibit source."},
				{ID: "u2", Role: "researcher", Title: "Shelf", Instructions: "Read the shelf source."},
			}}
		case packet.KindAssemble:
			pre, _, ok := strings.Cut(user, "\n## Task\n")
			if !ok || !strings.Contains(pre, firstResult) || !strings.Contains(pre, secondResult) {
				return nil, fmt.Errorf("missing verbatim unit output in assembler evidence")
			}
			captures = append(captures, evidence{data.Messages[0].Content, pre})
			assembleIDs = append(assembleIDs, m[1])
		default:
			return nil, fmt.Errorf("unexpected call %s", m[2])
		}
		handoff, err := json.Marshal(h)
		if err != nil {
			return nil, err
		}
		// A single SSE event carrying an OpenAI Chat Completions text delta.
		delta, err := json.Marshal(string(handoff))
		if err != nil {
			return nil, err
		}
		stream := fmt.Sprintf("data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\ndata: [DONE]\n", delta)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(stream))}, nil
	})}
	direct := providers.DirectAPIAdapter{Kind: "openai-api", APIKey: "fixture", Client: client}
	root := t.TempDir()
	t.Run("initial", func(t *testing.T) {
		h := newHarnessAt(t, root, 200000, func(c call) any {
			if c.Kind != packet.KindUnit {
				return fault{"unexpected unit-provider request"}
			}
			if strings.Contains(c.Brief, "Read the exhibit source.") {
				return done(c, firstResult)
			}
			return done(c, secondResult)
		})
		h.e.Cfg.Review = "off"
		cfg = h.e.Cfg
		h.e.R.SetAdapter("alpha", direct)
		focus, err := h.e.V.AppendTurn(vault.RoleUser, "user", "", "", "Combine the two source records.")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = h.e.respondAs(context.Background(), focus, ArmPlan); err != nil {
			t.Fatal(err)
		}
		if len(captures) != 1 || len(h.callsOf(packet.KindUnit)) != 2 {
			t.Fatal("expected two completed units and one initial assembler call")
		}
	})
	if t.Failed() {
		return
	}
	t.Run("reopen", func(t *testing.T) {
		e, err := Open(cfg, "test")
		if err != nil {
			t.Fatal(err)
		}
		defer e.Close()
		// No other provider has a live command in this fixture. If resume
		// re-executes a unit, it cannot return either original result.
		e.R.SetAdapter("alpha", direct)
		o, err := e.ResumePlan(context.Background(), planID)
		if err != nil {
			t.Fatal(err)
		}
		if len(o.Runs) != 1 || o.Runs[0].Kind != packet.KindAssemble || len(captures) != 2 {
			t.Fatal("expected only a resumed assembler call")
		}
		if captures[1] != captures[0] || assembleIDs[1] == assembleIDs[0] {
			t.Fatal("expected identical serialized evidence and distinct task IDs")
		}
	})
}
