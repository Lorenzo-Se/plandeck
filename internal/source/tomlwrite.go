package source

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/Lorenzo-Se/plandeck/internal/roadmap"
	"github.com/Lorenzo-Se/plandeck/internal/tomledit"
	"github.com/Lorenzo-Se/plandeck/internal/write"
)

// Begin reads the file once; the write stores its change into exactly these bytes. A file that cannot be
// read or parsed refuses every write.
func (s *TOML) Begin(write.Change) (write.Tx, error) {
	data, err := os.ReadFile(s.path)
	if err != nil {
		_, problems := roadmap.Load(s.path, s.display) // the same failure, worded as next and check word it
		return nil, &write.Refused{Problems: problems}
	}
	r, problems := roadmap.Parse(data, s.display)
	if len(problems) > 0 {
		return nil, &write.Refused{Problems: problems}
	}
	return &tomlTx{s: s, data: data, r: r, problems: roadmap.Check(r)}, nil
}

type tomlTx struct {
	s        *TOML
	data     []byte
	r        roadmap.Roadmap
	problems []string
}

func (tx *tomlTx) Roadmap() (roadmap.Roadmap, []string) { return tx.r, tx.problems }

// Problems are those Check finds in after: the file holds nothing else.
func (tx *tomlTx) Problems(_ write.Change, after roadmap.Roadmap) []string {
	return roadmap.Check(after)
}

// Commit edits the lines of the changed task, makes sure the edited file holds exactly after, and replaces
// the file, unless someone else wrote it since Begin.
func (tx *tomlTx) Commit(c write.Change, after roadmap.Roadmap) (string, error) {
	return c.ID, tx.commit(c, after)
}

func (tx *tomlTx) commit(c write.Change, after roadmap.Roadmap) error {
	edited, err := tx.edit(c, after)
	if err != nil {
		return fmt.Errorf("%s: cannot edit %s: %v", tx.s.display, c.ID, err)
	}
	r, problems := roadmap.Parse([]byte(edited), tx.s.display)
	if len(problems) > 0 || !sameRoadmap(r, after) {
		return fmt.Errorf("%s: cannot edit %s safely, the file is unchanged", tx.s.display, c.ID)
	}
	now, err := os.ReadFile(tx.s.path)
	if err != nil || !bytes.Equal(now, tx.data) {
		return fmt.Errorf("%s changed during the write, the file is unchanged: run the command again", tx.s.display)
	}
	return replaceFile(tx.s.path, []byte(edited))
}

// edit returns the file's text with c applied to the lines of its task.
func (tx *tomlTx) edit(c write.Change, after roadmap.Roadmap) (string, error) {
	text := string(tx.data)
	switch c.Op {
	case write.Add:
		t, group := taskIn(after, c.ID)
		return tomledit.AddTask(text, t, group)
	case write.Edit:
		e := tomledit.Edit{Title: c.Title, Parent: c.Parent, Note: c.Body, Needs: c.Needs, After: c.After,
			RemoveNeeds: c.RemoveNeeds, RemoveAfter: c.RemoveAfter}
		if c.Group != nil {
			_, group := taskIn(after, c.ID)
			e.Group = &group
		}
		return tomledit.EditTask(text, c.ID, e)
	case write.Start, write.Stop, write.Done, write.Reopen:
		text, err := tomledit.SetStatus(text, c.ID, string(statusOf(after, c.ID)))
		if err != nil || c.Op != write.Done || c.Comment == "" {
			return text, err
		}
		return tomledit.EditTask(text, c.ID, tomledit.Edit{Comment: &c.Comment})
	case write.Drop:
		return tomledit.RemoveTask(text, c.ID)
	}
	return "", fmt.Errorf("unknown change %q", c.Op)
}

func statusOf(r roadmap.Roadmap, id string) roadmap.Status {
	t, _ := taskIn(r, id)
	return t.Status
}

// taskIn returns the task id of r and the name of its group.
func taskIn(r roadmap.Roadmap, id string) (roadmap.Task, string) {
	gi, ti, ok := r.Find(id)
	if !ok {
		return roadmap.Task{}, ""
	}
	return r.Groups[gi].Tasks[ti], r.Groups[gi].Name
}

// CheckParent allows every Parent: the TOML source stores Parents of any depth and number (ADR-0006).
func (tx *tomlTx) CheckParent(string, string) error { return nil }

// sameRoadmap reports whether a and b hold the same groups and tasks; an empty list equals a missing one, and
// the line endings of a note or comment do not count (a multi-line one in a CRLF file reads back with CRLF).
func sameRoadmap(a, b roadmap.Roadmap) bool {
	return reflect.DeepEqual(normal(a), normal(b))
}

func normal(r roadmap.Roadmap) roadmap.Roadmap {
	r = r.Clone()
	if r.Groups == nil {
		r.Groups = []roadmap.Group{}
	}
	for gi := range r.Groups {
		g := &r.Groups[gi]
		if g.Tasks == nil {
			g.Tasks = []roadmap.Task{}
		}
		for ti := range g.Tasks {
			t := &g.Tasks[ti]
			t.Needs = append([]string{}, t.Needs...)
			t.After = append([]string{}, t.After...)
			t.Note = strings.ReplaceAll(t.Note, "\r\n", "\n")
			t.Comment = strings.ReplaceAll(t.Comment, "\r\n", "\n")
		}
	}
	return r
}

// replaceFile writes data to a new file next to path and renames it over path, so a reader never sees a
// half-written file. The file keeps its permissions.
func replaceFile(path string, data []byte) error {
	mode := os.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".roadmap-*.toml")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), mode); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
