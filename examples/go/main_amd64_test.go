package main

import "testing"

func TestGreeting(t *testing.T) {
	if greeting != "welcome" {
		t.Fatalf("embedded greeting %q", greeting)
	}
	main()
}
