#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
#
# Weekly proof that the off-site backup is usable (`rovo restore-check`,
# rovo-restore-check.timer). Nothing on the running site is touched:
#
#   1. checks the repository and reads back 5% of its data
#   2. downloads the newest backup to a temporary folder
#   3. restores the database into a throwaway container and runs the checks of
#      scripts/verify-restore.sh
#   4. checks that every photo the database expects is in the backup
#
# Sends an alert if anything fails.
set -euo pipefail
export SCRIPT_NAME=restore-check
# shellcheck source=scripts/server-lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/server-lib.sh"

need_root
need docker flock
umask 077
mkdir -p "$STATE_DIR" "$BACKUP_ROOT"
exec 9>"$STATE_DIR/backup.lock"
flock -w 3600 9 || die "another backup or restore check has been running for an hour"

work="$(mktemp -d "$BACKUP_ROOT/check.XXXXXX")"
step="starting"
finish() {
  local code=$?
  rm -rf "$work"
  [[ $code -eq 0 ]] && return
  fail "restore check failed while $step"
  alert "RESTORE CHECK FAILED while $step: the off-site backup may not be usable. Look at: journalctl -u rovo-restore-check -n 80" ||
    warn "and no alert could be sent"
}
trap finish EXIT

step="checking the off-site repository"
[[ -n "$(env_get ROVO_BACKUP_REPOSITORY)" ]] || die "ROVO_BACKUP_REPOSITORY is not set"
restic_run -- check --quiet --read-data-subset=5%

step="downloading the newest backup"
restic_run --mount "$work:/restore" -- restore latest --quiet --host rovo --tag nightly --target /restore

step="restoring the database"
dump="$(find "$work/backup/db" -maxdepth 1 -name 'rovo-*.dump.gz' | sort | tail -n1)"
[[ -n "$dump" ]] || die "there is no database dump in the backup"
pg_image="$(stack config --images postgis | grep postgis | head -n1)"
VERIFY_ON_DISK=1 ROVO_POSTGRES_IMAGE="$pg_image" "$ROVO_ROOT/scripts/verify-restore.sh" "$dump"

step="comparing the photos"
[[ -s "$work/etc/rovo/$(basename "$SERVER_ENV")" ]] || die "the settings file is not in the backup"
# Every file the database had as ready when it was dumped. The files are copied after the dump, so
# all of them must be there.
missing=0
total=0
while IFS='|' read -r bucket key; do
  [[ -n "$key" ]] || continue
  total=$((total + 1))
  [[ -f "$work/backup/objects/$bucket/$key" ]] || missing=$((missing + 1))
done < <(gzip -dc "$dump" | docker run --rm -i --entrypoint pg_restore "$pg_image" --data-only --table=file_objects --file=- |
  awk -F'\t' '/^COPY /{gsub(/[(),]/, " "); n = split($0, w, " "); for (i = 3; i <= n; i++) col[w[i]] = i - 2; on = 1; next}
    /^\\\.$/{on = 0} on && $col["status"] == "READY" {print $col["bucket"] "|" $col["object_key"]}')
[[ $missing -eq 0 ]] || die "$missing of $total files are missing from the backup"

date +%s >"$STATE_DIR/restore-check.ok"
ok "restore check passed: database restored, $total files present"
