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
}

// line holds the fields of a log line that parse uses; every other field is ignored.
type line struct {
	Type      string `json:"type"`
	Cwd       string `json:"cwd"`
	Timestamp string `json:"timestamp"`
	Message   struct {
		Content json.RawMessage `json:"content"` // a list of blocks, or a plain string
	} `json:"message"`
}

type block struct {
	Type      string `json:"type"`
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
		var blocks []block
		if c := bytes.TrimSpace(l.Message.Content); len(c) == 0 || c[0] != '[' || json.Unmarshal(c, &blocks) != nil {
			continue
		}
		for _, b := range blocks {
			switch {
			case l.Type == "assistant" && b.Type == "tool_use" && b.ID != "":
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
