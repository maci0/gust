package zig

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFingerprintBoundary(t *testing.T) {
	root := scratch(t)
	cache := scratch(t)
	tool := Tool{Exe: filepath.Join(root, "zig"), Lib: filepath.Join(root, "lib")}
	put(t, root, "zig", "compiler")
	put(t, root, "lib/std/std.zig", "before")
	put(t, root, "lib/libc/inc.h", "unused")
	fingerprint := func() string {
		got, err := tool.Fingerprint(cache)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	first := fingerprint()
	put(t, root, "lib/libc/inc.h", "changed")
	if fingerprint() != first {
		t.Fatal("excluded C runtime changed a pure Zig action")
	}
	for _, bad := range []string{"libc/inc.h", "libcxx/include/x", "../outside", "libtsan/a", "/tmp/x", "libunwind/dir", "libcxxabi/x"} {
		if (Action{}).CheckInputs(Report{Inputs: []string{"\x02" + bad}}, root, cache) == nil {
			t.Fatalf("accepted unverified input %q", bad)
		}
	}
	st, err := os.Stat(filepath.Join(root, "lib/std/std.zig"))
	if err != nil {
		t.Fatal(err)
	}
	put(t, root, "lib/std/std.zig", "after!")
	if err := os.Chtimes(filepath.Join(root, "lib/std/std.zig"), st.ModTime(), st.ModTime()); err != nil {
		t.Fatal(err)
	}
	second := fingerprint()
	if second == first {
		t.Fatal("same-size edit with restored mtime went unnoticed")
	}
	put(t, root, "zig", "another compiler")
	if fingerprint() == second {
		t.Fatal("compiler edit went unnoticed")
	}
}
