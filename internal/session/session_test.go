package session

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)

// write creates path with content and the given modification time, creating its folders.
func write(t *testing.T, path string, content []byte, mod time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, mod, mod); err != nil {
		t.Fatal(err)
	}
}

// entry is a log line of type user in cwd at t.
func entry(cwd string, t time.Time) string {
	return fmt.Sprintf(`{"type":"user","cwd":%q,"timestamp":%q,"message":{"content":"x"}}`, cwd, t.Format(time.RFC3339))
}

func TestReadAssignsSessionsToRoots(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "-r-a", "s1.jsonl"), lines(entry("/r/a/sub", now.Add(-time.Hour))), now.Add(-time.Hour))
	write(t, filepath.Join(dir, "-r-b", "s2.jsonl"), lines(
		entry("/r/b", now.Add(-time.Minute)),
		`{"type":"assistant","cwd":"/r/b","timestamp":"`+now.Add(-time.Minute).Format(time.RFC3339)+`","message":{"content":[{"type":"tool_use","id":"t","name":"Edit"}]}}`,
	), now.Add(-time.Minute))
	write(t, filepath.Join(dir, "-r-b", "notes.txt"), []byte("x"), now)
	got := NewReader(dir).Read([]string{"/r/a", "/r/b"}, now)
	want := []Session{
		{ID: "s2", Root: "/r/b", LastActivity: now.Add(-time.Minute), Tool: "Edit", Working: true},
		{ID: "s1", Root: "/r/a", LastActivity: now.Add(-time.Hour)}, // its turn is open, but silent for longer than StaleWorking
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

func TestReadSkipsOldLogs(t *testing.T) {
	dir := t.TempDir()
	old := now.Add(-3 * time.Hour)
	write(t, filepath.Join(dir, "-r-a", "s1.jsonl"), lines(entry("/r/a", old)), old)
	if got := NewReader(dir).Read([]string{"/r/a"}, now); len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
}

// Claude Code appends lines without a timestamp (api-request-route, tools-used) to the log of a session idle
// for days, so a fresh modification time alone does not make it live.
func TestReadSkipsIdleLogWithFreshMetadata(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "-r-a", "s1.jsonl"), lines(entry("/r/a", now.Add(-34*time.Hour)), `{"type":"api-request-route","sessionId":"s1"}`), now)
	if got := NewReader(dir).Read([]string{"/r/a"}, now); len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestReadSkipsForeignCwd(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "-elsewhere", "s1.jsonl"), lines(entry("/elsewhere", now)), now)
	write(t, filepath.Join(dir, "-r-a", "s2.jsonl"), lines(`{"type":"ai-title","aiTitle":"x"}`), now)
	if got := NewReader(dir).Read([]string{"/r/a"}, now); len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestReadOnlyTail(t *testing.T) {
	dir := t.TempDir()
	var b strings.Builder
	// a tool call at the start that never gets a result: seen only when the whole file is read
	b.WriteString(`{"type":"assistant","cwd":"/r/a","timestamp":"2026-12-17T11:00:00Z","message":{"content":[{"type":"tool_use","id":"t","name":"Bash"}]}}` + "\n")
	pad := `{"type":"attachment","pad":"` + strings.Repeat("x", 1000) + `"}` + "\n"
	for b.Len() < TailBytes+len(pad) {
		b.WriteString(pad)
	}
	b.WriteString(entry("/r/a", now.Add(-time.Minute)) + "\n")
	write(t, filepath.Join(dir, "-r-a", "s1.jsonl"), []byte(b.String()), now)
	got := NewReader(dir).Read([]string{"/r/a"}, now)
	if len(got) != 1 || got[0].Tool != "" || !got[0].LastActivity.Equal(now.Add(-time.Minute)) {
		t.Fatalf("got %+v", got)
	}
}

func TestReadCountsRunningSubagents(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "-r-a", "s1.jsonl"), lines(entry("/r/a", now)), now)
	sub := filepath.Join(dir, "-r-a", "s1", "subagents")
	old := now.Add(-3 * time.Hour)
	write(t, filepath.Join(sub, "agent-a.jsonl"), lines(entry("/r/a", now)), now)
	write(t, filepath.Join(sub, "agent-a.meta.json"), []byte(`{"agentType":"x","finished":false}`), now)
	write(t, filepath.Join(sub, "agent-b.jsonl"), lines(entry("/r/a", now)), now)
	write(t, filepath.Join(sub, "agent-b.meta.json"), []byte(`{"finished":true}`), now)
	write(t, filepath.Join(sub, "agent-c.jsonl"), lines(entry("/r/a", now)), now)
	write(t, filepath.Join(sub, "agent-d.jsonl"), lines(entry("/r/a", old)), old)
	write(t, filepath.Join(sub, "agent-d.meta.json"), []byte(`{"finished":false}`), old)
	got := NewReader(dir).Read([]string{"/r/a"}, now)
	if len(got) != 1 || got[0].Subagents != 2 {
		t.Fatalf("got %+v", got)
	}
}

func TestReadResolvesSymlinkedCwd(t *testing.T) {
	tmp := t.TempDir()
	real := filepath.Join(tmp, "real")
	if err := os.Mkdir(real, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(tmp, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skip("symlinks not available:", err)
	}
	root, err := filepath.EvalSymlinks(real)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(tmp, "projects")
	write(t, filepath.Join(dir, "-link", "s1.jsonl"), lines(entry(link, now)), now)
	got := NewReader(dir).Read([]string{root}, now)
	if len(got) != 1 || got[0].Root != root {
		t.Fatalf("got %+v", got)
	}
}

func TestReadMissingDir(t *testing.T) {
	if got := NewReader(filepath.Join(t.TempDir(), "missing")).Read([]string{"/r/a"}, now); got != nil {
		t.Fatalf("got %+v", got)
	}
}

func TestProjectsDir(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	if got, err := ProjectsDir(); err != nil || got != filepath.Join(cfg, "projects") {
		t.Fatalf("got %q, %v", got, err)
	}
	home := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if got, err := ProjectsDir(); err != nil || got != filepath.Join(home, ".claude", "projects") {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestReadSubagentStoppedByUserNotRunning(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "-r-a", "s1.jsonl"), lines(entry("/r/a", now)), now)
	sub := filepath.Join(dir, "-r-a", "s1", "subagents")
	write(t, filepath.Join(sub, "agent-a.jsonl"), lines(entry("/r/a", now)), now)
	write(t, filepath.Join(sub, "agent-a.meta.json"), []byte(`{"agentType":"x","stoppedByUser":true}`), now)
	got := NewReader(dir).Read([]string{"/r/a"}, now)
	if len(got) != 1 || got[0].Subagents != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestReaderReusesUnchangedLogs(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "-r", "s1.jsonl")
	roots := []string{"/r/a", "/r/b"}
	write(t, path, lines(entry("/r/a", now)), now)
	r := NewReader(dir)
	if got := r.Read(roots, now); len(got) != 1 || got[0].Root != "/r/a" {
		t.Fatalf("first read: %+v", got)
	}
	// same size and modification time: the log counts as unchanged and is not read again
	write(t, path, lines(entry("/r/b", now)), now)
	if got := r.Read(roots, now); len(got) != 1 || got[0].Root != "/r/a" {
		t.Fatalf("unchanged log: %+v", got)
	}
	write(t, path, lines(entry("/r/b", now)), now.Add(-time.Second))
	if got := r.Read(roots, now); len(got) != 1 || got[0].Root != "/r/b" {
		t.Fatalf("changed log: %+v", got)
	}
}

// An open turn silent for StaleWorking is a killed terminal, not work; the flip reaches the view because Read
// recomputes it on every call.
func TestReadStaleTurnNotWorking(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "-r-a", "fresh.jsonl"), lines(entry("/r/a", now.Add(-29*time.Minute))), now.Add(-29*time.Minute))
	write(t, filepath.Join(dir, "-r-a", "stale.jsonl"), lines(entry("/r/a", now.Add(-31*time.Minute))), now.Add(-31*time.Minute))
	got := map[string]bool{}
	for _, s := range NewReader(dir).Read([]string{"/r/a"}, now) {
		got[s.ID] = s.Working
	}
	if !reflect.DeepEqual(got, map[string]bool{"fresh": true, "stale": false}) {
		t.Fatalf("working %v", got)
	}
}
