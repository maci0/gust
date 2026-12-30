//go:build goexperiment.simd

package zig

import (
	"math/bits"
	"simd/archsimd"
)

var hasAVX2 = archsimd.X86.AVX2()

// skipPlain compares 32 bytes at a time. The executable still runs on any
// x86-64 processor, so the choice is made at run time. Short inputs and the
// final bytes use the table, which never reads past the slice.
func skipPlain(b []byte) int {
	if !hasAVX2 || len(b) < 32 {
		return skipTable(b)
	}
	slash, back := archsimd.BroadcastUint8x32('/'), archsimd.BroadcastUint8x32('\\')
	double, single := archsimd.BroadcastUint8x32('"'), archsimd.BroadcastUint8x32('\'')
	at := archsimd.BroadcastUint8x32('@')
	n := 0
	for ; len(b)-n >= 32; n += 32 {
		v := archsimd.LoadUint8x32(b[n:])
		m := v.Equal(slash).Or(v.Equal(back)).Or(v.Equal(double)).Or(v.Equal(single)).Or(v.Equal(at)).ToBits()
		if m != 0 {
			archsimd.ClearAVXUpperBits()
			return n + bits.TrailingZeros32(m)
		}
	}
	archsimd.ClearAVXUpperBits()
	return n + skipTable(b[n:])
}
