package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Unlike the general replay command, the historical suite has an exact
// roster and repetition count. A missing complete round must fail here too.
func TestArchivedBlocks(t *testing.T) {
	doc, err := os.ReadFile(filepath.Join("..", "..", "docs", "reports", "delegation.md"))
	if err != nil {
		t.Fatal(err)
	}
	var first []byte
	for _, block := range []string{"installed", "installed-repeat", "recording"} {
		t.Run(block, func(t *testing.T) {
			path := filepath.Join("..", "..", "docs", "reports", "delegate-"+block+".jsonl")
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if block == "installed" {
				first = data
			} else if bytes.Equal(first, data) {
				t.Fatal("duplicate archive")
			}
			var replay, canonical bytes.Buffer
			if err := analyze(bytes.NewReader(data), &replay); err != nil {
				t.Fatal(err)
			}
			dec := json.NewDecoder(bytes.NewReader(data))
			enc := json.NewEncoder(&canonical)
			for _, tool := range []string{"make", "cargo"} {
				var rows []sample
				want := sample{Mode: "installed", Tool: tool, Actions: 32, Jobs: 4}
				if tool == "cargo" {
					want.Jobs = 1
				}
				if block == "recording" {
					want.Mode = "recording"
				} else {
					if tool == "cargo" {
						want.Actions = 1
					}
					want.Hits = want.Actions
				}
				for round := range 36 {
					for pos, v := range order[round%len(order)] {
						var got sample
						if err := dec.Decode(&got); err != nil {
							t.Fatalf("%s round %d position %d: %v", tool, round, pos, err)
						}
						want.Round, want.Position, want.Variant = round, pos, names[v]
						want.Wall = got.Wall
						if got != want || got.Wall <= 0 {
							t.Fatalf("got %+v, expected %+v", got, want)
						}
						rows = append(rows, got)
						if err := enc.Encode(want); err != nil {
							t.Fatal(err)
						}
					}
				}
				// Check what readers see against the archived measurements.
				// No threshold applies to new measurements.
				stats := summarize(rows)
				var row strings.Builder
				fmt.Fprintf(&row, "](delegate-%s.jsonl) |", block)
				for _, s := range stats {
					fmt.Fprintf(&row, " %.2f / %.2f |", s.p50, s.p95)
				}
				fmt.Fprintf(&row, " %+.2f | %d/36 |", stats[2].delta, stats[2].faster)
				if !strings.Contains(string(doc), row.String()) {
					t.Errorf("missing %s result in delegation.md: %s", tool, row.String())
				}
			}
			// The only permitted text is a fixed enumeration of mode,
			// driver and variant names. No paths, raw traces or extra fields.
			if !bytes.Equal(canonical.Bytes(), data) {
				t.Fatal("noncanonical archive or unexpected extra records")
			}
		})
	}
}
