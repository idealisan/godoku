package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// ServeHTTP routes a request to the appropriate RPC endpoint.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ctx := withServer(r.Context(), s)
	switch {
	case r.URL.Path == "/lib/exe/xmlrpc.php":
		s.serveXMLRPC(w, r.WithContext(ctx))
	case r.URL.Path == "/lib/exe/jsonrpc.php" || strings.HasPrefix(r.URL.Path, "/lib/exe/jsonrpc.php/"):
		s.serveJSONRPC(w, r.WithContext(ctx))
	default:
		http.NotFound(w, r)
	}
}

// serveXMLRPC implements /lib/exe/xmlrpc.php. The PHP endpoint always returns
// HTTP 200 with an XML body (including fault responses).
func (s *Server) serveXMLRPC(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/xml")
	if s.Config.RemoteCORS != "" {
		w.Header().Set("Access-Control-Allow-Origin", s.Config.RemoteCORS)
	}
	if !s.Config.Remote {
		io.WriteString(w, xmlFaultResponse(faultNotEnabled, "XML-RPC server not enabled"))
		return
	}
	ct := r.Header.Get("Content-Type")
	if i := strings.IndexByte(ct, ';'); i >= 0 {
		ct = ct[:i]
	}
	ct = strings.ToLower(strings.TrimSpace(ct))
	if ct != "text/xml" && ct != "application/xml" {
		io.WriteString(w, xmlFaultResponse(faultBadRequest, "XML-RPC server only accepts XML requests"))
		return
	}
	call, err := parseXMLCall(r.Body)
	if err != nil {
		if xe, ok := err.(*XMLRPCError); ok {
			io.WriteString(w, xmlFaultResponse(xe.Code, xe.Message))
		} else {
			io.WriteString(w, xmlFaultResponse(faultParseError, "parse error. not well formed"))
		}
		return
	}
	result, err := s.call(r.Context(), call.Method, call.Params)
	if err != nil {
		s.writeXMLRPCError(w, r, call.Method, err)
		return
	}
	io.WriteString(w, xmlSuccessResponse(result))
}

// writeXMLRPCError mirrors XmlRpcServer::call(): AccessDeniedException gets a
// special message that includes the method name; RemoteException keeps its
// own message and code.
func (s *Server) writeXMLRPCError(w http.ResponseWriter, r *http.Request, method string, err error) {
	if ae, ok := err.(*AccessDeniedError); ok {
		if r.Header.Get("REMOTE_USER") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, xmlFaultResponse(faultInternal,
				"server error. not authorized to call method "+method+"\n"+ae.Message))
			return
		}
		w.WriteHeader(http.StatusForbidden)
		io.WriteString(w, xmlFaultResponse(faultAccessDenied,
			"server error. forbidden to call method "+method+"\n"+ae.Message))
		return
	}
	code := faultInternal
	message := err.Error()
	if re, ok := err.(*RemoteError); ok {
		code = re.Code
		message = re.Message
	}
	io.WriteString(w, xmlFaultResponse(code, message))
}

// serveJSONRPC implements /lib/exe/jsonrpc.php.
func (s *Server) serveJSONRPC(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if s.Config.RemoteCORS != "" {
		w.Header().Set("Access-Control-Allow-Origin", s.Config.RemoteCORS)
	}
	fail := func(status int, code int, message string) {
		w.WriteHeader(status)
		var obj bytes.Buffer
		obj.WriteString(`{"error":{"code":`)
		obj.WriteString(intString(int64(code)))
		obj.WriteString(`,"message":`)
		m, _ := json.Marshal(message)
		obj.Write(m)
		obj.WriteString(`}}`)
		w.Write(obj.Bytes())
	}
	if !s.Config.Remote {
		fail(http.StatusNotFound, faultNotEnabled, "JSON-RPC server not enabled")
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		fail(http.StatusMethodNotAllowed, faultBadRequest, "JSON-RPC server only accepts POST requests")
		return
	}
	ct := r.Header.Get("Content-Type")
	if i := strings.IndexByte(ct, ';'); i >= 0 {
		ct = ct[:i]
	}
	if strings.ToLower(strings.TrimSpace(ct)) != "application/json" {
		fail(http.StatusUnsupportedMediaType, faultBadRequest, "JSON-RPC server only accepts application/json requests")
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		fail(http.StatusBadRequest, faultParseError, "JSON-RPC server only accepts valid JSON")
		return
	}
	var data Value
	if len(body) > 0 {
		if err := json.Unmarshal(body, &data); err != nil {
			fail(http.StatusBadRequest, faultParseError, "JSON-RPC server only accepts valid JSON")
			return
		}
	} else {
		data = Struct()
	}

	methodValue, hasMethod := data.Get("method")
	method := ""
	var params []Value
	version := 0.0
	var id Value
	hasID := false
	hasJSONRPC := false
	jsonrpc := ""
	hasVersion := false
	versionStr := ""
	if hasMethod {
		method = methodValue.phpString()
		version = 1
		if v, ok := data.Get("id"); ok {
			id = v
			hasID = true
		}
		if v, ok := data.Get("jsonrpc"); ok {
			jsonrpc = v.phpString()
			hasJSONRPC = true
			version = parseFloat(jsonrpc)
		}
		if v, ok := data.Get("version"); ok {
			versionStr = v.phpString()
			hasVersion = true
			version = parseFloat(versionStr)
		}
		if v, ok := data.Get("params"); ok {
			switch v.kind {
			case kindArray:
				params = v.list
			case kindStruct:
				params = []Value{v}
			default:
				params = []Value{v}
			}
		}
	} else {
		method = strings.TrimPrefix(r.URL.Path, "/lib/exe/jsonrpc.php")
		method = strings.Trim(method, "/")
		if v, ok := data.Get("params"); ok {
			params = v.list
		} else {
			params = data.objToValues()
		}
	}

	result, callErr := s.call(r.Context(), method, params)
	if callErr != nil {
		status := http.StatusBadRequest
		if ae, ok := callErr.(*AccessDeniedError); ok {
			if r.Header.Get("REMOTE_USER") == "" {
				status = http.StatusUnauthorized
				callErr = &RemoteError{Code: faultInternal, Message: "server error. not authorized to call method " + method + "\n" + ae.Message}
			} else {
				status = http.StatusForbidden
				callErr = &RemoteError{Code: faultAccessDenied, Message: "server error. forbidden to call method " + method + "\n" + ae.Message}
			}
		}
		w.WriteHeader(status)
		// PHP's JsonRpcServer::serve() rethrows the exception; the entry
		// script catches it and calls returnError(), which emits only the
		// "error" member (no id/jsonrpc/version).
		w.Write(jsonResponseBytes(0, Nil(), false, false, "", false, "", Nil(), callErr))
		return
	}
	w.Write(jsonResponseBytes(version, id, hasID, hasJSONRPC, jsonrpc, hasVersion, versionStr, result, nil))
}

func parseFloat(s string) float64 {
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return f
}

// objToValues converts a struct's values to a positional list for simplified
// (version 0) requests with named arguments.
func (v Value) objToValues() []Value {
	if v.kind != kindStruct {
		return nil
	}
	out := make([]Value, 0, len(v.obj))
	for _, m := range v.obj {
		out = append(out, m.Value)
	}
	return out
}
