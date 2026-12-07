package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/tommac/contextless/internal/vault"
)

// Incremental Shadow-Memory Transcript Sync (`cx sync`).
//
// Lets developers keep using Claude Code, Codex CLI, or Markdown/JSONL logs as
// usual while streaming or syncing newly appended user/assistant turns and raw
// L2 tool/command events verbatim into a ContextlessAI workspace: indexing FTS5,
// session boundaries, value postings, and key views, and firing Living Answer
// staleness checks on every newly ingested turn without spending model calls.

type syncCursor struct {
	Path           string    `json:"path"`
	SessionID      string    `json:"session_id,omitempty"`
	ImportedCount  int       `json:"imported_count"`
	ImportedEvents int       `json:"imported_events,omitempty"`
	LastTurnSHA    string    `json:"last_turn_sha,omitempty"`
	LastSize       int64     `json:"last_size"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type syncStateFile struct {
	Cursors map[string]syncCursor `json:"cursors"`
}

// SyncResult reports what one SyncTranscript call ingested.
type SyncResult struct {
	FilesScanned int          `json:"files_scanned"`
	TurnsAdded   int          `json:"turns_added"`
	EventsAdded  int          `json:"events_added"`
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

// SessionIDFromPath derives a clean deterministic session slug from a file path.
func SessionIDFromPath(path string) string {
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	var b strings.Builder
	for _, r := range base {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	slug := strings.Trim(b.String(), "-._")
	if slug == "" {
		return "session"
	}
	if len(slug) > 64 {
		slug = slug[:64]
	}
	return slug
}

var (
	syncHarnessWrapped = regexp.MustCompile(`(?s)<(system-reminder|ide_opened_file|ide_selection)>.*?</(system-reminder|ide_opened_file|ide_selection)>`)
	syncBashTagRe      = regexp.MustCompile(`(?s)<(bash-input|bash-stdout|bash-stderr)>(.*?)</(bash-input|bash-stdout|bash-stderr)>`)
)

var syncHarnessPrefixes = []string{
	"<command-name>", "<command-message>", "<command-args>", "<local-command-",
	"<bash-input>", "<bash-stdout>", "<bash-stderr>", "<task-notification>", "[Request interrupted",
}

type rawCCLine struct {
	Type             string `json:"type"`
	SessionID        string `json:"sessionId"`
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
	// Codex CLI rollout JSONL (`session_meta` / `response_item` / `event_msg`)
	Payload *struct {
		ID        string          `json:"id"`
		Type      string          `json:"type"`
		Role      string          `json:"role"`
		Name      string          `json:"name"`
		CallID    string          `json:"call_id"`
		Arguments string          `json:"arguments"`
		Input     json.RawMessage `json:"input"`
		Output    json.RawMessage `json:"output"`
		Message   string          `json:"message"`
		Content   json.RawMessage `json:"content"`
	} `json:"payload"`
}

type rawContentBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
	IsError   bool            `json:"is_error"`
}

func compactJSONText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return strings.TrimSpace(s)
	}
	var blocks []rawContentBlock
	if json.Unmarshal(raw, &blocks) == nil && len(blocks) > 0 {
		var parts []string
		for _, b := range blocks {
			if strings.TrimSpace(b.Text) != "" {
				parts = append(parts, strings.TrimSpace(b.Text))
			}
		}
		if len(parts) > 0 {
			return strings.Join(parts, "\n")
		}
	}
	var dst bytes.Buffer
	if json.Compact(&dst, raw) == nil {
		return dst.String()
	}
	return strings.TrimSpace(string(raw))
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

func extractUserToolEvents(raw json.RawMessage, turnOffset int, sessID, at string) []vault.RawEventInput {
	var evs []vault.RawEventInput
	var s string
	if json.Unmarshal(raw, &s) == nil {
		for _, m := range syncBashTagRe.FindAllStringSubmatch(s, -1) {
			if len(m) < 4 || m[1] != m[3] {
				continue
			}
			txt := strings.TrimSpace(m[2])
			if txt == "" {
				continue
			}
			kind := vault.EventCommandOutput
			switch m[1] {
			case "bash-input":
				kind = vault.EventCommand
			case "bash-stderr":
				kind = vault.EventError
			}
			evs = append(evs, vault.RawEventInput{
				TurnOffset: turnOffset,
				SessionID:  sessID,
				Kind:       kind,
				ToolName:   "bash",
				Timestamp:  at,
				Content:    txt,
			})
		}
		return evs
	}
	var blocks []rawContentBlock
	if json.Unmarshal(raw, &blocks) != nil {
		return nil
	}
	for _, b := range blocks {
		if b.Type == "tool_result" {
			txt := compactJSONText(b.Content)
			if txt == "" {
				txt = strings.TrimSpace(b.Text)
			}
			if txt == "" {
				continue
			}
			kind := vault.EventToolResult
			if b.IsError {
				kind = vault.EventError
			}
			evs = append(evs, vault.RawEventInput{
				TurnOffset: turnOffset,
				SessionID:  sessID,
				Kind:       kind,
				CallID:     b.ToolUseID,
				Timestamp:  at,
				Content:    txt,
			})
		}
	}
	return evs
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
		if (l.Type == "session_meta" || l.Type == "response_item" || l.Type == "event_msg") && l.Payload != nil {
			return true
		}
	}
	return false
}

func parseAgentSessionJSONL(lines []string, fallbackSessionID string) ([]vault.TranscriptMessage, []vault.RawEventInput, string) {
	sessID := strings.TrimSpace(fallbackSessionID)
	for _, line := range lines {
		var l rawCCLine
		if json.Unmarshal([]byte(line), &l) != nil || l.IsSidechain {
			continue
		}
		if s := strings.TrimSpace(l.SessionID); s != "" {
			sessID = s
			break
		}
		if l.Type == "session_meta" && l.Payload != nil && strings.TrimSpace(l.Payload.ID) != "" {
			sessID = strings.TrimSpace(l.Payload.ID)
			break
		}
	}

	var out []vault.TranscriptMessage
	var events []vault.RawEventInput
	var reply []string
	var pendingEvents []vault.RawEventInput
	replyAt := ""
	replyModel := ""

	flush := func() {
		if len(reply) > 0 {
			asstIdx := len(out)
			out = append(out, vault.TranscriptMessage{
				Role:      "assistant",
				Content:   strings.Join(reply, "\n\n"),
				SessionID: sessID,
				Author:    replyModel,
				Timestamp: replyAt,
			})
			for _, pe := range pendingEvents {
				pe.TurnOffset = asstIdx
				events = append(events, pe)
			}
			pendingEvents = nil
			reply = nil
			replyModel = ""
		} else if len(pendingEvents) > 0 {
			anchor := max(0, len(out)-1)
			for _, pe := range pendingEvents {
				pe.TurnOffset = anchor
				events = append(events, pe)
			}
			pendingEvents = nil
		}
	}
	pushUser := func(text, at string) {
		if text == "" {
			return
		}
		flush()
		out = append(out, vault.TranscriptMessage{
			Role:      "user",
			Content:   text,
			SessionID: sessID,
			Timestamp: at,
		})
	}

	// callToolNames remembers tool_use id -> tool_name so matching tool_result
	// events inherit the tool name ("Bash", "Edit", "Grep", etc.) automatically.
	callToolNames := map[string]string{}

	for _, line := range lines {
		var l rawCCLine
		if json.Unmarshal([]byte(line), &l) != nil || l.IsSidechain {
			continue
		}
		switch {
		case l.Type == "user" && l.Message != nil:
			if !l.IsMeta && !l.IsCompactSummary {
				utxt := extractCleanUserText(l.Message.Content)
				if utxt != "" {
					pushUser(utxt, l.Timestamp)
				}
				uevs := extractUserToolEvents(l.Message.Content, -1, sessID, l.Timestamp)
				for _, ue := range uevs {
					if ue.ToolName == "" && ue.CallID != "" {
						ue.ToolName = callToolNames[ue.CallID]
					}
					if len(reply) > 0 || ue.Kind == vault.EventToolResult || ue.Kind == vault.EventError {
						pendingEvents = append(pendingEvents, ue)
					} else {
						ue.TurnOffset = max(0, len(out)-1)
						events = append(events, ue)
					}
				}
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
					switch b.Type {
					case "text":
						if strings.TrimSpace(b.Text) != "" {
							reply = append(reply, strings.TrimSpace(b.Text))
							replyAt = l.Timestamp
							if l.Message.Model != "" {
								replyModel = l.Message.Model
							}
						}
					case "tool_use":
						inTxt := compactJSONText(b.Input)
						if b.Name != "" && b.ID != "" {
							callToolNames[b.ID] = b.Name
						}
						pendingEvents = append(pendingEvents, vault.RawEventInput{
							TurnOffset: -1,
							SessionID:  sessID,
							Kind:       vault.EventToolCall,
							ToolName:   b.Name,
							CallID:     b.ID,
							Timestamp:  l.Timestamp,
							Content:    inTxt,
						})
					}
				}
			}
		case l.Type == "response_item" && l.Payload != nil:
			switch l.Payload.Type {
			case "message":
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
			case "function_call", "custom_tool_call":
				argsTxt := strings.TrimSpace(l.Payload.Arguments)
				if argsTxt == "" {
					argsTxt = compactJSONText(l.Payload.Input)
				}
				if l.Payload.Name != "" && l.Payload.CallID != "" {
					callToolNames[l.Payload.CallID] = l.Payload.Name
				}
				pendingEvents = append(pendingEvents, vault.RawEventInput{
					TurnOffset: -1,
					SessionID:  sessID,
					Kind:       vault.EventToolCall,
					ToolName:   l.Payload.Name,
					CallID:     l.Payload.CallID,
					Timestamp:  l.Timestamp,
					Content:    argsTxt,
				})
			case "function_call_output", "custom_tool_call_output":
				outTxt := compactJSONText(l.Payload.Output)
				if outTxt != "" {
					pendingEvents = append(pendingEvents, vault.RawEventInput{
						TurnOffset: -1,
						SessionID:  sessID,
						Kind:       vault.EventToolResult,
						ToolName:   callToolNames[l.Payload.CallID],
						CallID:     l.Payload.CallID,
						Timestamp:  l.Timestamp,
						Content:    outTxt,
					})
				}
			}
		}
	}
	flush()
	return out, events, sessID
}

type transcriptMsgWithEvents struct {
	Role      string                `json:"role"`
	Content   string                `json:"content"`
	SessionID string                `json:"session_id,omitempty"`
	Author    string                `json:"author,omitempty"`
	Timestamp string                `json:"timestamp,omitempty"`
	Events    []vault.RawEventInput `json:"events,omitempty"`
}

// ParseTranscriptFull decodes Claude Code JSONL, Codex rollout JSONL, plain
// JSON/JSONL role+content messages (with optional inline events), or Markdown,
// returning clean prose messages, raw tool/command events, and session ID.
func ParseTranscriptFull(data []byte, fallbackSessionID string) ([]vault.TranscriptMessage, []vault.RawEventInput, string, error) {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return nil, nil, strings.TrimSpace(fallbackSessionID), nil
	}
	sessID := strings.TrimSpace(fallbackSessionID)
	var rawMsgs []transcriptMsgWithEvents
	var events []vault.RawEventInput

	switch {
	case strings.HasPrefix(trimmed, "["):
		if err := json.Unmarshal([]byte(trimmed), &rawMsgs); err != nil {
			return nil, nil, sessID, err
		}
	case strings.HasPrefix(trimmed, "{") && isAgentSessionJSONL(strings.Split(trimmed, "\n")):
		msgs, evs, resolvedSess := parseAgentSessionJSONL(strings.Split(trimmed, "\n"), sessID)
		return msgs, evs, resolvedSess, nil
	case strings.HasPrefix(trimmed, "{"):
		for _, line := range strings.Split(trimmed, "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			var m transcriptMsgWithEvents
			if err := json.Unmarshal([]byte(line), &m); err != nil {
				return nil, nil, sessID, fmt.Errorf("jsonl: %w", err)
			}
			rawMsgs = append(rawMsgs, m)
		}
	default:
		var cur *transcriptMsgWithEvents
		for _, line := range strings.Split(string(data), "\n") {
			h := strings.ToLower(strings.TrimSpace(line))
			if h == "## user" || h == "## assistant" || h == "## human" || h == "## ai" {
				if cur != nil {
					rawMsgs = append(rawMsgs, *cur)
				}
				cur = &transcriptMsgWithEvents{Role: strings.TrimPrefix(h, "## ")}
				continue
			}
			if cur != nil {
				cur.Content += line + "\n"
			}
		}
		if cur != nil {
			rawMsgs = append(rawMsgs, *cur)
		}
	}

	var clean []vault.TranscriptMessage
	for _, m := range rawMsgs {
		if strings.EqualFold(m.Role, "system") || strings.TrimSpace(m.Content) == "" {
			continue
		}
		msid := strings.TrimSpace(m.SessionID)
		if msid == "" {
			msid = sessID
		} else if sessID == "" {
			sessID = msid
		}
		idx := len(clean)
		clean = append(clean, vault.TranscriptMessage{
			Role:      m.Role,
			Content:   m.Content,
			SessionID: msid,
			Author:    m.Author,
			Timestamp: m.Timestamp,
		})
		for _, ev := range m.Events {
			ev.TurnOffset = idx
			if ev.SessionID == "" {
				ev.SessionID = msid
			}
			events = append(events, ev)
		}
	}
	return clean, events, sessID, nil
}

// ParseTranscriptBytes decodes Claude Code JSONL, Codex rollout JSONL, plain
// JSON/JSONL role+content messages, or `## User` / `## Assistant` Markdown.
func ParseTranscriptBytes(data []byte) ([]vault.TranscriptMessage, error) {
	msgs, _, _, err := ParseTranscriptFull(data, "")
	return msgs, err
}

// SyncTranscript incrementally imports new messages and raw tool events from
// fileOrDir (a single transcript file or a directory of `.jsonl`/`.md` session
// logs) without duplicating previously synced turns or events.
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
		fallbackSess := cur.SessionID
		if fallbackSess == "" {
			fallbackSess = SessionIDFromPath(fpath)
		}
		msgs, events, sessID, perr := ParseTranscriptFull(data, fallbackSess)
		if perr != nil {
			return res, fmt.Errorf("%s: %w", filepath.Base(fpath), perr)
		}
		res.TotalParsed += len(msgs)
		if len(msgs) == 0 && len(events) == 0 {
			continue
		}
		startIdx := 0
		startEvIdx := 0
		if cur.ImportedCount > 0 && cur.ImportedCount <= len(msgs) {
			checkSHA := vault.SHA(strings.TrimSpace(msgs[cur.ImportedCount-1].Content))
			if cur.LastTurnSHA == "" || cur.LastTurnSHA == checkSHA {
				startIdx = cur.ImportedCount
				if cur.ImportedEvents <= len(events) {
					startEvIdx = cur.ImportedEvents
				}
			}
		}
		var delta []vault.TranscriptMessage
		if startIdx < len(msgs) {
			delta = msgs[startIdx:]
		}
		var deltaEvents []vault.RawEventInput
		if startEvIdx < len(events) {
			for _, ev := range events[startEvIdx:] {
				ev.TurnOffset -= startIdx
				deltaEvents = append(deltaEvents, ev)
			}
		}
		if len(delta) == 0 && len(deltaEvents) == 0 {
			cur.LastSize = fi.Size()
			cur.UpdatedAt = time.Now().UTC().Truncate(time.Second)
			state.Cursors[fpath] = cur
			continue
		}
		added, evAdded, ierr := e.V.ImportTranscriptWithEvents(sessID, delta, deltaEvents)
		if ierr != nil {
			return res, ierr
		}
		res.TurnsAdded += added
		res.EventsAdded += evAdded
		lastSHA := ""
		if len(msgs) > 0 {
			lastSHA = vault.SHA(strings.TrimSpace(msgs[len(msgs)-1].Content))
		}
		state.Cursors[fpath] = syncCursor{
			Path:           fpath,
			SessionID:      sessID,
			ImportedCount:  len(msgs),
			ImportedEvents: len(events),
			LastTurnSHA:    lastSHA,
			LastSize:       fi.Size(),
			UpdatedAt:      time.Now().UTC().Truncate(time.Second),
		}
	}

	if res.TurnsAdded > 0 || res.EventsAdded > 0 {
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
		e.V.Commit(fmt.Sprintf("Sync %d transcript turn(s) and %d event(s)", res.TurnsAdded, res.EventsAdded))
	}
	_ = e.saveSyncState(state)
	return res, nil
}

// WatchTranscript polls fileOrDir at interval until ctx is canceled, invoking
// onSync whenever new turns or raw tool events arrive.
func (e *Engine) WatchTranscript(ctx context.Context, fileOrDir string, interval time.Duration, onSync func(SyncResult)) error {
	if interval <= 0 {
		interval = 2 * time.Second
	}
	if initRes, err := e.SyncTranscript(fileOrDir); err != nil {
		return err
	} else if (initRes.TurnsAdded > 0 || initRes.EventsAdded > 0) && onSync != nil {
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
			if err == nil && (res.TurnsAdded > 0 || res.EventsAdded > 0) && onSync != nil {
				onSync(res)
			}
		}
	}
}
