package tomledit

import (
	"fmt"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/Lorenzo-Se/plandeck/internal/roadmap"
)

// SetStatus returns text with the status of task id set to status.
func SetStatus(text, id, status string) (string, error) {
	d, t, err := parseTask(text, id)
	if err != nil {
		return "", err
	}
	i, ok := d.key(t, "status")
	if !ok {
		return "", fmt.Errorf("status missing")
	}
	return d.setValue(i, quote(status)), nil
}

// RemoveTask returns text without the lines of task id.
func RemoveTask(text, id string) (string, error) {
	d, t, err := parseTask(text, id)
	if err != nil {
		return "", err
	}
	return d.removeTask(t), nil
}

// parseTask parses text and finds task id in it.
func parseTask(text, id string) (*doc, block, error) {
	d, err := parseDoc(text)
	if err != nil {
		return nil, block{}, err
	}
	t, ok := d.find(id)
	if !ok {
		return nil, block{}, fmt.Errorf("task not found")
	}
	return d, t, nil
}

// AddTask returns text with the lines of t at the end of group, or of a new group at the end of the file.
func AddTask(text string, t roadmap.Task, group string) (string, error) {
	return insertInGroup(text, group, taskLines(t, newline(text)))
}

// Edit is what EditTask changes on the lines of a task. A nil field is left as it is; "" removes its key.
type Edit struct {
	Title, Parent, Note *string
	Comment             *string // the text of done --comment
	Group               *string // the task moves to the end of this group when it is in another
	Needs, After        []string
	RemoveNeeds         []string
	RemoveAfter         []string
}

// EditTask returns text with e applied to the lines of task id. Every step re-reads the text, so each works
// on the positions the one before left.
func EditTask(text, id string, e Edit) (string, error) {
	var steps []func(d *doc, tk block) (string, error)
	set := func(key string, v *string, literal func(string) string) {
		if v != nil {
			steps = append(steps, func(d *doc, tk block) (string, error) {
				if *v == "" {
					return d.removeKey(tk, key), nil
				}
				return d.setKey(tk, key, literal(*v)), nil
			})
		}
	}
	nl := newline(text)
	set("title", e.Title, quote)
	set("part_of", e.Parent, quote)
	set("note", e.Note, func(s string) string { return noteLiteral(s, nl) })
	set("comment", e.Comment, func(s string) string { return noteLiteral(s, nl) })
	for _, l := range []struct {
		key         string
		add, remove []string
	}{{"needs", e.Needs, e.RemoveNeeds}, {"after", e.After, e.RemoveAfter}} {
		for _, id := range l.add {
			steps = append(steps, func(d *doc, tk block) (string, error) { return d.addElement(tk, l.key, id), nil })
		}
		for _, id := range l.remove {
			steps = append(steps, func(d *doc, tk block) (string, error) { return d.removeElement(tk, l.key, id) })
		}
	}
	if e.Group != nil {
		steps = append(steps, func(d *doc, tk block) (string, error) {
			if d.groupOf(tk) == *e.Group {
				return d.text, nil
			}
			lines := d.taskText(tk)
			return insertInGroup(d.removeTask(tk), *e.Group, lines)
		})
	}
	for _, step := range steps {
		d, err := parseDoc(text)
		if err != nil {
			return "", err
		}
		tk, ok := d.find(id)
		if !ok {
			return "", fmt.Errorf("task not found")
		}
		if text, err = step(d, tk); err != nil {
			return "", err
		}
	}
	return text, nil
}

// insertInGroup returns text with lines, a task block, after the last statement of the first group named
// group, set off by a blank line. Without such a group it appends the group with the task at the end.
func insertInGroup(text, group, lines string) (string, error) {
	d, err := parseDoc(text)
	if err != nil {
		return "", err
	}
	nl := newline(text)
	for h, s := range d.stmts {
		if s.header != "[[group]]" {
			continue
		}
		if i, ok := d.key(block{keys: d.keysOf(h)}, "name"); !ok || d.value(i) != group {
			continue
		}
		last := h + 1
		for last < len(d.stmts) && d.stmts[last].header != "[[group]]" {
			last++
		}
		at := d.stmts[last-1].to
		return text[:at] + endLine(text[:at], nl) + nl + lines + text[at:], nil
	}
	text += endLine(text, nl)
	if text != "" && !isBlankLine(text, lineStart(text, len(text)-1)) {
		text += nl // a blank line before the new group
	}
	return text + "[[group]]" + nl + "name = " + quote(group) + nl + nl + lines, nil
}

// endLine returns the line ending text lacks at its end, if any.
func endLine(text, nl string) string {
	if text == "" || strings.HasSuffix(text, "\n") {
		return ""
	}
	return nl
}

// newline returns the line ending the file uses.
func newline(text string) string {
	if strings.Contains(text, "\r\n") {
		return "\r\n"
	}
	return "\n"
}

// taskLines returns the lines of a new [[group.task]] block for t.
func taskLines(t roadmap.Task, nl string) string {
	var b strings.Builder
	line := func(key, literal string) { b.WriteString(key + " = " + literal + nl) }
	b.WriteString("[[group.task]]" + nl)
	line("id", quote(t.ID))
	line("title", quote(t.Title))
	line("status", quote(string(t.Status)))
	if len(t.Needs) > 0 {
		line("needs", quoteList(t.Needs))
	}
	if len(t.After) > 0 {
		line("after", quoteList(t.After))
	}
	if t.Parent != "" {
		line("part_of", quote(t.Parent))
	}
	if t.Note != "" {
		line("note", noteLiteral(t.Note, nl))
	}
	return b.String()
}

func quoteList(ids []string) string {
	quoted := make([]string, len(ids))
	for i, id := range ids {
		quoted[i] = quote(id)
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

// noteLiteral returns s as a TOML string: a basic string for one line, else a multi-line basic string that
// starts on the next line and uses the file's line ending.
func noteLiteral(s, nl string) string {
	if !strings.Contains(s, "\n") {
		return quote(s)
	}
	var b strings.Builder
	b.WriteString(`"""` + nl)
	for i, r := range s {
		switch {
		case r == '\\':
			b.WriteString(`\\`)
		case r == '"' && (i+1 == len(s) || s[i+1] == '"'): // never three quotes in a row, nor one before the closing ones
			b.WriteString(`\"`)
		case r == '\n':
			b.WriteString(nl)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteRune(r)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, `\u%04X`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteString(`"""`)
	return b.String()
}

// groupOf returns the name of the group the task tk belongs to.
func (d *doc) groupOf(tk block) string {
	for h := tk.header; h >= 0; h-- {
		if d.stmts[h].header == "[[group]]" {
			if i, ok := d.key(block{keys: d.keysOf(h)}, "name"); ok {
				return d.value(i)
			}
			return ""
		}
	}
	return ""
}

// taskText returns the lines of tk, ending in a line ending.
func (d *doc) taskText(tk block) string {
	last := tk.header
	if len(tk.keys) > 0 {
		last = tk.keys[len(tk.keys)-1]
	}
	lines := d.text[lineStart(d.text, d.stmts[tk.header].from):d.stmts[last].to]
	return lines + endLine(lines, newline(d.text))
}

// setKey returns the text with key of tk set to literal: its value replaced, or a new line before the
// note (which may span lines and reads best last) or after the task's last line.
func (d *doc) setKey(tk block, key, literal string) string {
	if i, ok := d.key(tk, key); ok {
		return d.setValue(i, literal)
	}
	nl := newline(d.text)
	line := key + " = " + literal + nl
	if i, ok := d.key(tk, "note"); ok && key != "note" {
		at := lineStart(d.text, d.stmts[i].from)
		return d.text[:at] + line + d.text[at:]
	}
	last := tk.header
	if len(tk.keys) > 0 {
		last = tk.keys[len(tk.keys)-1]
	}
	at := d.stmts[last].to
	return d.text[:at] + endLine(d.text[:at], nl) + line + d.text[at:]
}

// removeKey returns the text without the lines of key of tk.
func (d *doc) removeKey(tk block, key string) string {
	i, ok := d.key(tk, key)
	if !ok {
		return d.text
	}
	s := d.stmts[i]
	return d.text[:lineStart(d.text, s.from)] + d.text[s.to:]
}

// span is the byte range of one element of an array.
type span struct{ from, to int }

// elements returns the elements of the array value of the key/value pair at index i, and the offset of its
// closing bracket.
func (d *doc) elements(i int) ([]span, int) {
	text, pos := d.text, d.stmts[i].valFrom+1
	var elems []span
	for {
		for pos < len(text) && strings.IndexByte(" \t\r\n,", text[pos]) >= 0 {
			pos++
		}
		switch text[pos] {
		case ']':
			return elems, pos
		case '#':
			pos = lineEnd(text, pos)
			continue
		}
		end, _ := scanValue(text, pos) // parseDoc has scanned this value before
		elems = append(elems, span{pos, end})
		pos = end
	}
}

// element decodes the element e as a string; "" when it is not one.
func (d *doc) element(e span) string {
	var m map[string]any
	if _, err := toml.Decode("v = "+d.text[e.from:e.to], &m); err != nil {
		return ""
	}
	v, _ := m["v"].(string)
	return v
}

// addElement returns the text with id added to the end of the array key of tk, or with a new key holding it.
// An array that spans lines gets a line of its own for id, indented like the element before it.
func (d *doc) addElement(tk block, key, id string) string {
	i, ok := d.key(tk, key)
	if !ok || d.text[d.stmts[i].valFrom] != '[' {
		return d.setKey(tk, key, quoteList([]string{id}))
	}
	elems, closing := d.elements(i)
	if len(elems) == 0 {
		return d.setValue(i, quoteList([]string{id}))
	}
	last := elems[len(elems)-1]
	if closeLine := lineStart(d.text, closing); closeLine > last.to && isBlankLine(d.text[:closing]+"\n", closeLine) {
		start := lineStart(d.text, last.from)
		indent := d.text[start:skipBlank(d.text, start)]
		comma := ","
		if next := skipBlank(d.text, last.to); next < len(d.text) && d.text[next] == ',' {
			comma = ""
		}
		line := indent + quote(id) + "," + newline(d.text)
		return d.text[:last.to] + comma + d.text[last.to:closeLine] + line + d.text[closeLine:]
	}
	return d.text[:last.to] + ", " + quote(id) + d.text[last.to:]
}

// removeElement returns the text with id taken out of the array key of tk; the key goes when it was the
// only element. An element on a line of its own goes with its line, comment included.
func (d *doc) removeElement(tk block, key, id string) (string, error) {
	i, ok := d.key(tk, key)
	if !ok || d.text[d.stmts[i].valFrom] != '[' {
		return "", fmt.Errorf("%s holds no list", key)
	}
	elems, _ := d.elements(i)
	at := -1
	for n, e := range elems {
		if d.element(e) == id {
			at = n
		}
	}
	switch {
	case at < 0:
		return "", fmt.Errorf("%s does not hold %s", key, id)
	case len(elems) == 1:
		return d.removeKey(tk, key), nil
	}
	e := elems[at]
	start := lineStart(d.text, e.from)
	rest := skipBlank(d.text, e.to)
	if rest < len(d.text) && d.text[rest] == ',' {
		rest = skipBlank(d.text, rest+1)
	}
	if skipBlank(d.text, start) == e.from && (rest == len(d.text) || strings.IndexByte("#\r\n", d.text[rest]) >= 0) {
		return d.text[:start] + d.text[lineEnd(d.text, e.from):], nil // the element has its line to itself
	}
	if at == len(elems)-1 {
		return d.text[:elems[at-1].to] + d.text[e.to:], nil // with the comma and space before it
	}
	return d.text[:e.from] + d.text[elems[at+1].from:], nil // with the comma and space after it
}
