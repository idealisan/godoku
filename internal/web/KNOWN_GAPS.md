# Known gaps in the web/UI layer

This package renders DokuWiki's `do=show` page view with the default
`dokuwiki` template. Three golden fixtures captured from the PHP reference
(`php -S … -t dokuwiki-reference index.php`) are compared byte-for-byte:

- `testdata/welcome.html` — `wiki:welcome`
- `testdata/syntax.html` — `wiki:syntax`
- `testdata/missing.html` — `no:such:page`

## What is byte-compatible

With the volatile fields below normalized, the full HTML document matches the
PHP reference exactly for all three fixtures:

- doctype, `<html lang/dir/class>`, `<head>` meta/link/script tag order
- `#dokuwiki__site` / `#dokuwiki__top` class strings (including the exact
  trailing spaces for existing vs. missing pages)
- header (logo, search form, site tools, breadcrumbs), content wrapper,
  `<div class="page group">`, `docInfo`, page tools with inline SVG icons,
  footer, and the indexer web bug / screen-mode elements
- all whitespace, including PHP template's significant indentation

The test `fragmentRenderer` feeds the golden *wiki body fragment* back into
the template, so the markup-to-XHTML conversion itself is **not** tested here;
that belongs to the parser/renderer agent. The template places the fragment
verbatim, exactly as `tpl_content()` does.

## Volatile fields normalized by `NormalizeHTML`

`NormalizeHTML` in `normalize.go` replaces these fields with placeholders:

| Field | Why it varies | Placeholder |
|---|---|---|
| `tseed=…` (CSS/JS URLs) | MD5 of config file mtimes and `$updateVersion`; changes with checkout time | `<TSEED>` |
| `taskrunner.php?id=…&<timestamp>` | `time()` at request time | `<TIME>` |
| section-edit `name="rev" value="…"` | page modification timestamp | `<REV>` |
| `<time datetime="…">` and the visible date | page modification timestamp | `<DATETIME>` / `<DATE>` |
| canonical URL | depends on the HTTP `Host` header | `<CANONICAL>` |
| editor name in `docInfo` | external edits use the client IP | `<EDITOR>` |

Breadcrumbs are session state in PHP. The golden fixtures were captured with
a fresh cookie jar (one page per session), so each trace contains only the
current page. The handler currently emits that same single-crumb trace;
multi-page breadcrumb sessions are not implemented.

## Not implemented / known divergences

1. **Actions other than `show`** (`do=edit`, `do=search`, `do=recent`, …)
   return HTTP 501. The PHP dispatcher (`act_dispatch`) is out of scope.
2. **Wiki markup rendering** — `PageRenderer` is an interface; no parser is
   implemented here. The body fragment is supplied by the caller.
3. **`useheading`, ACL, login/user tools, plugins, sidebar** — assumed
   default config (`useacl=0`, no plugins, no sidebar page). A real sidebar
   page would add `showSidebar hasSidebar` classes and an `<aside>` block.
4. **Section edit buttons** — emitted as part of the renderer body fragment;
   the template does not generate them.
5. **Static asset passthrough** — `AssetsDir` is configurable and defaults to
   a small embedded set (favicon, apple-touch-icon, logo). A production
   deployment must point it at a full DokuWiki `lib/` tree; the PHP
   `lib/exe/css.php`, `js.php`, `jquery.php` generators are not implemented.
6. **Canonical URL / base URL** — the handler hardcodes PHP's local test
   server host (`http://127.0.0.1:8899`) for the canonical link to match the
   golden fixture. A production implementation must derive this from the
   request and `conf['baseurl']`.
7. **HTTP status for missing pages** — PHP returns 200 unless `send404` is
   enabled (default 0); the handler matches that default.
8. **Cookies / sessions / `sectok`** — no session handling; edit forms would
   need a CSRF token, which is normalized away in the golden comparison.
9. **Clean URL form** — `/<namespace>/<page>` maps slashes to colons. PHP's
   built-in router uses the raw path as the ID, while `.htaccess` rewriting
   uses colons; the conventional colon form is implemented here.
