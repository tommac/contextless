package store

import (
	"database/sql"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

// Incremental bitemporal key-value materialized views and rare-key co-occurrence
// hubs over the append-only conversation archive (DBSP / Gupta-Mumick style
// monotone view maintenance + EdgeMem/SPRIG rare-band bipartite PPR bridges).
//
// Zero LLM calls and zero embeddings: every row is a deterministic pure
// function of the immutable turn sequence, so Reindex and incremental append
// produce bit-for-bit identical views.

// KeyAssertion is one deterministic key=value assignment extracted from a turn atom.
type KeyAssertion struct {
	Key      string `json:"key"`
	TurnSeq  int    `json:"turn_seq"`
	AtomK    int    `json:"atom_k"`
	RawValue string `json:"raw_value"`
	Quote    string `json:"quote"`
}

// ReferencedKey records a key=value mention in prose (either affirmative or
// negated, such as "never set X=999") so packet selection and Delta-Guard can
// bridge a negated caution to a zero-overlap active assertion in key_history.
type ReferencedKey struct {
	Key      string `json:"key"`
	RawValue string `json:"raw_value"`
	Negated  bool   `json:"negated"`
}

// KeyStateRow is one bitemporal validity-interval row in key_history.
type KeyStateRow struct {
	Key             string `json:"key"`
	TurnSeq         int    `json:"turn_seq"`
	AtomK           int    `json:"atom_k"`
	RawValue        string `json:"raw_value"`
	ValidFromSeq    int    `json:"valid_from_seq"`
	ValidUntilSeq   int    `json:"valid_until_seq"`   // 0 = currently active
	SupersededBySeq int    `json:"superseded_by_seq"` // 0 = not superseded
	Quote           string `json:"quote,omitempty"`
}

// RareKeyRow links an identifier or rare entity token to a turn atom.
type RareKeyRow struct {
	Token   string
	TurnSeq int
	AtomK   int
}

// BridgeHit is a 2-hop unseen turn discovered via bipartite Personalized
// PageRank over rare co-occurring keys (2 <= df <= 12).
type BridgeHit struct {
	TurnSeq int      `json:"turn_seq"`
	Score   float64  `json:"score"`
	ViaKeys []string `json:"via_keys"`
}

var (
	// Matches `key = value`, `X=128`, `--key=value`, or config-like `key: value` tokens.
	kvEqRe    = regexp.MustCompile(`(?:^|[\s({\["'` + "`" + `,;-])([A-Za-z](?:[A-Za-z0-9_.-]{0,41}))\s*=\s*([^\s,;)\]}\"'` + "`" + `]{1,72})`)
	kvColonRe = regexp.MustCompile(`(?m)^\s*[-*]?\s*([A-Za-z][A-Za-z0-9_.-]{1,42})\s*:\s*([A-Za-z0-9_./:@+-]{1,72})\s*$`)
	identRe   = regexp.MustCompile(`[A-Za-z0-9_./:-]{3,64}`)
)

var kvKeyStop = map[string]bool{
	"http": true, "https": true, "mailto": true, "file": true, "note": true,
	"example": true, "summary": true, "question": true, "answer": true,
	"status": true, "type": true, "role": true, "the": true, "and": true,
	"for": true, "with": true, "from": true, "this": true, "that": true,
	"true": true, "false": true, "todo": true, "fixme": true,
}

func cleanKVKey(k string) (string, bool) {
	return cleanKVKeyMin(k, 1)
}

func cleanKVKeyMin(k string, minLen int) (string, bool) {
	k = strings.TrimLeft(k, "-")
	k = strings.ToLower(strings.TrimSpace(k))
	if minLen < 1 {
		minLen = 1
	}
	if len(k) < minLen || len(k) > 42 || kvKeyStop[k] {
		return "", false
	}
	for _, r := range k {
		if !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '.' || r == '-') {
			return "", false
		}
	}
	return k, true
}

func cleanKVVal(v string) (string, bool) {
	v = strings.TrimSpace(strings.TrimRight(v, ".,;:!?)"))
	v = strings.Trim(v, `"'`+"`")
	if v == "" || len(v) > 72 {
		return "", false
	}
	// Reject comparison operators (`a == b` matched as `= b` or empty).
	if strings.HasPrefix(v, "=") {
		return "", false
	}
	return v, true
}

var (
	negationCueRe         = regexp.MustCompile(`(?i)\b(do\s+not|don't|dont|never|avoid|without|instead\s+of|not|forbid\w*|prohibit\w*|reject\w*|disallow\w*)\b`)
	affirmativeResetRe    = regexp.MustCompile(`(?i),\s*(?:(?:we\s+|please\s+|always\s+|now\s+)?(?:set|use|used|using|configure\w*|keep\w*|apply|applied|update\w*|switch\w*|rais\w*|lower\w*|assign\w*|adopt\w*|lock\w*|pin\w*|enable\w*|choose|chose)\b)`)
	postPredicateNegateRe = regexp.MustCompile(`(?i)^\s*(?:(?:is|was|are|were|must\s+be|should\s+be|cannot\s+be|can't\s+be)\s+(?:not\b|never\b|forbid\w*|disallow\w*|prohibit\w*|reject\w*)|(?:must|should|can|may)\s+(?:not|never)\b|\(\s*(?:do\s+not|don't|dont|never|avoid|forbid\w*|prohibit\w*|disallow\w*|reject\w*)\b)`)
)

// isNegatedAssertion checks the local clause preceding keyStart AND any immediate
// post-predicate negation following valEnd ("do not use pool_size=999",
// "instead of X=999, set X=128", "X=999 is forbidden").
func isNegatedAssertion(line string, keyStart, valEnd int) bool {
	if valEnd >= 0 && valEnd < len(line) {
		if postPredicateNegateRe.MatchString(line[valEnd:]) {
			return true
		}
	}
	if keyStart <= 0 {
		return false
	}
	if keyStart > len(line) {
		keyStart = len(line)
	}
	prefix := line[:keyStart]
	// Restrict to the local clause after the last sentence/contrast separator.
	for _, sep := range []string{"; ", ". ", " — ", " -- ", " - ", " but ", " however ", " whereas ", " while "} {
		if idx := strings.LastIndex(strings.ToLower(prefix), sep); idx >= 0 {
			prefix = prefix[idx+len(sep):]
		}
	}
	// Reset polarity after a comma-introduced affirmative directive
	// ("Never set X=999, set X=128", "Instead of X=999, use X=128",
	// "Do not use X=999, instead set X=128") while keeping coordinate
	// negated lists ("Never set X=999, Y=888, or Z=777") negated.
	if matches := affirmativeResetRe.FindAllStringIndex(prefix, -1); len(matches) > 0 {
		last := matches[len(matches)-1]
		prefix = prefix[last[0]+1:]
	}
	lowPrefix := strings.ToLower(prefix)
	if idx := strings.LastIndex(lowPrefix, ", instead"); idx >= 0 {
		after := strings.TrimSpace(lowPrefix[idx+len(", instead"):])
		if after != "of" && !strings.HasPrefix(after, "of ") {
			prefix = prefix[idx+len(", instead"):]
		}
	}
	if len(prefix) > 120 {
		prefix = prefix[len(prefix)-120:]
	}
	return negationCueRe.MatchString(prefix)
}

var numberedBulletRe = regexp.MustCompile(`^\d+[.)]\s+`)

func isCodeFenceMarker(trimmed string) bool {
	return strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~")
}

func isBulletOrIndentedLine(rawLine, trimmed string) bool {
	if strings.HasPrefix(rawLine, " ") || strings.HasPrefix(rawLine, "\t") {
		return true
	}
	return strings.HasPrefix(trimmed, "- ") || strings.HasPrefix(trimmed, "* ") || strings.HasPrefix(trimmed, "+ ") || numberedBulletRe.MatchString(trimmed)
}

// negatedBlockLines returns a per-line boolean slice marking lines that sit
// inside a fenced code block or bullet/indented list introduced by a negated
// header line (e.g. "Do NOT apply the snippet below:\n```\nX=999\n```").
func negatedBlockLines(lines []string) []bool {
	flags := make([]bool, len(lines))
	inFence := false
	fenceNegated := false
	listNegated := false
	prevHeaderNegated := false

	for i, ln := range lines {
		trimmed := strings.TrimSpace(ln)
		if isCodeFenceMarker(trimmed) {
			if !inFence {
				inFence = true
				fenceNegated = prevHeaderNegated || listNegated
				flags[i] = fenceNegated
			} else {
				flags[i] = fenceNegated
				inFence = false
				fenceNegated = false
				listNegated = false
				prevHeaderNegated = false
			}
			continue
		}
		if inFence {
			flags[i] = fenceNegated
			continue
		}
		if trimmed == "" {
			listNegated = false
			continue
		}
		if listNegated {
			if isBulletOrIndentedLine(ln, trimmed) {
				flags[i] = true
				continue
			}
			listNegated = false
		}
		// Check whether this prose header introduces a negated block/fence.
		isKVLine := kvEqRe.MatchString(ln) || kvColonRe.MatchString(ln)
		headerNeg := !strings.HasSuffix(trimmed, "?") && !isKVLine && isNegatedAssertion(trimmed, len(trimmed), len(trimmed))
		prevHeaderNegated = headerNeg
		if strings.HasSuffix(trimmed, ":") {
			listNegated = headerNeg
		}
	}
	return flags
}

// StripNegatedClauses removes sentences/clauses carrying explicit negation cues
// so cautionary reminders ("Remember: never set pool_size=999") do not surface
// prohibited values as new factual updates during receipt staleness checks.
func StripNegatedClauses(text string) string {
	var kept []string
	lines := strings.Split(text, "\n")
	blockNeg := negatedBlockLines(lines)
	for i, ln := range lines {
		if blockNeg[i] {
			continue
		}
		s := strings.TrimSpace(ln)
		if s == "" || strings.HasSuffix(s, "?") || isCodeFenceMarker(s) {
			continue
		}
		for _, cl := range strings.FieldsFunc(s, func(r rune) bool { return r == ';' || r == '.' }) {
			c := strings.TrimSpace(cl)
			if c == "" {
				continue
			}
			// Split contrastive subclauses ("never set X=999, set X=128") if present.
			if matches := affirmativeResetRe.FindAllStringIndex(c, -1); len(matches) > 0 {
				first := c[:matches[0][0]]
				rest := strings.TrimSpace(c[matches[0][0]+1:])
				if !negationCueRe.MatchString(first) && !postPredicateNegateRe.MatchString(first) {
					kept = append(kept, first)
				}
				if !negationCueRe.MatchString(rest) {
					kept = append(kept, rest)
				}
				continue
			}
			if idx := strings.Index(strings.ToLower(c), " instead of "); idx > 0 {
				left := strings.TrimSpace(c[:idx])
				if !negationCueRe.MatchString(left) {
					kept = append(kept, left)
				}
				continue
			}
			if negationCueRe.MatchString(c) {
				continue
			}
			kept = append(kept, c)
		}
	}
	return strings.Join(kept, "\n")
}

// ExtractReferencedKeys returns all structured key=value / key: value mentions
// in text (excluding interrogative lines), tagging each as affirmative or
// negated. If the same key is both negated ("never set X=999") and affirmed
// ("set X=128") in the same text, the affirmative assertion wins.
func ExtractReferencedKeys(text string) []ReferencedKey {
	var out []ReferencedKey
	seen := map[string]int{}
	record := func(k, v string, neg bool) {
		row := ReferencedKey{Key: k, RawValue: v, Negated: neg}
		if idx, exists := seen[k]; exists {
			// Never let a later negated warning clobber an affirmative assignment in the same atom.
			if !neg || out[idx].Negated {
				out[idx] = row
			}
			return
		}
		seen[k] = len(out)
		out = append(out, row)
	}

	lines := strings.Split(text, "\n")
	blockNeg := negatedBlockLines(lines)
	for i, ln := range lines {
		one := strings.TrimSpace(ln)
		if one == "" || strings.HasSuffix(one, "?") || isCodeFenceMarker(one) {
			continue
		}
		sanitized := strings.ReplaceAll(ln, "==", "  ")
		sanitized = strings.ReplaceAll(sanitized, "!=", "  ")
		sanitized = strings.ReplaceAll(sanitized, "<=", "  ")
		sanitized = strings.ReplaceAll(sanitized, ">=", "  ")
		for _, idxPair := range kvEqRe.FindAllStringSubmatchIndex(sanitized, -1) {
			k, okK := cleanKVKeyMin(sanitized[idxPair[2]:idxPair[3]], 1)
			v, okV := cleanKVVal(sanitized[idxPair[4]:idxPair[5]])
			if !okK || !okV {
				continue
			}
			neg := blockNeg[i] || isNegatedAssertion(sanitized, idxPair[2], idxPair[5])
			record(k, v, neg)
		}
		for _, idxPair := range kvColonRe.FindAllStringSubmatchIndex(ln, -1) {
			fullMatch := ln[idxPair[0]:idxPair[1]]
			if strings.HasSuffix(strings.TrimSpace(fullMatch), "?") {
				continue
			}
			k, okK := cleanKVKeyMin(ln[idxPair[2]:idxPair[3]], 2)
			v, okV := cleanKVVal(ln[idxPair[4]:idxPair[5]])
			if !okK || !okV {
				continue
			}
			neg := blockNeg[i] || isNegatedAssertion(ln, idxPair[2], idxPair[5])
			record(k, v, neg)
		}
	}
	return out
}

// ExtractKeyAssertions deterministically extracts structured key/value
// assertions (`pool_size=20`, `X=128`, `--port=5432`, YAML/bullet `timeout: 45s`)
// from one atom's verbatim text without any model call, filtering out questions
// and negated/prohibited values.
func ExtractKeyAssertions(turnSeq, atomK int, text string) []KeyAssertion {
	var out []KeyAssertion
	seen := map[string]int{} // key -> index in out (last assertion in atom wins)
	lines := strings.Split(text, "\n")
	blockNeg := negatedBlockLines(lines)
	for i, ln := range lines {
		if blockNeg[i] {
			continue
		}
		one := strings.TrimSpace(ln)
		// Skip empty lines and interrogative questions ("What if pool_size=999?").
		if one == "" || strings.HasSuffix(one, "?") || isCodeFenceMarker(one) {
			continue
		}
		if len(one) > 160 {
			one = one[:160]
		}
		// Skip equality comparisons (`==`, `!=`, `<=`, `>=`).
		sanitized := strings.ReplaceAll(ln, "==", "  ")
		sanitized = strings.ReplaceAll(sanitized, "!=", "  ")
		sanitized = strings.ReplaceAll(sanitized, "<=", "  ")
		sanitized = strings.ReplaceAll(sanitized, ">=", "  ")
		for _, idxPair := range kvEqRe.FindAllStringSubmatchIndex(sanitized, -1) {
			if isNegatedAssertion(sanitized, idxPair[2], idxPair[5]) {
				continue
			}
			k, okK := cleanKVKeyMin(sanitized[idxPair[2]:idxPair[3]], 1)
			v, okV := cleanKVVal(sanitized[idxPair[4]:idxPair[5]])
			if !okK || !okV {
				continue
			}
			row := KeyAssertion{Key: k, TurnSeq: turnSeq, AtomK: atomK, RawValue: v, Quote: one}
			if idx, exists := seen[k]; exists {
				out[idx] = row
			} else {
				seen[k] = len(out)
				out = append(out, row)
			}
		}
	}
	for i, ln := range lines {
		if blockNeg[i] {
			continue
		}
		for _, idxPair := range kvColonRe.FindAllStringSubmatchIndex(ln, -1) {
			fullMatch := ln[idxPair[0]:idxPair[1]]
			if strings.HasSuffix(strings.TrimSpace(fullMatch), "?") || isNegatedAssertion(ln, idxPair[2], idxPair[5]) {
				continue
			}
			k, okK := cleanKVKeyMin(ln[idxPair[2]:idxPair[3]], 2)
			v, okV := cleanKVVal(ln[idxPair[4]:idxPair[5]])
			if !okK || !okV {
				continue
			}
			row := KeyAssertion{Key: k, TurnSeq: turnSeq, AtomK: atomK, RawValue: v, Quote: strings.TrimSpace(fullMatch)}
			if idx, exists := seen[k]; exists {
				out[idx] = row
			} else {
				seen[k] = len(out)
				out = append(out, row)
			}
		}
	}
	return out
}

// ExtractRareTokens extracts technical identifiers, ticket codes, paths,
// version strings, and mid-sentence proper nouns for rare-key co-occurrence
// bridge discovery (EdgeMem / SPRIG).
func ExtractRareTokens(turnSeq, atomK int, text string) []RareKeyRow {
	seen := map[string]bool{}
	var out []RareKeyRow
	for _, raw := range identRe.FindAllString(text, -1) {
		tok := strings.Trim(raw, ".,:;-_/")
		if len(tok) < 3 || len(tok) > 48 {
			continue
		}
		hasDigit, hasUpper, hasLower, hasSep := false, false, false, false
		for i, r := range tok {
			switch {
			case unicode.IsDigit(r):
				hasDigit = true
			case unicode.IsUpper(r):
				if i > 0 {
					hasUpper = true
				}
			case unicode.IsLower(r):
				hasLower = true
			case r == '_' || r == '/' || r == '-':
				hasSep = true
			}
		}
		// Keep structured identifiers (digits, snake/path/kebab, camelCase).
		if !(hasDigit || hasSep || (hasUpper && hasLower)) {
			continue
		}
		norm := strings.ToLower(tok)
		if kvKeyStop[norm] || seen[norm] {
			continue
		}
		seen[norm] = true
		out = append(out, RareKeyRow{Token: norm, TurnSeq: turnSeq, AtomK: atomK})
	}
	return out
}

// ApplyTurnViews incrementally updates key_history and rare_keys in one transaction.
func (s *Store) ApplyTurnViews(assertions []KeyAssertion, rare []RareKeyRow) error {
	if (len(assertions) == 0 && len(rare) == 0) || s.ReadOnly {
		return nil
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := applyTurnViewsTx(tx, assertions, rare); err != nil {
		return err
	}
	return tx.Commit()
}

// applyTurnViewsTx updates key_history and rare_keys inside tx with full
// order-independence: even if an older turn is re-carded or re-indexed after a
// newer turn, rebuildKeyTimelineTx recomputes exact Snodgrass coalesced
// validity intervals in chronological (turn_seq ASC, atom_k ASC) order so an
// older turn can never reopen a superseded value.
func applyTurnViewsTx(tx *sql.Tx, assertions []KeyAssertion, rare []RareKeyRow) error {
	if len(assertions) > 0 {
		touchedKeys := map[string]bool{}
		seenTurn := map[int]bool{}
		for _, a := range assertions {
			touchedKeys[a.Key] = true
			if !seenTurn[a.TurnSeq] {
				seenTurn[a.TurnSeq] = true
				rows, err := tx.Query(`SELECT DISTINCT key FROM key_history WHERE turn_seq=?`, a.TurnSeq)
				if err == nil {
					for rows.Next() {
						var oldK string
						if rows.Scan(&oldK) == nil && oldK != "" {
							touchedKeys[oldK] = true
						}
					}
					rows.Close()
				}
				if _, err := tx.Exec(`DELETE FROM key_history WHERE turn_seq=?`, a.TurnSeq); err != nil {
					return err
				}
			}
		}
		for _, a := range assertions {
			if _, err := tx.Exec(`INSERT OR REPLACE INTO key_history
				(key, turn_seq, atom_k, raw_value, valid_from_seq, valid_until_seq, superseded_by_seq, quote)
				VALUES(?,?,?,?,?,0,0,?)`,
				a.Key, a.TurnSeq, a.AtomK, a.RawValue, a.TurnSeq, a.Quote); err != nil {
				return err
			}
		}
		for k := range touchedKeys {
			if err := rebuildKeyTimelineTx(tx, k); err != nil {
				return err
			}
		}
	}
	if len(rare) > 0 {
		seenTurn := map[int]bool{}
		for _, r := range rare {
			if !seenTurn[r.TurnSeq] {
				seenTurn[r.TurnSeq] = true
				if _, err := tx.Exec(`DELETE FROM rare_keys WHERE turn_seq=?`, r.TurnSeq); err != nil {
					return err
				}
			}
		}
		stmt, err := tx.Prepare(`INSERT OR IGNORE INTO rare_keys(token, turn_seq, atom_k) VALUES(?,?,?)`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for _, r := range rare {
			if _, err := stmt.Exec(r.Token, r.TurnSeq, r.AtomK); err != nil {
				return err
			}
		}
	}
	return nil
}

func rebuildKeyTimelineTx(tx *sql.Tx, key string) error {
	rows, err := tx.Query(`SELECT turn_seq, atom_k, raw_value, quote
		FROM key_history WHERE key=? ORDER BY turn_seq ASC, atom_k ASC`, key)
	if err != nil {
		return err
	}
	var raw []KeyStateRow
	for rows.Next() {
		var r KeyStateRow
		r.Key = key
		if err := rows.Scan(&r.TurnSeq, &r.AtomK, &r.RawValue, &r.Quote); err != nil {
			rows.Close()
			return err
		}
		raw = append(raw, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM key_history WHERE key=?`, key); err != nil {
		return err
	}
	if len(raw) == 0 {
		return nil
	}
	// Snodgrass value-equivalent interval coalescing in chronological order.
	var coalesced []KeyStateRow
	for _, r := range raw {
		if len(coalesced) > 0 && strings.EqualFold(coalesced[len(coalesced)-1].RawValue, r.RawValue) {
			continue
		}
		r.ValidFromSeq = r.TurnSeq
		r.ValidUntilSeq = 0
		r.SupersededBySeq = 0
		coalesced = append(coalesced, r)
	}
	for i := 0; i+1 < len(coalesced); i++ {
		nextSeq := coalesced[i+1].TurnSeq
		coalesced[i].ValidUntilSeq = max(coalesced[i].ValidFromSeq, nextSeq-1)
		coalesced[i].SupersededBySeq = nextSeq
	}
	for _, c := range coalesced {
		if _, err := tx.Exec(`INSERT INTO key_history
			(key, turn_seq, atom_k, raw_value, valid_from_seq, valid_until_seq, superseded_by_seq, quote)
			VALUES(?,?,?,?,?,?,?,?)`,
			c.Key, c.TurnSeq, c.AtomK, c.RawValue, c.ValidFromSeq, c.ValidUntilSeq, c.SupersededBySeq, c.Quote); err != nil {
			return err
		}
	}
	return nil
}

// QueryKeyHistory returns the full chronological evolution of key (or its
// point-in-time chain up to asOfSeq when asOfSeq > 0). When asOfSeq > 0, a row
// superseded AFTER asOfSeq is reconstructed with ValidUntilSeq=0 (active at asOfSeq)
// so stale/future exposure is strictly 0%.
func (s *Store) QueryKeyHistory(key string, asOfSeq int) ([]KeyStateRow, error) {
	if asOfSeq < 0 {
		return nil, fmt.Errorf("views: -as-of sequence must be >= 0 (got %d)", asOfSeq)
	}
	k, ok := cleanKVKey(key)
	if !ok {
		k = strings.ToLower(strings.TrimSpace(key))
	}
	q := `SELECT key, turn_seq, atom_k, raw_value, valid_from_seq, valid_until_seq, superseded_by_seq, quote
		FROM key_history WHERE key=?`
	args := []any{k}
	if asOfSeq > 0 {
		q += ` AND turn_seq <= ?`
		args = append(args, asOfSeq)
	}
	q += ` ORDER BY turn_seq ASC, atom_k ASC`
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []KeyStateRow
	for rows.Next() {
		var r KeyStateRow
		if err := rows.Scan(&r.Key, &r.TurnSeq, &r.AtomK, &r.RawValue, &r.ValidFromSeq, &r.ValidUntilSeq, &r.SupersededBySeq, &r.Quote); err != nil {
			return nil, err
		}
		if asOfSeq > 0 && r.SupersededBySeq > asOfSeq {
			r.ValidUntilSeq = 0
			r.SupersededBySeq = 0
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ListActiveKeys returns the currently active (or active as-of asOfSeq)
// materialized key=value state across the archive, optionally filtered by
// substring. Achieves O(1) lookup per key with 0% stale value exposure.
func (s *Store) ListActiveKeys(filter string, asOfSeq, limit int) ([]KeyStateRow, error) {
	if asOfSeq < 0 {
		return nil, fmt.Errorf("views: -as-of sequence must be >= 0 (got %d)", asOfSeq)
	}
	if limit <= 0 {
		limit = 100
	}
	filter = strings.ToLower(strings.TrimSpace(filter))
	var rows *sql.Rows
	var err error
	if asOfSeq > 0 {
		q := `SELECT key, turn_seq, atom_k, raw_value, valid_from_seq, valid_until_seq, superseded_by_seq, quote
			FROM key_history
			WHERE turn_seq <= ? AND (valid_until_seq = 0 OR valid_until_seq >= ?)`
		args := []any{asOfSeq, asOfSeq}
		if filter != "" {
			q += ` AND (key LIKE ? OR LOWER(raw_value) LIKE ?)`
			args = append(args, "%"+filter+"%", "%"+filter+"%")
		}
		q += ` ORDER BY key ASC, turn_seq DESC LIMIT ?`
		args = append(args, limit)
		rows, err = s.DB.Query(q, args...)
	} else {
		q := `SELECT key, turn_seq, atom_k, raw_value, valid_from_seq, valid_until_seq, superseded_by_seq, quote
			FROM key_history WHERE valid_until_seq = 0`
		var args []any
		if filter != "" {
			q += ` AND (key LIKE ? OR LOWER(raw_value) LIKE ?)`
			args = append(args, "%"+filter+"%", "%"+filter+"%")
		}
		q += ` ORDER BY key ASC, turn_seq DESC LIMIT ?`
		args = append(args, limit)
		rows, err = s.DB.Query(q, args...)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []KeyStateRow
	seenKey := map[string]bool{}
	for rows.Next() {
		var r KeyStateRow
		if err := rows.Scan(&r.Key, &r.TurnSeq, &r.AtomK, &r.RawValue, &r.ValidFromSeq, &r.ValidUntilSeq, &r.SupersededBySeq, &r.Quote); err != nil {
			return nil, err
		}
		if asOfSeq > 0 && r.SupersededBySeq > asOfSeq {
			r.ValidUntilSeq = 0
			r.SupersededBySeq = 0
		}
		if seenKey[r.Key] {
			continue
		}
		seenKey[r.Key] = true
		out = append(out, r)
	}
	return out, rows.Err()
}

// BridgeRareKeysPPR runs 5-iteration Personalized PageRank (alpha=0.15) seeded
// from seedTurns over the bipartite (turn <-> rare_token) graph restricted to
// rare document frequency 2 <= df <= 12 (EdgeMem + SPRIG GraphHybrid).
// Returns previously unseen 2-hop bridge turns ranked by stationary mass.
func (s *Store) BridgeRareKeysPPR(seedTurns []int, beforeSeq, maxBridges int) ([]BridgeHit, error) {
	if len(seedTurns) == 0 || maxBridges <= 0 {
		return nil, nil
	}
	seedSet := map[int]bool{}
	var uniqSeeds []int
	for _, seq := range seedTurns {
		if seq > 0 && (beforeSeq <= 0 || seq < beforeSeq) && !seedSet[seq] {
			seedSet[seq] = true
			uniqSeeds = append(uniqSeeds, seq)
		}
	}
	if len(uniqSeeds) == 0 {
		return nil, nil
	}

	// Step 1: fetch rare tokens appearing in the seed turns whose corpus df lies in [2, 12].
	ph := strings.TrimSuffix(strings.Repeat("?,", len(uniqSeeds)), ",")
	args := make([]any, 0, len(uniqSeeds)+2)
	for _, seq := range uniqSeeds {
		args = append(args, seq)
	}
	boundClause := ""
	if beforeSeq > 0 {
		boundClause = ` AND r2.turn_seq < ?`
		args = append(args, beforeSeq)
	}
	q := `SELECT r1.token, r2.turn_seq
		FROM (SELECT DISTINCT token FROM rare_keys WHERE turn_seq IN (` + ph + `)) r1
		JOIN rare_keys r2 ON r2.token = r1.token` + boundClause
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tokToTurns := map[string]map[int]bool{}
	for rows.Next() {
		var tok string
		var seq int
		if err := rows.Scan(&tok, &seq); err != nil {
			return nil, err
		}
		if tokToTurns[tok] == nil {
			tokToTurns[tok] = map[int]bool{}
		}
		tokToTurns[tok][seq] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Prune to rare band 2 <= df <= 12 so high-frequency boilerplate never leaks noise.
	turnToToks := map[int][]string{}
	validTokTurns := map[string][]int{}
	for tok, tset := range tokToTurns {
		df := len(tset)
		if df < 2 || df > 12 {
			continue
		}
		ts := make([]int, 0, df)
		for seq := range tset {
			ts = append(ts, seq)
			turnToToks[seq] = append(turnToToks[seq], tok)
		}
		sort.Ints(ts)
		validTokTurns[tok] = ts
	}
	if len(validTokTurns) == 0 {
		return nil, nil
	}
	for seq := range turnToToks {
		sort.Strings(turnToToks[seq])
	}

	// Step 2: 5 iterations of Personalized PageRank with restart alpha = 0.15.
	const alpha = 0.15
	const iters = 5
	pTurn := map[int]float64{}
	restart := 1.0 / float64(len(uniqSeeds))
	for _, seq := range uniqSeeds {
		pTurn[seq] = restart
	}
	for step := 0; step < iters; step++ {
		pTok := map[string]float64{}
		for seq, mass := range pTurn {
			toks := turnToToks[seq]
			if len(toks) == 0 {
				continue
			}
			share := mass / float64(len(toks))
			for _, tok := range toks {
				pTok[tok] += share
			}
		}
		nextTurn := map[int]float64{}
		for _, seq := range uniqSeeds {
			nextTurn[seq] += alpha * restart
		}
		for tok, mass := range pTok {
			ts := validTokTurns[tok]
			// IDF-tilt rare tokens slightly (1 / df): an exact bipartite random walk
			share := (1.0 - alpha) * mass / float64(len(ts))
			for _, seq := range ts {
				nextTurn[seq] += share
			}
		}
		pTurn = nextTurn
	}

	var hits []BridgeHit
	for seq, sc := range pTurn {
		if seedSet[seq] || sc <= 0 {
			continue
		}
		// Collect shared rare keys linking this bridge turn back to any seed turn.
		var via []string
		for _, tok := range turnToToks[seq] {
			linkedSeed := false
			for _, sseq := range validTokTurns[tok] {
				if seedSet[sseq] {
					linkedSeed = true
					break
				}
			}
			if linkedSeed {
				via = append(via, tok)
			}
		}
		hits = append(hits, BridgeHit{
			TurnSeq: seq,
			Score:   math.Round(sc*1e6) / 1e6,
			ViaKeys: via,
		})
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		return hits[i].TurnSeq > hits[j].TurnSeq
	})
	if len(hits) > maxBridges {
		hits = hits[:maxBridges]
	}
	return hits, nil
}

// ResetViews clears key_history and rare_keys prior to a full backfill/rebuild.
func (s *Store) ResetViews() error {
	if s == nil || s.ReadOnly {
		return nil
	}
	if _, err := s.DB.Exec(`DELETE FROM key_history; DELETE FROM rare_keys;`); err != nil {
		return err
	}
	return nil
}
