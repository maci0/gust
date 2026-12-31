// Package worker exchanges one-shot compiler actions over a full-duplex byte
// stream. Remote methods never accept arbitrary shell commands or file paths
// to read from the client.
package worker

import (
	"bufio"
	"bytes"
	"compress/flate"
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

	"gust/internal/delta"
	"gust/internal/store"
	"gust/internal/zig"
)

const Protocol = 2

const (
	flagCompressed uint32 = 1 << 31
	dictWindow            = 32 << 10
	solidBatchCap         = 4 << 20
	streamChunk           = 64 << 10
	inlineReplyCap        = 256

	blobRaw         byte = 0
	blobFlate       byte = 1
	blobDelta       byte = 2
	blobFlateStream byte = 3
	blobSolid       byte = 4
)

// ErrAction marks a complete worker rejection. The next action can safely
// reuse this connection. Other errors can leave a partially consumed frame.
var ErrAction = errors.New("worker rejected action")

type Hello struct {
	Protocol        int
	Version, ToolID string
}

// Frame prepares the ordinary handshake for a transport that can queue it
// before the worker executable starts. It contains no build or source data.
func (h Hello) Frame() ([]byte, error) {
	var buf bytes.Buffer
	c := NewConn(nil, &buf)
	if err := c.send(h); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

type Ready struct {
	Error  string
	ToolID string
}

type wireFile struct {
	Path string `json:"p"`
	Hash []byte `json:"h"`
	Size int64  `json:"s"`
	Exec bool   `json:"x,omitempty"`
}

func toWireFiles(files []store.File) ([]wireFile, error) {
	out := make([]wireFile, len(files))
	for i, f := range files {
		raw, err := hex.DecodeString(f.Hash)
		if err != nil || len(raw) != sha256.Size {
			return nil, errors.New("invalid file hash")
		}
		out[i] = wireFile{Path: f.Path, Hash: raw, Size: f.Size, Exec: f.Exec}
	}
	return out, nil
}

func fromWireFiles(files []wireFile) ([]store.File, error) {
	out := make([]store.File, len(files))
	for i, f := range files {
		if len(f.Hash) != sha256.Size {
			return nil, errors.New("invalid wire file hash")
		}
		out[i] = store.File{Path: f.Path, Hash: hex.EncodeToString(f.Hash), Size: f.Size, Exec: f.Exec}
	}
	return out, nil
}

type wireAction struct {
	Args            []string   `json:"a"`
	Files           []wireFile `json:"f"`
	SourceDateEpoch string     `json:"e,omitempty"`
}

type wireAnswer struct {
	Error     string     `json:"e,omitempty"`
	Need      [][]byte   `json:"n,omitempty"`
	Hit       bool       `json:"h,omitempty"`
	Reply     []byte     `json:"r,omitempty"`
	ReplyHash []byte     `json:"rh,omitempty"`
	ReplySize int64      `json:"rs,omitempty"`
	Files     []wireFile `json:"f,omitempty"`
}

type fetchReq struct {
	Need       []int  `json:"n,omitempty"`
	Bases      []byte `json:"b,omitempty"`
	NeedReply  bool   `json:"r,omitempty"`
	ReplyBases []byte `json:"rb,omitempty"`
}

type countReader struct {
	r io.Reader
	n int64
}

func (c *countReader) Read(p []byte) (int, error) {
	k, err := c.r.Read(p)
	c.n += int64(k)
	return k, err
}

type countWriter struct {
	w io.Writer
	n int64
}

func (c *countWriter) Write(p []byte) (int, error) {
	k, err := c.w.Write(p)
	c.n += int64(k)
	return k, err
}

type Conn struct {
	cr         *countReader
	cw         *countWriter
	in         *bufio.Reader
	out        *bufio.Writer
	enableDict bool
	sendDict   []byte
	recvDict   []byte
	scratch    []byte
}

func NewConn(in io.Reader, out io.Writer) *Conn {
	var cr *countReader
	var br *bufio.Reader
	if in != nil {
		cr = &countReader{r: in}
		br = bufio.NewReaderSize(cr, 128<<10)
	}
	var cw *countWriter
	var bw *bufio.Writer
	if out != nil {
		cw = &countWriter{w: out}
		bw = bufio.NewWriterSize(cw, 128<<10)
	}
	return &Conn{cr: cr, cw: cw, in: br, out: bw}
}

func (c *Conn) inBytes() int64 {
	if c.cr == nil {
		return 0
	}
	return c.cr.n - int64(c.in.Buffered())
}

func (c *Conn) outBytes() int64 {
	if c.cw == nil {
		return 0
	}
	return c.cw.n + int64(c.out.Buffered())
}

func tailDict(data []byte) []byte {
	if len(data) > dictWindow {
		data = data[len(data)-dictWindow:]
	}
	return bytes.Clone(data)
}

func (c *Conn) send(value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if len(data) == 0 || len(data) > store.MaxRecord {
		return errors.New("control message too large")
	}
	payload := data
	var flags uint32
	if c.enableDict && len(data) > 48 {
		var buf bytes.Buffer
		fw, err := flate.NewWriterDict(&buf, flate.DefaultCompression, c.sendDict)
		if err != nil {
			return err
		}
		if _, err := fw.Write(data); err != nil {
			return err
		}
		if err := fw.Close(); err != nil {
			return err
		}
		if buf.Len() < len(data) {
			payload = buf.Bytes()
			flags = flagCompressed
		}
	}
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], uint32(len(payload))|flags)
	if _, err = c.out.Write(hdr[:]); err != nil {
		return err
	}
	if _, err = c.out.Write(payload); err != nil {
		return err
	}
	if c.enableDict {
		c.sendDict = tailDict(data)
	}
	return c.out.Flush()
}

func (c *Conn) recv(value any) error {
	var hdr [4]byte
	if _, err := io.ReadFull(c.in, hdr[:]); err != nil {
		return err
	}
	rawHdr := binary.BigEndian.Uint32(hdr[:])
	compressed := rawHdr&flagCompressed != 0
	n := rawHdr &^ flagCompressed
	if n == 0 || n > store.MaxRecord || (compressed && !c.enableDict) {
		return errors.New("invalid control message length")
	}
	wire := make([]byte, n)
	if _, err := io.ReadFull(c.in, wire); err != nil {
		if err == io.EOF {
			return io.ErrUnexpectedEOF
		}
		return err
	}
	data := wire
	if compressed {
		fr := flate.NewReaderDict(bytes.NewReader(wire), c.recvDict)
		var err error
		data, err = io.ReadAll(io.LimitReader(fr, store.MaxRecord+1))
		closeErr := fr.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
		if len(data) == 0 || len(data) > store.MaxRecord {
			return errors.New("invalid compressed control message")
		}
	}
	if err := json.Unmarshal(data, value); err != nil {
		return err
	}
	if c.enableDict {
		c.recvDict = tailDict(data)
	}
	return nil
}

func (c *Conn) writeUvarint(v uint64) error {
	var buf [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(buf[:], v)
	_, err := c.out.Write(buf[:n])
	return err
}

func (c *Conn) readUvarint() (uint64, error) {
	v, err := binary.ReadUvarint(c.in)
	if err == io.EOF {
		return 0, io.ErrUnexpectedEOF
	}
	return v, err
}

func flateCompress(data []byte) ([]byte, error) {
	level := flate.DefaultCompression
	if len(data) <= 512<<10 {
		level = flate.BestCompression
	}
	var buf bytes.Buffer
	fw, err := flate.NewWriter(&buf, level)
	if err != nil {
		return nil, err
	}
	if _, err := fw.Write(data); err != nil {
		return nil, err
	}
	if err := fw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (c *Conn) writeBytesBest(data []byte) error {
	if len(data) <= 32 {
		if err := c.out.WriteByte(blobRaw); err != nil {
			return err
		}
		if err := c.writeUvarint(uint64(len(data))); err != nil {
			return err
		}
		_, err := c.out.Write(data)
		return err
	}
	comp, err := flateCompress(data)
	if err != nil {
		return err
	}
	if len(comp) < len(data) {
		if err := c.out.WriteByte(blobFlate); err != nil {
			return err
		}
		if err := c.writeUvarint(uint64(len(comp))); err != nil {
			return err
		}
		_, err := c.out.Write(comp)
		return err
	}
	if err := c.out.WriteByte(blobRaw); err != nil {
		return err
	}
	if err := c.writeUvarint(uint64(len(data))); err != nil {
		return err
	}
	_, err = c.out.Write(data)
	return err
}

type chunkedWriter struct {
	c *Conn
}

func (cw chunkedWriter) Write(p []byte) (int, error) {
	total := 0
	for len(p) > 0 {
		n := min(len(p), streamChunk)
		if err := cw.c.writeUvarint(uint64(n)); err != nil {
			return total, err
		}
		if _, err := cw.c.out.Write(p[:n]); err != nil {
			return total, err
		}
		p = p[n:]
		total += n
	}
	return total, nil
}

type chunkedReader struct {
	c    *Conn
	rem  int64
	done bool
}

func (cr *chunkedReader) Read(p []byte) (int, error) {
	if cr.done {
		return 0, io.EOF
	}
	if cr.rem == 0 {
		n, err := cr.c.readUvarint()
		if err != nil {
			return 0, err
		}
		if n == 0 {
			cr.done = true
			return 0, io.EOF
		}
		if n > store.MaxRecord {
			return 0, errors.New("oversized stream chunk")
		}
		cr.rem = int64(n)
	}
	if int64(len(p)) > cr.rem {
		p = p[:cr.rem]
	}
	k, err := cr.c.in.Read(p)
	cr.rem -= int64(k)
	if err == io.EOF && cr.rem > 0 {
		return k, io.ErrUnexpectedEOF
	}
	return k, err
}

func (c *Conn) writeStream(in io.Reader, size int64) error {
	if err := c.out.WriteByte(blobFlateStream); err != nil {
		return err
	}
	if c.scratch == nil {
		c.scratch = make([]byte, 32<<10)
	}
	fw, err := flate.NewWriter(chunkedWriter{c: c}, flate.DefaultCompression)
	if err != nil {
		return err
	}
	n, err := io.CopyBuffer(fw, io.LimitReader(in, size+1), c.scratch)
	if err != nil {
		return err
	}
	if n != size {
		return errors.New("size changed while streaming")
	}
	if err := fw.Close(); err != nil {
		return err
	}
	return c.writeUvarint(0)
}

func (c *Conn) writeFile(path string, f store.File) error {
	return c.writeOutputBlob(nil, path, f, nil)
}

// writeOutputBlob sends f using the smallest representation among raw, flate,
// and binary delta against the best matching candidate base present in s.
func (c *Conn) writeOutputBlob(s *store.Store, path string, f store.File, baseCandidates []string) error {
	if f.Size > delta.MaxBytes {
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		return c.writeStream(in, f.Size)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if int64(len(data)) != f.Size || store.Sum(data) != f.Hash {
		return fmt.Errorf("blob changed for %q", f.Path)
	}
	if f.Size == 0 {
		if err := c.out.WriteByte(blobRaw); err != nil {
			return err
		}
		return c.writeUvarint(0)
	}

	bestMode := blobRaw
	bestPayload := data
	var bestBase []byte

	if len(data) > 32 {
		comp, err := flateCompress(data)
		if err != nil {
			return err
		}
		if len(comp) < len(bestPayload) {
			bestMode = blobFlate
			bestPayload = comp
		}
	}

	if s != nil && len(baseCandidates) > 0 && f.Size >= 32 {
		var paths []string
		var hashes []string
		for _, bh := range baseCandidates {
			p := s.Blob(bh)
			st, err := os.Lstat(p)
			if err != nil || !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > delta.MaxBytes {
				continue
			}
			// Skip wildly mismatched sizes unless the target itself is small.
			if f.Size > 8192 && (st.Size()*8 < f.Size || st.Size() > f.Size*8) {
				continue
			}
			paths = append(paths, p)
			hashes = append(hashes, bh)
			if len(paths) >= 4 {
				break
			}
		}
		if idx := delta.PickBestBase(data, paths); idx >= 0 {
			baseBytes, err := os.ReadFile(paths[idx])
			if err == nil && store.Sum(baseBytes) == hashes[idx] {
				if patch, err := delta.Encode(baseBytes, data); err == nil {
					if sha256.Size+len(patch) < len(bestPayload) {
						rawBase, err := hex.DecodeString(hashes[idx])
						if err == nil && len(rawBase) == sha256.Size {
							bestMode = blobDelta
							bestBase = rawBase
							bestPayload = patch
						}
					}
				}
			}
		}
	}

	if err := c.out.WriteByte(bestMode); err != nil {
		return err
	}
	if bestMode == blobDelta {
		if _, err := c.out.Write(bestBase); err != nil {
			return err
		}
	}
	if err := c.writeUvarint(uint64(len(bestPayload))); err != nil {
		return err
	}
	_, err = c.out.Write(bestPayload)
	return err
}

func (c *Conn) readFile(s *store.Store, f store.File) error {
	return c.readBlob(s, f, nil)
}

func (c *Conn) readBlob(s *store.Store, f store.File, allowedBases map[string]store.File) error {
	mode, err := c.in.ReadByte()
	if err != nil {
		if err == io.EOF {
			return io.ErrUnexpectedEOF
		}
		return err
	}
	switch mode {
	case blobRaw:
		n, err := c.readUvarint()
		if err != nil {
			return err
		}
		if int64(n) != f.Size {
			return fmt.Errorf("raw blob size mismatch for %q", f.Path)
		}
		return s.Put(f, io.LimitReader(c.in, f.Size))
	case blobFlate:
		n, err := c.readUvarint()
		if err != nil {
			return err
		}
		if n == 0 || n > uint64(store.MaxBytes) || (f.Size > 0 && int64(n) > f.Size+64<<10) {
			return fmt.Errorf("invalid compressed blob length for %q", f.Path)
		}
		lr := &io.LimitedReader{R: c.in, N: int64(n)}
		fr := flate.NewReader(lr)
		putErr := s.Put(f, fr)
		// Drain trailing flate bytes if any, verify exact framing boundary.
		var extra [1]byte
		trail, trailErr := fr.Read(extra[:])
		closeErr := fr.Close()
		if putErr != nil {
			return putErr
		}
		if trail != 0 || trailErr != io.EOF || closeErr != nil || lr.N != 0 {
			return fmt.Errorf("corrupt flate boundary for %q", f.Path)
		}
		return nil
	case blobFlateStream:
		cr := &chunkedReader{c: c}
		fr := flate.NewReader(cr)
		putErr := s.Put(f, fr)
		var extra [1]byte
		trail, trailErr := fr.Read(extra[:])
		closeErr := fr.Close()
		// Consume terminating zero chunk if flate stopped right before it.
		for !cr.done && putErr == nil {
			var sink [1]byte
			if k, rerr := cr.Read(sink[:]); k != 0 || (rerr != nil && rerr != io.EOF) {
				return fmt.Errorf("trailing stream data for %q", f.Path)
			}
		}
		if putErr != nil {
			return putErr
		}
		if trail != 0 || trailErr != io.EOF || closeErr != nil || !cr.done {
			return fmt.Errorf("corrupt stream boundary for %q", f.Path)
		}
		return nil
	case blobDelta:
		if allowedBases == nil || f.Size > delta.MaxBytes {
			return fmt.Errorf("unexpected delta blob for %q", f.Path)
		}
		var rawBase [sha256.Size]byte
		if _, err := io.ReadFull(c.in, rawBase[:]); err != nil {
			if err == io.EOF {
				return io.ErrUnexpectedEOF
			}
			return err
		}
		baseHash := hex.EncodeToString(rawBase[:])
		baseFile, ok := allowedBases[baseHash]
		if !ok {
			return fmt.Errorf("worker selected unadvertised delta base for %q", f.Path)
		}
		n, err := c.readUvarint()
		if err != nil {
			return err
		}
		if n == 0 || int64(n) > f.Size+64<<10 || int64(n) > delta.MaxBytes {
			return fmt.Errorf("invalid delta patch length for %q", f.Path)
		}
		patch := make([]byte, n)
		if _, err := io.ReadFull(c.in, patch); err != nil {
			if err == io.EOF {
				return io.ErrUnexpectedEOF
			}
			return err
		}
		baseBytes, err := os.ReadFile(s.Blob(baseHash))
		if err != nil {
			return err
		}
		if int64(len(baseBytes)) != baseFile.Size || store.Sum(baseBytes) != baseHash {
			return fmt.Errorf("corrupt local delta base %s", baseHash)
		}
		decoded, err := delta.Decode(baseBytes, patch, f.Size)
		if err != nil {
			return fmt.Errorf("decode delta for %q: %w", f.Path, err)
		}
		return s.Put(f, bytes.NewReader(decoded))
	default:
		return fmt.Errorf("unknown blob mode %d for %q", mode, f.Path)
	}
}

// snapshotSmall verifies and reads a regular file under root into memory.
func snapshotSmall(root *os.Root, f store.File) ([]byte, error) {
	info, err := root.Lstat(f.Path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() != f.Size {
		return nil, fmt.Errorf("source changed: %q", f.Path)
	}
	in, err := root.Open(f.Path)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	data := make([]byte, f.Size+1)
	n, err := io.ReadFull(in, data)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return nil, err
	}
	if int64(n) != f.Size || store.Sum(data[:n]) != f.Hash {
		return nil, fmt.Errorf("source changed: %q", f.Path)
	}
	return data[:n], nil
}

// The checkout may change while a VM boots. Verify a stable snapshot before
// sending any bytes of the file. Large embeds use an anonymous temporary file
// so that the client never keeps an extra source cache or buffers gigabytes.
func (c *Conn) upload(s *store.Store, root *os.Root, f store.File) error {
	if f.Size <= 1<<20 {
		data, err := snapshotSmall(root, f)
		if err != nil {
			return err
		}
		return c.writeBytesBest(data)
	}
	info, err := root.Lstat(f.Path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() != f.Size {
		return fmt.Errorf("source changed: %q", f.Path)
	}
	in, err := root.Open(f.Path)
	if err != nil {
		return err
	}
	defer in.Close()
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
	return c.writeStream(snapshot, f.Size)
}

func (c *Conn) uploadBatch(s *store.Store, root *os.Root, needed []store.File) error {
	if len(needed) > 1 {
		var total int64
		allSmall := true
		for _, f := range needed {
			if f.Size > 1<<20 || total+f.Size > solidBatchCap {
				allSmall = false
				break
			}
			total += f.Size
		}
		if allSmall && total > 32 {
			// Verify and snapshot every file before writing any bytes to the wire.
			joined := bytes.NewBuffer(make([]byte, 0, total))
			for _, f := range needed {
				data, err := snapshotSmall(root, f)
				if err != nil {
					return err
				}
				joined.Write(data)
			}
			comp, err := flateCompress(joined.Bytes())
			if err != nil {
				return err
			}
			if int64(len(comp)) < total {
				if err := c.out.WriteByte(blobSolid); err != nil {
					return err
				}
				if err := c.writeUvarint(uint64(len(comp))); err != nil {
					return err
				}
				_, err = c.out.Write(comp)
				return err
			}
		}
	}
	for _, f := range needed {
		if err := c.upload(s, root, f); err != nil {
			return err
		}
	}
	return nil
}

func (c *Conn) readInputBatch(s *store.Store, needed []store.File) error {
	if len(needed) == 0 {
		return nil
	}
	first, err := c.in.Peek(1)
	if err != nil {
		if err == io.EOF {
			return io.ErrUnexpectedEOF
		}
		return err
	}
	if first[0] == blobSolid {
		if len(needed) <= 1 {
			return errors.New("unexpected solid input batch")
		}
		var total int64
		for _, f := range needed {
			total += f.Size
			if total > solidBatchCap {
				return errors.New("oversized solid input batch")
			}
		}
		_, _ = c.in.ReadByte()
		n, err := c.readUvarint()
		if err != nil {
			return err
		}
		if n == 0 || int64(n) > total+64<<10 {
			return errors.New("invalid solid input batch length")
		}
		lr := &io.LimitedReader{R: c.in, N: int64(n)}
		fr := flate.NewReader(lr)
		for _, f := range needed {
			if err := s.Put(f, io.LimitReader(fr, f.Size)); err != nil {
				_ = fr.Close()
				return err
			}
		}
		var extra [1]byte
		trail, trailErr := fr.Read(extra[:])
		closeErr := fr.Close()
		if trail != 0 || trailErr != io.EOF || closeErr != nil || lr.N != 0 {
			return errors.New("corrupt solid input batch boundary")
		}
		return nil
	}
	for _, f := range needed {
		if err := c.readBlob(s, f, nil); err != nil {
			return err
		}
	}
	return nil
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
	c.enableDict = true
	return nil
}

type Outcome struct {
	Result                 store.Result
	Cached                 bool
	Sent, Received         int64
	WireSent, WireReceived int64
}

// Submit is serialized per connection. A worker can request only hashes that
// appeared in this action, never a path of its own choosing.
func (c *Conn) Submit(s *store.Store, p zig.Plan) (out Outcome, err error) {
	if err := store.Validate(p.Files); err != nil {
		return out, err
	}
	startOut := c.outBytes()
	startIn := c.inBytes()
	defer func() {
		out.WireSent = c.outBytes() - startOut
		out.WireReceived = c.inBytes() - startIn
	}()

	wf, err := toWireFiles(p.Files)
	if err != nil {
		return out, err
	}
	req := wireAction{
		Args:            p.Args,
		Files:           wf,
		SourceDateEpoch: p.SourceDateEpoch,
	}
	if err := c.send(req); err != nil {
		return out, err
	}
	var response wireAnswer
	if err := c.recv(&response); err != nil {
		return out, err
	}
	if len(response.Need) > 0 {
		if response.Error != "" || response.Hit || len(response.Reply) != 0 || len(response.ReplyHash) != 0 ||
			len(response.Files) != 0 || len(response.Need) > len(p.Files) {
			return out, errors.New("contradictory worker input request")
		}
		inputs := make(map[string]store.File, len(p.Files))
		for _, f := range p.Files {
			inputs[f.Hash] = f
		}
		needed := make([]store.File, 0, len(response.Need))
		for _, rawHash := range response.Need {
			if len(rawHash) != sha256.Size {
				return out, errors.New("worker requested an invalid hash")
			}
			hash := hex.EncodeToString(rawHash)
			f, ok := inputs[hash]
			if !ok {
				return out, errors.New("worker requested an undeclared input")
			}
			delete(inputs, hash)
			needed = append(needed, f)
		}
		root, err := os.OpenRoot(p.Dir)
		if err != nil {
			return out, err
		}
		defer root.Close()
		if err := c.uploadBatch(s, root, needed); err != nil {
			return out, err
		}
		if err := c.out.Flush(); err != nil {
			return out, err
		}
		for _, f := range needed {
			out.Sent += f.Size
		}
		response = wireAnswer{}
		if err := c.recv(&response); err != nil {
			return out, err
		}
		if response.Hit || len(response.Need) > 0 {
			return out, errors.New("unexpected worker response after upload")
		}
	}
	if response.Error != "" {
		if response.Hit || len(response.Need) != 0 || len(response.Reply) != 0 || len(response.ReplyHash) != 0 || len(response.Files) != 0 {
			return out, errors.New("contradictory worker response")
		}
		return out, fmt.Errorf("%w: %s", ErrAction, response.Error)
	}
	files, err := fromWireFiles(response.Files)
	if err != nil {
		return out, err
	}
	if err := store.Validate(files); err != nil {
		return out, err
	}

	reply := response.Reply
	var replyFile store.File
	needReply := false
	if len(reply) > 0 {
		if len(response.ReplyHash) != 0 || response.ReplySize != 0 {
			return out, errors.New("contradictory worker reply")
		}
		if err := checkReply(p.Action, reply); err != nil {
			return out, err
		}
	} else {
		if len(response.ReplyHash) != sha256.Size || response.ReplySize <= 0 || response.ReplySize > store.MaxRecord {
			return out, errors.New("invalid worker reply metadata")
		}
		replyFile = store.File{Path: "reply" + replyBasisExt, Hash: hex.EncodeToString(response.ReplyHash), Size: response.ReplySize}
		if validBlob(s, replyFile) {
			data, err := os.ReadFile(s.Blob(replyFile.Hash))
			if err == nil && int64(len(data)) == replyFile.Size && store.Sum(data) == replyFile.Hash {
				if err := checkReply(p.Action, data); err != nil {
					return out, err
				}
				reply = data
			} else {
				needReply = true
			}
		} else {
			needReply = true
		}
	}

	// Deduplicate outputs against the client's existing blob store and request
	// only missing unique blobs, advertising compact prefixes of candidate
	// bases already present in the client's store.
	seenHash := make(map[string]bool, len(files))
	var needIdx []int
	var needFiles []store.File
	for i, f := range files {
		if seenHash[f.Hash] {
			continue
		}
		seenHash[f.Hash] = true
		if validBlob(s, f) {
			continue
		}
		needIdx = append(needIdx, i)
		needFiles = append(needFiles, f)
	}

	var fetch fetchReq
	var allowedBases, allowedReplyBases map[string]store.File
	if needReply {
		fetch.NeedReply = true
		fetch.ReplyBases, allowedReplyBases = basisFor(s).candidates(s, p.Action, []store.File{replyFile}, maxReplyHints)
	}
	if len(needIdx) > 0 {
		fetch.Need = needIdx
		fetch.Bases, allowedBases = basisFor(s).candidates(s, p.Action, needFiles, maxBasisHints)
	}
	if err := c.send(fetch); err != nil {
		return out, err
	}
	if needReply {
		if err := c.readBlob(s, replyFile, allowedReplyBases); err != nil {
			return out, err
		}
		data, err := os.ReadFile(s.Blob(replyFile.Hash))
		if err != nil {
			return out, err
		}
		if err := checkReply(p.Action, data); err != nil {
			return out, err
		}
		reply = data
		basisFor(s).record(p.Action, []store.File{replyFile})
	} else if replyFile.Hash != "" {
		basisFor(s).record(p.Action, []store.File{replyFile})
	}
	for _, f := range needFiles {
		if err := c.readBlob(s, f, allowedBases); err != nil {
			return out, err
		}
	}
	for _, f := range files {
		out.Received += f.Size
	}
	basisFor(s).record(p.Action, files)
	out.Cached = response.Hit
	out.Result = store.Result{Reply: reply, Files: files}
	return out, nil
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
