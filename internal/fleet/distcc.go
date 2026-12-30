package fleet

import (
	"context"
	"errors"
	"os/exec"
	"path"
	"strings"
)

// DistccHosts uses distcc's SSH mode. Each slot is an already-enrolled
// session, and the connection command is Gust itself, not a TCP listener.
func (c Config) DistccHosts() (string, error) {
	if err := c.Validate(); err != nil {
		return "", err
	}
	if len(c.Workers) == 0 {
		return "", errors.New("no Sortie workers enrolled for distcc")
	}
	if c.provider() != sortieProvider {
		return "", errors.New("the distcc transport supports only Sortie workers")
	}
	hosts := make([]string, 0, len(c.Workers))
	for _, name := range c.Workers {
		hosts = append(hosts, "@"+name+"/1")
	}
	return strings.Join(hosts, " "), nil
}

func distccdPath(value string) (string, error) {
	if value == "" || value == "distccd" {
		return "distccd", nil
	}
	if !path.IsAbs(value) || path.Clean(value) != value || path.Base(value) != "distccd" || !binPattern.MatchString(value) {
		return "", errors.New("GUST_DISTCCD must be an absolute worker path ending in /distccd")
	}
	return value, nil
}

// DistccSession accepts only the fixed argument vectors sent by distcc's SSH
// client. Never forward a caller-provided remote command or daemon options.
// distcc 3.4 can supply the extra protocol flag even in one-shot stdio mode.
func (c Config) DistccSession(ctx context.Context, args []string, service string) (*exec.Cmd, error) {
	const enable = "--enable-tcp-insecure"
	if (len(args) != 3 && len(args) != 4) || args[1] != "distccd" || args[2] != "--inetd" ||
		(len(args) == 4 && args[3] != enable) {
		return nil, errors.New("unexpected distcc transport arguments")
	}
	server, err := distccdPath(service)
	if err != nil {
		return nil, err
	}
	command := "exec " + server + " --inetd"
	if len(args) == 4 {
		command += " " + enable
	}
	return c.Exec(ctx, args[0], command)
}
