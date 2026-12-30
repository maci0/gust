package fleet

import (
	"bytes"
	"errors"
	"runtime/pprof"
	"strings"
	"testing"
	"time"

	"gust/internal/worker"
)

// leaked asks the runtime for goroutines that can never continue. Collecting
// this profile runs the garbage collector, which does the detection.
func leaked(t *testing.T) string {
	t.Helper()
	var out bytes.Buffer
	if err := pprof.Lookup("goroutineleak").WriteTo(&out, 2); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestSessionsLeakNoGoroutines(t *testing.T) {
	p := keepPool(t, "gust-1", "gust-drop", "gust-down")
	for range 3 {
		healthy := false
		for range 6 {
			_, name, err := p.Compile(fixturePlan())
			healthy = healthy || (name == "gust-1" && errors.Is(err, worker.ErrAction))
		}
		if !healthy {
			t.Fatal("the healthy worker completed no exchanges")
		}
		p.Close()
		p = next(t, p)
	}
	if _, err := Disconnect(); err != nil {
		t.Fatal(err)
	}
	var report string
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if report = unexpected(leaked(t)); report == "" {
			return
		}
	}
	t.Fatal("leaked goroutines:\n", report)
}

// Prove that the check above can fail.
func TestLeakProfileFindsALeak(t *testing.T) {
	func() {
		blocked := make(chan struct{})
		go func() { <-blocked }()
	}()
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if strings.Contains(leaked(t), "TestLeakProfileFindsALeak") {
			return
		}
	}
	t.Fatal("the profile missed a deliberate leak")
}

// unexpected keeps Gust's own goroutines, except the deliberate leak from an
// earlier repetition of the test below. "leaked" marks a detected one.
func unexpected(report string) string {
	var found []string
	for block := range strings.SplitSeq(report, "\n\n") {
		if strings.Contains(block, "(leaked)") && strings.Contains(block, "gust/internal") && !strings.Contains(block, "TestLeakProfileFindsALeak") {
			found = append(found, block)
		}
	}
	return strings.Join(found, "\n\n")
}
