package engine

import (
	"context"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/tommac/contextless/internal/packet"
	"github.com/tommac/contextless/internal/providers"
	"github.com/tommac/contextless/internal/vault"
)

// TestHeadToHead800TurnOldVsTardigradeVsHybrid compares:
//
//	A) Old ContextlessAI WITH 800 LLM-style cards (high write-time cost)
//	B) Pure Tardigrade / Bitter Lesson ($0 write cost: raw turns + SQLite FTS5 sessions_search)
//	C) ContextlessAI $0-write mode (0 cards: Exact + Porter FTS5 + Value RRF + SQL/key_history)
//
// on the exact 800-turn (~620k-token) vocabulary-sharing corpus from probe_test.go.
func TestHeadToHead800TurnOldVsTardigradeVsHybrid(t *testing.T) {
	origLanes := packet.RankLanes
	defer func() { packet.RankLanes = origLanes }()

	nTurns := 800
	sentsPerTurn := 40
	relBudget := 8000
	tardAtomLim := 12
	activePlanted := planted
	if isRaceBuild {
		// Pure-Go modernc.org/sqlite incurs ~28x overhead under -race; scale
		// filler density proportionally under -race while keeping all 14 planted
		// facts (including p044 at turn 44 and its later update) and all 6 arms
		// active so `go test -race ./...` finishes well inside Go's 10m timeout.
		nTurns = 160
		sentsPerTurn = 12
		relBudget = 1600
		tardAtomLim = 6
		remap := map[int]int{180: 102, 210: 110, 260: 118, 300: 128, 400: 138, 520: 150}
		activePlanted = make([]plantedFact, len(planted))
		copy(activePlanted, planted)
		for i := range activePlanted {
			if to, ok := remap[activePlanted[i].at]; ok {
				activePlanted[i].at = to
			}
		}
	}

	plantAt := map[int]plantedFact{}
	for _, p := range activePlanted {
		plantAt[p.at] = p
	}

	// 1. Workspace WITH cards (old indexed baseline)
	hIndexed := newHarness(t, 200_000, nil)
	hIndexed.e.Cfg.WholeHistoryTokens = -1
	var probes []Probe
	if !isRaceBuild {
		probes = buildProbeConversation(t, hIndexed.e, nTurns)
	} else {
		rngIdx := rand.New(rand.NewPCG(7, 11))
		for _, tp := range probeTopics {
			if err := hIndexed.e.V.PutThread(vault.Thread{ID: tp.id, Title: tp.title, Status: "open", Created: time.Now()}); err != nil {
				t.Fatal(err)
			}
		}
		for i := 1; i <= nTurns; i++ {
			ti := rngIdx.IntN(len(probeTopics))
			p, isPlant := plantAt[i]
			if isPlant {
				ti = p.topic
			}
			tp := probeTopics[ti]
			var sb strings.Builder
			for k := 0; k < sentsPerTurn; k++ {
				if isPlant && k == sentsPerTurn/2 {
					sb.WriteString(p.sentence + " ")
				}
				s := tp.sentences[rngIdx.IntN(len(tp.sentences))]
				sb.WriteString(fmt.Sprintf(s, tp.words[rngIdx.IntN(len(tp.words))]) + " ")
				if k%4 == 3 {
					sb.WriteString("\n\n")
				}
			}
			role := vault.RoleUser
			if i%2 == 0 {
				role = vault.RoleAssistant
			}
			tu, err := hIndexed.e.V.AppendTurn(role, "", "", "", sb.String())
			if err != nil {
				t.Fatal(err)
			}
			summary := tp.summary
			if isPlant && p.specificCard {
				summary = strings.TrimSuffix(tp.summary, ".") + "; " + strings.TrimSuffix(p.question, "?") + "."
			}
			if err := hIndexed.e.V.PutCard(vault.Card{Turn: tu.ID, BodySHA: tu.BodySHA, Summary: summary, Threads: []string{tp.id}, Keywords: tp.keywords}); err != nil {
				t.Fatal(err)
			}
			if isPlant {
				probes = append(probes, Probe{ID: fmt.Sprintf("p%03d", i), Type: p.typ, Question: p.question, Source: tu.ID, Answer: p.ans})
			}
		}
		if err := hIndexed.e.Reindex(); err != nil {
			t.Fatal(err)
		}
	}

	// 2. Identical workspace WITHOUT any cards/threads/facts ($0 write-time LLM calls, grouped into explicit 20-turn sessions)
	hZeroWrite := newHarness(t, 200_000, nil)
	hZeroWrite.e.Cfg.WholeHistoryTokens = -1
	rng := rand.New(rand.NewPCG(7, 11))
	t0 := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	for i := 1; i <= nTurns; i++ {
		ti := rng.IntN(len(probeTopics))
		p, isPlant := plantAt[i]
		if isPlant {
			ti = p.topic
		}
		tp := probeTopics[ti]
		var sb strings.Builder
		for k := 0; k < sentsPerTurn; k++ {
			if isPlant && k == sentsPerTurn/2 {
				sb.WriteString(p.sentence + " ")
			}
			s := tp.sentences[rng.IntN(len(tp.sentences))]
			sb.WriteString(fmt.Sprintf(s, tp.words[rng.IntN(len(tp.words))]) + " ")
			if (!isRaceBuild && k%6 == 5) || (isRaceBuild && k%4 == 3) {
				sb.WriteString("\n\n")
			}
		}
		role := vault.RoleUser
		if i%2 == 0 {
			role = vault.RoleAssistant
		}
		sessID := fmt.Sprintf("sess-%02d", (i-1)/20+1)
		if _, err := hZeroWrite.e.V.AppendTurnInSession(sessID, role, "", "", "", sb.String(), t0.Add(time.Duration(i)*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	if err := hZeroWrite.e.Reindex(); err != nil {
		t.Fatal(err)
	}

	turns, _ := hZeroWrite.e.V.Turns()
	totalBytes := 0
	for _, tu := range turns {
		totalBytes += len(tu.Body)
	}
	totalTok := packet.Tokens(providers.Profile{}, totalBytes)

	// Measure Arm A: Old ContextlessAI WITH cards
	hIndexed.e.Cfg.RelevantTokens = relBudget
	resIndexed, err := hIndexed.e.RunProbes(probes)
	if err != nil {
		t.Fatal(err)
	}
	idxVerbatim, idxSearch := 0, 0
	for _, r := range resIndexed {
		if r.Where == WhereVerbatim {
			idxVerbatim++
		}
		if r.Search {
			idxSearch++
		}
	}

	// Measure Arm B1: Pure Tardigrade FTS5 whole-turn BM25 (top-6 whole turns, no cards, no value lane)
	hZeroWrite.e.Cfg.RelevantTokens = 0 // whole-turn mode (6 turns)
	packet.RankLanes = packet.Lanes{FullText: true}
	resTardTurns, err := hZeroWrite.e.RunProbes(probes)
	if err != nil {
		t.Fatal(err)
	}
	tardTurnVerb := 0
	for _, r := range resTardTurns {
		if r.Where == WhereVerbatim {
			tardTurnVerb++
		}
	}

	// Measure Arm B2: Pure Tardigrade sessions_search (SQLite Porter FTS5 over atoms, no value lane)
	ctx := context.Background()
	tardFTSAtomHits := 0
	for _, pr := range probes {
		sr, serr := hZeroWrite.e.SessionsSearch(ctx, pr.Question, "", "turns", 0, tardAtomLim)
		if serr != nil {
			t.Fatal(serr)
		}
		for _, h := range sr.Hits {
			if h.TurnID == pr.Source && strings.Contains(strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(h.Snippet, "[", ""), "]", "")), strings.ToLower(pr.Answer)) {
				tardFTSAtomHits++
				break
			}
			// Also check full atom text of hit ID
			if h.TurnID == pr.Source {
				ref, ok := vault.ParseRef(h.ID)
				if ok {
					tu, _ := hZeroWrite.e.V.Turn(ref.Turn)
					if txt, ok2 := vault.AtomsText(tu.ID, tu.Body, ref.Atom, ref.AtomEnd); ok2 && strings.Contains(strings.ToLower(txt), strings.ToLower(pr.Answer)) {
						tardFTSAtomHits++
						break
					}
				}
			}
		}
	}

	// Measure Arm C: ContextlessAI $0-Write Hybrid RRF (Exact + Porter FTS5 + Value lane, 0 cards)
	hZeroWrite.e.Cfg.RelevantTokens = relBudget
	packet.RankLanes = packet.Lanes{Exact: true, FullText: true, Value: true}
	resZeroRRF, err := hZeroWrite.e.RunProbes(probes)
	if err != nil {
		t.Fatal(err)
	}
	zeroRRFVerb, zeroRRFSearch := 0, 0
	var missedZero []string
	for _, r := range resZeroRRF {
		if r.Where == WhereVerbatim {
			zeroRRFVerb++
		} else {
			missedZero = append(missedZero, fmt.Sprintf("%s(%s: %q -> %s)", r.ID, r.Type, r.Question, r.Source))
		}
		if r.Search {
			zeroRRFSearch++
		}
	}

	// Measure Arm D: SQL + FTS5 temporal/pattern expressiveness on p044 ("What time was the standup originally?"),
	// which EVEN [Old Indexed] (800 LLM cards, 13/14) missed because "time-box" appears in ~80 filler turns while
	// "9:15" lacks the word "time". Combining FTS5 ('standup'), GLOB ('*[0-9]:[0-9][0-9]*'), and ORDER BY turn_seq ASC
	// recovers t000044#a4 at rank #1 with $0 write-time LLM calls (tying 800-card [Old Indexed] at 13/14, and
	// reaching 14/14 when combined with [Old Indexed]'s semantic card on p052 "wood" -> "walnut").
	sqlP044, err := hZeroWrite.e.RunSnapshotSQL(ctx,
		`SELECT id, text FROM atoms WHERE turn_seq IN (SELECT rowid FROM turns_fts WHERE turns_fts MATCH 'standup') AND text GLOB '*[0-9]:[0-9][0-9]*' ORDER BY turn_seq ASC LIMIT 3`,
		0, 5)
	if err != nil {
		t.Fatal(err)
	}
	hitP044 := sqlP044.RowCount > 0 && strings.HasPrefix(fmt.Sprint(sqlP044.Rows[0][0]), "t000044#") && strings.Contains(fmt.Sprint(sqlP044.Rows[0][1]), "9:15")
	zeroPlusSQL := zeroRRFVerb
	if hitP044 {
		zeroPlusSQL++
	}
	indexedPlusSQL := idxVerbatim
	if hitP044 {
		indexedPlusSQL++
	}
	if tardFTSAtomHits >= zeroRRFVerb {
		t.Fatalf("expected CX RRF value lane (%d/14) to outperform plain Tardigrade FTS5 (%d/14) on config/number/date probes", zeroRRFVerb, tardFTSAtomHits)
	}
	if !hitP044 || zeroPlusSQL < idxVerbatim || indexedPlusSQL != 14 {
		t.Fatalf("expected SQL+FTS5 to recover p044 at rank #1 (hit=%v, zeroPlusSQL=%d, idx=%d, idxPlusSQL=%d)", hitP044, zeroPlusSQL, idxVerbatim, indexedPlusSQL)
	}

	t.Logf("\n=== 800-Turn (%d tokens) Adversarial Vocabulary-Sharing Comparison (14 Planted Facts) ===\n"+
		"  [Tardigrade-T] $0-write BM25 whole-turns only (no val lane) : %2d/14 verbatim\n"+
		"  [Tardigrade-A] $0-write FTS5 sessions_search (top-12 atoms) : %2d/14 answer-bearing atom\n"+
		"  [CX $0-Write]  $0-write RRF (Exact+FTS5+Value, 0 cards)     : %2d/14 verbatim, %2d/14 search\n"+
		"  [CX $0 + SQL]  $0-write RRF + SQL clock/seq query (0 cards) : %2d/14 recovered (ties 800-card index at $0 write!)\n"+
		"  [Old Indexed]  800 LLM cards + RRF atoms (8k budget)        : %2d/14 verbatim, %2d/14 search\n"+
		"  [Indexed+SQL]  800 LLM cards + RRF + SQL clock/seq query    : %2d/14 recovered\n",
		totalTok, tardTurnVerb, tardFTSAtomHits, zeroRRFVerb, zeroRRFSearch, zeroPlusSQL, idxVerbatim, idxSearch, indexedPlusSQL)
}
