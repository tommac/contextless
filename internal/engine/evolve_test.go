package engine

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tommac/contextless/internal/vault"
)

func TestSelfImprovingEvolveLoopStopsAfterFiveMissesAndGeneralizes(t *testing.T) {
	h := newHarness(t, 200_000, nil)
	h.e.Cfg.IndexPolicy = "manual"
	h.e.Cfg.RecentTurns = 2
	h.e.Cfg.WholeHistoryTokens = -1

	t0 := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	minOff := 0
	mustTurn := func(sess, role, body string) vault.Turn {
		t.Helper()
		minOff += 10
		tr, err := h.e.V.AppendTurnInSession(sess, role, role, "", "", body, t0.Add(time.Duration(minOff)*time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		return tr
	}

	var probes []EvolveProbe
	var events []vault.Event
	pad := func(tag string, idx int) string {
		return fmt.Sprintf("Operational verification block (%s-%d): NVMe queue depths, raft heartbeats, and shard scrub watermarks held nominal across regional soak racks.", tag, idx)
	}

	names := []string{"alpha", "bravo", "charlie", "delta", "echo", "foxtrot"}
	// 6 instances per family -> 2 Train, 2 Val, 2 Locked Blind Held-Out (24 probes total).
	for i, tag := range names {
		sessA := fmt.Sprintf("sess-a-%s", tag)
		sessB := fmt.Sprintf("sess-b-%s", tag)

		// 1. Tool-only event fact
		svc := fmt.Sprintf("%s-ingestor", tag)
		errCode := fmt.Sprintf("ERR_BIND_%d", 8110+i*7)
		mustTurn(sessA, vault.RoleUser, fmt.Sprintf("Inspect `%s` socket startup failure across the regional cluster listener.\n\n%s", svc, pad("evu", 10+i)))
		trEv := mustTurn(sessA, vault.RoleAssistant, fmt.Sprintf("Resolved `%s` listener issue cleanly and verified service health.\n\n%s", svc, pad("eva", 20+i)))
		exitOne := 1
		events = append(events, vault.Event{
			SessionID: sessA, TurnSeq: trEv.Seq, TurnID: trEv.ID,
			Kind: vault.EventError, ToolName: "Bash", ExitCode: &exitOne,
			Timestamp: "2026-11-01T10:00:00Z",
			Content:   fmt.Sprintf("%s fatal bind diagnostic: %s", svc, errCode),
		})
		probes = append(probes, EvolveProbe{
			ID:          fmt.Sprintf("ev-%s", tag),
			Category:    "tool_event",
			Question:    fmt.Sprintf("What exact bind diagnostic error code did `%s` emit?", svc),
			RequiredAll: []string{errCode},
		})

		// 2. Zero-overlap key=value supersession + negated lure
		mod := fmt.Sprintf("Cobalt%s", strings.ToUpper(tag[:1])+tag[1:])
		key := fmt.Sprintf("cob_%s_lease_ms", tag)
		oldV := fmt.Sprintf("%d", 110+i*5)
		lureV := fmt.Sprintf("%d", 9510+i*7)
		newV := fmt.Sprintf("%d", 460+i*11)
		mustTurn(sessA, vault.RoleAssistant, fmt.Sprintf("### %s Coordinator Spec\nFor %s coordination pipeline stability, we set `%s=%s`. Never configure `%s=%s` because it causes lock convoys across replicas.\n\n%s", mod, mod, key, oldV, key, lureV, pad("supa", 30+i)))
		mustTurn(sessB, vault.RoleUser, fmt.Sprintf("Thursday maintenance bulletin #%d: following soak telemetry, set `%s=%s` across production nodes immediately.\n\n%s", 710+i, key, newV, pad("supb", 40+i)))
		probes = append(probes, EvolveProbe{
			ID:             fmt.Sprintf("sup-%s", tag),
			Category:       "supersede",
			Question:       fmt.Sprintf("For %s coordination pipeline stability, what lease value is currently active?", mod),
			RequiredAll:    []string{newV},
			ForbiddenStale: []string{lureV},
		})

		// 3. Split Q&A reply adjacency (reply turn omits subject and question words)
		sub := fmt.Sprintf("Vortex-%s", tag)
		mech := fmt.Sprintf("LZ4_STREAM_%d", 310+i)
		mustTurn(sessA, vault.RoleUser, fmt.Sprintf("Quick check before freeze: which wire framing format should `%s` standardize on?", sub))
		mustTurn(sessA, vault.RoleAssistant, fmt.Sprintf("Lock in `%s` across all regional partitions after latency soak.\n\n%s", mech, pad("qa", 50+i)))
		probes = append(probes, EvolveProbe{
			ID:          fmt.Sprintf("qa-%s", tag),
			Category:    "split_qa",
			Question:    fmt.Sprintf("Which wire framing format did we standardize on for `%s`?", sub),
			RequiredAll: []string{mech},
		})

		// 4. 2-hop rare-identifier PPR bridge
		feat := fmt.Sprintf("Helix-%s", tag)
		ticket := fmt.Sprintf("TKT_BRIDGE_%d", 5210+i)
		ceil := fmt.Sprintf("CAP_%d_QPS", 910+i)
		mustTurn(sessA, vault.RoleUser, fmt.Sprintf("Assign `%s` capacity target to engineering ticket `%s` for rollout review.\n\n%s", feat, ticket, pad("bra", 60+i)))
		mustTurn(sessB, vault.RoleAssistant, fmt.Sprintf("Resolved `%s` during Friday soak: locked `%s` before Monday cutover.\n\n%s", ticket, ceil, pad("brb", 70+i)))
		probes = append(probes, EvolveProbe{
			ID:          fmt.Sprintf("br-%s", tag),
			Category:    "rare_bridge",
			Question:    fmt.Sprintf("What capacity target did we finalize for `%s`?", feat),
			RequiredAll: []string{ceil},
		})
	}

	// Trailing routine turns so recent_turns=2 holds none of the gold answers.
	mustTurn("sess-tail", vault.RoleUser, "Prepare release notes.")
	mustTurn("sess-tail", vault.RoleAssistant, "Release notes drafted.")
	mustTurn("sess-tail", vault.RoleUser, "Tag release candidate.")
	mustTurn("sess-tail", vault.RoleAssistant, "Tagged v1.0.0-rc1.")

	if _, err := h.e.V.AppendEvents(events); err != nil {
		t.Fatal(err)
	}
	if err := h.e.Reindex(); err != nil {
		t.Fatal(err)
	}

	rep, err := h.e.Evolve(probes, EvolveOptions{
		Patience:       5,
		MaxSteps:       30,
		RelevantTokens: 1200,
		Seed:           42,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Must stop automatically on 5 consecutive non-improving runs.
	if !strings.Contains(rep.StoppedReason, "5 consecutive runs with no improvement") {
		t.Fatalf("expected 5-miss convergence stop, got %q (steps=%d)", rep.StoppedReason, rep.StepsRun)
	}
	lastStep := rep.Steps[len(rep.Steps)-1]
	if lastStep.ConsecutiveMiss != 5 || lastStep.Kept {
		t.Fatalf("expected final step to have ConsecutiveMiss=5 and Kept=false, got %+v", lastStep)
	}

	// 2. Verify monotonic incumbent invariants: kept steps never regress ValHits and reset miss=0;
	//    reverted steps increment miss and are discarded from WinningGenome.
	incumbent := rep.Steps[0]
	miss := 0
	revertedSeen := 0
	for _, st := range rep.Steps[1:] {
		if st.Kept {
			if st.ValHits < incumbent.ValHits {
				t.Fatalf("iter %d regressed validation (%d < %d) yet was kept", st.Iter, st.ValHits, incumbent.ValHits)
			}
			if st.ConsecutiveMiss != 0 {
				t.Fatalf("iter %d kept but ConsecutiveMiss=%d", st.Iter, st.ConsecutiveMiss)
			}
			incumbent = st
			miss = 0
		} else {
			miss++
			revertedSeen++
			if st.ConsecutiveMiss != miss {
				t.Fatalf("iter %d ConsecutiveMiss=%d, want %d", st.Iter, st.ConsecutiveMiss, miss)
			}
		}
	}
	if revertedSeen < 5 {
		t.Fatalf("expected at least 5 discarded mutations, got %d", revertedSeen)
	}
	if incumbent.Genome.ToYAML() != rep.WinningGenome.ToYAML() {
		t.Fatalf("WinningGenome did not match last kept step genome:\ngot:\n%s\nwant:\n%s", rep.WinningGenome.ToYAML(), incumbent.Genome.ToYAML())
	}

	// 3. Strict token cap compliance and blind held-out generalization.
	if rep.HeldOutWinner.MeanTokens > 1200 {
		t.Fatalf("HeldOutWinner MeanTokens %d exceeded budget 1200", rep.HeldOutWinner.MeanTokens)
	}
	if rep.HeldOutWinner.CleanHits <= rep.HeldOutBaseline.CleanHits {
		t.Fatalf("expected blind held-out improvement over baseline: winner=%d/%d vs baseline=%d/%d",
			rep.HeldOutWinner.CleanHits, rep.HeldOutWinner.Total, rep.HeldOutBaseline.CleanHits, rep.HeldOutBaseline.Total)
	}
	if rep.HeldOutWinner.CleanHits <= rep.HeldOutTardigrade.CleanHits {
		t.Fatalf("expected blind held-out improvement over Tardigrade FTS5: winner=%d/%d vs tardigrade=%d/%d",
			rep.HeldOutWinner.CleanHits, rep.HeldOutWinner.Total, rep.HeldOutTardigrade.CleanHits, rep.HeldOutTardigrade.Total)
	}
	if rep.HeldOutWinner.CleanHits < 7 {
		t.Fatalf("expected >= 7/8 clean hits on blind held-out split, got %d/%d (byCat=%+v, base=%+v, tard=%+v, genome=%s)",
			rep.HeldOutWinner.CleanHits, rep.HeldOutWinner.Total,
			rep.HeldOutWinner.ByCategory, rep.HeldOutBaseline.ByCategory, rep.HeldOutTardigrade.ByCategory,
			rep.WinningGenome.ToYAML())
	}
}
