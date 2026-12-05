//go:build !cgo

package storage

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"sync"

	"github.com/idealisan/godoku/internal/storage/zlibwasm"
)

// zlib constants from zlib.h.
const (
	zSyncFlush = 2
	zFinish    = 4
	zOK        = 0
	zStreamEnd = 1
)

// zlibModulePool reuses the WASM zlib instances. Each instance carries a
// large linear-memory buffer, so pooling avoids allocating one per attic
// write.
var zlibModulePool = sync.Pool{New: func() any { return zlibwasm.New() }}

// phpGzipCompress returns a gzip stream byte-identical to PHP's
// gzopen("wb9") + gzwrite(data) + gzclose(). It drives a pure-Go port of
// zlib with the same parameters as the cgo implementation: level 9,
// raw deflate (-MAX_WBITS), one Z_SYNC_FLUSH after the data (as gzwrite
// does) and Z_FINISH on close. The gzip header is fixed to the PHP 8.5
// reference bytes, including OS 0x13.
func phpGzipCompress(data []byte) ([]byte, error) {
	m := zlibModulePool.Get().(*zlibwasm.Module)
	defer zlibModulePool.Put(m)

	// Xmalloc can grow the WASM linear memory and replace its backing
	// slice, so always re-read Memory() before touching it. z_stream is
	// 56 bytes in this 32-bit WASM build.
	const strmSize = 56
	strm := m.Xmalloc(strmSize)
	if strm == 0 {
		return nil, fmt.Errorf("storage: zlib malloc stream: out of memory")
	}
	defer m.Xfree(strm)
	clear(m.Memory()[strm : strm+strmSize])

	version := "1.3.2.1-motley\x00"
	verPtr := m.Xmalloc(int32(len(version)))
	if verPtr == 0 {
		return nil, fmt.Errorf("storage: zlib malloc version: out of memory")
	}
	defer m.Xfree(verPtr)
	copy(m.Memory()[verPtr:], version)

	// deflateInit2_(strm, level=9, method=Z_DEFLATED, windowBits=-MAX_WBITS,
	// memLevel=8, strategy=Z_DEFAULT_STRATEGY, version, sizeof(z_stream)).
	if rc := m.XdeflateInit2_(strm, 9, 8, -15, 8, 0, verPtr, strmSize); rc != zOK {
		return nil, fmt.Errorf("storage: zlib deflateInit2: %d", int(rc))
	}
	defer m.XdeflateEnd(strm)

	// gzwrite() presents the whole payload to deflate with Z_SYNC_FLUSH;
	// gzclose() then calls deflate with Z_FINISH.
	inPtr := int32(0)
	if len(data) > 0 {
		inPtr = m.Xmalloc(int32(len(data)))
		if inPtr == 0 {
			return nil, fmt.Errorf("storage: zlib malloc input: out of memory")
		}
		defer m.Xfree(inPtr)
		copy(m.Memory()[inPtr:], data)
	}
	outCap := int32(len(data)/2 + len(data) + 4096)
	if outCap < 4096 {
		outCap = 4096
	}
	outPtr := m.Xmalloc(outCap)
	if outPtr == 0 {
		return nil, fmt.Errorf("storage: zlib malloc output: out of memory")
	}
	defer m.Xfree(outPtr)

	mem := m.Memory()
	binary.LittleEndian.PutUint32(mem[strm:], uint32(inPtr))
	binary.LittleEndian.PutUint32(mem[strm+4:], uint32(len(data)))
	binary.LittleEndian.PutUint32(mem[strm+12:], uint32(outPtr))
	binary.LittleEndian.PutUint32(mem[strm+16:], uint32(outCap))

	rc := m.Xdeflate(strm, zSyncFlush)
	if rc != zOK {
		return nil, fmt.Errorf("storage: zlib sync flush: %d", int(rc))
	}
	mem = m.Memory()
	used := outCap - int32(binary.LittleEndian.Uint32(mem[strm+16:]))
	binary.LittleEndian.PutUint32(mem[strm+12:], uint32(outPtr+used))
	binary.LittleEndian.PutUint32(mem[strm+16:], uint32(outCap-used))

	rc = m.Xdeflate(strm, zFinish)
	if rc != zStreamEnd {
		return nil, fmt.Errorf("storage: zlib finish: %d", int(rc))
	}
	mem = m.Memory()
	used += outCap - used - int32(binary.LittleEndian.Uint32(mem[strm+16:]))

	deflate := make([]byte, used)
	copy(deflate, mem[outPtr:outPtr+used])

	var out bytes.Buffer
	out.Grow(len(deflate) + 18)
	out.Write([]byte{0x1f, 0x8b, 0x08, 0x00, 0, 0, 0, 0, 2, 0x13})
	out.Write(deflate)
	_ = binary.Write(&out, binary.LittleEndian, crc32.ChecksumIEEE(data))
	_ = binary.Write(&out, binary.LittleEndian, uint32(len(data)))
	return out.Bytes(), nil
}
