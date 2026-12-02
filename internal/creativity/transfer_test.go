package creativity

import "testing"

func TestTransferWarmBoundariesAndColdReset(t *testing.T) {
	keys := []uint32{1, 2, 1, 1, 2, 2, 3, 3}
	p := map[string]Policy{"recent": {Recency: 1}}
	hits, err := TransferCache(keys, 2, 3, 2, p)
	if err != nil {
		t.Fatal(err)
	}
	want := TransferHits{Warm: 1, Validation: 2, Test: 2}
	if hits["lru"] != want || hits["recent"] != want {
		t.Fatalf("expected %v, got %v", want, hits)
	}
	// The first read of the next cluster must miss despite that key being
	// resident on the last request of this one.
	hits, err = TransferCache([]uint32{3, 3, 3}, 2, 1, 1, p)
	if err != nil || hits["lru"] != (TransferHits{Warm: 0, Validation: 1, Test: 1}) {
		t.Fatalf("new cluster: %v, %v", hits, err)
	}
}

func TestTransferMatchesCanonicalPolicyOnEveryPrefix(t *testing.T) {
	policies := map[string]Policy{
		"immediate":     {Value: 4, Cost: -3, Age: -1, History: 3},
		"equivalent":    {Admit: 1, Value: -4, Cost: 4, Age: -1},
		"frequency":     {Frequency: 2, Recency: 1, Age: 1},
		"two touches":   {Admit: 2, History: 2, Value: -4, Frequency: 1},
		"three touches": {Admit: 3, History: 1, Cost: 3, Frequency: 1},
		"never admit":   {Admit: 3},
	}
	var keys []uint32
	var requests []request
	for i := 0; i < 402; i++ {
		k := uint32(((i*i + 11*i + 5) % 31) % 6)
		if i%9 == 0 {
			k = uint32(i + 256)
		}
		keys = append(keys, k)
		requests = append(requests, request{key: int(k), cost: 1, value: 1})
	}
	for _, cap := range []int{2, 4, 8} {
		hits, err := TransferCache(keys, cap, 70, 95, policies)
		if err != nil {
			t.Fatal(err)
		}
		if len(hits) != len(policies)+2 {
			t.Fatalf("lost policy IDs: %v", hits)
		}
		for id, row := range hits {
			mode := "policy"
			if id == "lru" || id == "2q" {
				mode = id
			}
			// Independently derive phase deltas by scoring three full prefixes
			// with the unmodified policy (including original cost/value weights).
			score := func(size int) int { return runCache(requests[:size], cap, policies[id], mode).score }
			warm, both, all := score(70), score(165), score(len(keys))
			if want := (TransferHits{warm, both - warm, all - both}); row != want {
				t.Errorf("%s cap=%d: %v != %v", id, cap, row, want)
			}
		}
	}
}

func TestTransferRejectsInvalidInput(t *testing.T) {
	keys := []uint32{5, 6, 7}
	for _, tc := range []struct {
		capacity, warm, validation int
		policies                   map[string]Policy
	}{
		{0, 1, 1, nil}, {2, -1, 1, nil}, {2, 2, 2, nil}, {2, 1, 1, map[string]Policy{"lru": {}}},
		{2, 1, 1, map[string]Policy{"invalid": {Cost: 8}}},
	} {
		if _, err := TransferCache(keys, tc.capacity, tc.warm, tc.validation, tc.policies); err == nil {
			t.Errorf("unexpected success for %+v", tc)
		}
	}
}
