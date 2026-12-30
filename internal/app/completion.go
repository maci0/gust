package app

import (
	"fmt"
	"io"
	"strings"
)

var globalOptions = []string{"--trace", "--trace=json", "--workers=", "--via=", "--local", "--no-cache", "--version", "--help"}

const completionHelp = `USAGE
  gust completion bash | zsh | fish

EXAMPLES
  source <(gust completion bash)      Enable in this Bash session
  source <(gust completion zsh)       Enable in this Zsh session
  gust completion fish | source       Enable in this Fish session
`

func completion(shell string, out io.Writer) {
	switch shell {
	case "bash":
		bashCompletion(out)
	case "zsh":
		zshCompletion(out)
	case "fish":
		fishCompletion(out)
	}
}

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
`, strings.Join(globalOptions, " "), strings.Join(top(all), " "))
	for _, name := range top(all) {
		if words := following(name); len(words) > 0 {
			fmt.Fprintf(out, "    %s) COMPREPLY=($(compgen -W \"%s\" -- \"$cur\")) ;;\n", name, strings.Join(words, " "))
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
	for _, name := range top(all) {
		fmt.Fprintf(out, "    '%s:%s'\n", name, summary(name))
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
	for _, name := range top(all) {
		if words := following(name); len(words) > 0 {
			fmt.Fprintf(out, "    %s) compadd -- %s ;;\n", name, strings.Join(words, " "))
		}
	}
	fmt.Fprint(out, `    *) shift $(( i - 1 )) words; (( CURRENT -= i - 1 )); _normal ;;
  esac
}
if [[ ${funcstack[1]} == _gust ]]; then _gust "$@"; else compdef _gust gust; fi
`)
}

func fishCompletion(out io.Writer) {
	names := strings.Join(top(all), " ")
	fmt.Fprintf(out, "complete -c gust -f\nset -l none 'not __fish_seen_subcommand_from %s'\n", names)
	for _, o := range globalOptions {
		if name, ok := strings.CutSuffix(o, "="); ok {
			fmt.Fprintf(out, "complete -c gust -n \"$none\" -l %s -r\n", name[2:])
		} else {
			fmt.Fprintf(out, "complete -c gust -n \"$none\" -a '%s'\n", o)
		}
	}
	for _, name := range top(all) {
		fmt.Fprintf(out, "complete -c gust -n \"$none\" -a '%s' -d '%s'\n", name, summary(name))
		if words := following(name); len(words) > 0 {
			fmt.Fprintf(out, "complete -c gust -n '__fish_seen_subcommand_from %s' -a '%s'\n", name, strings.Join(words, " "))
		}
	}
	tools := strings.Join(top(func(c command) bool { return c.tool }), " ")
	fmt.Fprintf(out, "complete -c gust -n '__fish_seen_subcommand_from %s' -a '(__fish_complete_subcommand)'\n", tools)
}
