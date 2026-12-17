package worktree

import (
	"bytes"
	"strconv"
)

// FileChange is one changed file of a worktree.
type FileChange struct {
	Path    string `json:"path"`    // slash-separated, relative to the worktree root; for a rename the new path
	Status  string `json:"status"`  // modified, added, deleted, renamed or untracked
	Added   int    `json:"added"`   // lines; -1 when unknown (untracked, binary, no first commit)
	Deleted int    `json:"deleted"` // lines; -1 when unknown
}

// Changes returns the changed files of the worktree at dir, in git's order; never nil without an error.
func Changes(dir string) ([]FileChange, error) {
	out, err := git(dir, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if err != nil {
		return nil, err
	}
	files := parseStatus(out)
	stat, err := git(dir, "diff", "--numstat", "-z", "HEAD", "--") // "--": a file named HEAD must not make it ambiguous
	if err != nil {
		return files, nil // no first commit: the files without line counts
	}
	counts := parseNumstat(stat)
	for i, f := range files {
		if c, ok := counts[f.Path]; ok {
			files[i].Added, files[i].Deleted = c[0], c[1]
		}
	}
	return files, nil
}

// parseStatus reads git status --porcelain=v1 -z: "XY path\0", followed by "old\0" for a rename or copy.
func parseStatus(out []byte) []FileChange {
	files := []FileChange{}
	fields := bytes.Split(out, []byte{0})
	for i := 0; i < len(fields); i++ {
		entry := string(fields[i])
		if len(entry) < 4 {
			continue
		}
		x, y, path := entry[0], entry[1], entry[3:]
		status := "modified"
		switch {
		case x == '?':
			status = "untracked"
		case x == 'R' || y == 'R':
			status = "renamed"
		case x == 'A' || x == 'C':
			status = "added"
		case x == 'D' || y == 'D':
			status = "deleted"
		}
		if x == 'R' || x == 'C' || y == 'R' || y == 'C' {
			i++ // the old path
		}
		files = append(files, FileChange{Path: path, Status: status, Added: -1, Deleted: -1})
	}
	return files
}

// parseNumstat reads git diff --numstat -z: "added\tdeleted\tpath\0", or "added\tdeleted\t\0old\0new\0" for a
// rename. It maps each (new) path to its line counts, -1 for a binary file.
func parseNumstat(out []byte) map[string][2]int {
	counts := map[string][2]int{}
	fields := bytes.Split(out, []byte{0})
	for i := 0; i < len(fields); i++ {
		parts := bytes.SplitN(fields[i], []byte{'\t'}, 3)
		if len(parts) != 3 {
			continue
		}
		path := string(parts[2])
		if path == "" && i+2 < len(fields) {
			path = string(fields[i+2])
			i += 2
		}
		counts[path] = [2]int{count(parts[0]), count(parts[1])}
	}
	return counts
}

func count(b []byte) int {
	n, err := strconv.Atoi(string(b))
	if err != nil {
		return -1
	}
	return n
}
