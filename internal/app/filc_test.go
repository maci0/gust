package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFilCSelection(t *testing.T) {
	root := t.TempDir()
	bin := filepath.Join(root, "build", "bin")
	if err := os.MkdirAll(bin, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"clang", "clang++", "filcc", "fil++"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("driver"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", root)
	if usesFilC("make") || usesFilC("filcc") {
		t.Fatal("absent Fil-C changed the wrapper selection")
	}
	t.Setenv("PATH", bin)
	if usesFilC("clang") {
		t.Fatal("misclassified an ordinary Clang build tree")
	}
	lib := filepath.Join(root, "pizfix", "lib")
	if err := os.MkdirAll(lib, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lib, "filc_crt.o"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"make", "ninja", "cmake", "filcc", "fil++", "clang", "clang++"} {
		if !usesFilC(name) {
			t.Error("missed Fil-C candidate", name)
		}
	}
	if usesFilC("gcc") {
		t.Fatal("Fil-C must not change direct GCC routing")
	}
}
