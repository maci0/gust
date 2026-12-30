package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"debug/elf"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gust/internal/shim"
	"gust/internal/zig"
)

// Reuse the test executable as the worker process. No test runner chatter may
// appear on stdout once the real transport has started.
func TestMain(m *testing.M) {
	if len(os.Args) == 4 && os.Args[1] == "worker" {
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func sample(reply, object []byte) []byte {
	body := binary.LittleEndian.AppendUint32(nil, uint32(len(reply)))
	body = append(body, reply...)
	body = append(body, object...)
	digest := sha256.Sum256(body)
	return append(digest[:], body...)
}

func TestRecordGuards(t *testing.T) {
	entry := sample([]byte{1, 2, 3}, []byte("object"))
	r, err := verifyRecord(entry)
	if err != nil || !bytes.Equal(r.reply, []byte{1, 2, 3}) || r.size != 6 {
		t.Fatal(r, err)
	}
	corrupt := bytes.Clone(entry)
	corrupt[len(corrupt)-1] ^= 1
	for _, data := range [][]byte{corrupt, entry[:3], entry[:len(entry)-1], sample(nil, []byte("object")), sample([]byte("reply"), nil)} {
		if _, err := verifyRecord(data); err == nil {
			t.Fatalf("accepted invalid %d-byte record", len(data))
		}
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "data")
	if err := os.WriteFile(path, corrupt, 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := lookup(path); err == nil {
		t.Fatal("treated corruption as cache miss")
	}
	if err := os.Symlink(path, filepath.Join(dir, "unit0.zig")); err != nil {
		t.Fatal(err)
	}
	if _, err := readRegular(filepath.Join(dir, "unit0.zig"), 0, maxSource); err == nil {
		t.Fatal("followed a symlink")
	}
}

func TestWorkerFrames(t *testing.T) {
	input := []byte("source")
	hash := sha256.Sum256(input)
	dir := t.TempDir()
	body := sample([]byte{1, 2, 3}, []byte("object"))
	if err := publish(cachePath(dir, hash), body); err != nil {
		t.Fatal(err)
	}
	var request, reply bytes.Buffer
	if err := writeFrame(&request, append(hash[:], input...), nil); err != nil {
		t.Fatal(err)
	}
	data := request.Bytes()
	for i := 1; i < len(data); i++ {
		if err := worker(t.Context(), dir, bytes.NewReader(data[:i]), io.Discard); err == nil {
			t.Fatalf("accepted truncated %d-byte frame", i)
		}
	}
	for _, n := range []uint32{0, 31, sha256.Size + maxSource + 1} {
		in := bytes.NewReader(binary.LittleEndian.AppendUint32(nil, n))
		if err := worker(t.Context(), dir, in, io.Discard); err == nil {
			t.Fatalf("accepted length %d", n)
		}
	}
	if err := worker(t.Context(), dir, bytes.NewReader(data), &reply); err != nil {
		t.Fatal(err)
	}
	if int(binary.LittleEndian.Uint32(reply.Bytes())) != len(body)+1 || reply.Bytes()[4] != 1 || !bytes.Equal(reply.Bytes()[5:], body) {
		t.Fatal("incorrect hit response")
	}
	data[4] ^= 1
	if err := worker(t.Context(), dir, bytes.NewReader(data), io.Discard); err == nil {
		t.Fatal("accepted a forged source key")
	}
}

type duplex struct {
	io.Reader
	io.Writer
}

func TestMalformedShim(t *testing.T) {
	project, dir := t.TempDir(), t.TempDir()
	content := []byte("source")
	if err := os.WriteFile(filepath.Join(project, "unit1.zig"), content, 0600); err != nil {
		t.Fatal(err)
	}
	if err := publish(cachePath(dir, sha256.Sum256(content)), sample([]byte("reply"), []byte("object"))); err != nil {
		t.Fatal(err)
	}
	valid := []string{"build-obj", "unit1.zig", "--listen=-"}
	for _, test := range []struct {
		cwd  string
		args []string
		ack  byte
	}{
		{project, valid, 0},
		{dir, valid, 1},
		{project, []string{"build-obj", "../unit1.zig", "--listen=-"}, 1},
		{project, []string{"build-obj", "unit1.zig", "--listen=-", ""}, 1},
		{project, []string{"build-exe", "unit1.zig", "--listen=-"}, 1},
		{project, []string{"build-obj", "unit1.zig", "--listen=+1"}, 1},
	} {
		var request bytes.Buffer
		if err := shim.WriteRequest(&request, test.cwd, test.args); err != nil {
			t.Fatal(err)
		}
		request.WriteByte(test.ack)
		var s slot
		if err := s.handle(duplex{&request, io.Discard}, project, dir); err == nil || s.count != (totals{}) {
			t.Fatal("accepted a malformed request")
		}
	}
}

func TestComponents(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sample")
	data := bytes.Repeat([]byte("compressible source file\n"), 4096)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	var first []byte
	for _, mode := range []string{"hash", "gzip", "gzip-reuse"} {
		var output bytes.Buffer
		if err := run(t.Context(), []string{mode, path, "3"}, nil, &output); err != nil {
			t.Fatal(err)
		}
		if mode == "hash" {
			if !bytes.Equal(output.Bytes(), sum[:]) {
				t.Fatal("wrong hash")
			}
			continue
		}
		if first == nil {
			first = bytes.Clone(output.Bytes())
		} else if !bytes.Equal(first, output.Bytes()) {
			t.Fatal("modes produced different gzip members")
		}
		r, err := gzip.NewReader(&output)
		if err != nil {
			t.Fatal(err)
		}
		r.Multistream(false)
		got, err := io.ReadAll(r)
		if err != nil || !bytes.Equal(got, data) || output.Len() != 0 {
			t.Fatalf("%s must return exactly one complete member: %v", mode, err)
		}
		if err := r.Close(); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"worker", path, "-1"}, {"hash", path, "0"}, {"gzip", path, "nan"}, {}, {"coordinator"}} {
		if run(t.Context(), args, nil, io.Discard) == nil {
			t.Fatalf("accepted %v", args)
		}
	}
}

func submit(ctx context.Context, project, socket, name, shimExe string) ([]byte, error) {
	argv := []string{"build-obj", name, "--listen=-"}
	if shimExe != "" {
		cmd := exec.CommandContext(ctx, shimExe, argv...)
		cmd.Dir = project
		cmd.Env = append(os.Environ(), "GUST_INTERNAL_SOCKET="+socket, "GUST_INTERNAL_ZIG="+filepath.Join(project, "missing"))
		cmd.Stdin = bytes.NewReader(zig.UpdateExit[:])
		cmd.Stderr = os.Stderr
		return cmd.Output()
	}
	client, err := net.DialTimeout("unix", socket, 5*time.Second)
	if err != nil {
		return nil, err
	}
	defer client.Close()
	if deadline, ok := ctx.Deadline(); ok {
		_ = client.SetDeadline(deadline)
	}
	if err := shim.WriteRequest(client, project, argv); err != nil {
		return nil, err
	}
	reply, err := shim.ReadReply(client)
	if err != nil {
		return nil, err
	}
	_, err = client.Write([]byte{shim.Ack})
	return reply, err
}

func TestCoordinator(t *testing.T) { testCoordinator(t, false) }

func TestRealCompiler(t *testing.T) {
	name := os.Getenv("GUST_TEST_ZIG")
	if name == "" {
		t.Skip("set GUST_TEST_ZIG=zig to run a real Zig 0.17.1 worker")
	}
	path, err := exec.LookPath(name)
	if err != nil {
		t.Fatal(err)
	}
	path, err = filepath.Abs(path)
	if err != nil {
		t.Fatal(err)
	}
	version, err := exec.CommandContext(t.Context(), path, "version").Output()
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(version)) != "0.17.1" {
		t.Skip("the benchmark compiler is Zig 0.17.1")
	}
	bin := t.TempDir()
	if err := os.Symlink(path, filepath.Join(bin, "zig")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	testCoordinator(t, true)
}

func testCoordinator(t *testing.T, real bool) {
	const n = 2
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	workerExe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	shimExe := os.Getenv("GUST_TEST_SHIM")
	if shimExe != "" {
		shimExe, err = filepath.Abs(shimExe)
		if err != nil {
			t.Fatal(err)
		}
	}
	project, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	client, server := t.TempDir(), t.TempDir()
	socketDir, err := os.MkdirTemp("", "gust-engine-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(socketDir)
	socket := filepath.Join(socketDir, "s")
	var hashes [n]key
	for i := range n {
		data := []byte(fmt.Sprintf("export fn value() u32 { return %d; }\n", i+1))
		hashes[i] = sha256.Sum256(data)
		if err := os.WriteFile(filepath.Join(project, fmt.Sprintf("unit%d.zig", i)), data, 0600); err != nil {
			t.Fatal(err)
		}
		if !real {
			if err := publish(cachePath(server, hashes[i]), sample([]byte("reply"), []byte{byte(i)})); err != nil {
				t.Fatal(err)
			}
		}
	}
	r, w := io.Pipe()
	defer r.Close()
	done := make(chan error, 1)
	go func() {
		err := coordinator(ctx, socket, project, client, workerExe, server, n, 2*n, w)
		w.CloseWithError(err)
		done <- err
	}()
	stream := bufio.NewReader(r)
	if line, err := stream.ReadString('\n'); line != "READY\n" || err != nil {
		t.Fatalf("readiness: %q %v", line, err)
	}
	var size int
	for range 2 {
		var wg sync.WaitGroup
		var replies [n][]byte
		var failures [n]error
		for i := range n {
			wg.Go(func() {
				replies[i], failures[i] = submit(ctx, project, socket, fmt.Sprintf("unit%d.zig", i), shimExe)
			})
		}
		wg.Wait()
		for i := range n {
			if failures[i] != nil {
				t.Fatal(failures[i])
			}
			record, ok, err := lookup(cachePath(client, hashes[i]))
			if err != nil || !ok || !bytes.Equal(record.reply, replies[i]) {
				t.Fatalf("client entry: %v %v", ok, err)
			}
			persisted, err := os.ReadFile(cachePath(server, hashes[i]))
			if err != nil || !bytes.Equal(persisted, record.raw) {
				t.Fatal("different worker and client entries", err)
			}
			size += record.size
			if real {
				if _, err := zig.Parse(replies[i], "0.17.1"); err != nil {
					t.Fatal(err)
				}
				obj, err := elf.NewFile(bytes.NewReader(record.raw[len(record.raw)-record.size:]))
				if err != nil {
					t.Fatal(err)
				}
				if obj.Type != elf.ET_REL || obj.Machine != elf.EM_X86_64 {
					t.Fatal("unexpected ELF object")
				}
				obj.Close()
			}
		}
	}
	got, err := io.ReadAll(stream)
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	workerHits, launches := n, 0
	if real {
		workerHits, launches = 0, n
	}
	want := fmt.Sprintf("%d %d %d %d\n", n, workerHits, launches, size)
	if string(got) != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if _, err := os.Stat(socket); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("coordinator socket left behind")
	}
	for _, dir := range []string{client, server} {
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != n {
			t.Fatal("temporary files left behind", dir, err)
		}
	}
}
