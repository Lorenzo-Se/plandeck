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
	"slices"
	"strings"
	"time"

	"github.com/Lorenzo-Se/plandeck/internal/issuehost"

	"github.com/Lorenzo-Se/plandeck/internal/roadmap"
	"github.com/Lorenzo-Se/plandeck/internal/worktree"
	"github.com/Lorenzo-Se/plandeck/internal/write"
)

// Source is a Roadmap source.
type Source interface {
	// Kind is the kind of source: the TOML source numbers no tasks, the issue source numbers new tasks itself.
	Kind() Kind
	// BranchID returns task id as branch names write it, before "-<slug>".
	BranchID(id string) string
	// Key identifies the project's roadmap on this machine; serve derives its port from it.
	Key() string
	// Dir is a folder inside the project; serve lists the git worktrees of the repository that holds it.
	Dir() string
	// Load reads the roadmap once and checks it, for next and check. Problems are complete lines; the
	// roadmap is only usable when there are none.
	Load() (roadmap.Roadmap, []string)
	// Watch returns the roadmap as serve follows it. It reads nothing until its first Poll.
	Watch() Live
	// Begin starts a write command's change (ADR-0004).
	write.Store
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

// Kind names a Roadmap source, as --source takes it.
type Kind string

const (
	KindTOML   Kind = "toml"   // docs/roadmap.toml
	KindIssues Kind = "issues" // the issues of the repository
)

// Choice is what the command line chose: --source and --repo (owner/name or host/group/project). Empty fields
// leave the choice to the detection.
type Choice struct {
	Source Kind
	Repo   string
}

// Check refuses a choice that names no source: an unknown --source, or --repo with --source toml.
func (c Choice) Check() error {
	switch c.Source {
	case "", KindTOML, KindIssues:
	default:
		return fmt.Errorf("--source must be toml or issues, not %q", c.Source)
	}
	if c.Source == KindTOML && c.Repo != "" {
		return errors.New("--repo names the repository of the issue source; it does not go with --source toml")
	}
	return nil
}

// Env is what the detection takes from outside: how to reach an issue host, and the clock.
type Env struct {
	GitHub func(owner, name string) issuehost.Host // nil: gh on this machine
	GitLab func(host, path string) issuehost.Host  // nil: glab on this machine
	// OnGitLab reports whether host is a GitLab instance, for an origin remote on a host that is neither
	// github.com nor gitlab.com; nil: whether glab is logged in to it.
	OnGitLab func(host string) bool
	Now      func() time.Time // nil: time.Now
}

// Project is where a command runs: the folder, what the command line chose and what the detection takes
// from outside.
type Project struct {
	Dir    string
	Choice Choice
	Env    Env
}

// Detect returns the roadmap source of the project (ADR-0001): docs/roadmap.toml in Dir or the nearest parent
// that has one; else the issues of a GitHub or GitLab origin remote; else ErrNone. --source and --repo
// override: --repo always means the issues of that repository, owner/name on GitHub or host/group/project on
// GitLab.
func (p Project) Detect() (Source, error) {
	if err := p.Choice.Check(); err != nil {
		return nil, err
	}
	if p.Choice.Source != KindIssues && p.Choice.Repo == "" {
		t, err := p.TOML()
		if err == nil {
			return t, nil
		}
		if p.Choice.Source == KindTOML {
			return nil, err
		}
	}
	i, err := p.Issues()
	if err == nil {
		return i, nil
	}
	if p.Choice.Source != KindIssues && p.Choice.Repo == "" {
		// The host is not trusted with glab's token until glab is logged in to it, but it may be GitLab.
		if u, ok := errors.AsType[*unknownHost](err); ok {
			return nil, fmt.Errorf("%w\norigin is on %s: if that is a GitLab instance, run glab auth login --hostname %s", ErrNone, u.host, u.host)
		}
		return nil, ErrNone
	}
	return nil, err
}

// TOML returns the TOML source of docs/roadmap.toml in Dir or the nearest parent that has one, else ErrNone.
func (p Project) TOML() (*TOML, error) {
	path, ok := find(p.Dir)
	if !ok {
		return nil, ErrNone
	}
	display, err := filepath.Rel(p.Dir, path)
	if err != nil {
		display = path
	}
	return NewTOML(path, filepath.ToSlash(display)), nil // messages read docs/roadmap.toml on every system
}

// Issues returns the issue source of --repo, or else of the origin remote; the error says why there is none.
func (p Project) Issues() (*Issues, error) {
	var r hostRepo
	if p.Choice.Repo != "" {
		var ok bool
		if r, ok = parseRepo(p.Choice.Repo); !ok {
			return nil, fmt.Errorf("--repo must be owner/name or host/group/project, not %q", p.Choice.Repo)
		}
	} else {
		onGitLab := p.Env.OnGitLab
		if onGitLab == nil {
			onGitLab = func(host string) bool { return issuehost.GitLabKnows(host, issuehost.GitLabExec(host)) }
		}
		var err error
		if r, err = origin(p.Dir, onGitLab); err != nil {
			return nil, err
		}
	}
	now := p.Env.Now
	if now == nil {
		now = time.Now
	}
	if r.host == "github.com" {
		owner, name, _ := strings.Cut(r.path, "/")
		open := p.Env.GitHub
		if open == nil {
			open = func(owner, name string) issuehost.Host { return issuehost.NewGitHub(owner, name, issuehost.Exec) }
		}
		return NewIssues(open(owner, name), "github.com/"+r.path, p.Dir, now), nil
	}
	open := p.Env.GitLab
	if open == nil {
		open = func(host, path string) issuehost.Host {
			return issuehost.NewGitLab(host, path, issuehost.GitLabExec(host))
		}
	}
	return NewIssues(open(r.host, r.path), r.host+"/"+r.path, p.Dir, now), nil
}

// hostRepo is a repository on an issue host: on github.com, path is owner/name; on a GitLab host, the project's
// full path, group/subgroup/project.
type hostRepo struct {
	host, path string
}

// parseRepo reads --repo: owner/name on GitHub, or host/group/project with a host that contains a dot (GitHub
// owners never do).
func parseRepo(s string) (hostRepo, bool) {
	first, rest, _ := strings.Cut(s, "/")
	if strings.Contains(first, ".") {
		if strings.EqualFold(first, "github.com") {
			return gitHubRepo(rest)
		}
		return gitLabRepo(first, rest)
	}
	return gitHubRepo(s)
}

func gitHubRepo(path string) (hostRepo, bool) {
	owner, name, ok := strings.Cut(path, "/")
	if !ok || owner == "" || name == "" || strings.Contains(name, "/") {
		return hostRepo{}, false
	}
	return hostRepo{"github.com", path}, true
}

func gitLabRepo(host, path string) (hostRepo, bool) {
	parts := strings.Split(path, "/")
	if len(parts) < 2 || slices.Contains(parts, "") {
		return hostRepo{}, false
	}
	return hostRepo{strings.ToLower(host), path}, true
}

// origin returns the repository of the origin remote of the git repository that holds cwd: on github.com, or
// on a GitLab host. A host is GitLab when it is gitlab.com or when onGitLab confirms it (glab is logged in to
// it); a name like gitlab.<domain> proves nothing, as a cloned repository chooses its own origin and glab
// would send that host a token. The error says why there is none.
func origin(cwd string, onGitLab func(host string) bool) (hostRepo, error) {
	none := errors.New("no GitHub or GitLab origin remote here: name the repository with --repo owner/name or --repo host/group/project")
	out, err := exec.Command("git", "-C", cwd, "remote", "get-url", "origin").Output()
	if err != nil {
		return hostRepo{}, none
	}
	host, path, ok := remoteHostPath(strings.TrimSpace(string(out)))
	if !ok {
		return hostRepo{}, none
	}
	host = strings.ToLower(host)
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	var r hostRepo
	switch {
	case host == "github.com":
		r, ok = gitHubRepo(path)
	case host == "gitlab.com" || onGitLab(host):
		r, ok = gitLabRepo(host, path)
	default:
		return hostRepo{}, &unknownHost{host}
	}
	if !ok {
		return hostRepo{}, none
	}
	return r, nil
}

// unknownHost is an origin remote on a host that is neither GitHub nor a GitLab host glab is logged in to.
type unknownHost struct {
	host string
}

func (u *unknownHost) Error() string {
	return fmt.Sprintf("%s is not a GitLab host glab is logged in to: run glab auth login --hostname %s, "+
		"or name the repository with --repo host/group/project", u.host, u.host)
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
