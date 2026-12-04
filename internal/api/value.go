// Package api implements the remote APIs of DokuWiki: the XML-RPC endpoint at
// /lib/exe/xmlrpc.php and the JSON-RPC endpoint at /lib/exe/jsonrpc.php.
//
// The wire formats follow the PHP implementation byte for byte. In particular
// the XML-RPC serializer mirrors IXR\DataType\Value::getXml() from
// kissifrot/php-ixr, and the dispatcher mirrors dokuwiki\Remote\Api.
package api

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Value is a dynamically typed API value. It keeps the PHP type distinctions
// that are relevant for XML-RPC (int vs. float, list vs. struct, date, base64).
type Value struct {
	kind  valueKind
	i     int64
	f     float64
	b     bool
	s     string
	list  []Value
	obj   []Member // insertion order is preserved, like PHP arrays
	when  time.Time
	bytes []byte
}

type valueKind uint8

const (
	kindNil valueKind = iota
	kindInt
	kindFloat
	kindBool
	kindString
	kindArray
	kindStruct
	kindDate
	kindBase64
)

// Member is one key/value pair of a struct.
type Member struct {
	Name  string
	Value Value
}

// Constructors.
func Int(v int64) Value        { return Value{kind: kindInt, i: v} }
func Float(v float64) Value    { return Value{kind: kindFloat, f: v} }
func Bool(v bool) Value        { return Value{kind: kindBool, b: v} }
func String(v string) Value    { return Value{kind: kindString, s: v} }
func Array(v ...Value) Value   { return Value{kind: kindArray, list: v} }
func Struct(v ...Member) Value { return Value{kind: kindStruct, obj: v} }
func Date(t time.Time) Value   { return Value{kind: kindDate, when: t} }
func DateUnix(sec int64) Value { return Date(time.Unix(sec, 0).UTC()) }
func Base64(b []byte) Value    { return Value{kind: kindBase64, bytes: b} }
func Nil() Value               { return Value{kind: kindNil} }

// Kind reports the dynamic type of the value.
func (v Value) Kind() string {
	switch v.kind {
	case kindInt:
		return "int"
	case kindFloat:
		return "double"
	case kindBool:
		return "bool"
	case kindString:
		return "string"
	case kindArray:
		return "array"
	case kindStruct:
		return "struct"
	case kindDate:
		return "date"
	case kindBase64:
		return "base64"
	default:
		return "null"
	}
}

// Int returns the integer value (only valid for kindInt).
func (v Value) Int() int64 { return v.i }

// String returns the string value (only valid for kindString).
func (v Value) String() string { return v.s }

// Bool returns the boolean value (only valid for kindBool).
func (v Value) Bool() bool { return v.b }

// List returns the elements of an array value.
func (v Value) List() []Value { return v.list }

// Members returns the members of a struct value.
func (v Value) Members() []Member { return v.obj }

// Get looks up a member by name. The bool reports whether it was found.
func (v Value) Get(name string) (Value, bool) {
	for _, m := range v.obj {
		if m.Name == name {
			return m.Value, true
		}
	}
	return Nil(), false
}

// encoding/json helpers used by the JSON-RPC endpoint and the test fixtures.

// MarshalJSON implements json.Marshaler. It intentionally uses the same
// conversions as PHP's json_encode: dates become ISO strings, base64 becomes
// a base64 string, structs become objects and lists become arrays.
func (v Value) MarshalJSON() ([]byte, error) {
	switch v.kind {
	case kindNil:
		return []byte("null"), nil
	case kindInt:
		return strconv.AppendInt(nil, v.i, 10), nil
	case kindFloat:
		return strconv.AppendFloat(nil, v.f, 'g', -1, 64), nil
	case kindBool:
		return strconv.AppendBool(nil, v.b), nil
	case kindString:
		return json.Marshal(v.s)
	case kindDate:
		return json.Marshal(v.when.Format(time.RFC3339))
	case kindBase64:
		return json.Marshal(b64Encode(v.bytes))
	case kindArray:
		parts := make([][]byte, 0, len(v.list))
		for _, item := range v.list {
			b, err := item.MarshalJSON()
			if err != nil {
				return nil, err
			}
			parts = append(parts, b)
		}
		return jsonConcat('[', ']', parts), nil
	case kindStruct:
		parts := make([][]byte, 0, len(v.obj))
		// PHP json_encode on an object uses insertion order.
		for _, m := range v.obj {
			key, err := json.Marshal(m.Name)
			if err != nil {
				return nil, err
			}
			val, err := m.Value.MarshalJSON()
			if err != nil {
				return nil, err
			}
			parts = append(parts, append(append([]byte(nil), key...), append([]byte(":"), val...)...))
		}
		return jsonConcat('{', '}', parts), nil
	default:
		return nil, fmt.Errorf("unknown value kind %d", v.kind)
	}
}

func jsonConcat(open, close byte, parts [][]byte) []byte {
	out := []byte{open}
	for i, p := range parts {
		if i > 0 {
			out = append(out, ',')
		}
		out = append(out, p...)
	}
	return append(out, close)
}

// UnmarshalJSON implements json.Unmarshaler. JSON numbers are always decoded
// as integers when possible (PHP json_decode without JSON_BIGINT_AS_STRING
// produces int for whole numbers).
func (v *Value) UnmarshalJSON(data []byte) error {
	raw := strings.TrimSpace(string(data))
	if len(raw) == 0 {
		return fmt.Errorf("empty JSON value")
	}
	switch raw[0] {
	case 'n':
		*v = Nil()
		return nil
	case 't', 'f':
		var b bool
		if err := json.Unmarshal(data, &b); err != nil {
			return err
		}
		*v = Bool(b)
		return nil
	case '"':
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
		*v = String(s)
		return nil
	case '[':
		var raw []json.RawMessage
		if err := json.Unmarshal(data, &raw); err != nil {
			return err
		}
		items := make([]Value, 0, len(raw))
		for _, r := range raw {
			var item Value
			if err := json.Unmarshal(r, &item); err != nil {
				return err
			}
			items = append(items, item)
		}
		*v = Array(items...)
		return nil
	case '{':
		var raw map[string]json.RawMessage
		if err := json.Unmarshal(data, &raw); err != nil {
			return err
		}
		keys := make([]string, 0, len(raw))
		for k := range raw {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		members := make([]Member, 0, len(keys))
		for _, k := range keys {
			var item Value
			if err := json.Unmarshal(raw[k], &item); err != nil {
				return err
			}
			members = append(members, Member{Name: k, Value: item})
		}
		*v = Struct(members...)
		return nil
	default:
		if i, err := strconv.ParseInt(raw, 10, 64); err == nil {
			*v = Int(i)
			return nil
		}
		var f float64
		if err := json.Unmarshal(data, &f); err != nil {
			return err
		}
		*v = Float(f)
		return nil
	}
}

// phpString mirrors a PHP string cast for API arguments.
func (v Value) phpString() string {
	switch v.kind {
	case kindNil:
		return ""
	case kindBool:
		if v.b {
			return "1"
		}
		return ""
	case kindInt:
		return strconv.FormatInt(v.i, 10)
	case kindFloat:
		return strconv.FormatFloat(v.f, 'g', -1, 64)
	case kindString:
		return v.s
	case kindDate:
		return v.when.Format(time.RFC3339)
	default:
		return ""
	}
}

// phpInt mirrors a PHP integer cast for API arguments.
func (v Value) phpInt() int64 {
	switch v.kind {
	case kindInt:
		return v.i
	case kindFloat:
		return int64(v.f)
	case kindBool:
		if v.b {
			return 1
		}
		return 0
	case kindString:
		if i, err := strconv.ParseInt(strings.TrimSpace(v.s), 10, 64); err == nil {
			return i
		}
		return 0
	default:
		return 0
	}
}

// phpBool mirrors a PHP boolean cast for API arguments.
func (v Value) phpBool() bool {
	switch v.kind {
	case kindBool:
		return v.b
	case kindInt:
		return v.i != 0
	case kindFloat:
		return v.f != 0
	case kindString:
		return v.s != "" && v.s != "0"
	case kindArray:
		return len(v.list) > 0
	case kindStruct:
		return len(v.obj) > 0
	default:
		return false
	}
}

func b64Encode(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

// xmlEscape mirrors PHP's htmlspecialchars() default flags
// (ENT_QUOTES | ENT_SUBSTITUTE | ENT_HTML401 on PHP 8.1+).
func xmlEscape(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	s = strings.ReplaceAll(s, "\"", "&quot;")
	s = strings.ReplaceAll(s, "'", "&#039;")
	return s
}

// doubleString mirrors PHP's string conversion of a float as used by
// IXR_Value::getXml() ('<double>' . $this->data . '</double>').
func doubleString(f float64) string {
	return strconv.FormatFloat(f, 'g', -1, 64)
}

// xmlValue renders a value exactly like IXR\DataType\Value::getXml().
func (v Value) xmlValue() string {
	switch v.kind {
	case kindNil:
		return "<string></string>"
	case kindBool:
		if v.b {
			return "<boolean>1</boolean>"
		}
		return "<boolean>0</boolean>"
	case kindInt:
		return "<int>" + strconv.FormatInt(v.i, 10) + "</int>"
	case kindFloat:
		return "<double>" + doubleString(v.f) + "</double>"
	case kindString:
		// PHP htmlspecialchars() escapes single quotes as &#039;, Go's
		// html.EscapeString uses &#39;. Use the shared helper for fidelity.
		return "<string>" + xmlEscape(v.s) + "</string>"
	case kindDate:
		// IXR_Date uses DateTime::ATOM, which renders UTC as +00:00.
		return "<dateTime.iso8601>" + v.when.Format("2006-01-02T15:04:05-07:00") + "</dateTime.iso8601>"
	case kindBase64:
		return "<base64>" + b64Encode(v.bytes) + "</base64>"
	case kindArray:
		var b strings.Builder
		b.WriteString("<array><data>\n")
		for _, item := range v.list {
			b.WriteString("  <value>")
			b.WriteString(item.xmlValue())
			b.WriteString("</value>\n")
		}
		b.WriteString("</data></array>")
		return b.String()
	case kindStruct:
		var b strings.Builder
		b.WriteString("<struct>\n")
		for _, m := range v.obj {
			b.WriteString("  <member><name>")
			b.WriteString(xmlEscape(m.Name))
			b.WriteString("</name><value>")
			b.WriteString(m.Value.xmlValue())
			b.WriteString("</value></member>\n")
		}
		b.WriteString("</struct>")
		return b.String()
	default:
		return ""
	}
}
