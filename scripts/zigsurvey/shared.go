package main

import (
	"fmt"
	"maps"
	"path/filepath"
	"strings"

	"gust/scripts/internal/zigcheck"
)

// Independent plain builds can embed different cache IDs. A client hit
// must restore the exact bytes from this sample, including the RUNPATH.
func (p project) checkShared(phase string, tr zigcheck.Trace, cold, files snapshot) error {
	consumers := map[string][]string{
		"capstone": {"bin/cstool"},
		"gifsicle": {"bin/gifsicle-cli"},
		"libexpat": {"examples/element_declarations", "examples/elements", "examples/outline"},
	}[p.name]
	if len(consumers) == 0 || len(tr.Actions) != len(consumers)+1 || len(tr.Passes) != 0 {
		return fmt.Errorf("%s: expected one shared library and %d consumers, got %d actions and %d passes", phase, len(consumers), len(tr.Actions), len(tr.Passes))
	}
	want := "local"
	if phase == "clean" {
		want = "hit"
		if !maps.Equal(cold, files) {
			return fmt.Errorf("%s: installed files differ from the cold build", phase)
		}
	}
	check := func(name, command string) error {
		a := tr.Actions[name]
		if a.Command != command || a.Event != want || a.Reason != "" {
			return fmt.Errorf("%s: expected %s %s %s, got %s %s %s", phase, want, command, name, a.Event, a.Command, a.Reason)
		}
		return nil
	}
	lib, _, _ := strings.Cut(p.library, ".so")
	if err := check(strings.TrimPrefix(lib, "lib"), "build-lib"); err != nil {
		return err
	}
	for _, path := range consumers {
		if files[path].linked == ([32]byte{}) {
			return fmt.Errorf("%s: missing RUNPATH verification for %s", phase, path)
		}
		if err := check(filepath.Base(path), "build-exe"); err != nil {
			return err
		}
	}
	return nil
}
