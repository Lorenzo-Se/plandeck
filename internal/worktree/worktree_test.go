package worktree

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"testing"
)

// run runs a git command in dir for test setup, without the user's own configuration.
func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

// repo creates a repository with docs/roadmap.toml committed on main and a worktree on branch feature.
func repo(t *testing.T) (main, feature string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	tmp := t.TempDir()
	main = filepath.Join(tmp, "main")
	feature = filepath.Join(tmp, "feature")
	if err := os.MkdirAll(filepath.Join(main, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	run(t, main, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(main, "docs", "roadmap.toml"), []byte("# main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, main, "add", ".")
	run(t, main, "commit", "-q", "-m", "init")
	run(t, main, "worktree", "add", "-q", "-b", "feature", feature)
	return main, feature
}

func TestParsePorcelain(t *testing.T) {
	out := "worktree /r/main\nHEAD aaa\nbranch refs/heads/main\n\n" +
		"worktree /r/spike\nHEAD bbb\ndetached\n\n" +
		"worktree /r/bare\nbare\n\n" +
		"worktree /r/gone\nHEAD ccc\nbranch refs/heads/gone\nprunable gitdir file points to non-existent location\n\n" +
		"worktree /r/plan 3\nHEAD ddd\nbranch refs/heads/plan-3/admin\nlocked\n"
	want := []Worktree{
		{Path: filepath.FromSlash("/r/main"), Label: "main", Head: "aaa"},
		{Path: filepath.FromSlash("/r/spike"), Label: "spike", Head: "bbb"},
		{Path: filepath.FromSlash("/r/plan 3"), Label: "plan-3/admin", Head: "ddd"},
	}
	if got := parse(out); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

func TestParseUniqueLabels(t *testing.T) {
	labels := func(out string) []string {
		var l []string
		for _, wt := range parse(out) {
			l = append(l, wt.Label)
		}
		return l
	}
	out := "worktree /w/a/plandeck\nHEAD a\ndetached\n\n" +
		"worktree /w/b/plandeck\nHEAD b\ndetached\n\n" +
		"worktree /r/plandeck\nHEAD c\nbranch refs/heads/plandeck\n"
	if got, want := labels(out), []string{"a/plandeck", "b/plandeck", "plandeck"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	out = "worktree /x/a/p\nHEAD a\ndetached\n\nworktree /y/a/p\nHEAD b\ndetached\n"
	if got, want := labels(out), []string{"x/a/p", "y/a/p"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestListFindsBase(t *testing.T) {
	main, _ := repo(t)
	wts, base, err := List(filepath.Join(main, "docs"))
	if err != nil {
		t.Fatal(err)
	}
	if len(wts) != 2 || wts[0].Label != "main" || wts[1].Label != "feature" || base != 0 {
		t.Fatalf("worktrees %+v, base %d", wts, base)
	}
	hex := regexp.MustCompile(`^[0-9a-f]{40}$`)
	for _, wt := range wts {
		if !hex.MatchString(wt.Head) {
			t.Fatalf("head %q", wt.Head)
		}
		if _, err := os.Stat(filepath.Join(wt.Path, "docs", "roadmap.toml")); err != nil {
			t.Fatalf("path %q: %v", wt.Path, err)
		}
	}
}

func TestForkPointAndShow(t *testing.T) {
	main, feature := repo(t)
	if err := os.WriteFile(filepath.Join(feature, "docs", "roadmap.toml"), []byte("# feature\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, feature, "commit", "-q", "-am", "change")
	wts, _, err := List(main)
	if err != nil {
		t.Fatal(err)
	}
	fork, err := ForkPoint(main, wts[1].Head, wts[0].Head)
	if err != nil || fork != wts[0].Head {
		t.Fatalf("fork %q, main %q, err %v", fork, wts[0].Head, err)
	}
	data, ok, err := Show(main, fork, "docs/roadmap.toml")
	if err != nil || !ok || string(data) != "# main\n" {
		t.Fatalf("show %q %v %v", data, ok, err)
	}
	if _, ok, err := Show(main, fork, "nope.toml"); ok || err != nil {
		t.Fatalf("missing file: ok %v err %v", ok, err)
	}
}

func TestListOutsideRepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	if _, _, err := List(t.TempDir()); err == nil {
		t.Fatal("no error outside a repository")
	}
}
