package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCheckMessages(t *testing.T) {
	const artifact = `{"$message_type":"artifact","artifact":"out/consumer.d","emit":"dep-info"}` + "\n"
	const diagnostic = `{"$message_type":"diagnostic","level":"error","message":"environment variable GUST_CHECK_VALUE not defined"}` + "\n"
	for _, tc := range []struct {
		name, stderr  string
		failed, valid bool
	}{
		{"success", artifact, false, true},
		{"failed with dep-info", artifact + diagnostic, true, true},
		{"reordered", diagnostic + artifact, true, true},
		{"missing notification", diagnostic, true, false},
		{"unexpected error", diagnostic + artifact, false, false},
		{"wrong failure", artifact + `{"$message_type":"diagnostic","level":"error","message":"bad flag"}`, true, false},
		{"wrong output", `{"$message_type":"artifact","artifact":"out/other.d","emit":"dep-info"}`, false, false},
		{"corrupt stream", artifact + "bad JSON", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := checkMessages([]byte(tc.stderr), tc.failed); (err == nil) != tc.valid {
				t.Fatalf("valid = %t, got error %v", tc.valid, err)
			}
		})
	}
}

func TestInstalledRustc(t *testing.T) {
	rustc := os.Getenv("GUST_TEST_RUSTC")
	if rustc == "" {
		t.Skip("set GUST_TEST_RUSTC to an installed compiler executable")
	}
	t.Setenv("GUST_CHECK_VALUE", "must not leak into the failure case")
	dir := filepath.Join(t.TempDir(), "fixture space")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	var runs [2]strings.Builder
	for i := range runs {
		if err := check(ctx, rustc, dir, &runs[i]); err != nil {
			t.Fatalf("run %d: %v\n%s", i+1, err, runs[i].String())
		}
	}
	if runs[0].String() != runs[1].String() {
		t.Fatalf("fresh fixture paths changed the report\n%s\n%s", runs[0].String(), runs[1].String())
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("fixture cleanup left %v, error %v", entries, err)
	}
}
