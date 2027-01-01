package linker

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
)

func TestImplicitLTO(t *testing.T) {
	if runtime.GOOS != "linux" || host == 0 {
		t.Skip("native Linux")
	}
	if _, err := exec.LookPath("ar"); err != nil {
		t.Skip(err)
	}
	t.Chdir(t.TempDir())
	if err := os.WriteFile("input.c", []byte("int value(void) {return 3;}"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, cc := range []string{"gcc", "clang"} {
		if _, err := exec.LookPath(cc); err != nil {
			continue
		}
		t.Run(cc, func(t *testing.T) {
			run := func(tool string, args ...string) {
				t.Helper()
				if out, err := exec.CommandContext(t.Context(), tool, args...).CombinedOutput(); err != nil {
					t.Fatalf("%s %v: %v %s", tool, args, err, out)
				}
			}
			normal := cc + "-ordinary-member-with-long-name.o"
			run(cc, "-c", "input.c", "-o", normal)
			archive := "lib" + cc + "demo.a"
			run("ar", "rcs", archive, normal)
			if reason := eligible([]string{normal, archive}); reason != "" {
				t.Fatal(reason)
			}
			run(cc, "-flto", "-c", "input.c", "-o", "slim.o")
			if linkInput("slim.o") {
				t.Fatal("admitted slim LTO")
			}
			if output, err := exec.CommandContext(t.Context(), cc, "-flto", "-ffat-lto-objects", "-c", "input.c", "-o", "fat.o").CombinedOutput(); err != nil || len(output) > 0 {
				t.Skipf("fat LTO unavailable: %v %s", err, output)
			}
			run("ar", "rcs", archive, "fat.o")
			for _, args := range [][]string{{"fat.o"}, {archive}, {normal, "-L.", "-l" + cc + "demo"}, {normal, "-L", ".", "-l", ":" + archive}} {
				if reason := eligible(args); reason == "" {
					t.Fatalf("admitted implicit LTO %q", args)
				}
			}
		})
	}
}

func TestRejectedArchives(t *testing.T) {
	for _, data := range []string{"!<thin>\n", "!<arch>\nshort", "!<arch>\n" + fmt.Sprintf("%-16s%-32s%-10s\x60\n", "bad.o/", "", "100")} {
		if nativeArchive(strings.NewReader(data), int64(len(data))) {
			t.Fatal(data)
		}
	}
	var archive bytes.Buffer
	fmt.Fprintf(&archive, "!<arch>\n%-16s%-32s%-10s\x60\nx", "/", "", "1")
	if nativeArchive(bytes.NewReader(archive.Bytes()), int64(archive.Len())) {
		t.Fatal("missing ar padding")
	}
}
