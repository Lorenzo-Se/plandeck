package server

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/Lorenzo-Se/plandeck/internal/roadmap"
	"github.com/Lorenzo-Se/plandeck/internal/session"
)

var (
	t0 = time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	m1 = roadmap.Session{ID: "m1", Worktree: "main", LastActivity: t0}
	f1 = roadmap.Session{ID: "f1", Worktree: "feature", LastActivity: t0.Add(time.Minute)}
)

// linked runs link on task a in state, running in the worktrees labels, and returns the ids of its sessions.
func linked(state roadmap.State, labels ...string) []string {
	tasks := []roadmap.TaskView{{ID: "a", State: state, Sessions: []roadmap.Session{}}}
	link(tasks, map[string][]string{"a": labels}, map[string][]roadmap.Session{"main": {m1}, "feature": {f1}})
	ids := []string{}
	for _, s := range tasks[0].Sessions {
		ids = append(ids, s.ID)
	}
	return ids
}

func check(t *testing.T, got []string, want ...string) {
	t.Helper()
	if want == nil {
		want = []string{}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestLinkOnlyRunningTasks(t *testing.T) {
	check(t, linked(roadmap.StateDone, "main"))
}

func TestLinkNewestFirst(t *testing.T) {
	check(t, linked(roadmap.StateRunning, "main", "feature"), "f1", "m1")
}

// A last activity taken from a log's modification time has nanoseconds and a local offset; the model sends it
// as UTC with milliseconds, a form every browser's Date.parse reads.
func TestSessionTimeIsPortable(t *testing.T) {
	mod := time.Date(2026, 12, 17, 22, 0, 0, 123456789, time.FixedZone("CET", 3600))
	s := &Server{all: []entry{{label: "main", path: "/r"}}, sessions: []session.Session{{ID: "s1", Root: "/r", LastActivity: mod}}}
	data, err := json.Marshal(s.sessionsByLabel()["main"][0].LastActivity)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(data); got != `"2026-12-17T21:00:00.123Z"` {
		t.Fatalf("got %s", got)
	}
}
