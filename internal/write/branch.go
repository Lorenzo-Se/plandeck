package write

import "strings"

// maxSlug is the longest slug Branch makes from a title; it is cut at a word boundary.
const maxSlug = 40

// Branch returns the branch name that links a worktree to the task: its id, without the "#" of an issue,
// then "-" and a slug of its title, such as "42-offline-mode-for-the-tablet".
func Branch(id, title string) string {
	id = strings.TrimPrefix(id, "#")
	id = strings.Map(func(r rune) rune {
		if isASCIIAlnum(r) || r == '.' || r == '_' || r == '-' {
			return r
		}
		return '-'
	}, id)
	if s := slug(title); s != "" {
		return id + "-" + s
	}
	return id
}

// slug is title in lower case ASCII letters and digits, words joined by "-".
func slug(title string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(title) {
		if s, ok := umlauts[r]; ok {
			b.WriteString(s)
			dash = false
			continue
		}
		if isASCIIAlnum(r) {
			b.WriteRune(r)
			dash = false
			continue
		}
		if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	s := strings.TrimSuffix(b.String(), "-")
	if len(s) > maxSlug {
		s = s[:maxSlug]
		if i := strings.LastIndexByte(s, '-'); i > 0 {
			s = s[:i]
		}
		s = strings.TrimSuffix(s, "-")
	}
	return s
}

var umlauts = map[rune]string{'ä': "ae", 'ö': "oe", 'ü': "ue", 'ß': "ss"}

func isASCIIAlnum(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
}
