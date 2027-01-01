package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"gust/scripts/internal/zigcheck"
)

type event = zigcheck.Event
type trace zigcheck.Trace

func parse(data []byte) (trace, error) {
	tr, err := zigcheck.Parse(data)
	return trace(tr), err
}

var directions = []string{"north", "east", "south", "west"}

// checkGraph verifies every route and key, independently of scheduling order.
// The cold graph can hit preexisting worker entries on a live fleet.
func (tr trace) checkGraph(label string, workers []string, first trace) error {
	if len(tr.Retries) != 0 || tr.Summary.Pass != 0 || len(tr.Actions) != len(directions) {
		return errors.New("expected four actions without retries or pass-throughs")
	}
	seen := map[string]bool{}
	keys := map[string]bool{}
	for _, dir := range directions {
		name, command, route := dir, "build-exe", "remote"
		if label == "tests" {
			name += "-test"
			command = "test"
		}
		if label == "warm" || (label == "edit" && dir != "east") {
			route = "hit"
		}
		a := tr.Actions[name]
		if a.Command != command || a.Event != route || keys[a.Key] {
			return fmt.Errorf("expected distinct %s %s action for %s", route, command, name)
		}
		keys[a.Key] = true
		if route == "hit" {
			if !a.Cached || a.Key != first.Actions[dir].Key || a.Worker != "" || a.Sent != 0 || a.Received != 0 {
				return fmt.Errorf("%s did not restore its original key", dir)
			}
		} else {
			if !slices.Contains(workers, a.Worker) || a.Received <= 0 || a.Sent < 0 || (a.Cached && a.Sent != 0) {
				return fmt.Errorf("invalid remote result for %s", dir)
			}
			if label != "initial" && a.Key == first.Actions[dir].Key {
				return fmt.Errorf("unchanged key for %s", name)
			}
			seen[a.Worker] = true
		}
	}
	if label != "warm" && label != "edit" && len(seen) != len(workers) {
		return fmt.Errorf("used %d workers, expected all of %s", len(seen), strings.Join(workers, ", "))
	}
	return nil
}

func (tr trace) solo(worker, command, name string) (event, error) {
	a := tr.Actions[name]
	if len(tr.Actions) != 1 || tr.Summary.Pass != 0 || len(tr.Retries) > 0 || a.Event != "remote" || a.Command != command || a.Worker != worker || a.Received <= 0 {
		return a, fmt.Errorf("expected one remote %s for %s from %s", command, name, worker)
	}
	return a, nil
}

func (tr trace) changedInput(path string) error {
	if len(tr.Actions) != 0 || len(tr.Retries) != 0 || len(tr.Passes) != 1 {
		return fmt.Errorf("expected a source-change pass-through, got %d actions, %d retries and %d pass-throughs", len(tr.Actions), len(tr.Retries), len(tr.Passes))
	}
	if tr.Passes[0].Reason != fmt.Sprintf("input changed during compilation: %q", path) {
		return fmt.Errorf("unexpected pass-through reason %q", tr.Passes[0].Reason)
	}
	return nil
}

func (tr trace) outage(invalid bool) error {
	if len(tr.Retries) != 1 || tr.Retries[0].Worker != "gust-outage" {
		return errors.New("expected a retry on the simulated outage")
	}
	if invalid {
		if len(tr.Actions) != 0 || tr.Summary.Pass != 1 {
			return errors.New("compiler error incorrectly accepted")
		}
	} else {
		a := tr.Actions["north"]
		if len(tr.Actions) != 1 || tr.Summary.Pass != 0 || a.Event != "local" || a.Command != "build-exe" || a.Key != tr.Retries[0].Key {
			return errors.New("failed remote action did not retry locally")
		}
	}
	return nil
}
