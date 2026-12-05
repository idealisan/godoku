package api

import (
	"fmt"
	"strings"

	"github.com/idealisan/godoku/internal/phpcompat"
)

// phpLegacyClassName is the class name PHP's ArgumentCountError uses for
// LegacyApiCore methods in the "Too few arguments" message.
const phpLegacyClassName = "dokuwiki\\Remote\\LegacyApiCore"

// phpCoreClassName is the class name for ApiCore methods.
const phpCoreClassName = "dokuwiki\\Remote\\ApiCore"

// tooFewArgsError builds the PHP ArgumentCountError message:
//
//	Too few arguments to function <class>::<method>(), N passed and exactly M expected
//	(or "at least M expected" when the method has optional parameters).
//
// Api::call() catches ArgumentCountError and rethrows it as a RemoteException
// with code -32602, so this message is what both RPC transports return.
func tooFewArgsError(method string, params []param, passed int) error {
	name := strings.TrimPrefix(method, "dokuwiki.")
	name = strings.TrimPrefix(name, "wiki.")
	name = strings.TrimPrefix(name, "core.")
	class := phpCoreClassName
	if strings.HasPrefix(method, "dokuwiki.") || strings.HasPrefix(method, "wiki.") {
		if _, ok := legacyMethodNames[method]; ok {
			class = phpLegacyClassName
			if phpName, ok := legacyPHPFunctionNames[method]; ok {
				name = phpName
			}
		}
	}
	minArgs := 0
	hasOptional := false
	for _, p := range params {
		if p.optional {
			hasOptional = true
		} else {
			minArgs++
		}
	}
	expect, count := "exactly", minArgs
	if hasOptional {
		expect = "at least"
	}
	msg := fmt.Sprintf("Too few arguments to function %s::%s(), %d passed and %s %d expected",
		class, name, passed, expect, count)
	return &RemoteError{Code: faultBadParams, Message: msg}
}

// legacyPHPFunctionNames maps registered legacy API names to the PHP method
// name that appears in ArgumentCountError messages (e.g. wiki.getPage ->
// legacyGetPage).
var legacyPHPFunctionNames = map[string]string{
	"dokuwiki.getVersion": "legacyGetVersion", "dokuwiki.login": "legacyLogin",
	"dokuwiki.logoff": "legacyLogoff", "dokuwiki.getPagelist": "legacyGetPagelist",
	"dokuwiki.search": "legacySearch", "dokuwiki.getTime": "legacyGetTime",
	"dokuwiki.setLocks": "legacySetLocks", "dokuwiki.getTitle": "legacyGetTitle",
	"dokuwiki.appendPage": "legacyAppendPage", "dokuwiki.createUser": "legacyCreateUser",
	"dokuwiki.deleteUsers": "legacyDeleteUsers",
	"wiki.getPage": "legacyGetPage", "wiki.getPageVersion": "legacyGetPageVersion",
	"wiki.getPageHTML": "legacyGetPageHTML", "wiki.getPageHTMLVersion": "legacyGetPageHTMLVersion",
	"wiki.getAllPages": "legacyGetAllPages", "wiki.getAttachments": "legacyGetAttachments",
	"wiki.getBackLinks": "legacyGetBackLinks", "wiki.getPageInfo": "legacyGetPageInfo",
	"wiki.getPageInfoVersion": "legacyGetPageInfoVersion", "wiki.getPageVersions": "legacyGetPageVersions",
	"wiki.putPage": "legacyPutPage", "wiki.listLinks": "legacyListLinks",
	"wiki.getRecentChanges": "legacyGetRecentChanges",
	"wiki.getRecentMediaChanges": "legacyGetRecentMediaChanges", "wiki.aclCheck": "legacyAclCheck",
	"wiki.putAttachment": "legacyPutAttachment", "wiki.deleteAttachment": "legacyDeleteAttachment",
	"wiki.getAttachment": "legacyGetAttachment", "wiki.getAttachmentInfo": "legacyGetAttachmentInfo",
	"dokuwiki.getXMLRPCAPIVersion": "legacyGetXMLRPCAPIVersion",
	"wiki.getRPCVersionSupported":  "legacyGetRPCVersionSupported",
}

// legacyMethodNames is the set of methods defined by LegacyApiCore. It decides
// which class name appears in the PHP reflection error message.
var legacyMethodNames = map[string]bool{
	"dokuwiki.getVersion": true, "dokuwiki.login": true, "dokuwiki.logoff": true,
	"dokuwiki.getPagelist": true, "dokuwiki.search": true, "dokuwiki.getTime": true,
	"dokuwiki.setLocks": true, "dokuwiki.getTitle": true, "dokuwiki.appendPage": true,
	"dokuwiki.createUser": true, "dokuwiki.deleteUsers": true,
	"wiki.getPage": true, "wiki.getPageVersion": true, "wiki.getPageHTML": true,
	"wiki.getPageHTMLVersion": true, "wiki.getAllPages": true,
	"wiki.getAttachments": true, "wiki.getBackLinks": true, "wiki.getPageInfo": true,
	"wiki.getPageInfoVersion": true, "wiki.getPageVersions": true, "wiki.putPage": true,
	"wiki.listLinks": true, "wiki.getRecentChanges": true,
	"wiki.getRecentMediaChanges": true, "wiki.aclCheck": true,
	"wiki.putAttachment": true, "wiki.deleteAttachment": true,
	"wiki.getAttachment": true, "wiki.getAttachmentInfo": true,
	"dokuwiki.getXMLRPCAPIVersion": true, "wiki.getRPCVersionSupported": true,
}

// param describes one documented parameter of a remote method. The names and
// defaults are taken from the PHP doc blocks via ApiCall::getDocs(), which is
// what ApiCall::namedArgsToPositional() uses for simplified JSON-RPC requests.
type param struct {
	name     string
	optional bool
	def      Value
}

func req(name string) param { return param{name: name} }

func opt(name string, def Value) param {
	return param{name: name, optional: true, def: def}
}

// namedArgsToPositional mirrors ApiCall::namedArgsToPositional(): walk the
// documented parameters in order; use the value when isset(), otherwise the
// documented default, otherwise fail with -32602 "Missing argument <name>".
// PHP's isset() treats JSON null as absent, so nil values are skipped here.
func namedArgsToPositional(params []param, named Value) ([]Value, error) {
	out := make([]Value, 0, len(params))
	for _, p := range params {
		v, ok := named.Get(p.name)
		if ok && v.kind != kindNil {
			out = append(out, v)
			continue
		}
		if p.optional {
			out = append(out, p.def)
			continue
		}
		return nil, &RemoteError{Code: faultBadParams, Message: fmt.Sprintf("Missing argument %s", p.name)}
	}
	return out, nil
}

// phpTrimRule mirrors auth_isMember's trim() on member list entries: PHP
// trim() strips ASCII whitespace including NUL.
func phpTrimRule(s string) string { return phpcompat.Trim(s) }

// cleanUser mirrors auth_isMember's default cleanUser (identity) plus the
// case folding used on case-insensitive backends. DokuWiki's default backend
// is case-insensitive, so lower-casing is the compatible default.
func cleanUser(s string) string { return strings.ToLower(phpcompat.Trim(s)) }

func cleanGroup(s string) string { return strings.ToLower(phpcompat.Trim(s)) }
