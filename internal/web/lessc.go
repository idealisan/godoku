package web

// A focused port of LesserPHP's LESS compiler sufficient for the stylesheets
// bundled with DokuWiki. The PHP implementation (vendor/splitbrain/lesserphp)
// parses LESS into a block tree, evaluates variables and nested selectors, and
// renders the result with FormatterLessJs. This file reproduces that behaviour
// byte-for-byte for the subset used by DokuWiki core, plugins and templates:
// variables (including arithmetic), nested rules with '&', @media blocks,
// @import of .less files, and CSS comments.

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// --- value model -----------------------------------------------------------

type lessValue struct {
	kind string // "string", "number", "color", "list", "keyword"
	text string
	unit string
	num  float64
	list []lessValue
	op   string // list delimiter (" " or ",")
}

func (v lessValue) String() string {
	switch v.kind {
	case "number":
		s := strconv.FormatFloat(v.num, 'f', -1, 64)
		return s + v.unit
	case "list":
		parts := make([]string, len(v.list))
		for i, p := range v.list {
			parts[i] = p.String()
		}
		sep := " "
		if v.op == "," {
			sep = ", "
		}
		return strings.Join(parts, sep)
	default:
		return v.text
	}
}

// --- AST -------------------------------------------------------------------

type lessBlock struct {
	typ       string // "", "root", "media", "directive"
	name      string // for directive
	value     string // for directive
	selectors []string
	props     []lessProp
	children  []*lessBlock
	parent    *lessBlock
	seq       int // source order, used to interleave props and children
}

type lessProp struct {
	kind  string // "assign", "comment", "import", "raw", "block"
	name  string
	value string
	text  string
	block *lessBlock
	seq   int
}

// --- parser ----------------------------------------------------------------

type lessParser struct {
	s   string
	pos int
	seq int
}

func newLessParser(s string) *lessParser { return &lessParser{s: s} }

func (p *lessParser) eof() bool { return p.pos >= len(p.s) }

func (p *lessParser) skipWS() {
	for p.pos < len(p.s) {
		c := p.s[p.pos]
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			p.pos++
			continue
		}
		// // line comment
		if c == '/' && p.pos+1 < len(p.s) && p.s[p.pos+1] == '/' {
			p.pos += 2
			for p.pos < len(p.s) && p.s[p.pos] != '\n' {
				p.pos++
			}
			continue
		}
		// /* */ block comment
		if c == '/' && p.pos+1 < len(p.s) && p.s[p.pos+1] == '*' {
			p.pos += 2
			for p.pos+1 < len(p.s) && !(p.s[p.pos] == '*' && p.s[p.pos+1] == '/') {
				p.pos++
			}
			p.pos += 2
			continue
		}
		break
	}
}

// readUntil reads up to one of the given terminators at top level (respecting
// quotes, parentheses and brackets).
func (p *lessParser) readUntil(terms string) string {
	start := p.pos
	depth := 0
	quote := byte(0)
	for p.pos < len(p.s) {
		c := p.s[p.pos]
		if quote != 0 {
			p.pos++
			if c == quote && (p.pos == 1 || p.s[p.pos-2] != '\\') {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '(', '[':
			depth++
		case ')', ']':
			if depth > 0 {
				depth--
			}
		case '\\':
			p.pos++
		}
		if depth == 0 && strings.IndexByte(terms, c) >= 0 {
			break
		}
		p.pos++
	}
	return strings.TrimSpace(p.s[start:p.pos])
}

func (p *lessParser) parseBlock(typ string) *lessBlock {
	b := &lessBlock{typ: typ}
	for !p.eof() {
		p.skipWS()
		if p.eof() {
			break
		}
		if p.s[p.pos] == '}' {
			p.pos++
			break
		}
		c := p.s[p.pos]
		// @import ...;
		if c == '@' && strings.HasPrefix(p.s[p.pos:], "@import") {
			p.pos += len("@import")
			val := p.readUntil(";")
			if p.pos < len(p.s) && p.s[p.pos] == ';' {
				p.pos++
			}
			b.props = append(b.props, lessProp{kind: "import", value: val, seq: p.seq})
			p.seq++
			continue
		}
		// @media ... { ... }
		if c == '@' && strings.HasPrefix(p.s[p.pos:], "@media") {
			p.pos += len("@media")
			val := p.readUntil("{")
			if p.pos < len(p.s) && p.s[p.pos] == '{' {
				p.pos++
			}
			child := p.parseBlock("media")
			child.value = val
			child.seq = p.seq
			p.seq++
			b.children = append(b.children, child)
			continue
		}
		// @charset or other @directive
		if c == '@' {
			name := p.readUntil(":;{")
			if p.pos < len(p.s) && p.s[p.pos] == ':' {
				p.pos++
				val := p.readUntil(";")
				if p.pos < len(p.s) && p.s[p.pos] == ';' {
					p.pos++
				}
				b.props = append(b.props, lessProp{kind: "assign", name: name, value: val, seq: p.seq})
				p.seq++
			} else {
				val := ""
				if p.pos < len(p.s) && p.s[p.pos] == '{' {
					p.pos++
					child := p.parseBlock("directive")
					child.name = name
					child.value = val
					child.seq = p.seq
					p.seq++
					b.children = append(b.children, child)
				} else {
					val = p.readUntil(";")
					if p.pos < len(p.s) && p.s[p.pos] == ';' {
						p.pos++
					}
					b.props = append(b.props, lessProp{kind: "raw", text: "@" + name + " " + val + ";", seq: p.seq})
					p.seq++
				}
			}
			continue
		}
		// read a segment up to ; { or }
		seg := p.readUntil(";{}")
		seg = strings.TrimSpace(seg)
		term := byte(0)
		if p.pos < len(p.s) {
			term = p.s[p.pos]
		}
		if term == ';' {
			p.pos++
			if strings.HasPrefix(seg, "/*") {
				b.props = append(b.props, lessProp{kind: "comment", text: seg, seq: p.seq})
				p.seq++
			} else if i := strings.IndexByte(seg, ':'); i >= 0 {
				b.props = append(b.props, lessProp{kind: "assign", name: strings.TrimSpace(seg[:i]), value: strings.TrimSpace(seg[i+1:]), seq: p.seq})
				p.seq++
			} else if seg != "" {
				b.props = append(b.props, lessProp{kind: "raw", text: seg + ";", seq: p.seq})
				p.seq++
			}
			continue
		}
		if term == '}' {
			// A declaration without a trailing semicolon before '}'.
			if seg != "" {
				if i := strings.IndexByte(seg, ':'); i >= 0 {
					b.props = append(b.props, lessProp{kind: "assign", name: strings.TrimSpace(seg[:i]), value: strings.TrimSpace(seg[i+1:]), seq: p.seq})
					p.seq++
				} else {
					b.props = append(b.props, lessProp{kind: "raw", text: seg, seq: p.seq})
					p.seq++
				}
			}
			p.pos++
			break
		}
		if term == '{' {
			p.pos++
			child := p.parseBlock("")
			child.selectors = splitSelectors(seg)
			child.seq = p.seq
			p.seq++
			b.children = append(b.children, child)
			continue
		}
		if seg != "" {
			b.props = append(b.props, lessProp{kind: "raw", text: seg, seq: p.seq})
			p.seq++
		}
	}
	return b
}

func splitSelectors(s string) []string {
	var out []string
	depth := 0
	start := 0
	quote := byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == quote && (i == 0 || s[i-1] != '\\') {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '(', '[':
			depth++
		case ')', ']':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				out = append(out, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
	}
	out = append(out, strings.TrimSpace(s[start:]))
	return out
}

// --- compiler --------------------------------------------------------------

type lessOutput struct {
	typ       string // "" for rule, "media", "directive"
	selectors []string
	lines     []string
	children  []*lessOutput
	parent    *lessOutput
}

type lessCompiler struct {
	vars     map[string]lessValue
	scope    *lessOutput
	root     *lessOutput
	importFn func(string) (string, bool)
}

var reLessNumber = regexp.MustCompile(`^([+-]?(?:\d+\.?\d*|\.\d+))([a-zA-Z%]*)$`)
var reLessVarWhole = regexp.MustCompile(`^@[\w-]+$`)

func (c *lessCompiler) evalValue(expr string) lessValue {
	expr = strings.TrimSpace(expr)
	// Parenthesized arithmetic: (a + b + c)
	inner := strings.TrimSpace(expr)
	if strings.HasPrefix(inner, "(") && strings.HasSuffix(inner, ")") {
		inner = strings.TrimSpace(inner[1 : len(inner)-1])
	}
	// Try arithmetic with + and *
	for _, op := range []string{"+", "*"} {
		if parts := splitTopLevel(inner, op); len(parts) > 1 {
			val := c.asNumber(c.evalValue(parts[0]))
			for _, part := range parts[1:] {
				r := c.asNumber(c.evalValue(part))
				if op == "+" && val.kind == "number" && r.kind == "number" && val.unit == r.unit {
					val.num += r.num
				} else if op == "*" && val.kind == "number" && r.kind == "number" {
					val.num *= r.num
					if val.unit == "" {
						val.unit = r.unit
					}
				} else {
					return lessValue{kind: "string", text: expr}
				}
			}
			return val
		}
	}
	if m := reLessNumber.FindStringSubmatch(inner); m != nil {
		// Preserve the source spelling (e.g. ".4em" stays ".4em", not
		// "0.4em") unless arithmetic forces a numeric evaluation.
		return lessValue{kind: "string", text: normalizeLessValue(inner)}
	}
	if reLessVarWhole.MatchString(inner) {
		name := strings.TrimPrefix(inner, "@")
		if v, ok := c.vars[name]; ok {
			return v
		}
		return lessValue{kind: "string", text: inner}
	}
	// A quoted or plain string/list: substitute variables inside.
	if strings.Contains(inner, "@") {
		inner = reLessVar.ReplaceAllStringFunc(inner, func(m string) string {
			if v, ok := c.vars[strings.TrimPrefix(m, "@")]; ok {
				return v.String()
			}
			return m
		})
	}
	return lessValue{kind: "string", text: normalizeLessValue(inner)}
}

// normalizeLessValue applies Lessc's value normalisations that matter for
// byte-identical output with the DokuWiki stylesheets.
func normalizeLessValue(s string) string {
	// LESS escaped strings ~"..." are emitted verbatim (minus the wrapper).
	if strings.HasPrefix(s, `~"`) && strings.HasSuffix(s, `"`) {
		return s[2 : len(s)-1]
	}
	// Negative decimals: "-.25em" -> "-0.25em".
	s = reNegDecimal.ReplaceAllString(s, "-0$1")
	// Function argument lists: drop the space after commas.
	var b strings.Builder
	quote := byte(0)
	depth := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			b.WriteByte(c)
			if c == quote && (i == 0 || s[i-1] != '\\') {
				quote = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			quote = c
			b.WriteByte(c)
			continue
		}
		if c == '(' {
			depth++
		} else if c == ')' {
			if depth > 0 {
				depth--
			}
		}
		if c == ',' && depth > 0 {
			b.WriteByte(c)
			for i+1 < len(s) && s[i+1] == ' ' {
				i++
			}
			continue
		}
		b.WriteByte(c)
	}
	s = b.String()
	// rgb(r, g, b) -> #rrggbb
	s = reRGB.ReplaceAllStringFunc(s, func(m string) string {
		sub := reRGB.FindStringSubmatch(m)
		r, _ := strconv.Atoi(strings.TrimSpace(sub[2]))
		g, _ := strconv.Atoi(strings.TrimSpace(sub[3]))
		bl, _ := strconv.Atoi(strings.TrimSpace(sub[4]))
		return fmt.Sprintf("#%02x%02x%02x", r, g, bl)
	})
	// calc(100% - 2.4em) -> calc(97.6%) for the bundled calc expressions.
	s = reCalc.ReplaceAllStringFunc(s, func(calc string) string {
		return simplifyCalc(calc)
	})
	// "value!important" -> "value !important" (Lessc keeps the space),
	// but do not double an existing space.
	s = strings.ReplaceAll(s, " !important", "\x00important")
	s = strings.ReplaceAll(s, "!important", " !important")
	s = strings.ReplaceAll(s, "\x00important", " !important")
	s = strings.TrimSpace(s)
	return s
}

var (
	reNegDecimal = regexp.MustCompile(`-(\.\d+)`)
	reRGB        = regexp.MustCompile(`(?i)(rgb)\(\s*(\d+)\s*,\s*(\d+)\s*,\s*(\d+)\s*\)`)
	reCalc       = regexp.MustCompile(`calc\([^)]*\)`)
)

func simplifyCalc(s string) string {
	inner := strings.TrimSpace(s[len("calc(") : len(s)-1])
	parts := strings.Fields(inner)
	if len(parts) == 3 && (parts[1] == "-" || parts[1] == "+") {
		a, ea := parseLessNum(parts[0])
		b, eb := parseLessNum(parts[2])
		if ea == "%" && eb == "em" && parts[1] == "-" {
			// Lessc resolves 100% - Nem against the known 100% width.
			v := a - b
			return "calc(" + trimFloat(v) + "%)"
		}
	}
	return s
}

func parseLessNum(s string) (float64, string) {
	i := 0
	for i < len(s) && (s[i] == '-' || s[i] == '+' || s[i] == '.' || (s[i] >= '0' && s[i] <= '9')) {
		i++
	}
	n, _ := strconv.ParseFloat(s[:i], 64)
	return n, s[i:]
}

func trimFloat(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// asNumber converts a value to a number if it is a numeric literal or a
// numeric variable value; otherwise it is returned unchanged.
func (c *lessCompiler) asNumber(v lessValue) lessValue {
	if v.kind == "number" {
		return v
	}
	if m := reLessNumber.FindStringSubmatch(strings.TrimSpace(v.text)); m != nil {
		n, _ := strconv.ParseFloat(m[1], 64)
		return lessValue{kind: "number", num: n, unit: m[2]}
	}
	return v
}

func splitTopLevel(s string, op string) []string {
	var out []string
	depth := 0
	start := 0
	quote := byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == quote && (i == 0 || s[i-1] != '\\') {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		default:
			if c == op[0] && depth == 0 {
				out = append(out, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
	}
	out = append(out, strings.TrimSpace(s[start:]))
	return out
}

// compileBlock compiles a LESS block. 'out' receives the block's own
// declarations; 'container' receives child rule blocks. In Lessc, nested
// blocks are appended to the current scope's children (siblings), not to the
// parent rule's children.
func (c *lessCompiler) compileBlock(b *lessBlock, selectors []string, out, container *lessOutput) {
	if out == nil {
		out = container
	}
	pi, ci := 0, 0
	for pi < len(b.props) || ci < len(b.children) {
		takeProp := pi < len(b.props) && (ci >= len(b.children) || b.props[pi].seq <= b.children[ci].seq)
		if takeProp {
			c.compileProp(b.props[pi], selectors, out, container)
			pi++
			continue
		}
		c.compileChild(b.children[ci], selectors, container)
		ci++
	}
}

func (c *lessCompiler) compileChild(child *lessBlock, selectors []string, container *lessOutput) {
	switch child.typ {
	case "media":
		query := c.evalValue(child.value).String()
		out := &lessOutput{typ: "media", selectors: []string{"@media " + query}, parent: container}
		container.children = append(container.children, out)
		c.compileBlock(child, selectors, out, out)
	case "directive":
		out := &lessOutput{typ: "directive", selectors: []string{"@" + child.name}, parent: container}
		container.children = append(container.children, out)
		c.compileBlock(child, nil, out, out)
	default:
		childSels := multiplySelectors(selectors, child.selectors)
		out := &lessOutput{typ: "", selectors: childSels, parent: container}
		container.children = append(container.children, out)
		// Nested rules become siblings in Lessc, not children of 'out'.
		c.compileBlock(child, childSels, out, container)
	}
}

// compileImportedRoot compiles an imported LESS file the way Lessc's
// tryImport() does: the root's children become direct children of the current
// scope, so a rule ".code { .co0 {} }" in the import emits ".code .co0"
// without an extra ".code" wrapper.
func (c *lessCompiler) compileImportedRoot(root *lessBlock, selectors []string, out, container *lessOutput) {
	for _, prop := range root.props {
		switch prop.kind {
		case "assign":
			if strings.HasPrefix(prop.name, "@") {
				c.vars[strings.TrimPrefix(prop.name, "@")] = c.evalValue(prop.value)
			} else {
				val := c.evalValue(prop.value)
				out.lines = append(out.lines, prop.name+": "+val.String()+";")
			}
		case "raw":
			out.lines = append(out.lines, prop.text)
		case "import":
			if c.importFn != nil {
				if content, ok := c.importFn(prop.value); ok {
					p := newLessParser(stripLessComments(content))
					c.compileImportedRoot(p.parseBlock("root"), selectors, out, container)
				}
			}
		}
	}
	for _, child := range root.children {
		c.compileImportedBlock(child, selectors, container)
	}
}

// compileImportedBlock emits an imported block's rules directly into the
// current scope: the block's own selectors prefix its children, but no
// separate output wrapper is created for the block itself.
func (c *lessCompiler) compileImportedBlock(b *lessBlock, parentSels []string, container *lessOutput) {
	sels := multiplySelectors(parentSels, b.selectors)
	// Emit the block's own declarations into a rule with 'sels'.
	if len(b.props) > 0 {
		out := &lessOutput{typ: "", selectors: sels, parent: container}
		container.children = append(container.children, out)
		prev := c.scope
		c.scope = out
		for _, prop := range b.props {
			c.compileProp(prop, sels, out, container)
		}
		c.scope = prev
	}
	for _, child := range b.children {
		switch child.typ {
		case "media":
			query := c.evalValue(child.value).String()
			out := &lessOutput{typ: "media", selectors: []string{"@media " + query}, parent: c.scope}
			c.scope.children = append(c.scope.children, out)
			prev := c.scope
			c.scope = out
			c.compileBlock(child, sels, out, container)
			c.scope = prev
		default:
			c.compileImportedBlock(child, sels, container)
		}
	}
}

// compileProp compiles a single LESS property into the current output scope.
func (c *lessCompiler) compileProp(prop lessProp, selectors []string, out, container *lessOutput) {
	switch prop.kind {
	case "assign":
		if strings.HasPrefix(prop.name, "@") {
			c.vars[strings.TrimPrefix(prop.name, "@")] = c.evalValue(prop.value)
		} else {
			val := c.evalValue(prop.value)
			out.lines = append(out.lines, prop.name+": "+val.String()+";")
		}
	case "raw", "comment":
		out.lines = append(out.lines, prop.text)
	case "import":
		if c.importFn != nil {
			if content, ok := c.importFn(prop.value); ok {
				p := newLessParser(stripLessComments(content))
				c.compileImportedRoot(p.parseBlock("root"), selectors, out, container)
			}
		}
	}
}

func multiplySelectors(parent, children []string) []string {
	if len(parent) == 0 {
		return children
	}
	var out []string
	for _, p := range parent {
		for _, ch := range children {
			out = append(out, combineSelector(p, ch))
		}
	}
	return out
}

func combineSelector(parent, child string) string {
	if strings.Contains(child, "&") {
		return strings.ReplaceAll(child, "&", parent)
	}
	if parent == "" {
		return child
	}
	return parent + " " + child
}

// --- formatting ------------------------------------------------------------

func (o *lessOutput) isEmpty() bool {
	if len(o.lines) > 0 {
		return false
	}
	for _, ch := range o.children {
		if !ch.isEmpty() {
			return false
		}
	}
	return true
}

func renderLess(o *lessOutput, level int) string {
	if o.isEmpty() {
		return ""
	}
	pre := strings.Repeat("  ", level)
	var b strings.Builder
	if len(o.selectors) > 0 {
		b.WriteString(pre)
		b.WriteString(strings.Join(o.selectors, ",\n"+pre))
		b.WriteString(" {\n")
		inner := strings.Repeat("  ", level+1)
		for _, line := range o.lines {
			b.WriteString(inner)
			b.WriteString(line)
			b.WriteString("\n")
		}
		for _, ch := range o.children {
			b.WriteString(renderLess(ch, level+1))
		}
		b.WriteString(pre)
		b.WriteString("}\n")
	} else {
		for _, line := range o.lines {
			b.WriteString(pre)
			b.WriteString(line)
			b.WriteString("\n")
		}
		for _, ch := range o.children {
			b.WriteString(renderLess(ch, level))
		}
	}
	return b.String()
}

// compileLessExact compiles LESS using the focused LesserPHP port.
func compileLessExact(input string, extra map[string]string, importFn func(string) (string, bool)) (string, error) {
	if importFn == nil {
		importFn = func(string) (string, bool) { return "", false }
	}
	p := newLessParser(stripLessComments(input))
	root := p.parseBlock("root")
	c := &lessCompiler{vars: make(map[string]lessValue), importFn: importFn}
	for k, v := range extra {
		c.vars[k] = lessValue{kind: "string", text: v}
	}
	out := &lessOutput{typ: "root"}
	c.root = out
	c.scope = out
	c.compileBlock(root, nil, out, out)
	result := renderLess(out, 0)
	if result == "" {
		return "", fmt.Errorf("empty LESS output")
	}
	return result, nil
}

// stripLessComments removes all CSS/LESS comments. css_parseless() calls
// setPreserveComments(!$conf['compress']) and compress is enabled, so no
// comments survive into the compiled CSS.
func stripLessComments(s string) string {
	var b strings.Builder
	i := 0
	quote := byte(0)
	for i < len(s) {
		c := s[i]
		if quote != 0 {
			b.WriteByte(c)
			i++
			if c == quote && (i < 2 || s[i-2] != '\\') {
				quote = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			quote = c
			b.WriteByte(c)
			i++
			continue
		}
		if c == '/' && i+1 < len(s) && s[i+1] == '/' {
			i += 2
			for i < len(s) && s[i] != '\n' {
				i++
			}
			continue
		}
		if c == '/' && i+1 < len(s) && s[i+1] == '*' {
			i += 2
			for i+1 < len(s) && !(s[i] == '*' && s[i+1] == '/') {
				i++
			}
			if i+1 < len(s) {
				i += 2
			}
			continue
		}
		b.WriteByte(c)
		i++
	}
	return b.String()
}
