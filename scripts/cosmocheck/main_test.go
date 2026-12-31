package main

import "testing"

func TestParseEvents(t *testing.T) {
	stderr := "warning: unused variable\n" +
		`{"event":"hit","key":"abc123","command":"cosmocc","name":"main.c","cached":true}` + "\n" +
		"not json\n" +
		`{"event":"local","key":"def456","command":"cosmoc++","name":"app.cc"}` + "\n"
	evs := parseEvents(stderr)
	if len(evs) != 2 || evs[0].Event != "hit" || evs[1].Event != "local" {
		t.Fatalf("unexpected events: %+v", evs)
	}
}
