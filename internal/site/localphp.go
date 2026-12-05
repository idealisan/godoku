package site

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// LoadLocalPHP overlays the scalar $conf assignments in a PHP conf/local.php
// file onto c. PHP re-includes local.php on every request, so this is the
// piece the Go server needs to re-apply when the installer writes the file.
//
// Only the simple scalar assignments DokuWiki itself writes are understood:
// single/double quoted strings (with PHP's quote/backslash escapes), numbers
// and booleans. Arrays and expressions are skipped instead of failing the
// whole file, so an unfamiliar option never blocks a reload.
func (c *Config) LoadLocalPHP(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("site: read %s: %w", path, err)
	}
	s := string(data)
	for i := 0; i < len(s); {
		rel := strings.Index(s[i:], "$conf[")
		if rel < 0 {
			break
		}
		p := skipPHPSpace(s, i+rel+len("$conf["))
		if p >= len(s) {
			break
		}
		quote := s[p]
		if quote != '\'' && quote != '"' {
			i = skipPHPStatement(s, p)
			continue
		}
		key, next, ok := readPHPQuoted(s, p+1, quote)
		if !ok {
			i = skipPHPStatement(s, p)
			continue
		}
		p = skipPHPSpace(s, next)
		if p >= len(s) || s[p] != ']' {
			i = skipPHPStatement(s, next)
			continue
		}
		p = skipPHPSpace(s, p+1)
		if p >= len(s) || s[p] != '=' {
			i = skipPHPStatement(s, p)
			continue
		}
		p = skipPHPSpace(s, p+1)
		value, next, ok := readPHPValue(s, p)
		if ok {
			c.applyLocalPHP(key, value)
		}
		i = skipPHPStatement(s, next)
	}
	return nil
}

func skipPHPSpace(s string, i int) int {
	for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r') {
		i++
	}
	return i
}

// skipPHPStatement advances past the next ';'. Malformed input may consume
// the rest of the file, which is safe: there are no more assignments to find.
func skipPHPStatement(s string, i int) int {
	if j := strings.IndexByte(s[i:], ';'); j >= 0 {
		return i + j + 1
	}
	return len(s)
}

// readPHPQuoted reads a PHP string starting after the opening quote. In PHP
// single-quoted strings only \\ and \' are escapes; every other backslash is
// a literal character.
func readPHPQuoted(s string, i int, quote byte) (string, int, bool) {
	var b strings.Builder
	for i < len(s) {
		ch := s[i]
		if ch == quote {
			return b.String(), i + 1, true
		}
		if ch == '\\' && i+1 < len(s) {
			next := s[i+1]
			if quote == '\'' {
				if next == '\\' || next == '\'' {
					b.WriteByte(next)
				} else {
					b.WriteByte('\\')
					b.WriteByte(next)
				}
				i += 2
				continue
			}
			switch next {
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			case '\\', '"', '\'', '$':
				b.WriteByte(next)
			default:
				b.WriteByte('\\')
				b.WriteByte(next)
			}
			i += 2
			continue
		}
		b.WriteByte(ch)
		i++
	}
	return "", i, false
}

// readPHPValue reads a scalar expression at i: a quoted string, true/false,
// a number, or an unsupported token (which the caller skips).
func readPHPValue(s string, i int) (any, int, bool) {
	if i >= len(s) {
		return nil, i, false
	}
	if quote := s[i]; quote == '\'' || quote == '"' {
		v, next, ok := readPHPQuoted(s, i+1, quote)
		return v, next, ok
	}
	end := i
	for end < len(s) && s[end] != ';' && s[end] != '\n' && s[end] != '\r' {
		end++
	}
	tok := strings.TrimSpace(s[i:end])
	switch strings.ToLower(tok) {
	case "true":
		return true, end, true
	case "false":
		return false, end, true
	case "null":
		return "", end, true
	}
	if n, err := strconv.ParseInt(tok, 10, 64); err == nil {
		return int(n), end, true
	}
	if f, err := strconv.ParseFloat(tok, 64); err == nil {
		return f, end, true
	}
	return nil, end, false
}

func phpString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case bool:
		if x {
			return "1"
		}
		return "0"
	case int:
		return strconv.Itoa(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return ""
}

func phpBool(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		switch strings.ToLower(strings.TrimSpace(x)) {
		case "", "0", "false", "off", "no":
			return false
		}
		return true
	case int:
		return x != 0
	case float64:
		return x != 0
	}
	return false
}

func phpInt(v any) (int, bool) {
	switch x := v.(type) {
	case int:
		return x, true
	case float64:
		return int(x), true
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(x))
		return n, err == nil
	}
	return 0, false
}

// applyLocalPHP maps the keys the installer writes (plus the closely related
// scalar options) onto Config. Process-level settings such as the data
// directory, salt, base URL and clock are deliberately untouched.
func (c *Config) applyLocalPHP(key string, value any) {
	switch key {
	case "title":
		c.Title = phpString(value)
	case "lang":
		c.Lang = phpString(value)
	case "license":
		c.License = phpString(value)
	case "template":
		c.Template = phpString(value)
	case "start":
		if s := phpString(value); s != "" {
			c.StartPage = s
		}
	case "useacl":
		c.UseACL = phpBool(value)
	case "superuser":
		c.Superuser = phpString(value)
	case "manager":
		c.Manager = phpString(value)
	case "disableactions":
		c.DisableActions = phpString(value)
	case "remote":
		c.Remote = phpBool(value)
	case "remoteuser":
		c.RemoteUser = phpString(value)
	case "recent":
		if n, ok := phpInt(value); ok {
			c.Recent = n
		}
	case "useheading":
		c.UseHeading = phpBool(value)
	case "sitemap":
		if n, ok := phpInt(value); ok {
			c.Sitemap = n
		}
	case "rememberme":
		c.RememberMe = phpBool(value)
	}
}
