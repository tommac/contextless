package creativity

import "fmt"

// TransferHits counts successful reads over consecutive phases of one cache run.
type TransferHits struct {
	Warm       int `json:"warm_hits"`
	Validation int `json:"validation_hits"`
	Test       int `json:"test_hits"`
}

// TransferCache replays a cold-start, fixed-slot cache for each candidate and
// baseline. Cache and admission history remain live across the two boundaries.
func TransferCache(keys []uint32, capacity, warm, validation int, policies map[string]Policy) (map[string]TransferHits, error) {
	if capacity < 1 || warm < 0 || warm > len(keys) || validation < 0 || validation >= len(keys)-warm {
		return nil, fmt.Errorf("invalid capacity or phase lengths")
	}
	trace := make([]request, len(keys))
	for i, key := range keys {
		trace[i] = request{key: int(key), cost: 1, value: 1}
	}
	replay := func(p Policy, mode string) TransferHits {
		actions := runCache(trace, capacity, p, mode).actions
		var count TransferHits
		for i, hit := range actions {
			switch {
			case i < warm:
				count.Warm += hit
			case i < warm+validation:
				count.Validation += hit
			default:
				count.Test += hit
			}
		}
		return count
	}

	out := map[string]TransferHits{"lru": replay(Policy{}, "lru"), "2q": replay(Policy{}, "2q")}
	seen := make(map[Policy]TransferHits)
	for id, p := range policies {
		if id == "" || id == "lru" || id == "2q" {
			return nil, fmt.Errorf("empty or reserved candidate ID %q", id)
		}
		if err := p.validate(); err != nil {
			return nil, fmt.Errorf("candidate %q: %w", id, err)
		}
		// All requests have unit cost and value. Those two terms add the same
		// constant to every resident's eviction score, preserving all ties.
		p.Cost, p.Value = 0, 0
		if p.Admit <= 1 {
			// Immediate admission never writes the non-resident history.
			p.Admit, p.History = 1, 0
		}
		hits, found := seen[p]
		if !found {
			hits = replay(p, "policy")
			seen[p] = hits
		}
		out[id] = hits
	}
	return out, nil
}
