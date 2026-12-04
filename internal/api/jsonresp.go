package api

import (
	"bytes"
	"encoding/json"
)

// jsonResponseBytes builds a JSON-RPC response with the exact key order PHP's
// json_encode produces: id, jsonrpc, version, then result/error.
func jsonResponseBytes(version float64, id Value, hasID, hasJSONRPC bool, jsonrpc string, hasVersion bool, versionStr string, result Value, err error) []byte {
	var buf bytes.Buffer
	buf.WriteByte('{')
	first := true
	addRaw := func(key string, raw []byte) {
		if !first {
			buf.WriteByte(',')
		}
		first = false
		k, _ := json.Marshal(key)
		buf.Write(k)
		buf.WriteByte(':')
		buf.Write(raw)
	}
	if hasID {
		b, _ := json.Marshal(id)
		addRaw("id", b)
	}
	if hasJSONRPC {
		b, _ := json.Marshal(jsonrpc)
		addRaw("jsonrpc", b)
	}
	if hasVersion {
		b, _ := json.Marshal(versionStr)
		addRaw("version", b)
	}
	if err != nil {
		code := 1
		message := err.Error()
		if re, ok := err.(*RemoteError); ok {
			code = re.Code
			message = re.Message
		}
		if ae, ok := err.(*AccessDeniedError); ok {
			code = ae.Code
			message = ae.Message
		}
		var obj bytes.Buffer
		obj.WriteString(`{"code":`)
		obj.WriteString(intString(int64(code)))
		obj.WriteString(`,"message":`)
		m, _ := json.Marshal(message)
		obj.Write(m)
		obj.WriteByte('}')
		addRaw("error", obj.Bytes())
	} else {
		b, _ := json.Marshal(result)
		addRaw("result", b)
		if version > 0 && version < 2 {
			addRaw("error", []byte("null"))
		} else if version < 1 {
			addRaw("error", []byte(`{"code":0,"message":"success"}`))
		}
	}
	buf.WriteByte('}')
	return buf.Bytes()
}

func intString(i int64) string {
	if i == 0 {
		return "0"
	}
	neg := i < 0
	if neg {
		i = -i
	}
	var buf [20]byte
	pos := len(buf)
	for i > 0 {
		pos--
		buf[pos] = byte('0' + i%10)
		i /= 10
	}
	if neg {
		pos--
		buf[pos] = '-'
	}
	return string(buf[pos:])
}
