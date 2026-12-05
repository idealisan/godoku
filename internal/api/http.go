package api

import (
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/idealisan/godoku/internal/auth"
	"github.com/idealisan/godoku/internal/phpcompat"
)

// ServeHTTP routes a request to the appropriate RPC endpoint.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ctx := withServer(r.Context(), s)
	user, present := userFromRequest(r)
	ctx = withRequest(ctx, user, present)
	if s.Auth != nil {
		// F11: use the same principal source as the rest of the application.
		// RestorePrincipalFromRequest decrypts the DokuWiki auth cookie (and
		// falls back to the REMOTE_USER header), so API and web layer agree
		// on who is logged in and which groups they belong to.
		ctx = auth.WithPrincipal(ctx, s.Auth.RestorePrincipalFromRequest(r))
		ctx = auth.WithHTTPContext(ctx, w, r)
	}
	switch {
	case r.URL.Path == "/lib/exe/xmlrpc.php":
		s.serveXMLRPC(w, r.WithContext(ctx))
	case r.URL.Path == "/lib/exe/jsonrpc.php" || strings.HasPrefix(r.URL.Path, "/lib/exe/jsonrpc.php/"):
		s.serveJSONRPC(w, r.WithContext(ctx))
	default:
		http.NotFound(w, r)
	}
}

// userFromRequest mirrors $INPUT->server->str('REMOTE_USER') and the presence
// check used by JsonRpcServer::call(). PHP treats an empty string as present
// when the header exists, so we track presence separately from the value.
func userFromRequest(r *http.Request) (string, bool) {
	v, ok := r.Header[http.CanonicalHeaderKey("REMOTE_USER")]
	if !ok {
		return "", false
	}
	if len(v) == 0 {
		return "", true
	}
	return v[0], true
}

// writeRPCResponse emits PHP's standard HTTP headers (Connection, Date and
// Content-Length) and the body. PHP's IXR::output() sets these explicitly.
func writeRPCResponse(w http.ResponseWriter, r *http.Request, status int, contentType string, body []byte) {
	// All headers must be set before WriteHeader: Go snapshots them when the
	// status line is written, so setting them afterwards silently drops them.
	w.Header().Set("Connection", "close")
	// PHP's default_charset appends ";charset=UTF-8" to text/* responses.
	// Go canonicalises the field name to "Content-Type" on the wire; PHP
	// sends "Content-type" (the HTTP field name is case-insensitive).
	if strings.HasPrefix(contentType, "text/") && !strings.Contains(contentType, ";") {
		contentType += ";charset=UTF-8"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Date", currentHTTPTime())
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	if status != 0 {
		w.WriteHeader(status)
	}
	_, _ = w.Write(body)
}

// PHP's IXR\Server\Server::output() uses date('r'), which produces an RFC 2822
// date with a numeric zone ("+0000") rather than Go's "GMT" spelling.
func currentHTTPTime() string {
	return timeNow().UTC().Format("Mon, 02 Jan 2006 15:04:05 -0700")
}

// serveXMLRPC implements /lib/exe/xmlrpc.php. The PHP endpoint always returns
// HTTP 200 with an XML body (including fault responses).
func (s *Server) serveXMLRPC(w http.ResponseWriter, r *http.Request) {
	if s.Config.RemoteCORS != "" {
		w.Header().Set("Access-Control-Allow-Origin", s.Config.RemoteCORS)
	}
	if !s.Config.Remote {
		body := []byte(xmlFaultResponse(faultNotEnabled, "XML-RPC server not enabled"))
		writeRPCResponse(w, r, http.StatusOK, "text/xml", body)
		return
	}
	ct := r.Header.Get("Content-Type")
	if i := strings.IndexByte(ct, ';'); i >= 0 {
		ct = ct[:i]
	}
	// PHP's XmlRpcServer::serve() only does explode(';') + strtolower(),
	// without trimming whitespace.
	ct = strings.ToLower(ct)
	if ct != "text/xml" && ct != "application/xml" {
		body := []byte(xmlFaultResponse(faultBadRequest, "XML-RPC server only accepts XML requests"))
		writeRPCResponse(w, r, http.StatusOK, "text/xml", body)
		return
	}
	// IXR\Server\Server::serve() rejects non-POST requests after the
	// content-type check. The entry script turns the ServerException into a
	// fault with code 1 (0 is reserved for success).
	if r.Method != http.MethodPost {
		body := []byte(xmlFaultResponse(1, "XML-RPC server accepts POST requests only."))
		writeRPCResponse(w, r, http.StatusOK, "text/xml", body)
		return
	}
	call, err := parseXMLCall(r.Body)
	if err != nil {
		if xe, ok := err.(*XMLRPCError); ok {
			body := []byte(xmlFaultResponse(xe.Code, xe.Message))
			writeRPCResponse(w, r, http.StatusOK, "text/xml", body)
			return
		}
		body := []byte(xmlFaultResponse(faultParseError, "parse error. not well formed"))
		writeRPCResponse(w, r, http.StatusOK, "text/xml", body)
		return
	}
	result, err := s.call(r.Context(), call.Method, call.Params)
	if err != nil {
		status, code, message := s.xmlError(r, call.Method, err)
		body := []byte(xmlFaultResponse(code, message))
		writeRPCResponse(w, r, status, "text/xml", body)
		return
	}
	body := []byte(xmlSuccessResponse(result))
	writeRPCResponse(w, r, http.StatusOK, "text/xml", body)
}

// writeXMLRPCError is kept for callers that need the error tuple without a
// ResponseWriter; the HTTP handler uses xmlError directly.
func (s *Server) writeXMLRPCError(w http.ResponseWriter, r *http.Request, method string, err error) {
	status, code, message := s.xmlError(r, method, err)
	body := []byte(xmlFaultResponse(code, message))
	writeRPCResponse(w, r, status, "text/xml", body)
}

func (s *Server) xmlError(r *http.Request, method string, err error) (int, int, string) {
	if ae, ok := err.(*AccessDeniedError); ok {
		_, present := userFromRequest(r)
		if !present {
			return http.StatusUnauthorized, faultInternal,
				"server error. not authorized to call method " + method + "\n" + ae.Message
		}
		return http.StatusForbidden, faultAccessDenied,
			"server error. forbidden to call method " + method + "\n" + ae.Message
	}
	if re, ok := err.(*RemoteError); ok {
		return http.StatusOK, re.Code, re.Message
	}
	return http.StatusOK, faultInternal, err.Error()
}

// serveJSONRPC implements /lib/exe/jsonrpc.php.
func (s *Server) serveJSONRPC(w http.ResponseWriter, r *http.Request) {
	if s.Config.RemoteCORS != "" {
		w.Header().Set("Access-Control-Allow-Origin", s.Config.RemoteCORS)
	}
	// PHP's JsonRpcServer::serve() throws before anything is written; the
	// entry script catches it and emits only the error object.
	fail := func(status int, code int, message string) {
		body := jsonErrorBytes(code, message)
		writeRPCResponse(w, r, status, "application/json", body)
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
	if strings.ToLower(ct) != "application/json" {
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
		if err := jsonUnmarshal(body, &data); err != nil {
			fail(http.StatusBadRequest, faultParseError, "JSON-RPC server only accepts valid JSON")
			return
		}
	} else {
		data = Struct()
	}

	methodName, hasMethod := data.Get("method")
	method := ""
	var params []Value
	namedParams := false
	version := 0.0
	var id Value
	hasID := false
	hasJSONRPC := false
	var jsonrpc Value
	hasVersion := false
	var versionValue Value
	// PHP uses isset(): null values are treated as absent.
	if hasMethod && methodValueIsSet(methodName) {
		method = methodName.phpString()
		version = 1
		if v, ok := data.Get("id"); ok && v.kind != kindNil {
			id = v
			hasID = true
		}
		if v, ok := data.Get("jsonrpc"); ok && v.kind != kindNil {
			jsonrpc = v
			hasJSONRPC = true
			version = parseFloat(v.phpString())
		}
		if v, ok := data.Get("version"); ok && v.kind != kindNil {
			versionValue = v
			hasVersion = true
			version = parseFloat(v.phpString())
		}
		if v, ok := data.Get("params"); ok && v.kind != kindNil {
			switch v.kind {
			case kindArray:
				params = v.list
			case kindStruct:
				params = []Value{v}
				namedParams = true
			default:
				params = []Value{v}
			}
		}
	} else {
		method = strings.TrimPrefix(r.URL.Path, "/lib/exe/jsonrpc.php")
		method = strings.Trim(method, "/")
		// PHP's simplified form passes the entire decoded request body as
		// the argument list: a JSON array is positional, a JSON object is
		// a named argument set. It never unwraps a "params" member here.
		if data.kind == kindArray {
			params = data.list
		} else {
			params = []Value{data}
			namedParams = data.kind == kindStruct
		}
	}

	var namedErr error
	// PHP's ApiCall::__invoke() treats the whole argument list as named only
	// when array_is_list($args) is false. For JSON-RPC that means `params`
	// itself is a JSON object; an array containing a single struct is still a
	// positional argument list. Track the shape here rather than guessing from
	// the decoded values.
	if len(params) == 1 && params[0].kind == kindStruct && namedParams {
		if m, ok := lookupMethod(method); ok && len(m.params) > 0 {
			positional, err := namedArgsToPositional(m.params, params[0])
			if err != nil {
				namedErr = err
			} else {
				params = positional
			}
		}
	}

	var result Value
	var callErr error
	if namedErr != nil {
		callErr = namedErr
	} else {
		result, callErr = s.call(r.Context(), method, params)
	}
	if callErr != nil {
		status := http.StatusBadRequest
		if ae, ok := callErr.(*AccessDeniedError); ok {
			_, present := userFromRequest(r)
			if !present {
				status = http.StatusUnauthorized
				callErr = &RemoteError{Code: faultInternal,
					Message: "server error. not authorized to call method " + method + "\n" + ae.Message}
			} else {
				status = http.StatusForbidden
				callErr = &RemoteError{Code: faultAccessDenied,
					Message: "server error. forbidden to call method " + method + "\n" + ae.Message}
			}
		}
		fail(status, errorCode(callErr), callErr.Error())
		return
	}
	body = jsonResponseBytes(version, id, hasID, hasJSONRPC, jsonrpc, hasVersion, versionValue, result, nil)
	writeRPCResponse(w, r, http.StatusOK, "application/json", body)
}

func methodValueIsSet(v Value) bool { return v.kind != kindNil }

func errorCode(err error) int {
	if ae, ok := err.(*AccessDeniedError); ok {
		return ae.Code
	}
	if re, ok := err.(*RemoteError); ok {
		return re.Code
	}
	return faultInternal
}

func parseFloat(s string) float64 {
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return f
}

// phpJSONEncode is the single JSON encoder used by the API, matching PHP's
// json_encode escaping ("/" escaped as "\/", ">" and "&" left untouched).
func phpJSONEncode(v Value) ([]byte, error) {
	return phpcompat.EncodeJSON(v.toInterface())
}
