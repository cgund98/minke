#!/usr/bin/env bash
# Runs a copy of the API and the UI for this worktree, in the background, on
# ports of its own. Several worktrees can each run one. State is in .stack/.
#
#   stack.sh up                  build the API and start both, or restart them
#   stack.sh down                stop both
#   stack.sh status              URLs, health, and log files
#   stack.sh shot [page] [file]  screenshot of the UI, by default .stack/shot.png
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
dir="$root/.stack"
api_bin="$dir/minke-api"
. "$root/scripts/dev-env.sh"
vite="$root/frontend/node_modules/vite/bin/vite.js"

fail() { echo "stack: $*" >&2; exit 1; }

# Prints the PID in a file if that process is still the one we started. A PID can
# be reused, so its command line has to match too.
running() { # name, expected command
  local pid
  pid="$(cat "$dir/$1.pid" 2>/dev/null)" || return 1
  case "$(ps -ww -o command= -p "$pid" 2>/dev/null)" in
    *"$2"*) echo "$pid" ;;
    *) return 1 ;;
  esac
}

stop() { # name, expected command
  local pid
  if pid="$(running "$1" "$2")"; then
    kill "$pid"
    for _ in $(seq 100); do
      running "$1" "$2" >/dev/null || break
      sleep 0.1
    done
    if running "$1" "$2" >/dev/null; then
      echo "stack: $1 did not stop in 10 seconds; killing it" >&2
      kill -9 "$pid"
    fi
  fi
  rm -f "$dir/$1.pid"
}

down() {
  stop web "$vite"
  stop api "$api_bin"
}

healthy() { curl -fsS --max-time 2 "$WEB_URL/api/v1/health" 2>/dev/null; }

load() { [ -f "$dir/env" ] && . "$dir/env"; }

up() {
  [ -f "$vite" ] || fail "run 'make setup' first"
  mkdir -p "$dir"
  # Build before stopping, so a compile error leaves the old copy running.
  "$root/scripts/build-guest.sh"
  (cd "$root/backend" && go build -o "$api_bin.new" ./cmd/minke-api)
  down
  mv "$api_bin.new" "$api_bin"

  # Keep the ports of the last time, so an open page still works.
  if ! load; then
    read -r api_port web_port < <(node -e '
      const net = require("node:net")
      const servers = [net.createServer(), net.createServer()]
      Promise.all(servers.map((s) => new Promise((ok) => s.listen(0, "127.0.0.1", ok)))).then(() => {
        console.log(servers.map((s) => s.address().port).join(" "))
        servers.forEach((s) => s.close())
      })')
    printf 'API_ADDR=127.0.0.1:%s\nWEB_PORT=%s\nWEB_URL=http://127.0.0.1:%s\n' \
      "$api_port" "$web_port" "$web_port" > "$dir/env"
    load
  fi

  : > "$dir/api.log"
  nohup "$api_bin" --dev --addr "$API_ADDR" --allow-origin "$WEB_URL" \
    < /dev/null > "$dir/api.log" 2>&1 &
  echo $! > "$dir/api.pid"
  cd "$root/frontend"
  MINKE_API="http://$API_ADDR" nohup node "$vite" --host 127.0.0.1 --port "$WEB_PORT" --strictPort \
    < /dev/null > "$dir/web.log" 2>&1 &
  echo $! > "$dir/web.pid"

  for _ in $(seq 60); do
    if healthy >/dev/null; then status; return; fi
    if ! running api "$api_bin" >/dev/null || ! running web "$vite" >/dev/null; then break; fi
    sleep 0.25
  done
  echo "--- api.log" >&2; tail -n 20 "$dir/api.log" >&2
  echo "--- web.log" >&2; tail -n 20 "$dir/web.log" >&2
  down
  rm -f "$dir/env" # The ports may be what was wrong.
  fail "did not start; the logs are above"
}

status() {
  if ! load || ! running api "$api_bin" >/dev/null || ! running web "$vite" >/dev/null; then
    echo "not running (start it with 'make up')"
    return 1
  fi
  echo "UI      $WEB_URL"
  echo "API     http://$API_ADDR (docs at /docs)"
  echo "health  $(healthy || echo 'no answer')"
  echo "files   $MINKE_APP_PATH"
  echo "logs    ${dir#"$root"/}/api.log  ${dir#"$root"/}/web.log"
}

shot() { # page, file
  status >/dev/null || fail "not running (start it with 'make up')"
  local file="${2:-$dir/shot.png}"
  case "$file" in /*) ;; *) file="$PWD/$file" ;; esac
  cd "$root/frontend"
  pnpm exec playwright screenshot --browser webkit --viewport-size 1280,820 \
    --wait-for-timeout 1000 "$WEB_URL${1:-/}" "$file" >/dev/null
  echo "$file"
}

case "${1:-}" in
  up) up ;;
  down) down ;;
  status) status ;;
  shot) shot "${2:-}" "${3:-}" ;;
  *) sed -n '2,8s/^# \{0,1\}//p' "${BASH_SOURCE[0]}"; exit 2 ;;
esac
