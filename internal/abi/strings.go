package abi

import (
	"errors"
	"strings"
	"unsafe"
)

// CString converts a Go string into a NUL-terminated byte slice suitable for
// passing as a borrowed const char* argument. It rejects interior NUL bytes.
func CString(s string) ([]byte, error) {
	if strings.IndexByte(s, 0) >= 0 {
		return nil, errors.New("highs: string contains NUL byte")
	}
	buf := make([]byte, len(s)+1)
	copy(buf, s)
	return buf, nil
}

// GoString copies a borrowed NUL-terminated C string into a Go-owned string,
// scanning at most MaxStringLength bytes. A nil pointer returns "".
func GoString(p *byte) string {
	if p == nil {
		return ""
	}
	base := unsafe.Pointer(p)
	n := 0
	for n < MaxStringLength {
		if *(*byte)(unsafe.Add(base, n)) == 0 {
			break
		}
		n++
	}
	if n == 0 {
		return ""
	}
	return string(unsafe.Slice(p, n))
}

// GoStringFromBuffer copies a NUL-terminated string from a caller-owned byte buffer.
func GoStringFromBuffer(buf []byte) string {
	for i, b := range buf {
		if b == 0 {
			return string(buf[:i])
		}
	}
	return string(buf)
}

func isWindowsUNCPath(path string) bool {
	if strings.HasPrefix(path, `\\`) || strings.HasPrefix(path, `//`) {
		return true
	}
	upper := strings.ToUpper(path)
	if strings.HasPrefix(upper, `\??\`) {
		return true
	}
	return false
}
