package api

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/idealisan/godoku/internal/wiki"
)

// defaultPageTemplate is the content DokuWiki returns from pageTemplate() when
// no _template.txt / __template.txt is configured. The PHP sources ship an
// empty lib/tpl/dokuwiki/_template.txt in a default install, so an absent
// template yields an empty string.
const defaultPageTemplate = ""

// pageTemplate mirrors DokuWiki's pageTemplate($id) (inc/common.php): resolve
// the namespace template, then run parsePageTemplate() placeholder
// substitutions. A Store without a data directory has no template files and
// returns the default (empty) template.
func pageTemplate(ctx context.Context, s *Server, id wiki.PageID, p wiki.Principal) string {
	dataDir := ""
	if store, ok := s.Store.(interface{ DataDir() string }); ok {
		dataDir = store.DataDir()
	}
	if dataDir == "" {
		return defaultPageTemplate
	}
	cleaned := string(id)
	if cleaned == "" {
		return defaultPageTemplate
	}
	// The page's directory is data/pages/<namespace>. _template.txt is local
	// to that namespace; __template.txt is searched upwards from there.
	rel := strings.ReplaceAll(cleaned, ":", string(filepath.Separator))
	path := filepath.Join(dataDir, "pages", filepath.Dir(rel))
	tplFile := ""
	if b, err := os.ReadFile(filepath.Join(path, "_template.txt")); err == nil {
		tplFile = filepath.Join(path, "_template.txt")
		_ = b
	} else {
		pagesDir := filepath.Join(dataDir, "pages")
		for {
			candidate := filepath.Join(path, "__template.txt")
			if _, err := os.Stat(candidate); err == nil {
				tplFile = candidate
				break
			}
			if path == pagesDir || !strings.HasPrefix(path, pagesDir+string(filepath.Separator)) {
				break
			}
			path = filepath.Dir(path)
		}
	}
	if tplFile == "" {
		return defaultPageTemplate
	}
	data, err := os.ReadFile(tplFile)
	if err != nil {
		return defaultPageTemplate
	}
	tpl := string(data)
	file := noNS(cleaned)
	page := strings.ReplaceAll(file, "_", " ")
	ns := getNS(cleaned)
	curNS := curNS(cleaned)
	user := p.User
	name, mail := p.Name, p.Mail
	if s.Auth != nil {
		if info, ok := s.Auth.UserInfo(ctx, user); ok {
			if name == "" {
				name = info.Name
			}
			if mail == "" {
				mail = info.Mail
			}
		}
	}
	date := s.Config.Created
	_ = date // placeholder %.* patterns use the configured date format below.
	replacements := []string{
		"@ID@", cleaned,
		"@NS@", ns,
		"@CURNS@", curNS,
		"@!CURNS@", upperFirst(curNS),
		"@!!CURNS@", upperWords(curNS),
		"@!CURNS!@", strings.ToUpper(curNS),
		"@FILE@", file,
		"@!FILE@", upperFirst(file),
		"@!FILE!@", strings.ToUpper(file),
		"@PAGE@", page,
		"@!PAGE@", upperFirst(page),
		"@!!PAGE@", upperWords(page),
		"@!PAGE!@", strings.ToUpper(page),
		"@USER@", user,
		"@NAME@", name,
		"@MAIL@", mail,
		"@DATE@", time.Unix(currentUnix(), 0).Format("2006-01-02 15:04"),
	}
	return strings.NewReplacer(replacements...).Replace(tpl)
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	r[0] = []rune(strings.ToUpper(string(r[0])))[0]
	return string(r)
}

func upperWords(s string) string {
	parts := strings.Split(s, " ")
	for i, p := range parts {
		parts[i] = upperFirst(p)
	}
	return strings.Join(parts, " ")
}

func noNS(id string) string {
	if i := strings.LastIndex(id, ":"); i >= 0 {
		return id[i+1:]
	}
	return id
}

func getNS(id string) string {
	if i := strings.LastIndex(id, ":"); i >= 0 {
		return id[:i]
	}
	return ""
}

func curNS(id string) string {
	ns := getNS(id)
	if i := strings.LastIndex(ns, ":"); i >= 0 {
		return ns[i+1:]
	}
	return ns
}
