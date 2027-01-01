package traditional

import (
	"bytes"
	_ "embed"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gust/internal/store"
)

// CMake omits ASM from its compiler launcher property. Use a project
// include only for an unambiguous, new native build with direct workers.
type cmakeASM struct {
	name, build string
	skip        bool
}

var asmProject = regexp.MustCompile(`(?im)^[ \t]*project\s*\(\s*([a-z_][a-z0-9_.+-]*)\s+([^()#$"]*)\)`)
var asmChoice = regexp.MustCompile(`(?i)ASM_COMPILER_LAUNCHER|CMAKE_ASM_COMPILE_OBJECT|RULE_LAUNCH_COMPILE|CMAKE_USER_MAKE_RULES_OVERRIDE|CMAKE_TOOLCHAIN_FILE|CMAKE_PROJECT_\S*INCLUDE`)

func (a *cmakeASM) observe(text string) {
	a.skip = a.skip || asmChoice.MatchString(text)
}

func (a *cmakeASM) project(text string) {
	m := asmProject.FindStringSubmatch(text)
	if m != nil && slices.Contains(strings.Fields(m[2]), "ASM") {
		a.name = m[1]
	}
}

//go:embed cmake_asm.cmake
var asmModule []byte

func (a cmakeASM) configure(cmd *exec.Cmd, generator, launcher string, opts Options) {
	if a.skip || a.name == "" || a.build == "" || (generator != "" && generator != "Ninja" && generator != "Unix Makefiles") ||
		filepath.Base(launcher) != "gust-cc" || strings.ContainsAny(launcher, "\\\"$`#<>") {
		return
	}
	if !filepath.IsAbs(a.build) {
		a.build = filepath.Join(cmd.Dir, a.build)
	}
	if _, err := os.Lstat(filepath.Join(a.build, "CMakeCache.txt")); !os.IsNotExist(err) {
		return
	}
	path := filepath.Join(filepath.Dir(launcher), "asm-"+store.Sum(asmModule)+".cmake")
	info, err := os.Lstat(path)
	var data []byte
	if err == nil && info.Mode().IsRegular() && info.Size() == int64(len(asmModule)) {
		data, _ = os.ReadFile(path)
	}
	if !bytes.Equal(data, asmModule) {
		if err := store.Atomic(path, 0600, func(w io.Writer) error { _, err := w.Write(asmModule); return err }); err != nil {
			opts.trace("cmake", "cannot stage ASM rule: "+err.Error())
			return
		}
	}
	key := "CMAKE_PROJECT_" + a.name + "_INCLUDE"
	cmd.Args = append(cmd.Args, "-D"+key+":FILEPATH="+path)
	opts.trace("cmake", "checking native ASM compile rule")
}
