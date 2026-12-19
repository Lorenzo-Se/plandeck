package source

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Lorenzo-Se/plandeck/internal/issuehost"
	"github.com/Lorenzo-Se/plandeck/internal/roadmap"
	"github.com/Lorenzo-Se/plandeck/internal/write"
)

// Issues is the issue source: the issues of a repository on its issue host (ADR-0001). Each issue is a task;
// its group, dependencies and running state are labels (ADR-0002).
type Issues struct {
	host     issuehost.Host
	key, dir string
	now      func() time.Time
}

// NewIssues returns the issue source on host. key names the repository, dir is a folder of the project
// (worktrees are listed from there), now is the clock that places the window of closed issues.
func NewIssues(host issuehost.Host, key, dir string, now func() time.Time) *Issues {
	return &Issues{host: host, key: key, dir: dir, now: now}
}

func (s *Issues) Kind() Kind { return KindIssues }

func (s *Issues) Key() string { return s.key }

func (s *Issues) Dir() string { return s.dir }

// window is how far back closed issues are loaded; older ones only when an open issue names them.
const window = 90 * 24 * time.Hour

// Ungrouped is the last group, of the tasks without a group label.
const Ungrouped = "Ungrouped"

// Load reads all open issues, the issues closed within the window, the closed issues an open one depends
// on, and the closed Parents of open tasks up to the top of their tree.
func (s *Issues) Load() (roadmap.Roadmap, []string) {
	r, problems, err := s.read()
	if err != nil {
		return roadmap.Roadmap{}, []string{err.Error()}
	}
	return r, problems
}

// read is Load that tells the host's failure (err) apart from the problems of the roadmap it read.
func (s *Issues) read() (roadmap.Roadmap, []string, error) {
	issues, err := s.fetch()
	if err != nil {
		return roadmap.Roadmap{}, nil, err
	}
	r, problems := roadmapOf(issues)
	return r, problems, nil
}

// roadmapOf maps issues, ordered by number, to the roadmap and the problems Load reports for them.
func roadmapOf(issues []issuehost.Issue) (roadmap.Roadmap, []string) {
	r, problems := fromIssues(issues, false)
	return r, append(problems, roadmap.Check(r)...)
}

// fetch reads the issues Load reads, ordered by number.
func (s *Issues) fetch() ([]issuehost.Issue, error) {
	issues, err := s.host.Issues(s.now().Add(-window))
	if err != nil {
		return nil, err
	}
	loaded := map[int]bool{}
	byNumber := map[int]issuehost.Issue{}
	for _, i := range issues {
		loaded[i.Number] = true
		byNumber[i.Number] = i
	}
	var missing []int
	want := func(n int) {
		if !loaded[n] {
			loaded[n] = true
			missing = append(missing, n)
		}
	}
	// climb walks up the Parents of an open task and asks for the first one not loaded; Lookup continues
	// from there.
	climbed := map[int]bool{}
	climb := func(n int) {
		for n != 0 && !climbed[n] {
			climbed[n] = true
			i, ok := byNumber[n]
			if !ok {
				want(n)
				return
			}
			n = i.Parent
		}
	}
	for _, i := range issues {
		if i.State != issuehost.Open {
			continue
		}
		for _, l := range i.Labels {
			if _, n, ok := dependency(l); ok {
				want(n)
			}
		}
		climb(i.Parent)
	}
	for len(missing) > 0 {
		slices.Sort(missing)
		more, err := s.host.Lookup(missing)
		if err != nil {
			return nil, err
		}
		missing = nil
		for _, i := range more {
			byNumber[i.Number] = i
			if climbed[i.Number] {
				climb(i.Parent)
			}
		}
		issues = append(issues, more...)
	}
	slices.SortFunc(issues, func(a, b issuehost.Issue) int { return a.Number - b.Number })
	return issues, nil
}

// taskID returns the id of the task of issue n; an issue not created yet has number 0.
func taskID(n int) string {
	if n == 0 {
		return write.NewID
	}
	return "#" + strconv.Itoa(n)
}

var depLabel = regexp.MustCompile(`^(needs|after):#([1-9][0-9]*)$`)

// dependency reads a needs:#n or after:#n label.
func dependency(label string) (kind string, n int, ok bool) {
	m := depLabel.FindStringSubmatch(label)
	if m == nil {
		return "", 0, false
	}
	n, err := strconv.Atoi(m[2])
	return m[1], n, err == nil
}

// fromIssues maps issues, ordered by number, to the roadmap. Dropped issues are left out; a dependency of an
// open task on one, or an open task that is part of one, is a problem, as are roadmap labels an open task
// carries in a form plandeck cannot read.
// A closed task keeps only its dependencies and Parent among loaded tasks: the others are history outside the
// window. With keepDropped, an open task keeps its links to Dropped tasks too, for a write that removes them.
func fromIssues(issues []issuehost.Issue, keepDropped bool) (roadmap.Roadmap, []string) {
	var problems []string
	byNumber := map[int]issuehost.Issue{}
	for _, i := range issues {
		byNumber[i.Number] = i
	}
	type member struct {
		number int
		group  string
		task   roadmap.Task
	}
	var members []member
	for _, i := range issues {
		if i.State == issuehost.Dropped {
			continue
		}
		isOpen := i.State == issuehost.Open
		problem := func(format string, args ...any) {
			if isOpen {
				problems = append(problems, taskID(i.Number)+": "+fmt.Sprintf(format, args...))
			}
		}
		t := roadmap.Task{ID: taskID(i.Number), Title: i.Title, Status: roadmap.Open, Note: note(i.Body, i.URL)}
		if !isOpen {
			t.Status = roadmap.Done
		}
		group := ""
		for _, l := range i.Labels {
			switch {
			case l == "running":
				if isOpen {
					t.Status = roadmap.Running
				}
			case strings.HasPrefix(l, "needs:") || strings.HasPrefix(l, "after:"):
				kind, n, ok := dependency(l)
				if !ok {
					name, _, _ := strings.Cut(l, ":")
					problem("label %q is not %s:#<number>", l, name)
					continue
				}
				dep, loaded := byNumber[n]
				if loaded && dep.State == issuehost.Dropped {
					problem("%s %s, which was closed as %s", kind, taskID(n), dep.Reason)
					if !keepDropped || !isOpen {
						continue
					}
				}
				if !isOpen && !loaded {
					continue
				}
				if kind == "needs" {
					t.Needs = append(t.Needs, taskID(n))
				} else {
					t.After = append(t.After, taskID(n))
				}
			case strings.HasPrefix(l, "group:"):
				name := strings.TrimSpace(strings.TrimPrefix(l, "group:"))
				switch {
				case name == "":
					problem("label %q names no group", l)
				case group == "":
					group = name
				default:
					problem("labels group:%s and group:%s, but a task has one group", group, name)
				}
			}
		}
		// The host's parent link is the Parent (ADR-0006); part-of: labels mean nothing.
		if i.Parent != 0 {
			parent, loaded := byNumber[i.Parent]
			switch {
			case loaded && parent.State == issuehost.Dropped:
				problem("part of %s, which was closed as %s", taskID(i.Parent), parent.Reason)
				if keepDropped && isOpen {
					t.PartOf = taskID(i.Parent)
				}
			case loaded || isOpen: // Load reads the Parents of open tasks; one that is not there is unknown
				t.PartOf = taskID(i.Parent)
			}
		}
		t.OutsideParent = i.OutsideParent
		if group == "" {
			group = Ungrouped
		}
		members = append(members, member{i.Number, group, t})
	}

	// Groups are ordered by their lowest open issue number, groups with only closed issues after them by
	// their lowest number, and Ungrouped last.
	type rank struct{ lowestOpen, lowest int } // 0: none
	ranks := map[string]*rank{}
	var r roadmap.Roadmap
	index := map[string]int{}
	for _, m := range members {
		gi, ok := index[m.group]
		if !ok {
			gi = len(r.Groups)
			index[m.group] = gi
			r.Groups = append(r.Groups, roadmap.Group{Name: m.group})
			ranks[m.group] = &rank{lowest: m.number}
		}
		r.Groups[gi].Tasks = append(r.Groups[gi].Tasks, m.task)
		if rk := ranks[m.group]; m.task.Status != roadmap.Done && rk.lowestOpen == 0 {
			rk.lowestOpen = m.number
		}
	}
	slices.SortFunc(r.Groups, func(a, b roadmap.Group) int {
		ra, rb := ranks[a.Name], ranks[b.Name]
		return cmp.Or(
			compareBool(a.Name == Ungrouped, b.Name == Ungrouped),
			compareBool(ra.lowestOpen == 0, rb.lowestOpen == 0),
			cmp.Compare(ra.lowestOpen, rb.lowestOpen),
			cmp.Compare(ra.lowest, rb.lowest),
		)
	})
	return r, problems
}

// compareBool orders false before true.
func compareBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	default:
		return -1
	}
}

// noteLength is how many characters of an issue's body its task's note keeps.
const noteLength = 200

var heading = regexp.MustCompile(`^#{1,6}(\s|$)`)

// note is the shortened body, without headings, followed by the link to the issue.
func note(body, url string) string {
	var words []string
	for line := range strings.Lines(body) {
		line = strings.TrimSpace(line)
		if !heading.MatchString(line) {
			words = append(words, strings.Fields(line)...)
		}
	}
	short := strings.Join(words, " ")
	if runes := []rune(short); len(runes) > noteLength {
		short = string(runes[:noteLength])
		if cut := strings.LastIndex(short, " "); cut > 0 {
			short = short[:cut]
		}
		short += "…"
	}
	return strings.TrimSpace(short + " " + url)
}

// Watch follows the issues for serve. It reads them on the first Poll, and again every refreshEvery and on
// Refresh; those later reads run in the background, so a slow host never holds up the worktrees. A worktree
// on a branch named <number>-… works on task #<number>; worktrees hold no roadmap of their own, so nothing is
// merged.
func (s *Issues) Watch() Live { return &issuesLive{src: s, errors: []string{}} }

// refreshEvery is how often serve reads the issues again; webhooks cannot reach serve (ADR-0003).
const refreshEvery = 30 * time.Second

type issuesLive struct {
	src *Issues

	mu      sync.Mutex
	read    bool      // the first read happened
	reading bool      // a read runs in the background
	due     time.Time // when the next read is due
	asked   bool      // Refresh asked for a read
	r       roadmap.Roadmap
	errors  []string
	last    time.Time // when the host last answered; zero before it did
	failed  error     // why the host did not answer the reads since last; nil when it did
	labels  []string  // labels of the worktrees, in git's order
}

func (l *issuesLive) Poll() bool {
	l.mu.Lock()
	first := !l.read
	start := first || !l.reading && (l.asked || !l.src.now().Before(l.due))
	if start {
		l.read, l.reading, l.asked = true, true, false
	}
	l.mu.Unlock()
	switch {
	case first:
		l.load()
	case start:
		go l.load()
	}
	return false
}

func (l *issuesLive) Refresh() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.asked = true
}

// load reads the issues and keeps what it read. When the host fails after it answered once, the view keeps
// the last roadmap and tells since when it was not refreshed; there is no copy on disk (ADR-0003).
func (l *issuesLive) load() {
	r, problems, err := l.src.read()
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.src.now()
	l.reading, l.due = false, now.Add(refreshEvery)
	if err != nil && !l.last.IsZero() {
		l.failed = err
		return
	}
	if err != nil {
		problems = []string{err.Error()}
	} else {
		l.last, l.failed = now, nil
	}
	if len(problems) == 0 {
		l.r, l.errors = r, []string{}
	} else {
		l.errors = problems
	}
}

func (l *issuesLive) PollWorktrees(wts *Worktrees) {
	if wts == nil {
		return
	}
	labels := make([]string, len(wts.List))
	for i, wt := range wts.List {
		labels[i] = wt.Label
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.labels = labels
}

func (l *issuesLive) View(map[string]bool) View {
	l.mu.Lock()
	defer l.mu.Unlock()
	notices := []string{}
	if l.failed != nil {
		notices = append(notices, fmt.Sprintf("issues not refreshed since %s: %v", l.last.Format("15:04"), l.failed))
	}
	status := statuses(l.r)
	tasks, runsIn := map[string]string{}, map[string][]string{}
	for _, label := range l.labels {
		id, ok := branchTask(label)
		if _, known := status[id]; !ok || !known {
			continue
		}
		tasks[label] = id
		if status[id] == roadmap.Running {
			runsIn[id] = append(runsIn[id], label)
		}
	}
	return View{
		Roadmap:   l.r,
		Problems:  slices.Clone(l.errors),
		Notices:   notices,
		Worktrees: map[string]WorktreeView{},
		RunsIn:    runsIn,
		Tasks:     tasks,
	}
}

var branchNumber = regexp.MustCompile(`^([1-9][0-9]*)-`)

// branchTask returns the id of the task a branch named <number>-… works on.
func branchTask(branch string) (id string, ok bool) {
	m := branchNumber.FindStringSubmatch(branch)
	if m == nil {
		return "", false
	}
	return "#" + m[1], true
}
