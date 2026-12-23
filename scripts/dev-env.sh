# Sourced by the scripts and Make targets that run a local copy. Sets where that
# copy stores its files. .env.local, which git ignores, may set any MINKE_ variable;
# a variable that is already set wins. Needs $root.
if [ -f "$root/.env.local" ]; then
  while IFS='=' read -r name value || [ -n "$name" ]; do
    case "$name" in
      MINKE_*) eval "[ -n \"\${$name:-}\" ] || export $name=\"\$value\"" ;;
    esac
  done < "$root/.env.local"
fi
MINKE_APP_PATH="${MINKE_APP_PATH:-scratch/local}"
case "$MINKE_APP_PATH" in
  /*) ;;
  *) MINKE_APP_PATH="$root/$MINKE_APP_PATH" ;;
esac
export MINKE_APP_PATH
