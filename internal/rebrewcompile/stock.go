package rebrewcompile

import (
	_ "embed"
	"os"
	"path/filepath"
	"strings"
)

//go:embed stock.py
var stockAdapter []byte

// StockEnv stages the import adapter only in the private directory created by
// this coordinator. Never add paths supplied by an inherited socket to Python.
func StockEnv(dir, project string) []string {
	config, err := os.Stat(filepath.Join(project, "rebrew-project.toml"))
	if project == "" || err != nil || !config.Mode().IsRegular() ||
		!filepath.IsAbs(dir) || strings.ContainsRune(dir, filepath.ListSeparator) {
		return nil
	}
	pkg := filepath.Join(dir, "rebrew")
	if os.Mkdir(pkg, 0700) != nil || os.WriteFile(filepath.Join(pkg, "__init__.py"), stockAdapter, 0600) != nil {
		return nil
	}
	if explicit := os.Getenv("PYTHONPATH"); explicit != "" {
		dir = explicit + string(filepath.ListSeparator) + dir
	}
	return []string{"PYTHONPATH=" + dir}
}
