package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/tommac/contextless/internal/vault"
)

// Incremental Shadow-Memory Transcript Sync (`cx sync`).
//
// Lets developers keep using Claude Code, Codex CLI, or Markdown/JSONL logs as
// usual while streaming or syncing only newly appended user/assistant turns
// verbatim into a ContextlessAI workspace, automatically indexing FTS5, value
// postings, and key views, and firing Living Answer staleness checks on every
// newly ingested turn without spending any model calls.

type syncCursor struct {
	Path          string    `json:"path"`
	ImportedCount int       `json:"imported_count"`
	LastTurnSHA   string    `json:"last_turn_sha,omitempty"`
	LastSize      int64     `json:"last_size"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type syncStateFile struct {
	Cursors map[string]syncCursor `json:"cursors"`
}

// SyncResult reports what one SyncTranscript call ingested.
type SyncResult struct {
	FilesScanned int          `json:"files_scanned"`
	TurnsAdded   int          `json:"turns_added"`
	TotalParsed  int          `json:"total_parsed"`
	StaleAlerts  []StaleAlert `json:"stale_alerts,omitempty"`
}

func (e *Engine) syncStatePath() string {
	return filepath.Join(e.V.Dir, ".cx", "sync_cursors.json")
}

func (e *Engine) loadSyncState() syncStateFile {
	var st syncStateFile
	data, err := os.ReadFile(e.syncStatePath())
	if err == nil {
		_ = json.Unmarshal(data, &st)
	}
	if st.Cursors == nil {
		st.Cursors = map[string]syncCursor{}
	}
	return st
}

func (e *Engine) saveSyncState(st syncStateFile) error {
	p := e.syncStatePath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

var syncHarnessWrapped = regexp.MustCompile(`(?s)<(system-reminder|ide_opened_file|ide_selection)>.*?</(system-reminder|ide_opened_file|ide_selection)>`)

var syncHarnessPrefixes = []string{
	"<command-name>", "<command-message>", "<command-args>", "<local-command-",
	"<bash-input>", "<bash-stdout>", "<bash-stderr>", "<task-notification>", "[Request interrupted",
}

type rawCCLine struct {
	Type             string `json:"type"`
	Timestamp        string `json:"timestamp"`
	IsMeta           bool   `json:"isMeta"`
	IsCompactSummary bool   `json:"isCompactSummary"`
	IsSidechain      bool   `json:"isSidechain"`
	IsAPIError       bool   `json:"isApiErrorMessage"`
	Message          *struct {
		Role    string          `json:"role"`
		Model   string          `json:"model"`
		Content json.RawMessage `json:"content"`
	} `json:"message"`
	Attachment *struct {
		Type   string          `json:"type"`
		Prompt json.RawMessage `json:"prompt"`
	} `json:"attachment"`
	// Codex CLI rollout JSONL (`response_item` / `event_msg`)
	Payload *struct {
		Type    string          `json:"type"`
		Role    string          `json:"role"`
		Message string          `json:"message"`
		Content json.RawMessage `json:"content"`
	} `json:"payload"`
}

type rawContentBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

func extractCleanUserText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		var blocks []rawContentBlock
		if json.Unmarshal(raw, &blocks) != nil {
			return ""
		}
		var parts []string
		for _, b := range blocks {
			if (b.Type == "text" || b.Type == "input_text") && strings.TrimSpace(b.Text) != "" {
				parts = append(parts, b.Text)
			}
		}
		s = strings.Join(parts, "\n\n")
	}
	s = strings.TrimSpace(syncHarnessWrapped.ReplaceAllString(s, ""))
	for _, p := range syncHarnessPrefixes {
		if strings.HasPrefix(s, p) {
			return ""
		}
	}
	return s
}

func isAgentSessionJSONL(lines []string) bool {
	for _, line := range lines {
		var l rawCCLine
		if json.Unmarshal([]byte(line), &l) != nil {
			continue
		}
		if l.Type != "" && l.Message != nil && l.Message.Role != "" {
			return true
		}
		if (l.Type == "response_item" || l.Type == "event_msg") && l.Payload != nil {
			return true
		}
	}
	return false
}

func parseAgentSessionJSONL(lines []string) []vault.TranscriptMessage {
	var out []vault.TranscriptMessage
	var reply []string
	replyAt := ""
	flush := func() {
		if len(reply) > 0 {
			out = append(out, vault.TranscriptMessage{Role: "assistant", Content: strings.Join(reply, "\n\n"), Timestamp: replyAt})
			reply = nil
		}
	}
	pushUser := func(text, at string) {
		if text == "" {
			return
		}
		flush()
		out = append(out, vault.TranscriptMessage{Role: "user", Content: text, Timestamp: at})
	}
	for _, line := range lines {
		var l rawCCLine
		if json.Unmarshal([]byte(line), &l) != nil || l.IsSidechain {
			continue
		}
		switch {
		case l.Type == "user" && l.Message != nil:
			if !l.IsMeta && !l.IsCompactSummary {
				pushUser(extractCleanUserText(l.Message.Content), l.Timestamp)
			}
		case l.Type == "attachment" && l.Attachment != nil && l.Attachment.Type == "queued_command":
			pushUser(extractCleanUserText(l.Attachment.Prompt), l.Timestamp)
		case l.Type == "assistant" && l.Message != nil:
			if l.IsAPIError || l.Message.Model == "<synthetic>" {
				continue
			}
			var blocks []rawContentBlock
			if json.Unmarshal(l.Message.Content, &blocks) == nil {
				for _, b := range blocks {
					if b.Type == "text" && strings.TrimSpace(b.Text) != "" {
						reply = append(reply, strings.TrimSpace(b.Text))
						replyAt = l.Timestamp
					}
				}
			}
		case l.Type == "response_item" && l.Payload != nil && l.Payload.Type == "message":
			switch l.Payload.Role {
			case "user":
				pushUser(extractCleanUserText(l.Payload.Content), l.Timestamp)
			case "assistant":
				var blocks []rawContentBlock
				if json.Unmarshal(l.Payload.Content, &blocks) == nil {
					for _, b := range blocks {
						if (b.Type == "output_text" || b.Type == "text") && strings.TrimSpace(b.Text) != "" {
							reply = append(reply, strings.TrimSpace(b.Text))
							replyAt = l.Timestamp
						}
					}
				}
			}
		}
	}
	flush()
	return out
}

// ParseTranscriptBytes decodes Claude Code JSONL, Codex rollout JSONL, plain
// JSON/JSONL role+content messages, or `## User` / `## Assistant` Markdown.
func ParseTranscriptBytes(data []byte) ([]vault.TranscriptMessage, error) {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return nil, nil
	}
	var msgs []vault.TranscriptMessage
	switch {
	case strings.HasPrefix(trimmed, "["):
		if err := json.Unmarshal([]byte(trimmed), &msgs); err != nil {
			return nil, err
		}
	case strings.HasPrefix(trimmed, "{") && isAgentSessionJSONL(strings.Split(trimmed, "\n")):
		msgs = parseAgentSessionJSONL(strings.Split(trimmed, "\n"))
	case strings.HasPrefix(trimmed, "{"):
		for _, line := range strings.Split(trimmed, "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			var m vault.TranscriptMessage
			if err := json.Unmarshal([]byte(line), &m); err != nil {
				return nil, fmt.Errorf("jsonl: %w", err)
			}
			msgs = append(msgs, m)
		}
	default:
		var cur *vault.TranscriptMessage
		for _, line := range strings.Split(string(data), "\n") {
			h := strings.ToLower(strings.TrimSpace(line))
			if h == "## user" || h == "## assistant" || h == "## human" || h == "## ai" {
				if cur != nil {
					msgs = append(msgs, *cur)
				}
				cur = &vault.TranscriptMessage{Role: strings.TrimPrefix(h, "## ")}
				continue
			}
			if cur != nil {
				cur.Content += line + "\n"
			}
		}
		if cur != nil {
			msgs = append(msgs, *cur)
		}
	}
	// Filter blank/system entries consistently with Vault.ImportTranscript.
	var clean []vault.TranscriptMessage
	for _, m := range msgs {
		if strings.EqualFold(m.Role, "system") || strings.TrimSpace(m.Content) == "" {
			continue
		}
		clean = append(clean, m)
	}
	return clean, nil
}

// SyncTranscript incrementally imports new messages from fileOrDir (a single
// transcript file or a directory of `.jsonl`/`.md` session logs) without
// duplicating previously synced turns.
func (e *Engine) SyncTranscript(fileOrDir string) (SyncResult, error) {
	abs, err := filepath.Abs(fileOrDir)
	if err != nil {
		return SyncResult{}, err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return SyncResult{}, err
	}
	var files []string
	if info.IsDir() {
		entries, derr := os.ReadDir(abs)
		if derr != nil {
			return SyncResult{}, derr
		}
		for _, ent := range entries {
			if ent.IsDir() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(ent.Name()))
			if ext == ".jsonl" || ext == ".json" || ext == ".md" {
				files = append(files, filepath.Join(abs, ent.Name()))
			}
		}
		sort.Strings(files)
	} else {
		files = []string{abs}
	}

	state := e.loadSyncState()
	var res SyncResult
	res.FilesScanned = len(files)
	prevSeq, _ := e.V.LastSeq()

	for _, fpath := range files {
		fi, serr := os.Stat(fpath)
		if serr != nil {
			continue
		}
		cur := state.Cursors[fpath]
		if cur.ImportedCount > 0 && fi.Size() == cur.LastSize {
			continue
		}
		data, rerr := os.ReadFile(fpath)
		if rerr != nil {
			return res, rerr
		}
		msgs, perr := ParseTranscriptBytes(data)
		if perr != nil {
			return res, fmt.Errorf("%s: %w", filepath.Base(fpath), perr)
		}
		res.TotalParsed += len(msgs)
		if len(msgs) == 0 {
			continue
		}
		startIdx := 0
		if cur.ImportedCount > 0 && cur.ImportedCount <= len(msgs) {
			checkSHA := vault.SHA(strings.TrimSpace(msgs[cur.ImportedCount-1].Content))
			if cur.LastTurnSHA == "" || cur.LastTurnSHA == checkSHA {
				startIdx = cur.ImportedCount
			}
		}
		delta := msgs[startIdx:]
		if len(delta) == 0 {
			cur.LastSize = fi.Size()
			cur.UpdatedAt = time.Now().UTC().Truncate(time.Second)
			state.Cursors[fpath] = cur
			continue
		}
		added, ierr := e.V.ImportTranscript(delta)
		if ierr != nil {
			return res, ierr
		}
		res.TurnsAdded += added
		lastBody := strings.TrimSpace(msgs[len(msgs)-1].Content)
		state.Cursors[fpath] = syncCursor{
			Path:          fpath,
			ImportedCount: len(msgs),
			LastTurnSHA:   vault.SHA(lastBody),
			LastSize:      fi.Size(),
			UpdatedAt:     time.Now().UTC().Truncate(time.Second),
		}
	}

	if res.TurnsAdded > 0 {
		if err := e.Reindex(); err != nil {
			return res, err
		}
		turns, _ := e.V.Turns()
		for _, t := range turns {
			if t.Seq <= prevSeq {
				continue
			}
			if alerts, aerr := e.CheckStaleReceipts(t, nil, nil); aerr == nil {
				res.StaleAlerts = append(res.StaleAlerts, alerts...)
			}
		}
		e.V.Commit(fmt.Sprintf("Sync %d transcript turn(s)", res.TurnsAdded))
	}
	_ = e.saveSyncState(state)
	return res, nil
}

// WatchTranscript polls fileOrDir at interval until ctx is canceled, invoking
// onSync whenever new turns arrive.
func (e *Engine) WatchTranscript(ctx context.Context, fileOrDir string, interval time.Duration, onSync func(SyncResult)) error {
	if interval <= 0 {
		interval = 2 * time.Second
	}
	if initRes, err := e.SyncTranscript(fileOrDir); err != nil {
		return err
	} else if initRes.TurnsAdded > 0 && onSync != nil {
		onSync(initRes)
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			res, err := e.SyncTranscript(fileOrDir)
			if err == nil && res.TurnsAdded > 0 && onSync != nil {
				onSync(res)
			}
		}
	}
}
