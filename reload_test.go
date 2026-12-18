package main

import (
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"testing"

	"github.com/Lorenzo-Se/plandeck/internal/server"
)

// listenForReload listens where serve listens for the project whose source has key and returns the projects
// that reload requests named, in order. It skips the test when that port is taken.
func listenForReload(t *testing.T, key string) func() []string {
	t.Helper()
	ln, err := net.Listen("tcp", server.Address(key))
	if err != nil {
		t.Skipf("port of the project taken: %v", err)
	}
	requests := make(chan string, 10)
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" && r.URL.Path == "/api/reload" {
			project, err := url.QueryUnescape(r.Header.Get("Plandeck-Project"))
			if err != nil {
				project = "malformed " + r.Header.Get("Plandeck-Project")
			}
			requests <- project
		}
		w.WriteHeader(http.StatusNoContent)
	})}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return func() []string {
		got := []string{}
		for {
			select {
			case p := <-requests:
				got = append(got, p)
			default:
				return got
			}
		}
	}
}

func TestWriteAsksRunningServeToReload(t *testing.T) {
	dir := project(t, handKept)
	key := filepath.Join(dir, "docs", "roadmap.toml")
	requests := listenForReload(t, key)

	if _, _, code := runIn(dir, "start", "A.3"); code != 1 { // refused: A.2 is not done
		t.Fatalf("exit %d", code)
	}
	if got := requests(); len(got) != 0 {
		t.Fatalf("reload after a refused write: %q", got)
	}
	if _, errOut, code := runIn(dir, "start", "A.2"); code != 0 {
		t.Fatalf("exit %d %q", code, errOut)
	}
	if got := requests(); len(got) != 1 || got[0] != key {
		t.Fatalf("reload requests %q, want one for %q", got, key)
	}
}

func TestAddAndEditAskRunningServeToReload(t *testing.T) {
	dir := project(t, handKept)
	key := filepath.Join(dir, "docs", "roadmap.toml")
	requests := listenForReload(t, key)

	if _, errOut, code := runIn(dir, "add", "Seeds", "--id", "H.2", "--group", "Harvest"); code != 0 {
		t.Fatalf("add: exit %d %q", code, errOut)
	}
	if _, errOut, code := runIn(dir, "edit", "H.2", "--title", "Seed swap"); code != 0 {
		t.Fatalf("edit: exit %d %q", code, errOut)
	}
	if _, _, code := runIn(dir, "edit", "H.2", "--needs", "X.9"); code != 1 { // refused: unknown task
		t.Fatalf("refused edit: exit %d", code)
	}
	if got := requests(); len(got) != 2 || got[0] != key || got[1] != key {
		t.Fatalf("reload requests %q, want two for %q", got, key)
	}
}
