#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# For .github/workflows/server-stack.yml only: fills in what the owner would, with throwaway values.
set -euo pipefail
set_value() { sudo sed -i "s|^$1=.*|$1=$2|" "$ENV_FILE"; }
set_value ROVO_DOMAIN rovo.test
set_value ROVO_ACME_EMAIL ops@rovo.test
set_value ROVO_WHATSAPP_PHONE_NUMBER_ID 0
set_value ROVO_WHATSAPP_ACCESS_TOKEN not-a-token
set_value ROVO_TURNSTILE_SITE_KEY not-a-key
set_value ROVO_TURNSTILE_SECRET_KEY not-a-key
set_value ROVO_ALERT_WEBHOOK_URL http://127.0.0.1:9988/alert
set_value ROVO_ALERT_HEARTBEAT_URL http://127.0.0.1:9988/beat
set_value ROVO_BACKUP_REPOSITORY s3:http://127.0.0.1:9900/rovo-backups
set_value ROVO_BACKUP_S3_ACCESS_KEY offsite-user
set_value ROVO_BACKUP_S3_SECRET_KEY offsite-secret
printf '%s\n' "ROVO_CADDY_TLS=internal" "ROVO_IMAGE_REPO=$IMAGES" | sudo tee -a "$ENV_FILE" >/dev/null
sudo rovo alert-test
grep -q 'Test alert' /tmp/alerts.log
