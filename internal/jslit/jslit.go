// Package jslit parses the subset of JavaScript literal syntax used by minified
// data bundles: objects, arrays, strings (', ", ` without interpolation),
// numbers, booleans (true/false/!0/!1), null/undefined/void 0 and identifier
// references. It never evaluates code.
package jslit

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Ref is an unresolved reference to an identifier (e.g. a const name).
type Ref string

// Object preserves key order, which matters for catalog ordering.
type Object struct {
	Keys   []string
	Values map[string]any
}

func (o *Object) Get(k string) (any, bool) {
	v, ok := o.Values[k]
	return v, ok
}

func (o *Object) set(k string, v any) {
	if _, ok := o.Values[k]; !ok {
		o.Keys = append(o.Keys, k)
	}
	o.Values[k] = v
}

type SyntaxError struct {
	Pos int
	Msg string
}

func (e *SyntaxError) Error() string { return fmt.Sprintf("jslit: offset %d: %s", e.Pos, e.Msg) }

type parser struct {
	s   string
	pos int
}

// ParseValue parses one literal starting at (or after whitespace from) pos and
// returns it together with the offset just past it.
func ParseValue(src string, pos int) (any, int, error) {
	p := &parser{s: src, pos: pos}
	v, err := p.value()
	return v, p.pos, err
}

func (p *parser) fail(format string, a ...any) error {
	return &SyntaxError{Pos: p.pos, Msg: fmt.Sprintf(format, a...)}
}

func (p *parser) skipSpace() {
	for p.pos < len(p.s) {
		c := p.s[p.pos]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			p.pos++
		case strings.HasPrefix(p.s[p.pos:], "//"):
			if i := strings.IndexByte(p.s[p.pos:], '\n'); i >= 0 {
				p.pos += i + 1
			} else {
				p.pos = len(p.s)
			}
		case strings.HasPrefix(p.s[p.pos:], "/*"):
			if i := strings.Index(p.s[p.pos+2:], "*/"); i >= 0 {
				p.pos += i + 4
			} else {
				p.pos = len(p.s)
			}
		default:
			return
		}
	}
}

func (p *parser) peek() byte {
	if p.pos < len(p.s) {
		return p.s[p.pos]
	}
	return 0
}

func (p *parser) expect(c byte) error {
	p.skipSpace()
	if p.peek() != c {
		return p.fail("expected %q", c)
	}
	p.pos++
	return nil
}

func (p *parser) value() (any, error) {
	p.skipSpace()
	if p.pos >= len(p.s) {
		return nil, p.fail("unexpected end of input")
	}
	switch c := p.s[p.pos]; {
	case c == '{':
		return p.object()
	case c == '[':
		return p.array()
	case c == '"' || c == '\'' || c == '`':
		return p.str()
	case c == '!':
		if p.pos+1 < len(p.s) {
			switch p.s[p.pos+1] {
			case '0':
				p.pos += 2
				return true, nil
			case '1':
				p.pos += 2
				return false, nil
			}
		}
		return nil, p.fail("unsupported negation")
	case c == '-' || c == '+' || c == '.' || (c >= '0' && c <= '9'):
		return p.number()
	case isIdentStart(rune(c)) || c >= utf8.RuneSelf:
		id := p.ident()
		if id == "" {
			return nil, p.fail("unexpected character")
		}
		switch id {
		case "true":
			return true, nil
		case "false":
			return false, nil
		case "null", "undefined":
			return nil, nil
		case "void":
			if _, err := p.value(); err != nil {
				return nil, err
			}
			return nil, nil
		}
		return Ref(id), nil
	default:
		return nil, p.fail("unexpected character %q", c)
	}
}

func isIdentStart(r rune) bool {
	return r == '_' || r == '$' || unicode.IsLetter(r)
}

func isIdentPart(r rune) bool {
	return isIdentStart(r) || unicode.IsDigit(r)
}

func (p *parser) ident() string {
	start := p.pos
	for p.pos < len(p.s) {
		r, n := utf8.DecodeRuneInString(p.s[p.pos:])
		if (p.pos == start && !isIdentStart(r)) || (p.pos > start && !isIdentPart(r)) {
			break
		}
		p.pos += n
	}
	return p.s[start:p.pos]
}

func (p *parser) object() (any, error) {
	p.pos++ // {
	obj := &Object{Values: map[string]any{}}
	for {
		p.skipSpace()
		if p.peek() == '}' {
			p.pos++
			return obj, nil
		}
		var key string
		switch c := p.peek(); {
		case c == '"' || c == '\'' || c == '`':
			k, err := p.str()
			if err != nil {
				return nil, err
			}
			key = k
		case c >= '0' && c <= '9':
			n, err := p.number()
			if err != nil {
				return nil, err
			}
			key = strconv.FormatFloat(n.(float64), 'f', -1, 64)
		default:
			key = p.ident()
			if key == "" {
				return nil, p.fail("expected property key")
			}
		}
		p.skipSpace()
		switch p.peek() {
		case ':':
			p.pos++
			v, err := p.value()
			if err != nil {
				return nil, err
			}
			obj.set(key, v)
		case ',', '}':
			obj.set(key, Ref(key)) // shorthand {a}
		default:
			return nil, p.fail("expected ':' after key %q", key)
		}
		p.skipSpace()
		if p.peek() == ',' {
			p.pos++
		} else if p.peek() != '}' {
			return nil, p.fail("expected ',' or '}'")
		}
	}
}

func (p *parser) array() (any, error) {
	p.pos++ // [
	var arr []any
	for {
		p.skipSpace()
		if p.peek() == ']' {
			p.pos++
			return arr, nil
		}
		v, err := p.value()
		if err != nil {
			return nil, err
		}
		arr = append(arr, v)
		p.skipSpace()
		if p.peek() == ',' {
			p.pos++
		} else if p.peek() != ']' {
			return nil, p.fail("expected ',' or ']'")
		}
	}
}

func (p *parser) number() (any, error) {
	start := p.pos
	if c := p.peek(); c == '-' || c == '+' {
		p.pos++
	}
	if strings.HasPrefix(p.s[p.pos:], "0x") || strings.HasPrefix(p.s[p.pos:], "0X") {
		p.pos += 2
		hs := p.pos
		for p.pos < len(p.s) && strings.IndexByte("0123456789abcdefABCDEF", p.s[p.pos]) >= 0 {
			p.pos++
		}
		n, err := strconv.ParseInt(p.s[hs:p.pos], 16, 64)
		if err != nil {
			return nil, p.fail("bad hex number")
		}
		if p.s[start] == '-' {
			n = -n
		}
		return float64(n), nil
	}
	for p.pos < len(p.s) {
		c := p.s[p.pos]
		if (c >= '0' && c <= '9') || c == '.' || c == 'e' || c == 'E' ||
			((c == '-' || c == '+') && (p.s[p.pos-1] == 'e' || p.s[p.pos-1] == 'E')) {
			p.pos++
			continue
		}
		break
	}
	f, err := strconv.ParseFloat(p.s[start:p.pos], 64)
	if err != nil {
		return nil, p.fail("bad number %q", p.s[start:p.pos])
	}
	return f, nil
}

func (p *parser) str() (string, error) {
	q := p.s[p.pos]
	p.pos++
	var b strings.Builder
	for p.pos < len(p.s) {
		c := p.s[p.pos]
		switch {
		case c == q:
			p.pos++
			return b.String(), nil
		case c == '\\':
			if err := p.escape(&b); err != nil {
				return "", err
			}
		case q == '`' && c == '$' && p.pos+1 < len(p.s) && p.s[p.pos+1] == '{':
			return "", p.fail("template interpolation is not supported")
		case q != '`' && (c == '\n' || c == '\r'):
			return "", p.fail("newline in string")
		default:
			b.WriteByte(c)
			p.pos++
		}
	}
	return "", p.fail("unterminated string")
}

func (p *parser) escape(b *strings.Builder) error {
	p.pos++ // backslash
	if p.pos >= len(p.s) {
		return p.fail("unterminated escape")
	}
	c := p.s[p.pos]
	p.pos++
	switch c {
	case 'n':
		b.WriteByte('\n')
	case 't':
		b.WriteByte('\t')
	case 'r':
		b.WriteByte('\r')
	case 'b':
		b.WriteByte('\b')
	case 'f':
		b.WriteByte('\f')
	case 'v':
		b.WriteByte('\v')
	case '0':
		b.WriteByte(0)
	case '\n':
	case '\r':
		if p.peek() == '\n' {
			p.pos++
		}
	case 'x':
		if p.pos+2 > len(p.s) {
			return p.fail("bad \\x escape")
		}
		n, err := strconv.ParseUint(p.s[p.pos:p.pos+2], 16, 8)
		if err != nil {
			return p.fail("bad \\x escape")
		}
		p.pos += 2
		b.WriteRune(rune(n))
	case 'u':
		r, err := p.unicodeEscape()
		if err != nil {
			return err
		}
		// Combine UTF-16 surrogate pairs written as \uD83D\uDE00.
		if r >= 0xD800 && r <= 0xDBFF && strings.HasPrefix(p.s[p.pos:], "\\u") {
			save := p.pos
			p.pos += 2
			lo, err := p.unicodeEscape()
			if err == nil && lo >= 0xDC00 && lo <= 0xDFFF {
				r = (r-0xD800)<<10 + (lo - 0xDC00) + 0x10000
			} else {
				p.pos = save
			}
		}
		b.WriteRune(r)
	default:
		b.WriteByte(c)
	}
	return nil
}

func (p *parser) unicodeEscape() (rune, error) {
	if p.peek() == '{' {
		end := strings.IndexByte(p.s[p.pos:], '}')
		if end < 0 {
			return 0, p.fail("bad \\u{} escape")
		}
		n, err := strconv.ParseUint(p.s[p.pos+1:p.pos+end], 16, 32)
		if err != nil {
			return 0, p.fail("bad \\u{} escape")
		}
		p.pos += end + 1
		return rune(n), nil
	}
	if p.pos+4 > len(p.s) {
		return 0, p.fail("bad \\u escape")
	}
	n, err := strconv.ParseUint(p.s[p.pos:p.pos+4], 16, 16)
	if err != nil {
		return 0, p.fail("bad \\u escape")
	}
	p.pos += 4
	return rune(n), nil
}

// Module is the result of parsing a data-only ES module made of const
// declarations followed by an export clause or a default export.
type Module struct {
	Consts  map[string]any
	Exports map[string]any // exported name -> value (refs resolved one level)
	Default any
}

// ParseModule parses modules shaped like:
//
//	const a={...},b=[...];export{a as X,b as "Y-Z"};
//	export default {...};
func ParseModule(src string) (*Module, error) {
	p := &parser{s: src}
	m := &Module{Consts: map[string]any{}, Exports: map[string]any{}}
	for {
		p.skipSpace()
		if p.pos >= len(p.s) {
			break
		}
		if p.peek() == ';' {
			p.pos++
			continue
		}
		kw := p.ident()
		switch kw {
		case "const", "let", "var":
			for {
				p.skipSpace()
				name := p.ident()
				if name == "" {
					return nil, p.fail("expected identifier after %s", kw)
				}
				if err := p.expect('='); err != nil {
					return nil, err
				}
				v, err := p.value()
				if err != nil {
					return nil, err
				}
				m.Consts[name] = v
				p.skipSpace()
				if p.peek() != ',' {
					break
				}
				p.pos++
			}
		case "export":
			p.skipSpace()
			if p.peek() == '{' {
				p.pos++
				for {
					p.skipSpace()
					if p.peek() == '}' {
						p.pos++
						break
					}
					local := p.ident()
					if local == "" {
						return nil, p.fail("expected export binding")
					}
					exported := local
					p.skipSpace()
					if strings.HasPrefix(p.s[p.pos:], "as") && (p.pos+2 >= len(p.s) || !isIdentPart(rune(p.s[p.pos+2]))) {
						p.pos += 2
						p.skipSpace()
						if c := p.peek(); c == '"' || c == '\'' {
							s, err := p.str()
							if err != nil {
								return nil, err
							}
							exported = s
						} else {
							exported = p.ident()
						}
					}
					m.Exports[exported] = Ref(local)
					p.skipSpace()
					if p.peek() == ',' {
						p.pos++
					}
				}
			} else {
				if kw2 := p.ident(); kw2 != "default" {
					return nil, p.fail("unsupported export form %q", kw2)
				}
				v, err := p.value()
				if err != nil {
					return nil, err
				}
				m.Exports["default"] = v
			}
		case "":
			return nil, p.fail("unexpected character %q", p.peek())
		default:
			return nil, p.fail("unsupported statement %q", kw)
		}
	}
	for k, v := range m.Exports {
		m.Exports[k] = m.Resolve(v)
	}
	m.Default = m.Exports["default"]
	return m, nil
}

// Resolve replaces Ref values with the referenced const, recursively.
func (m *Module) Resolve(v any) any {
	return m.resolve(v, 0)
}

func (m *Module) resolve(v any, depth int) any {
	if depth > 64 {
		return nil
	}
	switch x := v.(type) {
	case Ref:
		if c, ok := m.Consts[string(x)]; ok {
			return m.resolve(c, depth+1)
		}
		return nil
	case *Object:
		out := &Object{Keys: x.Keys, Values: make(map[string]any, len(x.Values))}
		for k, vv := range x.Values {
			out.Values[k] = m.resolve(vv, depth+1)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, vv := range x {
			out[i] = m.resolve(vv, depth+1)
		}
		return out
	}
	return v
}
