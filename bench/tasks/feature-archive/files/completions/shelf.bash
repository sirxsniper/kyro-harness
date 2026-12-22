_shelf() {
  local word="${COMP_WORDS[COMP_CWORD]}"
  if [ "$COMP_CWORD" = 1 ]; then
    COMPREPLY=($(compgen -W "add find help list rename show" -- "$word"))
  fi
}
complete -F _shelf shelf
