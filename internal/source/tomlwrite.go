package source

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/Lorenzo-Se/plandeck/internal/roadmap"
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
	switch c.Op {
	case write.Add:
		t, group := taskIn(after, c.ID)
		return addTask(string(tx.data), t, group)
	case write.Edit:
		t, group := taskIn(after, c.ID)
		return editTask(string(tx.data), c, t, group)
	}
	d, err := parseDoc(string(tx.data))
	if err != nil {
		return "", err
	}
	t, ok := d.task(c.ID)
	if !ok {
		return "", fmt.Errorf("task not found")
	}
	switch c.Op {
	case write.Start, write.Stop, write.Done, write.Reopen:
		i, ok := d.key(t, "status")
		if !ok {
			return "", fmt.Errorf("status missing")
		}
		return d.setValue(i, quote(string(statusOf(after, c.ID)))), nil
	case write.Drop:
		return d.removeTask(t), nil
	}
	return "", fmt.Errorf("unknown change %q", c.Op)
}

func statusOf(r roadmap.Roadmap, id string) roadmap.Status {
	t, _ := taskIn(r, id)
	return t.Status
}

// taskIn returns the task id of r and the name of its group.
func taskIn(r roadmap.Roadmap, id string) (roadmap.Task, string) {
	for _, g := range r.Groups {
		for _, t := range g.Tasks {
			if t.ID == id {
				return t, g.Name
			}
		}
	}
	return roadmap.Task{}, ""
}

// CheckParent allows every Parent: the TOML source stores Parents of any depth and number (ADR-0006).
func (tx *tomlTx) CheckParent(roadmap.Roadmap, string, string) error { return nil }

// sameRoadmap reports whether a and b hold the same groups and tasks; an empty list equals a missing one, and
// a note's line endings do not count (a multi-line note in a CRLF file reads back with CRLF).
func sameRoadmap(a, b roadmap.Roadmap) bool {
	return reflect.DeepEqual(normal(a), normal(b))
}

func normal(r roadmap.Roadmap) roadmap.Roadmap {
	groups := []roadmap.Group{}
	for _, g := range r.Groups {
		tasks := []roadmap.Task{}
		for _, t := range g.Tasks {
			t.Needs = append([]string{}, t.Needs...)
			t.After = append([]string{}, t.After...)
			t.Note = strings.ReplaceAll(t.Note, "\r\n", "\n")
			tasks = append(tasks, t)
		}
		g.Tasks = tasks
		groups = append(groups, g)
	}
	return roadmap.Roadmap{Groups: groups}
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
