package write

import (
	"slices"

	"github.com/Lorenzo-Se/plandeck/internal/roadmap"
)

// add returns r with the task of c appended to the end of its Group.
func add(r roadmap.Roadmap, c Change) (roadmap.Roadmap, Result, *Refused) {
	if _, _, taken := r.Find(c.ID); taken {
		return r, Result{}, Refuse("%s already exists", c.ID)
	}
	t := roadmap.Task{ID: c.ID, Status: roadmap.Open, Parent: value(c.Parent), Note: value(c.Body),
		Title: value(c.Title), Needs: slices.Clone(c.Needs), After: slices.Clone(c.After)}
	group := roadmap.Ungrouped
	if c.Group != nil {
		group = *c.Group
	}
	res := Result{ID: t.ID, Title: t.Title, Status: string(t.Status)}
	r, res.NewGroup = appendTo(r, group, t)
	return r, res, nil
}

// edit returns r with the fields of c changed on the task at r.Groups[gi].Tasks[ti].
func edit(r roadmap.Roadmap, c Change, gi, ti int) (roadmap.Roadmap, Result, *Refused) {
	t := r.Groups[gi].Tasks[ti]
	if t.Status == roadmap.Done {
		return r, Result{}, Refuse("%s is done (reopen it first)", t.ID)
	}
	if c.Title != nil {
		t.Title = *c.Title
	}
	if c.Body != nil {
		t.Note = *c.Body
	}
	if c.Parent != nil {
		if *c.Parent == "" && t.Parent == "" {
			return r, Result{}, Refuse("%s has no parent", t.ID)
		}
		t.Parent = *c.Parent
	}
	var refusal *Refused
	if t.Needs, refusal = edges(t.ID, t.Needs, c.Needs, c.RemoveNeeds, "%s already needs %s", "%s does not need %s"); refusal != nil {
		return r, Result{}, refusal
	}
	if t.After, refusal = edges(t.ID, t.After, c.After, c.RemoveAfter, "%s is already after %s", "%s is not after %s"); refusal != nil {
		return r, Result{}, refusal
	}
	res := Result{ID: t.ID, Title: t.Title, Status: string(t.Status)}
	if c.Group == nil || *c.Group == r.Groups[gi].Name {
		r.Groups[gi].Tasks[ti] = t
		return r, res, nil
	}
	g := &r.Groups[gi]
	g.Tasks = append(g.Tasks[:ti:ti], g.Tasks[ti+1:]...)
	r, res.NewGroup = appendTo(r, *c.Group, t)
	return r, res, nil
}

// edges returns ids with add appended and remove taken out; adding an id it holds or removing one it lacks
// is refused with the wording of present or missing.
func edges(id string, ids, add, remove []string, present, missing string) ([]string, *Refused) {
	for _, dep := range add {
		if slices.Contains(ids, dep) {
			return nil, Refuse(present, id, dep)
		}
		ids = append(ids, dep)
	}
	for _, dep := range remove {
		i := slices.Index(ids, dep)
		if i < 0 {
			return nil, Refuse(missing, id, dep)
		}
		ids = slices.Delete(ids, i, i+1)
	}
	return ids, nil
}

// appendTo returns r with t at the end of the first Group named group, which is created at the end when
// there is none; created is then its name.
func appendTo(r roadmap.Roadmap, group string, t roadmap.Task) (roadmap.Roadmap, string) {
	for gi := range r.Groups {
		if r.Groups[gi].Name == group {
			r.Groups[gi].Tasks = append(r.Groups[gi].Tasks, t)
			return r, ""
		}
	}
	r.Groups = append(r.Groups, roadmap.Group{Name: group, Tasks: []roadmap.Task{t}})
	return r, group
}

func value(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
