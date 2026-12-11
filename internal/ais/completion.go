package ais

import (
	"ais/core"
	"errors"
	"fmt"
)

func (a *app) completionCommand(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: ais completion <zsh|bash>")
	}
	switch args[0] {
	case "zsh":
		_, err := fmt.Fprint(a.out, zshCompletionScript)
		return err
	case "bash":
		_, err := fmt.Fprint(a.out, bashCompletionScript)
		return err
	default:
		return errors.New("usage: ais completion <zsh|bash>")
	}
}

func (a *app) completeProfilesCommand(args []string) error {
	if len(args) != 1 || !core.KnownProvider(args[0]) {
		return nil
	}
	st, err := a.s.Read()
	if err != nil {
		return nil
	}
	inv := core.CollectAccountInventory(a.s, a.home, a.env, a.selfPath(), st, args[0])
	for _, entry := range inv.Group(args[0]).Registered {
		if _, err := fmt.Fprintln(a.out, entry.Name); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintln(a.out, "default")
	return err
}

const zshCompletionScript = `#compdef ais

_ais() {
  local -a subcommands providers
  subcommands=(
    'add:Add account via OAuth or --from'
    'ls:List accounts and active selection'
    'list:Alias for ls'
    'rename:Rename an account'
    'mv:Alias for rename'
    'rm:Remove an account from AIS'
    'login:Reauthenticate an account'
    'doctor:Run local diagnostics'
    'usage:Read native account quotas'
    'gc:Inspect or clean retained profile roots'
    'current:Print active account for prompt integration'
    'run:Run a CLI once with a specific profile'
    'env:Print isolated shell environment for a profile'
    'pin:Pin a profile in current directory .aisrc'
    'unpin:Remove provider pin from .aisrc'
    'sync:Synchronize non-credential assets across profiles'
    'completion:Generate shell completion script'
    'codex:Select Codex account'
    'claude:Select Claude Code account'
    'agy:Select Antigravity account'
    'help:Show help'
  )
  providers=(codex claude agy opencode)

  if (( CURRENT == 2 )); then
    _describe 'command' subcommands
    return
  fi

  local cmd="${words[2]}"
  case "$cmd" in
    ls|list)
      _arguments '--json[Output JSON]'
      ;;
    doctor)
      _arguments '--auth[Check native OAuth status]' '--json[Output JSON]'
      ;;
    usage)
      _arguments '--json[Output JSON]'
      ;;
    gc)
      _arguments '(--yes -y)'{--yes,-y}'[Delete retained roots]' '--logout[Run native logout before deleting managed roots]' '--json[Output JSON]'
      ;;
    current)
      _arguments '--json[Output JSON]' '1:provider:(codex claude agy opencode)'
      ;;
    env)
      if (( CURRENT == 3 )); then
        _describe 'provider' providers
      elif (( CURRENT == 4 )); then
        local -a profiles
        profiles=(${(f)"$(ais __complete "${words[3]}" 2>/dev/null)"})
        _describe 'profile' profiles
      else
        _arguments '--json[Output JSON]'
      fi
      ;;
    run|pin)
      if (( CURRENT == 3 )); then
        _describe 'provider' providers
      elif (( CURRENT == 4 )); then
        local -a profiles
        profiles=(${(f)"$(ais __complete "${words[3]}" 2>/dev/null)"})
        _describe 'profile' profiles
      fi
      ;;
    unpin)
      if (( CURRENT == 3 )); then
        _describe 'provider' providers
      fi
      ;;
    sync)
      if (( CURRENT == 3 )); then
        _describe 'provider' providers
      else
        _arguments '--all[Sync to all managed profiles]' '--from[Source profile or default]:source:' '--only[Comma-separated assets]:assets:' '--force[Overwrite existing files]' '--dry-run[Preview without writing]' '--json[Output JSON]'
      fi
      ;;
    completion)
      _arguments '1:shell:(zsh bash)'
      ;;
    codex|claude|agy)
      if (( CURRENT == 3 )); then
        local -a profiles
        profiles=(${(f)"$(ais __complete "$cmd" 2>/dev/null)"})
        _describe 'profile' profiles
      fi
      ;;
    rm|login|rename|mv)
      if (( CURRENT == 3 )); then
        _describe 'provider' providers
      elif (( CURRENT == 4 )); then
        local -a profiles
        profiles=(${(f)"$(ais __complete "${words[3]}" 2>/dev/null)"})
        _describe 'profile' profiles
      fi
      ;;
    add)
      if (( CURRENT == 3 )); then
        _describe 'provider' providers
      elif (( CURRENT >= 5 )); then
        _arguments '--from[Link existing directory]:directory:_files -/'
      fi
      ;;
  esac
}

compdef _ais ais
`

const bashCompletionScript = `_ais_completions() {
  local cur prev cmd
  COMPREPLY=()
  cur="${COMP_WORDS[COMP_CWORD]}"
  prev="${COMP_WORDS[COMP_CWORD-1]}"

  if [[ ${COMP_CWORD} -eq 1 ]]; then
    COMPREPLY=( $(compgen -W "add ls list rename mv rm login doctor usage gc current run env pin unpin sync completion codex claude agy opencode help" -- "$cur") )
    return 0
  fi

  cmd="${COMP_WORDS[1]}"
  case "$cmd" in
    ls|list|usage)
      COMPREPLY=( $(compgen -W "--json" -- "$cur") )
      ;;
    doctor)
      COMPREPLY=( $(compgen -W "--auth --json" -- "$cur") )
      ;;
    gc)
      COMPREPLY=( $(compgen -W "--yes -y --logout --json" -- "$cur") )
      ;;
    current)
      COMPREPLY=( $(compgen -W "codex claude agy opencode --json" -- "$cur") )
      ;;
    env|run|pin)
      if [[ ${COMP_CWORD} -eq 2 ]]; then
        COMPREPLY=( $(compgen -W "codex claude agy opencode" -- "$cur") )
      elif [[ ${COMP_CWORD} -eq 3 ]]; then
        local profiles
        profiles="$(ais __complete "${COMP_WORDS[2]}" 2>/dev/null)"
        COMPREPLY=( $(compgen -W "$profiles" -- "$cur") )
      elif [[ "$cmd" == "env" ]]; then
        COMPREPLY=( $(compgen -W "--json" -- "$cur") )
      fi
      ;;
    unpin)
      if [[ ${COMP_CWORD} -eq 2 ]]; then
        COMPREPLY=( $(compgen -W "codex claude agy opencode" -- "$cur") )
      fi
      ;;
    sync)
      if [[ ${COMP_CWORD} -eq 2 ]]; then
        COMPREPLY=( $(compgen -W "codex claude agy opencode" -- "$cur") )
      else
        COMPREPLY=( $(compgen -W "--all --from --only --force --dry-run --json" -- "$cur") )
      fi
      ;;
    completion)
      COMPREPLY=( $(compgen -W "zsh bash" -- "$cur") )
      ;;
    codex|claude|agy)
      if [[ ${COMP_CWORD} -eq 2 ]]; then
        local profiles
        profiles="$(ais __complete "$cmd" 2>/dev/null)"
        COMPREPLY=( $(compgen -W "$profiles" -- "$cur") )
      fi
      ;;
    rm|login|rename|mv)
      if [[ ${COMP_CWORD} -eq 2 ]]; then
        COMPREPLY=( $(compgen -W "codex claude agy" -- "$cur") )
      elif [[ ${COMP_CWORD} -eq 3 ]]; then
        local profiles
        profiles="$(ais __complete "${COMP_WORDS[2]}" 2>/dev/null)"
        COMPREPLY=( $(compgen -W "$profiles" -- "$cur") )
      fi
      ;;
    add)
      if [[ ${COMP_CWORD} -eq 2 ]]; then
        COMPREPLY=( $(compgen -W "codex claude agy" -- "$cur") )
      elif [[ "$prev" == "--from" ]]; then
        COMPREPLY=( $(compgen -d -- "$cur") )
      else
        COMPREPLY=( $(compgen -W "--from" -- "$cur") )
      fi
      ;;
  esac
}

complete -F _ais_completions ais
`
