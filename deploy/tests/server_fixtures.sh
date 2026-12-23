#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# For .github/workflows/server-stack.yml only: local stand-ins for the services the real server uses.
set -euo pipefail

# GitHub: a repository whose main branch is this commit, and the server's clone of it.
git clone -q --bare . /tmp/origin.git
git -C /tmp/origin.git update-ref refs/heads/main "$(git rev-parse HEAD)"
git -C /tmp/origin.git symbolic-ref HEAD refs/heads/main
chmod -R a+rX /tmp/origin.git
sudo git config --global --add safe.directory '*'
sudo git clone -q /tmp/origin.git /opt/rovo

# ghcr.io, and the backup provider (an S3 store on another port).
docker run -d --restart unless-stopped --name fixture-registry -p 127.0.0.1:5000:5000 registry:3
docker run -d --restart unless-stopped --name fixture-offsite -p 127.0.0.1:9900:9000 \
  -e MINIO_ROOT_USER=offsite-user -e MINIO_ROOT_PASSWORD=offsite-secret \
  pgsty/minio:RELEASE.2026-08-04T00-00-00Z server /data

# publish <tag> [web image]: what images.yml does.
publish() {
  docker tag rovo-backend:check "$IMAGES/backend:$1"
  docker tag "${2:-rovo-web:check}" "$IMAGES/web:$1"
  docker push -q "$IMAGES/backend:$1"
  docker push -q "$IMAGES/web:$1"
}
for _ in $(seq 1 30); do
  curl -fsS -o /dev/null http://127.0.0.1:5000/v2/ 2>/dev/null && break
  sleep 1
done
publish "sha-$(git rev-parse HEAD)"

# The alert service: writes every message to /tmp/alerts.log.
: >/tmp/alerts.log
cat >/tmp/alerts.py <<'PY'
import http.server
import json


class Handler(http.server.BaseHTTPRequestHandler):
    def do_POST(self):
        body = self.rfile.read(int(self.headers["Content-Length"]))
        with open("/tmp/alerts.log", "a") as log:
            log.write(json.loads(body)["text"] + "\n")
        self.send_response(200)
        self.end_headers()

    def do_GET(self):
        with open("/tmp/heartbeat.log", "a") as log:
            log.write("beat\n")
        self.send_response(200)
        self.end_headers()


http.server.HTTPServer(("127.0.0.1", 9988), Handler).serve_forever()
PY
nohup python3 /tmp/alerts.py >/tmp/alerts.out 2>&1 &

# The bootstrap script only turns passwords off for someone who has a key.
ssh-keygen -q -t ed25519 -N '' -f /tmp/owner-key
sudo install -d -m 700 /root/.ssh
mkdir -p ~/.ssh
sudo sh -c "cat /tmp/owner-key.pub >>/root/.ssh/authorized_keys"
cat /tmp/owner-key.pub >>~/.ssh/authorized_keys
chmod 600 ~/.ssh/authorized_keys
