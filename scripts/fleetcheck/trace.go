package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"gust/internal/store"
)

type event struct {
	Event, Key, Name, Command, Worker string
	Reason                            string
	Cached                            bool
	Sent                              int64 `json:"sent_bytes"`
	Received                          int64 `json:"received_bytes"`
	WireSent                          int64 `json:"wire_sent_bytes"`
	WireReceived                      int64 `json:"wire_received_bytes"`
	Duration                          int64 `json:"duration_ms"`
	Hits, Remote, Local, Pass         int
}

type trace struct {
	actions map[string]event
	retries []event
	passes  []event
	summary event
}

func parse(stderr []byte) (trace, error) {
	result := trace{actions: map[string]event{}}
	var hits, remote, local int
	for line := range bytes.SplitSeq(stderr, []byte{'\n'}) {
		line = bytes.TrimSpace(line)
		if !bytes.HasPrefix(line, []byte("{")) {
			continue
		}
		var e event
		if err := json.Unmarshal(line, &e); err != nil {
			if bytes.Contains(line, []byte(`"event"`)) {
				return result, fmt.Errorf("invalid event: %w", err)
			}
			continue
		}
		switch e.Event {
		case "", "script":
			continue
		case "summary":
			if result.summary.Event != "" {
				return result, errors.New("duplicate summary")
			}
			result.summary = e
		case "retry":
			result.retries = append(result.retries, e)
		case "pass":
			result.passes = append(result.passes, e)
		case "hit", "remote", "local":
			if !store.ValidHash(e.Key) || e.Name == "" || e.Command == "" || e.Duration < 0 {
				return result, errors.New("incomplete compile event")
			}
			if _, ok := result.actions[e.Name]; ok {
				return result, fmt.Errorf("duplicate action %s", e.Name)
			}
			result.actions[e.Name] = e
			switch e.Event {
			case "hit":
				hits++
			case "remote":
				remote++
			case "local":
				local++
			}
		default:
			return result, fmt.Errorf("unexpected event %q", e.Event)
		}
	}
	sum := result.summary
	if sum.Event == "" || sum.Hits != hits || sum.Local != local || sum.Remote != remote || sum.Pass != len(result.passes) {
		return result, errors.New("trace summary missing or inconsistent with individual actions")
	}
	return result, nil
}

var directions = []string{"north", "east", "south", "west"}

// checkGraph verifies every route and key, independently of scheduling order.
// The cold graph can hit preexisting worker entries on a live fleet.
func (tr trace) checkGraph(label string, workers []string, first trace) error {
	if len(tr.retries) != 0 || tr.summary.Pass != 0 || len(tr.actions) != len(directions) {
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
		a := tr.actions[name]
		if a.Command != command || a.Event != route || keys[a.Key] {
			return fmt.Errorf("expected distinct %s %s action for %s", route, command, name)
		}
		keys[a.Key] = true
		if route == "hit" {
			if !a.Cached || a.Key != first.actions[dir].Key || a.Worker != "" || a.Sent != 0 || a.Received != 0 {
				return fmt.Errorf("%s did not restore its original key", dir)
			}
		} else {
			if !slices.Contains(workers, a.Worker) || a.Received <= 0 || a.Sent < 0 || (a.Cached && a.Sent != 0) {
				return fmt.Errorf("invalid remote result for %s", dir)
			}
			if label != "initial" && a.Key == first.actions[dir].Key {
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
	a := tr.actions[name]
	if len(tr.actions) != 1 || tr.summary.Pass != 0 || len(tr.retries) > 0 || a.Event != "remote" || a.Command != command || a.Worker != worker || a.Received <= 0 {
		return a, fmt.Errorf("expected one remote %s for %s from %s", command, name, worker)
	}
	return a, nil
}

func (tr trace) changedInput(path string) error {
	if len(tr.actions) != 0 || len(tr.retries) != 0 || len(tr.passes) != 1 {
		return fmt.Errorf("expected a source-change pass-through, got %d actions, %d retries and %d pass-throughs", len(tr.actions), len(tr.retries), len(tr.passes))
	}
	if tr.passes[0].Reason != fmt.Sprintf("input changed during compilation: %q", path) {
		return fmt.Errorf("unexpected pass-through reason %q", tr.passes[0].Reason)
	}
	return nil
}

func (tr trace) outage(invalid bool) error {
	if len(tr.retries) != 1 || tr.retries[0].Worker != "gust-outage" {
		return errors.New("expected a retry on the simulated outage")
	}
	if invalid {
		if len(tr.actions) != 0 || tr.summary.Pass != 1 {
			return errors.New("compiler error incorrectly accepted")
		}
	} else {
		a := tr.actions["north"]
		if len(tr.actions) != 1 || tr.summary.Pass != 0 || a.Event != "local" || a.Command != "build-exe" || a.Key != tr.retries[0].Key {
			return errors.New("failed remote action did not retry locally")
		}
	}
	return nil
}
