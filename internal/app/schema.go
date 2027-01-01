package app

import (
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"regexp"
	"runtime"
	"runtime/debug"
	"strings"

	"gust/internal/report"
	"gust/internal/shim"
)

// schemaVersion changes when a reader of the document would have to change.
const schemaVersion = 1

type schemaCommand struct {
	Name        string        `json:"name"`
	Description string        `json:"description"`
	Effects     string        `json:"effects"`
	OutputKind  string        `json:"output_kind"`
	Args        []option      `json:"args,omitempty"`
	Fields      []outputField `json:"output_fields,omitempty"`
	Errors      []string      `json:"errors,omitempty"`
}

type schemaDocument struct {
	SchemaVersion int               `json:"schema_version"`
	Name          string            `json:"name"`
	Version       string            `json:"version"`
	Output        map[string]string `json:"output"`
	Notes         []string          `json:"notes"`
	Global        []option          `json:"global_args"`
	Commands      []schemaCommand   `json:"commands"`
	Errors        []report.Kind     `json:"errors"`
}

var globals = []option{
	{Name: "--trace", Type: "string", Values: []string{"", "json"}, Description: "Report compiler decisions and delegation on stderr, with JSON events for supported commands"},
	{Name: "--workers", Type: "string", Description: "Comma-separated worker names, or off"},
	{Name: "--via", Type: "string", Description: "SSH host that reaches the workers"},
	{Name: "--local", Type: "boolean", Default: false, Description: "Skip automatic remote builds"},
	{Name: "--no-cache", Type: "boolean", Default: false, Description: "Run the underlying tool directly"},
	{Name: "--version", Type: "boolean", Default: false, Description: "Show the version"},
	{Name: "--help", Type: "boolean", Default: false, Description: "Show the command summary"},
}

func schema(p parsed, version string, out io.Writer) error {
	d := schemaDocument{
		SchemaVersion: schemaVersion, Name: "gust", Version: version,
		Output: map[string]string{"tty": "text", "piped": "text"},
		Notes: []string{
			"Global arguments go before the command.",
			"Build commands pass their arguments, output and exit status through unchanged.",
			"Exit status 1 without an error line on stderr means the command worked and found a problem.",
			"With --json, a failure prints one JSON object as the last line of stderr.",
		},
		Global: globals, Errors: report.Kinds,
	}
	path := strings.Join(p.args, " ")
	for _, c := range commands {
		if path != "" && c.name != path && !strings.HasPrefix(c.name, path+" ") {
			continue
		}
		s := schemaCommand{Name: c.name, Description: c.about, Effects: c.effects, OutputKind: "data", Args: c.options}
		switch {
		case c.tool:
			// The build decides what it changes. Never promise more.
			s.Effects, s.OutputKind = "non_idempotent", "opaque"
		case c.result == nil && c.name != "schema":
			s.OutputKind, s.Errors = "opaque", []string{"usage"}
		default:
			s.Errors = append([]string{"usage"}, c.errors...)
			if c.result != nil {
				s.Fields = describe(reflect.TypeOf(c.result))
			}
		}
		d.Commands = append(d.Commands, s)
	}
	if len(d.Commands) == 0 {
		return report.New("usage", suggest(path, append(top(all), full()...), "See gust --help"), "unknown command %q", path)
	}
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	return enc.Encode(d)
}

func full() []string {
	var known []string
	for _, c := range commands {
		known = append(known, c.name)
	}
	return known
}

type versionReport struct {
	Version  string `json:"version"`
	Revision string `json:"revision"`
	Platform string `json:"platform"`
	Go       string `json:"go"`
	Release  bool   `json:"release"`
	Modified bool   `json:"modified"`
	Shim     bool   `json:"native_shim"`
	SIMD     bool   `json:"simd"`
}

var stable = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)

func showVersion(p parsed, version, revision string, out io.Writer) error {
	if !p.json {
		_, err := fmt.Fprintf(out, "gust %s (%s)\n", version, revision)
		return err
	}
	r := versionReport{Version: version, Revision: revision, Platform: runtime.GOOS + "/" + runtime.GOARCH, Go: runtime.Version(), Shim: shim.Available()}
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			r.Modified = r.Modified || (s.Key == "vcs.modified" && s.Value == "true")
			r.SIMD = r.SIMD || (s.Key == "GOEXPERIMENT" && strings.Contains(","+s.Value+",", ",simd,"))
		}
	}
	r.Release = stable.MatchString(version) && !r.Modified && r.Shim
	return json.NewEncoder(out).Encode(r)
}
