package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

func (s *suite) outputs(ctx context.Context, p phase) (map[string][32]byte, error) {
	dir := filepath.Join(s.dir, "zig-out")
	// Each program returns its computed value as its exit status. The shared
	// inputs initially sum to 1 + 'A' + 2, and part0 adds 1 + 3 + 4 + 5.
	want := map[string]int{"bin/computed": 65, "bin/capp": 9, "bin/consumer": 15, "lib/libfixed.a": -1, "lib/libdynamic.so": -1}
	if p.name == "library" || p.name == "relinked" || p.name == "embed" {
		want["bin/consumer"] = 16
	}
	if p.name == "embed" {
		want["bin/computed"] = 66
	}
	for i := range s.size {
		expected := 68 + int((s.seed+uint64(i))%97) + p.delta
		if i == 0 {
			expected += 13 + p.first
		}
		want[fmt.Sprintf("bin/part%d", i)] = expected
	}
	sums := map[string][32]byte{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		name := strings.TrimPrefix(path, dir+"/")
		code, ok := want[name]
		if !ok || !d.Type().IsRegular() {
			return fmt.Errorf("unexpected installed file %s", name)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		sums[name] = sha256.Sum256(data)
		if code >= 0 {
			cmd := s.command(ctx, path)
			cmd.Env = []string{"LC_ALL=C"}
			output, err := cmd.CombinedOutput()
			if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != code || len(output) != 0 {
				return fmt.Errorf("%s: expected exit %d, got %v %s", name, code, err, output)
			}
		}
		return nil
	})
	if err == nil && len(sums) != len(want) {
		return nil, fmt.Errorf("installed %d artifacts, want %d", len(sums), len(want))
	}
	return sums, err
}
