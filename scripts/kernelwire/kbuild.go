package main

import (
	"debug/elf"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Kbuild prints the object but Gust records the source basename. Kbuild's
// saved command records both, including files such as .module-common.o.
func inventory(tree, log, compiler, driver string) (map[string]int, error) {
	names := make(map[string]int)
	objects := make(map[string]bool)
	objtool := filepath.Join(tree, "tools", "objtool") + "/"
	for line := range strings.SplitSeq(log, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != "CC" && fields[0] != "AS" {
			continue
		}
		object := fields[len(fields)-1]
		if !strings.HasSuffix(object, ".o") {
			continue
		}
		relative, host := strings.CutPrefix(object, objtool)
		if !filepath.IsLocal(relative) || filepath.Clean(relative) != relative || objects[object] {
			return nil, fmt.Errorf("unexpected Kbuild object %q", object)
		}
		objects[object] = true
		dir, base := filepath.Split(object)
		if !host {
			dir = filepath.Join(tree, dir)
		}
		data, err := os.ReadFile(filepath.Join(dir, "."+base+".cmd"))
		if err != nil {
			return nil, err
		}
		command, rest, _ := strings.Cut(string(data), "\n")
		if host {
			if fields[0] != "CC" || !strings.HasPrefix(command, "cmd_"+object+" := /usr/bin/"+compiler+" ") {
				return nil, fmt.Errorf("unexpected host driver for %s", object)
			}
			continue
		}
		_, source, _ := strings.Cut(rest, "\nsource_"+object+" := ")
		source, _, _ = strings.Cut(source, "\n")
		ext := ".c"
		if fields[0] == "AS" {
			ext = ".S"
		}
		if !strings.HasPrefix(command, "savedcmd_"+object+" := "+driver+" ") || !strings.HasSuffix(source, ext) {
			return nil, fmt.Errorf("unrecognized %s source or driver for %s", fields[0], object)
		}
		names[filepath.Base(source)]++
	}
	return names, nil
}

func checkNoop(log, trace, compiler string) error {
	for line := range strings.SplitSeq(log, "\n") {
		fields := strings.Fields(line)
		if len(fields) > 0 && (fields[0] == "CC" || fields[0] == "AS" || fields[0] == "HOSTCC" || fields[0] == "HOSTCXX") {
			return fmt.Errorf("unexpected no-op compilation: %s", line)
		}
	}
	probes := 0
	for line := range strings.SplitSeq(trace, "\n") {
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var e event
		if json.Unmarshal([]byte(line), &e) != nil || e.Event != "local" || e.Command != compiler || strings.TrimSpace(e.Reason) == "" ||
			e.Name != "" && e.Name != "null" || e.Worker != "" || e.Cached || e.Key != "" ||
			strings.HasPrefix(e.Reason, "worker ") || e.Reason == "native C worker unavailable" {
			return fmt.Errorf("unexpected no-op trace: %s", line)
		}
		probes++
	}
	if probes == 0 {
		return errors.New("missing no-op compiler probes")
	}
	return nil
}

func auditKbuild(tree, root, compiler, arch string) error {
	if compiler != "gcc" && compiler != "clang" || tree == "" || root == "" {
		return errors.New("use -kbuild gcc|clang -tree DIR -out DIR")
	}
	machine, driver, embedded := elf.EM_X86_64, compiler, []string{"rmpiggy.S"}
	if arch == "arm64" && compiler == "gcc" {
		machine, driver, embedded = elf.EM_AARCH64, "aarch64-linux-gnu-gcc", []string{"vdso-wrap.S", "empty_root.dtb.S"}
	} else if arch != "x86_64" {
		return fmt.Errorf("unsupported Kbuild selection %s for %s", compiler, arch)
	}
	for _, artifact := range []struct {
		path string
		kind elf.Type
	}{{"vmlinux", elf.ET_EXEC}, {"lib/test_bitmap.ko", elf.ET_REL}} {
		f, err := elf.Open(filepath.Join(tree, artifact.path))
		if err != nil {
			return err
		}
		f.Close()
		if f.Machine != machine || f.Class != elf.ELFCLASS64 || f.Data != elf.ELFDATA2LSB || f.Type != artifact.kind {
			return fmt.Errorf("unexpected %s ELF identity for %s", arch, artifact.path)
		}
	}
	logs := make(map[string]string)
	for _, name := range []string{"build.log", "build.trace", "noop.log", "noop.trace"} {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			return err
		}
		logs[name] = string(data)
	}
	if err := checkNoop(logs["noop.log"], logs["noop.trace"], compiler); err != nil {
		return err
	}
	expected, err := inventory(tree, logs["build.log"], compiler, driver)
	if err != nil {
		return err
	}
	r, err := summarizeFor(strings.NewReader(logs["build.trace"]), filepath.Join(root, "streams"), compiler, embedded)
	if err != nil {
		return err
	}
	if r.RemoteC == 0 || r.RemoteAsm == 0 || expected["test_bitmap.c"] != 1 {
		return errors.New("expected C, assembly and test_bitmap module compilations")
	}
	for name, count := range expected {
		if r.sources[name] != count {
			return fmt.Errorf("Kbuild compiled %s %d times, trace has %d", name, count, r.sources[name])
		}
	}
	if len(r.sources) != len(expected) {
		return errors.New("unexpected source in compiler trace")
	}
	return json.NewEncoder(os.Stdout).Encode(r)
}
