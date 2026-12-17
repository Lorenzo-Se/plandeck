// Package server serves the web view and pushes the roadmap model to it whenever the file, or the
// roadmap of another worktree of the same repository, changes.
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
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/Lorenzo-Se/plandeck/internal/drift"
	"github.com/Lorenzo-Se/plandeck/internal/roadmap"
	"github.com/Lorenzo-Se/plandeck/internal/session"
	"github.com/Lorenzo-Se/plandeck/internal/worktree"
	"github.com/Lorenzo-Se/plandeck/web"
)

type Server struct {
	path, display string

	mu       sync.Mutex
	stamp    stamp
	retry    bool              // the last load had problems, so load again on the next poll
	base     roadmap.Roadmap   // last valid roadmap of the base file
	problems []string          // problems of the base file, empty when it is valid
	repo     repo              // the git repository of the base; zero outside git
	trees    []*tree           // the other worktrees that have the roadmap, in git's order
	all      []entry           // every worktree, base first, with its changed files
	logs     string            // folder of the Claude Code session logs; "" when unknown
	reader   *session.Reader   // reads logs; nil when logs is ""
	sessions []session.Session // the live sessions in the worktrees of all
	active   map[string]int    // worktree root → live sessions in it; nil when logs is missing: no drift check
	polls    int
	subs     map[chan []byte]*sub
}

// stamp identifies a version of the file; a change in either field means it was written.
type stamp struct {
	mod  time.Time
	size int64
}

// repo is where the base sits in its git repository.
type repo struct {
	root, label, head string
	rel               string // the roadmap's path relative to root, slash-separated
}

// tree is another worktree: where its roadmap is, its fork point roadmap and its last valid roadmap.
type tree struct {
	label, path string
	stamp       stamp
	retry       bool
	forkKey     string          // worktree head and base head the fork was read for
	fork        roadmap.Roadmap // roadmap at the fork point
	forkErr     string          // why the fork could not be read; the worktree is left out
	last        roadmap.Roadmap // last valid roadmap of the worktree
	valid       bool            // last holds a valid roadmap
	problem     string          // first problem of the file, "" when it is valid
}

// entry is one worktree as the view lists it.
type entry struct {
	label   string
	path    string
	base    bool
	roadmap bool // another worktree whose roadmap is in trees
	files   []worktree.FileChange
}

// sub is one event stream: the branches it leaves out and the JSON it was sent last.
type sub struct {
	exclude map[string]bool
	current []byte
}

// listEvery: the worktrees are listed again on every listEvery-th poll.
const listEvery = 4

func New(path, display string) *Server {
	s := &Server{path: path, display: display, problems: []string{}, subs: map[chan []byte]*sub{}}
	if dir, err := session.ProjectsDir(); err == nil {
		s.logs, s.reader = dir, session.NewReader(dir)
	}
	s.poll(true)
	return s
}

func stat(path string) stamp {
	info, err := os.Stat(path)
	if err != nil {
		return stamp{}
	}
	return stamp{mod: info.ModTime(), size: info.Size()}
}

// Watch polls the files every interval and sends every client its model when something changed, until ctx ends.
func (s *Server) Watch(ctx context.Context, every time.Duration) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		s.polls++
		s.poll(s.polls%listEvery == 0)
	}
}

// poll loads what changed: the base file, with list the worktrees and their fork points, then the
// worktree files; afterwards every client gets its model if it changed. Only poll writes the state, so it
// reads it without the lock and takes the lock to write; file and git access happen outside the lock.
// Callers take a file's stamp before loading it, so a write during the load is picked up by the next
// poll. A file with problems is loaded again on every poll, so a read that failed for a moment (on
// Windows a writer may hold the file locked) recovers without another save.
func (s *Server) poll(list bool) {
	refresh := list // changed files are read only on the regular cadence, not on lists forced below
	if st := stat(s.path); st != s.stamp || s.retry {
		r, problems := roadmap.Load(s.path, s.display)
		s.mu.Lock()
		s.stamp, s.retry = st, len(problems) > 0
		if len(problems) == 0 {
			s.base, s.problems = r, []string{}
		} else {
			s.problems = problems
		}
		s.mu.Unlock()
	}
	for _, t := range s.trees {
		if stat(t.path) == (stamp{}) {
			list = true // its file is gone, likely with the worktree: list now rather than report it missing
			break
		}
	}
	if list {
		rp, trees, all := s.listTrees(refresh)
		sessions, active := s.sessions, s.active
		if refresh {
			sessions, active = s.readSessions(all)
		}
		s.mu.Lock()
		s.repo, s.trees, s.all, s.sessions, s.active = rp, trees, all, sessions, active
		s.mu.Unlock()
	}
	for _, t := range s.trees {
		st := stat(t.path)
		if st == t.stamp && !t.retry {
			continue
		}
		r, problems := roadmap.Load(t.path, s.repo.rel)
		s.mu.Lock()
		t.stamp, t.retry = st, len(problems) > 0
		if len(problems) == 0 {
			t.last, t.valid, t.problem = r, true, ""
		} else {
			t.problem = problems[0]
		}
		s.mu.Unlock()
	}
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

// listTrees lists the worktrees of the base's repository: the ones with the roadmap as trees, every one with
// its changed files as entries. It keeps the state of trees it already knows and reads the fork point again
// where a head moved. Without refresh it keeps the changed files it already has. Outside git it returns none.
func (s *Server) listTrees(refresh bool) (repo, []*tree, []entry) {
	wts, bi, err := worktree.List(filepath.Dir(s.path))
	if err != nil {
		return repo{}, nil, nil
	}
	rp := repo{root: wts[bi].Path, label: wts[bi].Label, head: wts[bi].Head}
	dir, err := filepath.EvalSymlinks(filepath.Dir(s.path))
	if err != nil {
		return repo{}, nil, nil
	}
	rel, err := filepath.Rel(rp.root, filepath.Join(dir, filepath.Base(s.path)))
	if err != nil {
		return repo{}, nil, nil
	}
	rp.rel = filepath.ToSlash(rel)
	known := map[string]*tree{}
	for _, t := range s.trees {
		known[t.path] = t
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
	var trees []*tree
	all := []entry{{label: rp.label, path: rp.root, base: true, files: files(rp.root)}}
	for i, wt := range wts {
		if i == bi {
			continue
		}
		path := filepath.Join(wt.Path, filepath.FromSlash(rp.rel))
		t := known[path]
		// a worktree without the file is not a tree; one already listed stays while its file is missing for
		// a moment, showing its last valid state with a notice
		hasRoadmap := t != nil || stat(path) != (stamp{})
		all = append(all, entry{label: wt.Label, path: wt.Path, roadmap: hasRoadmap, files: files(wt.Path)})
		if !hasRoadmap {
			continue
		}
		if t == nil {
			t = &tree{path: path}
		}
		key := wt.Head + " " + rp.head
		fork, forkErr := t.fork, t.forkErr
		if key != t.forkKey {
			fork, forkErr = readFork(rp, wt.Head)
		}
		s.mu.Lock()
		t.label = wt.Label
		t.forkKey, t.fork, t.forkErr = key, fork, forkErr
		s.mu.Unlock()
		trees = append(trees, t)
	}
	return rp, trees, all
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

// readFork returns the roadmap where head forked from the base, or why it cannot be read.
func readFork(rp repo, head string) (roadmap.Roadmap, string) {
	fork, err := worktree.ForkPoint(rp.root, head, rp.head)
	if err != nil {
		return roadmap.Roadmap{}, "no common history with " + rp.label
	}
	data, ok, err := worktree.Show(rp.root, fork, rp.rel)
	if err != nil {
		return roadmap.Roadmap{}, err.Error()
	}
	if !ok {
		return roadmap.Roadmap{}, ""
	}
	r, problems := roadmap.Parse(data, rp.rel)
	if len(problems) > 0 {
		return roadmap.Roadmap{}, problems[0]
	}
	return r, ""
}

// model returns the JSON model of the base merged with the worktrees exclude does not name. Callers hold s.mu.
func (s *Server) model(exclude map[string]bool) []byte {
	infos := []roadmap.WorktreeInfo{}
	sessions := s.sessionsByLabel()
	for _, e := range s.all {
		files, more := e.files, 0
		if len(files) > roadmap.MaxFiles {
			files, more = files[:roadmap.MaxFiles], len(files)-roadmap.MaxFiles
		}
		infos = append(infos, roadmap.WorktreeInfo{Label: e.label, Base: e.base, Roadmap: e.roadmap, Included: e.roadmap && !exclude[e.label], Files: files, More: more, Sessions: orEmpty(sessions[e.label])})
	}
	var branches []roadmap.Branch
	var notices []string
	inView := map[string]bool{}
	for _, t := range s.trees {
		switch {
		case exclude[t.label]:
			continue
		case t.forkErr != "":
			notices = append(notices, t.label+" left out: "+t.forkErr)
			continue
		case t.problem != "" && !t.valid:
			notices = append(notices, t.label+" left out: "+t.problem)
			continue
		case t.problem != "":
			notices = append(notices, t.label+": "+t.problem+" (showing its last valid state)")
		}
		branches = append(branches, roadmap.Branch{Label: t.label, Fork: t.fork, Tree: t.last})
		inView[t.label] = true
	}
	m := roadmap.Merge(s.repo.label, s.base, branches).Model()
	link(m.Tasks, s.base, s.repo.label, branches, sessions)
	m.Problems = s.problems
	m.Worktrees = infos
	m.Notices = append(m.Notices, notices...)
	if s.active != nil {
		m.Notices = append(m.Notices, drift.Notices(m.Tasks, s.driftWorktrees(inView))...)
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
// share the base's tasks, a worktree whose roadmap is in the view (inView) is checked on its own, any other is
// not checked. Callers hold s.mu.
func (s *Server) driftWorktrees(inView map[string]bool) []drift.Worktree {
	wts := make([]drift.Worktree, 0, len(s.all))
	for _, e := range s.all {
		kind := drift.Ignored
		switch {
		case e.base || !e.roadmap:
			kind = drift.Pool
		case inView[e.label]:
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
	return localOnly(mux)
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

// listen takes a local port from 20000-29999 derived from path, so a project keeps its address
// (and the browser its settings for it) across starts; if that port is taken, any free one.
func listen(path string) (net.Listener, error) {
	h := fnv.New32a()
	h.Write([]byte(path))
	if ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", 20000+h.Sum32()%10000)); err == nil {
		return ln, nil
	}
	return net.Listen("tcp", "127.0.0.1:0")
}

// Run serves the view on the project's local port, opens it in the browser and serves until ctx ends.
func Run(ctx context.Context, path, display string, out io.Writer) error {
	ln, err := listen(path)
	if err != nil {
		return err
	}
	url := "http://" + ln.Addr().String()
	fmt.Fprintf(out, "plandeck: %s\n", url)
	cmd := browserCommand(runtime.GOOS, url)
	go exec.Command(cmd[0], cmd[1:]...).Run() // without a browser the URL above is enough

	s := New(path, display)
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
