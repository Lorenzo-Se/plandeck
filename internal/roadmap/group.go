package roadmap

// GroupView is what the graph shows for one group: its tasks plus their direct prerequisites
// from other groups, laid out on their own.
type GroupView struct {
	Foreign     []string            `json:"foreign"`     // direct prerequisites (needs, after) from other groups, file order
	Open        map[string]Position `json:"open"`        // positions of the view's tasks that are not done
	All         map[string]Position `json:"all"`         // positions of all the view's tasks
	Edges       []int               `json:"edges"`       // indexes into Model.Edges of the edges that end at a task of the group
	Implied     []int               `json:"implied"`     // of Edges, those another path among the view's edges covers
	ImpliedOpen []int               `json:"impliedOpen"` // the same among tasks that are not done
}

// groupView computes the view of group name; ids in file order, group maps task id to group name.
// Only edges that end at a task of the group belong to the view, so an edge between two foreign
// tasks neither moves columns nor covers another edge.
func groupView(name string, ids []string, group map[string]string, edges []Edge, notDone func(string) bool) GroupView {
	v := GroupView{Foreign: []string{}, Edges: []int{}, Implied: []int{}, ImpliedOpen: []int{}}
	inView := map[string]bool{}
	deps := map[string][]string{}
	dependents := map[string][]string{}
	needsDependents := map[string][]string{}
	neededOpen := map[string]bool{} // tasks an open task of the group depends on
	var own []Edge
	for i, e := range edges {
		if group[e.To] != name {
			continue
		}
		v.Edges = append(v.Edges, i)
		own = append(own, e)
		inView[e.From] = true
		if notDone(e.To) {
			neededOpen[e.From] = true
		}
		deps[e.To] = append(deps[e.To], e.From)
		dependents[e.From] = append(dependents[e.From], e.To)
		if e.Kind == "needs" {
			needsDependents[e.From] = append(needsDependents[e.From], e.To)
		}
	}
	for _, id := range ids {
		if group[id] == name {
			inView[id] = true
		} else if inView[id] {
			v.Foreign = append(v.Foreign, id)
		}
	}

	shown := func(id string) bool { return inView[id] }
	// a foreign task that only done tasks of the group point to (a skipped after) is left out of the open graph
	shownOpen := func(id string) bool { return inView[id] && notDone(id) && (group[id] == name || neededOpen[id]) }
	v.Open = layout(ids, deps, dependents, shownOpen)
	v.All = layout(ids, deps, dependents, shown)
	impliedAll := implied(own, dependents, needsDependents, shown)
	impliedOpen := implied(own, dependents, needsDependents, shownOpen)
	for _, i := range v.Edges {
		key := edges[i].From + "\x00" + edges[i].To
		if impliedAll[key] {
			v.Implied = append(v.Implied, i)
		}
		if impliedOpen[key] {
			v.ImpliedOpen = append(v.ImpliedOpen, i)
		}
	}
	return v
}
