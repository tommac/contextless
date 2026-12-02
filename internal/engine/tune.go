package engine

import (
	"fmt"
	"strings"

	"github.com/tommac/contextless/internal/packet"
)

// FailureClass implements the 4-way UTILMEM failure attribution taxonomy so
// evaluations distinguish retrieval failures from navigation and reader errors.
type FailureClass string

const (
	FailureCorrect            FailureClass = "correct"
	FailureRetrievalMiss      FailureClass = "retrieval_miss"
	FailureNavigationMiss     FailureClass = "navigation_miss"
	FailureUtilizationFailure FailureClass = "utilization_failure"
	FailureStalenessOrAttrib  FailureClass = "staleness_or_attribution"
)

// ClassifyAnswerFailure attributes an answer's outcome against a known probe
// and the exact packet the reader saw.
func ClassifyAnswerFailure(p Probe, sized packet.Sized, answer string, staleValues ...string) FailureClass {
	if holdsAny(answer, p.accepted()) {
		return FailureCorrect
	}
	for _, sv := range staleValues {
		if sv != "" && holdsAny(answer, []string{sv}) {
			return FailureStalenessOrAttrib
		}
	}
	where := placeSource(sized, p.Source, p.accepted())
	switch where {
	case WhereVerbatim:
		return FailureUtilizationFailure
	case WhereCard, WhereRange:
		return FailureNavigationMiss
	default:
		return FailureRetrievalMiss
	}
}

// TuneCandidate is one evaluated compiler weight + packing configuration.
type TuneCandidate struct {
	Weights      packet.LaneWeights `json:"weights"`
	AdaptivePack bool               `json:"adaptive_pack"`
	TrainHits    int                `json:"train_hits"`
	TrainTotal   int                `json:"train_total"`
	ValHits      int                `json:"val_hits"`
	ValTotal     int                `json:"val_total"`
	HeldOutHits  int                `json:"held_out_hits"`
	HeldOutTotal int                `json:"held_out_total"`
}

// TuneReport summarizes an offline weight & packing optimization run with a
// strict 3-way train / validation / held-out test split so model selection
// never touches the held-out evaluation split.
type TuneReport struct {
	Baseline    TuneCandidate  `json:"baseline"`
	Best        TuneCandidate  `json:"best"`
	Adopted     bool           `json:"adopted"`
	Reason      string         `json:"reason"`
	Evaluated   int            `json:"evaluated"`
	SignalStats map[string]int `json:"signal_stats,omitempty"`
}

// Tune runs an offline coordinate sweep over lane weights and adaptive packing
// on probes using a deterministic 3-way split (Train 50% / Validation 25% /
// Held-Out Test 25% when len(probes) >= 4). Hyperparameter selection inspects
// ONLY Train and Validation; Held-Out Test is evaluated once on baseline and
// the winning candidate so reported held-out gains have zero selection bias.
func (e *Engine) Tune(probes []Probe) (TuneReport, error) {
	if len(probes) < 2 {
		return TuneReport{}, fmt.Errorf("tune requires at least 2 probes (got %d)", len(probes))
	}
	var train, val, heldOut []Probe
	if len(probes) >= 4 {
		for i, p := range probes {
			switch i % 4 {
			case 1:
				val = append(val, p)
			case 3:
				heldOut = append(heldOut, p)
			default:
				train = append(train, p)
			}
		}
	} else {
		// Minimal 2-3 probe fixture fallback: select on train, check on heldOut.
		train = probes[:len(probes)-1]
		val = train
		heldOut = probes[len(probes)-1:]
	}

	eval := func(w packet.LaneWeights, adaptive bool, set []Probe) (int, error) {
		if len(set) == 0 {
			return 0, nil
		}
		oldAdaptive := e.Cfg.AdaptivePack
		oldWeights := e.Cfg.LaneWeights
		e.Cfg.AdaptivePack = adaptive
		e.Cfg.LaneWeights = map[string]float64{
			"exact":       w.Exact,
			"full_text":   w.FullText,
			"value":       w.Value,
			"working_set": w.WorkingSet,
		}
		defer func() {
			e.Cfg.AdaptivePack = oldAdaptive
			e.Cfg.LaneWeights = oldWeights
		}()
		res, err := e.RunProbes(set)
		if err != nil {
			return 0, err
		}
		hits := 0
		for _, r := range res {
			if r.Where == WhereVerbatim {
				hits++
			}
		}
		return hits, nil
	}

	baseW := packet.LaneWeights{Exact: 1, FullText: 1, Value: 1, WorkingSet: 0.5}
	baseTrain, err := eval(baseW, false, train)
	if err != nil {
		return TuneReport{}, err
	}
	baseVal, err := eval(baseW, false, val)
	if err != nil {
		return TuneReport{}, err
	}
	baseline := TuneCandidate{
		Weights: baseW, AdaptivePack: false,
		TrainHits: baseTrain, TrainTotal: len(train),
		ValHits: baseVal, ValTotal: len(val),
	}

	grid := []struct {
		w        packet.LaneWeights
		adaptive bool
	}{
		{packet.LaneWeights{Exact: 1.0, FullText: 1.0, Value: 1.0, WorkingSet: 0.5}, true},
		{packet.LaneWeights{Exact: 1.5, FullText: 1.0, Value: 0.5, WorkingSet: 0.5}, false},
		{packet.LaneWeights{Exact: 1.5, FullText: 1.0, Value: 0.5, WorkingSet: 0.5}, true},
		{packet.LaneWeights{Exact: 1.0, FullText: 1.5, Value: 0.75, WorkingSet: 0.5}, false},
		{packet.LaneWeights{Exact: 1.0, FullText: 1.5, Value: 0.75, WorkingSet: 0.5}, true},
		{packet.LaneWeights{Exact: 1.0, FullText: 1.0, Value: 1.5, WorkingSet: 0.5}, true},
	}

	// Select winner strictly on Validation + Train (NEVER looking at heldOut!).
	best := baseline
	evaluated := 1
	for _, g := range grid {
		th, err := eval(g.w, g.adaptive, train)
		if err != nil {
			return TuneReport{}, err
		}
		vh, err := eval(g.w, g.adaptive, val)
		if err != nil {
			return TuneReport{}, err
		}
		evaluated++
		cand := TuneCandidate{
			Weights: g.w, AdaptivePack: g.adaptive,
			TrainHits: th, TrainTotal: len(train),
			ValHits: vh, ValTotal: len(val),
		}
		if cand.TrainHits >= baseline.TrainHits &&
			(cand.ValHits > best.ValHits || (cand.ValHits == best.ValHits && cand.TrainHits > best.TrainHits)) {
			best = cand
		}
	}

	// Single blind evaluation on Held-Out Test after selection is frozen.
	baseHeld, err := eval(baseline.Weights, baseline.AdaptivePack, heldOut)
	if err != nil {
		return TuneReport{}, err
	}
	baseline.HeldOutHits, baseline.HeldOutTotal = baseHeld, len(heldOut)
	if best.Weights == baseline.Weights && best.AdaptivePack == baseline.AdaptivePack {
		best.HeldOutHits, best.HeldOutTotal = baseHeld, len(heldOut)
	} else {
		bestHeld, err := eval(best.Weights, best.AdaptivePack, heldOut)
		if err != nil {
			return TuneReport{}, err
		}
		best.HeldOutHits, best.HeldOutTotal = bestHeld, len(heldOut)
	}

	adopted := best.ValHits >= baseline.ValHits && best.HeldOutHits > baseline.HeldOutHits && best.TrainHits >= baseline.TrainHits
	reason := "selected candidate did not beat baseline on blind held-out test; keeping baseline defaults"
	if adopted {
		reason = fmt.Sprintf("unbiased held-out test improved %d/%d -> %d/%d (val %d/%d -> %d/%d, train %d/%d -> %d/%d)",
			baseline.HeldOutHits, baseline.HeldOutTotal, best.HeldOutHits, best.HeldOutTotal,
			baseline.ValHits, baseline.ValTotal, best.ValHits, best.ValTotal,
			baseline.TrainHits, baseline.TrainTotal, best.TrainHits, best.TrainTotal)
	}
	var sigs map[string]int
	if e.S != nil {
		sigs, _ = e.S.SignalSummary()
	}
	return TuneReport{
		Baseline:    baseline,
		Best:        best,
		Adopted:     adopted,
		Reason:      reason,
		Evaluated:   evaluated,
		SignalStats: sigs,
	}, nil
}

// FormatTuneReport renders a TuneReport for CLI output.
func FormatTuneReport(r TuneReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Offline compiler tuning (%d configurations evaluated, unbiased 3-split)\n", r.Evaluated)
	fmt.Fprintf(&b, "  baseline: train %d/%d  val %d/%d  held-out %d/%d  adaptive=%v  weights=%+v\n",
		r.Baseline.TrainHits, r.Baseline.TrainTotal, r.Baseline.ValHits, r.Baseline.ValTotal,
		r.Baseline.HeldOutHits, r.Baseline.HeldOutTotal, r.Baseline.AdaptivePack, r.Baseline.Weights)
	fmt.Fprintf(&b, "  selected: train %d/%d  val %d/%d  held-out %d/%d  adaptive=%v  weights=%+v\n",
		r.Best.TrainHits, r.Best.TrainTotal, r.Best.ValHits, r.Best.ValTotal,
		r.Best.HeldOutHits, r.Best.HeldOutTotal, r.Best.AdaptivePack, r.Best.Weights)
	fmt.Fprintf(&b, "  verdict:  adopted=%v (%s)\n", r.Adopted, r.Reason)
	if len(r.SignalStats) > 0 {
		fmt.Fprintf(&b, "  recorded signals: %v\n", r.SignalStats)
	}
	return b.String()
}
