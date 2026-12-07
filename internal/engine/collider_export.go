package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/tommac/contextless/internal/config"
)

// ProfileColliderThinker invokes a configured ContextlessAI profile via a
// temporary scratch workspace, enforcing the Gemini 4 Carbon project rule if
// any Gemini profile is selected.
type ProfileColliderThinker struct {
	Cfg     config.Config
	Profile string
}

func (p ProfileColliderThinker) Propose(ctx context.Context, brief ColliderBrief) (ColliderProposal, ColliderUsage, error) {
	prof := strings.TrimSpace(p.Profile)
	if strings.Contains(strings.ToLower(prof), "gemini") && !strings.Contains(prof, "gemini-4-carbon") {
		return ColliderProposal{}, ColliderUsage{}, fmt.Errorf("collider profile thinker: Gemini requires gemini-4-carbon (got %q)", prof)
	}
	tmpRoot, err := os.MkdirTemp("", "cx-collider-prof-*")
	if err != nil {
		return ColliderProposal{}, ColliderUsage{}, err
	}
	defer os.RemoveAll(tmpRoot)

	cfg := p.Cfg
	cfg.Root = tmpRoot
	cfg.IndexPolicy = config.IndexPolicyOff
	cfg.Review = "off"
	cfg.RecallRounds = 0
	if prof != "" {
		cfg.Enable = []string{prof}
		cfg.Routing = map[string][]string{config.RoleResponder: {prof}}
	}
	e, err := Create(cfg, "step", "Collider Step", "Single atomic collider proposal")
	if err != nil {
		return ColliderProposal{}, ColliderUsage{}, err
	}
	defer e.Close()

	ans, err := e.Ask(ctx, brief.Prompt+"\n\nOutput ONLY the JSON object.")
	if err != nil {
		return ColliderProposal{}, ColliderUsage{}, err
	}
	reply := ans.Assistant.Body
	prop, err := ParseColliderProposalJSON(reply)
	if err != nil {
		return ColliderProposal{}, ColliderUsage{}, err
	}
	return prop, ColliderUsage{
		InputTokens:  len(brief.Prompt) / 4,
		OutputTokens: len(reply) / 4,
	}, nil
}

// ---------------------------------------------------------------------------
// Obsidian JSON Canvas 1.0 Exporter (`ExportObsidianCanvas`)
// ---------------------------------------------------------------------------

type obsidianCanvasSpecNode struct {
	ID     string `json:"id"`
	Type   string `json:"type"`
	Text   string `json:"text"`
	X      int    `json:"x"`
	Y      int    `json:"y"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Color  string `json:"color,omitempty"`
}

type obsidianCanvasSpecEdge struct {
	ID       string `json:"id"`
	FromNode string `json:"fromNode"`
	FromSide string `json:"fromSide,omitempty"`
	ToNode   string `json:"toNode"`
	ToSide   string `json:"toSide,omitempty"`
	Color    string `json:"color,omitempty"`
	Label    string `json:"label,omitempty"`
}

type obsidianCanvasSpec struct {
	Nodes []obsidianCanvasSpecNode `json:"nodes"`
	Edges []obsidianCanvasSpecEdge `json:"edges"`
}

func obsidianColorForStatus(status, kind string) string {
	switch status {
	case BranchStatusVerified:
		return "4" // green
	case BranchStatusRefuted:
		return "1" // red
	case BranchStatusParked:
		return "3" // yellow / amber
	case BranchStatusActive:
		if kind == BranchKindSplice {
			return "6" // purple
		}
		return "5" // cyan
	default:
		if kind == BranchKindSplice {
			return "6"
		}
		return "" // neutral gray
	}
}

// ExportObsidianCanvas writes the Thought Collider DAG (branches, falsification
// cascades, parked obstructions, and cross-timeline synapse collisions) as an
// Obsidian-compatible `.canvas` JSON file.
func (c *Collider) ExportObsidianCanvas(outPath string) error {
	st, err := c.Status()
	if err != nil {
		return err
	}
	synByBranch := map[string][]ColliderSynapse{}
	for _, s := range st.Synapses {
		synByBranch[s.BranchID] = append(synByBranch[s.BranchID], s)
	}

	// Group branches by depth for clean top-to-bottom layered layout.
	byDepth := map[int][]ColliderBranch{}
	maxD := 0
	for _, b := range st.Branches {
		byDepth[b.Depth] = append(byDepth[b.Depth], b)
		if b.Depth > maxD {
			maxD = b.Depth
		}
	}

	var spec obsidianCanvasSpec
	const cardW, cardH, xGap, yGap = 380, 250, 440, 330

	for d := 0; d <= maxD; d++ {
		row := byDepth[d]
		sort.Slice(row, func(i, j int) bool { return row[i].ID < row[j].ID })
		startX := -((len(row) - 1) * xGap) / 2
		for idx, b := range row {
			var md strings.Builder
			fmt.Fprintf(&md, "### %s · `%s` (`%s`)\n", b.ID, b.Status, b.Kind)
			fmt.Fprintf(&md, "**%s**\n\n", b.Title)
			fmt.Fprintf(&md, "- Steps: `%d` (miss `%d/%d`)\n", b.StepsRun, b.ConsecutiveMiss, st.Patience)
			if len(b.DependsOnKeys) > 0 {
				fmt.Fprintf(&md, "- Depends: `%s`\n", strings.Join(b.DependsOnKeys, ", "))
			}
			if b.ReceiptID != "" {
				fmt.Fprintf(&md, "- Receipt: `%s`\n", b.ReceiptID)
			}
			for _, syn := range synByBranch[b.ID] {
				fmt.Fprintf(&md, "- **%s** (`%s`): %s\n", strings.ToUpper(syn.Kind), syn.ID, oneLine(syn.Statement, 90))
			}
			if b.VerifiedSummary != "" {
				fmt.Fprintf(&md, "\n> **Verified**: %s\n", oneLine(b.VerifiedSummary, 140))
			}
			if b.RefutedReason != "" {
				fmt.Fprintf(&md, "\n> **Refuted**: %s\n", oneLine(b.RefutedReason, 140))
			}

			spec.Nodes = append(spec.Nodes, obsidianCanvasSpecNode{
				ID:     b.ID,
				Type:   "text",
				Text:   md.String(),
				X:      startX + idx*xGap,
				Y:      d * yGap,
				Width:  cardW,
				Height: cardH,
				Color:  obsidianColorForStatus(b.Status, b.Kind),
			})

			if b.ParentID != "" {
				lbl := b.Kind
				if b.AssumptionKey != "" {
					if b.AssumptionPolarity > 0 {
						lbl = "+C: " + b.AssumptionKey + "=true"
					} else if b.AssumptionPolarity < 0 {
						lbl = "-C: " + b.AssumptionKey + "=false"
					}
				}
				spec.Edges = append(spec.Edges, obsidianCanvasSpecEdge{
					ID:       fmt.Sprintf("e-%s-%s", b.ParentID, b.ID),
					FromNode: b.ParentID,
					FromSide: "bottom",
					ToNode:   b.ID,
					ToSide:   "top",
					Label:    lbl,
				})
			}
		}
	}

	for _, col := range st.Collisions {
		spec.Edges = append(spec.Edges, obsidianCanvasSpecEdge{
			ID:       "edge-" + col.ID,
			FromNode: col.YieldBranchID,
			FromSide: "right",
			ToNode:   col.SpliceBranchID,
			ToSide:   "left",
			Color:    "6", // purple/gold highlight for cross-timeline serendipity
			Label:    fmt.Sprintf("SYNAPSE COLLISION (%.2f): %s", col.Score, strings.Join(col.BridgeTerms, ", ")),
		})
	}

	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(spec, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(outPath, append(raw, '\n'), 0o644)
}

// ---------------------------------------------------------------------------
// Standalone Interactive HTML Workbench Exporter (`ExportWorkbenchHTML`)
// ---------------------------------------------------------------------------

// ExportWorkbenchHTML renders a self-contained HTML/CSS/JS inspector for the
// Thought Collider DAG, step log, falsification cascades, and synapse bridges.
func (c *Collider) ExportWorkbenchHTML(outPath string) error {
	st, err := c.Status()
	if err != nil {
		return err
	}
	c.mu.Lock()
	sRows, err := c.DB.Query(
		`SELECT step_num, branch_id, action, thought, verify_exit_code, verify_output, progress_made, consecutive_miss_after
		 FROM step_log ORDER BY step_num ASC`,
	)
	type stepView struct {
		StepNum  int    `json:"step_num"`
		BranchID string `json:"branch_id"`
		Action   string `json:"action"`
		Thought  string `json:"thought"`
		ExitCode int    `json:"exit_code"`
		Output   string `json:"output"`
		Progress bool   `json:"progress"`
		Miss     int    `json:"miss"`
	}
	var steps []stepView
	if err == nil {
		for sRows.Next() {
			var sv stepView
			var prog int
			if sRows.Scan(&sv.StepNum, &sv.BranchID, &sv.Action, &sv.Thought, &sv.ExitCode, &sv.Output, &prog, &sv.Miss) == nil {
				sv.Progress = prog != 0
				steps = append(steps, sv)
			}
		}
		sRows.Close()
	}
	c.mu.Unlock()

	payloadJSON, _ := json.Marshal(map[string]any{
		"status": st,
		"steps":  steps,
	})

	var doc strings.Builder
	doc.WriteString(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<title>ContextlessAI Thought Collider — ` + html.EscapeString(st.Name) + `</title>
<style>
  :root { --bg:#0b1020; --panel:#131a2e; --ink:#e8edf9; --muted:#95a2c6; --green:#22c55e; --red:#ef4444; --amber:#f59e0b; --purple:#a855f7; --cyan:#38bdf8; --gray:#64748b; }
  * { box-sizing:border-box; }
  body { margin:0; font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,sans-serif; background:var(--bg); color:var(--ink); padding:24px; }
  h1 { margin:0 0 6px; font-size:22px; }
  .sub { color:var(--muted); font-size:13px; margin-bottom:18px; }
  .stats { display:flex; gap:12px; flex-wrap:wrap; margin-bottom:20px; }
  .pill { background:var(--panel); border:1px solid #24304d; border-radius:8px; padding:10px 14px; font-size:13px; }
  .grid { display:grid; grid-template-columns:1.25fr 1fr; gap:18px; }
  .card { background:var(--panel); border:1px solid #24304d; border-radius:10px; padding:16px; }
  .branch { border-left:4px solid var(--gray); padding:10px 12px; margin-bottom:10px; background:#0f1629; border-radius:6px; }
  .branch.verified { border-left-color:var(--green); }
  .branch.refuted { border-left-color:var(--red); }
  .branch.parked_obstruction { border-left-color:var(--amber); }
  .branch.active { border-left-color:var(--cyan); }
  .branch.splice { border-left-color:var(--purple); }
  .badge { display:inline-block; padding:2px 7px; border-radius:4px; font-size:11px; font-weight:600; text-transform:uppercase; background:#1e293b; }
  .collision { border:1px solid var(--purple); background:#1c1233; padding:12px; border-radius:8px; margin-bottom:10px; }
  pre { background:#070b16; padding:8px 10px; border-radius:6px; overflow-x:auto; font-size:12px; color:#cbd5e1; }
  .step { border-bottom:1px solid #1e293b; padding:8px 0; font-size:13px; }
</style>
</head>
<body>
<h1>ContextlessAI Thought Collider: ` + html.EscapeString(st.Name) + `</h1>
<div class="sub">Falsification-driven -as-of branching, watched-receipt cascades, 5-miss pruning, and cross-timeline synapse collisions</div>
<div class="stats">
  <div class="pill">Total Steps: <b>` + fmt.Sprintf("%d", st.TotalSteps) + `</b></div>
  <div class="pill">Branches: <b>` + fmt.Sprintf("%d", len(st.Branches)) + `</b></div>
  <div class="pill">Verified: <b style="color:var(--green)">` + fmt.Sprintf("%d", st.CountsByStatus[BranchStatusVerified]) + `</b></div>
  <div class="pill">Refuted (Cascade): <b style="color:var(--red)">` + fmt.Sprintf("%d", st.CountsByStatus[BranchStatusRefuted]) + `</b></div>
  <div class="pill">Parked Obstructions: <b style="color:var(--amber)">` + fmt.Sprintf("%d", st.CountsByStatus[BranchStatusParked]) + `</b></div>
  <div class="pill">Pruned (Patience): <b style="color:var(--gray)">` + fmt.Sprintf("%d", st.CountsByStatus[BranchStatusPruned]) + `</b></div>
  <div class="pill">Synapse Collisions: <b style="color:var(--purple)">` + fmt.Sprintf("%d", len(st.Collisions)) + `</b></div>
</div>
<div class="grid">
  <div class="card">
    <h3 style="margin-top:0">Thought Branches &amp; Lineage</h3>
`)
	for _, b := range st.Branches {
		cls := b.Status
		if b.Kind == BranchKindSplice && b.Status == BranchStatusVerified {
			cls = "verified splice"
		}
		doc.WriteString(fmt.Sprintf(`<div class="branch %s"><div><b>%s</b> · <span class="badge">%s</span> · <span class="badge">%s</span>`,
			html.EscapeString(cls), html.EscapeString(b.ID), html.EscapeString(b.Kind), html.EscapeString(b.Status)))
		if b.ParentID != "" {
			doc.WriteString(fmt.Sprintf(` · parent <code>%s@t%06d</code>`, html.EscapeString(b.ParentID), b.ForkAsOfSeq))
		}
		if b.SpliceFromID != "" {
			doc.WriteString(fmt.Sprintf(` · spliced from <code>%s</code>`, html.EscapeString(b.SpliceFromID)))
		}
		doc.WriteString(`</div>`)
		doc.WriteString(fmt.Sprintf(`<div style="margin-top:4px;font-weight:600">%s</div>`, html.EscapeString(b.Title)))
		doc.WriteString(fmt.Sprintf(`<div style="font-size:12px;color:var(--muted);margin-top:3px">Steps: %d · Misses: %d/%d`, b.StepsRun, b.ConsecutiveMiss, st.Patience))
		if b.ReceiptID != "" {
			doc.WriteString(fmt.Sprintf(` · Receipt: <code>%s</code>`, html.EscapeString(b.ReceiptID)))
		}
		doc.WriteString(`</div>`)
		if b.VerifiedSummary != "" {
			doc.WriteString(fmt.Sprintf(`<pre>%s</pre>`, html.EscapeString(b.VerifiedSummary)))
		}
		if b.RefutedReason != "" {
			doc.WriteString(fmt.Sprintf(`<pre style="color:#fca5a5">%s</pre>`, html.EscapeString(b.RefutedReason)))
		}
		doc.WriteString(`</div>`)
	}
	doc.WriteString(`</div><div class="card"><h3 style="margin-top:0">Cross-Timeline Synapse Collisions</h3>`)
	if len(st.Collisions) == 0 {
		doc.WriteString(`<div style="color:var(--muted);font-size:13px">No cross-branch collisions recorded yet.</div>`)
	}
	for _, col := range st.Collisions {
		doc.WriteString(fmt.Sprintf(
			`<div class="collision"><b>%s</b>: Parked <code>%s</code> (%s) &times; Verified Donor <code>%s</code> (%s) &rarr; Woke <code>%s</code> (score <b>%.2f</b>)<div style="font-size:12px;margin-top:4px;color:#e9d5ff">Bridge terms: <code>%s</code></div></div>`,
			html.EscapeString(col.ID),
			html.EscapeString(col.NeedBranchID), html.EscapeString(col.NeedSynapseID),
			html.EscapeString(col.YieldBranchID), html.EscapeString(col.YieldSynapseID),
			html.EscapeString(col.SpliceBranchID), col.Score,
			html.EscapeString(strings.Join(col.BridgeTerms, ", ")),
		))
	}
	doc.WriteString(`<h3>Execution Step Audit</h3>`)
	for _, sv := range steps {
		doc.WriteString(fmt.Sprintf(
			`<div class="step"><b>#%d</b> [<code>%s</code> · <code>%s</code> · miss=%d] %s</div>`,
			sv.StepNum, html.EscapeString(sv.BranchID), html.EscapeString(sv.Action), sv.Miss, html.EscapeString(oneLine(sv.Thought, 140)),
		))
	}
	doc.WriteString(`</div></div>
<script id="collider-data" type="application/json">` + strings.ReplaceAll(string(payloadJSON), "</", `<\/`) + `</script>
</body></html>
`)

	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	return os.WriteFile(outPath, []byte(doc.String()), 0o644)
}

// ---------------------------------------------------------------------------
// Self-Contained $0 Model-Free Showcase (`cx collider demo`)
// ---------------------------------------------------------------------------

// ColliderDemoSummary reports the deterministic outcome of `RunColliderDemo`.
type ColliderDemoSummary struct {
	RunReport  ColliderRunReport `json:"run_report"`
	CanvasPath string            `json:"canvas_path,omitempty"`
	HTMLPath   string            `json:"html_path,omitempty"`
}

// RunColliderDemo executes a deterministic, zero-API-key demonstration of all
// five Thought Collider mechanisms: counterfactual +C/-C branching, executable
// Python Reality Gate counterexample falsification + watched-receipt cascade,
// 5-miss zombie tangent pruning, parked NEED obstructions, and cross-timeline
// YIELD synapse collision & splice synthesis.
func RunColliderDemo(outDir string) (ColliderDemoSummary, error) {
	var sum ColliderDemoSummary
	workRoot := outDir
	cleanup := false
	if strings.TrimSpace(workRoot) == "" {
		tmp, err := os.MkdirTemp("", "cx-collider-demo-*")
		if err != nil {
			return sum, err
		}
		workRoot = tmp
		cleanup = true
	} else if err := os.MkdirAll(workRoot, 0o755); err != nil {
		return sum, err
	}
	if cleanup {
		defer os.RemoveAll(workRoot)
	}

	cfg := config.Default()
	cfg.Root = workRoot
	cfg.Sandbox = false
	cfg.IndexPolicy = config.IndexPolicyManual

	col, err := OpenOrCreateCollider(cfg, "discovery", ColliderOptions{
		Patience:     3, // crisp 3-miss lease for fast demo inspection
		PacketBudget: 1200,
		MaxForkDepth: 4,
	})
	if err != nil {
		return sum, err
	}
	defer col.Close()

	// Seed Problem A: Measure-preserving frequency warping (functional analysis)
	_, err = col.SeedProblem(
		"Non-Injective Measure-Preserving Frequency Warping",
		"Determine whether a continuous map phi: R -> R can be non-injective while preserving Lebesgue integral pullbacks int g(phi(x)) dx = int g(y) dy for all integrable test functions g.",
		1.2,
	)
	if err != nil {
		return sum, err
	}

	// Seed Problem B: Piecewise-linear chaotic ergodic maps (unrelated dynamical systems seed)
	_, err = col.SeedProblem(
		"Ergodic Piecewise-Linear Zigzag Dynamics",
		"Characterize branch preimages and Perron-Frobenius Jacobian weights for symmetric piecewise-linear folding maps on R.",
		1.0,
	)
	if err != nil {
		return sum, err
	}

	thinker := ColliderThinkerFunc(func(_ context.Context, brief ColliderBrief) (ColliderProposal, ColliderUsage, error) {
		b := brief.Branch
		switch {
		case strings.HasPrefix(b.Title, "Refined Non-Injective"):
			return ColliderProposal{
				Action:         ColliderActionParkObstruction,
				Thought:        "To construct a continuous non-injective map on R preserving global Lebesgue pullback integrals, we need an explicit piecewise-linear three-to-one map with inverse_jacobian_sum_one.",
				NeedStatement:  "Need an explicit continuous three-to-one piecewise-linear map on R satisfying inverse_jacobian_sum_one so Lebesgue pullback integrals match.",
				StructuralTags: "piecewise_linear three_to_one inverse_jacobian_sum_one lebesgue_pullback_invariant",
			}, ColliderUsage{}, nil

		case b.Title == "Non-Injective Measure-Preserving Frequency Warping" && b.StepsRun == 0:
			return ColliderProposal{
				Action:          ColliderActionForkDilemma,
				Thought:         "Split into (+C) assuming every continuous measure-preserving map on R is a monotone bijection vs. (-C) searching for a non-monotone counterexample.",
				AssumptionKey:   "monotone_bijection",
				ConstructiveAim: "Prove continuous measure-preserving maps on R must be strictly monotone bijections.",
				AdversarialAim:  "Construct an executable Python counterexample: a non-monotone map preserving Lebesgue measure.",
			}, ColliderUsage{}, nil

		case b.Kind == BranchKindAdversarial && b.AssumptionKey == "assumption_monotone_bijection" && b.StepsRun == 0:
			// First red-team attempt tries smooth quadratic x^2, which fails Reality Gate (logged to events_fts).
			return ColliderProposal{
				Action:  ColliderActionFalsify,
				Thought: "First attempt: test smooth non-injective map phi(x) = x^2 against Lebesgue pullback invariance.",
				PythonScript: `import math
# Test phi(x) = x^2 on g(y) = exp(-y^2)
N = 4000
a, b = -3.0, 3.0
h = (b - a) / N
lhs = sum(math.exp(-((a + (i+0.5)*h)**2)**2) for i in range(N)) * h
rhs = sum(math.exp(-((a + (i+0.5)*h)**2)) for i in range(N)) * h
assert abs(lhs - rhs) < 1e-3, f"x^2 fails measure preservation: {lhs:.4f} != {rhs:.4f}"
print("COUNTEREXAMPLE_VERIFIED: x^2")
`,
			}, ColliderUsage{}, nil

		case b.Kind == BranchKindConstructive && b.AssumptionKey == "assumption_monotone_bijection" && b.StepsRun == 0:
			// +C spawns a dependent corollary child branch before -C's second attempt refutes both!
			return ColliderProposal{
				Action:       ColliderActionSpawnTangent,
				Thought:      "Assuming monotone_bijection=true, spawn a dependent corollary branch for automatic group invertibility.",
				TangentTitle: "Corollary assuming monotone_bijection=true",
				TangentGoal:  "Deduce automatic operator invertibility from assumption_monotone_bijection=true.",
			}, ColliderUsage{}, nil

		case b.Kind == BranchKindAdversarial && b.AssumptionKey == "assumption_monotone_bijection" && b.StepsRun >= 1:
			// Second red-team attempt uses constant-slope piecewise folding (+3, -3, +3) -> succeeds and cascades!
			return ColliderProposal{
				Action:  ColliderActionFalsify,
				Thought: "Quadratic Jacobian varied with x (seen in RealityGatePython error event); switch to piecewise-linear 3-to-1 zigzag with constant branch slopes (+3, -3, +3) on [-1, 1] and +1 outside.",
				PythonScript: `def phi(x):
    if x < -1.0: return x
    if x <= -1.0/3.0: return 3.0 * x + 2.0
    if x <= 1.0/3.0: return -3.0 * x
    if x <= 1.0: return 3.0 * x - 2.0
    return x

roots = [-2.0/3.0, 0.0, 2.0/3.0]
assert all(abs(phi(r)) < 1e-12 for r in roots)
print("COUNTEREXAMPLE_VERIFIED: continuous 3-to-1 zigzag phi(-2/3)=phi(0)=phi(2/3)=0 refutes monotone_bijection")
`,
			}, ColliderUsage{}, nil

		case b.Title == "Ergodic Piecewise-Linear Zigzag Dynamics" && b.StepsRun == 0:
			return ColliderProposal{
				Action:       ColliderActionSpawnTangent,
				Thought:      "Spawn a speculative prose-only tangent (to test automatic patience pruning), while keeping main dynamical branch focused on Perron-Frobenius Jacobian weights.",
				TangentTitle: "Unverified Speculative Prose Tangent",
				TangentGoal:  "Free-associate analogies without writing any executable Python tests.",
			}, ColliderUsage{}, nil

		case b.Title == "Ergodic Piecewise-Linear Zigzag Dynamics" && b.StepsRun >= 1:
			return ColliderProposal{
				Action:         ColliderActionTestClaim,
				Thought:        "Verify Perron-Frobenius transfer-operator identity: a 3-branch continuous piecewise-linear zigzag folding map has three preimages on (-1,1) whose inverse Jacobian magnitudes sum identically to 1/3 + 1/3 + 1/3 = 1.",
				Conclude:       true,
				YieldStatement: "Three-to-one continuous piecewise-linear zigzag folding map on R with slopes (+3,-3,+3) has inverse_jacobian_sum_one (1/3+1/3+1/3=1) and preserves Lebesgue integral pullbacks.",
				StructuralTags: "piecewise_linear three_to_one inverse_jacobian_sum_one lebesgue_pullback_invariant",
				PythonScript: `inv_jac_sum = 1.0/3.0 + 1.0/3.0 + 1.0/3.0
assert abs(inv_jac_sum - 1.0) < 1e-15
print("VERIFIED: Perron-Frobenius 3-branch zigzag inverse_jacobian_sum_one = 1.0")
`,
			}, ColliderUsage{}, nil

		case b.Kind == BranchKindSplice:
			return ColliderProposal{
				Action:   ColliderActionTestClaim,
				Thought:  "Synthesize the spliced Perron-Frobenius 3-branch zigzag operator from the dynamical systems timeline and verify exact Lebesgue pullback integral preservation across asymmetric L^1 test functions.",
				Conclude: true,
				PythonScript: `import math
def phi(x):
    if x < -1.0: return x
    if x <= -1.0/3.0: return 3.0 * x + 2.0
    if x <= 1.0/3.0: return -3.0 * x
    if x <= 1.0: return 3.0 * x - 2.0
    return x

N = 40000
a, b = -4.0, 4.0
h = (b - a) / N
for fn in (
    lambda y: math.exp(-y*y) * (1.0 + 0.7 * y + 0.3 * math.sin(2.0 * y)),
    lambda y: 1.0 / (1.0 + (y - 0.35)**2)**2,
):
    lhs = sum(fn(phi(a + (i + 0.5)*h)) for i in range(N)) * h
    rhs = sum(fn(a + (i + 0.5)*h) for i in range(N)) * h
    assert abs(lhs - rhs) < 1e-5, f"mismatch {lhs} vs {rhs}"
print("VERIFIED: Spliced 3-to-1 continuous zigzag preserves L^1 Lebesgue pullback integrals (err < 1e-5)")
`,
			}, ColliderUsage{}, nil

		default:
			return ColliderProposal{
				Action:  ColliderActionThink,
				Thought: "Unverified intermediate prose step.",
			}, ColliderUsage{}, nil
		}
	})

	// Also seed the refined post-obstruction branch (Priority 1.3 so it parks its NEED before Seed B emits its YIELD!).
	_, err = col.SeedProblem(
		"Refined Non-Injective Pullback Construction",
		"Construct and verify an explicit continuous non-injective map phi: R -> R preserving int g(phi(x)) dx = int g(y) dy.",
		1.3,
	)
	if err != nil {
		return sum, err
	}

	rep, err := col.Run(context.Background(), thinker, ColliderRunOptions{MaxSteps: 25})
	if err != nil {
		return sum, err
	}
	sum.RunReport = rep

	if !cleanup {
		cPath := filepath.Join(workRoot, "thought-collider.canvas")
		hPath := filepath.Join(workRoot, "thought-collider.html")
		if err := col.ExportObsidianCanvas(cPath); err != nil {
			return sum, err
		}
		if err := col.ExportWorkbenchHTML(hPath); err != nil {
			return sum, err
		}
		sum.CanvasPath = cPath
		sum.HTMLPath = hPath
	}
	return sum, nil
}
