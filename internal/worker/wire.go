// Package worker exchanges one-shot compiler actions over a full-duplex byte
// stream. Remote methods never accept arbitrary shell commands or file paths
// to read from the client.
package worker

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gust/internal/cppcompile"
	"gust/internal/rustcompile"
	"gust/internal/store"
	"gust/internal/zig"
)

const Protocol = 8

const failureRustCPU = "rust-cpu"
const failureCPPCPU = "cpp-cpu"

// ErrAction marks a complete worker rejection. The next action can safely
// reuse this connection. Other errors can leave a partially consumed frame.
var ErrAction = errors.New("worker rejected action")

type Hello struct {
	Protocol        int
	Version, ToolID string
	Compiler        string `json:",omitempty"`
}

// Frame prepares the ordinary handshake for a transport that can queue it
// before the worker executable starts. It contains no build or source data.
func (h Hello) Frame() ([]byte, error) {
	var buf bytes.Buffer
	c := Conn{out: bufio.NewWriter(&buf)}
	if err := c.send(h); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

type Ready struct {
	Error  string
	ToolID string
	CPUs   int `json:",omitempty"`
}

type answer struct {
	Error                 string
	Failure               string `json:",omitempty"`
	Need                  []string
	Hit                   bool
	Result                store.Result
	Queue, Compile, Stage time.Duration `json:",omitempty"`
}

type Conn struct {
	in  *bufio.Reader
	out *bufio.Writer
	// Each direction processes exactly one gzip member at a time. Reset
	// the codec between files to avoid allocating its tables for every input.
	encoder                 *gzip.Writer
	decoder                 *gzip.Reader
	scratch                 []byte
	cpus                    int
	nativeID                string
	setup                   Outcome            // the native compiler's setup, reported with the next action
	sentFiles               map[store.File]int // numbered by the client
	knownFiles              []store.File       // numbered by the worker
	ConnectTime             time.Duration
	readBytes, writtenBytes int64
}

func NewConn(in io.Reader, out io.Writer) *Conn {
	c := &Conn{}
	c.in = bufio.NewReaderSize(countReader{in, &c.readBytes}, 128<<10)
	c.out = bufio.NewWriterSize(countWriter{out, &c.writtenBytes}, 128<<10)
	return c
}

type countReader struct {
	io.Reader
	total *int64
}

func (r countReader) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	*r.total += int64(n)
	return n, err
}

type countWriter struct {
	io.Writer
	total *int64
}

func (w countWriter) Write(p []byte) (int, error) {
	n, err := w.Writer.Write(p)
	*w.total += int64(n)
	return n, err
}

func (c *Conn) send(value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if len(data) > store.MaxRecord {
		return errors.New("control message too large")
	}
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], uint32(len(data)))
	if _, err = c.out.Write(hdr[:]); err != nil {
		return err
	}
	if _, err = c.out.Write(data); err != nil {
		return err
	}
	return c.out.Flush()
}

func (c *Conn) recv(value any) error {
	var hdr [4]byte
	if _, err := io.ReadFull(c.in, hdr[:]); err != nil {
		return err
	}
	n := binary.BigEndian.Uint32(hdr[:])
	if n == 0 || n > store.MaxRecord {
		return errors.New("invalid control message length")
	}
	data := make([]byte, n)
	if _, err := io.ReadFull(c.in, data); err != nil {
		if err == io.EOF {
			return io.ErrUnexpectedEOF
		}
		return err
	}
	return json.Unmarshal(data, value)
}

// Upload a single gzip member per distinct hash. The receiving reader stops
// exactly at the member boundary, leaving the next frame intact.
func (c *Conn) writeFile(path string, f store.File) error {
	in, err := os.Open(path)
	if err != nil {
		return err
	}
	defer in.Close()
	return c.compress(in, f)
}

func (c *Conn) compress(in io.Reader, f store.File) error {
	if c.encoder == nil {
		gz, err := gzip.NewWriterLevel(c.out, gzip.BestSpeed)
		if err != nil {
			return err
		}
		c.encoder = gz
		c.scratch = make([]byte, 32<<10)
	} else {
		c.encoder.Reset(c.out)
	}
	n, err := io.CopyBuffer(c.encoder, io.LimitReader(in, f.Size+1), c.scratch)
	if err != nil {
		return err
	}
	if n != f.Size {
		return fmt.Errorf("size changed for %q", f.Path)
	}
	return c.encoder.Close()
}

// The checkout may change while a VM boots. Verify a stable snapshot before
// sending any bytes of the file. Large embeds use an anonymous temporary file
// so that the client never keeps an extra source cache or buffers gigabytes.
func (c *Conn) upload(s *store.Store, root *os.Root, f store.File) error {
	path := f.Path
	if root.Name() == "/" {
		// System compilers are often links, such as cc or, on Debian, gcc and
		// as. The hash below still decides what is sent.
		real, err := filepath.EvalSymlinks("/" + path)
		if err != nil {
			return err
		}
		path = strings.TrimPrefix(real, "/")
	}
	info, err := root.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() != f.Size {
		return fmt.Errorf("source changed: %q", f.Path)
	}
	in, err := root.Open(path)
	if err != nil {
		return err
	}
	defer in.Close()
	if f.Size <= 1<<20 {
		data := make([]byte, f.Size+1)
		n, err := io.ReadFull(in, data)
		if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
			return err
		}
		if int64(n) != f.Size || store.Sum(data[:n]) != f.Hash {
			return fmt.Errorf("source changed: %q", f.Path)
		}
		return c.compress(bytes.NewReader(data[:n]), f)
	}
	snapshot, err := os.CreateTemp(filepath.Join(s.Dir, "tmp"), "upload-*")
	if err != nil {
		return err
	}
	defer snapshot.Close()
	if err := os.Remove(snapshot.Name()); err != nil {
		return err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(h, snapshot), io.LimitReader(in, f.Size+1))
	if err != nil {
		return err
	}
	if n != f.Size || hex.EncodeToString(h.Sum(nil)) != f.Hash {
		return fmt.Errorf("source changed: %q", f.Path)
	}
	if _, err := snapshot.Seek(0, io.SeekStart); err != nil {
		return err
	}
	return c.compress(snapshot, f)
}

func (c *Conn) readFile(s *store.Store, f store.File) error {
	if c.decoder == nil {
		c.decoder = new(gzip.Reader)
	}
	if err := c.decoder.Reset(c.in); err != nil {
		return err
	}
	defer c.decoder.Close()
	c.decoder.Multistream(false)
	return s.Put(f, c.decoder)
}

func (c *Conn) Start(h Hello) error {
	if err := c.send(h); err != nil {
		return err
	}
	return c.AwaitReady(h)
}

// AwaitReady validates the worker identity after the caller sent Hello.
// No action can be submitted until this succeeds.
func (c *Conn) AwaitReady(h Hello) error {
	var ready Ready
	if err := c.recv(&ready); err != nil {
		return err
	}
	if ready.Error != "" {
		return errors.New(ready.Error)
	}
	if ready.ToolID != h.ToolID {
		return errors.New("worker toolchain differs")
	}
	c.cpus = ready.CPUs
	return nil
}

// CPUs reports the worker's effective CPU count, or zero for an older peer.
func (c *Conn) CPUs() int { return c.cpus }

type Outcome struct {
	Result                                         store.Result
	Cached                                         bool
	Sent, Received                                 int64
	ToolSent                                       int64
	ToolSetup, Connect                             time.Duration
	WireSent, WireReceived, ToolWireSent           int64
	Send, Receive, Queue, Compile, Schedule, Stage time.Duration
}

// Submit is serialized per connection. A worker can request only hashes that
// appeared in this action, never a path of its own choosing.
func (c *Conn) Submit(s *store.Store, p zig.Plan) (Outcome, error) {
	return c.submit(s, p.Action, p.Dir, p.Files, func(result store.Result) error {
		return checkReply(p.Action, result.Reply)
	})
}

func (c *Conn) SubmitRust(s *store.Store, a rustcompile.Action) (Outcome, error) {
	if a.Toolchain == nil || a.Toolchain.Key() != a.ToolID {
		return Outcome{}, errors.New("missing Rust toolchain manifest")
	}
	if err := c.PrepareNative(s, a.ToolID, a.Toolchain, a.Toolchain.Files); err != nil {
		return Outcome{}, err
	}
	setup, connect := c.setup, c.ConnectTime
	c.setup, c.ConnectTime = Outcome{}, 0
	out, err := c.submit(s, a, "/", a.Files, func(result store.Result) error {
		_, err := a.CheckResult(result)
		return err
	})
	out.ToolSetup, out.ToolSent, out.ToolWireSent, out.Connect = setup.ToolSetup, setup.ToolSent, setup.ToolWireSent, connect
	return out, err
}

// PrepareNative gives the worker the client's compiler, unless this
// connection already did. The first time on a machine can take minutes.
func (c *Conn) PrepareNative(s *store.Store, id string, t any, files []store.File) error {
	if c.nativeID == id {
		return nil
	}
	start, wireStart := time.Now(), c.writtenBytes
	sent, err := c.setupNative(s, t, files)
	if err != nil {
		return err
	}
	c.setup = Outcome{ToolSetup: time.Since(start), ToolSent: sent, ToolWireSent: c.writtenBytes - wireStart}
	c.nativeID = id
	return nil
}

func (c *Conn) SubmitCPP(s *store.Store, t cppcompile.Bundle, p cppcompile.Invocation, a cppcompile.Action) (Outcome, error) {
	if err := c.PrepareNative(s, a.ToolID, t, t.Files); err != nil {
		return Outcome{}, err
	}
	setup, connect := c.setup, c.ConnectTime
	c.setup, c.ConnectTime = Outcome{}, 0
	out, err := c.submit(s, c.packCPP(a), "/", a.Files, func(r store.Result) error { _, err := p.CheckResult(r); return err })
	out.ToolSetup, out.ToolSent, out.ToolWireSent, out.Connect = setup.ToolSetup, setup.ToolSent, setup.ToolWireSent, connect
	return out, err
}

func (c *Conn) setupNative(s *store.Store, t any, files []store.File) (int64, error) {
	if err := c.send(t); err != nil {
		return 0, err
	}
	var transfer Outcome
	response, err := c.receiveAnswer(s, "/", files, &transfer)
	sent := transfer.Sent
	if err != nil {
		return sent, err
	}
	if response.Error != "" {
		return sent, fmt.Errorf("compiler toolchain setup: %s", response.Error)
	}
	if response.Failure != "" || response.Hit || len(response.Result.Reply) != 0 || len(response.Result.Files) != 0 {
		return sent, errors.New("unexpected compiler toolchain setup response")
	}
	return sent, nil
}

func (c *Conn) submit(s *store.Store, action any, dir string, files []store.File, check func(store.Result) error) (Outcome, error) {
	var out Outcome
	if err := store.Validate(files); err != nil {
		return out, err
	}
	wireIn, wireOut := c.readBytes, c.writtenBytes
	start := time.Now()
	if err := c.send(action); err != nil {
		return out, err
	}
	out.Send = time.Since(start)
	response, err := c.receiveAnswer(s, dir, files, &out)
	if err != nil {
		return out, err
	}
	if response.Error != "" {
		if response.Hit || len(response.Need) != 0 || len(response.Result.Reply) != 0 || len(response.Result.Files) != 0 {
			return out, errors.New("contradictory worker response")
		}
		if response.Failure == failureCPPCPU {
			return out, fmt.Errorf("%w: %w", ErrAction, cppcompile.ErrCPU)
		}
		if response.Failure == failureRustCPU {
			return out, fmt.Errorf("%w: %w", ErrAction, rustcompile.ErrCPU)
		}
		return out, fmt.Errorf("%w: %s", ErrAction, response.Error)
	}
	if response.Failure != "" {
		return out, errors.New("worker failure without an error")
	}
	if err := check(response.Result); err != nil {
		return out, err
	}
	if err := store.Validate(response.Result.Files); err != nil {
		return out, err
	}
	start = time.Now()
	for _, f := range response.Result.Files {
		if err := c.readFile(s, f); err != nil {
			return out, err
		}
		out.Received += f.Size
	}
	out.Receive = time.Since(start)
	out.Queue, out.Compile, out.Stage = response.Queue, response.Compile, response.Stage
	out.WireReceived, out.WireSent = c.readBytes-wireIn, c.writtenBytes-wireOut
	out.Cached = response.Hit
	out.Result = response.Result
	return out, nil
}

func (c *Conn) receiveAnswer(s *store.Store, dir string, files []store.File, out *Outcome) (answer, error) {
	var response answer
	if err := c.recv(&response); err != nil {
		return response, err
	}
	if len(response.Need) > 0 {
		if response.Error != "" || response.Failure != "" || response.Hit || len(response.Result.Reply) != 0 ||
			len(response.Result.Files) != 0 || len(response.Need) > len(files) {
			return response, errors.New("contradictory worker input request")
		}
		inputs := make(map[string]store.File, len(files))
		for _, f := range files {
			inputs[f.Hash] = f
		}
		needed := make([]store.File, 0, len(response.Need))
		for _, hash := range response.Need {
			f, ok := inputs[hash]
			if !ok {
				return response, errors.New("worker requested an undeclared input")
			}
			delete(inputs, hash)
			needed = append(needed, f)
		}
		root, err := os.OpenRoot(dir)
		if err != nil {
			return response, err
		}
		defer root.Close()
		start := time.Now()
		for _, f := range needed {
			if err := c.upload(s, root, f); err != nil {
				return response, err
			}
			out.Sent += f.Size
		}
		if err := c.out.Flush(); err != nil {
			return response, err
		}
		out.Send += time.Since(start)
		response = answer{}
		if err := c.recv(&response); err != nil {
			return response, err
		}
		if response.Hit || len(response.Need) > 0 {
			return response, errors.New("unexpected worker response after upload")
		}
	}
	return response, nil
}

// Validate the compiler report independently of the worker. Zig 0.16 reports
// some absolute paths inside the disposable job directory. Resolve those
// relative to the worker's source root without accessing the client's disk.
func checkReply(a zig.Action, data []byte) error {
	report, err := zig.Parse(data, a.Version)
	if err != nil {
		return err
	}
	var root string
	var project bool
	for _, input := range report.Inputs {
		path := input[1:]
		if input[0] == 1 || input[0] == 5 {
			project = true
		}
		if input[0] == 1 && strings.HasPrefix(a.Version, "0.16.") && filepath.IsAbs(path) {
			i := strings.LastIndex(path, "/tmp/job-")
			if i < 0 || filepath.Clean(path) != path {
				return errors.New("invalid absolute worker input")
			}
			job, file, ok := strings.Cut(path[i+len("/tmp/job-"):], "/src/")
			if !ok || job == "" || strings.Trim(job, "0123456789") != "" || file == "" {
				return errors.New("invalid worker input directory")
			}
			jobRoot := strings.TrimSuffix(path, "/"+file)
			if root != "" && jobRoot != root {
				return errors.New("inconsistent worker input directory")
			}
			root = jobRoot
		} else if !fs.ValidPath(path) || path == "." {
			return errors.New("invalid worker input path")
		}
	}
	if !project {
		return errors.New("worker did not report any project inputs")
	}
	if root == "" {
		root = "/src"
	}
	return a.CheckInputs(report, root, "/cache")
}
