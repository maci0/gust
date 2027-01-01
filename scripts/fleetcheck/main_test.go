package main

import (
	"bytes"
	"debug/elf"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gust/internal/fleet"
	"gust/internal/store"
)

func TestEnrolledOnly(t *testing.T) {
	for _, key := range []string{"GUST_WORKERS", "GUST_VIA", "GUST_SORTIE"} {
		t.Setenv(key, "")
	}
	t.Setenv("GUST_CONFIG", filepath.Join(t.TempDir(), "config.json"))
	if _, err := configuration(true, "gust-1"); err == nil {
		t.Fatal("live mode accepted an unenrolled session")
	}
	want := fleet.Config{Workers: []string{"gust-3", "gust-1"}, Via: "lab", Sortie: "bin/sortie"}
	if err := want.Save(); err != nil {
		t.Fatal(err)
	}
	got, err := configuration(true, "gust-1")
	if err != nil || !slices.Equal(got.Workers, []string{"gust-1"}) || got.Via != want.Via || got.Sortie != want.Sortie {
		t.Fatal(got, err)
	}
	for _, names := range []string{"gust-2", "other-1", "gust-3,gust-3", "gust-1,", "gust-3,gust-4"} {
		if _, err := configuration(true, names); err == nil {
			t.Errorf("accepted %q", names)
		}
	}
	for _, names := range []string{"gust-1,gust-1", "unrelated", "gust-a,gust-b,gust-c,gust-d,gust-e"} {
		if _, err := configuration(false, names); err == nil {
			t.Errorf("accepted %q", names)
		}
	}
}

func TestOfflineIsolation(t *testing.T) {
	t.Chdir("../..")
	for _, key := range []string{"GUST_CONFIG", "GUST_VIA", "GUST_SORTIE", "GUST_WORKER_BIN", "GUST_WORKERS", "GUST_CACHE_DIR", "GUST_TRACE", "GUST_INTERNAL_SOCKET", "ZIG_BUILD_RUNNER"} {
		t.Setenv(key, "ignored-setting")
	}
	c, err := configuration(false, "")
	if err != nil || len(c.Workers) != 4 || c.Via != "" || c.Sortie != "sortie" {
		t.Fatal(c, err)
	}
	// Stand in for a Zig installation. Neither a VM nor a compiler is needed.
	path, err := exec.LookPath("true")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	s := suite{root: root, project: filepath.Join(root, "project"), zig: path, cfg: c}
	if err := s.setup(); err != nil {
		t.Fatal(err)
	}
	for _, fail := range []bool{false, true} {
		s.live = fail // The outage must be fake even during a live run.
		env, err := s.environment("cache", fail)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(strings.Join(env, "\n"), "ignored-setting") {
			t.Fatal("inherited fleet configuration")
		}
		if fail {
			continue
		}
		var homes []string
		for _, name := range c.Workers {
			cmd := s.command(t.Context(), env, filepath.Join(root, "bin", "sortie"), "exec", name, "--", `set -eu
test -z "${GUST_CONFIG:-}${GUST_CACHE_DIR:-}${FLEET_ROOT:-}"
printf '%s\n' "$HOME" "$(command -v zig)" "$(command -v curl)" "$(command -v ssh)"`)
			b, err := cmd.Output()
			if err != nil {
				t.Fatal(err)
			}
			paths := strings.Split(strings.TrimSpace(string(b)), "\n")
			if len(paths) != 4 || paths[0] != filepath.Join(root, "homes", name) || slices.Contains(homes, paths[0]) {
				t.Fatalf("unexpected worker home %q", paths)
			}
			homes = append(homes, paths[0])
			for i, tool := range []string{"zig", "curl", "ssh"} {
				if paths[i+1] != filepath.Join(root, "bin", tool) {
					t.Fatalf("unexpected %s path", tool)
				}
			}
		}
	}
}

func TestTraceChecks(t *testing.T) {
	workers := []string{"gust-1", "gust-2"}
	record := func(tweak func(*event)) []byte {
		t.Helper()
		var b bytes.Buffer
		b.WriteString("Zig diagnostics\n")
		enc := json.NewEncoder(&b)
		for i, name := range directions {
			e := event{Event: "remote", Command: "build-exe", Name: name, Key: store.Sum([]byte(name)), Worker: workers[i%2], Received: 10}
			if i == 1 && tweak != nil {
				tweak(&e)
			}
			if err := enc.Encode(e); err != nil {
				t.Fatal(err)
			}
		}
		if err := enc.Encode(event{Event: "summary", Remote: 4}); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	initial, err := parse(record(nil))
	if err != nil {
		t.Fatal(err)
	}
	if err := initial.checkGraph("initial", workers, trace{}); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*event){
		func(e *event) { e.Name = "north" }, func(e *event) { e.Key = store.Sum([]byte("north")) },
		func(e *event) { e.Event = "local" }, func(e *event) { e.Worker = "other" }, func(e *event) { e.Received = 0 },
	} {
		if tr, err := parse(record(change)); err == nil && tr.checkGraph("initial", workers, trace{}) == nil {
			t.Fatal("accepted a broken graph")
		}
	}
	for _, data := range []string{`{"event":"summary","remote":1}`, `{"event":"hit"`, "diagnostic only", fmt.Sprintf("%s%s", record(nil), record(nil))} {
		if _, err := parse([]byte(data)); err == nil {
			t.Fatalf("accepted %q", data)
		}
	}
	edited := trace{Actions: map[string]event{}}
	for name, action := range initial.Actions {
		if name != "east" {
			action.Event = "hit"
			action.Cached = true
			action.Worker = ""
			action.Received = 0
		} else {
			action.Key = store.Sum([]byte("edited"))
		}
		edited.Actions[name] = action
	}
	if err := edited.checkGraph("edit", workers, initial); err != nil {
		t.Fatal(err)
	}
	edited.Actions["east"] = initial.Actions["east"]
	if edited.checkGraph("edit", workers, initial) == nil {
		t.Fatal("accepted a stale key after an edit")
	}
}

func TestChangedInputTrace(t *testing.T) {
	const pass = `{"event":"pass","reason":"input changed during compilation: \"src/north.txt\""}` + "\n"
	const summary = `{"event":"summary","pass":1}`
	check := func(data string) error {
		tr, err := parse([]byte(data))
		if err != nil {
			return err
		}
		return tr.changedInput("src/north.txt")
	}
	if err := check(pass + summary); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		strings.Replace(pass, "north", "west", 1) + summary,
		pass + `{"event":"summary"}`,
		pass + pass + `{"event":"summary","pass":2}`,
		`{"event":"retry"}` + "\n" + pass + summary,
		fmt.Sprintf(`{"event":"remote","name":"snapshot","command":"build-exe","key":%q}`, store.Sum(nil)) + "\n" + pass + `{"event":"summary","pass":1,"remote":1}`,
	} {
		if err := check(bad); err == nil {
			t.Errorf("accepted incorrect changed-input trace %q", bad)
		}
	}
}

func TestInspectCrossOnly(t *testing.T) {
	var header elf.Header64
	copy(header.Ident[:], "\x7fELF")
	header.Ident[elf.EI_CLASS] = byte(elf.ELFCLASS64)
	header.Ident[elf.EI_DATA] = byte(elf.ELFDATA2LSB)
	header.Ident[elf.EI_VERSION] = byte(elf.EV_CURRENT)
	header.Version = uint32(elf.EV_CURRENT)
	header.Machine = uint16(elf.EM_AARCH64)
	header.Type = uint16(elf.ET_EXEC)
	var data bytes.Buffer
	if err := binary.Write(&data, binary.LittleEndian, header); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "cross")
	if err := os.WriteFile(path, data.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if err := checkELF(path, elf.EM_AARCH64, elf.ET_EXEC); err != nil {
		t.Fatal(err)
	}
	if checkELF(path, elf.EM_X86_64, elf.ET_EXEC) == nil || checkELF(path, elf.EM_AARCH64, elf.ET_REL) == nil {
		t.Fatal("accepted wrong architecture or object type")
	}
}
