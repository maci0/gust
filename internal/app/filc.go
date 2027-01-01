package app

import (
	"gust/internal/cppcompile"
	"gust/internal/traditional"
)

// Keep the ordinary wrapper route for other compilers when no slots need
// to overflow. Fil-C needs its own cache even on a single machine.
func usesFilC(name string) bool {
	drivers := []string{name}
	switch name {
	case "make", "ninja", "cmake":
		drivers = []string{"filcc", "fil++", "clang", "clang++"}
	case "filcc", "fil++", "clang", "clang++":
	default:
		return false
	}
	for _, driver := range drivers {
		if path, err := traditional.Lookup(driver); err == nil && cppcompile.IsFilC(path) {
			return true
		}
	}
	return false
}
