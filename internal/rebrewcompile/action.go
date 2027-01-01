// Package rebrewcompile validates the private Rebrew compiler handoff.
package rebrewcompile

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"debug/pe"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"path"
	"regexp"
	"strings"

	"gust/internal/repro"
)

const (
	Version = 1
	// Base64 and JSON overhead are included in the message limit.
	MaxMessage = 32 << 20
)

type Action struct {
	Version         int                `json:"version"`
	Profile         string             `json:"profile"`
	Image           string             `json:"image"`
	Runner          string             `json:"runner"`
	Args            []string           `json:"argv"`
	TimeoutMS       int                `json:"timeout_ms"`
	Inputs          map[string][]byte  `json:"inputs"`
	Outputs         []string           `json:"outputs"`
	SourceDateEpoch string             `json:"source_date_epoch,omitempty"`
	ProjectInputs   *map[string][]byte `json:"project_inputs,omitempty"`
}

type Output struct {
	Data   []byte `json:"data"`
	SHA256 string `json:"sha256"`
}

type Result struct {
	Decision string            `json:"decision"`
	Image    string            `json:"image,omitempty"`
	ExitCode int               `json:"exit_code"`
	Stdout   string            `json:"stdout,omitempty"`
	Stderr   string            `json:"stderr,omitempty"`
	Outputs  map[string]Output `json:"outputs,omitempty"`
}

var (
	imagePattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	pathPattern  = regexp.MustCompile(`^[a-zA-Z0-9_. /-]+$`)
)

func workPath(name string) bool {
	if name == "." || !fs.ValidPath(name) || !pathPattern.MatchString(name) {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		// Win32 aliases names with trailing spaces or dots.
		if strings.HasPrefix(part, ".") || strings.TrimRight(part, ". ") != part {
			return false
		}
		stem, _, _ := strings.Cut(strings.ToUpper(part), ".")
		switch stem {
		case "CON", "PRN", "AUX", "NUL":
			return false
		}
		if len(stem) == 4 && (strings.HasPrefix(stem, "COM") || strings.HasPrefix(stem, "LPT")) && stem[3] >= '0' && stem[3] <= '9' {
			return false
		}
	}
	return true
}

// Validate checks the envelope and transfer boundary. Rebrew still has to
// admit the compiler invocation and its complete read set before submitting it.
func (a Action) Validate() error {
	if (a.Version != Version && a.Version != 2) || a.Runner != "wine" || !imagePattern.MatchString(a.Image) || a.TimeoutMS < 1 || a.TimeoutMS > 600_000 {
		return errors.New("unsupported Rebrew compiler envelope")
	}
	if (a.Version == 2) != (a.ProjectInputs != nil) {
		return errors.New("invalid Rebrew project header envelope")
	}
	if a.ProjectInputs != nil {
		seen := make(map[string]bool, len(*a.ProjectInputs))
		for name, data := range *a.ProjectInputs {
			root, _, _ := strings.Cut(name, "/")
			fold := strings.ToLower(name)
			if (root != "src" && root != "references") || !workPath(name) || seen[fold] || bytes.IndexByte(data, 0) >= 0 {
				return errors.New("unsafe Rebrew project header")
			}
			switch path.Ext(fold) {
			case ".h", ".hpp", ".hxx", ".inl", ".inc":
			default:
				return errors.New("unsupported Rebrew project header type")
			}
			seen[fold] = true
		}
	}
	switch a.Profile {
	case "msvc-6.0-sp5", "msvc-6.0-sp5-pp", "msvc-6.0-sp5-crt":
	default:
		return errors.New("unsupported Rebrew compiler profile")
	}
	if a.SourceDateEpoch != "" {
		if err := repro.ValidateSourceDateEpoch(a.SourceDateEpoch); err != nil {
			return errors.New("invalid Rebrew source date epoch")
		}
	}
	if len(a.Args) == 0 || len(a.Inputs) == 0 || len(a.Outputs) == 0 {
		return errors.New("missing Rebrew arguments, inputs or outputs")
	}
	paths := make(map[string]bool, len(a.Inputs)+len(a.Outputs))
	for name := range a.Inputs {
		if !workPath(name) || paths[strings.ToLower(name)] {
			return errors.New("unsafe or repeated Rebrew input path")
		}
		switch strings.ToLower(path.Ext(name)) {
		case ".c", ".cc", ".cpp", ".cxx", ".h", ".hh", ".hpp", ".hxx", ".inc", ".inl", ".rsp":
		default:
			return errors.New("unsupported Rebrew input type")
		}
		paths[strings.ToLower(name)] = true
	}
	for _, name := range a.Outputs {
		if !workPath(name) || !strings.EqualFold(path.Ext(name), ".obj") || paths[strings.ToLower(name)] {
			return errors.New("unsafe or repeated Rebrew output path")
		}
		paths[strings.ToLower(name)] = true
	}
	return nil
}

// Validate rejects substituted, malformed or undeclared objects. A real
// compiler failure may return a subset of a batch's declared objects.
func (r Result) Validate(a Action) error {
	if r.Decision != "compiled" || r.Image != a.Image || r.ExitCode < 0 || r.ExitCode > 255 {
		return errors.New("invalid Rebrew compiler result")
	}
	if r.ExitCode == 0 && len(r.Outputs) != len(a.Outputs) {
		return errors.New("missing Rebrew objects")
	}
	allowed := make(map[string]bool, len(a.Outputs))
	for _, name := range a.Outputs {
		allowed[name] = true
	}
	for name, output := range r.Outputs {
		sum := sha256.Sum256(output.Data)
		if !allowed[name] || output.SHA256 != hex.EncodeToString(sum[:]) {
			return errors.New("undeclared or damaged Rebrew object")
		}
		file, err := pe.NewFile(bytes.NewReader(output.Data))
		if err != nil || file.Machine != pe.IMAGE_FILE_MACHINE_I386 || file.OptionalHeader != nil || len(file.Sections) == 0 {
			return errors.New("expected an i386 COFF object from Rebrew")
		}
		for _, section := range file.Sections {
			if section.Offset != 0 && uint64(section.Offset)+uint64(section.Size) > uint64(len(output.Data)) {
				return errors.New("truncated Rebrew object section")
			}
		}
	}
	return nil
}

// ReadMessage reads exactly one newline-delimited value without admitting
// unknown fields or an unbounded allocation from a peer.
func ReadMessage(reader io.Reader, value any) error {
	return ReadFrame(reader, value, MaxMessage)
}

func ReadFrame(reader io.Reader, value any, limit int64) error {
	line, err := bufio.NewReader(io.LimitReader(reader, limit+1)).ReadBytes('\n')
	if err != nil || int64(len(line)) > limit {
		return errors.New("incomplete or oversized Rebrew message")
	}
	decoder := json.NewDecoder(bytes.NewReader(line))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("trailing Rebrew message data")
	}
	return nil
}
