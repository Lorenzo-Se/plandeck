package source

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Lorenzo-Se/plandeck/internal/issuehost"
	"github.com/Lorenzo-Se/plandeck/internal/roadmap"
)

var today = time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

func issue(n int, state issuehost.State, closedOn string, labels ...string) issuehost.Issue {
	i := issuehost.Issue{Number: n, Title: "Task " + string(rune('A'+n)), State: state, Labels: labels,
		URL: "https://github.com/acme/garden/issues/" + string(rune('0'+n))}
	if closedOn != "" {
		d, err := time.Parse("2006-01-02", closedOn)
		if err != nil {
			panic(err)
		}
		i.ClosedAt = d
	}
	if state == issuehost.Dropped {
		i.Reason = "not planned"
	}
	return i
}

func load(t *testing.T, issues ...issuehost.Issue) roadmap.Roadmap {
	t.Helper()
	src := NewIssues(issuehost.NewFake(issues...), "github.com/acme/garden", t.TempDir(), func() time.Time { return today })
	r, problems := src.Load()
	if len(problems) > 0 {
		t.Fatalf("problems %q", problems)
	}
	return r
}

// layout lists each group as "name: #1 #2".
func layout(r roadmap.Roadmap) []string {
	var out []string
	for _, g := range r.Groups {
		var ids []string
		for _, t := range g.Tasks {
			ids = append(ids, t.ID+"="+string(t.Status))
		}
		out = append(out, g.Name+": "+strings.Join(ids, " "))
	}
	return out
}

func TestIssuesLoadedAndGrouped(t *testing.T) {
	r := load(t,
		issue(1, issuehost.Closed, "2025-03-01", "group:Old"),               // outside the window, named by nobody open
		issue(2, issuehost.Closed, "2026-10-01", "group:Done"),              // in the window: a group with only done tasks
		issue(3, issuehost.Closed, "2024-05-05", "group:Build"),             // outside the window, but #4 and #6 name it
		issue(4, issuehost.Open, "", "group:Build", "running", "needs:#3"),  // running
		issue(5, issuehost.Dropped, "2026-12-01", "group:Build"),            // dropped: left out
		issue(6, issuehost.Open, "", "group:Build", "after:#3", "needs:#2"), // a closed task in another group
		issue(7, issuehost.Open, "", "ready-for-agent"),                     // no group
		issue(8, issuehost.Open, "", "group:Alpha"),                         // later open number than Build
		issue(9, issuehost.Closed, "2026-12-10", "group:Alpha", "needs:#1"), // closed: its dependency outside the window is left out
	)
	want := []string{
		"Build: #3=done #4=running #6=open",
		"Alpha: #8=open #9=done",
		"Done: #2=done",
		"Ungrouped: #7=open",
	}
	if got := layout(r); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
	six := r.Groups[0].Tasks[2]
	if !reflect.DeepEqual(six.Needs, []string{"#2"}) || !reflect.DeepEqual(six.After, []string{"#3"}) || six.Title != "Task G" {
		t.Fatalf("#6 = %+v", six)
	}
	if nine := r.Groups[1].Tasks[1]; len(nine.Needs) != 0 {
		t.Fatalf("#9 = %+v", nine)
	}
}

func TestIssueNoteIsShortenedBodyAndLink(t *testing.T) {
	long := strings.Repeat("word ", 60) // 300 characters
	for _, tc := range []struct{ body, want string }{
		{"", "https://github.com/acme/garden/issues/1"},
		{"## What to build\n\nRead the `roadmap`\nfrom issues.\n\n### Notes\n#6 comes first.",
			"Read the `roadmap` from issues. #6 comes first. https://github.com/acme/garden/issues/1"},
		{long, strings.Repeat("word ", 39) + "word… https://github.com/acme/garden/issues/1"},
	} {
		i := issue(1, issuehost.Open, "")
		i.Body = tc.body
		if got := load(t, i).Groups[0].Tasks[0].Note; got != tc.want {
			t.Errorf("body %q: got %q", tc.body, got)
		}
	}
}

// child returns i as a sub-issue of parent in the same repository.
func child(i issuehost.Issue, parent int) issuehost.Issue {
	i.Parent = parent
	return i
}

// taskOf finds the task id in r.
func taskOf(t *testing.T, r roadmap.Roadmap, id string) roadmap.Task {
	t.Helper()
	for _, g := range r.Groups {
		for _, task := range g.Tasks {
			if task.ID == id {
				return task
			}
		}
	}
	t.Fatalf("no task %s in %q", id, layout(r))
	return roadmap.Task{}
}

func loadWithProblems(issues ...issuehost.Issue) (roadmap.Roadmap, []string) {
	src := NewIssues(issuehost.NewFake(issues...), "github.com/acme/garden", "", func() time.Time { return today })
	return src.Load()
}

func TestSubIssueHasItsParentIssueAsParent(t *testing.T) {
	r := load(t,
		issue(1, issuehost.Open, ""),
		child(issue(2, issuehost.Open, "", "part-of:#3"), 1), // the part-of label means nothing
		issue(3, issuehost.Open, ""),
		issue(4, issuehost.Open, "", "part-of:#1"),
	)
	for id, want := range map[string]string{"#1": "", "#2": "#1", "#3": "", "#4": ""} {
		if got := taskOf(t, r, id).Parent; got != want {
			t.Errorf("%s part of %q, want %q", id, got, want)
		}
	}
}

func TestParentInAnotherRepositoryIsShownNotCounted(t *testing.T) {
	i := issue(1, issuehost.Open, "")
	i.OutsideParent = "octo/elsewhere#12"
	r := load(t, i)
	if got := taskOf(t, r, "#1"); got.Parent != "" || got.OutsideParent != "octo/elsewhere#12" {
		t.Fatalf("#1 = %+v", got)
	}
}

func TestDroppedParentWithOpenChildrenIsAProblem(t *testing.T) {
	r, problems := loadWithProblems(
		issue(1, issuehost.Dropped, "2024-01-01"), // outside the window, loaded for its open children
		child(issue(2, issuehost.Open, ""), 1),
		child(issue(3, issuehost.Open, "", "running"), 1),
		child(issue(4, issuehost.Closed, "2026-12-01"), 1), // a done child of a Dropped Parent is history
	)
	want := []string{
		"#2: part of #1, which was closed as not planned",
		"#3: part of #1, which was closed as not planned",
	}
	if !reflect.DeepEqual(problems, want) {
		t.Fatalf("problems %q", problems)
	}
	if got := taskOf(t, r, "#4"); got.Parent != "" {
		t.Fatalf("#4 = %+v", got)
	}
}

func TestClosedParentsOfOpenTasksAreLoadedWhateverTheirAgeAndDepth(t *testing.T) {
	r := load(t,
		issue(1, issuehost.Closed, "2024-01-01"),           // grandparent, outside the window
		child(issue(2, issuehost.Closed, "2024-02-01"), 1), // parent, outside the window
		child(issue(3, issuehost.Open, ""), 2),             // open task
		issue(4, issuehost.Closed, "2024-03-01"),           // parent only of a closed task: not loaded
		child(issue(5, issuehost.Closed, "2026-12-01"), 4), // closed in the window
		child(issue(6, issuehost.Closed, "2026-12-01"), 3), // closed child of an open parent
		issue(7, issuehost.Closed, "2024-04-01"),           // grandparent of #9, outside the window
		child(issue(8, issuehost.Closed, "2026-12-02"), 7), // parent of #9, closed in the window
		child(issue(9, issuehost.Open, ""), 8),
	)
	if got := layout(r); !reflect.DeepEqual(got, []string{"Ungrouped: #1=done #2=done #3=open #5=done #6=done #7=done #8=done #9=open"}) {
		t.Fatalf("got %q", got)
	}
	for id, want := range map[string]string{"#2": "#1", "#3": "#2", "#5": "", "#6": "#3", "#8": "#7", "#9": "#8"} {
		if got := taskOf(t, r, id).Parent; got != want {
			t.Errorf("%s part of %q, want %q", id, got, want)
		}
	}
}
