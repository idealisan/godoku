package api

import (
	"fmt"
	"strings"

	"github.com/idealisan/godoku/internal/phpcompat"
)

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
