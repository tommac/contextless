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
	if !strings.Contains(string(htmlBytes), "2D Higher-Categorical Hyperdata") {
		t.Fatalf("HTML workbench missing 2D hyperdata panel")
	}
	if len(st.HyperShapes.Cells2) < 1 || len(st.HyperShapes.SheafCovers) < 1 {
		t.Fatalf("expected demo to populate >=1 2-cell and >=1 glued sheaf cover, got cells2=%d sheaves=%d",
			len(st.HyperShapes.Cells2), len(st.HyperShapes.SheafCovers))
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
	badKimi := ProfileColliderThinker{Profile: "kimi/kimi-code/k3/high"}
	if _, _, err := badKimi.Propose(context.Background(), ColliderBrief{}); err == nil || !strings.Contains(err.Error(), "k3.1-pro") {
		t.Fatalf("expected non-k3.1-pro Kimi profile rejection, got %v", err)
	}
	badCmdGemini := CommandColliderThinker{Command: []string{"gemini", "--model", "gemini-3-flash-preview"}}
	if _, _, err := badCmdGemini.Propose(context.Background(), ColliderBrief{}); err == nil || !strings.Contains(err.Error(), "gemini-4-carbon") {
		t.Fatalf("expected non-carbon Gemini cmd rejection, got %v", err)
	}
	okCmd := CommandColliderThinker{Command: []string{"python3", "-I", "-B", "-c", `import sys; _ = sys.stdin.read(); print('{"action":"test_claim","thought":"stdin ok","conclude":true,"python_script":"print(\x27VERIFIED: cmd\x27)"}')`}}
	if prop, _, err := okCmd.Propose(context.Background(), ColliderBrief{Prompt: "hello"}); err != nil || prop.Action != ColliderActionTestClaim {
		t.Fatalf("expected CommandColliderThinker success, got prop=%+v err=%v", prop, err)
	}
	// Verify repairLLMJSON handles unescaped LaTeX backslashes (\cap, \in) and literal newlines inside JSON strings.
	latexJSON := "{\"action\":\"test_claim\",\"thought\":\"Check x \\in U_1 \\cap U_2\",\"conclude\":true,\"python_script\":\"x = 1\nprint('VERIFIED: ok')\"}"
	if prop, err := ParseColliderProposalJSON(latexJSON); err != nil || !strings.Contains(prop.Thought, `\cap`) || !strings.Contains(prop.PythonScript, "print") {
		t.Fatalf("expected ParseColliderProposalJSON LaTeX/newline repair to succeed, got prop=%+v err=%v", prop, err)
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

func TestColliderSimplicialMultiHopHornFillingAndBoundaryObstruction(t *testing.T) {
	runChain := func(disableHyper bool) ColliderStatus {
		cfg := config.Default()
		cfg.Root = t.TempDir()
		cfg.Sandbox = false

		col, err := OpenOrCreateCollider(cfg, "simplicial", ColliderOptions{
			Patience:           4,
			PacketBudget:       1200,
			DisableHyperAgenda: disableHyper,
		})
		if err != nil {
			t.Fatalf("OpenOrCreateCollider: %v", err)
		}
		defer col.Close()

		// Target parks waiting on 3-hop composite ObjA -> ObjD (no single branch directly yields ObjA -> ObjD).
		_, _ = col.SeedProblem("Goal ObjA->ObjD", "Construct verified morphism from ObjA to ObjD.", 1.5)
		_, _ = col.SeedProblem("Leg f", "Verify f: ObjA -> ObjB.", 1.3)
		_, _ = col.SeedProblem("Leg g", "Verify g: ObjB -> ObjC.", 1.2)
		_, _ = col.SeedProblem("Leg k", "Verify k: ObjC -> ObjD.", 1.1)
		// Also test a boundary-incompatible pair X -p-> Y -q-> Z (post y in [-1,1] violates pre y > 0).
		_, _ = col.SeedProblem("Bad Leg p", "Verify p: SpaceX -> SpaceY.", 0.9)
		_, _ = col.SeedProblem("Bad Leg q", "Verify q: SpaceY -> SpaceZ.", 0.85)

		thinker := ColliderThinkerFunc(func(_ context.Context, brief ColliderBrief) (ColliderProposal, ColliderUsage, error) {
			b := brief.Branch
			switch {
			case b.Title == "Goal ObjA->ObjD":
				return ColliderProposal{
					Action:         ColliderActionParkObstruction,
					Thought:        "Need an end-to-end verified transformation from ObjA to ObjD.",
					NeedStatement:  "Need verified morphism ObjA -> ObjD.",
					StructuralTags: "morphism_obja_objd",
					SourceObject:   "ObjA",
					TargetObject:   "ObjD",
				}, ColliderUsage{}, nil
			case b.Title == "Leg f":
				return ColliderProposal{
					Action:        ColliderActionTestClaim,
					Thought:       "Verify f(x) = x + 1: ObjA -> ObjB.",
					Conclude:      true,
					SourceObject:  "ObjA",
					TargetObject:  "ObjB",
					MorphismLabel: "f_shift",
					Precondition:  "x >= 0",
					Postcondition: "y >= 1",
					PythonScript:  "assert (0 + 1) >= 1\nprint('VERIFIED: f: ObjA -> ObjB')",
				}, ColliderUsage{}, nil
			case b.Title == "Leg g":
				return ColliderProposal{
					Action:        ColliderActionTestClaim,
					Thought:       "Verify g(y) = 2*y: ObjB -> ObjC.",
					Conclude:      true,
					SourceObject:  "ObjB",
					TargetObject:  "ObjC",
					MorphismLabel: "g_double",
					Precondition:  "y >= 1",
					Postcondition: "z >= 2",
					PythonScript:  "assert (2 * 1) >= 2\nprint('VERIFIED: g: ObjB -> ObjC')",
				}, ColliderUsage{}, nil
			case b.Title == "Leg k":
				return ColliderProposal{
					Action:        ColliderActionTestClaim,
					Thought:       "Verify k(z) = z * z: ObjC -> ObjD.",
					Conclude:      true,
					SourceObject:  "ObjC",
					TargetObject:  "ObjD",
					MorphismLabel: "k_square",
					Precondition:  "z >= 2",
					Postcondition: "w >= 4",
					PythonScript:  "assert (2 * 2) >= 4\nprint('VERIFIED: k: ObjC -> ObjD')",
				}, ColliderUsage{}, nil
			case b.Title == "Bad Leg p":
				return ColliderProposal{
					Action:        ColliderActionTestClaim,
					Thought:       "p maps SpaceX into [-1, 1] in SpaceY.",
					Conclude:      true,
					SourceObject:  "SpaceX",
					TargetObject:  "SpaceY",
					MorphismLabel: "p_signed",
					Precondition:  "x in R",
					Postcondition: "y in [-1, 1]",
					PythonScript:  "print('VERIFIED: p: SpaceX -> SpaceY')",
				}, ColliderUsage{}, nil
			case b.Title == "Bad Leg q":
				return ColliderProposal{
					Action:        ColliderActionTestClaim,
					Thought:       "q requires strictly positive y > 0 on SpaceY.",
					Conclude:      true,
					SourceObject:  "SpaceY",
					TargetObject:  "SpaceZ",
					MorphismLabel: "q_log",
					Precondition:  "y > 0",
					Postcondition: "z = ln(y)",
					PythonScript:  "print('VERIFIED: q: SpaceY -> SpaceZ')",
				}, ColliderUsage{}, nil
			case b.Kind == BranchKindHornFiller && strings.Contains(b.Goal, "c0_spacey"):
				return ColliderProposal{
					Action:       ColliderActionFillHorn,
					Thought:      "Test intermediate SpaceY boundary: p produces y = -0.5 which violates q's guard y > 0.",
					Conclude:     true,
					PythonScript: "y = -0.5\nassert not (y > 0)\nprint('BOUNDARY_OBSTRUCTION: y=-0.5 from p violates q guard y>0 at SpaceY')",
				}, ColliderUsage{}, nil
			case b.Kind == BranchKindHornFiller:
				return ColliderProposal{
					Action:       ColliderActionFillHorn,
					Thought:      "Verify boundary inclusion and composite map coherence.",
					Conclude:     true,
					PythonScript: "x = 3\nw = (2 * (x + 1)) ** 2\nassert w >= 4\nprint('COHERENT_2_SIMPLEX: composite verified')",
				}, ColliderUsage{}, nil
			case b.Kind == BranchKindSplice:
				return ColliderProposal{
					Action:       ColliderActionTestClaim,
					Thought:      "Apply synthesized 3-hop morphism ObjA -> ObjD.",
					Conclude:     true,
					PythonScript: "f = lambda x: (2 * (x + 1)) ** 2\nassert f(0) == 4 and f(2) == 36\nprint('VERIFIED: 3-hop ObjA -> ObjD solved')",
				}, ColliderUsage{}, nil
			default:
				return ColliderProposal{Action: ColliderActionThink, Thought: "noop"}, ColliderUsage{}, nil
			}
		})

		rep, err := col.Run(context.Background(), thinker, ColliderRunOptions{MaxSteps: 30})
		if err != nil {
			t.Fatalf("Run(disableHyper=%v): %v", disableHyper, err)
		}
		return rep.Status
	}

	// 1D ablation (-no-hyper): cannot synthesize 3-hop composite ObjA -> ObjD, so Goal stays parked!
	st1D := runChain(true)
	if len(st1D.Collisions) != 0 {
		t.Fatalf("expected 0 collisions in 1D mode on 3-hop chain without pairwise overlap, got %d", len(st1D.Collisions))
	}

	// 2D hyperdata mode: fills 2-horns transitively (ObjA->ObjC, ObjB->ObjD, then ObjA->ObjD), wakes splice, AND records SpaceY boundary obstruction!
	st2D := runChain(false)
	if len(st2D.Collisions) < 1 {
		t.Fatalf("expected 2D transitive horn-filling to wake ObjA->ObjD splice branch, got 0 collisions")
	}
	spliceSolved := false
	for _, b := range st2D.Branches {
		if b.Kind == BranchKindSplice && b.Status == BranchStatusVerified {
			spliceSolved = true
		}
	}
	if !spliceSolved {
		t.Fatalf("expected woken ObjA->ObjD splice branch to verify")
	}

	sawCoherent := 0
	sawObstruction := false
	for _, c2 := range st2D.HyperShapes.Cells2 {
		if c2.Shape == ShapeSimplex2 && c2.Coherence == CoherenceSimplexOK {
			sawCoherent++
		}
		if c2.Shape == ShapeSimplex2 && c2.Coherence == CoherenceBoundaryGap {
			sawObstruction = true
		}
	}
	// Catalan deduplication check: 3-hop chain should fill (f,g), (g,k), and ONE associative 3-hop completion (3 coherent 2-simplices, not >3).
	if sawCoherent != 3 {
		t.Fatalf("expected exactly 3 coherent 2-simplices on 3-hop chain (Catalan deduplicated), got %d", sawCoherent)
	}
	if !sawObstruction {
		t.Fatalf("expected BOUNDARY_OBSTRUCTION 2-cell on incompatible SpaceX->SpaceY->SpaceZ horn")
	}
}

func TestColliderCubicalSquareGlobularBridgeAndSheafGluing(t *testing.T) {
	cfg := config.Default()
	cfg.Root = t.TempDir()
	cfg.Sandbox = false

	col, err := OpenOrCreateCollider(cfg, "geometries", ColliderOptions{Patience: 4, PacketBudget: 1200})
	if err != nil {
		t.Fatalf("OpenOrCreateCollider: %v", err)
	}
	defer col.Close()

	// 1. Cubical non-commuting sibling morphisms from VecState -> ShiftedVec and VecState -> ScaledVec.
	_, _ = col.SeedProblem("Cube Alpha", "Verify shift operator VecState -> ShiftedVec.", 1.3)
	_, _ = col.SeedProblem("Cube Beta", "Verify scale operator VecState -> ScaledVec.", 1.25)

	// 2. Globular parallel morphisms PolyCoeffs => GridValues from two distinct methods.
	_, _ = col.SeedProblem("Globe Horner", "Verify Horner polynomial evaluation PolyCoeffs -> GridValues.", 1.15)
	_, _ = col.SeedProblem("Globe Vandermonde", "Verify matrix-vector evaluation PolyCoeffs -> GridValues.", 1.10)

	// 3. Sheaf Cover #1 (glues cleanly) & Sheaf Cover #2 (Cech overlap obstruction!).
	_, _ = col.SeedProblem("Good Sheaf Cover", "Glue piecewise C^0 ramp across x=0.", 1.0)
	_, _ = col.SeedProblem("Obstructed Sheaf Cover", "Test discontinuous jump across overlap x=0.", 0.9)

	thinker := ColliderThinkerFunc(func(_ context.Context, brief ColliderBrief) (ColliderProposal, ColliderUsage, error) {
		b := brief.Branch
		switch {
		case b.Title == "Cube Alpha":
			return ColliderProposal{
				Action:        ColliderActionTestClaim,
				Thought:       "alpha(x) = x + 2.",
				Conclude:      true,
				SourceObject:  "VecState",
				TargetObject:  "ShiftedVec",
				MorphismLabel: "shift_plus_2",
				PythonScript:  "print('VERIFIED: shift_plus_2')",
			}, ColliderUsage{}, nil
		case b.Title == "Cube Beta":
			return ColliderProposal{
				Action:        ColliderActionTestClaim,
				Thought:       "beta(x) = 3 * x.",
				Conclude:      true,
				SourceObject:  "VecState",
				TargetObject:  "ScaledVec",
				MorphismLabel: "scale_times_3",
				PythonScript:  "print('VERIFIED: scale_times_3')",
			}, ColliderUsage{}, nil
		case b.Kind == BranchKindCubeSquare:
			return ColliderProposal{
				Action:       ColliderActionCloseSquare,
				Thought:      "Check commutator [alpha, beta](1): 3*(1+2)=9 != (3*1)+2=5.",
				Conclude:     true,
				PythonScript: "x = 1\nassert 3*(x+2) != (3*x)+2\nprint('NON_COMMUTATIVE_DEFECT: [shift_plus_2, scale_times_3] = 4 != 0')",
			}, ColliderUsage{}, nil

		case b.Title == "Globe Horner":
			return ColliderProposal{
				Action:        ColliderActionTestClaim,
				Thought:       "Horner evaluation.",
				Conclude:      true,
				SourceObject:  "PolyCoeffs",
				TargetObject:  "GridValues",
				MorphismLabel: "horner_eval",
				PythonScript:  "print('VERIFIED: horner_eval')",
			}, ColliderUsage{}, nil
		case b.Title == "Globe Vandermonde":
			return ColliderProposal{
				Action:        ColliderActionTestClaim,
				Thought:       "Direct monomial sum evaluation.",
				Conclude:      true,
				SourceObject:  "PolyCoeffs",
				TargetObject:  "GridValues",
				MorphismLabel: "vandermonde_eval",
				PythonScript:  "print('VERIFIED: vandermonde_eval')",
			}, ColliderUsage{}, nil
		case b.Kind == BranchKindGlobeBridge:
			return ColliderProposal{
				Action:   ColliderActionBridgeGlobe,
				Thought:  "Verify natural equivalence between Horner nested multiplication and Vandermonde dot product.",
				Conclude: true,
				PythonScript: `coeffs = [3, -2, 5, 1]
for x in (-2.0, -0.5, 0.0, 1.5, 4.0):
    horner = ((coeffs[3]*x + coeffs[2])*x + coeffs[1])*x + coeffs[0]
    vander = sum(c * (x**i) for i, c in enumerate(coeffs))
    assert abs(horner - vander) < 1e-12
print("GLOBULAR_2_CELL_VERIFIED: horner_eval <=> vandermonde_eval isomorphic")
`,
			}, ColliderUsage{}, nil

		case b.Title == "Good Sheaf Cover":
			return ColliderProposal{
				Action:       ColliderActionDecomposeCover,
				Thought:      "Cover [-1, 1] by U1=[-1, 0] and U2=[0, 1] overlapping at {0}.",
				CoverTitle:   "Continuous ReLU Ramp",
				SourceObject: "InputDomain",
				TargetObject: "ReLUEnvelope",
				OverlapSpec:  "x = 0: s1(0) == s2(0)",
				Patches: []SheafPatchSpec{
					{Label: "U1_neg", Goal: "s1(x)=0 on [-1,0]"},
					{Label: "U2_pos", Goal: "s2(x)=x on [0,1]"},
				},
			}, ColliderUsage{}, nil
		case b.Title == "Obstructed Sheaf Cover":
			return ColliderProposal{
				Action:      ColliderActionDecomposeCover,
				Thought:     "Cover [-1, 1] with mismatched step sections at x=0.",
				CoverTitle:  "Step Discontinuity Test",
				OverlapSpec: "x = 0: s1(0) == s2(0)",
				Patches: []SheafPatchSpec{
					{Label: "V1_left", Goal: "s1(x)=-1 on [-1,0]"},
					{Label: "V2_right", Goal: "s2(x)=+1 on [0,1]"},
				},
			}, ColliderUsage{}, nil
		case b.Kind == BranchKindSheafPatch:
			return ColliderProposal{
				Action:       ColliderActionTestClaim,
				Thought:      "Verify local patch section.",
				Conclude:     true,
				PythonScript: "print('VERIFIED: local patch section ok')",
			}, ColliderUsage{}, nil
		case b.Kind == BranchKindSheafGluing && strings.Contains(b.Title, "Continuous ReLU"):
			return ColliderProposal{
				Action:       ColliderActionGlueSheaf,
				Thought:      "s1(0)=0 == s2(0)=0.",
				Conclude:     true,
				PythonScript: "assert 0.0 == 0.0\nprint('SHEAF_GLUED_GLOBAL: s1(0)==s2(0)==0')",
			}, ColliderUsage{}, nil
		case b.Kind == BranchKindSheafGluing:
			return ColliderProposal{
				Action:       ColliderActionGlueSheaf,
				Thought:      "Detect Cech jump s1(0)=-1 != s2(0)=+1.",
				Conclude:     true,
				PythonScript: "assert -1.0 != 1.0\nprint('CECH_OVERLAP_OBSTRUCTION: jump of +2.0 at overlap x=0')",
			}, ColliderUsage{}, nil
		default:
			return ColliderProposal{Action: ColliderActionThink, Thought: "noop"}, ColliderUsage{}, nil
		}
	})

	rep, err := col.Run(context.Background(), thinker, ColliderRunOptions{MaxSteps: 35})
	if err != nil {
		t.Fatalf("col.Run: %v", err)
	}
	sh := rep.Status.HyperShapes

	var sawCubeDefect, sawGlobeIso, sawGlued, sawSheafObs bool
	for _, c2 := range sh.Cells2 {
		if c2.Shape == ShapeCube2 && c2.Coherence == CoherenceCubeDefect {
			sawCubeDefect = true
		}
		if c2.Shape == ShapeGlobe2 && c2.Coherence == CoherenceGlobeIso {
			sawGlobeIso = true
		}
	}
	for _, sc := range sh.SheafCovers {
		if sc.Status == SheafStatusGlued && sc.GluedCellID != "" {
			sawGlued = true
		}
		if sc.Status == SheafStatusObstruction {
			sawSheafObs = true
		}
	}
	if !sawCubeDefect || !sawGlobeIso || !sawGlued || !sawSheafObs {
		t.Fatalf("missing expected 2D shapes: cubeDefect=%v globeIso=%v sheafGlued=%v sheafObs=%v",
			sawCubeDefect, sawGlobeIso, sawGlued, sawSheafObs)
	}
}

func TestColliderFunctorialHigherCellFalsificationCascade(t *testing.T) {
	cfg := config.Default()
	cfg.Root = t.TempDir()
	cfg.Sandbox = false

	col, err := OpenOrCreateCollider(cfg, "functorial_cascade", ColliderOptions{Patience: 5, PacketBudget: 1200})
	if err != nil {
		t.Fatalf("OpenOrCreateCollider: %v", err)
	}
	defer col.Close()

	// Root dilemma branch + independent leg g: MidObj -> EndObj.
	_, _ = col.SeedProblem("Conditional Leg f Root", "Investigate f: StartObj -> MidObj under linear superposition.", 1.4)
	_, _ = col.SeedProblem("Independent Leg g", "Verify unconditional g: MidObj -> EndObj.", 1.35)

	// Force -C to wait 2 think steps so +C AND the horn_filler (g o f) BOTH reach 'verified' first,
	// then -C proves COUNTEREXAMPLE_VERIFIED and cascades refutation across +C, horn_filler, f, g o f, and simplex_2!
	thinker := ColliderThinkerFunc(func(_ context.Context, brief ColliderBrief) (ColliderProposal, ColliderUsage, error) {
		b := brief.Branch
		switch {
		case b.Title == "Conditional Leg f Root":
			return ColliderProposal{
				Action:          ColliderActionForkDilemma,
				Thought:         "Fork on linear_superposition.",
				AssumptionKey:   "linear_superposition",
				ConstructiveAim: "Verify f: StartObj -> MidObj assuming linear_superposition=true.",
				AdversarialAim:  "Search nonlinear saturation counterexample to linear_superposition.",
			}, ColliderUsage{}, nil

		case b.Title == "Independent Leg g":
			return ColliderProposal{
				Action:        ColliderActionTestClaim,
				Thought:       "Unconditional 1-cell g: MidObj -> EndObj.",
				Conclude:      true,
				SourceObject:  "MidObj",
				TargetObject:  "EndObj",
				MorphismLabel: "g_unconditional",
				PythonScript:  "print('VERIFIED: g_unconditional')",
			}, ColliderUsage{}, nil

		case b.Kind == BranchKindConstructive:
			return ColliderProposal{
				Action:        ColliderActionTestClaim,
				Thought:       "Conditional 1-cell f: StartObj -> MidObj under assumption_linear_superposition.",
				Conclude:      true,
				SourceObject:  "StartObj",
				TargetObject:  "MidObj",
				MorphismLabel: "f_conditional",
				PythonScript:  "print('VERIFIED: f_conditional')",
			}, ColliderUsage{}, nil

		case b.Kind == BranchKindHornFiller:
			return ColliderProposal{
				Action:       ColliderActionFillHorn,
				Thought:      "Compose g o f: StartObj -> EndObj.",
				Conclude:     true,
				PythonScript: "print('COHERENT_2_SIMPLEX: g o f verified conditionally')",
			}, ColliderUsage{}, nil

		case b.Kind == BranchKindAdversarial:
			if b.StepsRun < 2 {
				// Yield scheduling priority via consecutive_miss decay until +C and horn_filler finish!
				return ColliderProposal{Action: ColliderActionThink, Thought: "Refining counterexample search grid..."}, ColliderUsage{}, nil
			}
			return ColliderProposal{
				Action:       ColliderActionFalsify,
				Thought:      "tanh(1+1) != tanh(1)+tanh(1) refutes linear_superposition!",
				PythonScript: "import math\nassert abs(math.tanh(2.0) - 2*math.tanh(1.0)) > 0.5\nprint('COUNTEREXAMPLE_VERIFIED: saturation nonlinearity refutes linear_superposition')",
			}, ColliderUsage{}, nil

		default:
			return ColliderProposal{Action: ColliderActionThink, Thought: "noop"}, ColliderUsage{}, nil
		}
	})

	rep, err := col.Run(context.Background(), thinker, ColliderRunOptions{MaxSteps: 20})
	if err != nil {
		t.Fatalf("col.Run: %v", err)
	}
	sh := rep.Status.HyperShapes

	// Check 1-cells: f_conditional AND composite (g_unconditional o f_conditional) MUST be 'refuted',
	// while g_unconditional MUST remain 'verified'!
	c1Status := map[string]string{}
	for _, c1 := range sh.Cells1 {
		c1Status[c1.Label] = c1.Status
	}
	if c1Status["f_conditional"] != "refuted" {
		t.Fatalf("expected f_conditional 1-cell to be refuted, got %q (all=%v)", c1Status["f_conditional"], c1Status)
	}
	if c1Status["(g_unconditional o f_conditional)"] != "refuted" {
		t.Fatalf("expected composite 1-cell (g o f) to cascade to refuted, got %q (all=%v)", c1Status["(g_unconditional o f_conditional)"], c1Status)
	}
	if c1Status["g_unconditional"] != "verified" {
		t.Fatalf("expected independent 1-cell g_unconditional to remain verified, got %q", c1Status["g_unconditional"])
	}
	if len(sh.Cells2) != 1 || sh.Cells2[0].Status != "refuted" {
		t.Fatalf("expected 2-simplex cell to cascade to refuted, got %+v", sh.Cells2)
	}
}

func TestColliderSelfDiscoveredSynapseScorerUpgrades(t *testing.T) {
	cfg := config.Default()
	cfg.Root = t.TempDir()
	cfg.Sandbox = false

	col, err := OpenOrCreateCollider(cfg, "self_discovered_v2", ColliderOptions{Patience: 4, PacketBudget: 1200})
	if err != nil {
		t.Fatalf("OpenOrCreateCollider: %v", err)
	}
	defer col.Close()

	// 1. Target-need self-laundering trap: sharing ONLY 1 atomic token ("alpha") with a
	// 3-token parked NEED ("alpha beta gamma") without any external intermediary MUST NOT
	// launder `need` itself as `midSyn` to manufacture fake 2hop:beta / 2hop:gamma bridges!
	_, _ = col.SeedProblem("Self-Laundering Trap Need", "Test 1-token overlap immunity.", 1.5)
	// 2. Wide chatter hub trap: 18-token chatter intermediate MUST NOT manufacture a false 2-hop collision!
	_, _ = col.SeedProblem("Wide Hub Trap Need", "Test wide-hub noise suppression.", 1.4)
	_, _ = col.SeedProblem("Wide Chatter Hub Mid", "Noisy wide intermediate.", 1.3)
	// 3. Donor emitting "alpha zeta rarehubentry".
	_, _ = col.SeedProblem("Trap Donor", "Emit single-overlap and wide-hub tokens.", 1.1)

	thinker := ColliderThinkerFunc(func(_ context.Context, brief ColliderBrief) (ColliderProposal, ColliderUsage, error) {
		switch brief.Branch.Title {
		case "Self-Laundering Trap Need":
			return ColliderProposal{
				Action:         ColliderActionParkObstruction,
				Thought:        "Park 3-token need sharing only alpha with donor.",
				NeedStatement:  "alpha beta gamma",
				StructuralTags: "alpha beta gamma",
			}, ColliderUsage{}, nil
		case "Wide Hub Trap Need":
			return ColliderProposal{
				Action:         ColliderActionParkObstruction,
				Thought:        "Park 2-token need connected only via an 18-token noisy hub.",
				NeedStatement:  "hubtargetone hubtargettwo",
				StructuralTags: "hubtargetone hubtargettwo",
			}, ColliderUsage{}, nil
		case "Wide Chatter Hub Mid":
			return ColliderProposal{
				Action:         ColliderActionParkObstruction,
				Thought:        "Noisy 18-token chatter branch.",
				NeedStatement:  "rarehubentry hubtargetone hubtargettwo chata chatb chatc chatd chate chatf chatg chath chati chatj chatk chatl chatm chatn chato",
				StructuralTags: "rarehubentry",
			}, ColliderUsage{}, nil
		case "Trap Donor":
			return ColliderProposal{
				Action:         ColliderActionTestClaim,
				Thought:        "Emit verified yield touching only 1 token of Trap Need 1 and only the wide hub for Trap Need 2.",
				Conclude:       true,
				YieldStatement: "alpha zeta rarehubentry",
				StructuralTags: "alpha zeta rarehubentry",
				PythonScript:   "print('VERIFIED: trap donor')",
			}, ColliderUsage{}, nil
		default:
			return ColliderProposal{Action: ColliderActionThink, Thought: "noop"}, ColliderUsage{}, nil
		}
	})

	rep, err := col.Run(context.Background(), thinker, ColliderRunOptions{MaxSteps: 10})
	if err != nil {
		t.Fatalf("col.Run: %v", err)
	}
	for _, c := range rep.Status.Collisions {
		if c.NeedBranchID == "b001" || c.NeedBranchID == "b002" {
			t.Fatalf("expected 0 false-positive collisions on self-laundering or wide-hub traps, got %+v", c)
		}
	}
}
