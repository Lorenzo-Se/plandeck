package server

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Lorenzo-Se/plandeck/internal/issuehost"
	"github.com/Lorenzo-Se/plandeck/internal/roadmap"
	"github.com/Lorenzo-Se/plandeck/internal/source"
)

// clock is a clock the test moves by hand.
type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// host is an issue host whose issues the test replaces, that counts the reads and that can hold reads
// until the test lets them go, as a slow network does.
type host struct {
	issuehost.Host // serve never writes (ADR-0005): the write operations are left nil
	mu             sync.Mutex
	fake           *issuehost.Fake
	reads          int
	gate           chan struct{} // nil: reads answer at once
}

func newHost(issues ...issuehost.Issue) *host { return &host{fake: issuehost.NewFake(issues...)} }

func (h *host) set(issues ...issuehost.Issue) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.fake = issuehost.NewFake(issues...)
}

func (h *host) fail(err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.fake.Fail(err)
}

// hold makes later reads wait until release is called or the test ends; they answer what the host held
// when they began.
func (h *host) hold(t *testing.T) (release func()) {
	gate := make(chan struct{})
	release = sync.OnceFunc(func() {
		h.mu.Lock()
		h.gate = nil
		h.mu.Unlock()
		close(gate)
	})
	t.Cleanup(release)
	h.mu.Lock()
	defer h.mu.Unlock()
	h.gate = gate
	return release
}

func (h *host) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.reads
}

func (h *host) current() *issuehost.Fake {
	h.mu.Lock()
	h.reads++
	fake, gate := h.fake, h.gate
	h.mu.Unlock()
	if gate != nil {
		<-gate
	}
	return fake
}

func (h *host) Issues(since time.Time) ([]issuehost.Issue, error) { return h.current().Issues(since) }
func (h *host) Lookup(numbers []int) ([]issuehost.Issue, error)   { return h.current().Lookup(numbers) }

// at1402 is the clock of the refresh tests: 14:02, when the issues are read first.
func at1402() *clock { return &clock{now: time.Date(2026, 12, 18, 14, 2, 0, 0, time.UTC)} }

// serveHost serves the issue source of github.com/o/r on h, for the project at dir, with the clock c, and
// returns a function that waits for the next event and the server's URL.
func serveHost(t *testing.T, dir string, h *host, c *clock) (func() roadmap.Model, string) {
	t.Helper()
	return streamAt(t, Open(source.NewIssues(h, "github.com/o/r", dir, c.Now)), "")
}

func titled(title string) func(roadmap.Model) bool {
	return func(m roadmap.Model) bool { return task(m, "#1").Title == title }
}

func TestIssuesRefreshEvery30Seconds(t *testing.T) {
	h, c := newHost(issue(1, "First", false)), at1402()
	next, _ := serveHost(t, t.TempDir(), h, c)
	if m := next(); task(m, "#1").Title != "First" {
		t.Fatalf("tasks %+v", m.Tasks)
	}
	h.set(issue(1, "Renamed", false))
	c.advance(29 * time.Second)
	time.Sleep(100 * time.Millisecond) // ten polls
	if n := h.count(); n != 1 {
		t.Fatalf("%d reads before 30 s", n)
	}
	c.advance(time.Second)
	await(t, next, titled("Renamed"))
}

func TestIssuesKeepLastStateWhenRefreshFails(t *testing.T) {
	h, c := newHost(issue(1, "First", false)), at1402()
	next, _ := serveHost(t, t.TempDir(), h, c)
	next()
	h.fail(errors.New("gh: offline"))
	c.advance(30 * time.Second)
	m := await(t, next, func(m roadmap.Model) bool { return len(m.Notices) > 0 })
	if want := []string{"issues not refreshed since 14:02: gh: offline"}; !reflect.DeepEqual(m.Notices, want) {
		t.Fatalf("notices %q, want %q", m.Notices, want)
	}
	if task(m, "#1").Title != "First" || len(m.Problems) != 0 {
		t.Fatalf("tasks %+v, problems %q", m.Tasks, m.Problems)
	}

	h.set(issue(1, "Back", false)) // the host answers again
	c.advance(30 * time.Second)
	m = await(t, next, titled("Back"))
	if len(m.Notices) != 0 {
		t.Fatalf("notices %q", m.Notices)
	}
}

func TestIssuesFirstReadFailingIsAProblem(t *testing.T) {
	h, c := newHost(issue(1, "First", false)), at1402()
	h.fail(errors.New("gh not logged in: run gh auth login"))
	next, _ := serveHost(t, t.TempDir(), h, c)
	if m := next(); !reflect.DeepEqual(m.Problems, []string{"gh not logged in: run gh auth login"}) || len(m.Notices) != 0 {
		t.Fatalf("problems %q, notices %q", m.Problems, m.Notices)
	}
	h.set(issue(1, "First", false))
	c.advance(30 * time.Second)
	if m := await(t, next, titled("First")); len(m.Problems) != 0 {
		t.Fatalf("problems %q", m.Problems)
	}
}

func TestWorktreesUpdateWhileIssuesAreRead(t *testing.T) {
	path, _, _ := gitRepo(t)
	base := filepath.Dir(filepath.Dir(path))
	h, c := newHost(issue(1, "First", false)), at1402()
	next, _ := serveHost(t, base, h, c)
	next()
	h.hold(t) // the next read of the issues hangs
	c.advance(30 * time.Second)
	for h.count() < 2 {
		time.Sleep(10 * time.Millisecond)
	}
	if err := os.WriteFile(filepath.Join(base, "new.go"), []byte("package x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	await(t, next, func(m roadmap.Model) bool {
		return slices.Contains(changed(worktreeInfo(m, "main").Files), "untracked new.go")
	})
}

func TestReloadRequestRefreshesAtOnce(t *testing.T) {
	h, c := newHost(issue(1, "First", false)), at1402()
	next, url := serveHost(t, t.TempDir(), h, c)
	next()
	h.set(issue(1, "Renamed", false))
	if err := reload(url, "github.com/o/r"); err != nil {
		t.Fatal(err)
	}
	await(t, next, titled("Renamed"))
}

func TestReloadRequestOfAnotherProjectIsRefused(t *testing.T) {
	h, c := newHost(issue(1, "First", false)), at1402()
	next, url := serveHost(t, t.TempDir(), h, c)
	next()
	if err := reload(url, "github.com/o/other"); err == nil {
		t.Fatal("reload of another project accepted")
	}
	time.Sleep(100 * time.Millisecond) // ten polls
	if n := h.count(); n != 1 {
		t.Fatalf("%d reads", n)
	}
}

func TestReloadDuringARefreshReadsAgain(t *testing.T) {
	h, c := newHost(issue(1, "First", false)), at1402()
	next, url := serveHost(t, t.TempDir(), h, c)
	next()
	release := h.hold(t)
	c.advance(30 * time.Second)
	for h.count() < 2 { // a refresh began before the write below
		time.Sleep(10 * time.Millisecond)
	}
	h.set(issue(1, "Renamed", false))
	if err := reload(url, "github.com/o/r"); err != nil {
		t.Fatal(err)
	}
	release()
	await(t, next, titled("Renamed"))
}

// focus sends what the view sends when its tab gains focus, with the view's header or, as a page of another
// site could, without it; it returns the status.
func focus(t *testing.T, url string, fromView bool) int {
	t.Helper()
	req, err := http.NewRequest("POST", url+"/api/refresh", nil)
	if err != nil {
		t.Fatal(err)
	}
	if fromView {
		req.Header.Set("Plandeck-Refresh", "focus")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

func TestTabFocusRefreshesAtOnce(t *testing.T) {
	h, c := newHost(issue(1, "First", false)), at1402()
	next, url := serveHost(t, t.TempDir(), h, c)
	next()
	h.set(issue(1, "Renamed", false))
	if code := focus(t, url, false); code != http.StatusForbidden {
		t.Fatalf("without the view's header: %d", code)
	}
	time.Sleep(100 * time.Millisecond) // ten polls
	if n := h.count(); n != 1 {
		t.Fatalf("%d reads", n)
	}
	if code := focus(t, url, true); code != http.StatusNoContent {
		t.Fatalf("status %d", code)
	}
	await(t, next, titled("Renamed"))
}
