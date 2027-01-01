package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

type linkPeak struct {
	seen                     map[string]bool
	samples, concurrent, kib int
}

func measureLinks(cmd *exec.Cmd) (linkPeak, error) {
	peak := linkPeak{seen: map[string]bool{}}
	if err := cmd.Start(); err != nil {
		return peak, err
	}
	wait := make(chan error, 1)
	go func() { wait <- cmd.Wait() }()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case err := <-wait:
			return peak, err
		case <-tick.C:
			if err := peak.sample("/proc", strconv.Itoa(cmd.Process.Pid)); err != nil {
				return peak, errors.Join(err, <-wait)
			}
		}
	}
}

// Walk this launcher's descendants only. Each thread can own children. Exits
// during enumeration can be missed, so the peak is an observation.
func (p *linkPeak) sample(proc, root string) error {
	visited := map[string]bool{}
	links, sum := 0, 0
	var visit func(string, bool) error
	visit = func(pid string, inLink bool) error {
		if visited[pid] {
			return nil
		}
		visited[pid] = true
		dir := filepath.Join(proc, pid)
		var crate string
		if !inLink {
			args, _ := os.ReadFile(filepath.Join(dir, "cmdline"))
			crate = thinLink(args)
			inLink = crate != ""
		}
		if inLink {
			data, err := os.ReadFile(filepath.Join(dir, "smaps_rollup"))
			if os.IsPermission(err) {
				return errors.New("cannot read ThinLTO process memory")
			}
			for line := range bytes.Lines(data) {
				if fields := bytes.Fields(line); len(fields) == 3 && string(fields[0]) == "Pss:" && string(fields[2]) == "kB" {
					kib, err := strconv.Atoi(string(fields[1]))
					if err != nil {
						return err
					}
					sum += kib
					if crate != "" {
						links++
						p.seen[crate] = true
					}
					break
				}
			}
		}
		threads, _ := os.ReadDir(filepath.Join(dir, "task"))
		for _, thread := range threads {
			children, _ := os.ReadFile(filepath.Join(dir, "task", thread.Name(), "children"))
			for _, child := range strings.Fields(string(children)) {
				if err := visit(child, inLink); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := visit(root, false); err != nil {
		return err
	}
	if links != 0 {
		p.samples++
		p.concurrent = max(p.concurrent, links)
		p.kib = max(p.kib, sum)
	}
	return nil
}

func thinLink(data []byte) string {
	args := strings.Split(string(data), "\x00")
	if filepath.Base(args[0]) != "rustc" || !slices.Contains(args, "lto=thin") {
		return ""
	}
	var name string
	linked := false
	for i, arg := range args {
		if arg == "--crate-name" && i+1 < len(args) {
			name = args[i+1]
		}
		if emits, ok := strings.CutPrefix(arg, "--emit="); ok {
			linked = slices.Contains(strings.Split(emits, ","), "link")
		}
	}
	if linked && (name == "east" || name == "west") {
		return name
	}
	return ""
}

func TestLinkProcessSampling(t *testing.T) {
	root := t.TempDir()
	write := func(path, data string) {
		t.Helper()
		full := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("1/task/1/children", "2 3 4")
	write("1/task/9/children", "5 6")
	write("2/task/2/children", "7")
	args := "/usr/bin/rustc\x00-C\x00lto=thin\x00--crate-name\x00"
	write("2/cmdline", args+"east\x00--emit=dep-info,link\x00")
	write("2/smaps_rollup", "Rss: 500 kB\nPss: 250 kB\nPss_File: 75 kB\n")
	write("3/cmdline", args+"east\x00--emit=dep-info=inputs.d\x00")
	write("3/smaps_rollup", "Pss: 90 kB\n")
	write("5/cmdline", args+"west\x00--emit=dep-info,link\x00")
	write("5/smaps_rollup", "Pss: 100 kB\n")
	write("7/smaps_rollup", "Pss: 75 kB\n")
	write("8/cmdline", args+"west\x00--emit=dep-info,link\x00")
	write("8/smaps_rollup", "Pss: 999 kB\n")
	peak := linkPeak{seen: map[string]bool{}}
	if err := peak.sample(root, "1"); err != nil || peak.kib != 425 || peak.concurrent != 2 || len(peak.seen) != 2 {
		t.Fatalf("incorrect process sample: %+v, %v", peak, err)
	}
	write("1/task/1/children", "")
	if err := peak.sample(root, "1"); err != nil || peak.kib != 425 || peak.samples != 2 {
		t.Fatalf("lost peak: %+v, %v", peak, err)
	}
}
