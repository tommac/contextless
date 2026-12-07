package vault

import (
	"strings"
	"time"
)

// TranscriptMessage is one message decoded by a transcript importer.
type TranscriptMessage struct {
	Role      string `json:"role"`
	Content   string `json:"content"`
	SessionID string `json:"session_id,omitempty"`
	Author    string `json:"author,omitempty"`
	// Timestamp is when the message was written (RFC 3339), if known.
	Timestamp string `json:"timestamp,omitempty"`
}

// ImportTranscript appends messages in order under the same writer lock,
// allocating IDs from one scan of the existing filenames. On a write error
// the count is the number of complete turn files already appended.
func (v *Vault) ImportTranscript(msgs []TranscriptMessage) (int, error) {
	turnsAdded, _, err := v.ImportTranscriptWithEvents("", msgs, nil)
	return turnsAdded, err
}

// ImportTranscriptWithEvents appends messages with explicit session attribution
// and links any raw tool/command events (by TurnOffset) to the newly created
// turn sequence numbers in events/events.jsonl.
func (v *Vault) ImportTranscriptWithEvents(defaultSessionID string, msgs []TranscriptMessage, rawEvents []RawEventInput) (int, int, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	seq, err := v.lastSeq()
	if err != nil {
		return 0, 0, err
	}
	n := 0
	var last string
	lastSeqAssigned := seq
	offsetToSeq := make(map[int]int, len(msgs))
	defaultSess := strings.TrimSpace(defaultSessionID)

	for idx, m := range msgs {
		role := RoleUser
		switch strings.ToLower(m.Role) {
		case "assistant", "ai", "model", "bot":
			role = RoleAssistant
		case "system":
			continue
		}
		body := strings.TrimSpace(m.Content)
		if body == "" {
			continue
		}
		reply := ""
		if role == RoleAssistant {
			reply = last
		}
		created := time.Now()
		if at, err := time.Parse(time.RFC3339Nano, m.Timestamp); err == nil {
			created = at
		}
		sessID := strings.TrimSpace(m.SessionID)
		if sessID == "" {
			sessID = defaultSess
		}
		author := strings.TrimSpace(m.Author)
		if author == "" {
			author = "imported"
		}
		seq++
		t, err := v.appendTurnInSession(seq, sessID, role, author, "", reply, body, created)
		if err != nil {
			return n, 0, err
		}
		offsetToSeq[idx] = t.Seq
		lastSeqAssigned = t.Seq
		last = t.ID
		n++
	}

	evAdded := 0
	if len(rawEvents) > 0 {
		toAppend := make([]Event, 0, len(rawEvents))
		for _, re := range rawEvents {
			tSeq := offsetToSeq[re.TurnOffset]
			if tSeq == 0 {
				// Walk backward to the nearest non-skipped turn, else lastSeqAssigned.
				for back := re.TurnOffset - 1; back >= 0; back-- {
					if s, ok := offsetToSeq[back]; ok {
						tSeq = s
						break
					}
				}
				if tSeq == 0 {
					for fwd := re.TurnOffset + 1; fwd < len(msgs); fwd++ {
						if s, ok := offsetToSeq[fwd]; ok {
							tSeq = s
							break
						}
					}
				}
				if tSeq == 0 {
					tSeq = lastSeqAssigned
				}
			}
			sessID := strings.TrimSpace(re.SessionID)
			if sessID == "" {
				sessID = defaultSess
			}
			toAppend = append(toAppend, Event{
				SessionID: sessID,
				TurnSeq:   tSeq,
				TurnID:    TurnID(tSeq),
				Kind:      re.Kind,
				ToolName:  re.ToolName,
				CallID:    re.CallID,
				ExitCode:  re.ExitCode,
				Timestamp: re.Timestamp,
				Content:   re.Content,
			})
		}
		written, eerr := v.appendEventsLocked(toAppend)
		if eerr != nil {
			return n, len(written), eerr
		}
		evAdded = len(written)
	}
	return n, evAdded, nil
}
