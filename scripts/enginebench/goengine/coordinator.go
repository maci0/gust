package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"
	"syscall"
	"time"

	"gust/internal/shim"
)

var unitName = regexp.MustCompile(`^unit[0-9]+\.zig$`)

type totals struct {
	clientHits, workerHits, launches, objectBytes int64
}

type slot struct {
	cmd    *exec.Cmd
	input  io.WriteCloser
	output io.ReadCloser
	count  totals
}

// Each slot owns exactly one worker until all of the driver's jobs finish.
// The benchmark driver starts a fresh process group for each sample, so its
// hard timeout must reach the workers and compilers as well as the coordinator.
func startSlot(ctx context.Context, exe, cache string, index int) (*slot, error) {
	cmd := exec.CommandContext(ctx, exe, "worker", cache, strconv.Itoa(index))
	cmd.Stderr = os.Stderr
	if syscall.Getpgrp() != os.Getpid() {
		// Standalone runs have no enclosing group owned by the driver.
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.Cancel = func() error {
			err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			if err == syscall.ESRCH {
				return os.ErrProcessDone
			}
			return err
		}
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		in.Close()
		out.Close()
		return nil, err
	}
	return &slot{cmd: cmd, input: in, output: out}, nil
}

func (s *slot) fetch(request []byte) (record, bool, error) {
	if err := writeFrame(s.input, request, nil); err != nil {
		return record{}, false, err
	}
	response, err := readFrame(s.output, 1+recordHead+2, maxFrame)
	if err != nil {
		return record{}, false, err
	}
	if response[0] > 1 {
		return record{}, false, errors.New("invalid worker cache flag")
	}
	entry, err := verifyRecord(response[1:])
	return entry, response[0] == 1, err
}

func (s *slot) handle(conn io.ReadWriter, project, cache string) error {
	dir, args, err := shim.ReadRequest(conn)
	if err != nil {
		return err
	}
	if dir != project || len(args) != 3 || args[0] != "build-obj" || !unitName.MatchString(args[1]) || args[2] != "--listen=-" {
		return errors.New("unexpected project or compiler request")
	}
	request, err := readRegular(filepath.Join(project, args[1]), sha256.Size, sha256.Size+maxSource)
	if err != nil {
		return err
	}
	hash := sha256.Sum256(request[sha256.Size:])
	path := cachePath(cache, hash)
	entry, clientHit, err := lookup(path)
	if err != nil {
		return err
	}
	var workerHit bool
	if !clientHit {
		copy(request, hash[:])
		entry, workerHit, err = s.fetch(request)
		if err != nil {
			return err
		}
		if err := publish(path, entry.raw); err != nil {
			return err
		}
	}
	if err := shim.Reply(conn, entry.reply); err != nil {
		return err
	}
	switch {
	case clientHit:
		s.count.clientHits++
	case workerHit:
		s.count.workerHits++
	default:
		s.count.launches++
	}
	s.count.objectBytes += int64(entry.size)
	return nil
}

func (s *slot) serve(ctx context.Context, cancel context.CancelCauseFunc, requests <-chan net.Conn, project, cache string) {
	for conn := range requests {
		closeOnFailure := context.AfterFunc(ctx, func() { conn.Close() })
		timer := time.AfterFunc(6*time.Minute, func() { cancel(errors.New("worker request timed out")) })
		err := s.handle(conn, project, cache)
		timer.Stop()
		closeOnFailure()
		conn.Close()
		if err != nil {
			cancel(fmt.Errorf("handle shim request: %w", err))
			break
		}
	}
	s.input.Close()
	timer := time.AfterFunc(30*time.Second, func() { cancel(errors.New("worker did not exit after EOF")) })
	defer timer.Stop()
	if err := s.cmd.Wait(); err != nil {
		cancel(fmt.Errorf("wait for worker: %w", err))
	}
}

func accept(ctx context.Context, ln *net.UnixListener, jobs int, requests chan<- net.Conn, out io.Writer) error {
	if _, err := fmt.Fprintln(out, "READY"); err != nil {
		return err
	}
	for range jobs {
		if err := ln.SetDeadline(time.Now().Add(6 * time.Minute)); err != nil {
			return err
		}
		conn, err := ln.Accept()
		if err != nil {
			return err
		}
		select {
		case requests <- conn:
		case <-ctx.Done():
			conn.Close()
			return ctx.Err()
		}
	}
	return nil
}

func coordinator(parent context.Context, socket, project, cache, exe, workerCache string, slots, jobs int, out io.Writer) error {
	parent, stop := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithCancelCause(parent)
	defer cancel(nil)
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: socket, Net: "unix"})
	if err != nil {
		return err
	}
	defer ln.Close()
	stopAccept := context.AfterFunc(ctx, func() { ln.Close() })
	defer stopAccept()
	requests := make(chan net.Conn)
	var workers []*slot
	var wg sync.WaitGroup
	for index := range slots {
		s, err := startSlot(ctx, exe, workerCache, index)
		if err != nil {
			cancel(fmt.Errorf("start worker %d: %w", index, err))
			break
		}
		workers = append(workers, s)
		wg.Go(func() { s.serve(ctx, cancel, requests, project, cache) })
	}
	if ctx.Err() == nil {
		if err := accept(ctx, ln, jobs, requests, out); err != nil {
			cancel(err)
		}
	}
	close(requests)
	wg.Wait()
	if err := context.Cause(ctx); err != nil {
		return err
	}
	var sum totals
	for _, w := range workers {
		sum.clientHits += w.count.clientHits
		sum.workerHits += w.count.workerHits
		sum.launches += w.count.launches
		sum.objectBytes += w.count.objectBytes
	}
	_, err = fmt.Fprintln(out, sum.clientHits, sum.workerHits, sum.launches, sum.objectBytes)
	return err
}
