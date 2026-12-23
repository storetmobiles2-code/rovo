# SPDX-License-Identifier: Apache-2.0
# Shared by the scripts that run on the real server (sourced, not executed).
# shellcheck shell=bash

# shellcheck source=scripts/lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"

SERVER_ENV="${ROVO_SERVER_ENV:-/etc/rovo/rovo.env}"
STATE_DIR="${ROVO_STATE_DIR:-/var/lib/rovo}"
BACKUP_ROOT="${ROVO_BACKUP_ROOT:-/var/backups/rovo}"
RESTIC_IMAGE="restic/restic:0.20.0@sha256:93999df80d4ac6cb148e82d2ef1fe6a81996f17ff535e772723538211b31555a"
# While this file is fresh, a deploy or restore is running and the monitor stays quiet.
MAINTENANCE_FILE="$STATE_DIR/maintenance"

need_root() { [[ $EUID -eq 0 ]] || die "run this as root (or with sudo)"; }

# env_get NAME [default]: one value from the settings file. The file is read, never executed.
env_get() {
  local v
  v="$(sed -n "s/^$1=//p" "$SERVER_ENV" 2>/dev/null | tail -n1 | tr -d '\r')"
  if [[ "$v" == \'*\' && ${#v} -ge 2 ]]; then v="${v:1:${#v}-2}"; fi
  printf '%s' "${v:-${2:-}}"
}

image_repo() { env_get ROVO_IMAGE_REPO ghcr.io/storetmobiles2-code/rovo; }

# The release that is (or was last) running: a tag such as sha-<40 hex digits>.
current_tag() { cat "$STATE_DIR/release" 2>/dev/null || true; }

valid_tag() { [[ "$1" =~ ^sha-[0-9a-f]{40}$ ]]; }

# stack <compose args...>: docker compose for the server setup, at release $TAG or the current one.
stack() {
  local tag="${TAG:-$(current_tag)}" repo
  [[ -n "$tag" ]] || die "nothing is deployed yet (rovo deploy)"
  repo="$(image_repo)"
  ROVO_IMAGE="$repo/backend:$tag" ROVO_WEB_IMAGE="$repo/web:$tag" ROVO_BACKUP_DIR="$BACKUP_ROOT/db" \
    docker compose --project-directory "$ROVO_ROOT/deploy/compose" \
    -f "$ROVO_ROOT/deploy/compose/compose.prod.yaml" -f "$ROVO_ROOT/deploy/compose/compose.server.yaml" \
    --env-file "$SERVER_ENV" "$@"
}

container_of() { stack ps -q "$1" 2>/dev/null | head -n1; }

maintenance_on() { mkdir -p "$STATE_DIR" && date +%s >"$MAINTENANCE_FILE"; }
maintenance_off() { rm -f "$MAINTENANCE_FILE"; }

# _curl_config <curl args...>: runs curl with extra options from stdin (-K -), so that addresses and
# passwords do not show up in the process list.
_curl_config() { curl -sS -o /dev/null --fail --max-time 20 --retry 2 -K - "$@"; }

# Quotes a value for a curl config file.
_cq() {
  local v="${1//\\/\\\\}"
  printf '"%s"' "${v//\"/\\\"}"
}

# alert <text>: sends to every channel in the settings. Fails if none is set or none worked. Never
# put personal data (names, phones, addresses) in the text.
alert() {
  local text="[rovo ${ROVO_ALERT_NAME:-$(env_get ROVO_DOMAIN server)}] $1" sent=0 token chat url to from addr
  token="$(env_get ROVO_ALERT_TELEGRAM_BOT_TOKEN)"
  chat="$(env_get ROVO_ALERT_TELEGRAM_CHAT_ID)"
  if [[ -n "$token" && -n "$chat" ]]; then
    if printf 'url = %s\n' "$(_cq "https://api.telegram.org/bot$token/sendMessage")" |
      _curl_config --data-urlencode "chat_id=$chat" --data-urlencode "text=$text"; then
      sent=1
    else warn "the Telegram alert was not sent"; fi
  fi
  url="$(env_get ROVO_ALERT_WEBHOOK_URL)"
  if [[ -n "$url" ]]; then
    if printf 'url = %s\n' "$(_cq "$url")" | _curl_config -H "Content-Type: application/json" \
      --data "$(jq -cn --arg t "$text" '{text: $t, content: $t}')"; then
      sent=1
    else warn "the webhook alert was not sent"; fi
  fi
  to="$(env_get ROVO_ALERT_EMAIL)"
  addr="$(env_get ROVO_SMTP_ADDR)"
  if [[ -n "$to" && -n "$addr" ]]; then
    from="$(env_get ROVO_SMTP_FROM)"
    from="${from##*<}"
    from="${from%%>*}"
    # shellcheck disable=SC2094  # the config comes from fd 3, the message from the temporary file
    local msg
    msg="$(mktemp)"
    printf 'From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n%s\r\n' \
      "$from" "$to" "$(printf '%s' "$text" | head -n1 | cut -c1-120)" "$(date -R)" "$text" >"$msg"
    if {
      printf 'url = %s\n' "$(_cq "smtp://$addr")"
      if [[ -n "$(env_get ROVO_SMTP_USERNAME)" ]]; then
        printf 'ssl-reqd\nuser = %s\n' "$(_cq "$(env_get ROVO_SMTP_USERNAME):$(env_get ROVO_SMTP_PASSWORD)")"
      fi
    } | _curl_config --mail-from "$from" --mail-rcpt "$to" --upload-file "$msg"; then
      sent=1
    else warn "the email alert was not sent"; fi
    rm -f "$msg"
  fi
  [[ $sent -eq 1 ]]
}

# restic_run [--mount SRC:DST]... -- <restic args...>: restic in a container, set up from the settings.
restic_run() {
  local mounts=()
  while [[ "$1" != "--" ]]; do
    mounts+=(-v "$2")
    shift 2
  done
  shift
  mkdir -p /var/cache/rovo-restic
  RESTIC_REPOSITORY="$(env_get ROVO_BACKUP_REPOSITORY)" RESTIC_PASSWORD="$(env_get ROVO_BACKUP_PASSWORD)" \
    AWS_ACCESS_KEY_ID="$(env_get ROVO_BACKUP_S3_ACCESS_KEY)" \
    AWS_SECRET_ACCESS_KEY="$(env_get ROVO_BACKUP_S3_SECRET_KEY)" \
    AWS_DEFAULT_REGION="$(env_get ROVO_BACKUP_S3_REGION ap-south-1)" \
    docker run --rm --network host --memory 768m --security-opt no-new-privileges:true \
    -e RESTIC_REPOSITORY -e RESTIC_PASSWORD -e AWS_ACCESS_KEY_ID -e AWS_SECRET_ACCESS_KEY -e AWS_DEFAULT_REGION \
    -e GOGC=50 -e RESTIC_CACHE_DIR=/cache -v /var/cache/rovo-restic:/cache \
    ${mounts[@]+"${mounts[@]}"} "$RESTIC_IMAGE" "$@"
}

# mc_run <mc args...>: the MinIO client inside the stack; the store is `rovo`, and
# $OBJECTS_DIR (normally $BACKUP_ROOT/objects) is /objects.
mc_run() {
  local image network objects="${OBJECTS_DIR:-$BACKUP_ROOT/objects}"
  image="$(stack config --images minio-init | grep '/mc:' | head -n1)"
  network="$(docker inspect -f '{{range $k, $v := .NetworkSettings.Networks}}{{$k}}{{"\n"}}{{end}}' "$(container_of minio)" | head -n1)"
  mkdir -p "$objects"
  MC_HOST_rovo="http://$(env_get ROVO_MINIO_ROOT_USER):$(env_get ROVO_MINIO_ROOT_PASSWORD)@minio:9000" \
    docker run --rm --network "$network" --memory 384m --security-opt no-new-privileges:true \
    -e MC_HOST_rovo -v "$objects:/objects" --entrypoint mc "$image" --quiet "$@"
}
