package main

import "testing"

// next, check and migrate print JSON with --json, like every command that prints a result (review M4).
func TestNextPrintsJSONOnRequest(t *testing.T) {
	out, errOut, code := runIn(project(t, handKept), "next", "--json")
	if out != `[{"id":"A.2","title":"Roles: gardener & admin!"}]`+"\n" || errOut != "" || code != 0 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
	if out, errOut, code := runIn(project(t, "[[group]]\nname = \"A\"\n"), "next", "--json"); out != "[]\n" || errOut != "" || code != 0 {
		t.Fatalf("empty: got %q %q %d", out, errOut, code)
	}
}

func TestCheckPrintsJSONOnRequest(t *testing.T) {
	if out, errOut, code := runIn(project(t, handKept), "check", "--json"); out != `{"problems":[]}`+"\n" || errOut != "" || code != 0 {
		t.Fatalf("valid: got %q %q %d", out, errOut, code)
	}
	out, errOut, code := runIn(project(t, brokenRunning), "check", "--json")
	if out != `{"problems":["A.2: running but needs A.1, which is not done"]}`+"\n" || errOut != "" || code != 1 {
		t.Fatalf("problems: got %q %q %d", out, errOut, code)
	}
}

func TestNextAndCheckRefuseOtherArguments(t *testing.T) {
	for _, args := range [][]string{{"next", "--bogus"}, {"check", "A.1"}, {"next", "x"}} {
		if out, errOut, code := runIn(project(t, handKept), args...); out != "" || errOut == "" || code != 2 {
			t.Errorf("%v: got %q %q %d", args, out, errOut, code)
		}
	}
}

func TestMigratePrintsJSONOnRequest(t *testing.T) {
	dir, h := migrating(t, toMigrate)
	out, errOut, code := runEnv(h.env(), dir, "migrate", "--json")
	want := `{"repository":"github.com/acme/garden","file":"docs/roadmap.toml","applied":false,"issues":[` +
		`{"id":"A.1","title":"Sign-up","group":"Accounts","status":"done","needs":[],"after":[]},` +
		`{"id":"A.3","title":"Accounts done right","group":"Accounts","status":"open","needs":[],"after":[]},` +
		`{"id":"A.2","title":"Roles","group":"Accounts","status":"running","needs":["A.1"],"after":["H.1"],"partOf":"A.3"},` +
		`{"id":"H.1","title":"Harvest posts","group":"Harvest","status":"open","needs":[],"after":[]}],"unstorable":[]}` + "\n"
	if out != want || errOut != "" || code != 0 {
		t.Fatalf("dry run: got %q %q %d", out, errOut, code)
	}
	out, errOut, code = runEnv(h.env(), dir, "migrate", "--apply", "--json")
	want = `{"repository":"github.com/acme/garden","file":"docs/roadmap.toml","applied":true,"issues":[` +
		`{"id":"A.1","title":"Sign-up","group":"Accounts","status":"done","needs":[],"after":[],"number":1},` +
		`{"id":"A.3","title":"Accounts done right","group":"Accounts","status":"open","needs":[],"after":[],"number":2},` +
		`{"id":"A.2","title":"Roles","group":"Accounts","status":"running","needs":["A.1"],"after":["H.1"],"partOf":"A.3","number":3},` +
		`{"id":"H.1","title":"Harvest posts","group":"Harvest","status":"open","needs":[],"after":[],"number":4}],"unstorable":[]}` + "\n"
	if out != want || errOut != "" || code != 0 {
		t.Fatalf("apply: got %q %q %d", out, errOut, code)
	}
}
