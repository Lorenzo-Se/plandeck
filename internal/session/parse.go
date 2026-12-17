// Package session reads the live Claude Code sessions of a set of worktrees from Claude Code's local logs.
// Every call only reads; none changes a log. A log whose format it does not understand yields no session,
// never an error.
package session

import (
	"bytes"
	"encoding/json"
	"path"
	"strings"
	"time"
)

// state is what the tail of one session log tells: where the session works, when it was last active and
// which tool runs right now.
type state struct {
	cwd  string    // last working directory named in the log, "" when none
	last time.Time // newest timestamp, zero when none
	tool string    // name of the latest tool call without a result, "" when none
	// working: the session's turn is open, so the agent works rather than waits for the person
	working bool
}

// line holds the fields of a log line that parse uses; every other field is ignored.
type line struct {
	Type             string `json:"type"`
	Subtype          string `json:"subtype"`
	Cwd              string `json:"cwd"`
	Timestamp        string `json:"timestamp"`
	IsMeta           bool   `json:"isMeta"`
	IsCompactSummary bool   `json:"isCompactSummary"`
	IsAPIError       bool   `json:"isApiErrorMessage"`
	Message          struct {
		StopReason string          `json:"stop_reason"`
		Content    json.RawMessage `json:"content"` // a list of blocks, or a plain string
	} `json:"message"`
}

type block struct {
	Type      string `json:"type"`
	Text      string `json:"text"`
	ID        string `json:"id"`
	Name      string `json:"name"`
	ToolUseID string `json:"tool_use_id"`
}

// parse reads the tail of a session log: one JSON object per line. Lines that are not such an object
// (the first one, cut by the tail, or the last one, still being written) are skipped.
func parse(tail []byte) state {
	var st state
	var open []string            // ids of tool calls without a result, oldest first
	names := map[string]string{} // tool call id → tool name
	for raw := range bytes.SplitSeq(tail, []byte("\n")) {
		var l line
		if json.Unmarshal(raw, &l) != nil {
			continue
		}
		if l.Cwd != "" {
			st.cwd = l.Cwd
		}
		if t, err := time.Parse(time.RFC3339, l.Timestamp); err == nil && t.After(st.last) {
			st.last = t
		}
		if l.Type == "system" && l.Subtype == "turn_duration" || l.Type == "assistant" && endsTurn(l) {
			st.working = false
		}
		var text string
		var blocks []block
		if c := bytes.TrimSpace(l.Message.Content); len(c) > 0 && c[0] == '"' {
			json.Unmarshal(c, &text)
		} else if len(c) == 0 || c[0] != '[' || json.Unmarshal(c, &blocks) != nil {
			continue
		}
		if l.Type == "user" {
			if turn, ok := userTurn(l, text, blocks); ok {
				st.working = turn
			}
		}
		for _, b := range blocks {
			switch {
			case l.Type == "assistant" && b.Type == "tool_use" && b.ID != "":
				st.working = true // the turn's start may lie before the tail
				open = append(open, b.ID)
				names[b.ID] = b.Name
			case l.Type == "user" && b.Type == "tool_result":
				if _, ok := names[b.ToolUseID]; ok {
					delete(names, b.ToolUseID)
					for i, id := range open {
						if id == b.ToolUseID {
							open = append(open[:i], open[i+1:]...)
							break
						}
					}
				}
			}
		}
	}
	if len(open) > 0 {
		st.tool = names[open[len(open)-1]]
	}
	return st
}

// endsTurn tells whether an assistant line ends the turn: end_turn, or any other stop than a tool call, such as the
// synthetic line Claude Code writes when it gives up on an API error (stop_sequence, isApiErrorMessage).
func endsTurn(l line) bool {
	switch l.Message.StopReason {
	case "", "tool_use", "pause_turn":
		return l.IsAPIError
	}
	return true
}

// userTurn tells what a user line does to the turn: a message from the person starts it (true), an interrupt ends
// it (false); tool results, meta lines, compact summaries and local commands leave it as it is (ok false).
func userTurn(l line, text string, blocks []block) (working, ok bool) {
	if l.IsMeta || l.IsCompactSummary {
		return false, false
	}
	for _, b := range blocks {
		if b.Type == "tool_result" {
			return false, false
		}
		if b.Type == "text" && text == "" {
			text = b.Text
		}
	}
	text = strings.TrimSpace(text)
	switch {
	case strings.HasPrefix(text, "[Request interrupted by user"):
		return false, true
	case strings.HasPrefix(text, "<command-name>"), strings.HasPrefix(text, "<command-message>"), strings.HasPrefix(text, "<local-command-"),
		strings.HasPrefix(text, "<bash-"): // a ! command in bash mode: no model turn follows
		return false, false
	}
	return true, true
}

// rootOf returns the longest of roots that is cwd or a parent of it, compared by whole path segments.
// With fold (Windows) backslashes count as separators and case is ignored.
func rootOf(cwd string, roots []string, fold bool) (string, bool) {
	if cwd == "" {
		return "", false
	}
	c := normalize(cwd, fold)
	best, bestLen := "", -1
	for _, root := range roots {
		if root == "" {
			continue
		}
		r := normalize(root, fold)
		if (c == r || strings.HasPrefix(c, strings.TrimSuffix(r, "/")+"/")) && len(r) > bestLen {
			best, bestLen = root, len(r)
		}
	}
	return best, bestLen >= 0
}

func normalize(p string, fold bool) string {
	if fold {
		p = strings.ToLower(strings.ReplaceAll(p, `\`, "/"))
	}
	return path.Clean(p)
}
