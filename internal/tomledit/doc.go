// Package tomledit edits the TOML roadmap file line by line (ADR-0004): it changes only the lines of the
// task a write changes, so comments, order and formatting of a hand-kept roadmap survive.
package tomledit

import (
	"fmt"
	"strings"

	"github.com/BurntSushi/toml"
)

// doc is the text of a TOML file for targeted edits: it finds the statements of a task and changes
// only their bytes, so comments, order and formatting of the rest of the file stay as they are. The toml
// decoder cannot do this, as it keeps no positions and re-encoding loses comments.
type doc struct {
	text  string
	stmts []stmt
}

// stmt is one statement of the file: a table header or a key/value pair, possibly spanning lines.
type stmt struct {
	from, to       int    // byte range in text, from the first non-blank character to the end of the line it ends on, line ending included
	header         string // "[[group.task]]" for a header, "" for a key/value pair
	key            string // the key of a key/value pair, decoded
	valFrom, valTo int    // byte range of the value of a key/value pair
}

// block is a [[group.task]] block: its header and its key/value pairs.
type block struct {
	header int // index of the header in stmts
	keys   []int
}

func parseDoc(text string) (*doc, error) {
	d := &doc{text: text}
	for pos := 0; pos < len(text); {
		start := skipBlank(text, pos)
		if start == len(text) {
			break
		}
		switch text[start] {
		case '\r', '\n':
			pos = lineEnd(text, start)
			continue
		case '#':
			pos = lineEnd(text, start)
			continue
		case '[':
			end := strings.IndexByte(text[start:], ']')
			if end < 0 {
				return nil, fmt.Errorf("unterminated table header")
			}
			end += start + 1
			if end < len(text) && text[end] == ']' {
				end++
			}
			d.stmts = append(d.stmts, stmt{from: start, to: lineEnd(text, end), header: strings.Join(strings.Fields(text[start:end]), "")})
			pos = lineEnd(text, end)
			continue
		}
		eq, err := scanKey(text, start)
		if err != nil {
			return nil, err
		}
		valFrom := skipBlank(text, eq+1)
		valTo, err := scanValue(text, valFrom)
		if err != nil {
			return nil, err
		}
		s := stmt{from: start, to: lineEnd(text, valTo), valFrom: valFrom, valTo: valTo}
		var m map[string]any
		if _, err := toml.Decode(text[start:valTo], &m); err != nil {
			return nil, err
		}
		for k := range m {
			s.key = k
		}
		d.stmts = append(d.stmts, s)
		pos = s.to
	}
	return d, nil
}

// find returns the [[group.task]] block whose id is id.
func (d *doc) find(id string) (block, bool) {
	for h, s := range d.stmts {
		if s.header != "[[group.task]]" {
			continue
		}
		t := block{header: h, keys: d.keysOf(h)}
		if i, ok := d.key(t, "id"); ok && d.value(i) == id {
			return t, true
		}
	}
	return block{}, false
}

// keysOf returns the key/value pairs that follow the header at index h, up to the next header.
func (d *doc) keysOf(h int) []int {
	var keys []int
	for i := h + 1; i < len(d.stmts) && d.stmts[i].header == ""; i++ {
		keys = append(keys, i)
	}
	return keys
}

// value decodes the value of the key/value pair at index i as a string; "" when it is not a string.
func (d *doc) value(i int) string {
	s := d.stmts[i]
	var m map[string]any
	if _, err := toml.Decode("v = "+d.text[s.valFrom:s.valTo], &m); err != nil {
		return ""
	}
	v, _ := m["v"].(string)
	return v
}

// key returns the index of the key/value pair key in t.
func (d *doc) key(t block, key string) (int, bool) {
	for _, i := range t.keys {
		if d.stmts[i].key == key {
			return i, true
		}
	}
	return 0, false
}

// setValue returns the text with the value of the key/value pair at index i replaced by literal.
func (d *doc) setValue(i int, literal string) string {
	s := d.stmts[i]
	return d.text[:s.valFrom] + literal + d.text[s.valTo:]
}

// removeTask returns the text without the lines of t and the blank lines after them. At the end of the
// file it takes the blank lines before them instead, so the file does not end in a blank line.
func (d *doc) removeTask(t block) string {
	last := t.header
	if len(t.keys) > 0 {
		last = t.keys[len(t.keys)-1]
	}
	from, to := lineStart(d.text, d.stmts[t.header].from), d.stmts[last].to
	for to < len(d.text) && isBlankLine(d.text, to) {
		to = lineEnd(d.text, to)
	}
	if to == len(d.text) {
		for from > 0 {
			prev := lineStart(d.text, from-1)
			if !isBlankLine(d.text, prev) {
				break
			}
			from = prev
		}
	}
	return d.text[:from] + d.text[to:]
}

// lineStart returns the offset of the start of the line that holds pos.
func lineStart(text string, pos int) int {
	return strings.LastIndexByte(text[:pos], '\n') + 1
}

// isBlankLine reports whether the line that starts at pos holds only spaces and tabs.
func isBlankLine(text string, pos int) bool {
	end := skipBlank(text, pos)
	return end == len(text) || text[end] == '\n' || text[end] == '\r'
}

// quote returns s as a TOML basic string.
func quote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 || r == 0x7f {
				fmt.Fprintf(&b, `\u%04X`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

func skipBlank(text string, pos int) int {
	for pos < len(text) && (text[pos] == ' ' || text[pos] == '\t') {
		pos++
	}
	return pos
}

// lineEnd returns the offset after the line ending of the line that holds pos.
func lineEnd(text string, pos int) int {
	if i := strings.IndexByte(text[pos:], '\n'); i >= 0 {
		return pos + i + 1
	}
	return len(text)
}

// scanKey returns the offset of the "=" after the key that starts at pos.
func scanKey(text string, pos int) (int, error) {
	for pos < len(text) {
		switch c := text[pos]; c {
		case '=':
			return pos, nil
		case '"', '\'':
			end, err := scanString(text, pos)
			if err != nil {
				return 0, err
			}
			pos = end
		case '\n', '#':
			return 0, fmt.Errorf("key without value")
		default:
			pos++
		}
	}
	return 0, fmt.Errorf("key without value")
}

// scanValue returns the offset after the value that starts at pos: a string, an array or inline table,
// possibly spanning lines, or a bare token such as a number.
func scanValue(text string, pos int) (int, error) {
	if pos >= len(text) {
		return 0, fmt.Errorf("value missing")
	}
	switch text[pos] {
	case '"', '\'':
		return scanString(text, pos)
	case '[', '{':
		close := byte(']')
		if text[pos] == '{' {
			close = '}'
		}
		pos++
		for {
			for pos < len(text) && strings.IndexByte(" \t\r\n,=", text[pos]) >= 0 {
				pos++
			}
			if pos >= len(text) {
				return 0, fmt.Errorf("unterminated %c", close)
			}
			switch text[pos] {
			case close:
				return pos + 1, nil
			case '#':
				pos = lineEnd(text, pos)
				continue
			}
			end, err := scanValue(text, pos)
			if err != nil {
				return 0, err
			}
			pos = end
		}
	}
	end := pos
	for end < len(text) && strings.IndexByte(" \t\r\n#,]}=", text[end]) < 0 {
		end++
	}
	if end == pos {
		return 0, fmt.Errorf("value missing")
	}
	return end, nil
}

// scanString returns the offset after the string that starts at pos, in any of TOML's four forms.
func scanString(text string, pos int) (int, error) {
	q := text[pos]
	if strings.HasPrefix(text[pos:], strings.Repeat(string(q), 3)) {
		delim := strings.Repeat(string(q), 3)
		for i := pos + 3; i < len(text); i++ {
			if q == '"' && text[i] == '\\' {
				i++
				continue
			}
			if strings.HasPrefix(text[i:], delim) {
				end := i + 3
				for end < len(text) && text[end] == q && end < i+5 { // up to two quotes may end the content
					end++
				}
				return end, nil
			}
		}
		return 0, fmt.Errorf("unterminated multi-line string")
	}
	for i := pos + 1; i < len(text); i++ {
		switch text[i] {
		case '\\':
			if q == '"' {
				i++
			}
		case q:
			return i + 1, nil
		case '\n':
			return 0, fmt.Errorf("unterminated string")
		}
	}
	return 0, fmt.Errorf("unterminated string")
}
