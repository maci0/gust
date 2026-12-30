// Package fleet manages explicitly enrolled Sortie sessions. It never
// provisions a VM, scans other sessions or changes a provider setting.
package fleet

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"gust/internal/store"
)

type Config struct {
	Workers []string `json:"workers"`
	Via     string   `json:"via,omitempty"`
	Sortie  string   `json:"sortie,omitempty"`
	// Idle is how long an unused session stays open for the next build.
	Idle time.Duration `json:"-"`
}

var namePattern = regexp.MustCompile(`^gust-[a-zA-Z0-9][a-zA-Z0-9_.-]{0,57}$`)
var hostPattern = regexp.MustCompile(`^([a-zA-Z0-9][a-zA-Z0-9_.-]*@)?[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)
var binPattern = regexp.MustCompile(`^[a-zA-Z0-9_./][a-zA-Z0-9_./+-]*$`)

func (c Config) Validate() error {
	seen := map[string]bool{}
	for _, name := range c.Workers {
		if !namePattern.MatchString(name) {
			return fmt.Errorf("invalid worker %q, expected gust- followed by a session name", name)
		}
		if seen[name] {
			return fmt.Errorf("duplicate worker %q", name)
		}
		seen[name] = true
	}
	if c.Via != "" && !hostPattern.MatchString(c.Via) {
		return errors.New("invalid SSH host alias")
	}
	if c.Sortie != "" && !binPattern.MatchString(c.Sortie) {
		return errors.New("invalid sortie command path")
	}
	return nil
}

func configPath() (string, error) {
	if v := os.Getenv("GUST_CONFIG"); v != "" {
		return filepath.Abs(v)
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "gust", "workers.json"), nil
}

func (c Config) Save() error {
	if err := c.Validate(); err != nil {
		return err
	}
	path, err := configPath()
	if err != nil {
		return err
	}
	return store.Atomic(path, 0600, func(w io.Writer) error {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(c)
	})
}

// Load trusts only user configuration and explicit environment/CLI values.
// A project checkout cannot silently add a destination for its sources.
func Load(names, via string) (Config, error) {
	var c Config
	if names == "" {
		names = os.Getenv("GUST_WORKERS")
	}
	if names == "" {
		path, err := configPath()
		if err != nil {
			return c, err
		}
		data, err := os.ReadFile(path)
		if err == nil {
			if err := json.Unmarshal(data, &c); err != nil {
				return c, fmt.Errorf("worker config: %w", err)
			}
		} else if !os.IsNotExist(err) {
			return c, err
		}
	} else if names != "off" {
		c.Workers = strings.Fields(strings.ReplaceAll(names, ",", " "))
	}
	if via == "" {
		via = os.Getenv("GUST_VIA")
	}
	if via != "" {
		c.Via = via
	}
	if bin := os.Getenv("GUST_SORTIE"); bin != "" {
		c.Sortie = bin
	}
	var err error
	if c.Idle, err = parseIdle(os.Getenv("GUST_KEEPALIVE")); err != nil {
		return c, err
	}
	return c, c.Validate()
}

// Ready checks everything needed to open a connection that can be verified
// without the network: the gateway client or Sortie CLI and the worker binary.
func (c Config) Ready() error {
	if err := c.Validate(); err != nil {
		return err
	}
	for _, name := range c.Workers {
		cmd, err := c.Exec(context.Background(), name, "true")
		if err != nil {
			return err
		}
		if cmd.Err != nil {
			return cmd.Err
		}
		if _, err := exec.LookPath(cmd.Path); err != nil {
			return fmt.Errorf("cannot run Sortie: %w", err)
		}
		break
	}
	_, err := loadBinary()
	return err
}
