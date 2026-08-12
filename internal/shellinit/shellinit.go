// Package shellinit emits the shell integration.
package shellinit

import (
	"fmt"
	"strings"
)

var Supported = []string{"zsh", "bash", "fish"}

func Render(shell, binary string) (string, error) {
	switch shell {
	case "zsh":
		return render(zshTemplate, binary), nil
	case "bash":
		return render(bashTemplate, binary), nil
	case "fish":
		return render(fishTemplate, binary), nil
	default:
		return "", fmt.Errorf("unsupported shell %q (supported: %s)", shell, strings.Join(Supported, ", "))
	}
}

func render(tmpl, binary string) string {
	return strings.ReplaceAll(tmpl, "@BIN@", binary)
}

// session ID from $RANDOM, not the binary: no subprocess at shell startup, and
// it only has to be unique among live shells
const zshTemplate = `# taloswitch shell integration (zsh)
export TALOSWITCH_SHELL_PID=$$
if [ -z "${TALOSWITCH_SESSION_ID:-}" ]; then
  export TALOSWITCH_SESSION_ID="${RANDOM}${RANDOM}${RANDOM}"
fi

_taloswitch_eval() {
  local __tsw_sub="$1"; shift
  local __tsw_out __tsw_rc
  __tsw_out="$('@BIN@' "$__tsw_sub" "$@")"
  __tsw_rc=$?
  if [ $__tsw_rc -eq 0 ] && [ -n "$__tsw_out" ]; then
    eval "$__tsw_out"
  fi
  return $__tsw_rc
}

tsw() { _taloswitch_eval ctx "$@" }
tsn() { _taloswitch_eval node "$@" }

taloswitch() {
  case "$1" in
    ctx|node) _taloswitch_eval "$@" ;;
    *) '@BIN@' "$@" ;;
  esac
}

_taloswitch_exit() { '@BIN@' _cleanup >/dev/null 2>&1 }
autoload -Uz add-zsh-hook 2>/dev/null && add-zsh-hook zshexit _taloswitch_exit

if command -v compdef >/dev/null 2>&1; then
  _taloswitch_ctx_complete() { compadd -- ${(f)"$('@BIN@' _complete contexts 2>/dev/null)"} }
  _taloswitch_node_complete() { compadd -- ${(f)"$('@BIN@' _complete nodes 2>/dev/null)"} }
  compdef _taloswitch_ctx_complete tsw
  compdef _taloswitch_node_complete tsn
fi
`

const bashTemplate = `# taloswitch shell integration (bash)
export TALOSWITCH_SHELL_PID=$$
if [ -z "${TALOSWITCH_SESSION_ID:-}" ]; then
  export TALOSWITCH_SESSION_ID="${RANDOM}${RANDOM}${RANDOM}"
fi

_taloswitch_eval() {
  local __tsw_sub="$1"; shift
  local __tsw_out __tsw_rc
  __tsw_out="$('@BIN@' "$__tsw_sub" "$@")"
  __tsw_rc=$?
  if [ $__tsw_rc -eq 0 ] && [ -n "$__tsw_out" ]; then
    eval "$__tsw_out"
  fi
  return $__tsw_rc
}

tsw() { _taloswitch_eval ctx "$@"; }
tsn() { _taloswitch_eval node "$@"; }

taloswitch() {
  case "$1" in
    ctx|node) _taloswitch_eval "$@" ;;
    *) '@BIN@' "$@" ;;
  esac
}

# chain, don't replace, an existing EXIT trap
_taloswitch_exit() { '@BIN@' _cleanup >/dev/null 2>&1; }
_taloswitch_prev_trap="$(trap -p EXIT | sed "s/^trap -- '//; s/' EXIT$//")"
if [ -n "$_taloswitch_prev_trap" ]; then
  trap "$_taloswitch_prev_trap; _taloswitch_exit" EXIT
else
  trap _taloswitch_exit EXIT
fi
unset _taloswitch_prev_trap

_taloswitch_ctx_bash_complete() {
  local cur="${COMP_WORDS[COMP_CWORD]}"
  COMPREPLY=( $(compgen -W "$('@BIN@' _complete contexts 2>/dev/null)" -- "$cur") )
}
_taloswitch_node_bash_complete() {
  local cur="${COMP_WORDS[COMP_CWORD]}"
  COMPREPLY=( $(compgen -W "$('@BIN@' _complete nodes 2>/dev/null)" -- "$cur") )
}
complete -F _taloswitch_ctx_bash_complete tsw
complete -F _taloswitch_node_bash_complete tsn
`

// no POSIX-style eval-from-substitution in fish; TALOSWITCH_SHELL asks for
// fish-flavoured output
const fishTemplate = `# taloswitch shell integration (fish)
set -gx TALOSWITCH_SHELL_PID $fish_pid
if not set -q TALOSWITCH_SESSION_ID
    set -gx TALOSWITCH_SESSION_ID (random)(random)(random)
end
set -gx TALOSWITCH_SHELL fish

function _taloswitch_eval
    set -l __tsw_sub $argv[1]
    set -e argv[1]
    set -l __tsw_out ('@BIN@' $__tsw_sub $argv)
    set -l __tsw_rc $status
    if test $__tsw_rc -eq 0; and test -n "$__tsw_out"
        eval (string join \n $__tsw_out)
    end
    return $__tsw_rc
end

function tsw --description 'Switch Talos context for this shell'
    _taloswitch_eval ctx $argv
end

function tsn --description 'Switch Talos nodes for this shell'
    _taloswitch_eval node $argv
end

function taloswitch
    switch "$argv[1]"
        case ctx node
            _taloswitch_eval $argv
        case '*'
            '@BIN@' $argv
    end
end

function _taloswitch_exit --on-event fish_exit
    '@BIN@' _cleanup >/dev/null 2>&1
end

complete -c tsw -f -a "('@BIN@' _complete contexts 2>/dev/null)"
complete -c tsn -f -a "('@BIN@' _complete nodes 2>/dev/null)"
`
