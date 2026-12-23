#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
#
# Checks the real server once (`rovo monitor`, every minute from rovo-monitor.timer) and sends an
# alert when something starts to fail, a reminder every 6 hours while it lasts, and a message when it
# is over. Channels: the ROVO_ALERT_* settings. Alerts hold counts only, never personal data.
#
#   scripts/server-monitor.sh [--print]    --print shows the results and sends nothing
#
# A server that is down cannot report itself. For that, set ROVO_ALERT_HEARTBEAT_URL and an outside
# uptime check (docs/runbooks/server-operations.md).
set -euo pipefail
export SCRIPT_NAME=monitor
# shellcheck source=scripts/server-lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/server-lib.sh"

print_only=0
[[ "${1:-}" == "--print" ]] && print_only=1
need_root
need docker curl jq flock

ALERTS="$STATE_DIR/alerts"
mkdir -p "$ALERTS"
exec 8>"$STATE_DIR/monitor.lock"
flock -n 8 || exit 0 # the previous run is still busy

now="$(date +%s)"
REMIND_AFTER=$((6 * 3600))

if [[ $print_only -eq 0 && -f "$MAINTENANCE_FILE" ]]; then
  since="$(cat "$MAINTENANCE_FILE" 2>/dev/null || echo 0)"
  # Give up waiting after 30 minutes: a deploy that hangs must not silence the alerts for good.
  if [[ "$since" =~ ^[0-9]+$ && $((now - since)) -lt 1800 ]]; then exit 0; fi
fi

problems=0

# state <key> <runs needed> <"" when fine, else what is wrong>
# $ALERTS/<key> holds: first failure, failed runs, time of the last message (0 = none sent).
state() {
  local key="$1" needed="$2" problem="$3" file="$ALERTS/$1" first runs told
  if [[ $print_only -eq 1 ]]; then
    if [[ -n "$problem" ]]; then fail "$key: $problem"; else ok "$key"; fi
    [[ -z "$problem" ]] || problems=$((problems + 1))
    return
  fi
  if [[ -z "$problem" ]]; then
    [[ -f "$file" ]] || return 0
    read -r first runs told <"$file" || true
    if [[ "${told:-0}" -gt 0 ]]; then
      alert "OK again: $key (after $(((now - first) / 60)) minutes)" || return 0 # keep the file, try again next run
    fi
    rm -f "$file"
    return
  fi
  problems=$((problems + 1))
  first=$now runs=0 told=0
  [[ -f "$file" ]] && read -r first runs told <"$file"
  runs=$((runs + 1))
  if [[ $runs -ge $needed && $((now - told)) -ge $REMIND_AFTER ]]; then
    warn "$key: $problem"
    if alert "PROBLEM: $key: $problem"; then told=$now; fi
  fi
  printf '%s %s %s\n' "$first" "$runs" "$told" >"$file"
}

# --- containers ----------------------------------------------------------------
for service in postgis api worker minio caddy; do
  id="$(container_of "$service" || true)"
  problem=""
  if [[ -z "$id" ]]; then
    problem="not running"
  else
    status="$(docker inspect -f '{{.State.Status}} {{if .State.Health}}{{.State.Health.Status}}{{end}}' "$id" 2>/dev/null || true)"
    [[ "$status" == "running healthy" ]] || problem="${status:-gone}"
  fi
  state "container-$service" 2 "$problem"
done

# --- the site, through Caddy, with its certificate --------------------------------
domain="$(env_get ROVO_DOMAIN)"
curl_tls=()
[[ "$(env_get ROVO_CADDY_TLS acme)" == "internal" ]] && curl_tls=(-k)
problem=""
if ! error="$(curl -sS --fail -o /dev/null --max-time 10 ${curl_tls[@]+"${curl_tls[@]}"} \
  --resolve "app.$domain:443:127.0.0.1" "https://app.$domain/healthz" 2>&1)"; then
  problem="https://app.$domain does not answer ($(head -n1 <<<"$error" | cut -c1-120))"
fi
state website 2 "$problem"

problem=""
expiry="$(timeout 10 openssl s_client -connect 127.0.0.1:443 -servername "app.$domain" </dev/null 2>/dev/null |
  openssl x509 -noout -enddate 2>/dev/null | cut -d= -f2 || true)"
if [[ -n "$expiry" && "$(env_get ROVO_CADDY_TLS acme)" == "acme" ]]; then
  days=$((($(date -d "$expiry" +%s) - now) / 86400))
  # Caddy renews 30 days before the end.
  [[ $days -ge 14 ]] || problem="the certificate ends in $days days and was not renewed"
fi
state certificate 5 "$problem"

# --- disk and memory ----------------------------------------------------------------
used="$(df --output=pcent / | tail -n1 | tr -dc '0-9')"
problem=""
[[ "$used" -lt 80 ]] || problem="$used% full"
state disk 5 "$problem"

available="$(awk '/^MemTotal/{t=$2} /^MemAvailable/{a=$2} END{print int(a * 100 / t)}' /proc/meminfo)"
problem=""
[[ "$available" -ge 8 ]] || problem="only $available% free"
state memory 5 "$problem"

# --- backups --------------------------------------------------------------------------
# age_of <file> <max hours>: empty when the time in the file is recent enough. A file that is not
# there yet counts from the first deploy, so a new server has one day to make its first backup.
age_of() {
  local at
  at="$(awk '{print $1; exit}' "$1" 2>/dev/null || true)"
  [[ "$at" =~ ^[0-9]+$ ]] || at="$(cat "$STATE_DIR/first-deploy" 2>/dev/null || echo "$now")"
  [[ $((now - at)) -le $(($2 * 3600)) ]] || printf 'the last good one was %s hours ago' $(((now - at) / 3600))
}
state backup 1 "$(age_of "$STATE_DIR/backup.ok" 26)"
state restore-check 1 "$(age_of "$STATE_DIR/restore-check.ok" 216)"

# --- orders and background jobs --------------------------------------------------------
pg="$(container_of postgis || true)"
if [[ -n "$pg" ]]; then
  # One row: orders not accepted in time, deliveries without a rider, orders open too long, late
  # jobs, failed jobs. A restaurant has 180 s to accept (then the order is cancelled for it).
  sql="SET statement_timeout = '10s';
    SELECT
     (SELECT count(*) FROM orders WHERE status = 'PLACED' AND placed_at < now() - interval '210 seconds'),
     (SELECT count(*) FROM deliveries WHERE status IN ('UNASSIGNED', 'OFFERED') AND dispatch_after < now() - interval '10 minutes'),
     (SELECT count(*) FROM orders WHERE status IN ('ACCEPTED', 'PREPARING', 'READY_FOR_PICKUP', 'PICKED_UP')
        AND placed_at < now() - interval '2 hours'),
     (SELECT count(*) FROM river_job WHERE state IN ('available', 'scheduled', 'retryable') AND scheduled_at < now() - interval '5 minutes'),
     (SELECT count(*) FROM river_job WHERE state = 'discarded' AND finalized_at > now() - interval '1 hour')"
  if row="$(docker exec "$pg" psql -X -q -U rovo -d rovo -At -F ' ' -v ON_ERROR_STOP=1 -c "$sql" 2>&1)"; then
    read -r waiting unassigned long late failed <<<"$row"
    say() { [[ "$1" -eq 0 ]] || printf '%s %s' "$1" "$2"; }
    state database 2 ""
    state orders-not-accepted 1 "$(say "$waiting" "order(s) still waiting for the restaurant after 3.5 minutes. Call the restaurant.")"
    state orders-without-rider 1 "$(say "$unassigned" "order(s) without a rider for 10 minutes. Assign one in the admin app.")"
    state orders-open-too-long 1 "$(say "$long" "order(s) open for more than 2 hours. Check them in the admin app.")"
    state jobs-late 2 "$(say "$late" "background job(s) are more than 5 minutes late (messages and timeouts may be late).")"
    state jobs-failed 1 "$(say "$failed" "background job(s) gave up in the last hour. Look at: rovo logs worker")"
  else
    state database 2 "a query failed"
  fi
fi

if [[ $print_only -eq 1 ]]; then
  [[ $problems -eq 0 ]] || exit 1
  exit 0
fi

# Tell the outside service that this server is alive and checking, whatever the results.
heartbeat="$(env_get ROVO_ALERT_HEARTBEAT_URL)"
if [[ -n "$heartbeat" ]]; then
  printf 'url = %s\n' "$(_cq "$heartbeat")" | _curl_config || warn "the heartbeat was not sent"
fi
