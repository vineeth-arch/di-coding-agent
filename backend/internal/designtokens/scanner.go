package designtokens

import "strings"

// decl is a custom-property declaration found in a theme-like block. start and
// end are byte offsets of the value in the source.
type decl struct {
	name, value, selector string
	line                  int
	start, end            int
}

// parse walks src once, tracking comments, strings, parentheses and nested
// blocks, and returns custom properties declared directly inside blocks whose
// selector looks like a theme root. lineComments enables // comments (SCSS).
type block struct {
	sel   string
	theme bool
}

func parse(src string, lineComments bool) []decl {
	var (
		out      []decl
		stack    []block
		stmt     = -1 // offset of first significant char of the current statement
		stmtLine int
		line     = 1
		parens   int
	)
	flush := func(end int) {
		if stmt >= 0 && len(stack) > 0 && stack[len(stack)-1].theme {
			if d, ok := parseDecl(src, stmt, end, stmtLine); ok {
				d.selector = stack[len(stack)-1].sel
				out = append(out, d)
			}
		}
		stmt = -1
	}
	n := len(src)
	for i := 0; i < n; i++ {
		c := src[i]
		if c == '\n' {
			line++
			continue
		}
		switch {
		case c == '/' && i+1 < n && src[i+1] == '*':
			j := strings.Index(src[i+2:], "*/")
			end := n
			if j >= 0 {
				end = i + 2 + j + 2
			}
			line += strings.Count(src[i:end], "\n")
			i = end - 1
			continue
		case lineComments && parens == 0 && c == '/' && i+1 < n && src[i+1] == '/':
			for i < n && src[i] != '\n' {
				i++
			}
			i-- // let the newline be counted
			continue
		case c == ' ' || c == '\t' || c == '\r':
			continue
		}
		if lineComments && c == '#' && i+1 < n && src[i+1] == '{' {
			// SCSS interpolation, not a block.
			if stmt < 0 {
				stmt, stmtLine = i, line
			}
			depth := 0
			for ; i < n; i++ {
				if src[i] == '\n' {
					line++
				}
				if src[i] == '{' {
					depth++
				} else if src[i] == '}' {
					if depth--; depth == 0 {
						break
					}
				}
			}
			continue
		}
		if stmt < 0 && c != ';' && c != '{' && c != '}' {
			stmt, stmtLine = i, line
		}
		switch c {
		case '"', '\'':
			i++
			for i < n && src[i] != c && src[i] != '\n' {
				if src[i] == '\\' {
					i++
				}
				i++
			}
			if i < n && src[i] == '\n' {
				i-- // unterminated string; newline counted by loop
			}
		case '(':
			parens++
		case ')':
			if parens > 0 {
				parens--
			}
		case ';':
			if parens == 0 {
				flush(i)
			}
		case '{':
			if parens == 0 {
				sel := ""
				if stmt >= 0 {
					sel = normalizeSelector(src[stmt:i])
				}
				stack = append(stack, block{sel, themeSelector(sel)})
				stmt = -1
			}
		case '}':
			if parens == 0 {
				flush(i)
				if len(stack) > 0 {
					stack = stack[:len(stack)-1]
				}
			}
		}
	}
	return out
}

func parseDecl(src string, from, to, line int) (decl, bool) {
	text := src[from:to]
	if !strings.HasPrefix(text, "--") {
		return decl{}, false
	}
	colon := strings.IndexByte(text, ':')
	if colon < 0 {
		return decl{}, false
	}
	name := strings.TrimSpace(text[:colon])
	if len(name) < 3 || strings.ContainsAny(name, " \t\n") {
		return decl{}, false
	}
	vs := from + colon + 1
	for vs < to && strings.ContainsRune(" \t\r\n", rune(src[vs])) {
		vs++
	}
	ve := to
	// Drop a trailing comment so it is not treated as part of the value.
	if k := strings.LastIndex(src[vs:ve], "/*"); k >= 0 && strings.HasSuffix(strings.TrimSpace(src[vs:ve]), "*/") {
		ve = vs + k
	} else if k := strings.LastIndex(src[vs:ve], "//"); k >= 0 && !strings.Contains(src[vs:vs+k], "(") && !strings.ContainsAny(src[vs:vs+k], `"'`) && k > 0 && strings.ContainsAny(src[vs+k-1:vs+k], " \t") {
		ve = vs + k
	}
	for ve > vs && strings.ContainsRune(" \t\r\n", rune(src[ve-1])) {
		ve--
	}
	if ve <= vs {
		return decl{}, false
	}
	return decl{name: name, value: src[vs:ve], line: line, start: vs, end: ve}, true
}

func normalizeSelector(s string) string {
	// strip comments, collapse whitespace
	for {
		i := strings.Index(s, "/*")
		if i < 0 {
			break
		}
		j := strings.Index(s[i+2:], "*/")
		if j < 0 {
			s = s[:i]
			break
		}
		s = s[:i] + " " + s[i+2+j+2:]
	}
	return strings.Join(strings.Fields(s), " ")
}

// themeSelector reports whether any comma-separated part of sel is a compound
// selector (no combinators) starting with :root, html, .dark or [data-theme.
func themeSelector(sel string) bool {
	for _, part := range strings.Split(sel, ",") {
		part = strings.TrimSpace(part)
		outside, depth := strings.Builder{}, 0
		for _, r := range part {
			switch {
			case r == '[':
				depth++
			case r == ']' && depth > 0:
				depth--
			case depth == 0:
				outside.WriteRune(r)
			}
		}
		if strings.ContainsAny(outside.String(), " >+~") {
			continue
		}
		for _, p := range []string{":root", "html", ".dark", "[data-theme"} {
			if strings.HasPrefix(part, p) {
				rest := part[len(p):]
				if rest == "" || p == "[data-theme" || strings.ContainsRune("[.:", rune(rest[0])) {
					return true
				}
			}
		}
	}
	return false
}
