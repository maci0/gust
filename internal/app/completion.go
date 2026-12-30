package app

import (
	"fmt"
	"io"
	"strings"
)

type command struct {
	name, about string
	args        []string // completed after the name
	tool        bool     // continue with the tool's own completion
}

// commands is the single list behind completion. Tests compare it with the
// help text and the dispatcher.
var commands = []command{
	{name: "zig", about: "Run Zig with caching and workers", tool: true},
	{name: "make", about: "Run Make with compiler wrappers", tool: true},
	{name: "cmake", about: "Run CMake with a compiler launcher", tool: true},
	{name: "ninja", about: "Run Ninja with compiler wrappers", tool: true},
	{name: "cargo", about: "Run Cargo with sccache", tool: true},
	{name: "cc", about: "Run the C compiler", tool: true},
	{name: "c++", about: "Run the C++ compiler", tool: true},
	{name: "gcc", about: "Run GCC", tool: true},
	{name: "g++", about: "Run G++", tool: true},
	{name: "clang", about: "Run Clang", tool: true},
	{name: "clang++", about: "Run Clang++", tool: true},
	{name: "rustc", about: "Run rustc with sccache", tool: true},
	{name: "workers", about: "Manage trusted Sortie workers", args: []string{"list", "set", "check", "disconnect", "clear", "--json"}},
	{name: "cache", about: "Inspect and limit the local cache", args: []string{"stats", "verify", "prune", "clear", "--max-size", "--json"}},
	{name: "doctor", about: "Check this installation", args: []string{"--json"}},
	{name: "update", about: "Check for or install a release", args: []string{"--check", "--version", "--from", "--json"}},
	{name: "completion", about: "Print a shell completion script", args: []string{"bash", "zsh", "fish"}},
	{name: "version", about: "Show the version"},
	{name: "help", about: "Show the command summary"},
}

var globalOptions = []string{"--trace", "--trace=json", "--workers=", "--via=", "--local", "--no-cache", "--version", "--help"}

const completionHelp = `USAGE
  gust completion bash | zsh | fish

EXAMPLES
  source <(gust completion bash)      Enable in this Bash session
  source <(gust completion zsh)       Enable in this Zsh session
  gust completion fish | source       Enable in this Fish session
`

func completion(args []string, out, diag io.Writer) int {
	if len(args) == 1 {
		switch args[0] {
		case "bash":
			bashCompletion(out)
			return 0
		case "zsh":
			zshCompletion(out)
			return 0
		case "fish":
			fishCompletion(out)
			return 0
		case "-h", "--help":
			fmt.Fprint(out, completionHelp)
			return 0
		}
	}
	fmt.Fprintln(diag, "gust: expected completion bash, zsh or fish")
	return 2
}

func commandNames(match func(command) bool) []string {
	var names []string
	for _, c := range commands {
		if match(c) {
			names = append(names, c.name)
		}
	}
	return names
}

func all(command) bool { return true }

func bashCompletion(out io.Writer) {
	fmt.Fprintf(out, `_gust() {
  local cur=${COMP_WORDS[COMP_CWORD]} i=1
  COMPREPLY=()
  while (( i < COMP_CWORD )) && [[ ${COMP_WORDS[i]} == [-=]* || ${COMP_WORDS[i-1]} == "=" ]]; do (( i++ )); done
  if (( i == COMP_CWORD )); then
    if [[ $cur == -* ]]; then
      COMPREPLY=($(compgen -W "%s" -- "$cur"))
      [[ ${COMPREPLY[0]-} == *= ]] && compopt -o nospace
    else
      COMPREPLY=($(compgen -W "%s" -- "$cur"))
    fi
    return
  fi
  case ${COMP_WORDS[i]} in
`, strings.Join(globalOptions, " "), strings.Join(commandNames(all), " "))
	for _, c := range commands {
		if len(c.args) > 0 {
			fmt.Fprintf(out, "    %s) COMPREPLY=($(compgen -W \"%s\" -- \"$cur\")) ;;\n", c.name, strings.Join(c.args, " "))
		}
	}
	fmt.Fprint(out, `    *) if declare -F _command_offset >/dev/null; then _command_offset "$i"; fi ;;
  esac
}
complete -o bashdefault -o default -F _gust gust
`)
}

func zshCompletion(out io.Writer) {
	fmt.Fprint(out, "#compdef gust\n_gust() {\n  local -a commands\n  commands=(\n")
	for _, c := range commands {
		fmt.Fprintf(out, "    '%s:%s'\n", c.name, c.about)
	}
	fmt.Fprintf(out, `  )
  integer i=2
  while (( i < CURRENT )) && [[ ${words[i]} == -* ]]; do (( i++ )); done
  if (( i == CURRENT )); then
    if [[ ${words[CURRENT]} == -* ]]; then
      compadd -- %s
    else
      _describe command commands
    fi
    return
  fi
  case ${words[i]} in
`, strings.Join(globalOptions, " "))
	for _, c := range commands {
		if len(c.args) > 0 {
			fmt.Fprintf(out, "    %s) compadd -- %s ;;\n", c.name, strings.Join(c.args, " "))
		}
	}
	fmt.Fprint(out, `    *) shift $(( i - 1 )) words; (( CURRENT -= i - 1 )); _normal ;;
  esac
}
if [[ ${funcstack[1]} == _gust ]]; then _gust "$@"; else compdef _gust gust; fi
`)
}

func fishCompletion(out io.Writer) {
	names := strings.Join(commandNames(all), " ")
	fmt.Fprintf(out, "complete -c gust -f\nset -l none 'not __fish_seen_subcommand_from %s'\n", names)
	for _, o := range globalOptions {
		if name, ok := strings.CutSuffix(o, "="); ok {
			fmt.Fprintf(out, "complete -c gust -n \"$none\" -l %s -r\n", name[2:])
		} else {
			fmt.Fprintf(out, "complete -c gust -n \"$none\" -a '%s'\n", o)
		}
	}
	for _, c := range commands {
		fmt.Fprintf(out, "complete -c gust -n \"$none\" -a '%s' -d '%s'\n", c.name, c.about)
		if len(c.args) > 0 {
			fmt.Fprintf(out, "complete -c gust -n '__fish_seen_subcommand_from %s' -a '%s'\n", c.name, strings.Join(c.args, " "))
		}
	}
	tools := strings.Join(commandNames(func(c command) bool { return c.tool }), " ")
	fmt.Fprintf(out, "complete -c gust -n '__fish_seen_subcommand_from %s' -a '(__fish_complete_subcommand)'\n", tools)
}
