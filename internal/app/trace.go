package app

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"gust/internal/worker"
	"gust/internal/zig"
)

type event struct {
	Event        string `json:"event"`
	Key          string `json:"key,omitempty"`
	Command      string `json:"command,omitempty"`
	Name         string `json:"name,omitempty"`
	Worker       string `json:"worker,omitempty"`
	Cached       bool   `json:"cached"`
	Sent         int64  `json:"sent_bytes"`
	Received     int64  `json:"received_bytes"`
	WireSent     int64  `json:"wire_sent_bytes,omitempty"`
	WireReceived int64  `json:"wire_received_bytes,omitempty"`
	Duration     int64  `json:"duration_ms"`
	Reason       string `json:"reason,omitempty"`
	Hits         int64  `json:"hits,omitempty"`
	Local        int64  `json:"local,omitempty"`
	Remote       int64  `json:"remote,omitempty"`
	Pass         int64  `json:"pass,omitempty"`
}

func (b *build) report(e event) {
	if b.opts.json {
		data, err := json.Marshal(e)
		if err == nil {
			_, _ = os.Stderr.Write(append(data, '\n'))
		}
		return
	}
	if !b.opts.trace && e.Event != "retry" {
		return
	}
	d := time.Duration(e.Duration) * time.Millisecond
	switch e.Event {
	case "summary":
		fmt.Fprintf(os.Stderr, "gust: summary   %d hits   %d local   %d remote   %d pass-through   %s\n", e.Hits, e.Local, e.Remote, e.Pass, d)
	case "remote":
		fmt.Fprintf(os.Stderr, "gust: remote    %.12s   %s %s   %s   cached=%t   sent=%d   received=%d   wire=%d/%d   %s\n", e.Key, e.Command, e.Name, e.Worker, e.Cached, e.Sent, e.Received, e.WireSent, e.WireReceived, d)
	case "retry":
		fmt.Fprintf(os.Stderr, "gust: retrying %s locally after %s (%s)\n", e.Name, e.Worker, e.Reason)
	case "local", "hit":
		fmt.Fprintf(os.Stderr, "gust: %-9s %.12s   %s %s   %s\n", e.Event, e.Key, e.Command, e.Name, d)
	default:
		fmt.Fprintf(os.Stderr, "gust: %-9s %s\n", e.Event, e.Reason)
	}
}

func (b *build) trace(format string, args ...any) {
	b.report(event{Event: "cache", Reason: fmt.Sprintf(format, args...)})
}

func (b *build) record(start time.Time, kind, key string, p zig.Plan, host string, out worker.Outcome) {
	b.report(event{Event: kind, Key: key, Command: p.Args[0], Name: p.Name, Worker: host, Cached: kind == "hit" || out.Cached, Sent: out.Sent, Received: out.Received, WireSent: out.WireSent, WireReceived: out.WireReceived, Duration: time.Since(start).Milliseconds()})
}

func (b *build) fallback(err error) {
	b.fallbacks.Add(1)
	b.report(event{Event: "pass", Reason: err.Error()})
}
