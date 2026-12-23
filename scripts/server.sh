#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
#
# Runs the real server. scripts/server-bootstrap.sh installs it as `rovo`.
#
#   rovo init                  create /etc/rovo/rovo.env with fresh keys (keeps what is there)
#   rovo check                 check the settings, DNS and disk before a deploy
#   rovo deploy [latest|TAG]   back up, start a release, test it; go back if the test fails
#   rovo rollback              go back to the release before this one
#   rovo status                what is running, and the result of every monitor check
#   rovo logs [SERVICE]        last log lines, then follow (api, worker, caddy, postgis, minio)
#   rovo restart               stop and start everything (about a minute offline)
#   rovo admin EMAIL NAME      create the first super admin; the set-up link goes to EMAIL
#   rovo backup [--local]      back up now
#   rovo restore-check         prove that the off-site backup can be restored
#   rovo restore [SNAPSHOT]    REPLACE the data on this server with an off-site backup
#   rovo alert-test            send a test alert to every channel
#   rovo monitor [--print]     run the checks once
#   rovo confirm-ssh           keep the new SSH settings (see the set-up guide)
#
# TAG is sha-<commit>, as published by .github/workflows/images.yml. Guides:
# docs/runbooks/server-setup.md and docs/runbooks/server-operations.md.
set -euo pipefail
export SCRIPT_NAME=rovo
# shellcheck source=scripts/server-lib.sh
source "$(dirname "$(readlink -f "${BASH_SOURCE[0]}")")/server-lib.sh"

GENERATED="ROVO_PROD_DB_PASSWORD ROVO_JWT_SIGNING_KEY ROVO_QUOTE_SIGNING_KEY ROVO_FIELD_ENCRYPTION_KEY
  ROVO_TRUSTED_ORIGIN_SECRET ROVO_MINIO_ROOT_USER ROVO_MINIO_ROOT_PASSWORD ROVO_S3_ACCESS_KEY ROVO_S3_SECRET_KEY
  ROVO_BACKUP_PASSWORD"
REQUIRED="ROVO_DOMAIN ROVO_ACME_EMAIL ROVO_WHATSAPP_PHONE_NUMBER_ID ROVO_WHATSAPP_ACCESS_TOKEN
  ROVO_TURNSTILE_SITE_KEY ROVO_TURNSTILE_SECRET_KEY $GENERATED"
HOSTS="app restaurant rider admin api uploads www"

cmd_init() {
  local dir example line key value tmp made=""
  dir="$(dirname "$SERVER_ENV")"
  example="$ROVO_ROOT/deploy/server/rovo.env.example"
  need openssl
  umask 077
  mkdir -p "$dir" "$STATE_DIR"
  chmod 700 "$dir"
  [[ -f "$SERVER_ENV" ]] || cp "$example" "$SERVER_ENV"
  tmp="$(mktemp "$SERVER_ENV.XXXXXX")"
  while IFS= read -r line || [[ -n "$line" ]]; do
    key="${line%%=*}"
    if [[ "$line" == "$key=" && " ${GENERATED//$'\n'/ } " == *" $key "* ]]; then
      case "$key" in
        ROVO_JWT_SIGNING_KEY | ROVO_QUOTE_SIGNING_KEY | ROVO_FIELD_ENCRYPTION_KEY) value="$(openssl rand -base64 32)" ;;
        ROVO_MINIO_ROOT_USER) value="root-$(openssl rand -hex 6)" ;;
        ROVO_S3_ACCESS_KEY) value="app-$(openssl rand -hex 6)" ;;
        *) value="$(openssl rand -hex 24)" ;;
      esac
      line="$key=$value"
      made+=" $key"
    fi
    printf '%s\n' "$line"
  done <"$SERVER_ENV" >"$tmp"
  mv "$tmp" "$SERVER_ENV"
  chmod 600 "$SERVER_ENV"
  if [[ -n "$made" ]]; then ok "new keys written:$made"; else ok "all keys were already there"; fi
  log "now fill in the rest: nano $SERVER_ENV"
  log "then copy the ROVO_BACKUP_PASSWORD line into your password manager and run: rovo check"
}

# Problems that make a deploy pointless. Prints them all.
check_settings() {
  local bad=0 name value line
  [[ -f "$SERVER_ENV" ]] || die "$SERVER_ENV does not exist (rovo init)"
  if [[ "$(stat -c '%u %a' "$SERVER_ENV")" != "0 600" ]]; then
    chown root:root "$SERVER_ENV" && chmod 600 "$SERVER_ENV"
    warn "$SERVER_ENV could be read by others; fixed (owner root, mode 600)"
  fi
  for name in $REQUIRED; do
    if [[ -z "$(env_get "$name")" ]]; then
      fail "$name is empty"
      bad=1
    fi
  done
  while IFS= read -r line; do
    name="${line%%=*}" value="${line#*=}"
    if [[ ! "$name" =~ ^[A-Z][A-Z0-9_]*$ || "$line" != *=* ]]; then
      fail "this line is not NAME=value: $(cut -c1-20 <<<"$name")..."
      bad=1
    elif [[ "$value" != \'*\' && "$value" == *[\$\#\"\'\\]* ]]; then
      fail "$name has a special character; put the value between single quotes"
      bad=1
    elif [[ "$value" == " "* || "$value" == *" " ]]; then
      fail "$name starts or ends with a space"
      bad=1
    fi
  done < <(grep -Ev '^[[:space:]]*(#|$)' "$SERVER_ENV")
  value="$(env_get ROVO_DOMAIN)"
  if [[ -n "$value" && ! "$value" =~ ^([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+[a-z]{2,}$ ]]; then
    fail "ROVO_DOMAIN must be like example.in (small letters, no https://, no www)"
    bad=1
  fi
  [[ $bad -eq 0 ]]
}

cmd_check() {
  local bad=0 domain ip host got free
  check_settings || bad=1
  domain="$(env_get ROVO_DOMAIN)"
  ip="$(curl -4 -sS --max-time 10 https://checkip.amazonaws.com 2>/dev/null | tr -d '[:space:]' || true)"
  if [[ "$domain" == *.* && "$domain" != *[/:\ ]* ]]; then
    for host in "$domain" $(for h in $HOSTS; do echo "$h.$domain"; done); do
      got="$(getent ahostsv4 "$host" | awk '{print $1; exit}' || true)"
      if [[ -z "$got" ]]; then
        fail "$host has no DNS A record (point it to ${ip:-this server})"
        bad=1
      elif [[ -n "$ip" && "$got" != "$ip" ]]; then
        fail "$host points to $got, but this server is $ip"
        bad=1
      fi
      if getent ahostsv6 "$host" | awk '$1 !~ /^::ffff:/' | grep -q .; then
        fail "$host has an AAAA record; delete it (the site is IPv4 only, see the set-up guide)"
        bad=1
      fi
    done
    [[ $bad -ne 0 ]] || ok "settings and DNS"
  fi
  [[ -n "$(env_get ROVO_SMTP_ADDR)" ]] || warn "ROVO_SMTP_ADDR is empty: the admin set-up link cannot be sent"
  [[ -n "$(env_get ROVO_BACKUP_REPOSITORY)" ]] || warn "ROVO_BACKUP_REPOSITORY is empty: there are NO off-site backups"
  if [[ -z "$(env_get ROVO_ALERT_TELEGRAM_BOT_TOKEN)$(env_get ROVO_ALERT_WEBHOOK_URL)$(env_get ROVO_ALERT_EMAIL)" ]]; then
    warn "no alert channel is set: nobody will be told about problems"
  fi
  [[ -n "$(env_get ROVO_ALERT_HEARTBEAT_URL)" ]] || warn "ROVO_ALERT_HEARTBEAT_URL is empty: nobody is told when the whole server is down"
  free="$(df --output=avail -BG / | tail -n1 | tr -dc '0-9')"
  [[ "$free" -ge 10 ]] || warn "only $free GB of disk is free"
  [[ "$(awk '/^MemTotal/{print int($2 / 1024)}' /proc/meminfo)" -ge 3500 ]] || warn "less than 4 GB of memory; rovo may be slow or stop"
  [[ $bad -eq 0 ]] || die "fix the lines marked FAIL, then run rovo check again"
  ok "ready to deploy"
}

# images_exist <tag>
images_exist() {
  docker buildx imagetools inspect "$(image_repo)/backend:$1" >/dev/null 2>&1 &&
    docker buildx imagetools inspect "$(image_repo)/web:$1" >/dev/null 2>&1
}

# resolve_tag <latest|tag>: prints the tag. `latest` is the newest commit on main with both images.
resolve_tag() {
  local want="$1" sha
  if [[ "$want" == "latest" ]]; then
    for sha in $(git -C "$ROVO_ROOT" rev-list --max-count=20 origin/main); do
      if images_exist "sha-$sha"; then
        echo "sha-$sha"
        return
      fi
    done
    die "none of the last 20 versions has images. Did the 'images' workflow run on GitHub, and are the packages public?"
  fi
  valid_tag "$want" || die "a release looks like sha- and 40 letters and digits (or: latest)"
  git -C "$ROVO_ROOT" merge-base --is-ancestor "${want#sha-}" origin/main 2>/dev/null ||
    die "$want is not a version on the main branch"
  images_exist "$want" || die "there are no images for $want"
  echo "$want"
}

cmd_deploy() {
  local tag old
  check_settings || die "fix the settings first (rovo check)"
  exec 7>"$STATE_DIR/deploy.lock"
  flock -n 7 || die "another deploy is running"
  if ! git -C "$ROVO_ROOT" diff --quiet HEAD --; then
    die "files in $ROVO_ROOT were changed by hand; undo that first (git -C $ROVO_ROOT status)"
  fi
  git -C "$ROVO_ROOT" fetch --quiet origin main
  tag="$(resolve_tag "${1:-latest}")"
  old="$(current_tag)"
  [[ "$tag" != "$old" ]] || log "$tag is already the current release; starting it again"
  log "deploying $tag"
  maintenance_on
  trap maintenance_off EXIT
  if [[ -n "$old" && -n "$(container_of postgis)" ]]; then
    "$ROVO_ROOT/scripts/server-backup.sh" --local
  fi
  docker pull -q "$(image_repo)/backend:$tag" >/dev/null
  docker pull -q "$(image_repo)/web:$tag" >/dev/null
  if start_release "$tag"; then
    if [[ -n "$old" && "$old" != "$tag" ]]; then echo "$old" >"$STATE_DIR/previous"; fi
    [[ -f "$STATE_DIR/first-deploy" ]] || date +%s >"$STATE_DIR/first-deploy"
    keep_images "$tag" "$(cat "$STATE_DIR/previous" 2>/dev/null || true)"
    ok "$tag is live at https://app.$(env_get ROVO_DOMAIN)"
    return
  fi
  if [[ -z "$old" || "$old" == "$tag" ]]; then
    die "$tag did not start correctly (see above). Nothing to go back to; look at: rovo logs"
  fi
  warn "$tag failed; going back to $old"
  if start_release "$old"; then
    alert "Deploy of $tag FAILED. The site is back on $old." || true
    die "$tag failed its test; the site is back on $old"
  fi
  alert "Deploy of $tag FAILED, and going back to $old failed too. THE SITE MAY BE DOWN." || true
  die "going back failed too; look at: rovo logs"
}

# start_release <tag>: files of that commit, its images, then the smoke test. The database only ever
# moves forward; each release works with the database of the next one (docs/runbooks/rollback.md).
start_release() {
  local tag="$1"
  # Everything from here on is a function already in memory, so replacing the files is safe.
  git -C "$ROVO_ROOT" -c advice.detachedHead=false checkout --quiet --detach "${tag#sha-}" || return 1
  echo "$tag" >"$STATE_DIR/release"
  if ! TAG="$tag" stack up -d --no-build --remove-orphans --wait --wait-timeout 300; then
    TAG="$tag" stack ps -a >&2 || true
    TAG="$tag" stack logs --no-color --tail=30 migrate api worker caddy minio-init >&2 || true
    return 1
  fi
  smoke_with_patience
}

# The first certificate can take a minute or two.
smoke_with_patience() {
  local domain opts="" try
  domain="$(env_get ROVO_DOMAIN)"
  [[ "$(env_get ROVO_CADDY_TLS acme)" == "internal" ]] && opts="-k"
  for try in $(seq 1 30); do
    # shellcheck disable=SC2086  # $opts is empty or one option
    if curl -sS $opts --fail -o /dev/null --max-time 10 --resolve "app.$domain:443:127.0.0.1" "https://app.$domain/healthz" 2>/dev/null; then
      break
    fi
    [[ $try -gt 1 ]] || log "waiting for the site and its certificate"
    sleep 6
  done
  ROVO_SITE_SCHEME=https SMOKE_PORT=443 SMOKE_RESOLVE_IP=127.0.0.1 SMOKE_CURL_OPTS="$opts" \
    "$ROVO_ROOT/scripts/smoke.sh" "$domain"
}

# keep_images <tag>...: removes rovo images of other releases.
keep_images() {
  local ref
  while IFS= read -r ref; do
    [[ -n "$ref" && " $* " != *" ${ref##*:} "* ]] || continue
    docker rmi "$ref" >/dev/null 2>&1 || true
  done < <(docker images --format '{{.Repository}}:{{.Tag}}' | grep -E "^$(image_repo)/(backend|web):sha-" || true)
}

cmd_rollback() {
  local old current
  old="$(cat "$STATE_DIR/previous" 2>/dev/null || true)"
  current="$(current_tag)"
  [[ -n "$old" ]] || die "there is no earlier release on this server"
  exec 7>"$STATE_DIR/deploy.lock"
  flock -n 7 || die "a deploy is running"
  log "going back from $current to $old"
  maintenance_on
  trap maintenance_off EXIT
  docker pull -q "$(image_repo)/backend:$old" >/dev/null || log "using the image already on this server"
  docker pull -q "$(image_repo)/web:$old" >/dev/null || log "using the image already on this server"
  start_release "$old" || die "$old did not start correctly; look at: rovo logs"
  echo "$current" >"$STATE_DIR/previous"
  ok "$old is live again (rovo rollback once more returns to $current)"
}

cmd_status() {
  log "release $(current_tag); before it: $(cat "$STATE_DIR/previous" 2>/dev/null || echo none)"
  stack ps --format 'table {{.Service}}\t{{.Status}}'
  "$ROVO_ROOT/scripts/server-monitor.sh" --print
}

cmd_logs() {
  local service="${1:-}"
  [[ -z "$service" || "$service" =~ ^[a-z][a-z-]*$ ]] || die "no such service"
  # shellcheck disable=SC2086  # empty means all services
  stack logs --tail=100 --follow $service
}

cmd_admin() {
  [[ $# -eq 2 ]] || die "usage: rovo admin EMAIL \"FULL NAME\""
  stack run --rm --no-deps -T api admin bootstrap --email "$1" --name "$2"
}

cmd_restart() {
  maintenance_on
  trap maintenance_off EXIT
  stack down
  stack up -d --no-build --wait --wait-timeout 300
  smoke_with_patience
}

cmd_restore() {
  local snapshot="${1:-latest}" work dump pg answer bucket
  [[ "$snapshot" =~ ^(latest|[0-9a-f]{8,64})$ ]] || die "a snapshot is 'latest' or the id from the list"
  [[ -n "$(env_get ROVO_BACKUP_REPOSITORY)" ]] || die "ROVO_BACKUP_REPOSITORY is not set"
  restic_run -- snapshots --host rovo --tag nightly --compact
  pg="$(container_of postgis)"
  [[ -n "$pg" ]] || die "start rovo first (rovo deploy), then restore into it"
  echo "This REPLACES all orders, accounts, menus and photos on this server with backup '$snapshot'." >&2
  echo "Everything since that backup is lost. The current database is dumped to $BACKUP_ROOT/db first." >&2
  read -r -p "Type the domain name to go on: " answer
  [[ "$answer" == "$(env_get ROVO_DOMAIN)" ]] || die "stopped; nothing was changed"

  exec 9>"$STATE_DIR/backup.lock"
  flock -n 9 || die "a backup is running; try again later"
  work="$(mktemp -d "$BACKUP_ROOT/restore.XXXXXX")"
  maintenance_on
  # shellcheck disable=SC2064  # $work is fixed now on purpose
  trap "rm -rf '$work'; maintenance_off" EXIT
  restic_run --mount "$work:/restore" -- restore "$snapshot" --quiet --host rovo --tag nightly --target /restore
  dump="$(find "$work/backup/db" -maxdepth 1 -name 'rovo-*.dump.gz' | sort | tail -n1)"
  [[ -n "$dump" ]] || die "that backup has no database in it"
  if ! cmp -s <(grep '^ROVO_FIELD_ENCRYPTION_KEY=' "$work/etc/rovo/$(basename "$SERVER_ENV")") <(grep '^ROVO_FIELD_ENCRYPTION_KEY=' "$SERVER_ENV"); then
    die "the backup was made with another ROVO_FIELD_ENCRYPTION_KEY. Copy the keys from the backup's settings first (server-operations.md, 'A new server')"
  fi

  stack stop api worker
  BACKUP_RETENTION_DAYS=30 BACKUP_KEEP_MIN=5 "$ROVO_ROOT/scripts/backup.sh" --container "$pg" --dir "$BACKUP_ROOT/db" >/dev/null
  "$ROVO_ROOT/scripts/restore.sh" "$dump" --container "$pg" --clean --yes
  rm -rf "$BACKUP_ROOT/objects"
  mv "$work/backup/objects" "$BACKUP_ROOT/objects"
  for bucket in "$(env_get ROVO_S3_BUCKET_MEDIA media)" "$(env_get ROVO_S3_BUCKET_KYC kyc)"; do
    [[ ! -d "$BACKUP_ROOT/objects/$bucket" ]] || mc_run mirror --overwrite --remove "/objects/$bucket" "rovo/$bucket" >/dev/null
  done
  # Brings an older database up to this release, then starts everything.
  stack up -d --no-build --wait --wait-timeout 300
  smoke_with_patience
  ok "restored '$snapshot'"
}

cmd_confirm_ssh() {
  systemctl stop rovo-ssh-revert.timer 2>/dev/null || true
  systemctl reset-failed rovo-ssh-revert.service 2>/dev/null || true
  mkdir -p "$STATE_DIR"
  touch "$STATE_DIR/ssh-confirmed"
  ok "the SSH settings stay"
}

main() {
  local command="${1:-help}"
  [[ $# -eq 0 ]] || shift
  case "$command" in
    help | -h | --help)
      sed -n '4,25p' "$(readlink -f "${BASH_SOURCE[0]}")" | sed 's/^# \{0,1\}//'
      return
      ;;
  esac
  need_root
  need docker git curl jq flock
  mkdir -p "$STATE_DIR"
  case "$command" in
    init) cmd_init ;;
    check) cmd_check ;;
    deploy) cmd_deploy "$@" ;;
    rollback) cmd_rollback ;;
    status) cmd_status ;;
    logs) cmd_logs "$@" ;;
    restart) cmd_restart ;;
    admin) cmd_admin "$@" ;;
    backup) "$ROVO_ROOT/scripts/server-backup.sh" "$@" ;;
    restore-check) "$ROVO_ROOT/scripts/server-restore-check.sh" ;;
    restore) cmd_restore "$@" ;;
    monitor) "$ROVO_ROOT/scripts/server-monitor.sh" "$@" ;;
    alert-test) 
      alert "Test alert: this channel works." || die "no alert channel is set, or none of them worked"
      ok "sent; check that it arrived on every channel"
      ;;
    confirm-ssh) cmd_confirm_ssh ;;
    *) die "unknown command: $command (rovo help)" ;;
  esac
}

# bash reads a script as it runs, and a deploy replaces this file: keep the exit on the same line.
main "$@"; exit $?
