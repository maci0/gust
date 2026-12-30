// Package report gives every failure of Gust's own commands one shape for
// people and one for programs. Build commands never use it.
package report

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

type Kind struct {
	Name        string `json:"kind"`
	ExitCode    int    `json:"exit_code"`
	Retryable   bool   `json:"retryable"`
	Description string `json:"description"`
}

// Kinds is the only definition of error names and exit codes.
var Kinds = []Kind{
	{"usage", 2, false, "Wrong command, option or value"},
	{"config", 2, false, "A setting or the worker file is invalid"},
	{"not_found", 1, false, "A required program, file or release does not exist"},
	{"network", 1, true, "A worker or GitHub could not be reached"},
	{"verification", 1, false, "A checksum, version or toolchain did not match"},
	{"busy", 1, true, "Another process holds a lock"},
	{"internal", 1, false, "Any other failure"},
}

type Error struct {
	Kind, Hint string
	Err        error
}

func (e *Error) Error() string { return e.Err.Error() }
func (e *Error) Unwrap() error { return e.Err }

func New(kind, hint, format string, args ...any) error {
	return &Error{Kind: kind, Hint: hint, Err: fmt.Errorf(format, args...)}
}

// As labels an error unless something closer to the cause already did.
func As(kind, hint string, err error) error {
	var known *Error
	if err == nil || errors.As(err, &known) {
		return err
	}
	return &Error{Kind: kind, Hint: hint, Err: err}
}

func describe(err error) (Kind, string) {
	name, hint := "internal", ""
	var known *Error
	if errors.As(err, &known) {
		name, hint = known.Kind, known.Hint
	}
	for _, k := range Kinds {
		if k.Name == name {
			return k, hint
		}
	}
	return Kinds[len(Kinds)-1], hint
}

// Fail prints an error and returns its exit code. The JSON form is a single
// line, because encoding escapes line breaks and control characters.
func Fail(w io.Writer, asJSON bool, err error) int {
	kind, hint := describe(err)
	if asJSON {
		body := map[string]any{"kind": kind.Name, "message": err.Error(), "retryable": kind.Retryable, "exit_code": kind.ExitCode}
		if hint != "" {
			body["hint"] = hint
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"error": body})
		return kind.ExitCode
	}
	fmt.Fprintf(w, "gust: %s\n", strings.TrimSpace(err.Error()))
	if hint != "" {
		fmt.Fprintf(w, "      %s\n", hint)
	}
	return kind.ExitCode
}
