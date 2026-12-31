package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestColdWireAccounting(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "session-1")
	record := func(data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	remote := `{"event":"remote","worker":"gust-kernel-fixture","command":"gcc","key":"` + strings.Repeat("e", 64) + `","input_bytes":9900,"output_bytes":100,"wire_sent_bytes":30,"wire_received_bytes":20}`
	record(`{"Sent":68,"Received":30,"Diagnostics":2}`)
	r, err := summarize(strings.NewReader("compiler message\n"+remote+"\n"+`{"event":"local","name":"asm.S"}`), dir)
	if err != nil || r.Reduction != 99 || !r.meetsGoal() || r.Actions != 1 || r.ActionSent != 30 || r.ActionReceived != 20 {
		t.Fatalf("%+v: %v", r, err)
	}
	r.Diagnostics++
	if r.meetsGoal() {
		t.Fatal("accepted one byte above the budget")
	}
	for _, bad := range []string{
		`{"event":"hit"}`, `{"event":"retry"}`, `{"event":"local","reason":"worker gust-kernel-fixture: failed"}`,
		strings.Replace(remote, "{", `{"cached":true,`, 1),
		strings.Replace(remote, worker, "unexpected", 1),
		strings.Replace(remote, "input_bytes", "other", 1),
	} {
		if _, err := summarize(strings.NewReader(remote+"\n"+bad), dir); err == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
	for _, broken := range []string{"", `{"Sent":29,"Received":30}`, `{"Sent":40,"Received":19}`} {
		record(broken)
		if _, err := summarize(strings.NewReader(remote), dir); err == nil {
			t.Fatal("accepted incomplete stream")
		}
	}
}
