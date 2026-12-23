#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
#
# Nightly backup of the real server (`rovo backup`, rovo-backup.timer):
#
#   1. dumps the database (scripts/backup.sh) to /var/backups/rovo/db, kept 3 days
#   2. copies the photos and KYC files from MinIO to /var/backups/rovo/objects
#   3. sends both and /etc/rovo/rovo.env, encrypted, to the off-site restic
#      repository; keeps 7 daily, 4 weekly and 6 monthly copies (doc 23 §3)
#
#   scripts/server-backup.sh [--local]     --local stops after step 1
#
# Sends an alert if anything fails. The monitor also alerts when the last good
# off-site backup is more than 26 hours old, so a run that never started is noticed.
set -euo pipefail
export SCRIPT_NAME=server-backup
# shellcheck source=scripts/server-lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/server-lib.sh"

local_only=0
[[ "${1:-}" == "--local" ]] && local_only=1

need_root
need docker flock
umask 077
mkdir -p "$BACKUP_ROOT/db" "$BACKUP_ROOT/objects" "$STATE_DIR"

exec 9>"$STATE_DIR/backup.lock"
flock -w 3600 9 || die "another backup or restore check has been running for an hour"

step="starting"
finish() {
  local code=$?
  [[ $code -eq 0 ]] && return
  fail "backup failed while $step"
  alert "BACKUP FAILED while $step. Look at: journalctl -u rovo-backup -n 50" || warn "and no alert could be sent"
}
trap finish EXIT

step="dumping the database"
pg="$(container_of postgis)"
[[ -n "$pg" ]] || die "the database is not running"
dump="$(BACKUP_RETENTION_DAYS=3 BACKUP_KEEP_MIN=3 "$ROVO_ROOT/scripts/backup.sh" --container "$pg" --dir "$BACKUP_ROOT/db")"
size="$(file_size "$dump")"

if [[ $local_only -eq 1 ]]; then
  ok "local backup: $dump"
  exit 0
fi

# The newest off-site backup must not be a half-restored database.
step="checking for an unfinished restore"
[[ ! -f "$STATE_DIR/restore-unfinished" ]] || die "a restore did not finish; run 'rovo restore' or 'rovo restore undo' first"

step="copying photos and KYC files"
for bucket in "$(env_get ROVO_S3_BUCKET_MEDIA media)" "$(env_get ROVO_S3_BUCKET_KYC kyc)"; do
  mc_run mirror --overwrite --remove --preserve "rovo/$bucket" "/objects/$bucket" >/dev/null
done

step="reaching the off-site backup"
[[ -n "$(env_get ROVO_BACKUP_REPOSITORY)" ]] || die "ROVO_BACKUP_REPOSITORY is not set, so there is no off-site backup"
code=0
answer="$(restic_run -- cat config 2>&1)" || code=$?
if [[ $code -eq 10 ]]; then # 10 = no repository there yet
  log "creating the off-site repository"
  restic_run -- init >/dev/null
elif [[ $code -ne 0 ]]; then
  die "restic says: $(tail -n 3 <<<"$answer")"
fi

step="sending the off-site backup"
restic_run --mount "$BACKUP_ROOT:/backup:ro" --mount "$(dirname "$SERVER_ENV"):/etc/rovo:ro" -- \
  backup --quiet --host rovo --tag nightly /backup/db /backup/objects /etc/rovo

step="removing old off-site copies"
restic_run -- unlock --quiet
restic_run -- forget --quiet --host rovo --tag nightly --group-by host,tags \
  --keep-daily 7 --keep-weekly 4 --keep-monthly 6 --prune

# A sudden drop in size usually means missing data (doc 23 §3.1).
previous="$(awk '{print $2}' "$STATE_DIR/backup.ok" 2>/dev/null || true)"
printf '%s %s %s\n' "$(date +%s)" "$size" "$(current_tag)" >"$STATE_DIR/backup.ok"
if [[ "$previous" =~ ^[0-9]+$ && $((size * 10)) -lt $((previous * 7)) ]]; then
  alert "The backup worked, but the database dump shrank from $previous to $size bytes. Check that no data is missing." || true
fi
ok "backup finished: $size bytes of database, off-site copy done"
