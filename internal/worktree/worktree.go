// Package worktree reads the worktrees of a git repository. Every call only reads; none changes the repository.
package worktree

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type Worktree struct {
	Path  string // absolute, symlinks resolved
	Label string // branch without refs/heads/, else the folder name
	Head  string // commit
}

// List returns the worktrees of the repository that holds dir, without bare and prunable entries, and
// the index of the one that holds dir.
func List(dir string) (wts []Worktree, base int, err error) {
	top, err := git(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, 0, err
	}
	out, err := git(dir, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, 0, err
	}
	wts = parse(string(out))
	root := resolve(filepath.FromSlash(strings.TrimSpace(string(top))))
	for i := range wts {
		wts[i].Path = resolve(wts[i].Path)
		if wts[i].Path == root {
			base = i
		}
	}
	return wts, base, nil
}

// ForkPoint returns git merge-base a b; an error when there is none.
func ForkPoint(dir, a, b string) (string, error) {
	out, err := git(dir, "merge-base", a, b)
	return strings.TrimSpace(string(out)), err
}

// Show returns path (slash-separated, relative to the repository root) at commit rev; ok is false when rev has no such file.
func Show(dir, rev, path string) (data []byte, ok bool, err error) {
	if _, err := git(dir, "cat-file", "-e", rev+":"+path); err != nil {
		return nil, false, nil
	}
	data, err = git(dir, "show", rev+":"+path)
	return data, err == nil, err
}

// parse reads the output of git worktree list --porcelain: blocks separated by blank lines.
func parse(out string) []Worktree {
	var wts []Worktree
	var detached []bool
	for block := range strings.SplitSeq(strings.ReplaceAll(out, "\r\n", "\n"), "\n\n") {
		var wt Worktree
		skip := false
		for line := range strings.SplitSeq(block, "\n") {
			key, value, _ := strings.Cut(line, " ")
			switch key {
			case "worktree":
				wt.Path = filepath.FromSlash(value)
			case "HEAD":
				wt.Head = value
			case "branch":
				wt.Label = strings.TrimPrefix(value, "refs/heads/")
			case "bare", "prunable":
				skip = true
			}
		}
		if skip || wt.Path == "" {
			continue
		}
		detached = append(detached, wt.Label == "")
		if wt.Label == "" {
			wt.Label = filepath.Base(wt.Path)
		}
		wts = append(wts, wt)
	}
	unique(wts, detached)
	return wts
}

// unique makes labels differ: a detached worktree whose label occurs more than once takes one more parent
// folder per round (milky-haven/plandeck) until the labels differ or its path has no parent left.
func unique(wts []Worktree, detached []bool) {
	depth := make([]int, len(wts))
	for changed := true; changed; {
		changed = false
		count := map[string]int{}
		for _, wt := range wts {
			count[wt.Label]++
		}
		for i := range wts {
			parts := strings.FieldsFunc(filepath.ToSlash(wts[i].Path), func(r rune) bool { return r == '/' })
			if !detached[i] || count[wts[i].Label] < 2 || depth[i]+1 >= len(parts) {
				continue
			}
			depth[i]++
			wts[i].Label = strings.Join(parts[len(parts)-1-depth[i]:], "/")
			changed = true
		}
	}
}

func resolve(path string) string {
	if p, err := filepath.EvalSymlinks(path); err == nil {
		return p
	}
	return path
}

func git(dir string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("git %s: %s", args[0], msg)
	}
	return out, nil
}
