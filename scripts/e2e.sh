#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

TMP_DIR="$(mktemp -d /tmp/hockey-e2e.XXXXXX)"
SERVER_PID=""
NODE_PID=""

stop_server() {
    if [[ -n "${SERVER_PID:-}" ]] && kill -0 "$SERVER_PID" 2>/dev/null; then
        kill "$SERVER_PID" 2>/dev/null || true
        wait "$SERVER_PID" 2>/dev/null || true
        SERVER_PID=""
    fi
}

cleanup() {
    local exit_code=$?
    stop_server
    if [[ -n "${NODE_PID:-}" ]] && kill -0 "$NODE_PID" 2>/dev/null; then
        pkill -P "$NODE_PID" 2>/dev/null || true
        kill "$NODE_PID" 2>/dev/null || true
    fi
    rm -rf "$TMP_DIR"
    exit "$exit_code"
}
trap cleanup EXIT INT TERM

pick_free_port() {
    node -e '
const net = require("node:net");
const srv = net.createServer();
srv.listen(0, "127.0.0.1", () => {
  const { port } = srv.address();
  console.log(port);
  srv.close();
});
'
}

wait_for_health() {
    local url="$1"
    for _ in $(seq 1 60); do
        if curl -fsS "$url/up" >/dev/null 2>&1; then
            return 0
        fi
        if ! kill -0 "$SERVER_PID" 2>/dev/null; then
            echo "Servidor encerrou antes de responder /up" >&2
            return 1
        fi
        sleep 0.25
    done
    echo "Timeout aguardando $url/up" >&2
    return 1
}

if [[ ! -f public/build/manifest.json ]]; then
    npm run build >/dev/null
fi

BIN_PATH="$TMP_DIR/hockey-game-go"
go build -o "$BIN_PATH" .

APP_KEY_VALUE="$(node -e 'const c = require("node:crypto"); console.log("base64:" + c.randomBytes(32).toString("base64"));')"
DEMO_PASSWORD_VALUE="$(node -e 'const c = require("node:crypto"); console.log(c.randomBytes(24).toString("base64url"));')"
BASE_DB="$TMP_DIR/base.sqlite"
SHOTS_DIR="$TMP_DIR/shots"
CHAMPIONSHIP_SHOTS_DIR="${CHAMPIONSHIP_SCREENSHOT_DIR:-/tmp/hockey-championships-shots}"
mkdir -p "$SHOTS_DIR"

APP_NAME="Hockey Game" \
APP_ENV="local" \
APP_DEBUG="false" \
APP_KEY="$APP_KEY_VALUE" \
APP_URL="http://127.0.0.1:18080" \
APP_DISPLAY_TIMEZONE="America/Sao_Paulo" \
DATABASE_URL="sqlite:$BASE_DB" \
SESSION_DRIVER="database" \
CACHE_STORE="database" \
QUEUE_CONNECTION="sync" \
REGISTRATION_ENABLED="false" \
MEDIA_DISK="public" \
PUBLIC_DISK_ROOT="$TMP_DIR/public-base" \
DEMO_SEED_ALLOW="true" \
DEMO_SEED_PASSWORD="$DEMO_PASSWORD_VALUE" \
"$BIN_PATH" migrate --force >/dev/null

APP_NAME="Hockey Game" \
APP_ENV="local" \
APP_DEBUG="false" \
APP_KEY="$APP_KEY_VALUE" \
APP_URL="http://127.0.0.1:18080" \
APP_DISPLAY_TIMEZONE="America/Sao_Paulo" \
DATABASE_URL="sqlite:$BASE_DB" \
SESSION_DRIVER="database" \
CACHE_STORE="database" \
QUEUE_CONNECTION="sync" \
REGISTRATION_ENABLED="false" \
MEDIA_DISK="public" \
PUBLIC_DISK_ROOT="$TMP_DIR/public-base" \
DEMO_SEED_ALLOW="true" \
DEMO_SEED_PASSWORD="$DEMO_PASSWORD_VALUE" \
"$BIN_PATH" db:seed demo --force >/dev/null

for script in smoke.mjs recursos.mjs offline.mjs public.mjs championships.mjs; do
    name="${script%.mjs}"
    db_file="$TMP_DIR/${name}.sqlite"
    public_root="$TMP_DIR/public-${name}"
    log_file="$TMP_DIR/${name}-server.log"
    mkdir -p "$public_root"
    cp "$BASE_DB" "$db_file"

    port="$(pick_free_port)"
    app_url="http://127.0.0.1:${port}"

    APP_NAME="Hockey Game" \
    APP_ENV="local" \
    APP_DEBUG="false" \
    APP_KEY="$APP_KEY_VALUE" \
    APP_URL="$app_url" \
    APP_DISPLAY_TIMEZONE="America/Sao_Paulo" \
    SERVER_HOST="127.0.0.1" \
    SERVER_PORT="$port" \
    DATABASE_URL="sqlite:$db_file" \
    SESSION_DRIVER="database" \
    CACHE_STORE="database" \
    QUEUE_CONNECTION="sync" \
    REGISTRATION_ENABLED="false" \
    MEDIA_DISK="public" \
    PUBLIC_DISK_ROOT="$public_root" \
    DEMO_SEED_ALLOW="false" \
    DEMO_SEED_PASSWORD="" \
    "$BIN_PATH" >"$log_file" 2>&1 &
    SERVER_PID=$!

    if ! wait_for_health "$app_url"; then
        cat "$log_file" >&2 || true
        exit 1
    fi

    echo "==> Executando tests/Browser/${script}"
    APP_URL="$app_url" \
    HOCKEY_DEMO_EMAIL="demo@naquadra.test" \
    HOCKEY_DEMO_PASSWORD="$DEMO_PASSWORD_VALUE" \
    SCREENSHOT_DIR="$SHOTS_DIR" \
    CHAMPIONSHIP_SCREENSHOT_DIR="$CHAMPIONSHIP_SHOTS_DIR" \
    timeout 240 node "tests/Browser/${script}"

    stop_server
done

echo "E2E 5/5 concluído com sucesso."
