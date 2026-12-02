package main

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/tommac/contextless/internal/packet"
	"github.com/tommac/contextless/internal/store"
)

const evalBudgetBytes = 8000

type fullMessage struct {
	Role      string `json:"role"`
	Content   string `json:"content"`
	HasAnswer bool   `json:"has_answer"`
}

type fullQuestion struct {
	ID       string          `json:"question_id"`
	Type     string          `json:"question_type"`
	Query    string          `json:"question"`
	Answer   any             `json:"answer"`
	Dates    []string        `json:"haystack_dates"`
	Sessions [][]fullMessage `json:"haystack_sessions"`
}

type armCaseOutcome struct {
	AllMessages bool `json:"all_messages"`
	Literal     bool `json:"literal"`
	Bytes       int  `json:"bytes"`
}

type evalCaseRow struct {
	ID               string                    `json:"id"`
	Type             string                    `json:"type"`
	LiteralEligible  bool                      `json:"literal_eligible"`
	AnswerInQuestion bool                      `json:"answer_in_question"`
	Arms             map[string]armCaseOutcome `json:"arms"`
}

func normEvalText(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(s)), " ")
}

var wordCharRe = regexp.MustCompile(`[\p{L}\p{N}_]`)

func containsWordBounded(haystack, needle string) bool {
	if needle == "" {
		return true
	}
	for from := 0; ; {
		idx := strings.Index(haystack[from:], needle)
		if idx < 0 {
			return false
		}
		idx += from
		beforeOK := idx == 0 || !wordCharRe.MatchString(haystack[idx-1:idx])
		end := idx + len(needle)
		afterOK := end == len(haystack) || !wordCharRe.MatchString(haystack[end:end+1])
		if beforeOK && afterOK {
			return true
		}
		from = idx + 1
	}
}

func evalPackGo(dataPath, verifyCasesPath string) error {
	startWall := time.Now()
	f, err := os.Open(dataPath)
	if err != nil {
		return err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if fmt.Sprintf("%x", h.Sum(nil)) != digest {
		return fmt.Errorf("dataset SHA-256 mismatch")
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}

	tmp, err := os.MkdirTemp("", "cx-longmem-pack-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	db, err := store.OpenFile(filepath.Join(tmp, "index.db"))
	if err != nil {
		return err
	}
	defer db.Close()

	dec := json.NewDecoder(f)
	tok, err := dec.Token()
	if err != nil || tok != json.Delim('[') {
		return fmt.Errorf("expected JSON array")
	}

	var cases []evalCaseRow
	totalQuestions := 0
	for dec.More() {
		var q fullQuestion
		if err := dec.Decode(&q); err != nil {
			return err
		}
		totalQuestions++
		if strings.HasSuffix(q.ID, "_abs") {
			continue
		}

		// Strip benchmark labels before passing to ranker & router.
		cleanQ := question{
			ID:       q.ID,
			Query:    q.Query,
			Sessions: make([][]message, len(q.Sessions)),
		}
		groups := make([]packet.SessionGroupInput, len(q.Sessions))
		offsets := make([]int, len(q.Sessions))
		seq := 1
		gold := map[string]string{}
		for sIdx, msgs := range q.Sessions {
			offsets[sIdx] = seq
			seq += len(msgs)
			cleanQ.Sessions[sIdx] = make([]message, len(msgs))
			g := packet.SessionGroupInput{
				Date:  q.Dates[sIdx],
				Turns: make([]packet.SessionTurnInput, len(msgs)),
			}
			for mIdx, m := range msgs {
				cleanQ.Sessions[sIdx][mIdx] = message{Role: m.Role, Content: m.Content}
				g.Turns[mIdx] = packet.SessionTurnInput{Session: sIdx, Message: mIdx, Role: m.Role, Body: m.Content}
				if m.HasAnswer {
					gold[fmt.Sprintf("%d:%d", sIdx, mIdx)] = m.Content
				}
			}
			groups[sIdx] = g
		}
		if len(gold) == 0 {
			return fmt.Errorf("missing gold annotations on %s", q.ID)
		}

		rk, err := rank(cleanQ, db)
		if err != nil {
			return fmt.Errorf("rank %s: %w", q.ID, err)
		}

		atomPool := make([]packet.ExcerptSource, 0, len(rk.Contextless))
		for _, a := range rk.Contextless {
			msg := cleanQ.Sessions[a.Session][a.Message]
			if a.Start < 0 || a.End <= a.Start || a.End > len(msg.Content) {
				return fmt.Errorf("invalid atom bounds on %s", q.ID)
			}
			atomPool = append(atomPool, packet.ExcerptSource{
				Addr:  fmt.Sprintf("%d:%d", a.Session, a.Message),
				ID:    a.ID,
				Date:  q.Dates[a.Session],
				Role:  msg.Role,
				Start: a.Start,
				Text:  msg.Content[a.Start:a.End],
			})
		}

		_, routedPairs := packet.RouteSessionsFTS(groups, q.Query, 3)
		routedCands := make([]packet.ExcerptSource, 0, 48)
		for _, pair := range routedPairs {
			sIdx, mIdx := pair[0], pair[1]
			msg := cleanQ.Sessions[sIdx][mIdx]
			if len(msg.Content) > 0 {
				routedCands = append(routedCands, packet.ExcerptSource{
					Addr:  fmt.Sprintf("%d:%d", sIdx, mIdx),
					ID:    fmt.Sprintf("t%06d#full", offsets[sIdx]+mIdx),
					Date:  q.Dates[sIdx],
					Role:  msg.Role,
					Start: 0,
					Text:  msg.Content,
				})
			}
			if len(routedCands) >= 48 {
				break
			}
		}
		routedPool := packet.InterleaveExcerptSources(atomPool, routedCands, 24)

		ansNorm := normEvalText(fmt.Sprint(q.Answer))
		eligible := false
		for _, raw := range gold {
			if containsWordBounded(normEvalText(raw), ansNorm) {
				eligible = true
				break
			}
		}
		ansInQ := containsWordBounded(normEvalText(q.Query), ansNorm)

		pools := map[string][]packet.ExcerptSource{
			"atoms":  atomPool,
			"routed": routedPool,
		}
		armsOut := map[string]armCaseOutcome{}
		for laneName, pool := range pools {
			for _, method := range []string{"whole", "first_grow", "query_grow"} {
				var slices []packet.ExcerptSlice
				switch method {
				case "whole":
					slices = packet.PackWholeExcerpts(pool, evalBudgetBytes)
				case "first_grow":
					slices = packet.GrowExcerpts(pool, q.Query, evalBudgetBytes, false)
				case "query_grow":
					slices = packet.GrowExcerpts(pool, q.Query, evalBudgetBytes, true)
				}
				rendered := packet.RenderExcerpts(slices)
				if len(rendered) > evalBudgetBytes {
					return fmt.Errorf("packet overflow on %s/%s_%s: %d > %d", q.ID, laneName, method, len(rendered), evalBudgetBytes)
				}
				covered := map[string]bool{}
				lit := false
				for _, sl := range slices {
					var sIdx, mIdx int
					_, _ = fmt.Sscanf(sl.Source.Addr, "%d:%d", &sIdx, &mIdx)
					orig := cleanQ.Sessions[sIdx][mIdx].Content
					sub := sl.Source.Text[sl.Lo:sl.Hi]
					if sub == "" || orig[sl.Source.Start+sl.Lo:sl.Source.Start+sl.Hi] != sub {
						return fmt.Errorf("verbatim byte mismatch on %s", q.ID)
					}
					if _, isGold := gold[sl.Source.Addr]; isGold {
						covered[sl.Source.Addr] = true
						if containsWordBounded(normEvalText(sub), ansNorm) {
							lit = true
						}
					}
				}
				armsOut[laneName+"_"+method] = armCaseOutcome{
					AllMessages: len(covered) == len(gold),
					Literal:     lit,
					Bytes:       len(rendered),
				}
			}
		}
		cases = append(cases, evalCaseRow{
			ID:               q.ID,
			Type:             q.Type,
			LiteralEligible:  eligible,
			AnswerInQuestion: ansInQ,
			Arms:             armsOut,
		})
	}

	if verifyCasesPath != "" {
		if err := verifyAgainstFrozenCases(cases, verifyCasesPath); err != nil {
			return err
		}
	}

	armNames := []string{
		"atoms_whole", "atoms_first_grow", "atoms_query_grow",
		"routed_whole", "routed_first_grow", "routed_query_grow",
	}
	type metricCount struct {
		N     int `json:"n"`
		Count int `json:"count"`
		Won   int `json:"won"`
		Lost  int `json:"lost"`
	}
	armsSummary := map[string]any{}
	litEligibleCount := 0
	for _, c := range cases {
		if c.LiteralEligible {
			litEligibleCount++
		}
	}
	for _, arm := range armNames {
		bytesList := make([]int, len(cases))
		for i, c := range cases {
			bytesList[i] = c.Arms[arm].Bytes
		}
		sort.Ints(bytesList)
		med := float64(bytesList[len(bytesList)/2])
		if len(bytesList)%2 == 0 {
			med = float64(bytesList[len(bytesList)/2-1]+bytesList[len(bytesList)/2]) / 2.0
		}
		calc := func(filter func(evalCaseRow) bool, pick func(armCaseOutcome) bool) metricCount {
			var mc metricCount
			for _, c := range cases {
				if !filter(c) {
					continue
				}
				mc.N++
				base := pick(c.Arms["atoms_whole"])
				cur := pick(c.Arms[arm])
				if cur {
					mc.Count++
				}
				if !base && cur {
					mc.Won++
				}
				if base && !cur {
					mc.Lost++
				}
			}
			return mc
		}
		armsSummary[arm] = map[string]any{
			"median_bytes": med,
			"all_messages": calc(func(evalCaseRow) bool { return true }, func(a armCaseOutcome) bool { return a.AllMessages }),
			"literal":      calc(func(c evalCaseRow) bool { return c.LiteralEligible }, func(a armCaseOutcome) bool { return a.Literal }),
			"literal_absent_from_question": calc(func(c evalCaseRow) bool {
				return c.LiteralEligible && !c.AnswerInQuestion
			}, func(a armCaseOutcome) bool { return a.Literal }),
		}
	}

	summary := map[string]any{
		"engine":              "go-internal-packet",
		"answerable":          len(cases),
		"abstention_excluded": totalQuestions - len(cases),
		"budget_bytes":        evalBudgetBytes,
		"literal_eligible":    litEligibleCount,
		"elapsed_seconds":     time.Since(startWall).Seconds(),
		"arms":                armsSummary,
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(summary)
}

func verifyAgainstFrozenCases(got []evalCaseRow, gzPath string) error {
	f, err := os.Open(gzPath)
	if err != nil {
		return err
	}
	defer f.Close()
	var r io.Reader = f
	if strings.HasSuffix(gzPath, ".gz") {
		gz, err := gzip.NewReader(f)
		if err != nil {
			return err
		}
		defer gz.Close()
		r = gz
	}
	var want []evalCaseRow
	if err := json.NewDecoder(r).Decode(&want); err != nil {
		return err
	}
	if len(got) != len(want) {
		return fmt.Errorf("case count mismatch: got %d, want %d", len(got), len(want))
	}
	wantByID := make(map[string]evalCaseRow, len(want))
	for _, w := range want {
		wantByID[w.ID] = w
	}
	mismatches := 0
	for _, g := range got {
		w, ok := wantByID[g.ID]
		if !ok {
			return fmt.Errorf("missing case %s in reference", g.ID)
		}
		for arm, ga := range g.Arms {
			wa := w.Arms[arm]
			if ga.AllMessages != wa.AllMessages {
				mismatches++
				if mismatches <= 5 {
					fmt.Fprintf(os.Stderr, "mismatch on %s/%s: got all_messages=%v (bytes=%d), want %v (bytes=%d)\n",
						g.ID, arm, ga.AllMessages, ga.Bytes, wa.AllMessages, wa.Bytes)
				}
			}
		}
	}
	if mismatches > 0 {
		return fmt.Errorf("%d arm-case all_messages mismatches vs %s", mismatches, gzPath)
	}
	return nil
}
