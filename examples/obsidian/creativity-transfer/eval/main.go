// Command eval runs fixed cache policies on chronological, unit-cost key traces.
package main

import (
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/tommac/contextless/internal/creativity"
)

const (
	warmRequests       = 5000
	validationRequests = 5000
	testRequests       = 20000
)

type row struct {
	Trace    string `json:"trace"`
	Capacity int    `json:"capacity"`
	Policy   string `json:"policy"`
	creativity.TransferHits
}

type report struct {
	Warm       int   `json:"warm_requests"`
	Validation int   `json:"validation_requests"`
	Test       int   `json:"test_requests"`
	Rows       []row `json:"rows"`
}

var clusterFile = regexp.MustCompile(`^cluster[0-9]+\.bin$`)

func readPolicies(path string) (map[string]creativity.Policy, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	decoder := json.NewDecoder(f)
	decoder.DisallowUnknownFields()
	start, err := decoder.Token()
	if err != nil || start != json.Delim('{') {
		return nil, fmt.Errorf("expected a JSON object mapping IDs to policies")
	}
	policies := make(map[string]creativity.Policy)
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		id := key.(string)
		if _, found := policies[id]; found {
			return nil, fmt.Errorf("duplicate candidate ID %q", id)
		}
		var p *creativity.Policy
		if err := decoder.Decode(&p); err != nil {
			return nil, fmt.Errorf("candidate %q: %w", id, err)
		}
		if p == nil {
			return nil, fmt.Errorf("candidate %q: expected policy object", id)
		}
		policies[id] = *p
	}
	if _, err := decoder.Token(); err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); err != io.EOF || len(policies) == 0 {
		return nil, fmt.Errorf("expected exactly one nonempty policy map")
	}
	return policies, nil
}

func readKeys(path string) ([]uint32, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	const requests = warmRequests + validationRequests + testRequests
	if len(data) != requests*4 {
		return nil, fmt.Errorf("%s: expected %d unit keys, got %d bytes", path, requests, len(data))
	}
	keys := make([]uint32, requests)
	for i := range keys {
		keys[i] = binary.LittleEndian.Uint32(data[4*i:])
	}
	return keys, nil
}

func evaluate(dir, policiesPath string, writer io.Writer) error {
	policies, err := readPolicies(policiesPath)
	if err != nil {
		return err
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	ids := []string{"lru", "2q"}
	for id := range policies {
		ids = append(ids, id)
	}
	sort.Strings(ids[2:])
	out := report{Warm: warmRequests, Validation: validationRequests, Test: testRequests}
	for _, file := range files {
		if !clusterFile.MatchString(file.Name()) {
			continue
		}
		keys, err := readKeys(filepath.Join(dir, file.Name()))
		if err != nil {
			return err
		}
		trace := strings.TrimSuffix(file.Name(), ".bin")
		for _, capacity := range []int{64, 8} {
			hits, err := creativity.TransferCache(keys, capacity, warmRequests, validationRequests, policies)
			if err != nil {
				return err
			}
			for _, id := range ids {
				out.Rows = append(out.Rows, row{Trace: trace, Capacity: capacity, Policy: id, TransferHits: hits[id]})
			}
		}
	}
	if len(out.Rows) == 0 {
		return fmt.Errorf("no clusterNN.bin traces in %s", dir)
	}
	return json.NewEncoder(writer).Encode(out)
}

func main() {
	traces := flag.String("traces", "", "directory containing clusterNN.bin files of 30,000 little-endian uint32 keys each")
	policies := flag.String("policies", "", "JSON map of ID to cache policy")
	flag.Parse()
	if *traces == "" || *policies == "" || flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	if err := evaluate(*traces, *policies, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
