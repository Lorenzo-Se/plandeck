package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Lorenzo-Se/plandeck/internal/source"
	"github.com/Lorenzo-Se/plandeck/internal/write"
)

// stdin is where --body-file - reads the body from, and where init reads its answer.
var stdin io.Reader = os.Stdin

// ids is a flag that takes task ids, repeated or separated by commas.
type ids []string

func (l *ids) String() string { return strings.Join(*l, ",") }

func (l *ids) Set(v string) error {
	for id := range strings.SplitSeq(v, ",") {
		if id = strings.TrimSpace(id); id != "" {
			*l = append(*l, id)
		}
	}
	return nil
}

// text is a string flag that remembers whether it was given.
type text struct {
	value string
	set   bool
}

func (t *text) String() string { return t.value }

func (t *text) Set(v string) error {
	t.value, t.set = v, true
	return nil
}

// ptr returns the flag's value, nil when it was not given.
func (t *text) ptr() *string {
	if !t.set {
		return nil
	}
	return &t.value
}

// taskFlags are the flags add and edit share.
type taskFlags struct {
	group, partOf, bodyFile text
	needs, after            ids
	asJSON                  *bool
}

func newTaskFlags(fs *flag.FlagSet) *taskFlags {
	f := &taskFlags{}
	fs.Var(&f.group, "group", "the task's group; a new group is created at the end")
	fs.Var(&f.partOf, "part-of", "the id of the task's parent; none removes it")
	fs.Var(&f.bodyFile, "body-file", "read the task's body from this file, - for stdin")
	fs.Var(&f.needs, "needs", "a task this one needs (repeat or separate by commas)")
	fs.Var(&f.after, "after", "a task this one comes after (repeat or separate by commas)")
	f.asJSON = fs.Bool("json", false, "print the result as JSON")
	return f
}

// change fills the fields of c the flags give.
func (f *taskFlags) change(c *write.Change, cwd string) error {
	c.Group, c.PartOf = f.group.ptr(), f.partOf.ptr()
	if c.PartOf != nil && *c.PartOf == "none" {
		c.PartOf = new(string)
	}
	c.Needs, c.After = f.needs, f.after
	if f.bodyFile.set {
		body, err := readBody(f.bodyFile.value, cwd)
		if err != nil {
			return err
		}
		c.Note = &body
	}
	return nil
}

// readBody reads the body from path, relative to cwd, or from stdin for "-". The note of a task has
// line endings "\n"; it ends in one when it has several lines, and in none when it has one.
func readBody(path, cwd string) (string, error) {
	var data []byte
	var err error
	if path == "-" {
		data, err = io.ReadAll(stdin)
	} else {
		if !filepath.IsAbs(path) {
			path = filepath.Join(cwd, path)
		}
		data, err = os.ReadFile(path)
	}
	if err != nil {
		return "", err
	}
	body := strings.TrimRight(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	if strings.Contains(body, "\n") {
		body += "\n"
	}
	return body, nil
}

// runTask runs add or edit.
func runTask(cmd string, args []string, cwd string, detect func() (source.Source, error), stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(stderr)
	f := newTaskFlags(fs)
	var id, title text
	var removeNeeds, removeAfter ids
	usage := `usage: plandeck add "<title>" [--id <id>] [flags]`
	if cmd == "add" {
		fs.Var(&id, "id", "the new task's id (TOML source only)")
	} else {
		usage = "usage: plandeck edit <id> [flags]"
		fs.Var(&title, "title", "the task's new title")
		fs.Var(&removeNeeds, "remove-needs", "a task this one no longer needs")
		fs.Var(&removeAfter, "remove-after", "a task this one no longer comes after")
	}
	arg, ok := parseOneArg(fs, args, usage, stderr)
	if !ok {
		return 2
	}
	c := write.Change{Op: write.Edit, ID: arg, Title: title.ptr(), RemoveNeeds: removeNeeds, RemoveAfter: removeAfter}
	if cmd == "add" {
		c = write.Change{Op: write.Add, ID: id.value, Title: &arg}
	}
	if err := f.change(&c, cwd); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if cmd == "edit" && c.Title == nil && c.Group == nil && c.Note == nil && c.PartOf == nil &&
		len(c.Needs)+len(c.After)+len(c.RemoveNeeds)+len(c.RemoveAfter) == 0 {
		fmt.Fprintln(stderr, "plandeck edit: nothing to change")
		fmt.Fprintln(stderr, usage)
		return 2
	}
	src, err := detect()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	store, ok := src.(write.Store)
	if !ok {
		fmt.Fprintf(stderr, "this roadmap source cannot be changed by plandeck %s yet\n", cmd)
		return 1
	}
	// The issue source numbers new tasks itself (the host does); the TOML source needs an id.
	_, numbered := src.(*source.Issues)
	if cmd == "add" && numbered && id.set {
		fmt.Fprintln(stderr, "plandeck add: --id does not go with the issue source, which numbers new tasks itself")
		fmt.Fprintln(stderr, usage)
		return 2
	}
	if cmd == "add" && !numbered && c.ID == "" {
		fmt.Fprintln(stderr, "plandeck add: --id is required in the TOML source")
		fmt.Fprintln(stderr, usage)
		return 2
	}
	res, err := change(src, store, c)
	if refused, ok := errors.AsType[*write.Refused](err); ok {
		for _, p := range refused.Problems {
			fmt.Fprintln(stderr, p)
		}
		return 1
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if *f.asJSON {
		return printJSON(stdout, res)
	}
	verb := map[string]string{"add": "added", "edit": "edited"}[cmd]
	if res.NewGroup != "" {
		fmt.Fprintf(stdout, "%s %s, new group %s\n", res.ID, verb, res.NewGroup)
	} else {
		fmt.Fprintf(stdout, "%s %s\n", res.ID, verb)
	}
	return 0
}
