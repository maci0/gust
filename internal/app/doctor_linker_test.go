package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLinkerDiagnosis(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	var calls []string
	check := func(ctx context.Context, path, name string) error {
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("unbounded probe")
		}
		calls = append(calls, filepath.Base(path)+"/"+name)
		if filepath.Base(path) != "gcc" || name != "lld" {
			return errors.New("probe failed")
		}
		return nil
	}
	add := func(name string) {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0700); err != nil {
			t.Fatal(err)
		}
	}
	run := func(ctx context.Context, setting string, healthy bool, n int, wantCalls string) []finding {
		t.Helper()
		calls = nil
		d := diagnosis{Healthy: true}
		d.linkers(ctx, setting, check)
		if d.Healthy != healthy || len(d.Checks) != n || strings.Join(calls, ",") != wantCalls {
			t.Fatalf("%s: %+v calls %v", setting, d, calls)
		}
		return d.Checks
	}
	ctx := t.Context()
	run(ctx, "lld", false, 1, "")
	add("cc")
	if got := run(ctx, "mold", false, 1, "cc/mold")[0]; got.Fix == "" || got.Status != "problem" {
		t.Fatal(got)
	}
	add("gcc")
	add("clang")
	run(ctx, "", true, 0, "")
	run(ctx, "default", true, 0, "")
	got := run(ctx, "auto", true, 3, "gcc/mold,clang/mold,gcc/lld,clang/lld,gcc/wild,clang/wild")
	if got[0].Status != "info" || got[1].Name != "linker.lld" || got[1].Status != "ok" ||
		got[1].Detail != "gcc passed, clang probe failed" || got[2].Status != "info" {
		t.Fatal(got)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	run(canceled, "lld", false, 1, "")
}
