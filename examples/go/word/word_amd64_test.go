package word

import "testing"

func TestNumber(t *testing.T) {
	if got := Number(); got != Answer {
		t.Fatalf("assembly returned %d, want %d", got, Answer)
	}
}
