package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"gust/internal/zig"
)

type variant string

// Ordered positions are shim, coordinator and worker.
const all = "GGG,ZGG,GZG,GGZ,ZZG,ZGZ,GZZ,ZZZ"

type scenario struct {
	label                 string
	count, client, worker int
}

func cases(n, cold int) []scenario {
	return []scenario{
		{"client", n, n, 0},
		{"worker", n, 0, n},
		{"partial", n, n - 1, 0},
		{"compile", cold, 0, 0},
	}
}

type sample struct {
	Host       string  `json:"host"`
	Large      bool    `json:"large"`
	Tuned      bool    `json:"tuned"`
	Scenario   string  `json:"scenario"`
	Variant    variant `json:"variant"`
	Round      int     `json:"round"`
	Slots      int     `json:"slots"`
	Jobs       int     `json:"jobs"`
	ClientHits int     `json:"client_hits"`
	WorkerHits int     `json:"worker_hits"`
	Compiles   int     `json:"compiles"`
	Bytes      int     `json:"object_bytes"`
	ReadyUS    int64   `json:"ready_us"`
	WallUS     int64   `json:"wall_us"`
}

func (s *suite) seedDir(dir string, n int) error {
	if err := os.Mkdir(dir, 0700); err != nil {
		return err
	}
	for _, j := range s.jobs[:n] {
		raw, err := os.ReadFile(filepath.Join(s.seed, j.key))
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, j.key), raw, 0600); err != nil {
			return err
		}
	}
	return nil
}

func (s *suite) invoke(ctx context.Context, name, socket string, j job) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, "build-obj", j.name, "--listen=-")
	cmd.Dir = s.project
	cmd.Env = append(os.Environ(), "GUST_INTERNAL_SOCKET="+socket, "GUST_INTERNAL_ZIG="+filepath.Join(s.root, "missing"))
	cmd.Stdin = bytes.NewReader(zig.UpdateExit[:])
	cmd.Stderr = os.Stderr
	return cmd.Output()
}

func (s *suite) attempt(ctx context.Context, v variant, phase scenario, round int) (sample, error) {
	m := sample{Scenario: phase.label, Round: round, Slots: s.slots, Jobs: phase.count, Variant: v}
	d, err := os.MkdirTemp(s.root, "r-")
	if err != nil {
		return m, err
	}
	defer os.RemoveAll(d)
	addr := filepath.Join(d, "s")
	client, worker := filepath.Join(d, "c"), filepath.Join(d, "w")
	if err := s.seedDir(client, phase.client); err != nil {
		return m, err
	}
	if err := s.seedDir(worker, phase.worker); err != nil {
		return m, err
	}
	coordinator := s.bins[string(v[1])]
	workerExe := s.bins[string(v[2])]
	if s.network {
		workerExe, err = os.Executable()
		if err != nil {
			return m, err
		}
		if phase.label == "compile" {
			if err := s.fresh(v, round, phase.count); err != nil {
				return m, err
			}
		}
	}
	interposer := s.bins["shim"+string(v[0])]
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, coordinator, "coordinator", addr, s.project, client, workerExe, worker, strconv.Itoa(s.slots), strconv.Itoa(phase.count))
	if s.network {
		cmd.Env = append(os.Environ(), "GUST_BENCH_BRIDGE="+filepath.Join(s.root, string(v[2])))
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
	cmd.Stderr = os.Stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return m, err
	}
	replies := make([][]byte, phase.count)
	start := time.Now()
	if err := cmd.Start(); err != nil {
		return m, err
	}
	stop := func() { cancel(); _ = cmd.Wait() }
	buf := bufio.NewReader(stdout)
	line, err := buf.ReadString('\n')
	if err != nil || line != "READY\n" {
		stop()
		return m, fmt.Errorf("expected coordinator READY, got %q (%v)", line, err)
	}
	m.ReadyUS = time.Since(start).Microseconds()
	err = parallel(ctx, phase.count, s.slots, func(ctx context.Context, i int) error {
		reply, err := s.invoke(ctx, interposer, addr, s.jobs[i])
		replies[i] = reply
		return err
	})
	if err != nil {
		stop()
		return m, err
	}
	end, err := io.ReadAll(io.LimitReader(buf, 4096))
	if err != nil {
		stop()
		return m, err
	}
	if err := cmd.Wait(); err != nil {
		return m, fmt.Errorf("coordinator failed: %w", err)
	}
	m.WallUS = time.Since(start).Microseconds()
	if err := checkCounts(string(end), phase, &m); err != nil {
		return m, err
	}
	var total int
	for i, j := range s.jobs[:phase.count] {
		data, err := os.ReadFile(filepath.Join(client, j.key))
		if err != nil {
			return m, err
		}
		size, err := verifyRecord(data, replies[i], j)
		if err != nil {
			return m, fmt.Errorf("verify %s: %w", j.name, err)
		}
		if i >= phase.client && !s.network {
			w, err := os.ReadFile(filepath.Join(worker, j.key))
			if err != nil || !bytes.Equal(w, data) {
				return m, fmt.Errorf("worker record differs for %s", j.name)
			}
		}
		total += size
	}
	if m.Bytes != total {
		return m, fmt.Errorf("expected %d object bytes, got %d", total, m.Bytes)
	}
	for path, want := range map[string]int{client: phase.count, worker: phase.count - phase.client} {
		if s.network && path == worker {
			continue
		}
		list, err := os.ReadDir(path)
		if err != nil || len(list) != want {
			return m, fmt.Errorf("unexpected cache entries: expected %d in %s", want, filepath.Base(path))
		}
	}
	return m, nil
}

func checkCounts(line string, p scenario, m *sample) error {
	fields := strings.Fields(line)
	if len(fields) != 4 {
		return fmt.Errorf("bad coordinator counters %q", line)
	}
	for i, dst := range []*int{&m.ClientHits, &m.WorkerHits, &m.Compiles, &m.Bytes} {
		n, err := strconv.Atoi(fields[i])
		if err != nil || n < 0 {
			return fmt.Errorf("invalid count %q", fields[i])
		}
		*dst = n
	}
	if m.ClientHits != p.client || m.WorkerHits != p.worker || m.Compiles != p.count-p.client-p.worker {
		return fmt.Errorf("unexpected cache behavior: %s", line)
	}
	return nil
}
