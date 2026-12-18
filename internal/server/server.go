// Package server serves the web view and pushes the roadmap model to it whenever the roadmap source, a
// worktree or a session changes.
package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"sync"
	"time"

	"github.com/Lorenzo-Se/plandeck/internal/drift"
	"github.com/Lorenzo-Se/plandeck/internal/roadmap"
	"github.com/Lorenzo-Se/plandeck/internal/session"
	"github.com/Lorenzo-Se/plandeck/internal/source"
	"github.com/Lorenzo-Se/plandeck/internal/worktree"
	"github.com/Lorenzo-Se/plandeck/web"
)

type Server struct {
	src  source.Source
	live source.Live

	mu       sync.Mutex
	all      []entry           // every worktree, base first, with its changed files
	logs     string            // folder of the Claude Code session logs; "" when unknown
	reader   *session.Reader   // reads logs; nil when logs is ""
	sessions []session.Session // the live sessions in the worktrees of all
	active   map[string]int    // worktree root → live sessions in it; nil when logs is missing: no drift check
	polls    int
	subs     map[chan []byte]*sub
	wake     chan struct{} // a refresh was asked for: poll now rather than on the next tick
}

// entry is one worktree as the view lists it.
type entry struct {
	label string
	path  string
	base  bool
	files []worktree.FileChange
}

// sub is one event stream: the branches it leaves out and the JSON it was sent last.
type sub struct {
	exclude map[string]bool
	current []byte
}

// listEvery: the worktrees are listed again on every listEvery-th poll.
const listEvery = 4

// New serves the TOML source at path; display names the file in problems.
func New(path, display string) *Server {
	return Open(source.NewTOML(path, display))
}

// Open serves the roadmap of src.
func Open(src source.Source) *Server {
	s := &Server{src: src, live: src.Watch(), subs: map[chan []byte]*sub{}, wake: make(chan struct{}, 1)}
	if dir, err := session.ProjectsDir(); err == nil {
		s.logs, s.reader = dir, session.NewReader(dir)
	}
	s.poll(true)
	return s
}

// Watch polls the source and the worktrees every interval and sends every client its model when something
// changed, until ctx ends.
func (s *Server) Watch(ctx context.Context, every time.Duration) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
			s.poll(false) // keeps the worktrees' rhythm
			continue
		case <-tick.C:
		}
		s.polls++
		s.poll(s.polls%listEvery == 0)
	}
}

// refresh asks the source to read the roadmap again and polls at once.
func (s *Server) refresh() {
	s.live.Refresh()
	select {
	case s.wake <- struct{}{}:
	default: // a poll is asked for already
	}
}

// poll reads what changed: the roadmap, with list the worktrees and their sessions, then the worktrees'
// roadmaps; afterwards every client gets its model if it changed. Only poll writes the state, so it reads it
// without the lock and takes the lock to write; file and git access happen outside the lock.
func (s *Server) poll(list bool) {
	refresh := list // changed files are read only on the regular cadence, not on lists forced below
	if s.live.Poll() {
		list = true
	}
	var wts *source.Worktrees
	if list {
		var all []entry
		wts, all = s.listWorktrees(refresh)
		sessions, active := s.sessions, s.active
		if refresh {
			sessions, active = s.readSessions(all)
		}
		s.mu.Lock()
		s.all, s.sessions, s.active = all, sessions, active
		s.mu.Unlock()
	}
	s.live.PollWorktrees(wts)
	s.mu.Lock()
	defer s.mu.Unlock()
	for ch, sb := range s.subs {
		data := s.model(sb.exclude)
		if bytes.Equal(data, sb.current) {
			continue
		}
		sb.current = data
		select { // keep only the newest model for a slow client
		case <-ch:
		default:
		}
		ch <- data
	}
}

// listWorktrees lists the worktrees of the source's repository, and every one as an entry with its changed
// files. Without refresh it keeps the changed files it already has. Outside git it returns none.
func (s *Server) listWorktrees(refresh bool) (*source.Worktrees, []entry) {
	wts, bi, err := worktree.List(s.src.Dir())
	if err != nil {
		return &source.Worktrees{}, nil
	}
	had := map[string][]worktree.FileChange{}
	for _, e := range s.all {
		had[e.path] = e.files
	}
	files := func(dir string) []worktree.FileChange {
		if f, ok := had[dir]; ok && !refresh {
			return f
		}
		return changes(dir)
	}
	all := []entry{{label: wts[bi].Label, path: wts[bi].Path, base: true, files: files(wts[bi].Path)}}
	for i, wt := range wts {
		if i != bi {
			all = append(all, entry{label: wt.Label, path: wt.Path, files: files(wt.Path)})
		}
	}
	return &source.Worktrees{List: wts, Base: bi}, all
}

// readSessions returns the live Claude Code sessions in the worktrees of all and their count per worktree root;
// none and a nil count when the log folder is unknown or missing (Claude Code not used here), so drift is not
// checked. Only poll calls it: the Reader is not safe for concurrent use.
func (s *Server) readSessions(all []entry) ([]session.Session, map[string]int) {
	if s.reader == nil {
		return nil, nil
	}
	if info, err := os.Stat(s.logs); err != nil || !info.IsDir() {
		return nil, nil
	}
	active := map[string]int{}
	if len(all) == 0 {
		return nil, active
	}
	roots := make([]string, len(all))
	for i, e := range all {
		roots[i] = e.path
	}
	sessions := s.reader.Read(roots, time.Now())
	for _, ses := range sessions {
		active[ses.Root]++
	}
	return sessions, active
}

// sessionsByLabel returns the live sessions per worktree label, newest activity first, their times in UTC with
// milliseconds so every browser parses them. Callers hold s.mu.
func (s *Server) sessionsByLabel() map[string][]roadmap.Session {
	label := map[string]string{}
	for _, e := range s.all {
		label[e.path] = e.label
	}
	by := map[string][]roadmap.Session{}
	for _, se := range s.sessions {
		l, ok := label[se.Root]
		if !ok {
			continue
		}
		by[l] = append(by[l], roadmap.Session{ID: se.ID, Worktree: l, LastActivity: se.LastActivity.UTC().Truncate(time.Millisecond), Tool: se.Tool, Subagents: se.Subagents, Working: se.Working})
	}
	return by
}

// changes returns the changed files of the worktree at dir; none when git fails, for example because the
// worktree was just removed (the next list drops it).
func changes(dir string) []worktree.FileChange {
	files, err := worktree.Changes(dir)
	if err != nil {
		return []worktree.FileChange{}
	}
	return files
}

// model returns the JSON model of the source's view without the worktrees exclude names. Callers hold s.mu.
func (s *Server) model(exclude map[string]bool) []byte {
	v := s.live.View(exclude)
	infos := []roadmap.WorktreeInfo{}
	sessions := s.sessionsByLabel()
	for _, e := range s.all {
		files, more := e.files, 0
		if len(files) > roadmap.MaxFiles {
			files, more = files[:roadmap.MaxFiles], len(files)-roadmap.MaxFiles
		}
		_, own := v.Worktrees[e.label]
		own = own && !e.base
		infos = append(infos, roadmap.WorktreeInfo{Label: e.label, Base: e.base, Roadmap: own, Included: own && !exclude[e.label], Task: v.Tasks[e.label], Files: files, More: more, Sessions: orEmpty(sessions[e.label])})
	}
	m := roadmap.Merged{Roadmap: v.Roadmap, Origins: v.Origins, Notices: v.Notices}.Model()
	link(m.Tasks, v.RunsIn, sessions)
	m.Problems = v.Problems
	m.Worktrees = infos
	if s.active != nil {
		m.Notices = append(m.Notices, drift.Notices(m.Tasks, v.RunsIn, s.driftWorktrees(v))...)
	}
	data, err := json.Marshal(m)
	if err != nil {
		panic(err) // the model holds only strings, ints and bools
	}
	return data
}

// orEmpty returns sessions, or an empty list for nil, so the JSON holds [] rather than null.
func orEmpty(sessions []roadmap.Session) []roadmap.Session {
	if sessions == nil {
		return []roadmap.Session{}
	}
	return sessions
}

// driftWorktrees describes every worktree for the drift check: the base and worktrees without their own roadmap
// share the base's tasks, a worktree whose branch names a task or whose roadmap is merged into the view is
// checked on its own, any other is not checked. Callers hold s.mu.
func (s *Server) driftWorktrees(v source.View) []drift.Worktree {
	wts := make([]drift.Worktree, 0, len(s.all))
	for _, e := range s.all {
		kind := drift.Ignored
		w, hasRoadmap := v.Worktrees[e.label]
		_, onTask := v.Tasks[e.label]
		switch {
		case e.base:
			kind = drift.Pool
		case onTask:
			kind = drift.Own
		case !hasRoadmap:
			kind = drift.Pool
		case w.Merged:
			kind = drift.Own
		}
		wts = append(wts, drift.Worktree{Label: e.label, Base: e.base, Kind: kind, Sessions: s.active[e.path]})
	}
	return wts
}

func (s *Server) Handler() http.Handler {
	dist, err := fs.Sub(web.Dist, "dist")
	if err != nil {
		panic(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/", http.FileServerFS(dist))
	mux.HandleFunc("/api/events", s.events)
	mux.HandleFunc("POST /api/reload", s.reload)
	mux.HandleFunc("POST /api/refresh", s.focus)
	return localOnly(mux)
}

// focus answers the view when its tab gains focus: the roadmap is read again at once. The view sends the
// custom header viewHeader, which pages of other sites cannot send without asking first.
func (s *Server) focus(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get(viewHeader) != "focus" {
		http.Error(w, "plandeck refreshes for its own view only", http.StatusForbidden)
		return
	}
	s.refresh()
	w.WriteHeader(http.StatusNoContent)
}

// viewHeader marks the view's refresh request when its tab gains focus.
const viewHeader = "Plandeck-Refresh"

// projectHeader names the project a reload request is meant for: its source's key, query-escaped since a
// key may be a path with any characters. Being a custom header, it also keeps pages of other sites from
// sending the request: the browser would have to ask first, and serve does not answer.
const projectHeader = "Plandeck-Project"

// reload answers a reload request of a write command (ADR-0005): when it names this project, the roadmap is
// read again at once.
func (s *Server) reload(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get(projectHeader) != url.QueryEscape(s.src.Key()) {
		http.Error(w, "plandeck serves another project here", http.StatusConflict)
		return
	}
	s.refresh()
	w.WriteHeader(http.StatusNoContent)
}

// localOnly answers only requests addressed to this machine by name or address, so a page on another site whose
// name resolves to 127.0.0.1 (DNS rebinding) cannot read the roadmap or the changed files of the worktrees.
func localOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		switch host {
		case "127.0.0.1", "localhost", "::1":
			next.ServeHTTP(w, r)
		default:
			http.Error(w, "plandeck answers only on 127.0.0.1", http.StatusForbidden)
		}
	})
}

// events streams the model as server-sent events: once on connect, then after every change. The query
// parameter exclude, repeated, names worktrees to leave out.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	exclude := map[string]bool{}
	for _, label := range r.URL.Query()["exclude"] {
		exclude[label] = true
	}
	ch := make(chan []byte, 1)
	s.mu.Lock()
	sb := &sub{exclude: exclude, current: s.model(exclude)}
	s.subs[ch] = sb
	ch <- sb.current
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.subs, ch)
		s.mu.Unlock()
	}()
	flush := http.NewResponseController(w)
	for {
		select {
		case <-r.Context().Done():
			return
		case data := <-ch:
			if _, err := fmt.Fprintf(w, "data: %s\n\n", data); err != nil {
				return
			}
			if err := flush.Flush(); err != nil {
				return
			}
		}
	}
}

// Address is the local address serve takes for the project whose source has key: a port from 20000-29999
// derived from the key, so a project keeps its address (and the browser its settings for it) across starts.
func Address(key string) string {
	h := fnv.New32a()
	h.Write([]byte(key))
	return fmt.Sprintf("127.0.0.1:%d", 20000+h.Sum32()%10000)
}

// listen takes the project's Address; if that port is taken, any free one.
func listen(key string) (net.Listener, error) {
	if ln, err := net.Listen("tcp", Address(key)); err == nil {
		return ln, nil
	}
	return net.Listen("tcp", "127.0.0.1:0")
}

// Reload asks a serve of the project whose source has key, running on this machine, to read the roadmap again
// at once, after a write command changed it. It is silent when none runs: the view then shows the change
// whenever it starts. A serve that had to take another port than Address misses the request and shows the
// change on its next refresh.
func Reload(key string) {
	reload("http://"+Address(key), key) // nothing to tell when no serve runs
}

// reload sends the reload request to the serve at url.
func reload(serveURL, key string) error {
	req, err := http.NewRequest("POST", serveURL+"/api/reload", nil)
	if err != nil {
		return err
	}
	req.Header.Set(projectHeader, url.QueryEscape(key))
	client := http.Client{Timeout: 2 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("reload: %s", resp.Status)
	}
	return nil
}

// Run serves the view of src on the project's local port, opens it in the browser and serves until ctx ends.
func Run(ctx context.Context, src source.Source, out io.Writer) error {
	ln, err := listen(src.Key())
	if err != nil {
		return err
	}
	addr := "http://" + ln.Addr().String()
	fmt.Fprintf(out, "plandeck: %s\n", addr)
	cmd := browserCommand(runtime.GOOS, addr)
	go exec.Command(cmd[0], cmd[1:]...).Run() // without a browser the URL above is enough

	s := Open(src)
	go s.Watch(ctx, 500*time.Millisecond)
	srv := &http.Server{Handler: s.Handler()}
	go func() {
		<-ctx.Done()
		srv.Close() // Shutdown would wait for the open event streams
	}()
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// browserCommand returns the command that opens url in the default browser on goos.
func browserCommand(goos, url string) []string {
	switch goos {
	case "windows":
		return []string{"rundll32", "url.dll,FileProtocolHandler", url}
	default:
		return []string{"open", url}
	}
}
