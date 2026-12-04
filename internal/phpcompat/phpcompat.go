// Package phpcompat contains PHP-compatible primitives shared by all layers:
// hsc(), json_encode(), float formatting, trim(), and JSON escaping flags.
package phpcompat

import (
	"bytes"
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Hsc mirrors PHP hsc(): htmlspecialchars with ENT_QUOTES|ENT_SUBSTITUTE|ENT_HTML401.
// Go's html.EscapeString uses &#39;/&#34; which differ from PHP's &#039;/&quot;.
func Hsc(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&quot;")
		case '\'':
			b.WriteString("&#039;")
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

// EncodeJSON mirrors PHP json_encode() with flags matching DokuWiki's usage
// (JSON_HEX_TAG|JSON_HEX_AMP|JSON_HEX_APOS|JSON_HEX_QUOT|JSON_UNESCAPED_SLASHES
// where applicable). We implement the scalar escaping rules directly to avoid
// Go's \u003e / \u0026 (PHP does not escape those unless HEX flags are given)
// and to control float formatting.
func EncodeJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	if err := writeJSON(&buf, v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func writeJSON(b *bytes.Buffer, v any) error {
	switch x := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		if x {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	case string:
		writeJSONString(b, x, false)
	case int:
		b.WriteString(strconv.Itoa(x))
	case int64:
		b.WriteString(strconv.FormatInt(x, 10))
	case float64:
		b.WriteString(FormatFloat(x))
	case []any:
		b.WriteByte('[')
		for i, e := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			if err := writeJSON(b, e); err != nil {
				return err
			}
		}
		b.WriteByte(']')
	case map[string]any:
		b.WriteByte('{')
		first := true
		for _, k := range jsonKeyOrder(x) {
			if !first {
				b.WriteByte(',')
			}
			first = false
			writeJSONString(b, k, true)
			b.WriteByte(':')
			if err := writeJSON(b, x[k]); err != nil {
				return err
			}
		}
		b.WriteByte('}')
	default:
		// Fallback for struct/map types: encode via encoding/json then pass
		// through the string escaper is not possible generically; use json.Marshal.
		data, err := json.Marshal(v)
		if err != nil {
			return err
		}
		b.Write(data)
	}
	return nil
}

// jsonKeyOrder preserves insertion order for ordered maps when provided.
func jsonKeyOrder(m map[string]any) []string {
	if order, ok := m["\x00order"].([]string); ok {
		return order
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

func writeJSONString(b *bytes.Buffer, s string, isKey bool) {
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		case '/':
			b.WriteString(`\/`)
		default:
			if r < 0x20 {
				b.WriteString(`\u00`)
				const hex = "0123456789abcdef"
				b.WriteByte(hex[(r>>4)&0xf])
				b.WriteByte(hex[r&0xf])
			} else if r == utf8.RuneError {
				b.WriteString(`\ufffd`)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
}

// FormatFloat matches PHP's string conversion of floats used by json_encode
// and IXR: precision 14, exponential notation as 1.0E-6 style.
func FormatFloat(f float64) string {
	if math.IsInf(f, 0) || math.IsNaN(f) {
		return "0"
	}
	s := strconv.FormatFloat(f, 'G', 14, 64)
	// PHP: 1.0E-6 / 1.0E+20 (always mantissa with .0 when integral).
	if strings.Contains(s, "E") {
		parts := strings.SplitN(s, "E", 2)
		mant := parts[0]
		if !strings.Contains(mant, ".") {
			mant += ".0"
		}
		exp := parts[1]
		if !strings.HasPrefix(exp, "-") && !strings.HasPrefix(exp, "+") {
			exp = "+" + exp
		}
		// PHP uses two-digit exponents: E-06, E+20.
		sign := exp[0:1]
		digits := exp[1:]
		for len(digits) < 2 {
			digits = "0" + digits
		}
		return mant + "E" + sign + digits
	}
	return s
}

// Trim mirrors PHP trim($s): ASCII whitespace only.
func Trim(s string) string {
	return strings.Trim(s, " \t\n\r\v\f\x00")
}
