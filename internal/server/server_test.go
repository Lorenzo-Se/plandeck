package server

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Lorenzo-Se/plandeck/internal/roadmap"
	"github.com/Lorenzo-Se/plandeck/internal/source"
	"github.com/Lorenzo-Se/plandeck/internal/worktree"
)

func gardenshare(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("../../testdata/gardenshare/docs/roadmap.toml")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// write replaces path atomically, the way editors save, so the watcher never sees a half-written file.
func write(t *testing.T, path, content string) {
	t.Helper()
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, path); err != nil {
		t.Fatal(err)
	}
}

// start serves a roadmap holding content and returns its path and a function that waits for the next SSE event.
func start(t *testing.T, content string) (path string, next func() roadmap.Model) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "docs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path = filepath.Join(dir, "roadmap.toml")
	write(t, path, content)
	return path, serve(t, path, "")
}

// serve serves the roadmap at path, opens /api/events with query and returns a function that waits for the next event.
func serve(t *testing.T, path, query string) func() roadmap.Model {
	t.Helper()
	return stream(t, Open(source.NewTOML(path, "docs/roadmap.toml")), query)
}

// stream serves s, opens /api/events with query and returns a function that waits for the next event.
func stream(t *testing.T, s *Server, query string) func() roadmap.Model {
	t.Helper()
	next, _ := streamAt(t, s, query)
	return next
}

// streamAt is stream that also returns the server's URL.
func streamAt(t *testing.T, s *Server, query string) (next func() roadmap.Model, url string) {
	t.Helper()
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel) // runs before ts.Close, which waits for the open event stream
	go s.Watch(ctx, 10*time.Millisecond)

	req, err := http.NewRequestWithContext(ctx, "GET", ts.URL+"/api/events"+query, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content type %q", ct)
	}
	events := make(chan roadmap.Model)
	go func() {
		defer resp.Body.Close()
		lines := bufio.NewScanner(resp.Body)
		lines.Buffer(nil, 1<<20)
		for lines.Scan() {
			data, ok := strings.CutPrefix(lines.Text(), "data: ")
			if !ok {
				continue
			}
			var m roadmap.Model
			if err := json.Unmarshal([]byte(data), &m); err != nil {
				t.Errorf("event %q: %v", data, err)
				return
			}
			select {
			case events <- m:
			case <-ctx.Done():
				return
			}
		}
	}()
	return func() roadmap.Model {
		t.Helper()
		select {
		case m := <-events:
			return m
		case <-time.After(2 * time.Second):
			t.Fatal("no event within 2s")
			return roadmap.Model{}
		}
	}, ts.URL
}

func task(m roadmap.Model, id string) roadmap.TaskView {
	for _, t := range m.Tasks {
		if t.ID == id {
			return t
		}
	}
	return roadmap.TaskView{}
}

func TestEventsSendsModelImmediately(t *testing.T) {
	_, next := start(t, gardenshare(t))
	m := next()
	if len(m.Tasks) != 35 || m.Problems == nil || len(m.Problems) != 0 {
		t.Fatalf("tasks %d, problems %#v", len(m.Tasks), m.Problems)
	}
	if m.Worktrees == nil || len(m.Worktrees) != 0 || m.Notices == nil || len(m.Notices) != 0 {
		t.Fatalf("outside git: worktrees %#v, notices %#v", m.Worktrees, m.Notices)
	}
}

func TestEventsOnChange(t *testing.T) {
	content := gardenshare(t)
	path, next := start(t, content)
	next()
	// Git may check the fixture out with CRLF, so find T.4's status without spelling out line endings.
	before, after, ok := strings.Cut(content, `id = "T.4"`)
	if !ok || !strings.Contains(after, `status = "open"`) {
		t.Fatal("T.4 not found in fixture")
	}
	changed := before + `id = "T.4"` + strings.Replace(after, `status = "open"`, `status = "done"`, 1)
	write(t, path, changed)
	if got := task(next(), "T.4").Status; got != roadmap.Done {
		t.Fatalf("T.4 status %q", got)
	}
}

func TestEventsKeepLastValidOnError(t *testing.T) {
	content := gardenshare(t)
	path, next := start(t, content)
	next()
	broken := strings.Replace(content, "needs = [\"T.4\", \"T.7\"]", "needs = [\"T.4\", \"T.7\", \"T.8\"]", 1)
	if broken == content {
		t.Fatal("needs of H.7 not found in fixture")
	}
	write(t, path, broken)
	m := next()
	if !slices.Contains(m.Problems, `H.7: needs unknown id "T.8"`) || len(m.Tasks) != 35 {
		t.Fatalf("tasks %d, problems %q", len(m.Tasks), m.Problems)
	}
}

func TestEventsRecoverAfterRemove(t *testing.T) {
	content := gardenshare(t)
	path, next := start(t, content)
	next()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if m := next(); len(m.Problems) != 1 || len(m.Tasks) != 35 {
		t.Fatalf("after remove: tasks %d, problems %q", len(m.Tasks), m.Problems)
	}
	write(t, path, content)
	if m := next(); len(m.Problems) != 0 || len(m.Tasks) != 35 {
		t.Fatalf("after restore: tasks %d, problems %q", len(m.Tasks), m.Problems)
	}
}

// A file that cannot be read for a moment, as when a writer on Windows holds it locked, is read
// again on the next poll even though its time and size stay the same.
func TestEventsRecoverAfterReadError(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("chmod cannot make a file unreadable on windows")
	}
	content := gardenshare(t)
	path, next := start(t, content)
	next()
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(content), 0o000); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, path); err != nil {
		t.Fatal(err)
	}
	if m := next(); len(m.Problems) != 1 || len(m.Tasks) != 35 {
		t.Fatalf("unreadable: tasks %d, problems %q", len(m.Tasks), m.Problems)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if m := next(); len(m.Problems) != 0 || len(m.Tasks) != 35 {
		t.Fatalf("readable again: tasks %d, problems %q", len(m.Tasks), m.Problems)
	}
}

func TestEventsRemoveAfterError(t *testing.T) {
	path, next := start(t, "[[group]\n")
	if m := next(); len(m.Problems) != 1 {
		t.Fatalf("invalid: problems %q", m.Problems)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if m := next(); len(m.Problems) != 1 || m.Problems[0] != "docs/roadmap.toml: file not found" {
		t.Fatalf("after remove: problems %q", m.Problems)
	}
}

func TestEventsInvalidAtStart(t *testing.T) {
	_, next := start(t, "[[group]]\nname = \"A\"\n"+
		"[[group.task]]\nid = \"a\"\ntitle = \"a\"\nstatus = \"open\"\nneeds = [\"b\"]\n"+
		"[[group.task]]\nid = \"b\"\ntitle = \"b\"\nstatus = \"open\"\nneeds = [\"a\"]\n")
	m := next()
	if m.Tasks == nil || len(m.Tasks) != 0 || len(m.Problems) != 1 || !strings.HasPrefix(m.Problems[0], "cycle: ") {
		t.Fatalf("tasks %#v, problems %q", m.Tasks, m.Problems)
	}
}

func TestServesIndex(t *testing.T) {
	ts := httptest.NewServer(Open(source.NewTOML("unused", "docs/roadmap.toml")).Handler())
	defer ts.Close()
	resp, err := http.Get(ts.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html") {
		t.Fatalf("status %d, content type %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
}

// Each project gets the same port on every start, so the browser keeps its settings for it.
func TestListenUsesPortFromPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "docs", "roadmap.toml")
	first, err := listen(path)
	if err != nil {
		t.Fatal(err)
	}
	port := first.Addr().(*net.TCPAddr).Port
	first.Close()
	if port < 20000 || port >= 30000 {
		t.Fatalf("port %d outside 20000-29999", port)
	}
	again, err := listen(path)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if p := again.Addr().(*net.TCPAddr).Port; p != port {
		t.Fatalf("second start on port %d, first on %d", p, port)
	}
}

func TestListenFallsBackWhenTaken(t *testing.T) {
	path := filepath.Join(t.TempDir(), "docs", "roadmap.toml")
	first, err := listen(path)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second, err := listen(path)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	if second.Addr().String() == first.Addr().String() {
		t.Fatal("both on the same address")
	}
}

func TestBrowserCommand(t *testing.T) {
	u := "http://127.0.0.1:4711"
	if got, want := browserCommand("darwin", u), []string{"open", u}; !slices.Equal(got, want) {
		t.Errorf("darwin: got %q, want %q", got, want)
	}
	if got, want := browserCommand("windows", u), []string{"rundll32", "url.dll,FileProtocolHandler", u}; !slices.Equal(got, want) {
		t.Errorf("windows: got %q, want %q", got, want)
	}
}

const small = `[[group]]
name = "A"

[[group.task]]
id = "a"
title = "First"
status = "open"

[[group.task]]
id = "b"
title = "Second"
status = "open"
needs = ["a"]
`

// setA returns small with task a in status.
func setA(status string) string {
	return strings.Replace(small, `status = "open"`, `status = "`+status+`"`, 1)
}

// gitRepo creates a repository holding small, committed, and returns the path of its roadmap and a
// function that adds a worktree on a new branch and returns the path of the worktree's roadmap.
func gitRepo(t *testing.T) (path string, add func(branch string) string, git func(args ...string)) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	claude := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", claude) // no session logs unless a test writes them with active
	if err := os.Mkdir(filepath.Join(claude, "projects"), 0o755); err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	base := filepath.Join(tmp, "main")
	git = func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", base, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if err := os.MkdirAll(filepath.Join(base, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	path = filepath.Join(base, "docs", "roadmap.toml")
	write(t, path, small)
	git("init", "-q", "-b", "main")
	git("add", ".")
	git("commit", "-q", "-m", "init")
	add = func(branch string) string {
		t.Helper()
		dir := filepath.Join(tmp, branch)
		git("worktree", "add", "-q", "-b", branch, dir)
		return filepath.Join(dir, "docs", "roadmap.toml")
	}
	return path, add, git
}

// active writes a Claude Code session log, modified now, whose working directory is dir.
func active(t *testing.T, dir string) {
	t.Helper()
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	logs := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects", "x")
	if err := os.MkdirAll(logs, 0o755); err != nil {
		t.Fatal(err)
	}
	line := fmt.Sprintf(`{"type":"user","cwd":%q,"timestamp":%q}`+"\n", dir, time.Now().UTC().Format(time.RFC3339))
	if err := os.WriteFile(filepath.Join(logs, fmt.Sprintf("s%d.jsonl", time.Now().UnixNano())), []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
}

// labels returns the labels of the model's worktrees.
func labels(m roadmap.Model) []string {
	l := []string{}
	for _, w := range m.Worktrees {
		l = append(l, w.Label)
	}
	return l
}

// changed words files as "status path".
func changed(files []worktree.FileChange) []string {
	l := []string{}
	for _, f := range files {
		l = append(l, f.Status+" "+f.Path)
	}
	return l
}

// await returns the first event for which ok holds.
func await(t *testing.T, next func() roadmap.Model, ok func(roadmap.Model) bool) roadmap.Model {
	t.Helper()
	for {
		if m := next(); ok(m) {
			return m
		}
	}
}

func TestEventsMergeWorktree(t *testing.T) {
	path, add, _ := gitRepo(t)
	wt := add("feature")
	write(t, wt, setA("running"))
	active(t, filepath.Dir(filepath.Dir(wt)))
	m := await(t, serve(t, path, ""), func(m roadmap.Model) bool { return task(m, "a").Status == roadmap.Running })
	if got := task(m, "a").Origins; !reflect.DeepEqual(got, []roadmap.Origin{{Branch: "feature", Status: roadmap.Running, Fields: []string{}}}) {
		t.Fatalf("origins %+v", got)
	}
	if len(m.Worktrees) != 2 || len(m.Notices) != 0 {
		t.Fatalf("worktrees %+v, notices %q", m.Worktrees, m.Notices)
	}
	b, f := m.Worktrees[0], m.Worktrees[1]
	if b.Label != "main" || !b.Base || b.Roadmap || b.Included || b.Files == nil || len(b.Files) != 0 || b.More != 0 {
		t.Fatalf("base %+v", b)
	}
	if f.Label != "feature" || f.Base || !f.Roadmap || !f.Included || !reflect.DeepEqual(changed(f.Files), []string{"modified docs/roadmap.toml"}) {
		t.Fatalf("feature %+v", f)
	}
}

func TestEventsExclude(t *testing.T) {
	path, add, _ := gitRepo(t)
	write(t, add("feature"), setA("running"))
	m := await(t, serve(t, path, "?exclude=feature&exclude=gone"), func(m roadmap.Model) bool { return len(m.Worktrees) > 1 })
	if f := m.Worktrees[1]; task(m, "a").Status != roadmap.Open || f.Label != "feature" || !f.Roadmap || f.Included {
		t.Fatalf("a %s, worktrees %+v", task(m, "a").Status, m.Worktrees)
	}
}

func TestEventsNewWorktreeAppears(t *testing.T) {
	path, add, _ := gitRepo(t)
	next := serve(t, path, "")
	if m := next(); !reflect.DeepEqual(labels(m), []string{"main"}) {
		t.Fatalf("worktrees %+v", m.Worktrees)
	}
	write(t, add("feature"), setA("done"))
	await(t, next, func(m roadmap.Model) bool { return task(m, "a").Status == roadmap.Done })
}

func TestEventsWorktreeRemoved(t *testing.T) {
	path, add, git := gitRepo(t)
	wt := add("feature")
	write(t, wt, setA("running"))
	active(t, filepath.Dir(filepath.Dir(wt)))
	next := serve(t, path, "")
	await(t, next, func(m roadmap.Model) bool { return task(m, "a").Status == roadmap.Running })
	git("worktree", "remove", "--force", filepath.Dir(filepath.Dir(wt)))
	m := await(t, next, func(m roadmap.Model) bool {
		if len(m.Notices) > 0 {
			t.Fatalf("notices while the worktree goes away: %q", m.Notices)
		}
		return reflect.DeepEqual(labels(m), []string{"main"})
	})
	if task(m, "a").Status != roadmap.Open || len(m.Notices) != 0 {
		t.Fatalf("a %s, notices %q", task(m, "a").Status, m.Notices)
	}
}

func TestEventsBrokenWorktreeKeepsLastValid(t *testing.T) {
	path, add, _ := gitRepo(t)
	wt := add("feature")
	write(t, wt, setA("running"))
	active(t, filepath.Dir(filepath.Dir(wt)))
	next := serve(t, path, "")
	await(t, next, func(m roadmap.Model) bool { return task(m, "a").Status == roadmap.Running })
	write(t, wt, "[[group")
	m := await(t, next, func(m roadmap.Model) bool { return len(m.Notices) > 0 })
	if task(m, "a").Status != roadmap.Running || len(m.Notices) != 1 ||
		!strings.HasPrefix(m.Notices[0], "feature: docs/roadmap.toml:") || !strings.HasSuffix(m.Notices[0], "(showing its last valid state)") {
		t.Fatalf("a %s, notices %q", task(m, "a").Status, m.Notices)
	}
}

func TestEventsWorktreeWithoutRoadmap(t *testing.T) {
	path, add, _ := gitRepo(t)
	wt := add("feature")
	if err := os.Remove(wt); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(filepath.Dir(wt)), "x.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := await(t, serve(t, path, ""), func(m roadmap.Model) bool { return len(m.Worktrees) == 2 })
	f := m.Worktrees[1]
	if f.Label != "feature" || f.Roadmap || f.Included || !reflect.DeepEqual(changed(f.Files), []string{"deleted docs/roadmap.toml", "untracked x.txt"}) {
		t.Fatalf("feature %+v", f)
	}
	if task(m, "a").Status != roadmap.Open || len(m.Notices) != 0 {
		t.Fatalf("a %s, notices %q", task(m, "a").Status, m.Notices)
	}
}

func TestEventsFilesCapped(t *testing.T) {
	path, _, _ := gitRepo(t)
	base := filepath.Dir(filepath.Dir(path))
	for i := range 105 {
		if err := os.WriteFile(filepath.Join(base, fmt.Sprintf("f%03d.txt", i)), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	m := serve(t, path, "")()
	if len(m.Worktrees) != 1 || len(m.Worktrees[0].Files) != 100 || m.Worktrees[0].More != 5 {
		t.Fatalf("worktrees %d, files %d, more %d", len(m.Worktrees), len(m.Worktrees[0].Files), m.Worktrees[0].More)
	}
}

// A page on another site whose name resolves to 127.0.0.1 (DNS rebinding) must not read the model.
func TestRejectsForeignHost(t *testing.T) {
	path, _ := start(t, small)
	ts := httptest.NewServer(Open(source.NewTOML(path, "docs/roadmap.toml")).Handler())
	t.Cleanup(ts.Close)
	for host, want := range map[string]int{"evil.example": http.StatusForbidden, "evil.example:80": http.StatusForbidden, "localhost:1": http.StatusOK, "[::1]:1": http.StatusOK} {
		req, err := http.NewRequest("GET", ts.URL+"/", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = host
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("host %q: status %d, want %d", host, resp.StatusCode, want)
		}
	}
}

// A roadmap file that stays missing forces a list on every poll; the changed files are still read only on
// the regular list cadence, so git does not run for every worktree twice a second.
func TestChangesOnlyOnRegularList(t *testing.T) {
	path, add, _ := gitRepo(t)
	wt := add("feature")
	write(t, wt, small)
	s := Open(source.NewTOML(path, "docs/roadmap.toml"))
	if err := os.Remove(wt); err != nil {
		t.Fatal(err)
	}
	base := filepath.Dir(filepath.Dir(path))
	if err := os.WriteFile(filepath.Join(base, "x.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	files := func() []string {
		var m roadmap.Model
		s.mu.Lock()
		err := json.Unmarshal(s.model(nil), &m)
		s.mu.Unlock()
		if err != nil {
			t.Fatal(err)
		}
		return changed(m.Worktrees[0].Files)
	}
	s.poll(false)
	if got := files(); len(got) != 0 {
		t.Fatalf("forced list read changes: %q", got)
	}
	s.poll(true)
	if got := files(); !reflect.DeepEqual(got, []string{"untracked x.txt"}) {
		t.Fatalf("regular list: %q", got)
	}
}

// TestMain points CLAUDE_CONFIG_DIR at an empty folder, so no test reads the developer's real session logs.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "plandeck-claude")
	if err != nil {
		panic(err)
	}
	os.Setenv("CLAUDE_CONFIG_DIR", dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// sessionLog writes the log of session id working in cwd, active now, under configDir; with tool a call to it
// still runs.
func sessionLog(t *testing.T, configDir, id, cwd, tool string) {
	t.Helper()
	dir := filepath.Join(configDir, "projects", "x")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	ts := time.Now().UTC().Format(time.RFC3339)
	log := fmt.Sprintf(`{"type":"user","cwd":%q,"timestamp":%q,"message":{"content":"x"}}`+"\n", cwd, ts)
	if tool != "" {
		log += fmt.Sprintf(`{"type":"assistant","cwd":%q,"timestamp":%q,"message":{"content":[{"type":"tool_use","id":"t","name":%q}]}}`+"\n", cwd, ts, tool)
	}
	if err := os.WriteFile(filepath.Join(dir, id+".jsonl"), []byte(log), 0o644); err != nil {
		t.Fatal(err)
	}
}

// sessionIDs words sessions as "id@worktree:tool".
func sessionIDs(sessions []roadmap.Session) []string {
	l := []string{}
	for _, s := range sessions {
		l = append(l, s.ID+"@"+s.Worktree+":"+s.Tool)
	}
	return l
}

func TestEventsSessionsAtWorktree(t *testing.T) {
	path, add, git := gitRepo(t)
	base := filepath.Dir(filepath.Dir(path))
	feature := filepath.Dir(filepath.Dir(add("feature")))
	nested := filepath.Join(base, ".claude", "worktrees", "nested")
	git("worktree", "add", "-q", "-b", "nested", nested)
	config := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", config)
	sessionLog(t, config, "s1", filepath.Join(base, "docs"), "")
	sessionLog(t, config, "s2", feature, "Bash")
	sessionLog(t, config, "s3", nested, "")
	m := await(t, serve(t, path, ""), func(m roadmap.Model) bool { return len(m.Worktrees) == 3 })
	got := map[string][]string{}
	for _, w := range m.Worktrees {
		got[w.Label] = sessionIDs(w.Sessions)
	}
	want := map[string][]string{"main": {"s1@main:"}, "feature": {"s2@feature:Bash"}, "nested": {"s3@nested:"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q\nwant %q", got, want)
	}
	for _, w := range m.Worktrees {
		if w.Label == "feature" && !w.Sessions[0].Working {
			t.Fatalf("s2 has a running tool but is not working: %+v", w.Sessions[0])
		}
	}
}

func TestEventsNoSessionsWithoutProjects(t *testing.T) {
	path, _, _ := gitRepo(t)
	m := serve(t, path, "")()
	for _, w := range m.Worktrees {
		if w.Sessions == nil || len(w.Sessions) != 0 {
			t.Fatalf("worktree %s sessions %#v", w.Label, w.Sessions)
		}
	}
	for _, task := range m.Tasks {
		if task.Sessions == nil || len(task.Sessions) != 0 {
			t.Fatalf("task %s sessions %#v", task.ID, task.Sessions)
		}
	}
}

func TestEventsSessionsOnRunningTask(t *testing.T) {
	path, add, _ := gitRepo(t)
	wt := add("feature")
	write(t, wt, setA("running"))
	config := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", config)
	sessionLog(t, config, "f1", filepath.Dir(filepath.Dir(wt)), "")
	m := await(t, serve(t, path, ""), func(m roadmap.Model) bool { return task(m, "a").Status == roadmap.Running })
	if got := sessionIDs(task(m, "a").Sessions); !reflect.DeepEqual(got, []string{"f1@feature:"}) {
		t.Fatalf("a sessions %q", got)
	}
	if got := task(m, "b").Sessions; got == nil || len(got) != 0 {
		t.Fatalf("b sessions %#v", got)
	}
	m = await(t, serve(t, path, "?exclude=feature"), func(m roadmap.Model) bool { return len(m.Worktrees) == 2 })
	if got := task(m, "a").Sessions; task(m, "a").Status != roadmap.Open || len(got) != 0 {
		t.Fatalf("excluded: a %s, sessions %#v", task(m, "a").Status, got)
	}
	if got := sessionIDs(m.Worktrees[1].Sessions); !reflect.DeepEqual(got, []string{"f1@feature:"}) {
		t.Fatalf("excluded worktree sessions %q", got)
	}
}

func TestEventsDrift(t *testing.T) {
	path, add, _ := gitRepo(t)
	wt := add("feature")
	write(t, wt, setA("running"))
	next := serve(t, path, "")
	notices := func(want ...string) func(roadmap.Model) bool {
		return func(m roadmap.Model) bool {
			return reflect.DeepEqual(m.Notices, want) || len(want) == 0 && len(m.Notices) == 0
		}
	}
	await(t, next, notices("a is running in feature, but no Claude Code session is active there"))
	active(t, filepath.Dir(filepath.Dir(wt)))
	await(t, next, notices())
	active(t, filepath.Dir(filepath.Dir(path)))
	await(t, next, notices("A Claude Code session works in main, but no task is running there"))
}

func TestEventsNoDriftWithoutSessionLogs(t *testing.T) {
	path, add, _ := gitRepo(t)
	if err := os.Remove(filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects")); err != nil {
		t.Fatal(err)
	}
	write(t, add("feature"), setA("running"))
	m := await(t, serve(t, path, ""), func(m roadmap.Model) bool { return task(m, "a").Status == roadmap.Running })
	if len(m.Notices) != 0 {
		t.Fatalf("notices without Claude Code session logs: %q", m.Notices)
	}
}

// The view shows where a task belongs: its Parent, and on a Parent its children in file order.
func TestEventsParents(t *testing.T) {
	_, next := start(t, `[[group]]
name = "A"
[[group.task]]
id = "A.1"
title = "Garden app"
status = "done"
[[group.task]]
id = "A.2"
title = "Harvest posts"
status = "open"
part_of = "A.1"
[[group.task]]
id = "A.3"
title = "Photo upload"
status = "open"
part_of = "A.2"
[[group.task]]
id = "A.4"
title = "Pickup point"
status = "open"
part_of = "A.1"
`)
	m := next()
	if len(m.Problems) != 0 {
		t.Fatalf("problems: %q", m.Problems)
	}
	for _, c := range []struct {
		id, parent string
		children   []string
	}{
		{"A.1", "", []string{"A.2", "A.4"}},
		{"A.2", "A.1", []string{"A.3"}},
		{"A.3", "A.2", []string{}},
		{"A.4", "A.1", []string{}},
	} {
		got := task(m, c.id)
		if got.Parent != c.parent || !reflect.DeepEqual(got.Children, c.children) {
			t.Errorf("%s: parent %q children %q, want %q %q", c.id, got.Parent, got.Children, c.parent, c.children)
		}
	}
	if s := task(m, "A.2").State; s != roadmap.StateReady {
		t.Errorf("A.2 under a done Parent: state %s, want ready", s)
	}
}
