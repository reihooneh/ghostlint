// Package yamlite parses the small, safe subset of YAML that Home Assistant
// automation files use: block mappings and sequences, plain and quoted
// scalars, and one-line flow lists and maps.
//
// It deliberately refuses anchors, aliases, tags, block scalars and multiple
// documents. Aliases are how "billion laughs" YAML bombs work, and none of
// these features are needed to describe automations. Every input is bounded
// in size, depth and node count, so parsing is linear and cannot blow up.
package yamlite

import (
	"fmt"
	"strings"
)

// Limits bound the work done on any input.
const (
	MaxBytes  = 200 * 1024
	MaxLines  = 6000
	MaxDepth  = 24
	MaxNodes  = 60000
	MaxScalar = 2000
)

type Kind int

const (
	Scalar Kind = iota
	Map
	Seq
)

// Node is one YAML value. Maps keep their key order.
type Node struct {
	Kind   Kind
	Line   int
	Value  string // scalars
	Quoted bool   // scalar was written in quotes
	Keys   []string
	Vals   []*Node
	Items  []*Node
}

// Get returns the value under key in a map, or nil.
func (n *Node) Get(key string) *Node {
	if n == nil || n.Kind != Map {
		return nil
	}
	for i, k := range n.Keys {
		if k == key {
			return n.Vals[i]
		}
	}
	return nil
}

// Error carries the line the problem is on.
type Error struct {
	Line int
	Msg  string
}

func (e *Error) Error() string { return fmt.Sprintf("line %d: %s", e.Line, e.Msg) }

func errf(line int, format string, a ...any) *Error {
	return &Error{Line: line, Msg: fmt.Sprintf(format, a...)}
}

type line struct {
	num    int
	indent int
	text   string // without indentation and comments
}

type parser struct {
	lines []line
	pos   int
	nodes int
}

// Parse parses a document. An empty document gives an empty map.
func Parse(src string) (*Node, error) {
	if len(src) > MaxBytes {
		return nil, errf(0, "file is larger than %d KB", MaxBytes/1024)
	}
	if strings.ContainsRune(src, 0) {
		return nil, errf(0, "file contains a NUL byte")
	}
	raw := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	if len(raw) > MaxLines {
		return nil, errf(0, "file has more than %d lines", MaxLines)
	}
	p := &parser{}
	seenDoc := false
	for i, r := range raw {
		num := i + 1
		body := stripComment(r)
		if strings.TrimSpace(body) == "" {
			continue
		}
		indent := 0
		for indent < len(body) && body[indent] == ' ' {
			indent++
		}
		if indent < len(body) && body[indent] == '\t' {
			return nil, errf(num, "tabs are not allowed for indentation in YAML; use spaces")
		}
		text := strings.TrimRight(body[indent:], " \t")
		if indent == 0 && (text == "---" || strings.HasPrefix(text, "--- ")) {
			if seenDoc || len(p.lines) > 0 {
				return nil, errf(num, "only one YAML document is supported")
			}
			seenDoc = true
			continue
		}
		if text == "..." || strings.HasPrefix(text, "%") {
			return nil, errf(num, "YAML directives and document end markers are not supported")
		}
		p.lines = append(p.lines, line{num: num, indent: indent, text: text})
	}
	if len(p.lines) == 0 {
		return &Node{Kind: Map, Line: 1}, nil
	}
	n, err := p.block(p.lines[0].indent, 0)
	if err != nil {
		return nil, err
	}
	if p.pos < len(p.lines) {
		return nil, errf(p.lines[p.pos].num, "unexpected indentation")
	}
	return n, nil
}

// stripComment removes a # comment that is not inside quotes.
func stripComment(s string) string {
	inS, inD := false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\'' && !inD:
			inS = !inS
		case c == '"' && !inS:
			if i == 0 || s[i-1] != '\\' {
				inD = !inD
			}
		case c == '#' && !inS && !inD && (i == 0 || s[i-1] == ' ' || s[i-1] == '\t'):
			return s[:i]
		}
	}
	return s
}

func (p *parser) count(line int) error {
	p.nodes++
	if p.nodes > MaxNodes {
		return errf(line, "file has too many values (more than %d)", MaxNodes)
	}
	return nil
}

// block parses the lines at exactly `indent` as one mapping or sequence.
func (p *parser) block(indent, depth int) (*Node, error) {
	if depth > MaxDepth {
		return nil, errf(p.lines[p.pos].num, "nesting is deeper than %d levels", MaxDepth)
	}
	first := p.lines[p.pos]
	if first.text == "-" || strings.HasPrefix(first.text, "- ") {
		return p.seq(indent, depth)
	}
	return p.mapping(indent, depth)
}

func (p *parser) seq(indent, depth int) (*Node, error) {
	n := &Node{Kind: Seq, Line: p.lines[p.pos].num}
	if err := p.count(n.Line); err != nil {
		return nil, err
	}
	for p.pos < len(p.lines) {
		l := p.lines[p.pos]
		if l.indent < indent {
			break
		}
		if l.indent > indent {
			return nil, errf(l.num, "unexpected indentation")
		}
		if !(l.text == "-" || strings.HasPrefix(l.text, "- ")) {
			if l.indent == indent {
				break // a sibling key of an enclosing map written at the same indent
			}
			return nil, errf(l.num, "expected a list item starting with \"- \"")
		}
		rest := strings.TrimLeft(strings.TrimPrefix(l.text, "-"), " ")
		if rest == "" {
			p.pos++
			if p.pos >= len(p.lines) || p.lines[p.pos].indent <= indent {
				n.Items = append(n.Items, &Node{Kind: Scalar, Line: l.num})
				continue
			}
			child, err := p.block(p.lines[p.pos].indent, depth+1)
			if err != nil {
				return nil, err
			}
			n.Items = append(n.Items, child)
			continue
		}
		// "- key: value" starts a mapping whose keys sit at the column of "key".
		col := indent + (len(l.text) - len(rest))
		if isKeyLine(rest) {
			p.lines[p.pos] = line{num: l.num, indent: col, text: rest}
			child, err := p.mapping(col, depth+1)
			if err != nil {
				return nil, err
			}
			n.Items = append(n.Items, child)
			continue
		}
		if strings.HasPrefix(rest, "- ") || rest == "-" {
			p.lines[p.pos] = line{num: l.num, indent: col, text: rest}
			child, err := p.seq(col, depth+1)
			if err != nil {
				return nil, err
			}
			n.Items = append(n.Items, child)
			continue
		}
		v, err := p.inline(rest, l.num, depth+1)
		if err != nil {
			return nil, err
		}
		n.Items = append(n.Items, v)
		p.pos++
	}
	return n, nil
}

func (p *parser) mapping(indent, depth int) (*Node, error) {
	n := &Node{Kind: Map, Line: p.lines[p.pos].num}
	if err := p.count(n.Line); err != nil {
		return nil, err
	}
	for p.pos < len(p.lines) {
		l := p.lines[p.pos]
		if l.indent < indent {
			break
		}
		if l.indent > indent {
			return nil, errf(l.num, "unexpected indentation")
		}
		if strings.HasPrefix(l.text, "- ") || l.text == "-" {
			break
		}
		key, rest, ok := splitKey(l.text)
		if !ok {
			return nil, errf(l.num, "expected \"key: value\"")
		}
		if err := checkPlain(key, l.num); err != nil {
			return nil, err
		}
		for _, k := range n.Keys {
			if k == key {
				return nil, errf(l.num, "key %q appears twice", key)
			}
		}
		p.pos++
		var val *Node
		if rest == "" {
			if p.pos < len(p.lines) && (p.lines[p.pos].indent > indent ||
				(p.lines[p.pos].indent == indent && strings.HasPrefix(p.lines[p.pos].text, "- "))) {
				child, err := p.block(p.lines[p.pos].indent, depth+1)
				if err != nil {
					return nil, err
				}
				val = child
			} else {
				val = &Node{Kind: Scalar, Line: l.num}
			}
		} else {
			v, err := p.inline(rest, l.num, depth+1)
			if err != nil {
				return nil, err
			}
			val = v
		}
		n.Keys = append(n.Keys, key)
		n.Vals = append(n.Vals, val)
	}
	return n, nil
}

func isKeyLine(s string) bool {
	_, _, ok := splitKey(s)
	return ok
}

// splitKey splits "key: rest" where key is plain or quoted.
func splitKey(s string) (string, string, bool) {
	if s == "" || s[0] == '[' || s[0] == '{' {
		return "", "", false
	}
	if s[0] == '"' || s[0] == '\'' {
		q := s[0]
		end := strings.IndexByte(s[1:], q)
		if end < 0 {
			return "", "", false
		}
		key := s[1 : end+1]
		after := s[end+2:]
		if after == ":" {
			return key, "", true
		}
		if strings.HasPrefix(after, ": ") {
			return key, strings.TrimSpace(after[2:]), true
		}
		return "", "", false
	}
	for i := 0; i < len(s); i++ {
		if s[i] == ':' && (i+1 == len(s) || s[i+1] == ' ') {
			return strings.TrimSpace(s[:i]), strings.TrimSpace(s[i+1:]), i > 0
		}
	}
	return "", "", false
}

func checkPlain(s string, num int) error {
	if s == "" {
		return nil
	}
	switch s[0] {
	case '&', '*':
		return errf(num, "YAML anchors and aliases are not supported")
	case '!':
		return errf(num, "YAML tags (like !include or !secret) are not supported here; paste the automations themselves")
	case '|', '>':
		return errf(num, "multi-line block text (| or >) is not supported")
	case '@', '`':
		return errf(num, "a value cannot start with %q", s[0])
	}
	return nil
}

// inline parses a value written on one line.
func (p *parser) inline(s string, num, depth int) (*Node, error) {
	if depth > MaxDepth {
		return nil, errf(num, "nesting is deeper than %d levels", MaxDepth)
	}
	if err := p.count(num); err != nil {
		return nil, err
	}
	if len(s) > MaxScalar {
		return nil, errf(num, "value is longer than %d characters", MaxScalar)
	}
	if s == "" { // "{a: }" — found by fuzzing
		return &Node{Kind: Scalar, Line: num}, nil
	}
	switch s[0] {
	case '[':
		if !strings.HasSuffix(s, "]") {
			return nil, errf(num, "a [list] must close on the same line")
		}
		n := &Node{Kind: Seq, Line: num}
		parts, err := splitFlow(s[1:len(s)-1], num)
		if err != nil {
			return nil, err
		}
		for _, part := range parts {
			v, err := p.inline(part, num, depth+1)
			if err != nil {
				return nil, err
			}
			n.Items = append(n.Items, v)
		}
		return n, nil
	case '{':
		if !strings.HasSuffix(s, "}") {
			return nil, errf(num, "a {map} must close on the same line")
		}
		n := &Node{Kind: Map, Line: num}
		parts, err := splitFlow(s[1:len(s)-1], num)
		if err != nil {
			return nil, err
		}
		for _, part := range parts {
			k, rest, ok := splitKey(part)
			if !ok {
				return nil, errf(num, "expected key: value inside { }")
			}
			for _, have := range n.Keys {
				if have == k {
					return nil, errf(num, "key %q appears twice", k)
				}
			}
			v, err := p.inline(rest, num, depth+1)
			if err != nil {
				return nil, err
			}
			n.Keys = append(n.Keys, k)
			n.Vals = append(n.Vals, v)
		}
		return n, nil
	case '"':
		return quoted(s, num, '"')
	case '\'':
		return quoted(s, num, '\'')
	}
	if err := checkPlain(s, num); err != nil {
		return nil, err
	}
	return &Node{Kind: Scalar, Line: num, Value: s}, nil
}

func quoted(s string, num int, q byte) (*Node, error) {
	if len(s) < 2 || s[len(s)-1] != q {
		return nil, errf(num, "unterminated quoted text")
	}
	body := s[1 : len(s)-1]
	var b strings.Builder
	for i := 0; i < len(body); i++ {
		c := body[i]
		if q == '\'' && c == '\'' {
			if i+1 < len(body) && body[i+1] == '\'' {
				b.WriteByte('\'')
				i++
				continue
			}
			return nil, errf(num, "stray quote inside quoted text")
		}
		if q == '"' && c == '\\' && i+1 < len(body) {
			i++
			switch body[i] {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case '"', '\\', '/':
				b.WriteByte(body[i])
			default:
				return nil, errf(num, "unsupported escape \\%c", body[i])
			}
			continue
		}
		if q == '"' && c == '"' {
			return nil, errf(num, "stray quote inside quoted text")
		}
		b.WriteByte(c)
	}
	return &Node{Kind: Scalar, Line: num, Value: b.String(), Quoted: true}, nil
}

// splitFlow splits "a, b, 'c, d'" at top-level commas.
func splitFlow(s string, num int) ([]string, error) {
	var out []string
	inS, inD := false, false
	depth := 0
	start := 0
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '\'' && !inD:
			inS = !inS
		case c == '"' && !inS:
			inD = !inD
		case (c == '[' || c == '{') && !inS && !inD:
			depth++
		case (c == ']' || c == '}') && !inS && !inD:
			depth--
		case c == ',' && !inS && !inD && depth == 0:
			out = append(out, strings.TrimSpace(s[start:i]))
			start = i + 1
		}
	}
	if inS || inD || depth != 0 {
		return nil, errf(num, "unbalanced quotes or brackets")
	}
	last := strings.TrimSpace(s[start:])
	if last != "" || len(out) > 0 {
		out = append(out, last)
	}
	for _, o := range out {
		if o == "" {
			return nil, errf(num, "empty item in a flow list")
		}
	}
	return out, nil
}
