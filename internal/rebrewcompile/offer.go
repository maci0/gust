package rebrewcompile

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"gust/internal/repro"
)

const OfferProtocol = "rebrew-compile-action"

const (
	MaxOffer         = 4 << 20
	MaxOfferRequest  = 32 << 20
	MaxOfferResponse = 64 << 20
	maxOfferData     = 24 << 20
	maxOfferFile     = 8 << 20
	maxOfferObjects  = 40 << 20
)

type Offer struct {
	Protocol    string                `json:"protocol"`
	Version     int                   `json:"version"`
	Toolchain   string                `json:"toolchain"`
	Image       string                `json:"image"`
	Runner      string                `json:"runner"`
	Args        []string              `json:"argv"`
	Env         map[string]string     `json:"env"`
	CWD         string                `json:"cwd"`
	ProjectRoot *string               `json:"project_root,omitempty"`
	TimeoutMS   int                   `json:"timeout_ms"`
	Inputs      map[string]OfferInput `json:"inputs"`
	Directories []string              `json:"directories"`
	Outputs     []string              `json:"outputs"`
}

type OfferInput struct {
	Host   string  `json:"host,omitempty"`
	SHA256 string  `json:"sha256"`
	Size   int     `json:"size"`
	Data   *[]byte `json:"data,omitempty"`
}

type OfferResult struct {
	Version  int               `json:"version"`
	Decision string            `json:"decision"`
	Image    string            `json:"image,omitempty"`
	ExitCode int               `json:"exit_code"`
	Stdout   string            `json:"stdout"`
	Stderr   string            `json:"stderr"`
	Outputs  map[string]Output `json:"outputs,omitempty"`
}

var sandboxEnv = map[string]string{
	"HOME": "/home/rebrew", "WINEPREFIX": "/opt/wineprefix",
	"PATH":      "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
	"WINEDEBUG": "-all", "SDL_VIDEODRIVER": "dummy", "WINEDLLOVERRIDES": "msvcrt=n,b",
	"XDG_CACHE_HOME": "/tmp", "LC_ALL": "C", "TZ": "UTC0", "ZERO_AR_DATE": "1",
	"REBREW_RUNNER": "wine",
}

func (a Offer) validateEnvironment() bool {
	if a.Env["HOME"] != "/home/rebrew" || a.Env["WINEPREFIX"] != "/opt/wineprefix" {
		return false
	}
	for name, value := range a.Env {
		if len(value) > 32768 {
			return false
		}
		switch name {
		case "INCLUDE", "LIB":
			for item := range strings.SplitSeq(value, ";") {
				item = strings.ReplaceAll(strings.TrimPrefix(item, "Z:"), `\`, "/")
				if !strings.HasPrefix(item, "/opt/") || !workPath(strings.TrimPrefix(item, "/")) {
					return false
				}
			}
		case "SOURCE_DATE_EPOCH":
			if repro.ValidateSourceDateEpoch(value) != nil {
				return false
			}
		default:
			if allowed, ok := sandboxEnv[name]; !ok || allowed != value {
				return false
			}
		}
	}
	return true
}

func guestPath(name string) bool {
	relative, absolute := strings.CutPrefix(name, "/")
	if len(name) > 4096 || !absolute || relative == "." || !fs.ValidPath(relative) {
		return false
	}
	for part := range strings.SplitSeq(relative, "/") {
		if len(part) > 255 || !workPath(strings.TrimLeft(part, ".")) {
			return false
		}
	}
	return true
}

// Prepare snapshots only declared sources, headers and response files. The
// worker request carries no client file locators.
func (a Offer) Prepare(project string, tempRoots []string) (Offer, error) {
	if a.Protocol != OfferProtocol || a.Version != 1 || a.Runner != "wine" ||
		!imagePattern.MatchString(a.Image) ||
		a.TimeoutMS < 1 || a.TimeoutMS > 3_600_000 || len(a.Args) < 2 || len(a.Args) > 4096 ||
		len(a.Inputs) == 0 || len(a.Inputs) > 4096 || len(a.Outputs) == 0 || len(a.Outputs) > 64 ||
		len(a.Directories) > 4096 || len(a.Env) > 64 || !a.validateEnvironment() {
		return Offer{}, errors.New("unsupported Rebrew action")
	}
	for _, arg := range a.Args {
		if len(arg) > 32768 {
			return Offer{}, errors.New("oversized Rebrew argument")
		}
	}
	switch a.Toolchain {
	case "msvc-6.0-sp5", "msvc-6.0-sp5-pp", "msvc-6.0-sp5-crt":
	default:
		return Offer{}, errors.New("unsupported Rebrew toolchain")
	}
	if !a.validLayout(project) {
		return Offer{}, errors.New("unsupported Rebrew guest layout or compiler")
	}
	seen := make(map[string]bool)
	for _, output := range a.Outputs {
		folded := strings.ToLower(output)
		inLayout := path.Dir(output) == "/work"
		if a.ProjectRoot != nil {
			inLayout = under(project, output)
		}
		if !guestPath(output) || !inLayout ||
			path.Ext(folded) != ".obj" || seen[folded] {
			return Offer{}, errors.New("unsupported Rebrew output")
		}
		seen[folded] = true
	}
	for _, name := range a.Directories {
		inProject := name == project || under(project, name)
		inLayout := inProject || a.ProjectRoot == nil && (name == "/work" || under("/work", name))
		if !guestPath(name) || !inLayout {
			return Offer{}, errors.New("unsupported Rebrew directory")
		}
	}
	total := 0
	prepared := a
	prepared.Inputs = make(map[string]OfferInput, len(a.Inputs))
	for name, input := range a.Inputs {
		folded := strings.ToLower(name)
		if !guestPath(name) || a.ProjectRoot != nil && !under(project, name) ||
			seen[folded] || input.Data != nil || input.Size < 0 ||
			input.Size > maxOfferFile || total+input.Size > maxOfferData {
			return Offer{}, errors.New("unsupported Rebrew input")
		}
		switch path.Ext(folded) {
		case ".c", ".cc", ".cpp", ".cxx", ".h", ".hh", ".hpp", ".hxx", ".inl", ".inc", ".rsp":
		default:
			return Offer{}, errors.New("unsupported Rebrew file type")
		}
		data, err := readOfferInput(name, input, project, tempRoots)
		if err != nil {
			return Offer{}, err
		}
		input.Host, input.Data = "", &data
		prepared.Inputs[name] = input
		seen[folded] = true
		total += len(data)
	}
	return prepared, nil
}

func (a Offer) validLayout(project string) bool {
	if a.ProjectRoot == nil {
		return a.CWD == "/work" && a.Args[0] == "/usr/local/bin/cl"
	}
	root := *a.ProjectRoot
	if root != project || !guestPath(root) || root == "/work" || under("/work", root) ||
		!guestPath(a.CWD) || a.CWD != root && !under(root, a.CWD) ||
		!slices.Contains(a.Directories, a.CWD) {
		return false
	}
	args := a.Args
	if args[0] == "/usr/local/bin/rebrew-clock" && a.Env["SOURCE_DATE_EPOCH"] != "" {
		args = args[1:]
	}
	return len(args) >= 3 && args[0] == "/usr/bin/wine" &&
		under("/opt", args[1]) && guestPath(args[1]) && path.Base(args[1]) == "CL.EXE"
}

func under(root, name string) bool {
	return root != "" && strings.HasPrefix(name, root+string(filepath.Separator))
}

func readOfferInput(name string, input OfferInput, project string, tempRoots []string) ([]byte, error) {
	if !filepath.IsAbs(input.Host) || filepath.Clean(input.Host) != input.Host {
		return nil, errors.New("invalid Rebrew host locator")
	}
	var root, relative string
	if suffix, staged := strings.CutPrefix(name, "/work/"); staged {
		stage, ok := strings.CutSuffix(input.Host, string(filepath.Separator)+filepath.FromSlash(suffix))
		if ok {
			base := filepath.Base(stage)
			if strings.HasPrefix(base, "rebrew_batch_") || strings.HasPrefix(base, "rebrew_cmp_") {
				for _, parent := range tempRoots {
					if parent == filepath.Dir(stage) {
						root, relative = stage, filepath.FromSlash(suffix)
						break
					}
				}
			}
		}
	} else if input.Host == filepath.FromSlash(name) && under(project, input.Host) {
		root, relative = project, strings.TrimPrefix(input.Host, project+string(filepath.Separator))
	}
	if root == "" {
		return nil, errors.New("Rebrew input is outside the build and staging roots")
	}
	if real, err := filepath.EvalSymlinks(input.Host); err != nil || real != input.Host {
		return nil, errors.New("unknown or symlinked Rebrew input")
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	file, err := dir.OpenFile(relative, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != int64(input.Size) {
		return nil, errors.New("Rebrew input size or type changed")
	}
	data, err := io.ReadAll(io.LimitReader(file, int64(input.Size)+1))
	sum := sha256.Sum256(data)
	if err != nil || len(data) != input.Size || hex.EncodeToString(sum[:]) != input.SHA256 {
		return nil, errors.New("Rebrew input digest changed")
	}
	return data, nil
}

func (r OfferResult) Validate(a Offer) error {
	if r.Version != 1 || r.Decision != "executed" || r.ExitCode != 0 {
		return errors.New("Rebrew worker did not return a successful action")
	}
	total := 0
	for _, output := range r.Outputs {
		total += len(output.Data)
		if total > maxOfferObjects {
			return errors.New("oversized Rebrew objects")
		}
	}
	checked := Result{Decision: "compiled", Image: r.Image, Outputs: r.Outputs}
	return checked.Validate(Action{Image: a.Image, Outputs: a.Outputs})
}
