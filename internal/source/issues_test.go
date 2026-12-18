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
