//go:build !goexperiment.simd || !amd64

package zig

func skipPlain(b []byte) int { return skipTable(b) }
