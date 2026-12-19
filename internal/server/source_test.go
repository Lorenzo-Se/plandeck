package server

import (
	"errors"
	"reflect"
	"testing"

	"github.com/Lorenzo-Se/plandeck/internal/roadmap"
	"github.com/Lorenzo-Se/plandeck/internal/source"
	plandeckwrite "github.com/Lorenzo-Se/plandeck/internal/write"
)

// fakeSource is a roadmap source other than the TOML source: it yields a fixed roadmap and its own notices.
type fakeSource struct {
	dir     string
	r       roadmap.Roadmap
	notices []string
}

func (f fakeSource) Kind() source.Kind                 { return "fake" }
func (f fakeSource) BranchID(id string) string         { return id }
func (f fakeSource) Key() string                       { return "fake" }
func (f fakeSource) Dir() string                       { return f.dir }
func (f fakeSource) Load() (roadmap.Roadmap, []string) { return f.r, roadmap.Check(f.r) }
func (f fakeSource) Watch() source.Live                { return fakeLive{f} }
func (f fakeSource) Begin(plandeckwrite.Change) (plandeckwrite.Tx, error) {
	return nil, errors.New("serve never writes")
}

type fakeLive struct{ f fakeSource }

func (l fakeLive) Poll() bool                      { return false }
func (l fakeLive) PollWorktrees(*source.Worktrees) {}
func (l fakeLive) Refresh()                        {}
func (l fakeLive) View(map[string]bool) source.View {
	return source.View{Roadmap: l.f.r, Problems: []string{}, Notices: l.f.notices}
}

// serveSource serves src outside git and returns a function that waits for the next event.
func serveSource(t *testing.T, src source.Source) func() roadmap.Model {
	t.Helper()
	return stream(t, Open(src), "")
}

func TestEventsFromAnotherSource(t *testing.T) {
	r := roadmap.Roadmap{Groups: []roadmap.Group{{Name: "Ungrouped", Tasks: []roadmap.Task{
		{ID: "#41", Title: "First", Status: roadmap.Done},
		{ID: "#42", Title: "Second", Status: roadmap.Open, Needs: []string{"#41"}},
	}}}}
	next := serveSource(t, fakeSource{dir: t.TempDir(), r: r, notices: []string{"issues not refreshed since 14:02: offline"}})
	m := next()
	if got := task(m, "#42"); got.State != roadmap.StateReady || !reflect.DeepEqual(got.Needs, []string{"#41"}) {
		t.Fatalf("task #42 %+v", got)
	}
	if !reflect.DeepEqual(m.Notices, []string{"issues not refreshed since 14:02: offline"}) || len(m.Problems) != 0 || len(m.Worktrees) != 0 {
		t.Fatalf("notices %q, problems %q, worktrees %+v", m.Notices, m.Problems, m.Worktrees)
	}
}
