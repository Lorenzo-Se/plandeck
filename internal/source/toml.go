package source

import (
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/Lorenzo-Se/plandeck/internal/roadmap"
	"github.com/Lorenzo-Se/plandeck/internal/worktree"
)

// TOML is the TOML source: the file docs/roadmap.toml. Other worktrees of the repository may hold their own
// copy of the file; serve merges their changes into the view (roadmap.Merge).
type TOML struct {
	path, display string
}

// NewTOML returns the TOML source of the file at path; display names the file in problems.
func NewTOML(path, display string) *TOML {
	return &TOML{path: path, display: display}
}

func (s *TOML) Kind() Kind { return KindTOML }

func (s *TOML) BranchID(id string) string { return id }

func (s *TOML) Key() string { return s.path }

func (s *TOML) Dir() string { return filepath.Dir(s.path) }

// File returns the path of the file and its name for messages.
func (s *TOML) File() (path, display string) { return s.path, s.display }

func (s *TOML) Load() (roadmap.Roadmap, []string) { return roadmap.Load(s.path, s.display) }

func (s *TOML) Watch() Live {
	return &tomlLive{path: s.path, display: s.display, problems: []string{}}
}

// tomlLive follows the file and the copies in the other worktrees. Only Poll and PollWorktrees write the
// state, so they read it without the lock and take the lock to write; file and git access happen outside
// the lock. They take a file's stamp before loading it, so a write during the load is picked up by the next
// poll. A file with problems is loaded again on every poll, so a read that failed for a moment (on Windows a
// writer may hold the file locked) recovers without another save.
type tomlLive struct {
	path, display string

	mu       sync.Mutex
	stamp    stamp
	retry    bool            // the last load had problems, so load again on the next poll
	base     roadmap.Roadmap // last valid roadmap of the base file
	problems []string        // problems of the base file, empty when it is valid
	repo     repo            // the git repository of the base; zero outside git
	trees    []*tree         // the other worktrees that have the roadmap, in git's order
}

// stamp identifies a version of a file; a change in either field means it was written.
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

func stat(path string) stamp {
	info, err := os.Stat(path)
	if err != nil {
		return stamp{}
	}
	return stamp{mod: info.ModTime(), size: info.Size()}
}

// Poll loads the base file when it changed. A worktree whose file is gone, likely with the worktree, asks
// for a new listing rather than being reported missing.
func (l *tomlLive) Poll() bool {
	if st := stat(l.path); st != l.stamp || l.retry {
		r, problems := roadmap.Load(l.path, l.display)
		l.mu.Lock()
		l.stamp, l.retry = st, len(problems) > 0
		if len(problems) == 0 {
			l.base, l.problems = r, []string{}
		} else {
			l.problems = problems
		}
		l.mu.Unlock()
	}
	for _, t := range l.trees {
		if stat(t.path) == (stamp{}) {
			return true
		}
	}
	return false
}

// Refresh does nothing: Poll looks at the files on every call anyway.
func (l *tomlLive) Refresh() {}

// PollWorktrees takes a fresh listing, if any, and then loads the worktree files that changed.
func (l *tomlLive) PollWorktrees(wts *Worktrees) {
	if wts != nil {
		rp, trees := l.listTrees(*wts)
		l.mu.Lock()
		l.repo, l.trees = rp, trees
		l.mu.Unlock()
	}
	for _, t := range l.trees {
		st := stat(t.path)
		if st == t.stamp && !t.retry {
			continue
		}
		r, problems := roadmap.Load(t.path, l.repo.rel)
		l.mu.Lock()
		t.stamp, t.retry = st, len(problems) > 0
		if len(problems) == 0 {
			t.last, t.valid, t.problem = r, true, ""
		} else {
			t.problem = problems[0]
		}
		l.mu.Unlock()
	}
}

// listTrees returns the base's place in the repository and the worktrees that have the roadmap. It keeps the
// state of trees it already knows and reads the fork point again where a head moved. Outside git it returns
// none.
func (l *tomlLive) listTrees(wts Worktrees) (repo, []*tree) {
	if len(wts.List) == 0 {
		return repo{}, nil
	}
	b := wts.List[wts.Base]
	rp := repo{root: b.Path, label: b.Label, head: b.Head}
	dir, err := filepath.EvalSymlinks(filepath.Dir(l.path))
	if err != nil {
		return repo{}, nil
	}
	rel, err := filepath.Rel(rp.root, filepath.Join(dir, filepath.Base(l.path)))
	if err != nil {
		return repo{}, nil
	}
	rp.rel = filepath.ToSlash(rel)
	known := map[string]*tree{}
	for _, t := range l.trees {
		known[t.path] = t
	}
	var trees []*tree
	for i, wt := range wts.List {
		if i == wts.Base {
			continue
		}
		path := filepath.Join(wt.Path, filepath.FromSlash(rp.rel))
		t := known[path]
		// a worktree without the file is not a tree; one already listed stays while its file is missing for
		// a moment, showing its last valid state with a notice
		if t == nil && stat(path) == (stamp{}) {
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
		l.mu.Lock()
		t.label = wt.Label
		t.forkKey, t.fork, t.forkErr = key, fork, forkErr
		l.mu.Unlock()
		trees = append(trees, t)
	}
	return rp, trees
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

// View merges the worktrees exclude does not name into the base.
func (l *tomlLive) View(exclude map[string]bool) View {
	l.mu.Lock()
	defer l.mu.Unlock()
	var branches []roadmap.Branch
	var notices []string
	wts := map[string]WorktreeView{}
	for _, t := range l.trees {
		wts[t.label] = WorktreeView{}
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
		wts[t.label] = WorktreeView{Merged: true}
	}
	mg := roadmap.Merge(l.repo.label, l.base, branches)
	return View{
		Roadmap:   mg.Roadmap,
		Origins:   mg.Origins,
		Problems:  l.problems,
		Notices:   append(mg.Notices, notices...),
		Worktrees: wts,
		RunsIn:    runsIn(mg.Roadmap, mg.Origins, l.base, l.repo.label, branches),
	}
}

// runsIn returns, for every running task of merged, the worktrees it runs in: the base when it is running in
// the base roadmap; an included branch when its origin for the task has status running, or the task is new
// there and running in that branch's roadmap. A branch that only inherited running from its fork point does
// not count, so sessions on unrelated work stay off the task.
func runsIn(merged roadmap.Roadmap, origins map[string][]roadmap.Origin, base roadmap.Roadmap, baseLabel string, branches []roadmap.Branch) map[string][]string {
	baseStatus := statuses(base)
	treeStatus := map[string]map[string]roadmap.Status{}
	for _, b := range branches {
		treeStatus[b.Label] = statuses(b.Tree)
	}
	in := map[string][]string{}
	for id, status := range statuses(merged) {
		if status != roadmap.Running {
			continue
		}
		var labels []string
		if baseStatus[id] == roadmap.Running {
			labels = append(labels, baseLabel)
		}
		for _, o := range origins[id] {
			tree, included := treeStatus[o.Branch]
			if included && (o.Status == roadmap.Running || o.New && tree[id] == roadmap.Running) {
				labels = append(labels, o.Branch)
			}
		}
		if len(labels) > 0 {
			in[id] = labels
		}
	}
	return in
}

// statuses returns the status of every task of r by id.
func statuses(r roadmap.Roadmap) map[string]roadmap.Status {
	m := map[string]roadmap.Status{}
	for _, g := range r.Groups {
		for _, t := range g.Tasks {
			m[t.ID] = t.Status
		}
	}
	return m
}
