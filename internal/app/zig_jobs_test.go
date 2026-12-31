package app

import (
	"math"
	"slices"
	"testing"

	"gust/internal/fleet"
)

func TestZigBuildWorkerJobBudget(t *testing.T) {
	cfg := fleet.Config{LocalJobs: 4, Workers: []string{"gust-one", "gust-two"}, WorkerSlots: 4}
	for _, tt := range []struct {
		name      string
		args      []string
		cpus      int
		slots     int
		route     string
		noWorkers bool
		want      []string
	}{
		{"configured slots", []string{"build", "test"}, 8, 4, "", false, []string{"build", "-j12", "test"}},
		{"automatic slots", []string{"build"}, 4, 0, "", false, []string{"build", "-j6"}},
		{"enough Zig jobs", []string{"build"}, 8, 0, "", false, []string{"build"}},
		{"explicit jobs", []string{"build", "-j2"}, 8, 4, "", false, []string{"build", "-j2"}},
		{"local route", []string{"build"}, 8, 4, "local", false, []string{"build"}},
		{"no workers", []string{"build"}, 8, 4, "", true, []string{"build"}},
		{"Zig integer range", []string{"build"}, 8, math.MaxInt, "", false, []string{"build", "-j4294967295"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			config := cfg
			config.WorkerSlots, config.Route = tt.slots, tt.route
			if tt.noWorkers {
				config.Workers = nil
			}
			if got := zigBuildArgs(tt.args, config, tt.cpus); !slices.Equal(got, tt.want) {
				t.Fatalf("arguments %q, want %q", got, tt.want)
			}
		})
	}
}
