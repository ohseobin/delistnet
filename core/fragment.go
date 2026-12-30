package core

import (
	"bytes"
	"encoding/binary"
)

// sniOffset returns where the server name sits inside a TLS ClientHello
// record (header included), or ok=false if there is none.
func sniOffset(rec []byte) (start, length int, ok bool) {
	// record(5) + handshake(4) + version(2) + random(32)
	i := 43
	if len(rec) <= i || rec[0] != 22 || rec[5] != 1 {
		return 0, 0, false
	}
	skip := func(width int) bool {
		if i+width > len(rec) {
			return false
		}
		n := int(rec[i])
		if width == 2 {
			n = int(binary.BigEndian.Uint16(rec[i:]))
		}
		i += width + n
		return i <= len(rec)
	}
	// session id, cipher suites, compression methods
	if !skip(1) || !skip(2) || !skip(1) {
		return 0, 0, false
	}
	i += 2 // extensions length
	for i+4 <= len(rec) {
		typ := binary.BigEndian.Uint16(rec[i:])
		n := int(binary.BigEndian.Uint16(rec[i+2:]))
		i += 4
		if typ == 0 {
			// list length(2) + name type(1) + name length(2)
			if i+5 > len(rec) {
				return 0, 0, false
			}
			l := int(binary.BigEndian.Uint16(rec[i+3:]))
			if l == 0 || i+5+l > len(rec) {
				return 0, 0, false
			}
			return i + 5, l, true
		}
		i += n
	}
	return 0, 0, false
}

// Fragment rewrites one ClientHello record into two TLS records that cut the
// server name in half. ok is false when rec has no server name.
func Fragment(rec []byte) (first, second []byte, ok bool) {
	start, length, ok := sniOffset(rec)
	if !ok {
		return nil, nil, false
	}
	cut := start + length/2
	record := func(payload []byte) []byte {
		out := append(bytes.Clone(rec[:3]), byte(len(payload)>>8), byte(len(payload)))
		return append(out, payload...)
	}
	return record(rec[5:cut]), record(rec[cut:]), true
}
