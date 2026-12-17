package session

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

// Window: only logs modified this recently count as live.
const Window = 2 * time.Hour

// StaleWorking: an open turn silent this long is a killed terminal rather than work.
const StaleWorking = 30 * time.Minute

// TailBytes: only this many bytes at the end of a log are read.
const TailBytes = 2 << 20

// Session is a live Claude Code session in one of the worktrees.
type Session struct {
	ID           string    // the log's file name without .jsonl
	Root         string    // the worktree root, as given to Read
	LastActivity time.Time // newest timestamp in the log, else the log's modification time
	Tool         string    // name of the tool that runs right now, "" when none
	Subagents    int       // sub-agents that run right now
	Working      bool      // its turn is open, a tool or a sub-agent runs, within StaleWorking: it works rather than waits
}

// ProjectsDir returns the folder that holds Claude Code's session logs: $CLAUDE_CONFIG_DIR/projects when
// set, else ~/.claude/projects.
func ProjectsDir() (string, error) {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return filepath.Join(dir, "projects"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".claude", "projects"), nil
}

// Reader reads the sessions of one projects folder. It keeps the parsed state of every log it read, so a
// log that did not change since the last call is not read again. A Reader is not safe for concurrent use.
type Reader struct {
	dir   string
	cache map[string]cached // log path → its state when it had this size and modification time
}

type cached struct {
	mod  time.Time
	size int64
	st   state
}

// NewReader returns a Reader for projectsDir (see ProjectsDir).
func NewReader(projectsDir string) *Reader {
	return &Reader{dir: projectsDir}
}

// Read returns the sessions whose log was modified within Window before now, whose newest timestamp (if the
// tail has one) lies in that window too, and whose working directory lies in one of roots, newest activity
// first. A folder, log or sub-agent that cannot be read is left out.
func (r *Reader) Read(roots []string, now time.Time) []Session {
	next := map[string]cached{}
	defer func() { r.cache = next }()
	folders, err := os.ReadDir(r.dir)
	if err != nil {
		return nil
	}
	since := now.Add(-Window)
	var sessions []Session
	for _, folder := range folders {
		if !folder.IsDir() {
			continue
		}
		dir := filepath.Join(r.dir, folder.Name())
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			id, ok := strings.CutSuffix(e.Name(), ".jsonl")
			if !ok || e.IsDir() {
				continue
			}
			info, err := e.Info()
			if err != nil || !info.ModTime().After(since) {
				continue
			}
			path := filepath.Join(dir, e.Name())
			c, ok := r.cache[path]
			if !ok || !c.mod.Equal(info.ModTime()) || c.size != info.Size() {
				tail, err := readTail(path)
				if err != nil {
					continue
				}
				c = cached{mod: info.ModTime(), size: info.Size(), st: parse(tail)}
			}
			next[path] = c
			cwd := c.st.cwd
			if resolved, err := filepath.EvalSymlinks(cwd); err == nil {
				cwd = resolved
			}
			root, ok := rootOf(cwd, roots, runtime.GOOS == "windows")
			if !ok {
				continue
			}
			last := c.st.last
			if last.IsZero() {
				last = info.ModTime()
			} else if !last.After(since) {
				continue // idle: only lines without a timestamp were written since
			}
			subagents := runningSubagents(filepath.Join(dir, id, "subagents"), since)
			sessions = append(sessions, Session{
				ID: id, Root: root, LastActivity: last, Tool: c.st.tool, Subagents: subagents,
				Working: (c.st.working || c.st.tool != "" || subagents > 0) && now.Sub(last) < StaleWorking,
			})
		}
	}
	slices.SortStableFunc(sessions, func(a, b Session) int { return b.LastActivity.Compare(a.LastActivity) })
	return sessions
}

// readTail returns the last TailBytes of the file at path, without the line the cut falls into.
func readTail(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	offset := max(0, info.Size()-TailBytes)
	data, err := io.ReadAll(io.NewSectionReader(f, offset, info.Size()-offset))
	if err != nil {
		return nil, err
	}
	if offset > 0 {
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			data = data[i+1:]
		} else {
			data = nil
		}
	}
	return data, nil
}

// runningSubagents counts the sub-agent logs in dir modified after since whose meta file does not say
// they finished or were stopped by the user.
func runningSubagents(dir string, since time.Time) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".jsonl")
		if !ok || !strings.HasPrefix(name, "agent-") || e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.ModTime().After(since) {
			continue
		}
		var meta struct {
			Finished      bool `json:"finished"`
			StoppedByUser bool `json:"stoppedByUser"`
		}
		if data, err := os.ReadFile(filepath.Join(dir, name+".meta.json")); err == nil && json.Unmarshal(data, &meta) == nil && (meta.Finished || meta.StoppedByUser) {
			continue
		}
		n++
	}
	return n
}
