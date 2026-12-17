package session

import (
	"strings"
	"testing"
	"time"
)

// lines joins log lines into a tail as Claude Code writes it: one JSON object per line.
func lines(ls ...string) []byte {
	return []byte(strings.Join(ls, "\n") + "\n")
}

func ts(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestParseRunningTool(t *testing.T) {
	st := parse(lines(
		`{"type":"assistant","cwd":"/r/a","timestamp":"2026-12-17T10:00:00Z","message":{"content":[{"type":"tool_use","id":"a","name":"Bash","input":{"command":"ls"}}]}}`,
		`{"type":"user","cwd":"/r/a","timestamp":"2026-12-17T10:00:01Z","message":{"content":[{"type":"tool_result","tool_use_id":"a","content":"x"}]}}`,
		`{"type":"assistant","cwd":"/r/a/sub","timestamp":"2026-12-17T10:00:02Z","message":{"content":[{"type":"thinking"},{"type":"tool_use","id":"b","name":"Read"}]}}`,
	))
	if st.tool != "Read" || st.cwd != "/r/a/sub" || !st.last.Equal(ts("2026-12-17T10:00:02Z")) {
		t.Fatalf("got %+v", st)
	}
}

func TestParseNoOpenTool(t *testing.T) {
	st := parse(lines(
		`{"type":"assistant","cwd":"/r/a","timestamp":"2026-12-17T10:00:00Z","message":{"content":[{"type":"tool_use","id":"a","name":"Bash"},{"type":"tool_use","id":"b","name":"Grep"}]}}`,
		`{"type":"user","cwd":"/r/a","timestamp":"2026-12-17T10:00:01Z","message":{"content":[{"type":"tool_result","tool_use_id":"b"},{"type":"tool_result","tool_use_id":"a"}]}}`,
		`{"type":"assistant","cwd":"/r/a","timestamp":"2026-12-17T10:00:02Z","message":{"content":[{"type":"text","text":"done"}]}}`,
	))
	if st.tool != "" {
		t.Fatalf("tool %q, want none", st.tool)
	}
}

func TestParseOpenToolBeforeAnsweredOne(t *testing.T) {
	st := parse(lines(
		`{"type":"assistant","cwd":"/r/a","timestamp":"2026-12-17T10:00:00Z","message":{"content":[{"type":"tool_use","id":"a","name":"Agent"}]}}`,
		`{"type":"assistant","cwd":"/r/a","timestamp":"2026-12-17T10:00:01Z","message":{"content":[{"type":"tool_use","id":"b","name":"Bash"}]}}`,
		`{"type":"user","cwd":"/r/a","timestamp":"2026-12-17T10:00:02Z","message":{"content":[{"type":"tool_result","tool_use_id":"b"}]}}`,
	))
	if st.tool != "Agent" {
		t.Fatalf("tool %q, want Agent", st.tool)
	}
}

func TestParseSkipsBrokenLines(t *testing.T) {
	st := parse([]byte(`ll,"cwd":"/x"}` + "\n" +
		`{"type":"attachment","cwd":"/r/a","timestamp":"2026-12-17T10:00:00Z"}` + "\n" +
		`not json` + "\n" +
		`{"type":"user","cwd":"/r/a","timestamp":"2026-12-17T10:00:05Z","message":{"content":"hi"}}` + "\n" +
		`{"type":"assi`))
	if st.cwd != "/r/a" || !st.last.Equal(ts("2026-12-17T10:00:05Z")) {
		t.Fatalf("got %+v", st)
	}
}

func TestParseStringContent(t *testing.T) {
	st := parse(lines(`{"type":"user","cwd":"/r/a","timestamp":"2026-12-17T10:00:00Z","message":{"content":"hello"}}`))
	if st.cwd != "/r/a" || st.tool != "" {
		t.Fatalf("got %+v", st)
	}
}

func TestParseNoCwd(t *testing.T) {
	st := parse(lines(
		`{"type":"ai-title","aiTitle":"x","sessionId":"s"}`,
		`{"type":"last-prompt","lastPrompt":"y","sessionId":"s"}`,
	))
	if st.cwd != "" || !st.last.IsZero() {
		t.Fatalf("got %+v", st)
	}
}

func TestRootOf(t *testing.T) {
	cases := []struct {
		cwd   string
		roots []string
		fold  bool
		want  string
		ok    bool
	}{
		{"/r/main/sub", []string{"/r/main"}, false, "/r/main", true},
		{"/r/main/.claude/worktrees/x/y", []string{"/r/main", "/r/main/.claude/worktrees/x"}, false, "/r/main/.claude/worktrees/x", true},
		{"/r/main/.claude/worktrees/x/y", []string{"/r/main/.claude/worktrees/x", "/r/main"}, false, "/r/main/.claude/worktrees/x", true},
		{"/r/plandeck-old", []string{"/r/plandeck"}, false, "", false},
		{"/r/main", []string{"/r/main"}, false, "/r/main", true},
		{"/r/main/", []string{"/r/main"}, false, "/r/main", true},
		{`C:\Users\Me\Repo\sub`, []string{`c:\users\me\repo`}, true, `c:\users\me\repo`, true},
		{`C:\Users\Me\Repo2`, []string{`c:\users\me\repo`}, true, "", false},
		{"/R/Main", []string{"/r/main"}, false, "", false},
		{"", []string{"/r/main"}, false, "", false},
	}
	for _, c := range cases {
		got, ok := rootOf(c.cwd, c.roots, c.fold)
		if got != c.want || ok != c.ok {
			t.Errorf("rootOf(%q, %q, %v) = %q, %v; want %q, %v", c.cwd, c.roots, c.fold, got, ok, c.want, c.ok)
		}
	}
}

const (
	userMsg   = `{"type":"user","cwd":"/r/a","timestamp":"2026-12-17T10:00:00Z","message":{"content":"do it"}}`
	toolUse   = `{"type":"assistant","cwd":"/r/a","timestamp":"2026-12-17T10:00:01Z","message":{"content":[{"type":"tool_use","id":"a","name":"Bash"}]}}`
	toolDone  = `{"type":"user","cwd":"/r/a","timestamp":"2026-12-17T10:00:02Z","message":{"content":[{"type":"tool_result","tool_use_id":"a"}]}}`
	endTurn   = `{"type":"assistant","cwd":"/r/a","timestamp":"2026-12-17T10:00:03Z","message":{"stop_reason":"end_turn","content":[{"type":"text","text":"done"}]}}`
	duration  = `{"type":"system","subtype":"turn_duration","cwd":"/r/a","timestamp":"2026-12-17T10:00:04Z"}`
	interrupt = `{"type":"user","cwd":"/r/a","timestamp":"2026-12-17T10:00:04Z","message":{"content":[{"type":"text","text":"[Request interrupted by user]"}]}}`
)

func working(t *testing.T, want bool, ls ...string) {
	t.Helper()
	if got := parse(lines(ls...)).working; got != want {
		t.Fatalf("working %v, want %v", got, want)
	}
}

func TestParseWorkingAfterUserTurn(t *testing.T) { working(t, true, userMsg) }
func TestParseNotWorkingAfterEndTurn(t *testing.T) {
	working(t, false, userMsg, toolUse, toolDone, endTurn)
}
func TestParseNotWorkingAfterTurnDuration(t *testing.T) { working(t, false, userMsg, duration) }
func TestParseNotWorkingAfterInterrupt(t *testing.T)    { working(t, false, userMsg, toolUse, interrupt) }
func TestParseWorkingOnToolUse(t *testing.T)            { working(t, true, toolUse) }
func TestParseToolResultKeepsTurn(t *testing.T)         { working(t, true, userMsg, toolUse, toolDone) }
func TestParseNoLinesNotWorking(t *testing.T)           { working(t, false) }

func TestParseMetaLinesDoNotStartTurn(t *testing.T) {
	working(t, false, userMsg, endTurn,
		`{"type":"user","isMeta":true,"cwd":"/r/a","timestamp":"2026-12-17T10:00:05Z","message":{"content":"caveat"}}`,
		`{"type":"user","cwd":"/r/a","timestamp":"2026-12-17T10:00:06Z","message":{"content":"<command-name>/clear</command-name>"}}`,
		`{"type":"user","isCompactSummary":true,"cwd":"/r/a","timestamp":"2026-12-17T10:00:07Z","message":{"content":"summary"}}`,
	)
}

// Claude Code ends a turn it gave up on (rate limit, overloaded) with a synthetic assistant line, not end_turn.
func TestParseNotWorkingAfterApiError(t *testing.T) {
	working(t, false, userMsg, toolUse, toolDone,
		`{"type":"assistant","isApiErrorMessage":true,"cwd":"/r/a","timestamp":"2026-12-17T10:00:03Z","message":{"model":"<synthetic>","stop_reason":"stop_sequence","content":[{"type":"text","text":"API Error"}]}}`)
}

func TestParseToolUseStopReasonKeepsTurn(t *testing.T) {
	working(t, true, userMsg,
		`{"type":"assistant","cwd":"/r/a","timestamp":"2026-12-17T10:00:01Z","message":{"stop_reason":"tool_use","content":[{"type":"tool_use","id":"a","name":"Bash"}]}}`,
		toolDone)
}

// A ! command in Claude Code's bash mode is logged as user lines, but no model turn follows.
func TestParseBashModeDoesNotStartTurn(t *testing.T) {
	working(t, false, userMsg, endTurn,
		`{"type":"user","cwd":"/r/a","timestamp":"2026-12-17T10:00:05Z","message":{"content":"<bash-input>ls</bash-input>"}}`,
		`{"type":"user","cwd":"/r/a","timestamp":"2026-12-17T10:00:06Z","message":{"content":"<bash-stdout>a</bash-stdout><bash-stderr></bash-stderr>"}}`)
}
