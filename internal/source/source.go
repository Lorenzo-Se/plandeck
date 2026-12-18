// Package source holds the Roadmap sources: the one place a project's roadmap lives (ADR-0001). next, check
// and serve obtain the roadmap only through a Source, so they work the same for every source.
package source

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/Lorenzo-Se/plandeck/internal/roadmap"
	"github.com/Lorenzo-Se/plandeck/internal/worktree"
)

// Source is a Roadmap source.
type Source interface {
	// Key identifies the project's roadmap on this machine; serve derives its port from it.
	Key() string
	// Dir is a folder inside the project; serve lists the git worktrees of the repository that holds it.
	Dir() string
	// Load reads the roadmap once and checks it, for next and check. Problems are complete lines; the
	// roadmap is only usable when there are none.
	Load() (roadmap.Roadmap, []string)
	// Watch returns the roadmap as serve follows it. It reads nothing until its first Poll.
	Watch() Live
}

// Live is a roadmap followed over time. serve calls Poll and then PollWorktrees from one goroutine on every
// tick; View may be called from any goroutine at any time.
type Live interface {
	// Poll reads what changed in the roadmap and reports whether the worktrees must be listed again now.
	Poll() (relist bool)
	// PollWorktrees reads what changed in the worktrees: wts is a fresh listing, or nil when the worktrees
	// were not listed again since the last call.
	PollWorktrees(wts *Worktrees)
	// View returns the roadmap as the view shows it, leaving out the worktrees exclude names.
	View(exclude map[string]bool) View
}

// Worktrees is a listing of the git worktrees of the project's repository.
type Worktrees struct {
	List []worktree.Worktree // empty outside git
	Base int                 // index in List of the worktree serve runs in
}

// View is what a source yields for the view: the roadmap and what the source has to say about it.
type View struct {
	Roadmap  roadmap.Roadmap             // the roadmap to show; it passed Check
	Origins  map[string][]roadmap.Origin // task id -> the worktrees that changed it; nil when worktrees hold no roadmap copies
	Problems []string                    // why the source's roadmap is invalid; never nil, empty when valid
	Notices  []string                    // what the source tells about the roadmap shown; the view stays current
	// Worktrees by label; a worktree that is missing here holds no roadmap of its own.
	Worktrees map[string]WorktreeView
	// RunsIn maps a running task's id to the labels of the worktrees that work on it, in order.
	RunsIn map[string][]string
}

// WorktreeView is a worktree that holds a roadmap of its own.
type WorktreeView struct {
	Merged bool // its roadmap is merged into the view: neither excluded nor left out
}

// ErrNone says that no roadmap source applies to the folder.
var ErrNone = errors.New("no docs/roadmap.toml in this folder or above (run plandeck init)")

// Detect returns the roadmap source of the project that holds cwd: docs/roadmap.toml in cwd or the nearest
// parent that has one. Without one it returns ErrNone.
func Detect(cwd string) (Source, error) {
	path, ok := find(cwd)
	if !ok {
		return nil, ErrNone
	}
	display, err := filepath.Rel(cwd, path)
	if err != nil {
		display = path
	}
	display = filepath.ToSlash(display) // messages read docs/roadmap.toml on every system
	return NewTOML(path, display), nil
}

// find returns docs/roadmap.toml in cwd or the nearest parent that has one.
func find(cwd string) (path string, ok bool) {
	for dir := cwd; ; dir = filepath.Dir(dir) {
		path = filepath.Join(dir, "docs", "roadmap.toml")
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path, true
		}
		if filepath.Dir(dir) == dir {
			return "", false
		}
	}
}
