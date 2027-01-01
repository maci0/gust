package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestRetainedPilotControls(t *testing.T) {
	// These pilots contacted workers but never produced the required
	// multi-worker compilation evidence on both versions.
	for _, size := range []int{64, 128, 256, 512} {
		for _, arm := range arms {
			name := fmt.Sprintf("pilot-%d-%s.jsonl", size, arm)
			d, err := readStudy(filepath.Join("../../docs/reports/cache-discovery", name), arm, size, true)
			if err != nil || d.trials != 2 || d.qualifies() {
				t.Fatalf("%s: %+v %v", name, d, err)
			}
		}
	}
}

func TestMeasurementControls(t *testing.T) {
	for _, live := range []bool{false, true} {
		for _, remote := range []bool{false, true} {
			for _, small := range []bool{false, true} {
				want := !live && !remote && !small || live && remote != small
				if got := checkControl(live, remote, small) == nil; got != want {
					t.Errorf("live=%t remote=%t small=%t allowed=%t want %t", live, remote, small, got, want)
				}
			}
		}
	}
}

func TestMeasurementRemoteTrace(t *testing.T) {
	key := strings.Repeat("0", 64)
	workers := []string{"gust-a", "gust-b", "gust-c", "gust-d"}
	raw := fmt.Sprintf(`{"event":"remote","key":"%[1]s","worker":"gust-b","name":"part1","command":"build-exe","cached":false,"received_bytes":4}
{"event":"remote","key":"%[1]s","worker":"gust-a","name":"part2","command":"build-exe","cached":true,"discovered":true,"received_bytes":5}
{"event":"remote","key":"%[1]s","worker":"gust-b","name":"part3","command":"build-exe","cached":true,"received_bytes":6}
{"event":"local","key":"%[1]s","name":"part4","command":"build-exe","cached":false}
{"event":"hit","key":"%[1]s","name":"part5","command":"build-exe","cached":true}
{"event":"retry"}
{"event":"summary","remote":3,"local":1,"hits":1,"result_hits":1,"workers_requested":4,"directory_sent_bytes":4,"directory_received_bytes":7,"directory_requests":2,"result_lookups":2,"result_fetches":1}
`, key)
	var o = observation{Automatic: &automaticEvidence{}}
	if err := o.count([]byte(raw), workers); err != nil {
		t.Fatal(err)
	}
	if o.Automatic.Compiles != [4]int{0, 1, 0, 0} || o.Automatic.Hits != [4]int{1, 1, 0, 0} || o.Workers != 2 || o.Requested != 4 ||
		o.RemoteCompiles != 1 || o.WorkerHits != 2 || o.Found != 1 || o.ClientHits != 1 || o.LocalCompiles != 1 || o.Retries != 1 ||
		o.Received != 15 || o.DirectorySent != 4 || o.DirectoryReceived != 7 || o.DirectoryRequests != 2 || o.Lookups != 2 || o.Fetches != 1 {
		t.Fatalf("miscounted actions %+v worker evidence %+v", o, *o.Automatic)
	}
	for _, tc := range []struct{ name, old, replacement string }{
		{"absent", `"cached":false,`, ""},
		{"null", `"cached":false`, `"cached":null`},
		{"invalid", `"cached":false`, `"cached":"false"`},
		{"unregistered", "gust-a", "gust-other"},
		{"contradiction", `"cached":true,"discovered"`, `"cached":false,"discovered"`},
		{"missing discovery", `"result_hits":1`, `"result_hits":0`},
		{"bad reservation", `"workers_requested":4`, `"workers_requested":1`},
		{"bad remote total", `"remote":3`, `"remote":2`},
		{"bad output", `"received_bytes":4`, `"received_bytes":-1`},
		{"local with worker", `"event":"local"`, `"event":"local","worker":"gust-a"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := observation{Automatic: &automaticEvidence{}}
			if err := o.count([]byte(strings.Replace(raw, tc.old, tc.replacement, 1)), workers); err == nil {
				t.Fatal("accepted invalid trace")
			}
		})
	}
}
