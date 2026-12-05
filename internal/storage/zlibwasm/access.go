package zlibwasm

// Memory exposes the WASM linear memory for the caller to set up the
// z_stream input/output buffers and read back deflate output. This is a
// generated zlib port; the exported Xdeflate* functions follow zlib's C API
// and operate on byte offsets into this memory.
func (m *Module) Memory() []byte { return m.memory }
