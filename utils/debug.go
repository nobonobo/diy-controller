//go:build debug

package utils

import (
	"strconv"
	"unsafe"
)

var buffer = make([]byte, 0, 1024)

func dump(dst, src []byte) []byte {
	for _, v := range src {
		if v < 0x10 {
			dst = append(dst, '0')
		}
		dst = strconv.AppendUint(dst, uint64(v), 16)
	}
	return dst
}

func PrintInt(v int64) {
	b := buffer[:0]
	b = strconv.AppendInt(b, v, 10)
	print(unsafe.String(&b[0], len(b)))
}

func PrintFloat(v float64) {
	b := buffer[:0]
	b = strconv.AppendFloat(b, v, 'f', 2, 64)
	print(unsafe.String(&b[0], len(b)))
}

func PrintUint(v uint64) {
	b := buffer[:0]
	b = append(b, '0', 'x')
	b = strconv.AppendUint(b, v, 16)
	print(unsafe.String(&b[0], len(b)))
}

func PrintBytes(a []byte) {
	b := buffer[:0]
	b = dump(b, a)
	print(unsafe.String(&b[0], len(b)))
}

func PrintString(s string) {
	print(s)
}

func Println() {
	println()
}
