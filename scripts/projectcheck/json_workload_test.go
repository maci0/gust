package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Keep the import graph and expected exit values from part(). The
// executable now reads the seed and part number from a JSON record.
func writeJSONPrograms(root string, size int, seed uint64) error {
	for i := range size {
		_, body, ok := strings.Cut(part(i, seed, false), "pub fn main() u8 { return ")
		expr := fmt.Sprintf("(seed +%% %d)", i)
		if !ok || !strings.Contains(body, expr) {
			return fmt.Errorf("numbered program %d no longer has the expected inputs", i)
		}
		input := fmt.Sprintf(`{"seed":%d,"part":%d}`, seed, i)
		source := fmt.Sprintf(`const std = @import("std");
const Request = struct { seed: u64, part: u64 };

pub fn main() u8 {
    var buffer: [8192]u8 = undefined;
    var arena = std.heap.FixedBufferAllocator.init(&buffer);
    const data = std.json.parseFromSlice(Request, arena.allocator(), %q, .{}) catch return 255;
    defer data.deinit();
    return %s`, input, strings.Replace(body, expr, "(data.value.seed +% data.value.part)", 1))
		if err := write(root, fmt.Sprintf("part%d.zig", i), source); err != nil {
			return err
		}
	}
	return nil
}

func TestJSONProgramInputs(t *testing.T) {
	dir := t.TempDir()
	for _, seed := range []uint64{134800211, 134800308} {
		if err := writeJSONPrograms(dir, 2, seed); err != nil {
			t.Fatal(err)
		}
		for i := range 2 {
			b, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("part%d.zig", i)))
			if err != nil {
				t.Fatal(err)
			}
			s := string(b)
			if !strings.Contains(s, fmt.Sprintf("%q", fmt.Sprintf(`{"seed":%d,"part":%d}`, seed, i))) ||
				!strings.Contains(s, "data.value.seed +% data.value.part") ||
				!strings.Contains(s, `@import("shared")`) || strings.Contains(s, `@import("generated")`) != (i == 0) {
				t.Fatal(s)
			}
		}
	}
}
