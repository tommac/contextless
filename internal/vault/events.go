package vault

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Event kinds recorded in the L2 raw event log (events/events.jsonl).
// Prose messages stay in turns/tNNNNNN.md so Tier-0/Tier-3 context packets
// remain concise, while tool invocations, shell commands, outputs, and errors
// are preserved verbatim for query-time SQL and FTS5 interrogation.
const (
	EventToolCall      = "tool_call"
	EventToolResult    = "tool_result"
	EventCommand       = "command"
	EventCommandOutput = "command_output"
	EventError         = "error"
)

// Event is one immutable, SHA-verified record in <vault>/events/events.jsonl.
type Event struct {
	ID        string `json:"id"`
	Seq       int    `json:"seq"`
	SessionID string `json:"session_id,omitempty"`
	TurnSeq   int    `json:"turn_seq,omitempty"`
	TurnID    string `json:"turn_id,omitempty"`
	Kind      string `json:"kind"`
	ToolName  string `json:"tool_name,omitempty"`
	CallID    string `json:"call_id,omitempty"`
	ExitCode  *int   `json:"exit_code,omitempty"`
	Timestamp string `json:"timestamp,omitempty"`
	Bytes     int    `json:"bytes"`
	BodySHA   string `json:"body_sha"`
	Content   string `json:"content"`
}

// RawEventInput describes an unsequenced event extracted during transcript
// import or incremental session sync. TurnOffset indexes into the parsed
// TranscriptMessage slice (-1 or out-of-range attaches to the nearest turn).
type RawEventInput struct {
	TurnOffset int    `json:"turn_offset"`
	SessionID  string `json:"session_id,omitempty"`
	Kind       string `json:"kind"`
	ToolName   string `json:"tool_name,omitempty"`
	CallID     string `json:"call_id,omitempty"`
	ExitCode   *int   `json:"exit_code,omitempty"`
	Timestamp  string `json:"timestamp,omitempty"`
	Content    string `json:"content"`
}

// EventID formats the canonical identifier of event seq.
func EventID(seq int) string { return fmt.Sprintf("ev-%06d", seq) }

var eventIDRe = regexp.MustCompile(`^ev-(\d{6,})$`)

// EventSeq parses a canonical event ID such as ev-000012.
func EventSeq(id string) (int, bool) {
	m := eventIDRe.FindStringSubmatch(strings.TrimSpace(id))
	if m == nil {
		return 0, false
	}
	n, err := strconv.Atoi(m[1])
	return n, err == nil && n > 0
}

func (v *Vault) eventsLogPath() string {
	return filepath.Join(v.Dir, "events", "events.jsonl")
}

// Events reads and SHA-verifies every record in events/events.jsonl.
// Missing events/events.jsonl returns nil, nil for backward compatibility.
func (v *Vault) Events() ([]Event, error) {
	f, err := os.Open(v.eventsLogPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 32<<20)
	var out []Event
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var ev Event
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			return nil, fmt.Errorf("vault: events.jsonl:%d: %w", lineNo, err)
		}
		if ev.BodySHA != "" && SHA(ev.Content) != ev.BodySHA {
			return nil, fmt.Errorf("vault: event %s failed SHA-256 integrity check", ev.ID)
		}
		out = append(out, ev)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// AppendEvents appends new immutable Event records to events/events.jsonl.
func (v *Vault) AppendEvents(inputs []Event) ([]Event, error) {
	if len(inputs) == 0 {
		return nil, nil
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.appendEventsLocked(inputs)
}

func (v *Vault) appendEventsLocked(inputs []Event) ([]Event, error) {
	if len(inputs) == 0 {
		return nil, nil
	}
	existing, err := v.Events()
	if err != nil {
		return nil, err
	}
	lastSeq := 0
	for _, e := range existing {
		if e.Seq > lastSeq {
			lastSeq = e.Seq
		}
	}
	p := v.eventsLogPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	written := make([]Event, 0, len(inputs))
	for _, in := range inputs {
		content := strings.TrimRight(in.Content, " \t\r\n")
		if content == "" && in.ToolName == "" {
			continue
		}
		lastSeq++
		kind := strings.TrimSpace(in.Kind)
		if kind == "" {
			kind = EventToolCall
		}
		turnID := strings.TrimSpace(in.TurnID)
		if turnID == "" && in.TurnSeq > 0 {
			turnID = TurnID(in.TurnSeq)
		}
		if in.TurnSeq <= 0 && turnID != "" {
			if sq, ok := TurnSeq(turnID); ok {
				in.TurnSeq = sq
			}
		}
		ev := Event{
			ID:        EventID(lastSeq),
			Seq:       lastSeq,
			SessionID: strings.TrimSpace(in.SessionID),
			TurnSeq:   in.TurnSeq,
			TurnID:    turnID,
			Kind:      kind,
			ToolName:  strings.TrimSpace(in.ToolName),
			CallID:    strings.TrimSpace(in.CallID),
			ExitCode:  in.ExitCode,
			Timestamp: strings.TrimSpace(in.Timestamp),
			Bytes:     len(content),
			BodySHA:   SHA(content),
			Content:   content,
		}
		b, merr := json.Marshal(ev)
		if merr != nil {
			return written, merr
		}
		if _, werr := f.Write(append(b, '\n')); werr != nil {
			return written, werr
		}
		written = append(written, ev)
	}
	return written, nil
}
