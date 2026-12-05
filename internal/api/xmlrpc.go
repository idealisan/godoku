package api

import (
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"io"
	"strconv"
	"strings"
	"time"
)

// XML-RPC fault codes used by DokuWiki / IXR.
const (
	faultParseError   = -32700
	faultInvalidRPC   = -32600
	faultNoMethod     = -32601
	faultBadParams    = -32602
	faultInternal     = -32603
	faultAccessDenied = -32604
	faultNotEnabled   = -32605
	faultBadRequest   = -32606
)

// XMLRPCError is an IXR-style fault.
type XMLRPCError struct {
	Code    int
	Message string
}

func (e *XMLRPCError) Error() string { return e.Message }

// xmlCall is the parsed representation of an XML-RPC methodCall.
type xmlCall struct {
	Method string
	Params []Value
}

// ixrElementLimit mirrors IXR\Message\Message::parse(): requests with more
// than 2*30000 '<' characters are rejected before XML parsing. This bounds
// memory use for deeply nested payloads.
const ixrElementLimit = 30000

// parseXMLCall parses the XML-RPC request like IXR\Message\Message::parse().
func parseXMLCall(r io.Reader) (xmlCall, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return xmlCall{}, err
	}
	if 2*ixrElementLimit < strings.Count(string(data), "<") {
		return xmlCall{}, &XMLRPCError{faultParseError, "parse error. not well formed"}
	}
	// IXR\Message\Message::parse() first parses the document with a generic
	// element handler. A well-formed document with a root of methodResponse
	// or fault is a valid message that fails the later methodCall check
	// (-32600); only genuine XML syntax errors are parse errors (-32700).
	var root struct {
		XMLName xml.Name
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = true
	if err := dec.Decode(&root); err != nil {
		return xmlCall{}, &XMLRPCError{faultParseError, "parse error. not well formed"}
	}
	switch root.XMLName.Local {
	case "methodCall":
	case "methodResponse", "fault":
		return xmlCall{}, &XMLRPCError{faultInvalidRPC, "server error. invalid xml-rpc. not conforming to spec. Request must be a methodCall"}
	default:
		return xmlCall{}, &XMLRPCError{faultParseError, "parse error. not well formed"}
	}

	var doc struct {
		Method string `xml:"methodName"`
		Params []struct {
			Value xmlValueNode `xml:"value"`
		} `xml:"params>param"`
	}
	dec = xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = true
	if err := dec.Decode(&doc); err != nil {
		return xmlCall{}, &XMLRPCError{faultParseError, "parse error. not well formed"}
	}
	call := xmlCall{Method: strings.TrimSpace(doc.Method)}
	for _, p := range doc.Params {
		call.Params = append(call.Params, p.Value.Value())
	}
	return call, nil
}

// xmlValueNode is a generic XML tree node used while decoding <value>.
type xmlValueNode struct {
	XMLName  xml.Name
	Text     string         `xml:",chardata"`
	Children []xmlValueNode `xml:",any"`
}

// Value converts the parsed XML node into a Value, using IXR's rules:
// no type tag means string, and nested <data>/<struct> build arrays/objects.
func (n xmlValueNode) Value() Value {
	for _, c := range n.Children {
		if c.XMLName.Local == "data" || c.XMLName.Local == "member" {
			continue
		}
		switch c.XMLName.Local {
		case "int", "i4":
			i, _ := strconv.ParseInt(strings.TrimSpace(c.Text), 10, 64)
			return Int(i)
		case "double":
			f, _ := strconv.ParseFloat(strings.TrimSpace(c.Text), 64)
			return Float(f)
		case "boolean":
			return Bool(strings.TrimSpace(c.Text) == "1")
		case "string":
			return String(c.Text)
		case "dateTime.iso8601":
			t, err := time.Parse(time.RFC3339, strings.TrimSpace(c.Text))
			if err != nil {
				return String(strings.TrimSpace(c.Text))
			}
			return Date(t)
		case "base64":
			b, _ := base64.StdEncoding.DecodeString(c.Text)
			return Base64(b)
		case "array":
			// <array><data><value>...</value>...</data></array>
			var items []Value
			for _, data := range c.Children {
				if data.XMLName.Local != "data" {
					continue
				}
				for _, item := range data.Children {
					if item.XMLName.Local == "value" {
						items = append(items, item.Value())
					}
				}
			}
			return Array(items...)
		case "struct":
			var members []Member
			for _, m := range c.Children {
				if m.XMLName.Local != "member" {
					continue
				}
				var name string
				var val Value
				for _, part := range m.Children {
					if part.XMLName.Local == "name" {
						name = strings.TrimSpace(part.Text)
					} else if part.XMLName.Local == "value" {
						val = part.Value()
					}
				}
				members = append(members, Member{Name: name, Value: val})
			}
			return Struct(members...)
		}
	}
	// Untyped <value> is a string in IXR.
	if strings.TrimSpace(n.Text) != "" {
		return String(n.Text)
	}
	return Nil()
}

// xmlSuccessResponse builds the exact XML emitted by IXR\Server\Server::serve().
func xmlSuccessResponse(result Value) string {
	resultXML := result.xmlValue()
	return "<?xml version=\"1.0\"?>\n" + `<methodResponse>
  <params>
    <param>
      <value>
      ` + resultXML + `
      </value>
    </param>
  </params>
</methodResponse>
`
}

// xmlFaultResponse builds the exact XML emitted by IXR\Message\Error::getXml().
func xmlFaultResponse(code int, message string) string {
	msg := xmlEscape(message)
	return "<?xml version=\"1.0\"?>\n" + `<methodResponse>
  <fault>
    <value>
      <struct>
        <member>
          <name>faultCode</name>
          <value><int>` + strconv.Itoa(code) + `</int></value>
        </member>
        <member>
          <name>faultString</name>
          <value><string>` + msg + `</string></value>
        </member>
      </struct>
    </value>
  </fault>
</methodResponse>`
}
