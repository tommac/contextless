package packet

import (
	"strings"
	"testing"
)

func TestExcerptBoundariesAndGrowMultibyteExact(t *testing.T) {
	// Mirrors docs/experiments/longmem/test_excerpt_growth.py in pure Go:
	// two copies force partial spans under an 8,000-byte budget; non-ASCII
	// characters verify UTF-8 byte-offset integrity and exact lossless tiling.
	body := strings.Repeat("Répétition à côté. ", 270) + "Peacock beacon. " + strings.Repeat("Épilogue. ", 300)
	ends := ExcerptBoundaries(body)
	var rebuilt strings.Builder
	for i := 0; i < len(ends)-1; i++ {
		rebuilt.WriteString(body[ends[i]:ends[i+1]])
	}
	if rebuilt.String() != body {
		t.Fatalf("ExcerptBoundaries did not reconstruct original UTF-8 bytes identically")
	}

	pool := []ExcerptSource{
		{Addr: "0:0", ID: "t000001#a1", Date: "yesterday", Role: "user", Start: 55, Text: body},
		{Addr: "0:1", ID: "t000002#a1", Date: "yesterday", Role: "user", Start: 55, Text: body},
	}
	chosen := GrowExcerpts(pool, "Where is the peacock beacon?", 8000, true)
	if len(chosen) != 2 {
		t.Fatalf("expected 2 grown excerpts, got %d", len(chosen))
	}
	rendered := RenderExcerpts(chosen)
	if len(rendered) > 8000 {
		t.Fatalf("rendered excerpts exceeded 8000-byte budget: %d", len(rendered))
	}
	for _, sl := range chosen {
		sub := sl.Source.Text[sl.Lo:sl.Hi]
		if !strings.Contains(sub, "Peacock beacon.") {
			t.Fatalf("expected query-anchored span to retain 'Peacock beacon.', got len=%d", len(sub))
		}
		hdr := sl.Source.Header(sl.Lo, sl.Hi)
		if !strings.Contains(hdr, "@") {
			t.Fatalf("expected partial span header to record @start:end byte range, got %q", hdr)
		}
	}
}

func TestInterleaveExcerptSourcesNonOverlapping(t *testing.T) {
	atoms := []ExcerptSource{
		{Addr: "0:1", ID: "t000002#a1", Text: "first atom"},
		{Addr: "0:2", ID: "t000003#a1", Text: "second atom"},
		{Addr: "0:3", ID: "t000004#a2", Text: "atom of turn 4 after whole"},
	}
	routed := []ExcerptSource{
		{Addr: "0:1", ID: "t000002#full", Text: "whole turn 2 (already opened via atom -> must skip)"},
		{Addr: "0:3", ID: "t000004#full", Text: "whole turn 4 (new -> accepted, suppresses later atom of 0:3)"},
	}
	mixed := InterleaveExcerptSources(atoms, routed, 24)
	if len(mixed) != 3 {
		t.Fatalf("expected 3 non-overlapping interleaved candidates, got %d: %+v", len(mixed), mixed)
	}
	if mixed[0].ID != "t000002#a1" || mixed[1].ID != "t000004#full" || mixed[2].ID != "t000003#a1" {
		t.Fatalf("unexpected interleave order: %+v", mixed)
	}
}
