// Command goengine is the Go implementation of the matched comparison
// specified in scripts/enginebench/CONTRACT.md.
package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
)

func number(arg string, minimum int) (int, error) {
	n, err := strconv.ParseUint(arg, 10, 31)
	if err != nil || int(n) < minimum {
		return 0, fmt.Errorf("expected an integer >= %d, got %q", minimum, arg)
	}
	return int(n), nil
}

func hashFile(path string, count int, out io.Writer) error {
	var digest key
	for i := range count {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		current := sha256.Sum256(data)
		if i != 0 && current != digest {
			return errors.New("input changed between hash iterations")
		}
		digest = current
	}
	_, err := out.Write(digest[:])
	return err
}

func gzipFile(path string, count int, reuse bool, out io.Writer) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var compressed bytes.Buffer
	var gz *gzip.Writer
	for range count {
		compressed.Reset()
		// Compare a new writer per blob with the production reset strategy.
		// Keep the output buffer identical in both cases.
		if reuse && gz != nil {
			gz.Reset(&compressed)
		} else {
			gz, err = gzip.NewWriterLevel(&compressed, gzip.BestSpeed)
			if err != nil {
				return err
			}
		}
		if _, err := gz.Write(data); err != nil {
			return err
		}
		if err := gz.Close(); err != nil {
			return err
		}
	}
	_, err = out.Write(compressed.Bytes())
	return err
}

func run(ctx context.Context, args []string, in io.Reader, out io.Writer) error {
	switch {
	case len(args) == 8 && args[0] == "coordinator":
		slots, err := number(args[6], 1)
		if err != nil {
			return err
		}
		jobs, err := number(args[7], 0)
		if err != nil {
			return err
		}
		return coordinator(ctx, args[1], args[2], args[3], args[4], args[5], slots, jobs, out)
	case len(args) == 3 && args[0] == "worker":
		if _, err := number(args[2], 0); err != nil {
			return err
		}
		return worker(ctx, args[1], in, out)
	case len(args) == 3 && (args[0] == "hash" || args[0] == "gzip" || args[0] == "gzip-reuse"):
		count, err := number(args[2], 1)
		if err != nil {
			return err
		}
		if args[0] == "hash" {
			return hashFile(args[1], count, out)
		}
		return gzipFile(args[1], count, args[0] == "gzip-reuse", out)
	default:
		return errors.New("usage: goengine coordinator SOCKET PROJECT CLIENT_CACHE WORKER_EXE WORKER_CACHE SLOTS JOBS | worker WORKER_CACHE SLOT | hash FILE COUNT | gzip FILE COUNT | gzip-reuse FILE COUNT")
	}
}

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "goengine:", err)
		os.Exit(1)
	}
}
