package zig

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"gust/internal/store"
)

// Memoizes zig env, host CPU/target, and build runner path until any keyed input changes.

// Zig reads the C library version of the machine from these files.
var libcFiles = []string{
	"/usr/bin/env", "/etc/ld.so.cache",
	"/lib64/ld-linux-x86-64.so.2", "/lib/ld-linux-aarch64.so.1",
	"/lib/ld-musl-x86_64.so.1", "/lib/ld-musl-aarch64.so.1",
	"/lib64/libc.so.6", "/lib/libc.so.6", "/usr/lib64/libc.so.6", "/usr/lib/libc.so.6",
	"/lib/x86_64-linux-gnu/libc.so.6", "/lib/aarch64-linux-gnu/libc.so.6",
	"/usr/lib/x86_64-linux-gnu/libc.so.6", "/usr/lib/aarch64-linux-gnu/libc.so.6",
}

// Boot ID and kernel CPU features catch live VM CPU migrations.
var systemFiles = []string{
	"/proc/sys/kernel/random/boot_id", "/proc/sys/kernel/osrelease", "/proc/sys/kernel/version",
	"/sys/devices/system/cpu/modalias",
}

// startupKey hashes all discovery inputs (empty = do not memoize; path from directCompiler).
func startupKey(path string) string {
	if path == "" || runtime.GOOS != "linux" || os.Getenv("ZIG_LIB_DIR") != "" {
		return ""
	}
	h := sha256.New()
	fmt.Fprintf(h, "startup-v1\x00%s\x00", path)
	for _, name := range []string{"HOME", "XDG_CACHE_HOME", "ZIG_GLOBAL_CACHE_DIR"} {
		if v := os.Getenv(name); v != "" && !filepath.IsAbs(v) {
			return ""
		}
	}
	env := os.Environ()
	slices.Sort(env)
	for _, v := range env {
		if strings.HasPrefix(v, "ZIG_") || strings.HasPrefix(v, "HOME=") || strings.HasPrefix(v, "XDG_CACHE_HOME=") {
			fmt.Fprintf(h, "%s\x00", v)
		}
	}
	for _, name := range systemFiles {
		data, err := os.ReadFile(name)
		if err != nil {
			return ""
		}
		fmt.Fprintf(h, "%s\x00%s\x00", name, data)
	}
	for i, name := range append([]string{path}, libcFiles...) {
		info, err := os.Stat(name)
		if err != nil {
			if i == 0 || !os.IsNotExist(err) {
				return ""
			}
			fmt.Fprintf(h, "%s\x00missing\x00", name)
			continue
		}
		stamp := store.StampOf(info)
		if !stamp.SettledAt(time.Now()) {
			return ""
		}
		fmt.Fprintf(h, "%s\x00%v\x00", name, stamp)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func startupFile(cache, key string) string {
	return filepath.Join(cache, "support", "startup", key)
}

// ownLibrary reports whether Zig finds this library first, next to itself.
func ownLibrary(exe, lib string) bool {
	dir := filepath.Dir(exe)
	if lib != filepath.Join(dir, "lib") {
		return false
	}
	if _, err := os.Stat(filepath.Join(lib, "zig", "std", "std.zig")); !os.IsNotExist(err) {
		return false
	}
	_, err := os.Stat(filepath.Join(lib, "std", "std.zig"))
	return err == nil
}

func recallTool(cache, key, path string) (Tool, bool) {
	var t Tool
	if key == "" {
		return t, false
	}
	data, err := os.ReadFile(startupFile(cache, key))
	if err != nil || json.Unmarshal(data, &t, json.RejectUnknownMembers(true)) != nil {
		return Tool{}, false
	}
	ok := t.Exe == path && ownLibrary(path, t.Lib) && filepath.IsAbs(t.Global) &&
		versionPattern.MatchString(t.Version) && t.Target != "" && t.CPU != ""
	return t, ok
}

func rememberTool(cache, key string, t Tool) {
	if key == "" || !ownLibrary(t.Exe, t.Lib) {
		return
	}
	if data, err := json.Marshal(t); err == nil {
		remember(startupFile(cache, key), data)
	}
}

// Build runner belongs to one compiler+lib and a file Zig may prune on cache clean.
type runnerRecord struct {
	Path  string
	Stamp store.Stamp
	Hash  string
}

func runnerFile(cache, key, id string) string {
	// Older readers ignore the digest required by recent bootstrap records.
	return startupFile(cache, store.Sum([]byte("runner-v2\x00"+key+"\x00"+id)))
}

func (t Tool) recallRunner(cache, key, id string) string {
	var r runnerRecord
	data, err := os.ReadFile(runnerFile(cache, key, id))
	if err != nil || json.Unmarshal(data, &r, json.RejectUnknownMembers(true)) != nil {
		return ""
	}
	name, dir := filepath.Base(r.Path), filepath.Base(filepath.Dir(r.Path))
	if (name != "maker" && name != bootstrapName) || !digestDir(dir) || r.Path != filepath.Join(t.Global, "o", dir, name) {
		return ""
	}
	info, err := os.Lstat(r.Path)
	if err != nil || !info.Mode().IsRegular() || store.StampOf(info) != r.Stamp {
		return ""
	}
	// A freshly compiled Maker must be usable immediately. Verify its bytes
	// on every reuse until one successful check with a settled timestamp.
	settled := r.Stamp.SettledAt(time.Now())
	if r.Hash == "" && !settled {
		return ""
	}
	if r.Hash != "" {
		file, err := store.Describe(r.Path, bootstrapName)
		if err != nil || file.Hash != r.Hash {
			return ""
		}
		if settled {
			r.Hash = ""
			saveRunner(cache, key, id, r)
		}
	}
	return r.Path
}

func rememberRunner(cache, key, id, path string) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return
	}
	r := runnerRecord{Path: path, Stamp: store.StampOf(info)}
	if !r.Stamp.SettledAt(time.Now()) {
		if filepath.Base(path) != bootstrapName {
			return
		}
		file, err := store.Describe(path, bootstrapName)
		if err != nil {
			return
		}
		r.Hash = file.Hash
	}
	saveRunner(cache, key, id, r)
}

func saveRunner(cache, key, id string, r runnerRecord) {
	if data, err := json.Marshal(r); err == nil {
		remember(runnerFile(cache, key, id), data)
	}
}

// remember only saves time, so a failure to write is not an error.
func remember(path string, data []byte) {
	_ = store.Atomic(path, 0600, func(w io.Writer) error { _, err := w.Write(data); return err })
}

// Zig gives each build a random seed for the order of independent steps.
func newSeed() string { return "0x" + strconv.FormatUint(uint64(rand.Uint32()), 16) }
