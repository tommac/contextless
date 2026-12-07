package engine

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/tommac/contextless/internal/packet"
	"github.com/tommac/contextless/internal/providers"
	"github.com/tommac/contextless/internal/vault"
	"gopkg.in/yaml.v3"
)

// Autonomous Self-Improving Compiler Loop (`cx evolve`).
//
// Implements a disciplined hill-climbing optimizer inspired by Karpathy's
// autoresearch loop and ContextlessAI's strict 3-way split discipline:
//   1. Splits probes deterministically into Train (1/3), Validation (1/3), and
//      Locked Blind Held-Out (1/3). Selection NEVER touches Held-Out.
//   2. Starts at the workspace's current configuration (Iteration 0 baseline).
//   3. Proposes one targeted mutation around the current incumbent per step
//      (structural mechanisms + RRF/lane/budget hyperparameters).
//   4. Keeps mutations that strictly improve Train+Val clean recovery without
//      regressing Validation (resetting the consecutive-miss counter to 0);
//      immediately discards worse or flat mutations.
//   5. Stops automatically as soon as Patience (default 5) consecutive runs
//      produce no improvement, then evaluates Baseline, Tardigrade FTS5, and
//      the Evolved Winner once on the Locked Blind Held-Out split.

// EvolveProbe generalizes Probe to support multi-fact synthesis, tool-event
// targets, and stale/negated poison checks while remaining JSON-compatible
// with standard single-answer Probe files.
type EvolveProbe struct {
	ID             string   `json:"id"`
	Category       string   `json:"category,omitempty"`
	Type           string   `json:"type,omitempty"`
	Question       string   `json:"question"`
	Source         string   `json:"source,omitempty"`
	Sources        []string `json:"sources,omitempty"`
	Answer         string   `json:"answer,omitempty"`
	RequiredAll    []string `json:"required_all,omitempty"`
	AcceptedAny    []string `json:"accepted_any,omitempty"`
	ForbiddenStale []string `json:"forbidden_stale,omitempty"`
}

func (p EvolveProbe) categoryName() string {
	if p.Category != "" {
		return p.Category
	}
	if p.Type != "" {
		return p.Type
	}
	return "general"
}

// LoadEvolveProbes reads JSONL or JSON array probe files.
func LoadEvolveProbes(path string) ([]EvolveProbe, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return nil, fmt.Errorf("empty probe file %s", path)
	}
	if strings.HasPrefix(trimmed, "[") {
		var out []EvolveProbe
		if err := json.Unmarshal([]byte(trimmed), &out); err != nil {
			return nil, err
		}
		return out, nil
	}
	var out []EvolveProbe
	sc := bufio.NewScanner(strings.NewReader(trimmed))
	sc.Buffer(make([]byte, 64<<10), 8<<20)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		ln := strings.TrimSpace(sc.Text())
		if ln == "" || strings.HasPrefix(ln, "#") {
			continue
		}
		var p EvolveProbe
		if err := json.Unmarshal([]byte(ln), &p); err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, lineNo, err)
		}
		out = append(out, p)
	}
	return out, sc.Err()
}

// CompilerGenome captures the evolvable deterministic compiler parameters.
type CompilerGenome struct {
	AdaptivePack       bool    `json:"adaptive_pack" yaml:"adaptive_pack"`
	SessionRoute       bool    `json:"session_route" yaml:"session_route"`
	AutoReplyWindow    bool    `json:"auto_reply_window" yaml:"auto_reply_window"`
	RRFK               int     `json:"rrf_k" yaml:"rrf_k"`
	AtomValueTop       int     `json:"atom_value_top" yaml:"atom_value_top"`
	RareBridgeTop      int     `json:"rare_bridge_top" yaml:"rare_bridge_top"`
	KeySupersedeTokens int     `json:"key_supersede_tokens" yaml:"key_supersede_tokens"`
	EventRecallTokens  int     `json:"event_recall_tokens" yaml:"event_recall_tokens"`
	EventTopK          int     `json:"event_top_k" yaml:"event_top_k"`
	WeightExact        float64 `json:"weight_exact" yaml:"-"`
	WeightFullText     float64 `json:"weight_full_text" yaml:"-"`
	WeightValue        float64 `json:"weight_value" yaml:"-"`
	WeightWorkingSet   float64 `json:"weight_working_set" yaml:"-"`
	WeightEpisode      float64 `json:"weight_episode" yaml:"-"`
	WeightRareBridge   float64 `json:"weight_rare_bridge" yaml:"-"`
}

// ToConfigMap formats a clean config.yaml snippet for the winning genome.
func (g CompilerGenome) ToYAML() string {
	m := map[string]any{
		"adaptive_pack":        g.AdaptivePack,
		"session_route":        g.SessionRoute,
		"auto_reply_window":    g.AutoReplyWindow,
		"rrf_k":                g.RRFK,
		"atom_value_top":       g.AtomValueTop,
		"rare_bridge_top":      g.RareBridgeTop,
		"key_supersede_tokens": g.KeySupersedeTokens,
		"event_recall_tokens":  g.EventRecallTokens,
		"event_top_k":          g.EventTopK,
		"lane_weights": map[string]float64{
			"exact":       g.WeightExact,
			"full_text":   g.WeightFullText,
			"value":       g.WeightValue,
			"working_set": g.WeightWorkingSet,
			"episode":     g.WeightEpisode,
			"rare_bridge": g.WeightRareBridge,
		},
	}
	b, _ := yaml.Marshal(m)
	return string(b)
}

func genomeFromEngine(e *Engine) CompilerGenome {
	copt := e.compileOptions()
	return CompilerGenome{
		AdaptivePack:       copt.AdaptivePack,
		SessionRoute:       copt.SessionRoute,
		AutoReplyWindow:    copt.AutoReplyWindow,
		RRFK:               copt.RRFK,
		AtomValueTop:       copt.AtomValueTop,
		RareBridgeTop:      copt.RareBridgeTop,
		KeySupersedeTokens: copt.KeySupersedeTokens,
		EventRecallTokens:  copt.EventRecallTokens,
		EventTopK:          copt.EventTopK,
		WeightExact:        copt.Weights.Exact,
		WeightFullText:     copt.Weights.FullText,
		WeightValue:        copt.Weights.Value,
		WeightWorkingSet:   copt.Weights.WorkingSet,
		WeightEpisode:      copt.Weights.Episode,
		WeightRareBridge:   copt.Weights.RareBridge,
	}
}

func applyGenomeToEngine(e *Engine, g CompilerGenome) {
	e.Cfg.AdaptivePack = g.AdaptivePack
	e.Cfg.SessionRoute = g.SessionRoute
	e.Cfg.AutoReplyWindow = g.AutoReplyWindow
	e.Cfg.RRFK = g.RRFK
	e.Cfg.AtomValueTop = g.AtomValueTop
	if g.AtomValueTop == 0 {
		e.Cfg.AtomValueTop = -1
	}
	e.Cfg.RareBridgeTop = g.RareBridgeTop
	e.Cfg.KeySupersedeTokens = g.KeySupersedeTokens
	e.Cfg.EventRecallTokens = g.EventRecallTokens
	e.Cfg.EventTopK = g.EventTopK
	e.Cfg.LaneWeights = map[string]float64{
		"exact":       g.WeightExact,
		"full_text":   g.WeightFullText,
		"value":       g.WeightValue,
		"working_set": g.WeightWorkingSet,
		"episode":     g.WeightEpisode,
		"rare_bridge": g.WeightRareBridge,
	}
}

// SplitScore summarizes performance over one probe split.
type SplitScore struct {
	CleanHits      int            `json:"clean_hits"`
	RawHits        int            `json:"raw_hits"`
	SubFactsHit    int            `json:"sub_facts_hit"`
	SubFactsTotal  int            `json:"sub_facts_total"`
	Total          int            `json:"total"`
	MeanTokens     int            `json:"mean_tokens"`
	WallMs         int64          `json:"wall_ms"`
	ByCategory     map[string]int `json:"by_category,omitempty"`
	CategoryTotals map[string]int `json:"category_totals,omitempty"`
}

// EvolveStep logs one iteration of the self-improvement loop.
type EvolveStep struct {
	Iter            int            `json:"iter"`
	Label           string         `json:"label"`
	Kept            bool           `json:"kept"`
	ConsecutiveMiss int            `json:"consecutive_miss"`
	TrainHits       int            `json:"train_hits"`
	TrainTotal      int            `json:"train_total"`
	ValHits         int            `json:"val_hits"`
	ValTotal        int            `json:"val_total"`
	DevHits         int            `json:"dev_hits"`
	DevTotal        int            `json:"dev_total"`
	SubFactsHit     int            `json:"sub_facts_hit"`
	MeanTokens      int            `json:"mean_tokens"`
	WallMs          int64          `json:"wall_ms"`
	Genome          CompilerGenome `json:"genome"`
}

// EvolveOptions configures the autonomous hill-climbing loop.
// When TrainProbes/ValProbes/HeldOutProbes are provided, Evolve uses those
// explicit splits (enforcing cross-split ID and question disjointness) instead
// of auto-splitting the single probes slice.
type EvolveOptions struct {
	Patience       int
	MaxSteps       int
	RelevantTokens int
	Seed           uint64
	TrainProbes    []EvolveProbe
	ValProbes      []EvolveProbe
	HeldOutProbes  []EvolveProbe
	OnStep         func(EvolveStep)
}

// EvolveReport contains the full optimization trace and single-shot blind
// held-out comparison against baseline and pure Tardigrade FTS5.
type EvolveReport struct {
	Patience          int            `json:"patience"`
	StepsRun          int            `json:"steps_run"`
	ImprovementsKept  int            `json:"improvements_kept"`
	StoppedReason     string         `json:"stopped_reason"`
	RelevantTokens    int            `json:"relevant_tokens"`
	TrainCount        int            `json:"train_count"`
	ValCount          int            `json:"val_count"`
	HeldOutCount      int            `json:"held_out_count"`
	BaselineGenome    CompilerGenome `json:"baseline_genome"`
	WinningGenome     CompilerGenome `json:"winning_genome"`
	DevBaseline       SplitScore     `json:"dev_baseline"`
	DevWinner         SplitScore     `json:"dev_winner"`
	HeldOutTardigrade SplitScore     `json:"held_out_tardigrade_fts5"`
	HeldOutBaseline   SplitScore     `json:"held_out_baseline"`
	HeldOutWinner     SplitScore     `json:"held_out_winner"`
	Steps             []EvolveStep   `json:"steps"`
}

func scoreTextAgainstProbe(evidenceText string, p EvolveProbe) (rawHit bool, cleanHit bool, subHit int, subTot int) {
	low := strings.ToLower(strings.Join(strings.Fields(evidenceText), " "))
	var reqAll []string
	if len(p.RequiredAll) > 0 {
		reqAll = p.RequiredAll
	} else if p.Answer != "" && len(p.AcceptedAny) == 0 {
		reqAll = []string{p.Answer}
	}

	if len(reqAll) > 0 {
		subTot = len(reqAll)
		allOK := true
		for _, req := range reqAll {
			rLow := strings.ToLower(strings.Join(strings.Fields(req), " "))
			if rLow != "" && strings.Contains(low, rLow) {
				subHit++
			} else {
				allOK = false
			}
		}
		rawHit = allOK
	} else if len(p.AcceptedAny) > 0 {
		subTot = 1
		for _, acc := range p.AcceptedAny {
			aLow := strings.ToLower(strings.Join(strings.Fields(acc), " "))
			if aLow != "" && strings.Contains(low, aLow) {
				rawHit = true
				subHit = 1
				break
			}
		}
	}
	if !rawHit {
		return false, false, subHit, subTot
	}

	cleanHit = true
	hasPacketSupersedeAnnotation := strings.Contains(low, "active update ") ||
		strings.Contains(low, "active setting ") ||
		strings.Contains(low, "supersedes ") ||
		strings.Contains(low, "replaces ")
	localNegCues := []string{
		"do not", "don't", "dont", "never", "avoid", "without", "instead of",
		"forbid", "prohibit", "disallow", "reject", "must not", "should not",
		"cannot", "can't", "formerly", "previous",
	}
	for _, stale := range p.ForbiddenStale {
		sLow := strings.ToLower(strings.TrimSpace(stale))
		if sLow == "" {
			continue
		}
		pat := regexp.MustCompile(`(?:^|[^\p{L}\p{N}_])` + regexp.QuoteMeta(sLow) + `(?:$|[^\p{L}\p{N}_])`)
		matches := pat.FindAllStringIndex(low, -1)
		if len(matches) == 0 {
			continue
		}
		if hasPacketSupersedeAnnotation {
			continue
		}
		// Require EVERY occurrence of the forbidden/negated value to sit inside a
		// locally negated clause window so an unrelated "never" in another turn
		// cannot excuse an affirmative stale value.
		for _, m := range matches {
			wStart := max(0, m[0]-96)
			wEnd := min(len(low), m[1]+64)
			win := low[wStart:wEnd]
			locallyNegated := false
			for _, cue := range localNegCues {
				if strings.Contains(win, cue) {
					locallyNegated = true
					break
				}
			}
			if !locallyNegated {
				cleanHit = false
				break
			}
		}
		if !cleanHit {
			break
		}
	}
	return rawHit, cleanHit, subHit, subTot
}

// extractSelectedEvidence concatenates ONLY the verbatim evidence records in a
// sized packet (excluding catalog lines, omitted lists, rules, and focus prompt)
// so scoring never falsely credits a catalog preview or the question's own words.
func extractSelectedEvidence(sized packet.Sized) (string, int) {
	var b strings.Builder
	rankedToks := 0
	for _, it := range sized.Items {
		switch it.Key {
		case packet.KeyCatalog, packet.KeyThreadIdx, packet.KeyFocus, packet.KeySession:
			continue
		}
		b.WriteString(it.Header)
		b.WriteByte('\n')
		b.WriteString(it.Text)
		b.WriteString("\n\n")
		if it.Key == packet.KeyRelevant {
			rankedToks += it.Tokens
		}
	}
	return b.String(), rankedToks
}

func (e *Engine) evaluateGenomeOnSplit(g CompilerGenome, split []EvolveProbe) (SplitScore, error) {
	start := time.Now()
	savedCfg := e.Cfg
	applyGenomeToEngine(e, g)
	defer func() { e.Cfg = savedCfg }()

	out := SplitScore{
		Total:          len(split),
		ByCategory:     map[string]int{},
		CategoryTotals: map[string]int{},
	}
	if len(split) == 0 {
		return out, nil
	}
	sumToks := 0
	for _, p := range split {
		cat := p.categoryName()
		out.CategoryTotals[cat]++
		sized, err := e.DryPacket(p.Question)
		if err != nil {
			return out, err
		}
		evText, rToks := extractSelectedEvidence(sized)
		sumToks += rToks
		rawOK, cleanOK, subH, subT := scoreTextAgainstProbe(evText, p)
		out.SubFactsHit += subH
		out.SubFactsTotal += subT
		if rawOK {
			out.RawHits++
		}
		if cleanOK {
			out.CleanHits++
			out.ByCategory[cat]++
		}
	}
	out.MeanTokens = sumToks / len(split)
	out.WallMs = time.Since(start).Milliseconds()
	return out, nil
}

// evaluateTardigradeFTS5OnSplit benchmarks pure Tardigrade-style 1-pass SQLite
// Porter FTS5 (`sessions_search` over atoms_fts + events_fts) capped to the
// exact same token budget (e.Cfg.RelevantTokens) for apples-to-apples comparison.
func (e *Engine) evaluateTardigradeFTS5OnSplit(split []EvolveProbe) (SplitScore, error) {
	start := time.Now()
	ctx := context.Background()
	budget := e.Cfg.RelevantTokens
	if budget <= 0 {
		budget = 1800
	}
	out := SplitScore{
		Total:          len(split),
		ByCategory:     map[string]int{},
		CategoryTotals: map[string]int{},
	}
	if len(split) == 0 {
		return out, nil
	}
	sumToks := 0
	for _, p := range split {
		cat := p.categoryName()
		out.CategoryTotals[cat]++
		sr, err := e.SessionsSearch(ctx, p.Question, "", "all", 0, 24)
		if err != nil {
			return out, err
		}
		var b strings.Builder
		usedToks := 0
		seenID := map[string]bool{}
		for _, h := range sr.Hits {
			if seenID[h.ID] {
				continue
			}
			seenID[h.ID] = true
			txt := h.Snippet
			if h.Source == "turn_atom" {
				if ref, ok := vault.ParseRef(h.ID); ok {
					if tu, terr := e.V.Turn(ref.Turn); terr == nil {
						if atxt, ok2 := vault.AtomsText(tu.ID, tu.Body, ref.Atom, ref.AtomEnd); ok2 {
							txt = atxt
						}
					}
				}
			}
			tCost := packet.Tokens(providers.Profile{}, len(txt)+32)
			if usedToks+tCost > budget && usedToks > 0 {
				break
			}
			usedToks += tCost
			b.WriteString(txt)
			b.WriteString("\n\n")
		}
		sumToks += usedToks
		rawOK, cleanOK, subH, subT := scoreTextAgainstProbe(b.String(), p)
		out.SubFactsHit += subH
		out.SubFactsTotal += subT
		if rawOK {
			out.RawHits++
		}
		if cleanOK {
			out.CleanHits++
			out.ByCategory[cat]++
		}
	}
	out.MeanTokens = sumToks / len(split)
	out.WallMs = time.Since(start).Milliseconds()
	return out, nil
}

// proposeNextMutation generates stepIdx's candidate tweak around the current
// incumbent genome cur. Early steps test orthogonal structural capabilities
// (event recall, key supersession reopening, reply adjacency, session routing,
// adaptive sub-atom packing, rare-key PPR bridges) so each winning mechanism
// compounds into cur; subsequent steps explore fine-grained budget & RRF weight
// neighborhoods around cur.
func proposeNextMutation(cur CompilerGenome, stepIdx int, rng *rand.Rand) (CompilerGenome, string) {
	c := cur
	switch stepIdx {
	case 1:
		c.EventRecallTokens = 320
		c.EventTopK = 3
		return c, "enable L2 raw tool-event FTS lane (event_recall_tokens=320, top_k=3)"
	case 2:
		c.KeySupersedeTokens = 360
		return c, "enable zero-overlap key_history supersession reopen (key_supersede_tokens=360)"
	case 3:
		c.AutoReplyWindow = !c.AutoReplyWindow
		return c, fmt.Sprintf("toggle Q&A reply adjacency window (auto_reply_window=%v)", c.AutoReplyWindow)
	case 4:
		c.SessionRoute = !c.SessionRoute
		return c, fmt.Sprintf("toggle explicit two-stage session routing (session_route=%v)", c.SessionRoute)
	case 5:
		c.AdaptivePack = !c.AdaptivePack
		return c, fmt.Sprintf("toggle query-anchored adaptive sub-atom packing (adaptive_pack=%v)", c.AdaptivePack)
	case 6:
		c.RareBridgeTop = 4
		c.WeightRareBridge = 0.85
		return c, "enable 2-hop rare-identifier PPR bridge (rare_bridge_top=4, w=0.85)"
	case 7:
		c.AtomValueTop = 4
		c.WeightValue = 1.35
		return c, "widen value-proximity fusion (atom_value_top=4, weight_value=1.35)"
	case 8:
		c.RRFK = 30
		return c, "sharpen RRF rank decay denominator (rrf_k=30)"
	case 9:
		c.AtomValueTop = 1
		c.WeightValue = 0.5
		return c, "restrict value lane aggressively (atom_value_top=1, weight_value=0.50)"
	case 10:
		c.RRFK = 100
		return c, "flatten RRF rank decay denominator (rrf_k=100)"
	case 11:
		c.WeightFullText = 1.4
		c.WeightEpisode = 0.95
		return c, "boost stemmed FTS5 + episode fusion weights (fts=1.40, ep=0.95)"
	case 12:
		if c.EventRecallTokens > 0 {
			c.EventRecallTokens = 220
			c.EventTopK = 2
			return c, "tighten L2 event allowance for token efficiency (event_recall_tokens=220, top_k=2)"
		}
		c.EventRecallTokens = 450
		c.EventTopK = 4
		return c, "expand L2 event allowance (event_recall_tokens=450, top_k=4)"
	default:
		// Stochastic neighborhood perturbation around current incumbent.
		choice := rng.IntN(7)
		switch choice {
		case 0:
			vals := []int{20, 35, 45, 60, 80}
			c.RRFK = vals[rng.IntN(len(vals))]
			return c, fmt.Sprintf("perturb rrf_k=%d", c.RRFK)
		case 1:
			vals := []int{2, 3, 5, 6}
			c.AtomValueTop = vals[rng.IntN(len(vals))]
			return c, fmt.Sprintf("perturb atom_value_top=%d", c.AtomValueTop)
		case 2:
			ws := []float64{0.8, 1.15, 1.5, 1.8}
			c.WeightValue = ws[rng.IntN(len(ws))]
			return c, fmt.Sprintf("perturb weight_value=%.2f", c.WeightValue)
		case 3:
			ws := []float64{0.85, 1.2, 1.5, 1.75}
			c.WeightFullText = ws[rng.IntN(len(ws))]
			return c, fmt.Sprintf("perturb weight_full_text=%.2f", c.WeightFullText)
		case 4:
			vals := []int{0, 2, 4, 6}
			c.RareBridgeTop = vals[rng.IntN(len(vals))]
			return c, fmt.Sprintf("perturb rare_bridge_top=%d", c.RareBridgeTop)
		case 5:
			vals := []int{200, 300, 450}
			c.KeySupersedeTokens = vals[rng.IntN(len(vals))]
			return c, fmt.Sprintf("perturb key_supersede_tokens=%d", c.KeySupersedeTokens)
		default:
			c.AdaptivePack = !c.AdaptivePack
			return c, fmt.Sprintf("flip adaptive_pack=%v", c.AdaptivePack)
		}
	}
}

func validateThreeWaySplits(train, val, heldOut []EvolveProbe) error {
	if len(train) == 0 || len(val) == 0 || len(heldOut) == 0 {
		return fmt.Errorf("evolve: all 3 splits must be non-empty (got train=%d, val=%d, held_out=%d)", len(train), len(val), len(heldOut))
	}
	seenID := map[string]string{}
	seenQuestionSplit := map[string]string{}
	checkSplit := func(name string, list []EvolveProbe) error {
		for _, p := range list {
			qNorm := strings.ToLower(strings.Join(strings.Fields(p.Question), " "))
			if qNorm == "" {
				return fmt.Errorf("evolve: probe %q in %s split has an empty question", p.ID, name)
			}
			if id := strings.TrimSpace(p.ID); id != "" {
				if prevSplit, dup := seenID[id]; dup {
					return fmt.Errorf("evolve: duplicate probe id %q (%s and %s) violates 3-way split disjointness", id, prevSplit, name)
				}
				seenID[id] = name
			}
			if prevSplit, dup := seenQuestionSplit[qNorm]; dup && prevSplit != name {
				return fmt.Errorf("evolve: duplicate question %q across %s and %s splits violates 3-way split disjointness", p.Question, prevSplit, name)
			}
			seenQuestionSplit[qNorm] = name
		}
		return nil
	}
	if err := checkSplit("train", train); err != nil {
		return err
	}
	if err := checkSplit("val", val); err != nil {
		return err
	}
	return checkSplit("held_out", heldOut)
}

// Evolve runs the self-improving compiler loop until opt.Patience consecutive
// mutations fail to improve Train performance without regressing Validation
// (or opt.MaxSteps is reached).
func (e *Engine) Evolve(probes []EvolveProbe, opt EvolveOptions) (EvolveReport, error) {
	explicitSplits := len(opt.TrainProbes) > 0 || len(opt.ValProbes) > 0 || len(opt.HeldOutProbes) > 0
	if !explicitSplits && len(probes) < 3 {
		return EvolveReport{}, fmt.Errorf("evolve requires at least 3 probes for train/val/held-out split (got %d)", len(probes))
	}
	if opt.Patience <= 0 {
		opt.Patience = 5
	}
	if opt.MaxSteps <= 0 {
		opt.MaxSteps = 40
	}
	_ = e.EnsureViewsIndexed()
	_ = e.EnsureEventsIndexed()

	origBudget := e.Cfg.RelevantTokens
	origWhole := e.Cfg.WholeHistoryTokens
	origRecent := e.Cfg.RecentTurns
	if opt.RelevantTokens > 0 {
		e.Cfg.RelevantTokens = opt.RelevantTokens
	}
	e.Cfg.WholeHistoryTokens = -1
	defer func() {
		e.Cfg.RelevantTokens = origBudget
		e.Cfg.WholeHistoryTokens = origWhole
		e.Cfg.RecentTurns = origRecent
	}()

	var train, val, dev, heldOut []EvolveProbe
	if explicitSplits {
		train = append([]EvolveProbe(nil), opt.TrainProbes...)
		if len(train) == 0 && len(probes) > 0 {
			train = append([]EvolveProbe(nil), probes...)
		}
		val = append([]EvolveProbe(nil), opt.ValProbes...)
		heldOut = append([]EvolveProbe(nil), opt.HeldOutProbes...)
		dev = append(append([]EvolveProbe(nil), train...), val...)
	} else {
		// Stratified 3-way split:
		//   Categories with >= 3 probes stratify within-category (k % 3: 0 -> Train,
		//   1 -> Val, 2 -> Locked Blind Held-Out). Categories with < 3 probes share a
		//   cross-category round-robin counter so singleton/pair categories still
		//   populate all three splits evenly instead of starving Val or Held-Out.
		catTotals := map[string]int{}
		for _, p := range probes {
			catTotals[p.categoryName()]++
		}
		catSeen := map[string]int{}
		smallSeen := 0
		for _, p := range probes {
			c := p.categoryName()
			var k int
			if catTotals[c] >= 3 {
				k = catSeen[c]
				catSeen[c] = k + 1
			} else {
				k = smallSeen
				smallSeen++
			}
			switch k % 3 {
			case 0:
				train = append(train, p)
				dev = append(dev, p)
			case 1:
				val = append(val, p)
				dev = append(dev, p)
			default:
				heldOut = append(heldOut, p)
			}
		}
	}
	if err := validateThreeWaySplits(train, val, heldOut); err != nil {
		return EvolveReport{}, err
	}

	baseGenome := genomeFromEngine(e)
	evalDev := func(g CompilerGenome) (tr SplitScore, vl SplitScore, dv SplitScore, err error) {
		if tr, err = e.evaluateGenomeOnSplit(g, train); err != nil {
			return
		}
		if vl, err = e.evaluateGenomeOnSplit(g, val); err != nil {
			return
		}
		dv = SplitScore{
			CleanHits:      tr.CleanHits + vl.CleanHits,
			RawHits:        tr.RawHits + vl.RawHits,
			SubFactsHit:    tr.SubFactsHit + vl.SubFactsHit,
			SubFactsTotal:  tr.SubFactsTotal + vl.SubFactsTotal,
			Total:          tr.Total + vl.Total,
			MeanTokens:     (tr.MeanTokens*max(1, tr.Total) + vl.MeanTokens*max(1, vl.Total)) / max(1, tr.Total+vl.Total),
			WallMs:         tr.WallMs + vl.WallMs,
			ByCategory:     map[string]int{},
			CategoryTotals: map[string]int{},
		}
		for k, v := range tr.ByCategory {
			dv.ByCategory[k] += v
		}
		for k, v := range vl.ByCategory {
			dv.ByCategory[k] += v
		}
		for k, v := range tr.CategoryTotals {
			dv.CategoryTotals[k] += v
		}
		for k, v := range vl.CategoryTotals {
			dv.CategoryTotals[k] += v
		}
		return
	}

	baseTr, baseVl, baseDv, err := evalDev(baseGenome)
	if err != nil {
		return EvolveReport{}, err
	}

	curGenome := baseGenome
	curTr, curVl, curDv := baseTr, baseVl, baseDv
	initStep := EvolveStep{
		Iter:        0,
		Label:       "baseline (initial compiler configuration)",
		Kept:        true,
		TrainHits:   baseTr.CleanHits,
		TrainTotal:  baseTr.Total,
		ValHits:     baseVl.CleanHits,
		ValTotal:    baseVl.Total,
		DevHits:     baseDv.CleanHits,
		DevTotal:    baseDv.Total,
		SubFactsHit: baseDv.SubFactsHit,
		MeanTokens:  baseDv.MeanTokens,
		WallMs:      baseDv.WallMs,
		Genome:      baseGenome,
	}
	steps := []EvolveStep{initStep}
	if opt.OnStep != nil {
		opt.OnStep(initStep)
	}

	seed := opt.Seed
	if seed == 0 {
		seed = 42
	}
	rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	seen := map[string]bool{curGenome.ToYAML(): true}

	consecutiveMiss := 0
	keptCount := 0
	stopReason := ""

	for iter := 1; iter <= opt.MaxSteps; iter++ {
		cand, label := proposeNextMutation(curGenome, iter, rng)
		// Avoid wasting an evaluation on an exact duplicate genome.
		for tries := 0; seen[cand.ToYAML()] && tries < 8; tries++ {
			cand, label = proposeNextMutation(curGenome, opt.MaxSteps+iter+tries, rng)
		}
		seen[cand.ToYAML()] = true

		tr, vl, dv, err := evalDev(cand)
		if err != nil {
			return EvolveReport{}, err
		}

		// Strict 3-way split acceptance gate (anti-overfitting):
		//   1. Must not regress Train clean hits OR Validation clean hits
		//      (Validation acts strictly as a generalization veto, never as a
		//      hill-climbing target when Train itself did not improve).
		//   2. Train must strictly improve clean hits, OR hold Train+Val clean hits
		//      while gaining Train sub-facts (>= +2 total Dev sub-facts without
		//      Val sub-fact regression), OR hold both while reducing Train tokens
		//      and saving >= 25 mean Dev tokens.
		noRegress := tr.CleanHits >= curTr.CleanHits && vl.CleanHits >= curVl.CleanHits
		trainGain := tr.CleanHits > curTr.CleanHits
		subFactGain := tr.CleanHits == curTr.CleanHits &&
			tr.SubFactsHit > curTr.SubFactsHit &&
			vl.SubFactsHit >= curVl.SubFactsHit &&
			dv.SubFactsHit >= curDv.SubFactsHit+2
		tokenSaveGain := tr.CleanHits == curTr.CleanHits &&
			tr.SubFactsHit >= curTr.SubFactsHit &&
			vl.SubFactsHit >= curVl.SubFactsHit &&
			tr.MeanTokens < curTr.MeanTokens &&
			dv.MeanTokens+25 <= curDv.MeanTokens
		improved := noRegress && (trainGain || subFactGain || tokenSaveGain)

		if improved {
			curGenome = cand
			curTr = tr
			curVl = vl
			curDv = dv
			consecutiveMiss = 0
			keptCount++
		} else {
			consecutiveMiss++
		}

		st := EvolveStep{
			Iter:            iter,
			Label:           label,
			Kept:            improved,
			ConsecutiveMiss: consecutiveMiss,
			TrainHits:       tr.CleanHits,
			TrainTotal:      tr.Total,
			ValHits:         vl.CleanHits,
			ValTotal:        vl.Total,
			DevHits:         dv.CleanHits,
			DevTotal:        dv.Total,
			SubFactsHit:     dv.SubFactsHit,
			MeanTokens:      dv.MeanTokens,
			WallMs:          dv.WallMs,
			Genome:          cand,
		}
		steps = append(steps, st)
		if opt.OnStep != nil {
			opt.OnStep(st)
		}

		if consecutiveMiss >= opt.Patience {
			stopReason = fmt.Sprintf("converged: %d consecutive runs with no improvement", opt.Patience)
			break
		}
	}
	if stopReason == "" {
		stopReason = fmt.Sprintf("reached max_steps=%d", opt.MaxSteps)
	}

	// Single-shot blind evaluation on the locked Held-Out split!
	tardHeld, err := e.evaluateTardigradeFTS5OnSplit(heldOut)
	if err != nil {
		return EvolveReport{}, err
	}
	baseHeld, err := e.evaluateGenomeOnSplit(baseGenome, heldOut)
	if err != nil {
		return EvolveReport{}, err
	}
	winHeld, err := e.evaluateGenomeOnSplit(curGenome, heldOut)
	if err != nil {
		return EvolveReport{}, err
	}

	return EvolveReport{
		Patience:          opt.Patience,
		StepsRun:          len(steps) - 1,
		ImprovementsKept:  keptCount,
		StoppedReason:     stopReason,
		RelevantTokens:    e.Cfg.RelevantTokens,
		TrainCount:        len(train),
		ValCount:          len(val),
		HeldOutCount:      len(heldOut),
		BaselineGenome:    baseGenome,
		WinningGenome:     curGenome,
		DevBaseline:       baseDv,
		DevWinner:         curDv,
		HeldOutTardigrade: tardHeld,
		HeldOutBaseline:   baseHeld,
		HeldOutWinner:     winHeld,
		Steps:             steps,
	}, nil
}
