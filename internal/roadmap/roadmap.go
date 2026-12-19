// Package roadmap reads docs/roadmap.toml and computes everything plandeck shows.
package roadmap

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

type Status string

const (
	Open    Status = "open"
	Running Status = "running"
	Done    Status = "done"
)

// Ungrouped is the Group of a task that has none: of a task added without one, and of an issue without a
// group label, where it comes last.
const Ungrouped = "Ungrouped"

type Roadmap struct {
	Groups []Group `toml:"group"`
}

// Clone copies r deeply, keeping nil lists nil.
func (r Roadmap) Clone() Roadmap {
	if r.Groups == nil {
		return r
	}
	groups := make([]Group, len(r.Groups))
	for gi, g := range r.Groups {
		if g.Tasks != nil {
			tasks := make([]Task, len(g.Tasks))
			for ti, t := range g.Tasks {
				t.Needs, t.After = slices.Clone(t.Needs), slices.Clone(t.After)
				tasks[ti] = t
			}
			g.Tasks = tasks
		}
		groups[gi] = g
	}
	return Roadmap{Groups: groups}
}

// Find returns where task id is: r.Groups[gi].Tasks[ti].
func (r Roadmap) Find(id string) (gi, ti int, ok bool) {
	for gi, g := range r.Groups {
		for ti, t := range g.Tasks {
			if t.ID == id {
				return gi, ti, true
			}
		}
	}
	return 0, 0, false
}

type Group struct {
	Name  string `toml:"name"`
	Plan  string `toml:"plan"`
	Tasks []Task `toml:"task"`
}

type Task struct {
	ID     string   `toml:"id"`
	Title  string   `toml:"title"`
	Status Status   `toml:"status"`
	Needs  []string `toml:"needs"`
	After  []string `toml:"after"`
	Note   string   `toml:"note"`
	Parent string   `toml:"part_of"` // id of the Parent, "" for none
	// Comment is the text of the last done --comment. The TOML source stores it; reopen keeps it, and a
	// later done with a comment replaces it. The issue source leaves it empty: its comments live on the issue.
	Comment string `toml:"comment"`
	// OutsideParent names a parent outside the project, which is no Parent and only shown, as
	// "owner/repo#12" (ADR-0006). Only the issue source sets it.
	OutsideParent string `toml:"-"`
}

// Parse decodes data. Problems are complete lines prefixed with display:
// "docs/roadmap.toml:42: <msg>" for syntax errors, "docs/roadmap.toml: unknown key group.task.prio".
func Parse(data []byte, display string) (Roadmap, []string) {
	var r Roadmap
	md, err := toml.Decode(string(data), &r)
	if err != nil {
		var perr toml.ParseError
		if errors.As(err, &perr) {
			return Roadmap{}, []string{fmt.Sprintf("%s:%d: %s", display, perr.Position.Line, perr.Message)}
		}
		return Roadmap{}, []string{decodeProblem(err, display)}
	}
	var problems []string
	for _, key := range md.Undecoded() {
		problems = append(problems, fmt.Sprintf("%s: unknown key %s", display, key))
	}
	return r, problems
}

// Load reads path, parses it and, if parsing succeeded, checks it.
func Load(path, display string) (Roadmap, []string) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Roadmap{}, []string{display + ": file not found"}
	}
	if pe, ok := errors.AsType[*fs.PathError](err); ok {
		err = pe.Err // the OS path would repeat display with the system's separators
	}
	if err != nil {
		return Roadmap{}, []string{fmt.Sprintf("%s: %s", display, err)}
	}
	r, problems := Parse(data, display)
	if len(problems) > 0 {
		return r, problems
	}
	return r, Check(r)
}

// The toml library reports type mismatches as plain text: `toml: line 4 (last key "group.task.id"): incompatible types: ...`.
var decodeErr = regexp.MustCompile(`^toml: line (\d+) \(last key "([^"]*)"\): (.*)$`)

func decodeProblem(err error, display string) string {
	m := decodeErr.FindStringSubmatch(err.Error())
	if m == nil {
		return fmt.Sprintf("%s: %s", display, err)
	}
	line, key, msg := m[1], m[2], m[3]
	if strings.HasSuffix(msg, "destination has type string") {
		return fmt.Sprintf("%s:%s: %s must be a string in quotes", display, line, key)
	}
	return fmt.Sprintf("%s:%s: %s: %s", display, line, key, msg)
}
