package traditional

import (
	"os"
	"os/exec"
	"path/filepath"

	"gust/internal/fleet"
)

// Sortie transport is opt-in independently of the Zig pool. Conventional
// distcc settings, including an explicit empty value, always take precedence.
func (o Options) sortieDistcc(cmd *exec.Cmd) bool {
	if o.Local || o.NoCache || os.Getenv("GUST_DISTCC") != "sortie" || optional("distcc") == "" {
		return false
	}
	for _, key := range []string{"DISTCC_HOSTS", "DISTCC_SSH"} {
		if _, ok := os.LookupEnv(key); ok {
			o.trace("distcc", "preserved explicit "+key)
			return false
		}
	}
	config, err := fleet.Load("", "")
	if err != nil {
		o.trace("distcc", err.Error())
		return false
	}
	hosts, err := config.DistccHosts()
	if err != nil {
		o.trace("distcc", err.Error())
		return false
	}
	self, err := os.Executable()
	if err != nil || !filepath.IsAbs(self) {
		o.trace("distcc", "cannot locate Gust transport")
		return false
	}
	// Recursive builds change directories. Keep the file selection stable.
	if file := os.Getenv("GUST_CONFIG"); file != "" && !filepath.IsAbs(file) {
		full, err := filepath.Abs(file)
		if err != nil {
			return false
		}
		cmd.Env = append(cmd.Env, "GUST_CONFIG="+full)
	}
	cmd.Env = append(cmd.Env, "DISTCC_SSH="+self, "DISTCC_HOSTS="+hosts)
	if o.Trace {
		cmd.Env = append(cmd.Env, "GUST_INTERNAL_DISTCC_TRACE=1")
	}
	o.trace("distcc", "Sortie transport "+hosts)
	return true
}
