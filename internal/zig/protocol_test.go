package zig

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"
)

func msg(tag uint32, p []byte) []byte {
	b := binary.LittleEndian.AppendUint32(nil, tag)
	b = binary.LittleEndian.AppendUint32(b, uint32(len(p)))
	return append(b, p...)
}

func TestProtocol(t *testing.T) {
	data := bytes.Join([][]byte{
		msg(0, []byte("0.17.1")), msg(13, []byte{1}),
		msg(6, []byte("\x05src/main.zig\x00\x02std/std.zig")),
		msg(2, append([]byte{0}, bytes.Repeat([]byte{0xab}, 16)...)),
		msg(1, make([]byte, 8)),
	}, nil)
	r, err := Parse(data, "0.17.1")
	if err != nil || r.Digest != strings.Repeat("ab", 16) || r.Hit || len(r.Inputs) != 2 {
		t.Fatalf("%+v %v", r, err)
	}
	hit, err := Parse(r.Cached(data), "0.17.1")
	if err != nil || !hit.Hit || data[r.flagOffset] != 0 {
		t.Fatal("invalid replay")
	}
	for i := range len(data) {
		if _, err := Parse(data[:i], "0.17.1"); err == nil {
			t.Fatalf("accepted %d bytes", i)
		}
	}
	if _, err := Parse(data, "0.17.0"); err == nil {
		t.Fatal("accepted another compiler")
	}
	data[len(data)-8] = 1
	if _, err := Parse(data, "0.17.1"); err == nil {
		t.Fatal("accepted a compiler error")
	}
}

func FuzzParse(f *testing.F) {
	f.Add(msg(2, []byte{}))
	f.Fuzz(func(t *testing.T, data []byte) { _, _ = Parse(data, "0.17.1") })
}
