package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestEvalTwoClustersKeepCandidateIDs(t *testing.T) {
	dir := t.TempDir()
	policyPath := filepath.Join(dir, "policies.json")
	if err := os.WriteFile(policyPath, []byte(`{"a":{},"b":{"cost":2,"value":-1}}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"cluster07.bin", "cluster11.bin"} {
		all := make([]byte, 4*(warmRequests+validationRequests+testRequests))
		for i := 0; i < len(all)/4; i++ {
			k := uint32(0xdeadbeef)
			if name == "cluster11.bin" && i%2 == 1 {
				k = 0x01234567
			}
			binary.LittleEndian.PutUint32(all[4*i:], k)
		}
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, all, 0600); err != nil {
			t.Fatal(err)
		}
		keys, err := readKeys(path)
		if err != nil || keys[0] != 0xdeadbeef {
			t.Fatalf("wrong endian parsing: %v", err)
		}
	}
	var buf bytes.Buffer
	if err := evaluate(dir, policyPath, &buf); err != nil {
		t.Fatal(err)
	}
	var output report
	if err := json.Unmarshal(buf.Bytes(), &output); err != nil {
		t.Fatal(err)
	}
	if output.Warm != 5000 || output.Validation != 5000 || output.Test != 20000 || len(output.Rows) != 2*2*4 {
		t.Fatal("wrong output dimensions")
	}
	seen := map[[2]string]int{}
	for _, r := range output.Rows {
		misses := 1
		if r.Trace == "cluster11" {
			misses = 2
		}
		if r.Warm != 5000-misses || r.Validation != 5000 || r.Test != 20000 {
			t.Fatalf("unexpected result: %+v", r)
		}
		seen[[2]string{r.Trace, r.Policy}]++
	}
	for _, name := range []string{"cluster07", "cluster11"} {
		for _, id := range []string{"a", "b", "lru", "2q"} {
			if seen[[2]string{name, id}] != 2 {
				t.Fatalf("missing %s/%s", name, id)
			}
		}
	}
}

func TestEvalRejectsAmbiguousInputs(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "policies.json")
	for _, raw := range []string{`{}`, `{"a":null}`, `{"a":{},"a":{}}`, `{"a":{"unknown":1}}`, `{"a":{}} []`} {
		if err := os.WriteFile(p, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := readPolicies(p); err == nil {
			t.Errorf("accepted invalid %s", raw)
		}
	}
	if err := os.WriteFile(p, []byte(`{"a":{}}`), 0600); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := evaluate(dir, p, &buf); err == nil {
		t.Fatal("accepted missing dataset")
	}
	if err := os.WriteFile(filepath.Join(dir, "cluster01.bin"), []byte{1, 2, 3}, 0600); err != nil {
		t.Fatal(err)
	}
	if err := evaluate(dir, p, &buf); err == nil {
		t.Fatal("accepted incomplete trace")
	}
}
