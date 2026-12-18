// Package source holds the Roadmap sources: the one place a project's roadmap lives (ADR-0001). next, check
// and serve obtain the roadmap only through a Source, so they work the same for every source.
package source

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Lorenzo-Se/plandeck/internal/issuehost"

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
	// Refresh asks for the roadmap to be read again on the next Poll, even when the source would wait
	// longer; it may be called from any goroutine.
	Refresh()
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
	// Tasks maps the label of a worktree that works on one task to that task's id; nil when worktrees are
	// tied to tasks through their own roadmap instead.
	Tasks map[string]string
}

// WorktreeView is a worktree that holds a roadmap of its own.
type WorktreeView struct {
	Merged bool // its roadmap is merged into the view: neither excluded nor left out
}

// ErrNone says that no roadmap source applies to the folder.
var ErrNone = errors.New("no docs/roadmap.toml in this folder or above (run plandeck init)")

// Choice is what the command line chose: --source (toml, issues) and --repo (owner/name). Empty fields leave
// the choice to the detection.
type Choice struct {
	Source string
	Repo   string
}

// Env is what the detection takes from outside: how to reach an issue host, and the clock.
type Env struct {
	GitHub func(owner, name string) issuehost.Host // nil: gh on this machine
	Now    func() time.Time                        // nil: time.Now
}

// Detect returns the roadmap source of the project that holds cwd (ADR-0001): docs/roadmap.toml in cwd or the
// nearest parent that has one; else the issues of a GitHub origin remote; else ErrNone. --source and --repo
// override: --repo always means the issues of that repository.
func Detect(cwd string, choice Choice, env Env) (Source, error) {
	switch choice.Source {
	case "", "toml", "issues":
	default:
		return nil, fmt.Errorf("--source must be toml or issues, not %q", choice.Source)
	}
	if choice.Source == "toml" && choice.Repo != "" {
		return nil, errors.New("--repo names the repository of the issue source; it does not go with --source toml")
	}
	if choice.Source != "issues" && choice.Repo == "" {
		if path, ok := find(cwd); ok {
			display, err := filepath.Rel(cwd, path)
			if err != nil {
				display = path
			}
			display = filepath.ToSlash(display) // messages read docs/roadmap.toml on every system
			return NewTOML(path, display), nil
		}
		if choice.Source == "toml" {
			return nil, ErrNone
		}
	}
	var owner, name string
	if choice.Repo != "" {
		var ok bool
		if owner, name, ok = strings.Cut(choice.Repo, "/"); !ok || owner == "" || name == "" || strings.Contains(name, "/") {
			return nil, fmt.Errorf("--repo must be owner/name, not %q", choice.Repo)
		}
	} else if owner, name = originOnGitHub(cwd); owner == "" {
		if choice.Source == "issues" {
			return nil, errors.New("no GitHub origin remote here: name the repository with --repo owner/name")
		}
		return nil, ErrNone
	}
	open := env.GitHub
	if open == nil {
		open = func(owner, name string) issuehost.Host { return issuehost.NewGitHub(owner, name, issuehost.Exec) }
	}
	now := env.Now
	if now == nil {
		now = time.Now
	}
	return NewIssues(open(owner, name), "github.com/"+owner+"/"+name, cwd, now), nil
}

// originOnGitHub returns the repository of the origin remote of the git repository that holds cwd, or empty
// strings when there is none or it is not on github.com.
func originOnGitHub(cwd string) (owner, name string) {
	out, err := exec.Command("git", "-C", cwd, "remote", "get-url", "origin").Output()
	if err != nil {
		return "", ""
	}
	host, path, ok := remoteHostPath(strings.TrimSpace(string(out)))
	if !ok || !strings.EqualFold(host, "github.com") {
		return "", ""
	}
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	owner, name, ok = strings.Cut(path, "/")
	if !ok || owner == "" || name == "" || strings.Contains(name, "/") {
		return "", ""
	}
	return owner, name
}

// remoteHostPath splits a git remote URL into host and path: scheme://[user@]host[:port]/path, or the scp-like
// [user@]host:path.
func remoteHostPath(remote string) (host, path string, ok bool) {
	if u, err := url.Parse(remote); err == nil && u.Scheme != "" && u.Host != "" {
		return u.Hostname(), u.Path, true
	}
	hostPart, path, ok := strings.Cut(remote, ":")
	if !ok || strings.Contains(hostPart, "/") {
		return "", "", false
	}
	if _, after, found := strings.Cut(hostPart, "@"); found {
		hostPart = after
	}
	return hostPart, path, hostPart != ""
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
