# What bash reads in a terminal of Minke, after the image's /etc/bash.bashrc.

# The window says already whose shell it is. So the prompt is only the folder, as seen from
# the worktree, and nothing in the worktree itself.
minke_worktree=$MINKE_WORKTREE
unset MINKE_WORKTREE
minke_folder() {
  case $PWD in
    "$minke_worktree") ;;
    "$minke_worktree"/*) printf '%s ' "${PWD#"$minke_worktree"/}" ;;
    "$HOME") printf '~ ' ;;
    "$HOME"/*) printf '~/%s ' "${PWD#"$HOME"/}" ;;
    *) printf '%s ' "$PWD" ;;
  esac
}
PS1='$(minke_folder)\$ '

# Last, so that a prompt of the project's own wins.
if [ -r ~/.bashrc ]; then . ~/.bashrc; fi
