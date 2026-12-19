package write

import (
	"errors"
	"reflect"
	"testing"

	"github.com/Lorenzo-Se/plandeck/internal/roadmap"
)

// limited is a Store whose source allows no Parent for "B" and records what it was asked and stored.
type limited struct {
	r         roadmap.Roadmap
	asked     [][2]string
	committed []Change
}

func (s *limited) Begin(Change) (Tx, error)             { return s, nil }
func (s *limited) Roadmap() (roadmap.Roadmap, []string) { return s.r, nil }
func (s *limited) Problems(_ Change, after roadmap.Roadmap) []string {
	return roadmap.Check(after)
}
func (s *limited) Commit(c Change, _ roadmap.Roadmap) (string, error) {
	s.committed = append(s.committed, c)
	return c.ID, nil
}
func (s *limited) CheckParent(_ roadmap.Roadmap, child, parent string) error {
	s.asked = append(s.asked, [2]string{child, parent})
	if child == "B" {
		return &Refused{Problems: []string{"the host allows one level: A already has a parent"}}
	}
	return nil
}

func newLimited() *limited {
	return &limited{r: roadmap.Roadmap{Groups: []roadmap.Group{{Name: "G", Tasks: []roadmap.Task{
		{ID: "A", Title: "a", Status: roadmap.Open},
		{ID: "B", Title: "b", Status: roadmap.Open},
	}}}}}
}

func ptr(s string) *string { return &s }

// Every add or edit that gives a task a Parent asks the source whether it can store it, and stops when not.
func TestAParentTheSourceCannotStoreIsRefused(t *testing.T) {
	s := newLimited()
	_, err := Do(s, Change{Op: Edit, ID: "B", PartOf: ptr("A")})
	refused, ok := errors.AsType[*Refused](err)
	if !ok || !reflect.DeepEqual(refused.Problems, []string{"the host allows one level: A already has a parent"}) {
		t.Fatalf("got %v", err)
	}
	if len(s.committed) != 0 {
		t.Fatalf("committed %v", s.committed)
	}
	if _, err := Do(s, Change{Op: Add, ID: "C", Title: ptr("c"), PartOf: ptr("A")}); err != nil {
		t.Fatal(err)
	}
	if _, err := Do(s, Change{Op: Edit, ID: "A", Title: ptr("x")}); err != nil {
		t.Fatal(err)
	}
	if _, err := Do(s, Change{Op: Edit, ID: "A", PartOf: ptr("")}); err == nil {
		t.Fatal("removing a missing parent: want a refusal")
	}
	if want := [][2]string{{"B", "A"}, {"C", "A"}}; !reflect.DeepEqual(s.asked, want) {
		t.Fatalf("asked %v, want %v", s.asked, want)
	}
}
