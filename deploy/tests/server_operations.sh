#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# For .github/workflows/server-stack.yml only: a server's life in ten minutes, on throwaway data.
set -euo pipefail

step() { printf '\n=== %s\n' "$*"; }
bad() {
  echo "::error::$*"
  exit 1
}
sql() { docker exec -i rovo-postgis-1 psql -X -q -v ON_ERROR_STOP=1 -U rovo -d rovo -At -c "$1"; }
alerted() { grep -q "$1" /tmp/alerts.log || bad "no alert with: $1"; }
edge() { curl -sk -o /dev/null -w '%{http_code}' --resolve "app.rovo.test:443:127.0.0.1" "https://app.rovo.test$1"; }

# The timers would run the same checks at their own time; here the script decides when.
sudo systemctl stop rovo-monitor.timer rovo-backup.timer rovo-restore-check.timer
sudo systemctl stop rovo-monitor.service

step "everything is fine"
sudo rovo status
sudo rovo monitor
test -s /tmp/heartbeat.log || bad "no heartbeat"

step "backup and restore check"
sql "CREATE TABLE check_marker (note text); INSERT INTO check_marker VALUES ('before')"
sql "INSERT INTO file_objects (id, bucket, object_key, purpose, visibility, content_type, size_bytes, status)
     VALUES (gen_random_uuid(), 'media', 'check/photo.jpg', 'MENU_IMAGE', 'PUBLIC_CDN', 'image/jpeg', 10, 'READY')"
sudo rovo backup
sudo rovo restore-check
sudo rovo backup # a second one, on top of the existing repository
if docker exec fixture-offsite sh -c 'grep -rlE "check_marker|ROVO_FIELD_ENCRYPTION_KEY" /data' | grep -q .; then
  bad "the off-site backup is not encrypted"
fi

step "a file missing from the backup is noticed"
sql "INSERT INTO file_objects (id, bucket, object_key, purpose, visibility, content_type, size_bytes, status)
     VALUES (gen_random_uuid(), 'media', 'check/lost.jpg', 'MENU_IMAGE', 'PUBLIC_CDN', 'image/jpeg', 10, 'READY')"
sudo rovo backup
if sudo rovo restore-check; then bad "the restore check passed without the file"; fi
alerted "RESTORE CHECK FAILED while comparing the photos"
sql "DELETE FROM file_objects WHERE object_key = 'check/lost.jpg'"
sudo rovo backup

step "a failing backup is noticed"
sudo sed -i 's/^ROVO_BACKUP_S3_SECRET_KEY=.*/ROVO_BACKUP_S3_SECRET_KEY=wrong/' "$ENV_FILE"
if sudo rovo backup; then bad "the backup passed without its off-site store"; fi
alerted "BACKUP FAILED while reaching the off-site backup"
sudo sed -i 's/^ROVO_BACKUP_S3_SECRET_KEY=.*/ROVO_BACKUP_S3_SECRET_KEY=offsite-secret/' "$ENV_FILE"

step "monitor alerts, once, and says when it is over"
docker stop -t 60 rovo-worker-1 >/dev/null
sudo rovo monitor
sudo rovo monitor
sudo rovo monitor
alerted "PROBLEM: container-worker"
test "$(grep -c 'PROBLEM: container-worker' /tmp/alerts.log)" = 1 || bad "the alert was repeated"
docker start rovo-worker-1 >/dev/null
for _ in $(seq 1 30); do
  [[ "$(docker inspect -f '{{.State.Health.Status}}' rovo-worker-1)" == healthy ]] && break
  sleep 2
done
sudo rovo monitor
alerted "OK again: container-worker"
echo "$(($(date +%s) - 30 * 3600)) 1 x" | sudo tee /var/lib/rovo/backup.ok >/dev/null
sudo rovo monitor
alerted "PROBLEM: backup: the last good one was 30 hours ago"
if sudo rovo monitor --print; then bad "--print should fail while there is a problem"; fi
sudo rovo backup

step "upgrade, and rollback"
one="$(git rev-parse HEAD)"
next_commit() {
  git -C /tmp/origin.git -c user.name=ci -c user.email=ci@rovo.test commit-tree "main^{tree}" -p main -m "$1"
}
publish() {
  docker tag rovo-backend:check "$IMAGES/backend:sha-$1"
  docker tag "$2" "$IMAGES/web:sha-$1"
  docker push -q "$IMAGES/backend:sha-$1"
  docker push -q "$IMAGES/web:sha-$1"
  git -C /tmp/origin.git update-ref refs/heads/main "$1"
}
two="$(next_commit two)"
publish "$two" rovo-web:check
sudo rovo deploy latest
test "$(sudo cat /var/lib/rovo/release)" = "sha-$two" || bad "the upgrade did not take"
sudo rovo rollback
test "$(sudo cat /var/lib/rovo/release)" = "sha-$one" || bad "the rollback did not take"
test "$(sudo git -C /opt/rovo rev-parse HEAD)" = "$one" || bad "the files did not go back"

step "a release that does not work is taken back"
docker build -q -t rovo-web:broken - <<'DOCKERFILE'
FROM rovo-web:check
USER root
RUN rm -r /srv/customer
USER 65532:65532
DOCKERFILE
three="$(next_commit three)"
publish "$three" rovo-web:broken
if sudo rovo deploy "sha-$three"; then bad "a broken release was accepted"; fi
alerted "Deploy of sha-$three FAILED. The site is back on sha-$one"
test "$(edge /healthz)" = 200 || bad "the site is down after going back"
if sudo rovo deploy "sha-0000000000000000000000000000000000000000"; then bad "an unknown release was accepted"; fi

step "restore the backup into the running site"
sql "UPDATE check_marker SET note = 'after'"
mc() {
  docker run --rm -i --network rovo_edge -e "MC_HOST_rovo=http://$(setting ROVO_MINIO_ROOT_USER):$(setting ROVO_MINIO_ROOT_PASSWORD)@minio:9000" \
    --entrypoint mc pgsty/mc:RELEASE.2026-09-16T00-00-00Z --quiet "$@"
}
setting() { sudo sed -n "s/^$1=//p" "$ENV_FILE"; }
note() { sql 'SELECT note FROM check_marker'; }
running() { test "$(docker inspect -f '{{.State.Status}}' "rovo-$1-1")" = running; }
echo "newer than the backup" | mc pipe rovo/media/check/newer.jpg
if echo no | sudo rovo restore; then bad "restored without confirmation"; fi
echo rovo.test | sudo rovo restore latest
test "$(note)" = before || bad "the old data is not back"
test "$(edge /media/check/photo.jpg)" = 200 || bad "the photo is not back"
test "$(edge /media/check/newer.jpg)" = 404 || bad "a photo from after the backup is still there"

step "undo the restore"
echo rovo.test | sudo rovo restore undo
test "$(note)" = after || bad "the data from before the restore is not back"
test "$(edge /media/check/newer.jpg)" = 200 || bad "the photo from before the restore is not back"

step "a backup without the photo folder changes nothing"
# shellcheck disable=SC2016  # expands in the root shell
sudo bash -c 'source /opt/rovo/scripts/server-lib.sh
  restic_run --mount "$BACKUP_ROOT:/backup:ro" --mount /etc/rovo:/etc/rovo:ro -- backup --quiet --host rovo --tag nightly /backup/db /etc/rovo'
if echo rovo.test | sudo rovo restore latest 2>&1 | tee /tmp/restore.log; then bad "restored an incomplete backup"; fi
grep -q "no photo folder in it; nothing was changed" /tmp/restore.log || bad "the reason is not given"
running api || bad "the site was stopped"
running worker || bad "the worker was stopped"
sudo test -d /var/backups/rovo/objects || bad "the photo copy is gone"
sudo test -d /var/backups/rovo/before-restore/objects || bad "the copy from before the restore is gone"
test "$(note)" = after || bad "the database was changed"
sudo rovo backup # a complete one is the newest again

step "a restore that fails half-way says so, and can be undone"
sql "UPDATE check_marker SET note = 'latest'"
# The database is replaced first; without object storage the photos then fail.
sudo cp /opt/rovo/scripts/restore.sh /tmp/restore.sh.orig
sudo sed -i '$ a docker stop -t 5 rovo-minio-1 >/dev/null' /opt/rovo/scripts/restore.sh
if echo rovo.test | sudo rovo restore latest 2>&1 | tee /tmp/restore.log; then bad "a half restore was reported as done"; fi
sudo cp /tmp/restore.sh.orig /opt/rovo/scripts/restore.sh
grep -q "rovo restore undo" /tmp/restore.log || bad "it does not say how to go back"
alerted "RESTORE FAILED half-way"
if sudo rovo backup; then bad "a half-restored database was backed up"; fi
docker start rovo-minio-1 >/dev/null
sleep 10
echo rovo.test | sudo rovo restore undo
test "$(note)" = latest || bad "undo did not bring the data back"
sudo rovo backup

step "restart"
sudo rovo restart
test "$(docker inspect -f '{{.State.ExitCode}}' rovo-migrate-1)" = 0
sudo rovo monitor --print
