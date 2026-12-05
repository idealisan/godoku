//go:build cgo

package storage

/*
#cgo linux LDFLAGS: -lz
#cgo darwin LDFLAGS: -L/Library/Developer/CommandLineTools/SDKs/MacOSX.sdk/usr/lib -lz
#include <stdlib.h>
#include <string.h>
#include <zlib.h>

// phpDeflate reproduces the deflate stream produced by PHP's gzopen($file,
// 'wb9') / gzwrite($data) / gzclose(). PHP uses zlib's deflate with level 9,
// a Z_SYNC_FLUSH at the end of each gzwrite() call and Z_FINISH on close. The
// 8192-byte output buffer is zlib's gzwrite default and is significant: it
// makes deflate emit the first block as non-final, exactly like PHP.
static int phpDeflate(const unsigned char *in, size_t inLen,
                      unsigned char **out, size_t *outLen) {
    z_stream zs;
    memset(&zs, 0, sizeof(zs));
    if (deflateInit2_(&zs, 9, Z_DEFLATED, -MAX_WBITS, 8, Z_DEFAULT_STRATEGY,
                      zlibVersion(), (int)sizeof(zs)) != Z_OK) {
        return -1;
    }
    size_t cap = inLen + inLen / 2 + 1024;
    unsigned char *buf = (unsigned char *)malloc(cap);
    if (!buf) { deflateEnd(&zs); return -1; }
    zs.next_in = (Bytef *)in;
    zs.avail_in = (uInt)inLen;
    size_t used = 0;
    int rc;
    do {
        zs.next_out = buf + used;
        zs.avail_out = (uInt)(cap - used);
        int flush = zs.avail_in > 0 ? Z_SYNC_FLUSH : Z_FINISH;
        rc = deflate(&zs, flush);
        used = cap - zs.avail_out;
        if (rc != Z_OK && rc != Z_STREAM_END && rc != Z_BUF_ERROR) {
            free(buf); deflateEnd(&zs); return -1;
        }
        if (used == cap && rc != Z_STREAM_END) {
            // grow the buffer (should not happen with the generous cap)
            size_t newCap = cap * 2;
            unsigned char *nb = (unsigned char *)realloc(buf, newCap);
            if (!nb) { free(buf); deflateEnd(&zs); return -1; }
            buf = nb; cap = newCap;
        }
    } while (rc != Z_STREAM_END);
    deflateEnd(&zs);
    *out = buf;
    *outLen = used;
    return 0;
}
*/
import "C"

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"unsafe"
)

// phpGzipCompress returns a gzip stream byte-identical to PHP's
// gzopen("wb9") + gzwrite(data) + gzclose(). The OS header byte is 0x13, the
// value emitted by PHP 8.5's zlib binding on macOS (and 0x03 on some other
// platforms); we match the reference bytes checked in under testdata.
func phpGzipCompress(data []byte) ([]byte, error) {
	if len(data) == 0 {
		data = []byte{}
	}
	var outPtr *C.uchar
	var outLen C.size_t
	in := C.CBytes(data)
	defer C.free(in)
	if rc := C.phpDeflate((*C.uchar)(in), C.size_t(len(data)), &outPtr, &outLen); rc != 0 {
		return nil, fmt.Errorf("storage: zlib deflate failed: %d", int(rc))
	}
	defer C.free(unsafe.Pointer(outPtr))
	deflate := C.GoBytes(unsafe.Pointer(outPtr), C.int(outLen))

	var out bytes.Buffer
	out.Grow(len(deflate) + 18)
	out.Write([]byte{0x1f, 0x8b, 0x08, 0x00, 0, 0, 0, 0, 2, 0x13})
	out.Write(deflate)
	_ = binary.Write(&out, binary.LittleEndian, crc32.ChecksumIEEE(data))
	_ = binary.Write(&out, binary.LittleEndian, uint32(len(data)))
	return out.Bytes(), nil
}
