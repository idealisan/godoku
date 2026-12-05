//go:build !cgo

package storage

import (
	"bytes"
	"compress/gzip"
	"fmt"
)

// phpGzipCompress falls back to Go's gzip writer when cgo is unavailable.
// The stream is valid gzip but may not be byte-identical to PHP's zlib
// output; the cgo implementation is used when the toolchain supports it.
func phpGzipCompress(data []byte) ([]byte, error) {
	var buf bytes.Buffer
	w, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return nil, fmt.Errorf("storage: gzip writer: %w", err)
	}
	if _, err := w.Write(data); err != nil {
		return nil, fmt.Errorf("storage: gzip write: %w", err)
	}
	if err := w.Close(); err != nil {
		return nil, fmt.Errorf("storage: gzip close: %w", err)
	}
	return buf.Bytes(), nil
}
