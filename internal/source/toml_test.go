package source

import (
	"reflect"
	"testing"

	"github.com/Lorenzo-Se/plandeck/internal/roadmap"
)

// withA returns a roadmap holding task a in status, or no task when status is "".
func withA(status roadmap.Status) roadmap.Roadmap {
	if status == "" {
		return roadmap.Roadmap{}
	}
	return roadmap.Roadmap{Groups: []roadmap.Group{{Name: "G", Tasks: []roadmap.Task{{ID: "a", Title: "A", Status: status}}}}}
}

// in returns the worktrees task a, in status in the merged roadmap with origins, runs in.
func in(status roadmap.Status, origins []roadmap.Origin, base roadmap.Roadmap, branches []roadmap.Branch) []string {
	labels := runsIn(withA(status), map[string][]roadmap.Origin{"a": origins}, base, "main", branches)["a"]
	if labels == nil {
		return []string{}
	}
	return labels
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

func TestRunsInBaseRunning(t *testing.T) {
	check(t, in(roadmap.Running, nil, withA(roadmap.Running), nil), "main")
}

func TestRunsInOriginRunning(t *testing.T) {
	branches := []roadmap.Branch{{Label: "feature", Fork: withA(roadmap.Open), Tree: withA(roadmap.Running)}}
	origins := []roadmap.Origin{{Branch: "feature", Status: roadmap.Running}}
	check(t, in(roadmap.Running, origins, withA(roadmap.Open), branches), "feature")
}

func TestRunsInNewAndRunning(t *testing.T) {
	origins := []roadmap.Origin{{Branch: "feature", New: true}}
	running := []roadmap.Branch{{Label: "feature", Tree: withA(roadmap.Running)}}
	check(t, in(roadmap.Running, origins, withA(""), running), "feature")
	open := []roadmap.Branch{{Label: "feature", Tree: withA(roadmap.Open)}}
	check(t, in(roadmap.Running, origins, withA(""), open))
}

// A worktree whose roadmap says running only because it forked when the task was running does not work on it.
func TestRunsInIgnoresInheritedRunning(t *testing.T) {
	branches := []roadmap.Branch{{Label: "feature", Fork: withA(roadmap.Running), Tree: withA(roadmap.Running)}}
	check(t, in(roadmap.Running, nil, withA(roadmap.Running), branches), "main")
	// the branch also edited the note: it has an origin, but without a status
	origins := []roadmap.Origin{{Branch: "feature", Fields: []string{"note"}}}
	check(t, in(roadmap.Running, origins, withA(roadmap.Running), branches), "main")
}

func TestRunsInOnlyRunningTasks(t *testing.T) {
	check(t, in(roadmap.Done, nil, withA(roadmap.Running), nil))
}

func TestRunsInBaseAndBranch(t *testing.T) {
	branches := []roadmap.Branch{{Label: "feature", Fork: withA(roadmap.Open), Tree: withA(roadmap.Running)}}
	origins := []roadmap.Origin{{Branch: "feature", Status: roadmap.Running}}
	check(t, in(roadmap.Running, origins, withA(roadmap.Running), branches), "main", "feature")
}
