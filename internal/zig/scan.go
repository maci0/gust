package zig

// token marks the only bytes that can begin a comment, a literal or a
// builtin call. The scanner can skip everything else without looking closer.
var token = [256]bool{'/': true, '\\': true, '"': true, '\'': true, '@': true}

// skipTable returns the offset of the first token byte, or len(b).
func skipTable(b []byte) int {
	for i, c := range b {
		if token[c] {
			return i
		}
	}
	return len(b)
}
