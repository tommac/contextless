package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/tommac/contextless/internal/config"
	"github.com/tommac/contextless/internal/engine"
)

const colliderUsage = `usage: cx collider <subcommand> [args]

  demo [-out DIR] [-json]              run a $0 model-free 2D Thought Collider showcase
                                       (counterfactual +C/-C branching, Python Reality Gate,
                                       watched-receipt falsification cascade, 3-miss pruning,
                                       1D synapse collision, 2D simplicial horn-filling, and sheaf gluing)
  seed <name> [-title T] [-priority P] [-patience 5] [-budget 1200] <goal...>
                                       seed a new root problem branch into collider <name>
  run <name> [-endpoint URL -model M | -profile ID | -cmd-thinker BIN]
             [-max-steps 20] [-max-tokens 0] [-patience 5] [-budget 1200]
             [-verify-timeout 5s] [-no-hyper] [-canvas FILE] [-html FILE] [-json] -yes
                                       execute a bounded Thought Collider loop (requires -yes)
  status <name> [-json]                inspect branches, 0/1/2-cells, sheaf covers, and collisions
  shapes <name> [-kind all|cells0|cells1|cells2|horns|squares|globes|sheaves] [-json]
                                       query higher-categorical geometric structures & unfilled horns/squares
  export <name> [-canvas FILE] [-html FILE]
                                       export Thought DAG & Hyperdata to Obsidian .canvas and/or HTML Workbench
`

func runColliderCLI(ctx context.Context, cfg config.Config, args []string, logf func(string)) error {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, colliderUsage)
		return errors.New("collider: subcommand required (demo, seed, run, status, export)")
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "demo":
		f := flag.NewFlagSet("collider demo", flag.ContinueOnError)
		outDir := f.String("out", "", "optional directory to retain vaults, collider.db, .canvas, and .html")
		asJSON := f.Bool("json", false, "output JSON report")
		if err := f.Parse(rest); err != nil {
			return err
		}
		sum, err := engine.RunColliderDemo(*outDir)
		if err != nil {
			return err
		}
		if *asJSON {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			return enc.Encode(sum)
		}
		printColliderStatus(sum.RunReport.Status)
		fmt.Printf("\nStop reason: %s (%d steps executed, $0 model calls)\n", sum.RunReport.StopReason, sum.RunReport.StepsExecuted)
		if sum.CanvasPath != "" {
			fmt.Printf("Obsidian Canvas: %s\nHTML Workbench:  %s\n", sum.CanvasPath, sum.HTMLPath)
		}
		return nil

	case "seed":
		if len(rest) == 0 {
			return errors.New("usage: cx collider seed <name> [-title T] [-priority 1.0] <goal...>")
		}
		name := rest[0]
		f := flag.NewFlagSet("collider seed", flag.ContinueOnError)
		title := f.String("title", "", "branch title")
		prio := f.Float64("priority", 1.0, "scheduling priority")
		patience := f.Int("patience", 5, "consecutive non-verifying step limit before pruning")
		budget := f.Int("budget", 1200, "ranked packet token budget per step")
		rootOverride := f.String("root", "", "optional collider root directory override")
		if err := f.Parse(rest[1:]); err != nil {
			return err
		}
		if *rootOverride != "" {
			cfg.Root = *rootOverride
		}
		goal := strings.TrimSpace(strings.Join(f.Args(), " "))
		if goal == "" {
			return errors.New("collider seed: goal text required")
		}
		col, err := engine.OpenOrCreateCollider(cfg, name, engine.ColliderOptions{
			Patience:     *patience,
			PacketBudget: *budget,
		})
		if err != nil {
			return err
		}
		defer col.Close()
		b, err := col.SeedProblem(*title, goal, *prio)
		if err != nil {
			return err
		}
		fmt.Printf("seeded branch %s (%s) in collider %s\n", b.ID, b.Workspace, col.Name)
		return nil

	case "run":
		if len(rest) == 0 {
			return errors.New("usage: cx collider run <name> [-endpoint URL -model M | -profile ID] [-max-steps 20] -yes")
		}
		name := rest[0]
		f := flag.NewFlagSet("collider run", flag.ContinueOnError)
		endpoint := f.String("endpoint", "", "OpenAI-compatible endpoint (e.g. http://127.0.0.1:11434/v1 for local Ollama/MLX)")
		model := f.String("model", "", "model name for -endpoint (e.g. qwen3:8b, gpt-5.4-mini)")
		profile := f.String("profile", "", "ContextlessAI profile ID (e.g. kimi/kimi-code/k3.1-pro/high, gemini/gemini-4-carbon)")
		cmdThinker := f.String("cmd-thinker", "", "tool-free stdin->stdout wrapper command (e.g. /path/to/wrapper or 'gemini --model gemini-4-carbon -p ...')")
		maxSteps := f.Int("max-steps", 20, "hard cap on executed thinking steps")
		maxTokens := f.Int("max-tokens", 0, "optional hard cap on total prompt+completion tokens (0 = unlimited within max-steps)")
		patience := f.Int("patience", 5, "consecutive non-verifying step limit before pruning")
		budget := f.Int("budget", 1200, "ranked packet token budget per step")
		vTimeout := f.Duration("verify-timeout", 5*time.Second, "per-step Python Reality Gate timeout")
		noHyper := f.Bool("no-hyper", false, "disable 2D higher-categorical agenda (1D graph ablation mode)")
		canvasOut := f.String("canvas", "", "optional path to export Obsidian .canvas")
		htmlOut := f.String("html", "", "optional path to export standalone HTML Workbench")
		asJSON := f.Bool("json", false, "output JSON run report")
		rootOverride := f.String("root", "", "optional collider root directory override")
		yes := f.Bool("yes", false, "confirm bounded model execution")
		if err := f.Parse(rest[1:]); err != nil {
			return err
		}
		if *rootOverride != "" {
			cfg.Root = *rootOverride
		}
		if !*yes {
			return errors.New("collider run invokes a model loop; pass -yes to confirm bounded execution")
		}
		var thinker engine.ColliderThinker
		if strings.TrimSpace(*cmdThinker) != "" {
			thinker = engine.CommandColliderThinker{
				Command: strings.Fields(*cmdThinker),
			}
		} else if strings.TrimSpace(*endpoint) != "" || strings.TrimSpace(*model) != "" {
			thinker = engine.OpenAICompatibleThinker{
				Endpoint: *endpoint,
				Model:    *model,
			}
		} else {
			thinker = engine.ProfileColliderThinker{
				Cfg:     cfg,
				Profile: *profile,
			}
		}

		col, err := engine.OpenOrCreateCollider(cfg, name, engine.ColliderOptions{
			Patience:           *patience,
			PacketBudget:       *budget,
			VerifyTimeout:      *vTimeout,
			DisableHyperAgenda: *noHyper,
		})
		if err != nil {
			return err
		}
		defer col.Close()
		col.Log = logf

		rep, err := col.Run(ctx, thinker, engine.ColliderRunOptions{
			MaxSteps:       *maxSteps,
			MaxTotalTokens: *maxTokens,
		})
		if err != nil {
			return err
		}
		if *canvasOut != "" {
			if err := col.ExportObsidianCanvas(*canvasOut); err != nil {
				return err
			}
		}
		if *htmlOut != "" {
			if err := col.ExportWorkbenchHTML(*htmlOut); err != nil {
				return err
			}
		}
		if *asJSON {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			return enc.Encode(rep)
		}
		printColliderStatus(rep.Status)
		fmt.Printf("\nStop reason: %s (%d steps executed)\n", rep.StopReason, rep.StepsExecuted)
		return nil

	case "status":
		if len(rest) == 0 {
			return errors.New("usage: cx collider status <name> [-json]")
		}
		name := rest[0]
		f := flag.NewFlagSet("collider status", flag.ContinueOnError)
		asJSON := f.Bool("json", false, "output JSON status")
		rootOverride := f.String("root", "", "optional collider root directory override")
		if err := f.Parse(rest[1:]); err != nil {
			return err
		}
		if *rootOverride != "" {
			cfg.Root = *rootOverride
		}
		col, err := engine.OpenOrCreateCollider(cfg, name, engine.ColliderOptions{})
		if err != nil {
			return err
		}
		defer col.Close()
		st, err := col.Status()
		if err != nil {
			return err
		}
		if *asJSON {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			return enc.Encode(st)
		}
		printColliderStatus(st)
		return nil

	case "shapes":
		if len(rest) == 0 {
			return errors.New("usage: cx collider shapes <name> [-kind all|cells0|cells1|cells2|horns|squares|globes|sheaves] [-json]")
		}
		name := rest[0]
		f := flag.NewFlagSet("collider shapes", flag.ContinueOnError)
		kind := f.String("kind", "all", "geometric filter: all|cells0|cells1|cells2|horns|squares|globes|sheaves")
		asJSON := f.Bool("json", false, "output JSON geometric shapes")
		rootOverride := f.String("root", "", "optional collider root directory override")
		if err := f.Parse(rest[1:]); err != nil {
			return err
		}
		if *rootOverride != "" {
			cfg.Root = *rootOverride
		}
		col, err := engine.OpenOrCreateCollider(cfg, name, engine.ColliderOptions{})
		if err != nil {
			return err
		}
		defer col.Close()
		sh, err := col.Shapes()
		if err != nil {
			return err
		}
		if *asJSON {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			return enc.Encode(sh)
		}
		printColliderShapes(name, strings.ToLower(strings.TrimSpace(*kind)), sh)
		return nil

	case "export":
		if len(rest) == 0 {
			return errors.New("usage: cx collider export <name> [-canvas out.canvas] [-html out.html]")
		}
		name := rest[0]
		f := flag.NewFlagSet("collider export", flag.ContinueOnError)
		canvasOut := f.String("canvas", "", "output Obsidian .canvas path")
		htmlOut := f.String("html", "", "output HTML Workbench path")
		rootOverride := f.String("root", "", "optional collider root directory override")
		if err := f.Parse(rest[1:]); err != nil {
			return err
		}
		if *rootOverride != "" {
			cfg.Root = *rootOverride
		}
		if *canvasOut == "" && *htmlOut == "" {
			return errors.New("collider export: specify at least one of -canvas or -html")
		}
		col, err := engine.OpenOrCreateCollider(cfg, name, engine.ColliderOptions{})
		if err != nil {
			return err
		}
		defer col.Close()
		if *canvasOut != "" {
			if err := col.ExportObsidianCanvas(*canvasOut); err != nil {
				return err
			}
			fmt.Printf("wrote Obsidian Canvas: %s\n", *canvasOut)
		}
		if *htmlOut != "" {
			if err := col.ExportWorkbenchHTML(*htmlOut); err != nil {
				return err
			}
			fmt.Printf("wrote HTML Workbench:  %s\n", *htmlOut)
		}
		return nil

	default:
		fmt.Fprint(os.Stderr, colliderUsage)
		return fmt.Errorf("collider: unknown subcommand %q", sub)
	}
}

func printColliderStatus(st engine.ColliderStatus) {
	fmt.Printf("Collider %q (%d total steps, patience=%d, packet_budget=%d tok)\n",
		st.Name, st.TotalSteps, st.Patience, st.PacketBudget)
	fmt.Printf("Status counts: verified=%d  refuted=%d  parked=%d  pruned=%d  forked=%d  active=%d  collisions=%d\n",
		st.CountsByStatus[engine.BranchStatusVerified],
		st.CountsByStatus[engine.BranchStatusRefuted],
		st.CountsByStatus[engine.BranchStatusParked],
		st.CountsByStatus[engine.BranchStatusPruned],
		st.CountsByStatus[engine.BranchStatusForked],
		st.CountsByStatus[engine.BranchStatusActive],
		len(st.Collisions),
	)
	sh := st.HyperShapes
	fmt.Printf("Hyperdata 2D:  0-cells=%d  1-cells=%d  2-cells=%d  sheaf_covers=%d  open_horns=%d  open_squares=%d  open_globes=%d\n\n",
		len(sh.Cells0), len(sh.Cells1), len(sh.Cells2), len(sh.SheafCovers),
		len(sh.OpenHorns), len(sh.OpenSquares), len(sh.OpenGlobes),
	)
	for _, b := range st.Branches {
		lineage := "root"
		if b.ParentID != "" {
			lineage = fmt.Sprintf("from %s@t%06d", b.ParentID, b.ForkAsOfSeq)
		}
		if b.SpliceFromID != "" {
			lineage += fmt.Sprintf(" + splice(%s)", b.SpliceFromID)
		}
		fmt.Printf("  %-5s [%-18s | %-12s] steps=%-2d miss=%d/%d (%s) %s\n",
			b.ID, b.Status, b.Kind, b.StepsRun, b.ConsecutiveMiss, st.Patience, lineage, b.Title)
		if b.VerifiedSummary != "" {
			fmt.Printf("        ✓ %s\n", b.VerifiedSummary)
		}
		if b.RefutedReason != "" {
			fmt.Printf("        ✗ %s\n", b.RefutedReason)
		}
	}
	if len(st.Collisions) > 0 {
		fmt.Println("\nCross-Timeline Synapse Collisions:")
		for _, col := range st.Collisions {
			fmt.Printf("  %s: parked %s (%s) x donor %s (%s) -> woke %s (score=%.2f, bridges=%s)\n",
				col.ID, col.NeedBranchID, col.NeedSynapseID, col.YieldBranchID, col.YieldSynapseID,
				col.SpliceBranchID, col.Score, strings.Join(col.BridgeTerms, ", "))
		}
	}
	if len(sh.Cells2) > 0 || len(sh.SheafCovers) > 0 {
		fmt.Println("\nHigher-Categorical 2-Cells & Glued Sheaves:")
		for _, c2 := range sh.Cells2 {
			fmt.Printf("  %s [%-9s | %-22s | %-8s] %s x %s -> composite=%q (%s)\n",
				c2.ID, c2.Shape, c2.Coherence, c2.Status, c2.LeftCellID, c2.RightCellID, c2.CompositeCellID, c2.WitnessStatement)
		}
		for _, cov := range sh.SheafCovers {
			fmt.Printf("  %s [sheaf     | %-22s] %s (%d patches, glued_1cell=%q)\n",
				cov.ID, cov.Status, cov.GlobalTitle, len(cov.Patches), cov.GluedCellID)
		}
	}
}

func printColliderShapes(name, kind string, sh engine.HyperShapesSummary) {
	show := func(k string) bool { return kind == "all" || kind == "" || kind == k }
	fmt.Printf("Higher-Categorical Hyperdata Shapes for %q:\n", name)
	if show("cells0") {
		fmt.Printf("\n0-Cells (%d):\n", len(sh.Cells0))
		for _, c0 := range sh.Cells0 {
			fmt.Printf("  %-24s label=%q spec=%q (branch %s)\n", c0.ID, c0.Label, c0.InvariantSpec, c0.CreatedByBranch)
		}
	}
	if show("cells1") {
		fmt.Printf("\n1-Cells (%d):\n", len(sh.Cells1))
		for _, c1 := range sh.Cells1 {
			fmt.Printf("  %-7s [%-8s] %s -> %s (%s) branch=%s parents=%v\n",
				c1.ID, c1.Status, c1.SourceObj, c1.TargetObj, c1.Label, c1.BranchID, c1.ParentCells)
		}
	}
	if show("cells2") {
		fmt.Printf("\n2-Cells (%d):\n", len(sh.Cells2))
		for _, c2 := range sh.Cells2 {
			fmt.Printf("  %-7s [%-9s | %-22s | %-8s] %s x %s -> comp=%q | %s\n",
				c2.ID, c2.Shape, c2.Coherence, c2.Status, c2.LeftCellID, c2.RightCellID, c2.CompositeCellID, c2.WitnessStatement)
		}
	}
	if show("sheaves") {
		fmt.Printf("\nSheaf Covers (%d):\n", len(sh.SheafCovers))
		for _, sc := range sh.SheafCovers {
			fmt.Printf("  %-7s [%-22s] %s (overlap: %s) glued_cell=%q\n",
				sc.ID, sc.Status, sc.GlobalTitle, sc.OverlapSpec, sc.GluedCellID)
			for _, p := range sc.Patches {
				fmt.Printf("    patch %s [%-8s] branch=%s (%s)\n", p.ID, p.Status, p.BranchID, p.RegimeLabel)
			}
		}
	}
	if show("horns") {
		fmt.Printf("\nUnfilled Simplicial 2-Horns (%d):\n", len(sh.OpenHorns))
		for _, h := range sh.OpenHorns {
			fmt.Printf("  %s (%s) o %s (%s): %s -> %s -> %s\n", h.GID, h.GLabel, h.FID, h.FLabel, h.AObj, h.BObj, h.CObj)
		}
	}
	if show("squares") {
		fmt.Printf("\nUnfilled Cubical 2-Squares (%d):\n", len(sh.OpenSquares))
		for _, q := range sh.OpenSquares {
			fmt.Printf("  %s (%s) x %s (%s) from %s -> (%s, %s)\n", q.AlphaID, q.AlphaLabel, q.BetaID, q.BetaLabel, q.OriginObj, q.TargetA, q.TargetB)
		}
	}
	if show("globes") {
		fmt.Printf("\nUnfilled Globular Parallel Pairs (%d):\n", len(sh.OpenGlobes))
		for _, g := range sh.OpenGlobes {
			fmt.Printf("  %s (%s) <=> %s (%s): %s => %s\n", g.FID, g.FLabel, g.GID, g.GLabel, g.SourceObj, g.TargetObj)
		}
	}
}
