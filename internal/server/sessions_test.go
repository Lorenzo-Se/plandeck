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

// withA returns a roadmap holding task a in status, or no task when status is "".
func withA(status roadmap.Status) roadmap.Roadmap {
	if status == "" {
		return roadmap.Roadmap{}
	}
	return roadmap.Roadmap{Groups: []roadmap.Group{{Name: "G", Tasks: []roadmap.Task{{ID: "a", Title: "A", Status: status}}}}}
}

// linked runs link on task a in state with origins and returns the ids of its sessions.
func linked(state roadmap.State, origins []roadmap.Origin, base roadmap.Roadmap, branches []roadmap.Branch) []string {
	tasks := []roadmap.TaskView{{ID: "a", State: state, Origins: origins, Sessions: []roadmap.Session{}}}
	link(tasks, base, "main", branches, map[string][]roadmap.Session{"main": {m1}, "feature": {f1}})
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

func TestLinkBaseRunning(t *testing.T) {
	check(t, linked(roadmap.StateRunning, nil, withA(roadmap.Running), nil), "m1")
}

func TestLinkOriginRunning(t *testing.T) {
	branches := []roadmap.Branch{{Label: "feature", Fork: withA(roadmap.Open), Tree: withA(roadmap.Running)}}
	origins := []roadmap.Origin{{Branch: "feature", Status: roadmap.Running}}
	check(t, linked(roadmap.StateRunning, origins, withA(roadmap.Open), branches), "f1")
}

func TestLinkNewAndRunning(t *testing.T) {
	origins := []roadmap.Origin{{Branch: "feature", New: true}}
	running := []roadmap.Branch{{Label: "feature", Tree: withA(roadmap.Running)}}
	check(t, linked(roadmap.StateRunning, origins, withA(""), running), "f1")
	open := []roadmap.Branch{{Label: "feature", Tree: withA(roadmap.Open)}}
	check(t, linked(roadmap.StateRunning, origins, withA(""), open))
}

// A worktree whose roadmap says running only because it forked when the task was running does not work on it.
func TestLinkIgnoresInheritedRunning(t *testing.T) {
	branches := []roadmap.Branch{{Label: "feature", Fork: withA(roadmap.Running), Tree: withA(roadmap.Running)}}
	check(t, linked(roadmap.StateRunning, nil, withA(roadmap.Running), branches), "m1")
	// the branch also edited the note: it has an origin, but without a status
	origins := []roadmap.Origin{{Branch: "feature", Fields: []string{"note"}}}
	check(t, linked(roadmap.StateRunning, origins, withA(roadmap.Running), branches), "m1")
}

func TestLinkOnlyRunningTasks(t *testing.T) {
	check(t, linked(roadmap.StateDone, nil, withA(roadmap.Running), nil))
}

func TestLinkNewestFirst(t *testing.T) {
	branches := []roadmap.Branch{{Label: "feature", Fork: withA(roadmap.Open), Tree: withA(roadmap.Running)}}
	origins := []roadmap.Origin{{Branch: "feature", Status: roadmap.Running}}
	check(t, linked(roadmap.StateRunning, origins, withA(roadmap.Running), branches), "f1", "m1")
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
