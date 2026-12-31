package zig

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gust/internal/store"
)

func outputFiles(t *testing.T, s *store.Store, names ...string) []store.File {
	t.Helper()
	var files []store.File
	for _, name := range names {
		f := store.File{Path: name, Size: int64(len(name)), Hash: store.Sum([]byte(name)), Exec: strings.HasSuffix(name, ".exe")}
		if err := s.Put(f, strings.NewReader(name)); err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	return files
}

func TestPublishOutputs(t *testing.T) {
	s, err := store.Open(scratch(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name        string
		args        []string
		output      string
		files, want []string
	}{
		{"executable", []string{"build-exe"}, "", []string{"app.exe", "app.pdb", "app_zcu.obj"}, []string{"app.exe", "app.pdb"}},
		{"stripped", []string{"build-exe"}, "", []string{"app.exe"}, []string{"app.exe"}},
		{"explicit", []string{"build-exe"}, "out/new.exe", []string{"new.exe", "new.pdb"}, []string{"out/new.exe", "out/new.pdb"}},
		{"dll", []string{"build-lib", "-dynamic"}, "out/new.dll", []string{"new.dll", "new.pdb", "new.lib"}, []string{"out/new.dll", "out/new.pdb", "out/app.lib"}},
		{"archive", []string{"build-lib"}, "", []string{"app.lib", "app_zcu.obj"}, []string{"app.lib"}},
		{"object", []string{"build-obj"}, "out/new.obj", []string{"app.obj", "app_zcu.obj"}, []string{"out/new.obj"}},
		{"test-no-exec", []string{"test"}, "", []string{"test.exe", "test.pdb"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := scratch(t)
			if err := os.Mkdir(filepath.Join(dir, "out"), 0700); err != nil {
				t.Fatal(err)
			}
			args := append(tc.args, "-target", "x86_64-windows-gnu")
			if tc.name == "test-no-exec" {
				args = append(args, "--test-no-exec")
			}
			if tc.output != "" {
				args = append(args, "-femit-bin="+tc.output)
			}
			put(t, dir, "app.zig", "pub fn main() void {}")
			p, err := PlanCompile(Tool{}, "zig", dir, append(args, "app.zig"), false)
			if err != nil {
				t.Fatal(err)
			}
			files := outputFiles(t, s, tc.files...)
			primary, err := p.Publish(s, files)
			if err != nil || primary != tc.files[0] {
				t.Fatalf("primary=%q err=%v", primary, err)
			}
			for i, want := range tc.want {
				data, err := os.ReadFile(filepath.Join(dir, want))
				if err != nil || string(data) != tc.files[i] {
					t.Fatalf("output %q = %q, %v", want, data, err)
				}
			}
			for _, folder := range []string{".", "out"} {
				entries, err := os.ReadDir(filepath.Join(dir, folder))
				if err != nil {
					t.Fatal(err)
				}
				for _, entry := range entries {
					name := filepath.Join(folder, entry.Name())
					if name != "app.zig" && name != "out" && !slices.Contains(tc.want, name) {
						t.Errorf("unexpected output %q", name)
					}
				}
			}
		})
	}
}

func TestRejectUnsafeOutputs(t *testing.T) {
	s, err := store.Open(scratch(t))
	if err != nil {
		t.Fatal(err)
	}
	dir := scratch(t)
	outside := scratch(t)
	if err := os.Symlink(outside, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "app.pdb"), filepath.Join(dir, "app.pdb")); err != nil {
		t.Fatal(err)
	}
	p := Plan{Dir: dir, Name: "app", Action: Action{Args: []string{"build-exe", "-target", "x86_64-windows-gnu"}}}
	pair := outputFiles(t, s, "app.exe", "app.pdb")
	for _, output := range []string{"", "link/app.exe", "../app.exe", filepath.Join(outside, "app.exe"), "missing/app.exe", "app.pdb", "link"} {
		p.Output = output
		if _, err := p.Publish(s, pair); err == nil {
			t.Errorf("accepted unsafe output %q", output)
		}
	}
	p.Output = ""
	if err := os.Remove(filepath.Join(dir, "app.pdb")); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Publish(s, outputFiles(t, s, "app.exe", "other.pdb")); err == nil {
		t.Error("accepted unrelated companion")
	}
	if err := os.WriteFile(s.Blob(pair[1].Hash), []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Publish(s, pair); err == nil {
		t.Error("accepted damaged companion")
	}
	if _, err := os.Lstat(filepath.Join(dir, "app.exe")); !os.IsNotExist(err) {
		t.Fatal("published before checking all outputs")
	}
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
		t.Fatalf("write outside project: %v, %v", entries, err)
	}
}

func TestCaptureOutputsOmitsIntermediateZCU(t *testing.T) {
	s, err := store.Open(scratch(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		files []string
		want  []string
	}{
		{"exe", []string{"north", "north_zcu.o"}, []string{"north"}},
		{"windows-exe", []string{"app.exe", "app.pdb", "app_zcu.obj"}, []string{"app.exe", "app.pdb"}},
		{"static-lib", []string{"libfoo.a", "foo_zcu.o"}, []string{"libfoo.a"}},
		{"solo-zcu", []string{"solo_zcu.o"}, []string{"solo_zcu.o"}},
		{"unrelated-zcu", []string{"other", "north_zcu.o"}, []string{"north_zcu.o", "other"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := scratch(t)
			for _, name := range tc.files {
				put(t, dir, name, "body-"+name)
			}
			got, err := captureOutputs(s, dir)
			if err != nil {
				t.Fatalf("captureOutputs: %v", err)
			}
			var paths []string
			for _, f := range got {
				paths = append(paths, f.Path)
			}
			if !slices.Equal(paths, tc.want) {
				t.Fatalf("captured %v, want %v", paths, tc.want)
			}
		})
	}
}

// TestWindowsOutputs compares cross-compiled artifacts with ordinary Zig.
// It only reads the files, never executes a foreign binary.
func TestWindowsOutputs(t *testing.T) {
	compiler := os.Getenv("GUST_TEST_ZIG")
	if compiler == "" {
		t.Skip("set GUST_TEST_ZIG to compare Windows output layouts")
	}
	exe, err := exec.LookPath(compiler)
	if err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(scratch(t))
	if err != nil {
		t.Fatal(err)
	}
	tool, err := Discover(t.Context(), exe, s.Dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"build-exe", "demo.zig"},
		{"build-exe", "demo.zig", "-femit-bin=published/out.exe"},
		{"build-lib", "demo.zig", "-dynamic"},
		{"build-lib", "demo.zig", "-dynamic", "-femit-bin=published/out.dll"},
		{"build-lib", "demo.zig"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			args := append(args, "-target", "x86_64-windows-gnu")
			const source = "pub fn main() void {}\nexport fn answer() i32 { return 42; }\n"
			ref, dir := scratch(t), scratch(t)
			for _, path := range []string{ref, dir} {
				put(t, path, "demo.zig", source)
				if err := os.Mkdir(filepath.Join(path, "published"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			cmd := exec.CommandContext(t.Context(), tool.Exe, args...)
			cmd.Dir = ref
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("ordinary Zig: %v\n%s", err, out)
			}
			p, err := PlanCompile(tool, "zig", dir, args, false)
			if err != nil {
				t.Fatal(err)
			}
			r, err := p.Compile(t.Context(), tool, dir, p.Cache, s)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := p.Publish(s, r.Files); err != nil {
				t.Fatalf("publish %+v: %v", r.Files, err)
			}
			for _, folder := range []string{".", "published"} {
				list := func(path string) []string {
					var names []string
					entries, err := os.ReadDir(filepath.Join(path, folder))
					if err != nil {
						t.Fatal(err)
					}
					for _, e := range entries {
						if !e.IsDir() && e.Name() != "demo.zig" {
							names = append(names, e.Name())
						}
					}
					return names
				}
				got, want := list(dir), list(ref)
				if !slices.Equal(got, want) {
					t.Fatalf("%s: got %v, Zig produced %v", folder, got, want)
				}
				for _, name := range want {
					data, err := os.ReadFile(filepath.Join(dir, folder, name))
					if err != nil || len(data) == 0 {
						t.Fatalf("output %q: %v", name, err)
					}
					for _, companion := range want {
						if strings.HasSuffix(companion, ".pdb") && (strings.HasSuffix(name, ".exe") || strings.HasSuffix(name, ".dll")) ||
							strings.HasSuffix(companion, ".dll") && strings.HasSuffix(name, ".lib") {
							if !bytes.Contains(data, []byte(companion)) {
								t.Errorf("%s does not reference %s", name, companion)
							}
						}
					}
				}
			}
		})
	}
}
