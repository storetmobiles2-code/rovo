#!/bin/sh
# SPDX-License-Identifier: Apache-2.0
# Creates the rovo buckets in the local S3-compatible store (idempotent).
#   media : public-read (anonymous GET of objects; served same-origin at /media/*)
#   kyc   : private (presigned URLs only), versioned like prod; replaced and deleted versions are
#           removed after 30 days (doc 23)
# When ROVO_S3_ACCESS_KEY is not the root user, it is created as a user that can only read, write
# and delete objects in these two buckets.
set -eu

endpoint="${MINIO_ENDPOINT:-http://minio:9000}"
media="${ROVO_S3_BUCKET_MEDIA:-media}"
kyc="${ROVO_S3_BUCKET_KYC:-kyc}"

i=0
until mc alias set rovo "$endpoint" "$MINIO_ROOT_USER" "$MINIO_ROOT_PASSWORD" >/dev/null 2>&1; do
  i=$((i + 1))
  if [ "$i" -ge 30 ]; then
    echo "minio-init: cannot reach $endpoint" >&2
    exit 1
  fi
  sleep 1
done

mc mb --ignore-existing --region ap-south-1 "rovo/$media"
mc mb --ignore-existing --region ap-south-1 "rovo/$kyc"

# Public read for media objects only (no anonymous write).
mc anonymous set download "rovo/$media"
# KYC stays private; make that explicit in case it was ever changed.
mc anonymous set none "rovo/$kyc"
mc version enable "rovo/$kyc" || true
if ! mc ilm rule ls "rovo/$kyc" >/dev/null 2>&1; then
  mc ilm rule add --noncurrent-expire-days 30 --expire-delete-marker "rovo/$kyc"
fi

app_key="${ROVO_S3_ACCESS_KEY:-$MINIO_ROOT_USER}"
if [ "$app_key" != "$MINIO_ROOT_USER" ]; then
  umask 077
  policy="$(mktemp)"
  cat >"$policy" <<EOF
{"Version": "2012-10-17", "Statement": [
  {"Effect": "Allow", "Action": ["s3:GetObject", "s3:PutObject", "s3:DeleteObject"],
   "Resource": ["arn:aws:s3:::$media/*", "arn:aws:s3:::$kyc/*"]},
  {"Effect": "Allow", "Action": ["s3:GetBucketLocation", "s3:ListBucket"],
   "Resource": ["arn:aws:s3:::$media", "arn:aws:s3:::$kyc"]}
]}
EOF
  mc admin policy create rovo rovo-app "$policy"
  rm -f "$policy"
  # `user add` also sets a new secret on an existing user.
  mc admin user add rovo "$app_key" "$ROVO_S3_SECRET_KEY" >/dev/null
  mc admin policy attach rovo rovo-app --user "$app_key" >/dev/null 2>&1 ||
    mc admin user info rovo "$app_key" | grep -q rovo-app
  echo "minio-init: app user ready"
fi

echo "minio-init: buckets ready: $media (public-read), $kyc (private)"
