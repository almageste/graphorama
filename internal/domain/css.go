package domain

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Sanitizing of a portfolio's custom CSS (S-10).
//
// The text is split into tokens following CSS Syntax Level 3, grouped into blocks, then rewritten
// from the resulting tree: nothing of the original text is copied as is. Removed: @import and any
// at-rule outside a short list (@media, @supports, @container, @layer, @keyframes, @page), url()
// that does not point to a path of the site, image-set(), src(), expression(), the behavior and
// -moz-binding properties, comments, and any declaration or rule that contains a “\” escape outside
// a string or an invalid token. The resulting CSS is served as a text/css file: the site's CSP
// (style-src 'self', no script) always applies.

// MaxCustomCSS is the maximum size of the custom CSS, in characters other than white space (spaces,
// tabs, line breaks): sanitizing reformats the CSS, and an accepted minified CSS must be savable
// again as the admin displays it (J3 QA, B1).
const MaxCustomCSS = 20_000

// MaxStoredCSS bounds the stored CSS once reformatted (indentation included).
const MaxStoredCSS = 8 * MaxCustomCSS

// CSSLength counts the characters of a CSS text other than white space, for MaxCustomCSS.
func CSSLength(css string) int {
	n := 0
	for _, r := range css {
		if !unicode.IsSpace(r) {
			n++
		}
	}
	return n
}

// maxCSSDepth limits the nesting of blocks (@media rules in @supports…).
const maxCSSDepth = 8

type cssTokKind int

const (
	cssIdent cssTokKind = iota
	cssFunc
	cssAtKw
	cssHash
	cssString
	cssURL
	cssNumber
	cssDelim
	cssWS
	cssColon
	cssSemi
	cssComma
	cssOpen
	cssClose
	cssBad // escape outside a string, malformed string or url()
)

type cssTok struct {
	kind cssTokKind
	text string // name (ident, function, at-rule, #), content (string, url), raw text (number, delimiter)
	q    byte   // quote of a string
}

func isNameStart(r rune) bool {
	return r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r >= 0x80
}

func isNameChar(r rune) bool { return isNameStart(r) || r == '-' || (r >= '0' && r <= '9') }

func isDigit(r rune) bool { return r >= '0' && r <= '9' }

type cssLexer struct {
	s   []rune
	pos int
}

func (l *cssLexer) peek(n int) rune {
	if l.pos+n < len(l.s) {
		return l.s[l.pos+n]
	}
	return -1
}

// startsIdent tells whether an identifier starts at the current position + n.
func (l *cssLexer) startsIdent(n int) bool {
	c := l.peek(n)
	if c == '-' {
		next := l.peek(n + 1)
		return isNameStart(next) || next == '-' || next == '\\'
	}
	return isNameStart(c) || c == '\\'
}

func (l *cssLexer) startsNumber() bool {
	c := l.peek(0)
	if isDigit(c) {
		return true
	}
	if c == '.' {
		return isDigit(l.peek(1))
	}
	if c == '+' || c == '-' {
		return isDigit(l.peek(1)) || (l.peek(1) == '.' && isDigit(l.peek(2)))
	}
	return false
}

// name reads an identifier; bad is true if it contains an escape.
func (l *cssLexer) name() (string, bool) {
	start, bad := l.pos, false
	for l.pos < len(l.s) {
		c := l.s[l.pos]
		if c == '\\' {
			bad = true
			l.pos += 2
			continue
		}
		if !isNameChar(c) {
			break
		}
		l.pos++
	}
	if l.pos > len(l.s) {
		l.pos = len(l.s)
	}
	return string(l.s[start:l.pos]), bad
}

func (l *cssLexer) next() (cssTok, bool) {
	if l.pos >= len(l.s) {
		return cssTok{}, false
	}
	c := l.s[l.pos]
	switch {
	case c == '/' && l.peek(1) == '*':
		l.pos += 2
		for l.pos < len(l.s) && !(l.s[l.pos] == '*' && l.peek(1) == '/') {
			l.pos++
		}
		l.pos = min(l.pos+2, len(l.s))
		return cssTok{kind: cssWS}, true
	case c == ' ' || c == '\n' || c == '\t':
		for l.pos < len(l.s) && (l.s[l.pos] == ' ' || l.s[l.pos] == '\n' || l.s[l.pos] == '\t') {
			l.pos++
		}
		return cssTok{kind: cssWS}, true
	case c == '"' || c == '\'':
		return l.str(byte(c)), true
	case c == '#':
		if isNameChar(l.peek(1)) || l.peek(1) == '\\' {
			l.pos++
			n, bad := l.name()
			if bad {
				return cssTok{kind: cssBad}, true
			}
			return cssTok{kind: cssHash, text: n}, true
		}
	case c == '@':
		if l.startsIdent(1) {
			l.pos++
			n, bad := l.name()
			if bad {
				return cssTok{kind: cssBad}, true
			}
			return cssTok{kind: cssAtKw, text: n}, true
		}
	case c == '\\':
		l.pos += 2
		if l.pos > len(l.s) {
			l.pos = len(l.s)
		}
		return cssTok{kind: cssBad}, true
	case l.startsNumber():
		return l.number(), true
	case l.startsIdent(0):
		n, bad := l.name()
		if bad {
			return cssTok{kind: cssBad}, true
		}
		if l.peek(0) == '(' {
			l.pos++
			if strings.EqualFold(n, "url") {
				return l.url(), true
			}
			return cssTok{kind: cssFunc, text: n}, true
		}
		return cssTok{kind: cssIdent, text: n}, true
	case c == '<' && strings.HasPrefix(string(l.s[l.pos:min(l.pos+4, len(l.s))]), "<!--"):
		l.pos += 4
		return cssTok{kind: cssWS}, true
	case c == '-' && l.peek(1) == '-' && l.peek(2) == '>':
		l.pos += 3
		return cssTok{kind: cssWS}, true
	}
	l.pos++
	switch c {
	case ':':
		return cssTok{kind: cssColon}, true
	case ';':
		return cssTok{kind: cssSemi}, true
	case ',':
		return cssTok{kind: cssComma}, true
	case '{', '(', '[':
		return cssTok{kind: cssOpen, text: string(c)}, true
	case '}', ')', ']':
		return cssTok{kind: cssClose, text: string(c)}, true
	}
	return cssTok{kind: cssDelim, text: string(c)}, true
}

func (l *cssLexer) str(q byte) cssTok {
	l.pos++
	var b strings.Builder
	for l.pos < len(l.s) {
		c := l.s[l.pos]
		switch {
		case c == rune(q):
			l.pos++
			return cssTok{kind: cssString, text: b.String(), q: q}
		case c == '\n':
			return cssTok{kind: cssBad} // string not closed on its line
		case c == '\\':
			if l.pos+1 < len(l.s) {
				b.WriteRune(c)
				b.WriteRune(l.s[l.pos+1])
				l.pos += 2
				continue
			}
			l.pos++
		default:
			b.WriteRune(c)
			l.pos++
		}
	}
	return cssTok{kind: cssString, text: b.String(), q: q}
}

// url reads the rest of “url(”: a quoted string or an unquoted address.
func (l *cssLexer) url() cssTok {
	for l.peek(0) == ' ' || l.peek(0) == '\n' || l.peek(0) == '\t' {
		l.pos++
	}
	if c := l.peek(0); c == '"' || c == '\'' {
		s := l.str(byte(c))
		for l.peek(0) == ' ' || l.peek(0) == '\n' || l.peek(0) == '\t' {
			l.pos++
		}
		if s.kind != cssString || l.peek(0) != ')' {
			l.skipBadURL()
			return cssTok{kind: cssBad}
		}
		l.pos++
		if strings.Contains(s.text, "\\") {
			return cssTok{kind: cssBad}
		}
		return cssTok{kind: cssURL, text: s.text}
	}
	start := l.pos
	for l.pos < len(l.s) {
		c := l.s[l.pos]
		switch {
		case c == ')':
			v := strings.TrimRight(string(l.s[start:l.pos]), " \n\t")
			l.pos++
			return cssTok{kind: cssURL, text: v}
		case c == '"' || c == '\'' || c == '(' || c == '\\' || c < 0x20 || c == 0x7f:
			l.skipBadURL()
			return cssTok{kind: cssBad}
		}
		l.pos++
	}
	return cssTok{kind: cssBad}
}

func (l *cssLexer) skipBadURL() {
	for l.pos < len(l.s) && l.s[l.pos] != ')' {
		l.pos++
	}
	if l.pos < len(l.s) {
		l.pos++
	}
}

func (l *cssLexer) number() cssTok {
	start := l.pos
	if c := l.peek(0); c == '+' || c == '-' {
		l.pos++
	}
	for isDigit(l.peek(0)) {
		l.pos++
	}
	if l.peek(0) == '.' && isDigit(l.peek(1)) {
		l.pos++
		for isDigit(l.peek(0)) {
			l.pos++
		}
	}
	if c := l.peek(0); (c == 'e' || c == 'E') && (isDigit(l.peek(1)) || ((l.peek(1) == '+' || l.peek(1) == '-') && isDigit(l.peek(2)))) {
		l.pos += 2
		for isDigit(l.peek(0)) {
			l.pos++
		}
	}
	switch {
	case l.peek(0) == '%':
		l.pos++
	case l.startsIdent(0):
		if _, bad := l.name(); bad {
			return cssTok{kind: cssBad}
		}
	}
	return cssTok{kind: cssNumber, text: string(l.s[start:l.pos])}
}

// cssNode is a component value: a token, a function or a (), [], {} block.
type cssNode struct {
	tok      cssTok
	open     string // "(", "[", "{" for a block; "(" for a function
	children []cssNode
}

func (n cssNode) isBlock(open string) bool { return n.tok.kind == cssOpen && n.open == open }

var cssClosers = map[string]string{"(": ")", "[": "]", "{": "}"}

// cssTree groups tokens into blocks. A stray closing token becomes an invalid token; a block still
// open at the end of the text is closed.
func cssTree(src string) []cssNode {
	l := &cssLexer{s: []rune(src)}
	type frame struct {
		node  cssNode
		close string
	}
	stack := []frame{{}}
	for {
		t, ok := l.next()
		if !ok {
			break
		}
		top := &stack[len(stack)-1]
		switch t.kind {
		case cssOpen, cssFunc:
			n := cssNode{tok: t, open: t.text}
			if t.kind == cssFunc {
				n.open = "("
			}
			stack = append(stack, frame{node: n, close: cssClosers[n.open]})
		case cssClose:
			if len(stack) > 1 && t.text == top.close {
				done := top.node
				stack = stack[:len(stack)-1]
				parent := &stack[len(stack)-1]
				parent.node.children = append(parent.node.children, done)
			} else {
				// Stray closing token: what surrounds it is invalid (and must not join up:
				// “url)(…)” would give “url(…)” once the closing token is removed).
				top.node.children = append(top.node.children, cssNode{tok: cssTok{kind: cssBad}})
			}
		default:
			top.node.children = append(top.node.children, cssNode{tok: t})
		}
	}
	for len(stack) > 1 {
		done := stack[len(stack)-1].node
		stack = stack[:len(stack)-1]
		stack[len(stack)-1].node.children = append(stack[len(stack)-1].node.children, done)
	}
	return stack[0].node.children
}

type cssWriter struct {
	b       strings.Builder
	removed []CSSRemoval
}

// CSSRemoval says what SanitizeCSS removed. Format and its arguments stay apart so that the
// administration can translate the message (F-55); String writes it in English.
type CSSRemoval struct {
	Format string
	Args   []any
}

func (r CSSRemoval) String() string { return fmt.Sprintf(r.Format, r.Args...) }

func (w *cssWriter) drop(format string, args ...any) {
	w.add(CSSRemoval{Format: format, Args: args})
}

func (w *cssWriter) add(r CSSRemoval) {
	for _, m := range w.removed {
		if m.String() == r.String() {
			return
		}
	}
	w.removed = append(w.removed, r)
}

// SanitizeCSS sanitizes the custom CSS (S-10) and returns the rewritten CSS with the list of what
// was removed. Errors: ErrInvalidText (invisible characters), ErrTextTooLong (more than
// MaxCustomCSS characters other than white space).
func SanitizeCSS(src string) (string, []CSSRemoval, error) {
	src = strings.ReplaceAll(strings.ReplaceAll(src, "\r\n", "\n"), "\r", "\n")
	src = strings.ReplaceAll(src, "\f", "\n")
	if err := CheckText(src, true); err != nil {
		return "", nil, fmt.Errorf("CSS: %w", err)
	}
	tooLong := fmt.Errorf("CSS: at most %d characters: %w", MaxCustomCSS, ErrTextTooLong)
	if utf8.RuneCountInString(src) > MaxStoredCSS {
		return "", nil, tooLong
	}
	w := &cssWriter{}
	w.rules(cssTree(src), 0, "")
	out := strings.TrimSpace(w.b.String())
	// The bound applies to the input without white space. CSS that is already sanitized (what the
	// admin displays) can be saved again as is, even if reformatting made it a little longer.
	if utf8.RuneCountInString(out) > MaxStoredCSS || (CSSLength(src) > MaxCustomCSS && out != strings.TrimSpace(src)) {
		return "", nil, tooLong
	}
	return out, w.removed, nil
}

// rules writes a list of rules (sheet, @media block…).
func (w *cssWriter) rules(nodes []cssNode, depth int, indent string) {
	var prelude []cssNode
	for i := 0; i < len(nodes); i++ {
		n := nodes[i]
		switch {
		case n.tok.kind == cssAtKw && len(prelude) == 0:
			// At-rule: prelude up to “;” or the block.
			j := i + 1
			for j < len(nodes) && nodes[j].tok.kind != cssSemi && !nodes[j].isBlock("{") {
				j++
			}
			var block *cssNode
			if j < len(nodes) && nodes[j].isBlock("{") {
				block = &nodes[j]
			}
			w.atRule(n.tok.text, nodes[i+1:j], block, depth, indent)
			i = j
		case n.isBlock("{"):
			w.styleRule(prelude, n.children, depth, indent)
			prelude = nil
		case n.tok.kind == cssSemi && len(prelude) == 0:
		default:
			if n.tok.kind == cssWS && len(prelude) == 0 {
				continue
			}
			prelude = append(prelude, n)
		}
	}
	if len(trimWS(prelude)) > 0 {
		w.drop("text outside any rule removed")
	}
}

var cssAtRulesWithRules = map[string]bool{"media": true, "supports": true, "container": true, "layer": true}

func (w *cssWriter) atRule(name string, prelude []cssNode, block *cssNode, depth int, indent string) {
	lname := strings.ToLower(name)
	if lname == "import" {
		w.drop("@import removed: custom CSS does not load anything else")
		return
	}
	p, ok := w.value(trimWS(prelude), false, true)
	if strings.Contains(p, "</") || strings.Contains(p, "<!") {
		ok = false
	}
	switch {
	case !ok:
		w.drop("invalid @%s rule removed", lname)
	case depth >= maxCSSDepth:
		w.drop("rules nested too deep removed")
	case lname == "layer" && block == nil:
		fmt.Fprintf(&w.b, "%s@layer %s;\n", indent, p)
	case cssAtRulesWithRules[lname] && block != nil:
		fmt.Fprintf(&w.b, "%s@%s %s {\n", indent, lname, p)
		w.rules(block.children, depth+1, indent+"  ")
		fmt.Fprintf(&w.b, "%s}\n", indent)
	case (lname == "keyframes" || lname == "-webkit-keyframes") && block != nil:
		fmt.Fprintf(&w.b, "%s@%s %s {\n", indent, lname, p)
		w.rules(block.children, depth+1, indent+"  ")
		fmt.Fprintf(&w.b, "%s}\n", indent)
	case lname == "page" && block != nil:
		w.styleRuleNamed("@page"+strings.TrimRight(" "+p, " "), block.children, depth, indent)
	case lname == "font-face":
		w.drop("@font-face removed: only the fonts of the theme are available")
	default:
		w.drop("@%s rule removed", lname)
	}
}

func (w *cssWriter) styleRule(prelude []cssNode, body []cssNode, depth int, indent string) {
	sel, ok := w.value(trimWS(prelude), false)
	if !ok || sel == "" {
		w.drop("rule with an invalid selector removed")
		return
	}
	if depth >= maxCSSDepth {
		w.drop("rules nested too deep removed")
		return
	}
	w.styleRuleNamed(sel, body, depth, indent)
}

// styleRuleNamed writes the declarations of a rule and its nested rules (CSS Nesting).
func (w *cssWriter) styleRuleNamed(sel string, body []cssNode, depth int, indent string) {
	var out strings.Builder
	var item []cssNode
	flush := func() {
		if d, ok := w.declaration(trimWS(item)); ok {
			fmt.Fprintf(&out, "%s  %s;\n", indent, d)
		}
		item = nil
	}
	for _, n := range body {
		switch {
		case n.tok.kind == cssSemi:
			flush()
		case n.isBlock("{"):
			// Nested rule: the prelude gathered so far is its selector.
			sub := &cssWriter{}
			item = trimWS(item)
			if len(item) > 0 && item[0].tok.kind == cssAtKw {
				pre := item[1:]
				sub.atRule(item[0].tok.text, pre, &n, depth+1, indent+"  ")
			} else {
				sub.styleRule(item, n.children, depth+1, indent+"  ")
			}
			out.WriteString(sub.b.String())
			for _, m := range sub.removed {
				w.add(m)
			}
			item = nil
		default:
			item = append(item, n)
		}
	}
	flush()
	if out.Len() == 0 {
		return
	}
	fmt.Fprintf(&w.b, "%s%s {\n%s%s}\n", indent, sel, out.String(), indent)
}

var cssForbiddenProps = map[string]bool{"behavior": true, "-moz-binding": true, "-ms-behavior": true}

// declaration rewrites “property: value”; ok is false if it is removed.
func (w *cssWriter) declaration(nodes []cssNode) (string, bool) {
	if len(nodes) == 0 {
		return "", false
	}
	if nodes[0].tok.kind != cssIdent {
		w.drop("invalid declaration removed")
		return "", false
	}
	prop := nodes[0].tok.text
	rest := trimWS(nodes[1:])
	if len(rest) == 0 || rest[0].tok.kind != cssColon {
		w.drop("invalid declaration removed")
		return "", false
	}
	lprop := strings.ToLower(prop)
	if !strings.HasPrefix(prop, "--") {
		prop = lprop
	}
	if cssForbiddenProps[lprop] {
		w.drop("property %s removed", lprop)
		return "", false
	}
	v, ok := w.value(trimWS(rest[1:]), true)
	if !ok || v == "" {
		w.drop("declaration “%s” removed", prop)
		return "", false
	}
	return prop + ": " + v, true
}

// value rewrites a series of component values; ok is false if it contains an invalid token, a
// forbidden function or a url() outside the site. urlOK allows url().
func (w *cssWriter) value(nodes []cssNode, urlOK bool, ltOK ...bool) (string, bool) {
	var b strings.Builder
	ok := true
	var walk func([]cssNode)
	walk = func(ns []cssNode) {
		for _, n := range ns {
			if !ok {
				return
			}
			t := n.tok
			switch t.kind {
			case cssBad:
				ok = false
			case cssWS:
				b.WriteByte(' ')
			case cssIdent:
				b.WriteString(t.text)
			case cssAtKw, cssOpen:
				if t.kind == cssAtKw {
					ok = false
					return
				}
				if n.open == "{" {
					ok = false // { } block in a value or a selector
					return
				}
				b.WriteString(n.open)
				walk(n.children)
				b.WriteString(cssClosers[n.open])
			case cssFunc:
				switch strings.ToLower(t.text) {
				case "expression", "image-set", "-webkit-image-set", "src", "image", "element", "-moz-element":
					w.drop("function %s() removed", strings.ToLower(t.text))
					ok = false
					return
				}
				b.WriteString(t.text + "(")
				walk(n.children)
				b.WriteString(")")
			case cssHash:
				b.WriteString("#" + t.text)
			case cssString:
				b.WriteString(quoteCSS(t.text, t.q))
			case cssURL:
				if !urlOK || !isLocalCSSURL(t.text) {
					w.drop("external url() removed")
					ok = false
					return
				}
				b.WriteString("url(" + quoteCSS(t.text, '"') + ")")
			case cssDelim:
				// “<” is only used by level 4 @media queries (“400px <= width”).
				if t.text == "<" && len(ltOK) == 0 {
					ok = false
					return
				}
				b.WriteString(t.text)
			case cssNumber:
				b.WriteString(t.text)
			case cssColon:
				b.WriteByte(':')
			case cssComma:
				b.WriteByte(',')
			case cssSemi:
				ok = false
			}
		}
	}
	walk(nodes)
	return strings.Join(strings.Fields(b.String()), " "), ok
}

// isLocalCSSURL accepts an absolute path of the site (“/theme/…”, “/media/…”), with no host, no
// scheme, no “..” and no escape character.
func isLocalCSSURL(u string) bool {
	if !strings.HasPrefix(u, "/") || strings.HasPrefix(u, "//") || strings.Contains(u, "..") || strings.ContainsAny(u, "\\\"'<> ") {
		return false
	}
	for _, r := range u {
		if r < 0x21 || r == 0x7f {
			return false
		}
	}
	return true
}

// quoteCSS puts a string back in quotes; “<” is escaped so that no “</style” sequence can appear,
// even if the CSS were embedded in the page one day.
func quoteCSS(s string, q byte) string {
	if q == 0 {
		q = '"'
	}
	s = strings.ReplaceAll(s, "<", `\3c `)
	return string(q) + s + string(q)
}

func trimWS(ns []cssNode) []cssNode {
	for len(ns) > 0 && ns[0].tok.kind == cssWS {
		ns = ns[1:]
	}
	for len(ns) > 0 && ns[len(ns)-1].tok.kind == cssWS {
		ns = ns[:len(ns)-1]
	}
	return ns
}
