package adapters

import "github.com/idealisan/godoku/internal/wiki"

// WebStore is retained as a deprecated alias for callers that used the old
// narrow web.PageStore adapter. The web handler now accepts wiki.Store
// directly, so new code should pass the store implementation as-is.
//
// Deprecated: pass your wiki.Store directly to web.Config.Store.
type WebStore = wiki.Store
