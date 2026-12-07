package engine

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/tommac/contextless/internal/config"
	"github.com/tommac/contextless/internal/packet"
	"github.com/tommac/contextless/internal/store"
	"github.com/tommac/contextless/internal/vault"
)

// StaleAlert reports one saved Query Receipt that became stale because a new
// turn or superseding ledger record satisfied one of its watch predicates.
type StaleAlert struct {
	ReceiptID   string   `json:"receipt_id"`
	Question    string   `json:"question"`
	TriggerTurn string   `json:"trigger_turn"`
	Reason      string   `json:"reason"`
	MatchedKeys []string `json:"matched_keys,omitempty"`
}

// ReceiptDiff is a deterministic, model-free comparison between a receipt's
// original snapshot and the current archive state.
type ReceiptDiff struct {
	Receipt           store.Receipt `json:"receipt"`
	OriginalVerified  bool          `json:"original_verified"`
	SnapshotMatch     bool          `json:"snapshot_match"`
	CurrentSeq        int           `json:"current_seq"`
	CurrentRoot       string        `json:"current_root"`
	DeltaTurns        []vault.Turn  `json:"delta_turns,omitempty"`
	VerifiedQuotes    []string      `json:"verified_quotes,omitempty"`
	VerifiedSpans     []ReceiptSpan `json:"verified_spans,omitempty"`
	VerificationNotes []string      `json:"verification_notes,omitempty"`
}

// ReceiptSpan identifies a verified citation without sending its complete text.
type ReceiptSpan struct {
	Index   int    `json:"index"`
	Turn    string `json:"turn"`
	BodySHA string `json:"body_sha"`
	Start   int    `json:"start"`
	End     int    `json:"end"`
	Preview string `json:"preview"`
}

const receiptKeyValue = "key_value"

// CreateReceipt saves a snapshot-bound Query Receipt in SQLite and under
// artifacts/receipts/<id>.json. Set asOfSeq > 0 for a historical cutoff
// (never invalidated by later turns); asOfSeq == 0 creates a live watched
// receipt that reactive invalidation monitors as new turns arrive.
func (e *Engine) CreateReceipt(question, answerTurn, answerText string, asOfSeq int, evidence []store.ReceiptEvidence, extraPreds []store.ReceiptPredicate, unresolved, parentID string) (store.Receipt, error) {
	if asOfSeq < 0 {
		return store.Receipt{}, fmt.Errorf("receipt: -as-of sequence must be >= 0 (got %d)", asOfSeq)
	}
	if e.S == nil || e.S.ReadOnly {
		return store.Receipt{}, fmt.Errorf("receipts require a writable workspace store")
	}
	_ = e.EnsureTurnMetaIndexed()
	snapSeq, snapRoot, err := e.S.SnapshotRoot(asOfSeq)
	if err != nil {
		return store.Receipt{}, err
	}
	if snapSeq == 0 {
		if last, lerr := e.V.LastSeq(); lerr == nil {
			if asOfSeq > 0 && asOfSeq < last {
				snapSeq = asOfSeq
			} else {
				snapSeq = last
			}
		}
	}

	// Automatically derive watch predicates from the question's content stems,
	// relevant facts/decisions/entities, and any explicit absence/custom checks.
	preds := derivePredicatesAt(e, question, answerTurn, answerText, snapSeq, evidence, extraPreds)
	now := time.Now().UTC().Truncate(time.Second)
	r := store.Receipt{
		ID:              vault.NewID("rcpt"),
		Question:        strings.TrimSpace(question),
		AnswerTurn:      answerTurn,
		AnswerText:      strings.TrimSpace(answerText),
		SnapshotSeq:     snapSeq,
		SnapshotRoot:    snapRoot,
		AsOfSeq:         asOfSeq,
		Evidence:        evidence,
		Predicates:      preds,
		UnresolvedScope: strings.TrimSpace(unresolved),
		ParentID:        parentID,
		Status:          "current",
		Created:         now,
		Updated:         now,
	}
	if err := e.S.PutReceipt(r); err != nil {
		return store.Receipt{}, err
	}
	e.writeReceiptArtifact(r)
	return r, nil
}

func (e *Engine) writeReceiptArtifact(r store.Receipt) {
	dir := filepath.Join(e.V.Dir, "artifacts", "receipts")
	if os.MkdirAll(dir, 0o755) != nil {
		return
	}
	if b, err := json.MarshalIndent(r, "", "  "); err == nil {
		_ = os.WriteFile(filepath.Join(dir, r.ID+".json"), append(b, '\n'), 0o644)
	}
}

func derivePredicates(e *Engine, question, answerText string, evidence []store.ReceiptEvidence, extra []store.ReceiptPredicate) []store.ReceiptPredicate {
	return derivePredicatesAt(e, question, "", answerText, 0, evidence, extra)
}

func derivePredicatesAt(e *Engine, question, answerTurn, answerText string, snapSeq int, evidence []store.ReceiptEvidence, extra []store.ReceiptPredicate) []store.ReceiptPredicate {
	seen := map[string]bool{}
	var out []store.ReceiptPredicate
	add := func(kind, key, val string) {
		key = strings.ToLower(strings.TrimSpace(key))
		if kind == "" || key == "" {
			return
		}
		k := kind + "\x00" + key
		if seen[k] {
			return
		}
		seen[k] = true
		out = append(out, store.ReceiptPredicate{Kind: kind, Key: key, Value: val})
	}
	for _, p := range extra {
		// Rebuild this derived predicate against the new answer and verified spans.
		if p.Kind == receiptKeyValue {
			continue
		}
		add(p.Kind, p.Key, p.Value)
	}
	// Content words of the question watch for future turns discussing the same subject.
	qw := packet.ContentWords(question)
	words := make([]string, 0, len(qw))
	for w := range qw {
		words = append(words, w)
	}
	sort.Strings(words)
	for _, w := range words {
		if len(w) >= 3 {
			add("term", w, "")
		}
	}
	// Detect absence-style questions automatically ("nobody", "has anyone", "is there any", "not yet").
	lowQ := strings.ToLower(question + " " + answerText)
	if strings.Contains(lowQ, "nobody") || strings.Contains(lowQ, "no one") || strings.Contains(lowQ, "not yet") || strings.Contains(lowQ, "none found") || strings.Contains(lowQ, "has anyone") {
		if len(words) > 0 {
			add("absence", strings.Join(words[:min(4, len(words))], " "), "no matching record at snapshot")
		}
	}
	// Link matching active facts, decisions, and entities in the store (bounded to snapSeq).
	before := 0
	if snapSeq > 0 {
		before = snapSeq + 1
	}
	if e.S != nil {
		if hits, err := e.S.SearchBeforeE(question, 6, before, vault.TypeFact); err == nil {
			for _, h := range hits {
				add("fact", h.ID, "")
			}
		}
		if hits, err := e.S.SearchBeforeE(question, 6, before, vault.TypeDecision); err == nil {
			for _, h := range hits {
				add("decision", h.ID, "")
			}
		}
		if hits, err := e.S.SearchBeforeE(question, 6, before, vault.TypeEntity); err == nil {
			for _, h := range hits {
				add("entity", h.ID, "")
			}
		}
	}
	// Watch values stated in the answer so a later value change stands out.
	for _, v := range packet.Values(answerText) {
		add("value", v, "")
	}
	answerValues := map[string]string{}
	for _, a := range store.ExtractKeyAssertions(0, 0, answerText) {
		answerValues[a.Key] = a.RawValue
		add(receiptKeyValue, a.Key, a.RawValue)
	}
	lowQuestionOnly := strings.ToLower(question)
	lowAns := strings.ToLower(answerText)
	matchesCitedKV := func(a store.KeyAssertion, fromCitedSpan bool) bool {
		if v, ok := answerValues[a.Key]; ok && strings.EqualFold(v, a.RawValue) {
			return true
		}
		// Also bind key_value when the question/answer names the key at token
		// boundaries and the answer states the value in prose (e.g. "What is X?" -> "It is 128."),
		// while guarding 1-char / 2-char English glue words ("a", "i", "in", "to", ...)
		// against unrelated key_history collisions.
		vLow := strings.ToLower(strings.TrimSpace(a.RawValue))
		if vLow == "" || !containsIdentToken(lowAns, vLow) {
			return false
		}
		if len(a.Key) == 1 {
			if a.Key == "a" || a.Key == "i" {
				return hasExplicitSingleCharKeyRef(question, a.Key)
			}
			return containsIdentToken(lowQuestionOnly, a.Key)
		}
		if !fromCitedSpan && len(a.Key) == 2 && englishGlue2Char[a.Key] {
			return hasExplicitSingleCharKeyRef(question, a.Key)
		}
		return containsIdentToken(lowQ, a.Key)
	}
	for _, ev := range evidence {
		if ev.Turn != "" {
			add("source_turn", ev.Turn, ev.BodySHA)
		}
		text, err := e.verifyReceiptEvidence(ev)
		if err != nil {
			continue
		}
		for _, a := range store.ExtractKeyAssertions(0, 0, text) {
			if matchesCitedKV(a, true) {
				add(receiptKeyValue, a.Key, a.RawValue)
			}
		}
	}
	if strings.TrimSpace(answerTurn) != "" {
		if t, terr := e.V.Turn(strings.TrimSpace(answerTurn)); terr == nil {
			add("source_turn", t.ID, t.BodySHA)
			for _, a := range store.ExtractKeyAssertions(0, 0, t.Body) {
				if matchesCitedKV(a, true) {
					add(receiptKeyValue, a.Key, a.RawValue)
				}
			}
		}
	}
	if e.S != nil {
		if activeKVs, kerr := e.S.ListActiveKeys("", snapSeq, 200); kerr == nil {
			for _, kv := range activeKVs {
				ka := store.KeyAssertion{Key: kv.Key, TurnSeq: kv.TurnSeq, AtomK: kv.AtomK, RawValue: kv.RawValue}
				if matchesCitedKV(ka, false) {
					add(receiptKeyValue, kv.Key, kv.RawValue)
				}
			}
		}
	}
	return out
}

var englishGlue2Char = map[string]bool{
	"am": true, "an": true, "as": true, "at": true, "be": true, "by": true, "do": true,
	"he": true, "if": true, "in": true, "is": true, "it": true, "me": true, "my": true,
	"no": true, "of": true, "on": true, "or": true, "so": true, "to": true, "up": true,
	"us": true, "we": true,
}

func hasExplicitSingleCharKeyRef(question, keyLow string) bool {
	qLow := strings.ToLower(question)
	for _, pat := range []string{"`" + keyLow + "`", `"` + keyLow + `"`, "'" + keyLow + "'", keyLow + "=", keyLow + " ="} {
		if strings.Contains(qLow, pat) {
			return true
		}
	}
	// Allow mid-sentence standalone uppercase `A` (e.g. "What is A?") while
	// rejecting sentence-initial English article "A ..." and pronoun "I".
	if keyLow == "a" {
		trimmed := strings.TrimSpace(question)
		for off := 0; off < len(trimmed); {
			idx := strings.IndexByte(trimmed[off:], 'A')
			if idx < 0 {
				break
			}
			pos := off + idx
			if pos > 0 && !isIdentTokenByte(trimmed[pos-1]) && (pos+1 == len(trimmed) || !isIdentTokenByte(trimmed[pos+1])) {
				return true
			}
			off = pos + 1
		}
	}
	return false
}

func isIdentTokenByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}

func containsIdentToken(haystackLow, needleLow string) bool {
	if needleLow == "" || haystackLow == "" {
		return false
	}
	off := 0
	for {
		idx := strings.Index(haystackLow[off:], needleLow)
		if idx < 0 {
			return false
		}
		pos := off + idx
		end := pos + len(needleLow)
		leftOK := pos == 0 || !isIdentTokenByte(haystackLow[pos-1])
		rightOK := end == len(haystackLow) || !isIdentTokenByte(haystackLow[end])
		if leftOK && rightOK {
			return true
		}
		off = pos + 1
	}
}

// isPureInterrogativeTurn reports whether t is a user question with no
// declarative assertion lines, so re-asking a watched receipt's own question
// never self-invalidates the receipt.
func isPureInterrogativeTurn(t vault.Turn) bool {
	if t.Role != vault.RoleUser {
		return false
	}
	lines := strings.Split(strings.TrimSpace(t.Body), "\n")
	sawQuestion := false
	for _, ln := range lines {
		s := strings.TrimSpace(ln)
		if s == "" {
			continue
		}
		if strings.HasSuffix(s, "?") {
			sawQuestion = true
			continue
		}
		return false
	}
	return sawQuestion
}

// CheckStaleReceipts runs reactive invalidation when a new turn arrives or
// when existing facts/decisions are superseded. Historical-cutoff receipts
// (AsOfSeq > 0) are never marked stale.
func (e *Engine) CheckStaleReceipts(newTurn vault.Turn, supersededFacts, supersededDecisions []string) ([]StaleAlert, error) {
	if e.S == nil || e.S.ReadOnly {
		return nil, nil
	}
	pureQuestion := isPureInterrogativeTurn(newTurn)
	var pairs [][2]string
	newValues := map[string]string{}
	negatedKV := map[string]map[string]bool{}
	negatedTokens := map[string]bool{}
	affirmedTokens := map[string]bool{}
	if !pureQuestion {
		for _, a := range store.ExtractKeyAssertions(newTurn.Seq, 0, newTurn.Body) {
			newValues[a.Key] = a.RawValue
			pairs = append(pairs, [2]string{receiptKeyValue, a.Key})
		}
		for _, rk := range store.ExtractReferencedKeys(newTurn.Body) {
			vLow := strings.ToLower(strings.TrimSpace(rk.RawValue))
			if rk.Negated {
				negatedTokens[vLow] = true
				negatedTokens[strings.ToLower(rk.Key)] = true
				if affVal, hasAff := newValues[rk.Key]; !hasAff || !strings.EqualFold(affVal, rk.RawValue) {
					if negatedKV[rk.Key] == nil {
						negatedKV[rk.Key] = map[string]bool{}
					}
					negatedKV[rk.Key][vLow] = true
					pairs = append(pairs, [2]string{receiptKeyValue, rk.Key})
				}
			} else {
				affirmedTokens[vLow] = true
				affirmedTokens[strings.ToLower(rk.Key)] = true
			}
		}
	}
	pureNegation := !pureQuestion && len(newValues) == 0 && strings.TrimSpace(store.StripNegatedClauses(newTurn.Body)) == ""
	skipTopical := pureQuestion || pureNegation
	turnWords := packet.ContentWords(newTurn.Body)
	var turnVals []string
	if !skipTopical {
		for _, v := range packet.Values(newTurn.Body) {
			vl := strings.ToLower(v)
			if negatedTokens[vl] && !affirmedTokens[vl] {
				continue
			}
			turnVals = append(turnVals, v)
		}
		for w := range turnWords {
			pairs = append(pairs, [2]string{"term", w})
		}
		for _, v := range turnVals {
			pairs = append(pairs, [2]string{"value", strings.ToLower(v)})
		}
		for _, en := range e.V.Entities() {
			if strings.Contains(strings.ToLower(newTurn.Body), strings.ToLower(en.Name)) {
				pairs = append(pairs, [2]string{"entity", strings.ToLower(en.ID)})
			}
		}
	}
	for _, fid := range supersededFacts {
		pairs = append(pairs, [2]string{"fact", fid})
	}
	for _, did := range supersededDecisions {
		pairs = append(pairs, [2]string{"decision", did})
	}
	candIDs, err := e.S.StaleReceiptCandidates(newTurn.Seq, pairs)
	if err != nil {
		return nil, err
	}

	supFactSet := map[string]bool{}
	for _, f := range supersededFacts {
		supFactSet[strings.ToLower(f)] = true
	}
	supDecSet := map[string]bool{}
	for _, d := range supersededDecisions {
		supDecSet[strings.ToLower(d)] = true
	}
	turnValSet := map[string]bool{}
	for _, v := range turnVals {
		turnValSet[strings.ToLower(v)] = true
	}
	mentionedEntities := map[string]bool{}
	if !pureQuestion {
		for _, en := range e.V.Entities() {
			if strings.Contains(strings.ToLower(newTurn.Body), strings.ToLower(en.Name)) {
				mentionedEntities[strings.ToLower(en.ID)] = true
			}
		}
	}

	var alerts []StaleAlert

	for _, id := range candIDs {
		r, ok, err := e.S.GetReceipt(id)
		if err != nil || !ok || r.AsOfSeq > 0 || r.Status == "superseded" || r.SnapshotSeq >= newTurn.Seq {
			continue
		}
		var reasons []string
		var matchedKeys []string
		matchedTerms := 0
		totalTerms := 0
		watchedValues := map[string]bool{}
		hasEntityMatch := false
		for _, p := range r.Predicates {
			switch p.Kind {
			case receiptKeyValue:
				if value, ok := newValues[p.Key]; ok && !strings.EqualFold(value, p.Value) {
					reasons = append(reasons, fmt.Sprintf("cited setting %s has a different value in %s (%q → %q)", p.Key, newTurn.ID, p.Value, value))
					matchedKeys = append(matchedKeys, receiptKeyValue+":"+p.Key)
				} else if negatedKV[p.Key][strings.ToLower(strings.TrimSpace(p.Value))] {
					reasons = append(reasons, fmt.Sprintf("cited setting %s=%q was explicitly negated in %s", p.Key, p.Value, newTurn.ID))
					matchedKeys = append(matchedKeys, receiptKeyValue+":"+p.Key)
				}
			case "fact":
				if supFactSet[p.Key] {
					reasons = append(reasons, fmt.Sprintf("watched fact %s was superseded by %s", p.Key, newTurn.ID))
					matchedKeys = append(matchedKeys, "fact:"+p.Key)
				}
			case "decision":
				if supDecSet[p.Key] {
					reasons = append(reasons, fmt.Sprintf("watched decision %s was superseded by %s", p.Key, newTurn.ID))
					matchedKeys = append(matchedKeys, "decision:"+p.Key)
				}
			case "source_turn":
				if t, terr := e.V.Turn(p.Key); terr != nil || (p.Value != "" && t.BodySHA != p.Value) {
					reasons = append(reasons, fmt.Sprintf("cited source turn %s digest changed or missing", p.Key))
					matchedKeys = append(matchedKeys, "source_turn:"+p.Key)
				}
			case "entity":
				if mentionedEntities[p.Key] && len(turnVals) > 0 {
					hasEntityMatch = true
					matchedKeys = append(matchedKeys, "entity:"+p.Key)
				}
			case "value":
				watchedValues[p.Key] = true
			case "absence":
				if pureQuestion {
					continue
				}
				req := strings.Fields(p.Key)
				hit := 0
				for _, w := range req {
					if turnWords[w] {
						hit++
					}
				}
				if len(req) > 0 && hit >= max(1, (len(req)+1)/2) {
					reasons = append(reasons, fmt.Sprintf("absence condition %q may now be satisfied by %s", p.Key, newTurn.ID))
					matchedKeys = append(matchedKeys, "absence:"+p.Key)
				}
			case "term":
				totalTerms++
				if !pureQuestion && turnWords[p.Key] {
					matchedTerms++
					matchedKeys = append(matchedKeys, "term:"+p.Key)
				}
			}
		}
		// Require meaningful declarative topical overlap (or entity + new value)
		// and ignore pure re-confirmations that introduce no new/changed values
		// when watched values exist.
		if !pureQuestion && len(reasons) == 0 {
			hasNewValue := len(watchedValues) == 0
			for tv := range turnValSet {
				if !watchedValues[tv] {
					hasNewValue = true
					break
				}
			}
			if hasEntityMatch && hasNewValue {
				reasons = append(reasons, fmt.Sprintf("new turn %s updates watched entity with values (%s)",
					newTurn.ID, strings.Join(turnVals[:min(4, len(turnVals))], ", ")))
			} else if totalTerms > 0 && hasNewValue {
				needTerms := min(2, totalTerms)
				if matchedTerms >= needTerms && (matchedTerms >= 2 || len(turnVals) > 0) {
					reasons = append(reasons, fmt.Sprintf("new turn %s matches %d/%d watched terms (values: %s)",
						newTurn.ID, matchedTerms, totalTerms, strings.Join(turnVals[:min(4, len(turnVals))], ", ")))
				}
			}
		}
		if len(reasons) == 0 {
			continue
		}
		already := false
		for _, tid := range r.StaleTurns {
			if tid == newTurn.ID {
				already = true
				break
			}
		}
		if !already {
			r.StaleTurns = append(r.StaleTurns, newTurn.ID)
		}
		r.Status = "stale"
		r.StaleReason = strings.Join(reasons, "; ")
		r.Updated = time.Now().UTC().Truncate(time.Second)
		if err := e.S.PutReceipt(r); err != nil {
			return alerts, err
		}
		e.writeReceiptArtifact(r)
		alerts = append(alerts, StaleAlert{
			ReceiptID:   r.ID,
			Question:    r.Question,
			TriggerTurn: newTurn.ID,
			Reason:      r.StaleReason,
			MatchedKeys: matchedKeys,
		})
	}
	return alerts, nil
}

// OpenReceiptEvidence rechecks one recorded citation and returns its exact span.
func (e *Engine) OpenReceiptEvidence(receiptID string, index int) (string, error) {
	if e.S == nil {
		return "", fs.ErrNotExist
	}
	r, ok, err := e.S.GetReceipt(receiptID)
	if err != nil {
		return "", err
	}
	if !ok || index < 0 || index >= len(r.Evidence) {
		return "", fs.ErrNotExist
	}
	return e.verifyReceiptEvidence(r.Evidence[index])
}

func (e *Engine) verifyReceiptEvidence(ev store.ReceiptEvidence) (string, error) {
	t, err := e.V.Turn(ev.Turn)
	if err != nil {
		return "", fmt.Errorf("%s unreadable: %w", ev.Turn, err)
	}
	anc := vault.EvidenceAnchor{Turn: ev.Turn, BodySHA: ev.BodySHA, Start: ev.Start, End: ev.End, Seg: ev.Seg, AtomRef: ev.AtomRef}
	txt, ok := vault.VerifyAnchor(t.Body, t.BodySHA, anc)
	if !ok || ev.BodySHA == "" || ev.BodySHA != t.BodySHA {
		return "", fmt.Errorf("anchor %s[%d:%d] failed SHA/range verification", ev.Turn, ev.Start, ev.End)
	}
	quote := strings.Join(strings.Fields(ev.Quote), " ")
	// Existing receipts may store the 180-rune display excerpt, including its ellipsis.
	if quote != "" && !strings.Contains(strings.Join(strings.Fields(txt), " "), quote) && quote != oneLine(txt, 180) {
		return "", fmt.Errorf("anchor %s[%d:%d] does not contain the recorded quote", ev.Turn, ev.Start, ev.End)
	}
	return txt, nil
}

// verifyDiskSnapshotRoot recomputes the cx-snapshot/v1 SHA-256 root directly
// from verified on-disk turn files <= maxSeq (0 = all) so tampering any turn
// file in 1..SnapshotSeq fails SnapshotMatch even before state.db is reindexed.
func (e *Engine) verifyDiskSnapshotRoot(maxSeq int) (int, string, error) {
	ids := e.V.TurnIDs()
	h := sha256.New()
	h.Write([]byte("cx-snapshot/v1\x00"))
	var buf [8]byte
	lastSeq := 0
	for _, id := range ids {
		sq, ok := vault.TurnSeq(id)
		if !ok {
			continue
		}
		if maxSeq > 0 && sq > maxSeq {
			break
		}
		t, err := e.V.Turn(id)
		if err != nil {
			return lastSeq, "", fmt.Errorf("turn %s failed on-disk SHA-256 verification: %w", id, err)
		}
		lastSeq = t.Seq
		binary.LittleEndian.PutUint64(buf[:], uint64(t.Seq))
		h.Write(buf[:])
		h.Write([]byte(t.BodySHA))
		h.Write([]byte{0})
	}
	return lastSeq, hex.EncodeToString(h.Sum(nil)), nil
}

// DiffReceiptSince verifies original evidence against the vault and returns
// recorded triggers and related post-snapshot search hits without a model.
func (e *Engine) DiffReceiptSince(receiptID string) (ReceiptDiff, error) {
	r, ok, err := e.S.GetReceipt(receiptID)
	if err != nil {
		return ReceiptDiff{}, err
	}
	if !ok {
		return ReceiptDiff{}, fmt.Errorf("receipt %q not found", receiptID)
	}
	d := ReceiptDiff{Receipt: r, OriginalVerified: true}
	// Verify historical snapshot root directly against verified on-disk turn files
	// up to SnapshotSeq (as well as SQLite turn_meta) so on-disk edits to ANY turn
	// in 1..SnapshotSeq are caught even when state.db still holds cached SHAs.
	_, diskRoot, diskErr := e.verifyDiskSnapshotRoot(r.SnapshotSeq)
	_, metaRoot, metaErr := e.S.SnapshotRoot(r.SnapshotSeq)
	switch {
	case diskErr != nil:
		d.VerificationNotes = append(d.VerificationNotes, diskErr.Error())
	case metaErr == nil && diskRoot == r.SnapshotRoot && metaRoot == r.SnapshotRoot:
		d.SnapshotMatch = true
	default:
		d.VerificationNotes = append(d.VerificationNotes, "snapshot root differs from recorded receipt root")
	}
	// Verify every recorded evidence anchor byte-for-byte on disk.
	for i, ev := range r.Evidence {
		txt, err := e.verifyReceiptEvidence(ev)
		if err != nil {
			d.OriginalVerified = false
			d.VerificationNotes = append(d.VerificationNotes, err.Error())
			continue
		}
		preview := oneLine(txt, 140)
		d.VerifiedQuotes = append(d.VerifiedQuotes, fmt.Sprintf("%s [%d:%d]: %s", ev.Turn, ev.Start, ev.End, preview))
		d.VerifiedSpans = append(d.VerifiedSpans, ReceiptSpan{Index: i, Turn: ev.Turn,
			BodySHA: ev.BodySHA, Start: ev.Start, End: ev.End, Preview: preview})
	}
	d.CurrentSeq, d.CurrentRoot, _ = e.S.SnapshotRoot(0)
	// Collect delta turns after r.SnapshotSeq (respecting historical AsOfSeq).
	if r.AsOfSeq == 0 && d.CurrentSeq > r.SnapshotSeq {
		wantIDs := map[string]bool{}
		for _, tid := range r.StaleTurns {
			wantIDs[tid] = true
		}
		// Also include any post-snapshot turns matching the question's watched terms.
		var qTerms []string
		for _, p := range r.Predicates {
			if p.Kind == "term" || p.Kind == "absence" {
				qTerms = append(qTerms, p.Key)
			}
		}
		if len(qTerms) > 0 {
			if hits, herr := e.S.SearchE(strings.Join(qTerms, " "), 20, vault.TypeTurn); herr == nil {
				for _, h := range hits {
					if seq, ok := vault.TurnSeq(h.ID); ok && seq > r.SnapshotSeq {
						wantIDs[h.ID] = true
					}
				}
			}
		}
		ids := make([]string, 0, len(wantIDs))
		for id := range wantIDs {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			t, err := e.V.Turn(id)
			if err != nil {
				d.VerificationNotes = append(d.VerificationNotes, fmt.Sprintf("later record %s unreadable: %v", id, err))
				continue
			}
			d.DeltaTurns = append(d.DeltaTurns, t)
		}
	}
	return d, nil
}

// PinReceiptEvidence selects up to limit top-ranked paragraph atoms strictly at
// or before maxSeq (0 = all) and records byte-verified SHA-256 ReceiptEvidence
// anchors for offline or CLI receipt creation (`cx watch -offline`).
func (e *Engine) PinReceiptEvidence(question string, maxSeq, limit int) []store.ReceiptEvidence {
	if maxSeq < 0 {
		return nil
	}
	if limit <= 0 {
		limit = 4
	}
	turns, err := e.V.Turns()
	if err != nil || len(turns) == 0 {
		return nil
	}
	turnBySeq := make(map[int]vault.Turn, len(turns))
	for _, t := range turns {
		turnBySeq[t.Seq] = t
	}
	beforeSeq := 0
	if maxSeq > 0 {
		beforeSeq = maxSeq + 1
	}
	seenRef := map[string]bool{}
	var evs []store.ReceiptEvidence
	addAtomEv := func(t vault.Turn, a vault.Atom) {
		ref := a.ID()
		if seenRef[ref] {
			return
		}
		seenRef[ref] = true
		evs = append(evs, store.ReceiptEvidence{
			Turn:    t.ID,
			BodySHA: t.BodySHA,
			Start:   a.Start,
			End:     a.End,
			Seg:     vault.AtomSeg,
			AtomRef: ref,
			Quote:   oneLine(a.Text(t.Body), 180),
		})
	}
	ranked := packet.RankAtoms(turns, e.S, question, beforeSeq, limit)
	for _, r := range ranked {
		addAtomEv(r.Turn, r.Atom)
	}
	// If any ranked atom references a key whose active value at maxSeq lives in
	// a later (or zero-overlap) turn, co-pin that active key_history atom too!
	if e.S != nil {
		seenKey := map[string]bool{}
		for _, r := range ranked {
			for _, rk := range store.ExtractReferencedKeys(r.Atom.Text(r.Turn.Body)) {
				if seenKey[rk.Key] {
					continue
				}
				seenKey[rk.Key] = true
				hist, kerr := e.S.QueryKeyHistory(rk.Key, maxSeq)
				if kerr != nil || len(hist) == 0 {
					continue
				}
				latest := hist[len(hist)-1]
				if latest.ValidUntilSeq != 0 || (maxSeq > 0 && latest.TurnSeq > maxSeq) {
					continue
				}
				negatedAfter := false
				for _, t := range turns {
					if t.Seq <= latest.TurnSeq || (maxSeq > 0 && t.Seq > maxSeq) {
						continue
					}
					for _, refK := range store.ExtractReferencedKeys(t.Body) {
						if refK.Key == latest.Key && refK.Negated && strings.EqualFold(refK.RawValue, latest.RawValue) {
							negatedAfter = true
							break
						}
					}
					if negatedAfter {
						break
					}
				}
				if negatedAfter {
					continue
				}
				if upT, ok := turnBySeq[latest.TurnSeq]; ok {
					atoms := packet.AtomsOf(upT)
					if len(atoms) > 0 {
						ak := min(max(1, latest.AtomK), len(atoms))
						addAtomEv(upT, atoms[ak-1])
					}
				}
			}
		}
	}
	if len(evs) > limit+2 {
		evs = evs[:limit+2]
	}
	return evs
}

// WatchQuestion answers a question (live or as-of a historical seq) and binds
// a durable Query Receipt so future turns automatically flag staleness.
// When asOfSeq > 0, the model call itself executes against a snapshot-isolated
// focus at asOfSeq+1 without reading or appending turns after asOfSeq.
func (e *Engine) WatchQuestion(ctx context.Context, question string, asOfSeq int, absenceKeys []string) (store.Receipt, Reply, error) {
	if asOfSeq < 0 {
		return store.Receipt{}, Reply{}, fmt.Errorf("watch: -as-of sequence must be >= 0 (got %d)", asOfSeq)
	}
	var extraPreds []store.ReceiptPredicate
	for _, ak := range absenceKeys {
		extraPreds = append(extraPreds, store.ReceiptPredicate{Kind: "absence", Key: ak, Value: "absent at watch time"})
	}
	if asOfSeq > 0 {
		if strings.TrimSpace(question) == "" {
			return store.Receipt{}, Reply{}, fmt.Errorf("empty message")
		}
		focus := e.nextTurnAsOf(question, asOfSeq)
		o, err := e.respond(ctx, focus)
		rep := Reply{
			User:      focus,
			Assistant: vault.Turn{Role: vault.RoleAssistant, Author: o.Author, Run: o.RunID, Body: o.Answer, BodySHA: vault.SHA(o.Answer)},
			Status:    o.Status,
			Runs:      o.Runs,
		}
		if err != nil {
			return store.Receipt{}, rep, err
		}
		cutoff := max(1, focus.Seq-1)
		evs := e.PinReceiptEvidence(question, cutoff, 4)
		rcpt, err := e.CreateReceipt(question, "", o.Answer, cutoff, evs, extraPreds, "", "")
		return rcpt, rep, err
	}
	rep, err := e.Ask(ctx, question)
	if err != nil {
		return store.Receipt{}, rep, err
	}
	cutoff := rep.User.Seq - 1
	evs := e.PinReceiptEvidence(question, cutoff, 4)
	rcpt, err := e.CreateReceipt(question, rep.Assistant.ID, rep.Assistant.Body, 0, evs, extraPreds, "", "")
	return rcpt, rep, err
}

// RefreshReceipt updates a stale receipt: it feeds a fresh model call only the
// prior verified receipt (original answer + verified evidence) plus the delta
// turns that arrived after the receipt's snapshot, keeping context constant as
// the archive grows. Chains a new revision receipt and supersedes the old one.
func (e *Engine) RefreshReceipt(ctx context.Context, receiptID string) (store.Receipt, outcome, error) {
	diff, err := e.DiffReceiptSince(receiptID)
	if err != nil {
		return store.Receipt{}, outcome{}, err
	}
	old := diff.Receipt
	if old.AsOfSeq > 0 {
		return old, outcome{}, fmt.Errorf("receipt %s is pinned to historical cutoff seq %d and does not refresh", old.ID, old.AsOfSeq)
	}
	var deltaText strings.Builder
	fmt.Fprintf(&deltaText, "Prior recorded answer (snapshot seq %d, root %s):\n%s\n\nVerified original evidence excerpts:\n",
		old.SnapshotSeq, short(old.SnapshotRoot), old.AnswerText)
	for _, q := range diff.VerifiedQuotes {
		fmt.Fprintf(&deltaText, "- %s\n", q)
	}
	if old.UnresolvedScope != "" {
		fmt.Fprintf(&deltaText, "\nPrior unresolved scope: %s\n", old.UnresolvedScope)
	}
	fmt.Fprintf(&deltaText, "\nStaleness trigger: %s\n", old.StaleReason)
	if len(diff.DeltaTurns) == 0 {
		deltaText.WriteString("\nNo new turns matched since snapshot.\n")
	} else {
		deltaText.WriteString("\nNew verbatim turns since snapshot:\n")
		for _, dt := range diff.DeltaTurns {
			fmt.Fprintf(&deltaText, "\n### %s\n\n%s\n", packet.TurnHeader(dt), dt.Body)
		}
	}

	focus := e.nextTurn(old.Question)
	deltaItem := packet.Item{
		Key:    packet.KeyExtra,
		ID:     "receipt-delta",
		Seq:    1,
		Header: fmt.Sprintf("Delta resume for receipt %s (rev %d -> %d)", old.ID, old.SnapshotSeq, diff.CurrentSeq),
		Text:   deltaText.String(),
	}
	spec := callSpec{
		Kind:      packet.KindRespond,
		Role:      config.RoleResponder,
		Focus:     focus,
		NoHistory: true,
		Extra:     []packet.Item{deltaItem},
		Instructions: func(id string) string {
			return fmt.Sprintf(`You are resuming a previously answered question after new records arrived in the archive.
The prior recorded answer, its verified evidence excerpts, and exact later turns are under "Supplied records".
State clearly whether the answer changed, what exact new turn/statement changed it (or why the prior answer still stands), and note any remaining unresolved scope.
If you need an earlier turn not shown here, return status needs_recall with recall_ids, recall_queries, or recall_ops.
Status completed with the updated reply in `+"`answer`"+`. Set run_id to "%s". Fill every field you do not use with an empty string or an empty array.`, id)
		},
	}
	o, err := e.runToCompletion(ctx, spec)
	if err != nil {
		return store.Receipt{}, o, err
	}
	newEvs := append([]store.ReceiptEvidence{}, old.Evidence...)
	for _, dt := range diff.DeltaTurns {
		newEvs = append(newEvs, store.ReceiptEvidence{
			Turn:    dt.ID,
			BodySHA: dt.BodySHA,
			Start:   0,
			End:     len(dt.Body),
			Seg:     vault.AtomSeg,
			AtomRef: dt.ID,
			Quote:   oneLine(dt.Body, 180),
		})
	}
	updated, err := e.CreateReceipt(old.Question, "", o.Answer, 0, newEvs, old.Predicates, old.UnresolvedScope, old.ID)
	if err != nil {
		return store.Receipt{}, o, err
	}
	old.Status = "superseded"
	old.Updated = time.Now().UTC().Truncate(time.Second)
	_ = e.S.PutReceipt(old)
	e.writeReceiptArtifact(old)
	return updated, o, nil
}
