package api

import (
	"github.com/idealisan/godoku/internal/phpcompat"
)

// jsonResponseBytes builds a JSON-RPC response with the exact key order PHP's
// json_encode produces: id, jsonrpc, version, then result/error.
func jsonResponseBytes(version float64, id Value, hasID, hasJSONRPC bool, jsonrpc Value, hasVersion bool, versionValue Value, result Value, err error) []byte {
	// An ordered map is used because phpcompat.EncodeJSON honours the
	// "\x00order" key to preserve PHP's associative-array insertion order.
	obj := make(map[string]any)
	order := make([]string, 0, 5)
	add := func(key string, value any) {
		order = append(order, key)
		obj[key] = value
	}
	if hasID {
		add("id", id.toInterface())
	}
	// PHP copies $data['jsonrpc'] and $data['version'] verbatim into the
	// response, so a numeric version must stay numeric on the wire.
	if hasJSONRPC {
		add("jsonrpc", jsonrpc.toInterface())
	}
	if hasVersion {
		add("version", versionValue.toInterface())
	}
	if err != nil {
		code := errorCode(err)
		message := err.Error()
		add("error", map[string]any{
			"code": code, "message": message, "\x00order": []string{"code", "message"},
		})
	} else {
		add("result", result.toInterface())
		if version > 0 && version < 2 {
			add("error", nil)
		} else if version < 1 {
			add("error", map[string]any{
				"code": 0, "message": "success", "\x00order": []string{"code", "message"},
			})
		}
	}
	obj["\x00order"] = order
	b, _ := phpcompat.EncodeJSON(obj)
	return b
}

// jsonErrorBytes emits the entry script's returnError() shape: only the
// error member (no id/jsonrpc/version), matching PHP byte for byte.
func jsonErrorBytes(code int, message string) []byte {
	obj := map[string]any{
		"error": map[string]any{
			"code": code, "message": message, "\x00order": []string{"code", "message"},
		},
		"\x00order": []string{"error"},
	}
	b, _ := phpcompat.EncodeJSON(obj)
	return b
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
