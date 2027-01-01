package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	_ "embed"
	"fmt"
	"hash/crc32"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

//go:embed build.zig
var buildScript string

func manifest(name, deps string) string {
	return fmt.Sprintf(`.{ .name = .%s, .version = "0.0.0", .fingerprint = 0x%08x00001234, .paths = .{""}, .dependencies = .{%s} }
`, name, crc32.ChecksumIEEE([]byte(name)), deps)
}

const packageBuild = `const std = @import("std");
pub fn build(b: *std.Build) void {
    _ = b.addModule("value", .{ .root_source_file = b.path("value.zig") });
}
`

// Feed Zig its own package format over a local archive, with no external fetch.
func archive() (string, error) {
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	for _, f := range []struct{ name, data string }{
		{"build.zig", packageBuild}, {"build.zig.zon", manifest("fetched", "")}, {"value.zig", value(5)},
	} {
		if err := tw.WriteHeader(&tar.Header{Name: f.name, Mode: 0644, Size: int64(len(f.data))}); err != nil {
			return "", err
		}
		if _, err := tw.Write([]byte(f.data)); err != nil {
			return "", err
		}
	}
	if err := tw.Close(); err != nil {
		return "", err
	}
	if err := gz.Close(); err != nil {
		return "", err
	}
	return b.String(), nil
}

func value(n int) string { return fmt.Sprintf("pub const value: u8 = %d;\n", n) }

func part(n int, seed uint64, extra bool) string {
	expr := fmt.Sprintf("@import(\"shared\").value + @as(u8, @intCast((seed +%% %d) %% 97))", n)
	if n == 0 {
		expr += ` + @import("options").value + @import("generated").value + @import("local").value + @import("fetched").value`
		if extra {
			expr += ` + @import("extra").value`
		}
	}
	return fmt.Sprintf("const seed: u64 = %d;\npub fn main() u8 { return %s; }\n", seed, expr)
}

func sources(size int, seed uint64) (map[string]string, error) {
	pkg, err := archive()
	if err != nil {
		return nil, err
	}
	files := map[string]string{
		"build.zig":       strings.Replace(buildScript, "SIZE", fmt.Sprint(size), 1),
		"local/build.zig": packageBuild, "local/build.zig.zon": manifest("local", ""), "local/value.zig": value(4),
		"fetched.tar.gz": pkg,
		"shared.zig": `pub const value = @import("level1.zig").value + @embedFile("café data.txt")[0] + @embedFile("data.bin")[1];
`,
		"café data.txt": "A\n", "data.bin": "\x00\x02\xff",
		"level5.zig": value(1), "extra.zig": value(6),
		"generator.zig": `const std = @import("std");
pub fn main(init: std.process.Init) !void {
    try std.Io.File.stdout().writeStreamingAll(init.io, "pub const value: u8 = " ++ @embedFile("number.txt") ++ ";\n");
}
`,
		"number.txt":  "3",
		"fixed.zig":   "export fn fixed() u8 { return 7; }\n",
		"dynamic.zig": "export fn dynamic() u8 { return 8; }\n",
		"helper.c":    "#include <math.h>\nint helper(double n) { return (int)sqrt(n); }\n",
		"consumer.zig": `extern fn fixed() u8;
extern fn dynamic() u8;
pub fn main() u8 { return fixed() + dynamic(); }
`,
		"capp.zig": `
extern fn helper(f64) c_int;
pub fn main() u8 { return @as(u8, @intCast(helper(81))); }
`,
		"computed.zig": `pub fn main() u8 { return @embedFile("café " ++ "data.txt")[0]; }
`,
		"tests.zig": `test "project value" { try @import("std").testing.expect(@import("level5.zig").value == 1); }
`,
		"probe.zig": `export fn projectValue() u8 { return @import("shared.zig").value; }
`,
	}
	for i := 1; i < 5; i++ {
		files[fmt.Sprintf("level%d.zig", i)] = fmt.Sprintf("pub const value = @import(\"level%d.zig\").value;\n", i+1)
	}
	for i := range size {
		files[fmt.Sprintf("part%d.zig", i)] = part(i, seed, false)
	}
	return files, nil
}

func write(root, name, data string) error {
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(data), 0600)
}

func generate(ctx context.Context, dir, zig string, env []string, size int, seed uint64) (string, error) {
	files, err := sources(size, seed)
	if err != nil {
		return "", err
	}
	for name, data := range files {
		if err := write(dir, name, data); err != nil {
			return "", err
		}
	}
	if err := write(dir, "build.zig.zon", manifest("app", `.local = .{ .path = "local" },`)); err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, zig, "fetch", "--save=fetched", "./fetched.tar.gz")
	cmd.Dir, cmd.Env = dir, env
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("zig fetch: %w\n%s", err, out)
	}
	entries, err := os.ReadDir(filepath.Join(dir, "zig-pkg"))
	if err != nil {
		return "", err
	}
	if len(entries) != 1 || !strings.HasPrefix(entries[0].Name(), "fetched-") {
		return "", fmt.Errorf("unexpected contents of zig-pkg: %v", entries)
	}
	return filepath.Join("zig-pkg", entries[0].Name(), "value.zig"), nil
}
