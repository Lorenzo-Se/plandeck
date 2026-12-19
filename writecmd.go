package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/Lorenzo-Se/plandeck/internal/server"
	"github.com/Lorenzo-Se/plandeck/internal/source"
	"github.com/Lorenzo-Se/plandeck/internal/write"
)

// stateCommands are the write commands that change one task's state: their change and the word that
// reports it ("A.1 done"). start reports the branch name instead.
var stateCommands = map[string]struct {
	op   write.Op
	verb string
}{
	"start":  {write.Start, ""},
	"stop":   {write.Stop, "stopped"},
	"done":   {write.Done, "done"},
	"drop":   {write.Drop, "dropped"},
	"reopen": {write.Reopen, "reopened"},
}

// parseTaskArgs parses "<cmd> <id> [flags]", flags before or after the id, into fs; it returns the id.
func parseTaskArgs(fs *flag.FlagSet, args []string, stderr io.Writer) (string, bool) {
	return parseOneArg(fs, args, fmt.Sprintf("usage: plandeck %s <id>", fs.Name()), stderr)
}

// parseOneArg parses "<cmd> <arg> [flags]", flags before or after the argument, into fs; it returns the
// argument, or prints usage when there is not exactly one.
func parseOneArg(fs *flag.FlagSet, args []string, usage string, stderr io.Writer) (string, bool) {
	var ids []string
	for {
		if err := fs.Parse(args); err != nil {
			return "", false
		}
		if fs.NArg() == 0 {
			break
		}
		ids = append(ids, fs.Arg(0))
		args = fs.Args()[1:]
	}
	if len(ids) != 1 {
		fmt.Fprintln(stderr, usage)
		return "", false
	}
	return ids[0], true
}

// runStateCommand runs a write command that changes one task's state (stateCommands).
func runStateCommand(cmd string, args []string, p source.Project, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "print the result as JSON")
	var comment string
	switch cmd {
	case "done":
		fs.StringVar(&comment, "comment", "", "a comment on the work done")
	case "drop":
		fs.StringVar(&comment, "reason", "", "why the task will not be done")
	}
	id, ok := parseTaskArgs(fs, args, stderr)
	if !ok {
		return 2
	}
	src, ok := detected(p, stderr)
	if !ok {
		return 1
	}
	res, ok := change(src, write.Change{Op: stateCommands[cmd].op, ID: id, Comment: comment}, stderr)
	if !ok {
		return 1
	}
	if *asJSON {
		return printJSON(stdout, res)
	}
	if cmd == "start" {
		fmt.Fprintln(stdout, res.Branch)
	} else {
		fmt.Fprintf(stdout, "%s %s\n", res.ID, stateCommands[cmd].verb)
	}
	return 0
}

// taskIDReader is a source that reads task ids written in more than one way: the issue source takes 42 for #42.
type taskIDReader interface {
	TaskID(arg string) string
}

// idOf returns the id the task named arg has in src.
func idOf(src source.Source, arg string) string {
	if r, ok := src.(taskIDReader); ok {
		return r.TaskID(arg)
	}
	return arg
}

// detected returns the roadmap source of p; when there is none it prints why and ok is false.
func detected(p source.Project, stderr io.Writer) (src source.Source, ok bool) {
	src, err := p.Detect()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return nil, false
	}
	return src, true
}

// change is the write path of every write command: it makes the change through the write layer and then asks
// a running serve of the project to show it at once. It reads every task id of c as src reads it. When the
// write fails it prints why, one problem per line, and ok is false.
func change(src source.Source, c write.Change, stderr io.Writer) (res write.Result, ok bool) {
	ids := func(list []string) []string {
		if list == nil {
			return nil
		}
		out := make([]string, len(list))
		for k, id := range list {
			out[k] = idOf(src, id)
		}
		return out
	}
	if c.ID != "" {
		c.ID = idOf(src, c.ID)
	}
	if c.Parent != nil && *c.Parent != "" {
		p := idOf(src, *c.Parent)
		c.Parent = &p
	}
	c.Needs, c.After, c.RemoveNeeds, c.RemoveAfter = ids(c.Needs), ids(c.After), ids(c.RemoveNeeds), ids(c.RemoveAfter)
	res, err := write.Do(src, c)
	if refused, isRefused := errors.AsType[*write.Refused](err); isRefused {
		printLines(stderr, refused.Problems)
		return write.Result{}, false
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return write.Result{}, false
	}
	if c.Op == write.Start {
		res.Branch = write.Branch(src.BranchID(res.ID), res.Title)
	}
	server.Reload(src.Key())
	return res, true
}

// printLines prints lines, one each.
func printLines(w io.Writer, lines []string) {
	for _, l := range lines {
		fmt.Fprintln(w, l)
	}
}

// printJSON prints v as one line of JSON, with "&", "<" and ">" as they are.
func printJSON(stdout io.Writer, v any) int {
	enc := json.NewEncoder(stdout)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return 1
	}
	return 0
}
