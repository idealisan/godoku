package storage

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
)

// PHPValue is a decoded PHP serialize() value. Arrays preserve insertion
// order via Keys; PHP arrays are ordered maps.
type PHPValue struct {
	Type  byte // 'N', 'b', 'i', 'd', 's', 'a'
	Int   int64
	Float float64
	Str   string
	Bool  bool
	Keys  []PHPValue
	Vals  []PHPValue
}

func (v PHPValue) String() string { return fmt.Sprintf("%s", v.Str) }

// Get returns the value for a string key, or the zero value.
func (v PHPValue) Get(key string) PHPValue {
	for i, k := range v.Keys {
		if k.Type == 's' && k.Str == key && i < len(v.Vals) {
			return v.Vals[i]
		}
	}
	return PHPValue{Type: 'N'}
}

// Has reports whether key exists.
func (v PHPValue) Has(key string) bool {
	for _, k := range v.Keys {
		if k.Type == 's' && k.Str == key {
			return true
		}
	}
	return false
}

// Str returns s.Str when the value is a string, else "".
func (v PHPValue) AsString() string {
	if v.Type == 's' {
		return v.Str
	}
	return ""
}

// AsInt returns the integer value when v is 'i' or 'd', else 0.
func (v PHPValue) AsInt() int64 {
	switch v.Type {
	case 'i':
		return v.Int
	case 'd':
		return int64(v.Float)
	case 'b':
		if v.Bool {
			return 1
		}
	}
	return 0
}

// DecodePHPSerialize decodes a PHP serialize() payload. Supported types:
// null, bool, int, float, string, array (no objects/refs).
func DecodePHPSerialize(data []byte) (PHPValue, error) {
	p := &phpDecoder{data: data}
	v, err := p.value()
	if err != nil {
		return PHPValue{}, err
	}
	p.skipWhitespace()
	if p.pos != len(p.data) {
		return PHPValue{}, fmt.Errorf("serialize: trailing data at byte %d", p.pos)
	}
	return v, nil
}

type phpDecoder struct {
	data []byte
	pos  int
}

func (p *phpDecoder) skipWhitespace() {
	for p.pos < len(p.data) && (p.data[p.pos] == ' ' || p.data[p.pos] == '\n' || p.data[p.pos] == '\r' || p.data[p.pos] == '\t') {
		p.pos++
	}
}

func (p *phpDecoder) value() (PHPValue, error) {
	p.skipWhitespace()
	if p.pos >= len(p.data) {
		return PHPValue{}, fmt.Errorf("serialize: unexpected end")
	}
	typ := p.data[p.pos]
	p.pos++
	switch typ {
	case 'N':
		p.expect(';')
		return PHPValue{Type: 'N'}, nil
	case 'b', 'i', 'd':
		p.expect(':')
		v, err := p.readUntil(';')
		if err != nil {
			return PHPValue{}, err
		}
		switch typ {
		case 'b':
			return PHPValue{Type: 'b', Bool: string(v) == "1"}, nil
		case 'i':
			n, err := strconv.ParseInt(string(v), 10, 64)
			if err != nil {
				return PHPValue{}, fmt.Errorf("serialize: invalid int %q: %w", v, err)
			}
			return PHPValue{Type: 'i', Int: n}, nil
		default:
			f, err := strconv.ParseFloat(string(v), 64)
			if err != nil {
				return PHPValue{}, fmt.Errorf("serialize: invalid float %q: %w", v, err)
			}
			return PHPValue{Type: 'd', Float: f}, nil
		}
	case 's':
		p.expect(':')
		length, err := p.readUntil(':')
		if err != nil {
			return PHPValue{}, err
		}
		n, err := strconv.ParseInt(string(length), 10, 64)
		if err != nil || n < 0 {
			return PHPValue{}, fmt.Errorf("serialize: invalid string length %q", length)
		}
		p.expect('"')
		// Guard against integer overflow: compare remaining bytes before
		// converting to int, so huge lengths cannot wrap p.pos+n.
		if n > int64(len(p.data)-p.pos) {
			return PHPValue{}, fmt.Errorf("serialize: string longer than input")
		}
		end := p.pos + int(n)
		s := string(p.data[p.pos:end])
		p.pos = end
		p.expect('"')
		p.expect(';')
		return PHPValue{Type: 's', Str: s}, nil
	case 'a':
		p.expect(':')
		length, err := p.readUntil(':')
		if err != nil {
			return PHPValue{}, err
		}
		n, err := strconv.ParseInt(string(length), 10, 64)
		if err != nil || n < 0 {
			return PHPValue{}, fmt.Errorf("serialize: invalid array length %q", length)
		}
		// Each array element needs at least two bytes ("N;"), so an absurd
		// count cannot possibly fit in the remaining input. This also keeps
		// make() from allocating an unbounded slice.
		if n > int64(len(p.data)-p.pos)/2 {
			return PHPValue{}, fmt.Errorf("serialize: array length exceeds input")
		}
		p.expect('{')
		v := PHPValue{Type: 'a', Keys: make([]PHPValue, 0, int(n)), Vals: make([]PHPValue, 0, int(n))}
		for i := int64(0); i < n; i++ {
			k, err := p.value()
			if err != nil {
				return PHPValue{}, err
			}
			val, err := p.value()
			if err != nil {
				return PHPValue{}, err
			}
			v.Keys = append(v.Keys, k)
			v.Vals = append(v.Vals, val)
		}
		p.expect('}')
		return v, nil
	default:
		return PHPValue{}, fmt.Errorf("serialize: unsupported type %q at byte %d", typ, p.pos-1)
	}
}

func (p *phpDecoder) readUntil(delim byte) ([]byte, error) {
	start := p.pos
	for p.pos < len(p.data) && p.data[p.pos] != delim {
		p.pos++
	}
	if p.pos >= len(p.data) {
		return nil, fmt.Errorf("serialize: missing %q", delim)
	}
	v := p.data[start:p.pos]
	p.pos++ // consume delimiter
	return v, nil
}

func (p *phpDecoder) expect(c byte) error {
	if p.pos >= len(p.data) || p.data[p.pos] != c {
		return fmt.Errorf("serialize: expected %q at byte %d", c, p.pos)
	}
	p.pos++
	return nil
}

// phpEscape escapes bytes the way PHP serialize() does for string keys.
func phpEscape(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return s
}

// EncodePHPSerialize encodes a PHPValue into PHP serialize() format.
func EncodePHPSerialize(v PHPValue) []byte {
	var b bytes.Buffer
	encodePHPValue(&b, v)
	return b.Bytes()
}

func encodePHPValue(b *bytes.Buffer, v PHPValue) {
	switch v.Type {
	case 'N':
		b.WriteString("N;")
	case 'b':
		if v.Bool {
			b.WriteString("b:1;")
		} else {
			b.WriteString("b:0;")
		}
	case 'i':
		fmt.Fprintf(b, "i:%d;", v.Int)
	case 'd':
		fmt.Fprintf(b, "d:%s;", strconv.FormatFloat(v.Float, 'g', -1, 64))
	case 's':
		fmt.Fprintf(b, "s:%d:\"%s\";", len(v.Str), phpEscape(v.Str))
	case 'a':
		fmt.Fprintf(b, "a:%d:{", len(v.Keys))
		for i := range v.Keys {
			encodePHPValue(b, v.Keys[i])
			if i < len(v.Vals) {
				encodePHPValue(b, v.Vals[i])
			} else {
				b.WriteString("N;")
			}
		}
		b.WriteByte('}')
	}
}
