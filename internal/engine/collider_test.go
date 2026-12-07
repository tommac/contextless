package engine

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tommac/contextless/internal/config"
)

func TestColliderEndToEndDemoAndExports(t *testing.T) {
	outDir := t.TempDir()
	sum, err := RunColliderDemo(outDir)
	if err != nil {
		t.Fatalf("RunColliderDemo failed: %v", err)
	}
	st := sum.RunReport.Status

	// 1. Must have verified branches (adversarial counterexample, dynamical donor, and spliced synthesis).
	if st.CountsByStatus[BranchStatusVerified] < 3 {
		t.Fatalf("expected >= 3 verified branches, got %d (counts=%v)", st.CountsByStatus[BranchStatusVerified], st.CountsByStatus)
	}
	// 2. Transitive falsification cascade: BOTH +C and its dependent corollary child must be refuted!
	if st.CountsByStatus[BranchStatusRefuted] < 2 {
		t.Fatalf("expected >= 2 refuted branches via transitive falsification cascade, got %d (counts=%v)",
			st.CountsByStatus[BranchStatusRefuted], st.CountsByStatus)
	}
	// Verify underlying ContextlessAI watched receipts in refuted branch vaults transitioned to 'stale'.
	cfg := config.Default()
	cfg.Root = outDir
	cfg.Sandbox = false
	checkedStaleReceipts := 0
	for _, b := range st.Branches {
		if b.Status == BranchStatusRefuted && b.ReceiptID != "" {
			e, oerr := OpenReadOnly(cfg, b.Workspace)
			if oerr != nil {
				t.Fatalf("open refuted branch %s: %v", b.Workspace, oerr)
			}
			rcpts, rerr := e.S.ListReceipts("")
			e.Close()
			if rerr != nil {
				t.Fatalf("ListReceipts on %s: %v", b.Workspace, rerr)
			}
			foundStale := false
			for _, r := range rcpts {
				if r.ID == b.ReceiptID && r.Status == "stale" {
					foundStale = true
				}
			}
			if !foundStale {
				t.Fatalf("expected watched receipt %s on refuted branch %s to be marked stale", b.ReceiptID, b.ID)
			}
			checkedStaleReceipts++
		}
	}
	if checkedStaleReceipts < 2 {
		t.Fatalf("expected >= 2 invalidated watched receipts across transitive cascade, got %d", checkedStaleReceipts)
	}

	// 3. Unverified prose tangent must be pruned automatically once patience (3) expires.
	if st.CountsByStatus[BranchStatusPruned] < 1 {
		t.Fatalf("expected >= 1 pruned zombie tangent branch, got %v", st.CountsByStatus)
	}

	// 4. Cross-timeline synapse collision must wake a splice branch that verifies the synthesis.
	if len(st.Collisions) < 1 {
		t.Fatalf("expected >= 1 cross-timeline synapse collision, got 0")
	}
	spliceVerified := false
	for _, b := range st.Branches {
		if b.Kind == BranchKindSplice && b.Status == BranchStatusVerified {
			spliceVerified = true
		}
	}
	if !spliceVerified {
		t.Fatalf("expected woken splice branch to reach verified status")
	}

	// 5. Verify Obsidian .canvas and HTML Workbench exports.
	canvasBytes, err := os.ReadFile(sum.CanvasPath)
	if err != nil {
		t.Fatalf("read exported canvas: %v", err)
	}
	var parsedCanvas obsidianCanvasSpec
	if err := json.Unmarshal(canvasBytes, &parsedCanvas); err != nil {
		t.Fatalf("invalid Obsidian canvas JSON: %v", err)
	}
	if len(parsedCanvas.Nodes) != len(st.Branches) {
		t.Fatalf("canvas nodes=%d != branches=%d", len(parsedCanvas.Nodes), len(st.Branches))
	}
	hasCollisionEdge := false
	for _, edge := range parsedCanvas.Edges {
		if strings.Contains(edge.Label, "SYNAPSE COLLISION") {
			hasCollisionEdge = true
		}
	}
	if !hasCollisionEdge {
		t.Fatalf("expected SYNAPSE COLLISION edge in Obsidian .canvas")
	}

	htmlBytes, err := os.ReadFile(sum.HTMLPath)
	if err != nil {
		t.Fatalf("read exported HTML workbench: %v", err)
	}
	if !strings.Contains(string(htmlBytes), "Cross-Timeline Synapse Collisions") {
		t.Fatalf("HTML workbench missing collision panel")
	}
}

func TestColliderTwoHopBipartiteBridgeAndAntiHallucinationGate(t *testing.T) {
	cfg := config.Default()
	cfg.Root = t.TempDir()
	cfg.Sandbox = false

	col, err := OpenOrCreateCollider(cfg, "twohop", ColliderOptions{Patience: 4, PacketBudget: 1200})
	if err != nil {
		t.Fatalf("OpenOrCreateCollider: %v", err)
	}
	defer col.Close()

	// Branch b001: needs {cayley_transform, krein_signature}, parks obstruction.
	_, _ = col.SeedProblem("Problem Alpha", "Resolve indefinite inner-product spectral stability.", 1.3)
	// Branch b002: intermediate parked note linking {krein_signature, symplectic_floquet}
	_, _ = col.SeedProblem("Problem Bridge", "Relate indefinite signatures to periodic Hamiltonian multipliers.", 1.2)
	// Branch b003: donor branch yielding {symplectic_floquet, Arnol'd_tongue_bound} (ZERO direct token overlap with b001!)
	_, _ = col.SeedProblem("Problem Gamma", "Compute periodic Floquet multiplier bounds.", 1.0)

	step := 0
	thinker := ColliderThinkerFunc(func(_ context.Context, brief ColliderBrief) (ColliderProposal, ColliderUsage, error) {
		step++
		switch brief.Branch.ID {
		case "b001":
			return ColliderProposal{
				Action:         ColliderActionParkObstruction,
				Thought:        "Blocked on indefinite spectral stability.",
				NeedStatement:  "Require spectral stability bound via cayley_transform and krein_signature.",
				StructuralTags: "cayley_transform krein_signature",
			}, ColliderUsage{}, nil
		case "b002":
			return ColliderProposal{
				Action:         ColliderActionParkObstruction,
				Thought:        "Intermediate structural dictionary.",
				NeedStatement:  "Bridge between krein_signature and symplectic_floquet multipliers.",
				StructuralTags: "krein_signature symplectic_floquet",
			}, ColliderUsage{}, nil
		case "b003":
			if brief.Branch.StepsRun == 0 {
				// First: unverified prose mentioning exact tags MUST NOT trigger any collision!
				return ColliderProposal{
					Action:  ColliderActionThink,
					Thought: "Unverified hunch about cayley_transform krein_signature symplectic_floquet.",
				}, ColliderUsage{}, nil
			}
			if brief.Branch.StepsRun == 1 {
				// Second: failed Python script (exit 1) MUST NOT trigger any collision!
				return ColliderProposal{
					Action:         ColliderActionTestClaim,
					Thought:        "Broken script attempt.",
					YieldStatement: "symplectic_floquet bound",
					StructuralTags: "symplectic_floquet arnold_multiplier",
					PythonScript:   "assert 1 == 2\nprint('VERIFIED: fake')",
				}, ColliderUsage{}, nil
			}
			// Third: genuinely verified Python script emitting {symplectic_floquet, arnold_multiplier} -> bridges 2-hop to b001!
			return ColliderProposal{
				Action:         ColliderActionTestClaim,
				Thought:        "Verified symplectic Floquet determinant identity.",
				Conclude:       true,
				YieldStatement: "Unit-circle stability under symplectic_floquet and arnold_multiplier.",
				StructuralTags: "symplectic_floquet arnold_multiplier",
				PythonScript:   "det = 1.0 * 1.0\nassert det == 1.0\nprint('VERIFIED: det=1')",
			}, ColliderUsage{}, nil
		default:
			// Woken splice branch verifies!
			return ColliderProposal{
				Action:       ColliderActionTestClaim,
				Thought:      "Verify spliced result.",
				Conclude:     true,
				PythonScript: "print('VERIFIED: spliced')",
			}, ColliderUsage{}, nil
		}
	})

	// Run first 4 steps: b001 parks, b002 parks, b003 thinks (no collision!), b003 fails script (no collision!)
	rep1, err := col.Run(context.Background(), thinker, ColliderRunOptions{MaxSteps: 4})
	if err != nil {
		t.Fatalf("Run phase 1: %v", err)
	}
	if len(rep1.Status.Collisions) != 0 {
		t.Fatalf("expected 0 collisions from unverified prose or failed scripts, got %d", len(rep1.Status.Collisions))
	}

	// Step 5: b003 passes Reality Gate -> triggers BOTH 1-hop (with b002) AND 2-hop (with b001 via krein_signature <-> symplectic_floquet)!
	rep2, err := col.Run(context.Background(), thinker, ColliderRunOptions{MaxSteps: 4})
	if err != nil {
		t.Fatalf("Run phase 2: %v", err)
	}
	sawTwoHopToB001 := false
	for _, colItem := range rep2.Status.Collisions {
		if colItem.NeedBranchID == "b001" && colItem.YieldBranchID == "b003" {
			for _, bt := range colItem.BridgeTerms {
				if strings.HasPrefix(bt, "2hop:") {
					sawTwoHopToB001 = true
				}
			}
		}
	}
	if !sawTwoHopToB001 {
		t.Fatalf("expected 2-hop bipartite PPR synapse collision between b001 and b003 (zero direct token overlap), got collisions=%+v", rep2.Status.Collisions)
	}
}

func TestColliderRealityGateTimeoutAndOpenAICompatibleEndpoint(t *testing.T) {
	// 1. Enforce Gemini 4 Carbon policy check on OpenAICompatibleThinker & ProfileColliderThinker.
	badGemini := OpenAICompatibleThinker{Endpoint: "http://127.0.0.1:9", Model: "gemini-2.5-flash"}
	if _, _, err := badGemini.Propose(context.Background(), ColliderBrief{}); err == nil || !strings.Contains(err.Error(), "gemini-4-carbon") {
		t.Fatalf("expected non-carbon Gemini model rejection, got %v", err)
	}
	badProf := ProfileColliderThinker{Profile: "gemini/gemini-hydrogen"}
	if _, _, err := badProf.Propose(context.Background(), ColliderBrief{}); err == nil || !strings.Contains(err.Error(), "gemini-4-carbon") {
		t.Fatalf("expected non-carbon Gemini profile rejection, got %v", err)
	}

	// 2. Mock local Mac mini Ollama/MLX OpenAI-compatible HTTP server + Reality Gate timeout check.
	callCount := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		callCount++
		var prop ColliderProposal
		if callCount == 1 {
			// Step 1: infinite loop script -> must be killed by VerifyTimeout!
			prop = ColliderProposal{
				Action:       ColliderActionTestClaim,
				Thought:      "Accidentally wrote non-terminating search.",
				PythonScript: "while True:\n    pass\n",
			}
		} else {
			// Step 2: fast terminating script wrapped in markdown code fence!
			prop = ColliderProposal{
				Action:       ColliderActionTestClaim,
				Thought:      "Fixed termination bound.",
				Conclude:     true,
				PythonScript: "assert sum(range(10)) == 45\nprint('VERIFIED: 45')\n",
			}
		}
		pBytes, _ := json.Marshal(prop)
		resp := map[string]any{
			"choices": []map[string]any{
				{"message": map[string]string{"content": "```json\n" + string(pBytes) + "\n```"}},
			},
			"usage": map[string]int{
				"prompt_tokens":     310,
				"completion_tokens": 90,
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	cfg := config.Default()
	cfg.Root = t.TempDir()
	cfg.Sandbox = false

	col, err := OpenOrCreateCollider(cfg, "macmini_local", ColliderOptions{
		Patience:      3,
		PacketBudget:  900,
		VerifyTimeout: 250 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("OpenOrCreateCollider: %v", err)
	}
	defer col.Close()

	_, err = col.SeedProblem("Bounded Search", "Verify finite sum identity.", 1.0)
	if err != nil {
		t.Fatalf("SeedProblem: %v", err)
	}

	thinker := OpenAICompatibleThinker{
		Endpoint: srv.URL + "/v1",
		Model:    "qwen3:8b-mlx",
		Client:   srv.Client(),
	}
	rep, err := col.Run(context.Background(), thinker, ColliderRunOptions{MaxSteps: 5, MaxTotalTokens: 2000})
	if err != nil {
		t.Fatalf("col.Run: %v", err)
	}
	if len(rep.Steps) != 2 {
		t.Fatalf("expected 2 steps (timeout then verified), got %d", len(rep.Steps))
	}
	if rep.Steps[0].VerifyExitCode != 124 || !strings.Contains(rep.Steps[0].VerifyOutput, "REALITY_GATE_TIMEOUT") {
		t.Fatalf("expected step 1 timeout exit 124, got exit=%d out=%q", rep.Steps[0].VerifyExitCode, rep.Steps[0].VerifyOutput)
	}
	if rep.Steps[1].BranchStatusAfter != BranchStatusVerified {
		t.Fatalf("expected step 2 verified, got %s", rep.Steps[1].BranchStatusAfter)
	}
	if rep.Status.TotalInputTokens != 620 || rep.Status.TotalOutputTokens != 180 {
		t.Fatalf("unexpected token accounting: in=%d out=%d", rep.Status.TotalInputTokens, rep.Status.TotalOutputTokens)
	}
	// Ensure no leaked temp dirs in default temp check pattern for local workspace
	entries, _ := filepath.Glob(filepath.Join(cfg.Root, "cx-collider-gate-*"))
	if len(entries) != 0 {
		t.Fatalf("leaked gate temp dirs: %v", entries)
	}
}
