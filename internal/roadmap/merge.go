package roadmap

import (
	"fmt"
	"slices"
	"strings"
)

// Branch is one worktree: its label, its roadmap at the fork point and its live roadmap (already passed Check).
type Branch struct {
	Label      string
	Fork, Tree Roadmap
}

// Origin tells how one branch changed one task.
type Origin struct {
	Branch string   `json:"branch"`
	New    bool     `json:"new,omitempty"`
	Status Status   `json:"status,omitempty"` // set when the branch changed the status
	Fields []string `json:"fields"`           // changed among "title", "note", "comment", "group", "part_of", "needs", "after", in this order
}

type Merged struct {
	Roadmap Roadmap
	Origins map[string][]Origin // task id -> one entry per branch that changed it, in branch order
	Notices []string            // conflicts and left-out branches
}

// Merge applies the changes of each branch, in order, onto base; baseLabel names the base in notices.
// A branch's changes are its tree compared with its fork, task by task. A branch whose changes make
// the result fail Check is left out with a notice.
func Merge(baseLabel string, base Roadmap, branches []Branch) Merged {
	mg := Merged{Roadmap: clone(base), Origins: map[string][]Origin{}, Notices: []string{}}
	baseIdx, _ := index(base)
	changedBy := map[string][]string{} // task id -> branches that change it without removing it, in order
	for _, b := range branches {
		fork, _ := index(b.Fork)
		tree, _ := index(b.Tree)
		for id, t := range tree {
			if f, ok := fork[id]; ok && !same(f, t) {
				changedBy[id] = append(changedBy[id], b.Label)
			}
		}
	}
	m := &merger{baseLabel: baseLabel, base: baseIdx, baseRoadmap: base, changedBy: changedBy,
		set: map[string]setting{}, conflicted: map[string]bool{}}
	for _, b := range branches {
		run := m.start(mg.Roadmap)
		run.apply(b)
		dropDangling(&run.r)
		dropEmptied(&run.r, base)
		if problems := Check(run.r); len(problems) > 0 {
			mg.Notices = append(mg.Notices, b.Label+" left out: "+problems[0])
			continue
		}
		m.set, m.conflicted = run.set, run.conflicted
		mg.Roadmap = run.r
		mg.Notices = append(mg.Notices, run.notices...)
		for _, st := range run.strips {
			mg.Origins[st.id] = strip(mg.Origins[st.id], st.label, st.field)
		}
		for _, o := range run.origins {
			mg.Origins[o.id] = append(mg.Origins[o.id], o.Origin)
		}
	}
	for id, o := range mg.Origins {
		if len(o) == 0 {
			delete(mg.Origins, id)
		}
	}
	return mg
}

// Model builds the merged roadmap and attaches origins and notices.
func (mg Merged) Model() Model {
	m := Build(mg.Roadmap)
	for i := range m.Tasks {
		if o, ok := mg.Origins[m.Tasks[i].ID]; ok {
			m.Tasks[i].Origins = o
		}
	}
	m.Notices = append(m.Notices, mg.Notices...)
	return m
}

type taskOrigin struct {
	id string
	Origin
}

// placed is a task with its group and the id of the task before it in that group ("" for the first).
type placed struct {
	task        Task
	group, pred string
}

func index(r Roadmap) (map[string]placed, []string) {
	byID := map[string]placed{}
	var order []string
	for _, g := range r.Groups {
		pred := ""
		for _, t := range g.Tasks {
			byID[t.ID] = placed{t, g.Name, pred}
			order = append(order, t.ID)
			pred = t.ID
		}
	}
	return byID, order
}

// same reports whether two versions of a task are equal, needs and after compared as sets.
func same(a, b placed) bool {
	return a.group == b.group && a.task.Status == b.task.Status && a.task.Title == b.task.Title &&
		a.task.Note == b.task.Note && a.task.Comment == b.task.Comment && a.task.Parent == b.task.Parent && sameSet(a.task.Needs, b.task.Needs) && sameSet(a.task.After, b.task.After)
}

func sameSet(a, b []string) bool {
	return len(a) == len(b) && !slices.ContainsFunc(a, func(id string) bool { return !slices.Contains(b, id) })
}

// setting is the value a branch gave a field and the branch that gave it.
type setting struct{ label, value string }

// merger holds what the branches applied so far set, to tell conflicts.
type merger struct {
	baseLabel   string
	base        map[string]placed
	baseRoadmap Roadmap
	changedBy   map[string][]string
	set         map[string]setting // field key -> value set by an applied branch
	conflicted  map[string]bool    // field keys in conflict: they keep the base value
}

// run is one branch being applied to a copy of the result; it counts only if the copy passes Check.
type run struct {
	*merger
	r          Roadmap
	set        map[string]setting
	conflicted map[string]bool
	notices    []string
	origins    []taskOrigin
	strips     []stripped
}

// strip removes field from the origin an earlier branch recorded, after a later branch conflicted with it.
type stripped struct{ id, label, field string }

func (m *merger) start(r Roadmap) *run {
	set := map[string]setting{}
	for k, v := range m.set {
		set[k] = v
	}
	conflicted := map[string]bool{}
	for k, v := range m.conflicted {
		conflicted[k] = v
	}
	return &run{merger: m, r: clone(r), set: set, conflicted: conflicted}
}

// field decides whether branch label may set the field named by key to v. subject and name word the
// notice. baseChanged: the base set the field to baseValue since the branch's fork point. An earlier
// branch that set another value is a conflict too; its origin loses the field.
func (r *run) field(key, subject, name, label, v string, baseChanged bool, baseValue string) bool {
	if r.conflicted[key] {
		return false
	}
	if prev, ok := r.set[key]; ok {
		if prev.value == v {
			return true
		}
		r.conflicted[key] = true
		r.notices = append(r.notices, fmt.Sprintf("%s: %s and %s change %s differently", subject, prev.label, label, name))
		if name != "plan" {
			id, _, _ := strings.Cut(key, "\x00")
			r.strips = append(r.strips, stripped{id, prev.label, name})
		}
		return false
	}
	if baseChanged && v != baseValue {
		r.conflicted[key] = true
		r.notices = append(r.notices, fmt.Sprintf("%s: %s and %s change %s differently", subject, label, r.baseLabel, name))
		return false
	}
	r.set[key] = setting{label, v}
	return true
}

// apply applies the changes of b to r.r.
func (r *run) apply(b Branch) {
	fork, _ := index(b.Fork)
	tree, order := index(b.Tree)
	for _, id := range order {
		t := tree[id]
		f, inFork := fork[id]
		if _, _, ok := locate(r.r, id); !ok {
			if !inFork {
				insert(&r.r, t.task, t.group, t.pred)
				for _, fv := range append(fieldsOf(t), depsOf(t)...) {
					r.set[id+"\x00"+fv.name] = setting{b.Label, fv.value}
				}
				r.origins = append(r.origins, taskOrigin{id, Origin{Branch: b.Label, New: true, Fields: []string{}}})
			}
			continue // in the fork but no longer here: the base deleted it since the fork point
		}
		if !inFork {
			// a new id the result already has: every field that differs from it is a conflict
			cur, _ := r.placedAt(id)
			f = cur
			f.task.Status = Open
		}
		r.change(id, b.Label, f, t, !inFork)
	}
	for id, f := range fork {
		if _, ok := tree[id]; ok {
			continue
		}
		gi, ti, ok := locate(r.r, id)
		if !ok {
			continue
		}
		if bt, ok := r.base[id]; ok && !same(bt, f) {
			r.notices = append(r.notices, fmt.Sprintf("%s: %s removes it, %s changes it", id, b.Label, r.baseLabel))
			continue
		}
		if i := slices.IndexFunc(r.changedBy[id], func(l string) bool { return l != b.Label }); i >= 0 {
			r.notices = append(r.notices, fmt.Sprintf("%s: %s removes it, %s changes it", id, b.Label, r.changedBy[id][i]))
			continue
		}
		r.r.Groups[gi].Tasks = slices.Delete(r.r.Groups[gi].Tasks, ti, ti+1)
	}
	forkPlans := map[string]string{}
	for _, g := range b.Fork.Groups {
		forkPlans[g.Name] = g.Plan
	}
	for _, g := range b.Tree.Groups {
		if g.Plan == forkPlans[g.Name] {
			continue
		}
		gi := slices.IndexFunc(r.r.Groups, func(rg Group) bool { return rg.Name == g.Name })
		if gi < 0 {
			continue
		}
		bi := slices.IndexFunc(r.baseRoadmap.Groups, func(bg Group) bool { return bg.Name == g.Name })
		baseChanged, baseValue := false, ""
		if bi >= 0 {
			baseValue = r.baseRoadmap.Groups[bi].Plan
			baseChanged = baseValue != forkPlans[g.Name]
		}
		if r.field("plan\x00"+g.Name, "group "+g.Name, "plan", b.Label, g.Plan, baseChanged, baseValue) {
			r.r.Groups[gi].Plan = g.Plan
		} else if bi >= 0 {
			r.r.Groups[gi].Plan = baseValue
		}
	}
}

type fieldValue struct{ name, value string }

// fieldsOf returns the fields a branch can change on its own, other than status and dependencies.
func fieldsOf(p placed) []fieldValue {
	return []fieldValue{{"title", p.task.Title}, {"note", p.task.Note}, {"comment", p.task.Comment}, {"group", p.group},
		{"part_of", p.task.Parent}}
}

// depsOf returns needs and after as comparable values, each sorted.
func depsOf(p placed) []fieldValue {
	join := func(ids []string) string { return strings.Join(slices.Sorted(slices.Values(ids)), " ") }
	return []fieldValue{{"needs", join(p.task.Needs)}, {"after", join(p.task.After)}}
}

func (r *run) placedAt(id string) (placed, bool) {
	gi, ti, ok := locate(r.r, id)
	if !ok {
		return placed{}, false
	}
	pred := ""
	if ti > 0 {
		pred = r.r.Groups[gi].Tasks[ti-1].ID
	}
	return placed{r.r.Groups[gi].Tasks[ti], r.r.Groups[gi].Name, pred}, true
}

// change applies how branch label changed task id from f to t. strict: the result had the id before the
// branch added it, so any difference in a field is a conflict with whoever set it.
func (r *run) change(id, label string, f, t placed, strict bool) {
	o := Origin{Branch: label, Fields: []string{}}
	cur, _ := r.placedAt(id)
	bt, inBase := r.base[id]
	if t.task.Status != f.task.Status && (!strict || t.task.Status != cur.task.Status) {
		o.Status = t.task.Status
		if rank(t.task.Status) > rank(cur.task.Status) {
			gi, ti, _ := locate(r.r, id)
			r.r.Groups[gi].Tasks[ti].Status = t.task.Status
		}
	}
	tv, fv, bv := fieldsOf(t), fieldsOf(f), fieldsOf(bt)
	for i, tf := range tv {
		name := tf.name
		if tv[i].value == fv[i].value {
			continue
		}
		baseChanged := strict || inBase && bv[i].value != fv[i].value
		baseValue := bv[i].value
		if strict {
			baseValue = fv[i].value // what the result holds
		}
		value := tv[i].value
		ok := r.field(id+"\x00"+name, id, name, label, value, baseChanged, baseValue)
		if !ok {
			if !inBase {
				continue // keep the value of the branch that added the task
			}
			value = bv[i].value
		}
		r.setField(id, name, value, t.pred)
		if ok {
			o.Fields = append(o.Fields, name)
		}
	}
	gi, ti, _ := locate(r.r, id)
	cur.task = r.r.Groups[gi].Tasks[ti]
	if strict {
		cv, tv := depsOf(cur), depsOf(t)
		for i := range cv {
			if cv[i].value != tv[i].value {
				r.field(id+"\x00"+cv[i].name, id, cv[i].name, label, tv[i].value, true, cv[i].value)
			}
		}
	} else {
		needs, needsChanged := applyDeps(cur.task.Needs, f.task.Needs, t.task.Needs)
		after, afterChanged := applyDeps(cur.task.After, f.task.After, t.task.After)
		r.r.Groups[gi].Tasks[ti].Needs, r.r.Groups[gi].Tasks[ti].After = needs, after
		if needsChanged {
			o.Fields = append(o.Fields, "needs")
		}
		if afterChanged {
			o.Fields = append(o.Fields, "after")
		}
	}
	if o.Status != "" || len(o.Fields) > 0 {
		r.origins = append(r.origins, taskOrigin{id, o})
	}
}

// setField sets title, note, comment, group or part_of of task id; a new group moves the task after pred there.
func (r *run) setField(id, name, value, pred string) {
	gi, ti, _ := locate(r.r, id)
	t := &r.r.Groups[gi].Tasks[ti]
	switch name {
	case "title":
		t.Title = value
	case "note":
		t.Note = value
	case "comment":
		t.Comment = value
	case "part_of":
		t.Parent = value
	case "group":
		if r.r.Groups[gi].Name == value {
			return
		}
		moved := *t
		r.r.Groups[gi].Tasks = slices.Delete(r.r.Groups[gi].Tasks, ti, ti+1)
		insert(&r.r, moved, value, pred)
	}
}

// strip removes field from the origin of branch label; an origin left without changes is dropped.
func strip(origins []Origin, label, field string) []Origin {
	out := []Origin{}
	for _, o := range origins {
		if o.Branch == label {
			o.Fields = slices.DeleteFunc(slices.Clone(o.Fields), func(f string) bool { return f == field })
			if !o.New && o.Status == "" && len(o.Fields) == 0 {
				continue
			}
		}
		out = append(out, o)
	}
	return out
}

// applyDeps adds to cur the ids tree has and fork lacks, and removes those fork has and tree lacks.
func applyDeps(cur, fork, tree []string) ([]string, bool) {
	out := slices.Clone(cur)
	changed := false
	for _, id := range tree {
		if !slices.Contains(fork, id) {
			changed = true
			if !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
	}
	for _, id := range fork {
		if !slices.Contains(tree, id) {
			changed = true
			out = slices.DeleteFunc(out, func(d string) bool { return d == id })
		}
	}
	return out, changed
}

func rank(s Status) int {
	switch s {
	case Done:
		return 2
	case Running:
		return 1
	}
	return 0
}

// locate returns the group and task index of id in r.
func locate(r Roadmap, id string) (gi, ti int, ok bool) {
	for gi, g := range r.Groups {
		for ti, t := range g.Tasks {
			if t.ID == id {
				return gi, ti, true
			}
		}
	}
	return 0, 0, false
}

// insert puts a copy of t into group after the task pred, or at the end of the group when pred is not
// there; a group r lacks is appended.
func insert(r *Roadmap, t Task, group, pred string) {
	t.Needs, t.After = slices.Clone(t.Needs), slices.Clone(t.After) // t may belong to a branch's roadmap
	gi := slices.IndexFunc(r.Groups, func(g Group) bool { return g.Name == group })
	if gi < 0 {
		r.Groups = append(r.Groups, Group{Name: group})
		gi = len(r.Groups) - 1
	}
	tasks := r.Groups[gi].Tasks
	at := len(tasks)
	if i := slices.IndexFunc(tasks, func(x Task) bool { return x.ID == pred }); pred != "" && i >= 0 {
		at = i + 1
	}
	r.Groups[gi].Tasks = slices.Insert(tasks, at, t)
}

// dropDangling removes ids in needs, after and part_of that point to a task r does not have.
func dropDangling(r *Roadmap) {
	_, order := index(*r)
	missing := func(id string) bool { return !slices.Contains(order, id) }
	for gi := range r.Groups {
		for ti := range r.Groups[gi].Tasks {
			t := &r.Groups[gi].Tasks[ti]
			t.Needs = slices.DeleteFunc(t.Needs, missing)
			t.After = slices.DeleteFunc(t.After, missing)
			if t.Parent != "" && missing(t.Parent) {
				t.Parent = ""
			}
		}
	}
}

// dropEmptied removes groups that had tasks in base and have none in r.
func dropEmptied(r *Roadmap, base Roadmap) {
	r.Groups = slices.DeleteFunc(r.Groups, func(g Group) bool {
		if len(g.Tasks) > 0 {
			return false
		}
		bi := slices.IndexFunc(base.Groups, func(bg Group) bool { return bg.Name == g.Name })
		return bi >= 0 && len(base.Groups[bi].Tasks) > 0
	})
}

func clone(r Roadmap) Roadmap {
	out := Roadmap{Groups: make([]Group, len(r.Groups))}
	for gi, g := range r.Groups {
		g.Tasks = slices.Clone(g.Tasks)
		for ti := range g.Tasks {
			g.Tasks[ti].Needs = slices.Clone(g.Tasks[ti].Needs)
			g.Tasks[ti].After = slices.Clone(g.Tasks[ti].After)
		}
		out.Groups[gi] = g
	}
	return out
}
