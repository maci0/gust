package fleet

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// A provider says how to run a script on a machine with its input and output
// connected. It is a command line with the placeholders {name} and {script},
// or the name of a built-in one. The words are never passed to a shell, so a
// placeholder always stays inside its argument.
//
// Nothing outside this file knows how a machine is reached.
const (
	sortieProvider = "sortie"
	sshProvider    = "ssh"
)

// Sortie sessions of other projects must stay out of reach, so their names
// need the prefix. Other names must be safe as one argument.
var machinePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.@:/-]{0,252}$`)

func (c Config) provider() string {
	if c.Provider == "" {
		return sortieProvider
	}
	return c.Provider
}

func (c Config) validateProvider() error {
	switch c.provider() {
	case sortieProvider:
		return nil
	case sshProvider:
	default:
		words := strings.Fields(c.Provider)
		if len(words) < 2 {
			return fmt.Errorf("unknown provider %q, expected sortie, ssh or a command with {name} and {script}", c.Provider)
		}
		if strings.HasPrefix(words[0], "-") || strings.Contains(words[0], "{") {
			return errors.New("a provider has to begin with a program")
		}
		for _, field := range []string{"{name}", "{script}"} {
			if !strings.Contains(c.Provider, field) {
				return fmt.Errorf("the provider command needs %s", field)
			}
		}
	}
	if c.Sortie != "" {
		return errors.New("a Sortie path needs the sortie provider")
	}
	return nil
}

func (c Config) validName(name string) bool {
	if c.provider() == sortieProvider {
		return namePattern.MatchString(name)
	}
	return machinePattern.MatchString(name)
}

// arguments is the command that runs a script on one enrolled machine, on
// this computer or on the gateway.
func (c Config) arguments(name, script string) ([]string, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	if !c.validName(name) || !slices.Contains(c.Workers, name) {
		return nil, errors.New("unsafe machine name")
	}
	switch c.provider() {
	case sortieProvider:
		program := c.Sortie
		if program == "" {
			program = "sortie"
		}
		return []string{program, "exec", name, "--", script}, nil
	case sshProvider:
		// The login shell of the machine may not be a POSIX shell.
		return append(slices.Clone(sshCommand), name, "sh -c "+quote(script)), nil
	}
	words := strings.Fields(c.Provider)
	fill := strings.NewReplacer("{name}", name, "{script}", script)
	for i := range words {
		words[i] = fill.Replace(words[i])
	}
	return words, nil
}

// Exec prepares a script for one enrolled machine, through the gateway if
// there is one.
func (c Config) Exec(ctx context.Context, name, script string) (*exec.Cmd, error) {
	args, err := c.arguments(name, script)
	if err != nil {
		return nil, err
	}
	if c.Via == "" {
		return command(ctx, args)
	}
	for i := range args {
		args[i] = quote(args[i])
	}
	return ssh(ctx, c.Via, strings.Join(args, " ")), nil
}

// command runs here, on the client or on the gateway.
func command(ctx context.Context, args []string) (*exec.Cmd, error) {
	if len(args) == 0 {
		return nil, errors.New("empty provider command")
	}
	program := args[0]
	if program == "sortie" {
		if _, err := exec.LookPath(program); err != nil {
			if home, err := os.UserHomeDir(); err == nil {
				program = filepath.Join(home, "go", "bin", "sortie")
			}
		}
	}
	return exec.CommandContext(ctx, program, args[1:]...), nil
}

var sshCommand = []string{"ssh", "-T", "-o", "BatchMode=yes", "-o", "ConnectTimeout=12", "-o", "ServerAliveInterval=15", "-o", "ServerAliveCountMax=2", "--"}

func ssh(ctx context.Context, host, remote string) *exec.Cmd {
	return exec.CommandContext(ctx, sshCommand[0], append(slices.Clone(sshCommand[1:]), host, remote)...)
}

// quote protects one argument from the shell on an SSH host.
func quote(s string) string {
	if plainWord.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

var plainWord = regexp.MustCompile(`^[a-zA-Z0-9_./:@+-]+$`)

// Reach describes in a few words how machines are reached.
func (c Config) Reach() string {
	text, _, _ := strings.Cut(c.provider(), " ")
	text = filepath.Base(text)
	if c.Via != "" {
		text += " on " + c.Via
	}
	return text
}
