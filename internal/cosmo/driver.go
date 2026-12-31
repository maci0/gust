// Package cosmo implements verified local caching for Cosmopolitan
// (https://github.com/jart/cosmopolitan) compiler invocations.
package cosmo

import (
	"path/filepath"
	"slices"
	"strings"
)

// Drivers lists the Cosmopolitan compiler driver names supported by Gust.
var Drivers = []string{
	"cosmocc",
	"cosmoc++",
	"unknown-unknown-cosmo-cc",
	"unknown-unknown-cosmo-c++",
	"x86_64-unknown-cosmo-cc",
	"x86_64-unknown-cosmo-c++",
	"aarch64-unknown-cosmo-cc",
	"aarch64-unknown-cosmo-c++",
}

// Driver describes one recognized Cosmopolitan compiler front end.
type Driver struct {
	Name string // base command name, e.g. "cosmocc" or "x86_64-unknown-cosmo-cc"
	Fat  bool   // true for dual-architecture (x86_64 + aarch64) fat drivers
	Arch string // "x86_64" or "aarch64" for single-architecture drivers, empty for fat
	CXX  bool   // true when the driver defaults to C++
}

// IsDriver reports whether name (or its basename) is a supported Cosmopolitan compiler driver.
func IsDriver(name string) bool {
	return slices.Contains(Drivers, filepath.Base(name))
}

// Identify returns the Driver metadata for path if its basename is a supported Cosmopolitan driver.
func Identify(path string) (Driver, bool) {
	base := filepath.Base(path)
	switch base {
	case "cosmocc", "unknown-unknown-cosmo-cc":
		return Driver{Name: base, Fat: true}, true
	case "cosmoc++", "unknown-unknown-cosmo-c++":
		return Driver{Name: base, Fat: true, CXX: true}, true
	case "x86_64-unknown-cosmo-cc":
		return Driver{Name: base, Arch: "x86_64"}, true
	case "x86_64-unknown-cosmo-c++":
		return Driver{Name: base, Arch: "x86_64", CXX: true}, true
	case "aarch64-unknown-cosmo-cc":
		return Driver{Name: base, Arch: "aarch64"}, true
	case "aarch64-unknown-cosmo-c++":
		return Driver{Name: base, Arch: "aarch64", CXX: true}, true
	default:
		return Driver{}, false
	}
}

// MangleArchPath computes the companion architecture path used by cosmocc's
// mangle_object_path helper: "dir/foo.o" -> "dir/.aarch64/foo.o" and
// "foo.o" -> ".aarch64/foo.o".
func MangleArchPath(p, arch string) string {
	dir, base := filepath.Split(p)
	if dir == "" {
		return "." + arch + "/" + base
	}
	return dir + "." + arch + "/" + base
}

func envMap(env []string) map[string]string {
	m := make(map[string]string, len(env))
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok {
			m[k] = v
		}
	}
	return m
}
