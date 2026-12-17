package worktree

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

func TestParseStatus(t *testing.T) {
	out := " M a.go\x00?? a b/ä.txt\x00R  new.go\x00old.go\x00D  gone.go\x00A  add.go\x00UU conflict.go\x00"
	want := []FileChange{
		{Path: "a.go", Status: "modified", Added: -1, Deleted: -1},
		{Path: "a b/ä.txt", Status: "untracked", Added: -1, Deleted: -1},
		{Path: "new.go", Status: "renamed", Added: -1, Deleted: -1},
		{Path: "gone.go", Status: "deleted", Added: -1, Deleted: -1},
		{Path: "add.go", Status: "added", Added: -1, Deleted: -1},
		{Path: "conflict.go", Status: "modified", Added: -1, Deleted: -1},
	}
	if got := parseStatus([]byte(out)); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

func TestParseNumstat(t *testing.T) {
	out := "3\t1\ta.go\x00-\t-\timg.png\x002\t0\t\x00old.go\x00new.go\x00"
	want := map[string][2]int{"a.go": {3, 1}, "img.png": {-1, -1}, "new.go": {2, 0}}
	if got := parseNumstat([]byte(out)); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v\nwant %v", got, want)
	}
}

func TestChanges(t *testing.T) {
	main, feature := repo(t)
	f, err := os.OpenFile(filepath.Join(feature, "docs", "roadmap.toml"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("# more\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if err := os.WriteFile(filepath.Join(feature, "notes.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := Changes(feature)
	want := []FileChange{
		{Path: "docs/roadmap.toml", Status: "modified", Added: 1, Deleted: 0},
		{Path: "notes.txt", Status: "untracked", Added: -1, Deleted: -1},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("feature: %+v, %v", got, err)
	}
	if got, err := Changes(main); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("main: %#v, %v", got, err)
	}
}

func TestChangesWithoutCommit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	run(t, dir, "init", "-q")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := Changes(dir)
	if err != nil || !reflect.DeepEqual(got, []FileChange{{Path: "a.txt", Status: "untracked", Added: -1, Deleted: -1}}) {
		t.Fatalf("%+v, %v", got, err)
	}
}

func TestChangesOutsideRepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	if _, err := Changes(t.TempDir()); err == nil {
		t.Fatal("no error outside a repository")
	}
}

// A file named HEAD makes "git diff HEAD" ambiguous; the line counts must survive it.
func TestChangesWithFileNamedHEAD(t *testing.T) {
	_, feature := repo(t)
	if err := os.WriteFile(filepath.Join(feature, "docs", "roadmap.toml"), []byte("# main\n# more\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(feature, "HEAD"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := Changes(feature)
	want := []FileChange{{Path: "docs/roadmap.toml", Status: "modified", Added: 1, Deleted: 0}, {Path: "HEAD", Status: "untracked", Added: -1, Deleted: -1}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v, %v", got, err)
	}
}
