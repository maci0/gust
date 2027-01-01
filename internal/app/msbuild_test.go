package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestMSBuildDrivers(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("TMPDIR", dir)
	t.Setenv("GUST_CONFIG", dir+"/config")
	t.Setenv("GUST_WORKERS", "off")
	t.Setenv("GUST_INTERNAL_DEPTH", "0")
	t.Setenv("RECEIPT", dir+"/args")
	t.Setenv("CCACHE_PREFIX", "project-wrapper")
	for _, name := range []string{"msbuild", "dotnet"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(`#!/bin/sh
printf '%s\n' "$0" "$CCACHE_PREFIX" "$PATH" "$@" > "$RECEIPT"
exit 23
`), 0700); err != nil {
			t.Fatal(err)
		}
		for _, args := range [][]string{nil, {"build", "app.csproj", "-p:Flavor=two words"}, {"msbuild", "@options.rsp", "/t:Inspect"}, {"test", "--no-build"}, {"app.dll", "--local"}} {
			if code, ok := runTool(t.Context(), options{}, name, args); !ok || code != 23 {
				t.Fatalf("%s %q status %d", name, args, code)
			}
			data, err := os.ReadFile(dir + "/args")
			want := slices.Concat([]string{path, "project-wrapper", dir}, args)
			if err != nil || !slices.Equal(strings.Split(strings.TrimSuffix(string(data), "\n"), "\n"), want) {
				t.Fatalf("%s %q: %v %s", name, args, err, data)
			}
		}
	}
	t.Setenv("GUST_INTERNAL_DEPTH", "40")
	if code, _ := runTool(t.Context(), options{}, "dotnet", []string{"build"}); code != 126 {
		t.Fatalf("recursive command returned %d", code)
	}
}
