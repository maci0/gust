package cppcompile

import (
	"os"
	"path/filepath"
	"strings"
)

// IsFilC selects candidates only. The shared driver names also need the
// distribution's layout. Compiler admission checks the executable digest.
func IsFilC(exe string) bool {
	switch filepath.Base(exe) {
	case "filcc", "fil++":
		return true
	case "clang", "clang++":
		if root, ok := strings.CutSuffix(filepath.Dir(exe), "/build/bin"); ok {
			_, err := os.Stat(filepath.Join(root, "pizfix", "lib", "filc_crt.o"))
			return err == nil
		}
	}
	return false
}
