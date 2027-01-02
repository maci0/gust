package fleet

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"gust/internal/store"
	"gust/internal/zig"
)

// Exercise the scheduler and the page with the same inputs. Worker processes
// and their stores are isolated by fakePool. No compiler or SSH login is used.
func TestPagesRouting(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("Node.js is required by make pagescheck")
	}
	type scenario struct {
		Mode, Connection, Copy, Worker, Capacity string
	}
	type outcome struct {
		Scenario                          scenario
		Event                             string
		Cached, Discovered, Lookup, Stale bool
	}
	var cases []outcome
	for _, s := range []scenario{
		{"auto", "direct", "listed", "ready", "free"},
		{"auto", "direct", "stale", "ready", "free"},
		{"auto", "direct", "unlisted", "ready", "free"},
		{"auto", "direct", "unlisted", "ready", "busy"},
		{"auto", "direct", "listed", "ready", "busy"},
		{"auto", "cold", "listed", "ready", "free"},
		{"local", "direct", "listed", "ready", "free"},
		{"remote", "direct", "listed", "ready", "free"},
		{"remote", "direct", "listed", "offline", "free"},
		{"remote", "direct", "unlisted", "ready", "free"},
	} {
		t.Run(s.Mode+"/"+s.Connection+"/"+s.Copy+"/"+s.Worker+"/"+s.Capacity, func(t *testing.T) {
			name := "gust-read-page"
			if s.Worker == "offline" {
				name = "gust-down"
			}
			base := fakePool(t, name)
			t.Setenv("XDG_CACHE_HOME", t.TempDir())
			base.config.Route, base.config.LocalJobs = s.Mode, 1
			plan := fixturePlan()
			if s.Copy == "unlisted" {
				// An ordinary submission verifies the compiler identity before
				// looking in the store. The fixture can only report its version.
				dir := os.Getenv("HOME")
				tool := zig.Tool{Exe: filepath.Join(dir, "zig"), Lib: filepath.Join(dir, "lib"), Version: plan.Version}
				if err := os.Mkdir(tool.Lib, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(tool.Exe, []byte("#!/bin/sh\ntest \"$1\" = version && echo "+plan.Version+"\n"), 0700); err != nil {
					t.Fatal(err)
				}
				id, err := tool.Fingerprint(base.s.Dir)
				if err != nil {
					t.Fatal(err)
				}
				plan.ToolID, base.hello.ToolID = id, id
			}
			if s.Copy != "stale" && s.Worker == "ready" {
				seedResult(t, name, plan)
			}
			if s.Connection == "cold" {
				// Even a regression cannot contact a real gateway.
				base.config.Via = "fixture"
				if err := os.WriteFile(filepath.Join(os.Getenv("HOME"), "deny-sortie"), nil, 0600); err != nil {
					t.Fatal(err)
				}
			} else if s.Copy != "unlisted" {
				if err := base.recordResult(base.ctx, plan.Key(), name); err != nil {
					t.Fatal(err)
				}
			}
			p := next(t, base)
			if s.Capacity == "busy" {
				<-p.local.request(false)
				defer p.local.release()
			}
			done, err := p.DoZig(plan.Key(), plan, func(context.Context) (store.Result, error) {
				return store.Result{}, nil
			}, func(_ string, err error) {
				if s.Worker != "offline" {
					t.Errorf("unexpected local retry: %v", err)
				}
			})
			if err != nil {
				t.Fatal(err)
			}
			event := "local"
			if done.Worker != "" {
				event = "remote"
			}
			d := p.DiscoveryStats()
			cases = append(cases, outcome{s, event, done.Cached, done.Discovered, d.ResultLookups > 0, d.ResultMisses > 0})
		})
	}
	raw, err := json.Marshal(cases)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "node", "--input-type=module", "-e", `
		import assert from 'node:assert/strict';
		import {readFileSync} from 'node:fs';
		import routing from './scripts/cache-routing.js';
		for (const {Scenario:s,Event,Cached,Discovered,Lookup,Stale} of JSON.parse(readFileSync(0))) {
		  const {trace,steps}=routing.zigPath({
		    mode:s.Mode, connection:s.Connection, copy:s.Copy, worker:s.Worker, client:'miss', capacity:s.Capacity
		  });
		  assert.deepEqual([trace.event,trace.cached,!!trace.discovered,
		    steps.some(x=>x.who==='Directory'),steps.some(x=>x.label==='Copy gone')],
		    [Event,Cached,Discovered,Lookup,Stale],JSON.stringify(s));
		}
	`)
	cmd.Dir = "../.."
	cmd.Stdin = bytes.NewReader(raw)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("routing example disagrees with Pool.DoZig: %v\n%s", err, out)
	}
}
