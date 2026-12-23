#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
#
# Prepares a new Ubuntu LTS server for rovo. Run it as root; running it again is safe and only
# changes what differs. Guide: docs/runbooks/server-setup.md.
#
#   git clone https://github.com/storetmobiles2-code/rovo.git /opt/rovo
#   /opt/rovo/scripts/server-bootstrap.sh
#
# It does, in this order:
#   1. checks: Ubuntu 22.04/24.04/26.04, x86-64, root, this copy is in /opt/rovo
#   2. time zone Asia/Kolkata, base packages, 2 GB of swap if there is none
#   3. Docker from Docker's own package source (its key is checked)
#   4. logs kept on disk for 190 days, at most 8 GB
#   5. firewall: only SSH (the port in use now is always kept), 80 and 443
#   6. automatic security updates, with a restart at 04:30 when one is needed
#   7. the user `rovo`, who may only run the `rovo` command as root
#   8. SSH: keys only, no passwords. Skipped if you have no working key. The
#      old settings come back by themselves after 15 minutes unless you log in
#      again and run `rovo confirm-ssh`, so you cannot lock yourself out.
#   9. the `rovo` command and the timers for backups, restore checks and alerts
#
# It does not start rovo; that is `rovo init`, `rovo check` and `rovo deploy`.
set -euo pipefail
export SCRIPT_NAME=bootstrap
# shellcheck source=scripts/server-lib.sh
source "$(dirname "$(readlink -f "${BASH_SOURCE[0]}")")/server-lib.sh"

SSH_DROPIN=/etc/ssh/sshd_config.d/00-rovo.conf
DOCKER_KEY_FINGERPRINT=9DC858229FC7DD38854AE2D88D81803C0EBFCD88
OPERATOR=rovo

# put <file> [mode]: writes stdin to the file if it differs. Returns 1 when nothing changed.
put() {
  local tmp
  tmp="$(mktemp)"
  cat >"$tmp"
  if cmp -s "$tmp" "$1"; then
    rm -f "$tmp"
    return 1
  fi
  install -D -m "${2:-644}" -o root -g root "$tmp" "$1"
  rm -f "$tmp"
  log "wrote $1"
}

check_host() {
  need_root
  # shellcheck source=/dev/null
  source /etc/os-release
  [[ "${ID:-}" == ubuntu && "${VERSION_ID:-}" =~ ^(22|24|26)\.04$ ]] ||
    die "this needs Ubuntu 22.04, 24.04 or 26.04 LTS (here: ${PRETTY_NAME:-unknown})"
  [[ "$(dpkg --print-architecture)" == amd64 ]] || die "this needs an x86-64 (Intel or AMD) server, not ARM"
  [[ "$ROVO_ROOT" == /opt/rovo ]] || die "clone the repository to /opt/rovo and run it from there"
  # The scripts run as root, so nobody else may be able to change them.
  chown -R root:root /opt/rovo
  chmod -R go-w /opt/rovo
}

base_system() {
  export DEBIAN_FRONTEND=noninteractive
  timedatectl set-timezone Asia/Kolkata || warn "could not set the time zone"
  apt-get update -q
  apt-get install -yq ca-certificates curl git gnupg jq openssl ufw unattended-upgrades util-linux >/dev/null
  if [[ -z "$(swapon --show --noheadings)" ]]; then
    log "adding 2 GB of swap"
    fallocate -l 2G /swapfile
    chmod 600 /swapfile
    mkswap /swapfile >/dev/null
    swapon /swapfile
    grep -q '^/swapfile ' /etc/fstab || echo '/swapfile none swap sw 0 0' >>/etc/fstab
  fi
  put /etc/sysctl.d/60-rovo.conf <<<'vm.swappiness = 10' && sysctl -q -p /etc/sysctl.d/60-rovo.conf
  ok "base system"
}

install_docker() {
  local key found codename
  if ! docker compose version >/dev/null 2>&1; then
    key="$(mktemp)"
    curl -fsSL --max-time 60 https://download.docker.com/linux/ubuntu/gpg -o "$key"
    found="$(gpg --show-keys --with-colons "$key" 2>/dev/null | awk -F: '/^fpr/{print $10; exit}')"
    [[ "$found" == "$DOCKER_KEY_FINGERPRINT" ]] || die "Docker's signing key is not the expected one ($found); stopping"
    install -D -m 644 "$key" /etc/apt/keyrings/docker.asc
    rm -f "$key"
    # shellcheck source=/dev/null
    codename="$(source /etc/os-release && echo "$VERSION_CODENAME")"
    put /etc/apt/sources.list.d/docker.list \
      <<<"deb [arch=amd64 signed-by=/etc/apt/keyrings/docker.asc] https://download.docker.com/linux/ubuntu $codename stable" || true
    apt-get update -q
    apt-get install -yq docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin >/dev/null
  fi
  if [[ ! -e /etc/docker/daemon.json ]]; then
    # live-restore: containers keep running while Docker itself is updated.
    put /etc/docker/daemon.json <<'JSON' && systemctl restart docker
{
  "live-restore": true,
  "log-driver": "json-file",
  "log-opts": { "max-size": "10m", "max-file": "3" }
}
JSON
  else
    log "kept the existing /etc/docker/daemon.json"
  fi
  systemctl enable --now docker >/dev/null 2>&1
  # The settings above need Compose 2.24.4 or newer (`!override`).
  local version
  version="$(docker compose version --short | tr -d v)"
  [[ "$(printf '%s\n2.24.4\n' "$version" | sort -V | head -n1)" == 2.24.4 ]] || die "Docker Compose $version is too old; run: apt-get upgrade"
  ok "Docker $(docker version -f '{{.Server.Version}}'), Compose $version"
}

keep_logs() {
  if put /etc/systemd/journald.conf.d/60-rovo.conf <<'CONF'; then
# rovo: CERT-In asks for 180 days of logs (doc 24).
[Journal]
Storage=persistent
SystemMaxUse=8G
SystemKeepFree=5G
MaxRetentionSec=190day
CONF
    systemctl restart systemd-journald
  fi
  ok "logs are kept for 190 days"
}

# Every port SSH listens on, and the one this session came in on.
ssh_ports() {
  {
    sshd -T 2>/dev/null | awk '$1 == "port" {print $2}'
    awk '{print $4}' <<<"${SSH_CONNECTION:-}"
    # Ubuntu 24.04 can start SSH from a socket, which has its own port list.
    systemctl show ssh.socket -p Listen 2>/dev/null | grep -oE ':[0-9]+ ' | tr -d ': '
  } | grep -E '^[0-9]+$' | sort -un || true
}

firewall() {
  local port ports
  ports="$(ssh_ports)"
  [[ -n "$ports" ]] || ports=22
  ufw default deny incoming >/dev/null
  ufw default allow outgoing >/dev/null
  for port in $ports; do ufw allow "$port/tcp" comment ssh >/dev/null; done
  ufw allow 80/tcp comment "rovo http" >/dev/null
  ufw allow 443/tcp comment "rovo https" >/dev/null
  ufw --force enable >/dev/null
  ok "firewall: open ports are $(xargs <<<"$ports") (ssh), 80 and 443"
}

automatic_updates() {
  put /etc/apt/apt.conf.d/52rovo-unattended-upgrades <<'CONF' || true
// rovo: install Ubuntu security updates every day; restart at night only when one needs it.
APT::Periodic::Update-Package-Lists "1";
APT::Periodic::Unattended-Upgrade "1";
Unattended-Upgrade::Automatic-Reboot "true";
Unattended-Upgrade::Automatic-Reboot-WithUsers "true";
Unattended-Upgrade::Automatic-Reboot-Time "04:30";
Unattended-Upgrade::Remove-Unused-Kernel-Packages "true";
CONF
  systemctl enable --now unattended-upgrades >/dev/null 2>&1 || warn "unattended-upgrades is not running"
  ok "automatic security updates"
}

# The account that ran this: the one behind sudo, or root.
login_user() { echo "${SUDO_USER:-root}"; }
keys_of() { echo "$(getent passwd "$1" | cut -d: -f6)/.ssh/authorized_keys"; }
has_key() { [[ -s "$(keys_of "$1")" ]] && ssh-keygen -l -f "$(keys_of "$1")" >/dev/null 2>&1; }

operator_user() {
  local from home
  if ! id "$OPERATOR" >/dev/null 2>&1; then
    adduser --disabled-password --gecos "rovo operator" "$OPERATOR" >/dev/null
  fi
  home="$(getent passwd "$OPERATOR" | cut -d: -f6)"
  from="$(login_user)"
  if ! has_key "$OPERATOR" && [[ "$from" != "$OPERATOR" ]] && has_key "$from"; then
    install -d -m 700 -o "$OPERATOR" -g "$OPERATOR" "$home/.ssh"
    install -m 600 -o "$OPERATOR" -g "$OPERATOR" "$(keys_of "$from")" "$home/.ssh/authorized_keys"
  fi
  # Not in the docker group on purpose: that would be the same as being root.
  local rule
  rule="$(mktemp)"
  echo "$OPERATOR ALL=(root) NOPASSWD: /usr/local/sbin/rovo" >"$rule"
  visudo -cqf "$rule" || die "the sudo rule is not valid"
  put /etc/sudoers.d/60-rovo 440 <"$rule" || true
  rm -f "$rule"
  ok "user $OPERATOR (may run: sudo rovo ...)"
}

harden_ssh() {
  local user had_old=0
  if ! command -v sshd >/dev/null || ! systemctl cat ssh.service >/dev/null 2>&1; then
    warn "no SSH server here; SSH settings skipped"
    return
  fi
  user="$(login_user)"
  if ! has_key "$user"; then
    warn "$user has no SSH key in $(keys_of "$user"), so passwords stay allowed. Add a key and run this again (server-setup.md, step 2)"
    return
  fi
  if ! grep -Eqi '^[[:space:]]*Include[[:space:]]+/etc/ssh/sshd_config\.d/' /etc/ssh/sshd_config; then
    warn "/etc/ssh/sshd_config does not read sshd_config.d; SSH settings skipped"
    return
  fi
  [[ -f "$SSH_DROPIN" ]] && had_old=1
  if ! put "$SSH_DROPIN" <<'CONF'; then
# rovo: sign in with keys only. The first value sshd reads wins, hence the 00 in the name.
PasswordAuthentication no
KbdInteractiveAuthentication no
PermitRootLogin prohibit-password
PubkeyAuthentication yes
MaxAuthTries 4
X11Forwarding no
CONF
    if [[ -f "$STATE_DIR/ssh-confirmed" ]]; then ok "SSH: keys only"; else warn "SSH: keys only, NOT confirmed yet (rovo confirm-ssh)"; fi
    return
  fi
  mkdir -p /run/sshd
  if ! sshd -t; then
    rm -f "$SSH_DROPIN"
    die "sshd did not accept the new settings; they were removed again"
  fi
  if [[ $had_old -eq 0 || ! -f "$STATE_DIR/ssh-confirmed" ]]; then
    rm -f "$STATE_DIR/ssh-confirmed"
    systemctl stop rovo-ssh-revert.timer 2>/dev/null || true
    systemctl reset-failed rovo-ssh-revert.service 2>/dev/null || true
    # Set the way back before the change takes effect.
    systemd-run --quiet --unit=rovo-ssh-revert --on-active=15min \
      /bin/sh -c "rm -f $SSH_DROPIN; systemctl try-reload-or-restart ssh.service"
    ssh_needs_confirming=1
  fi
  systemctl try-reload-or-restart ssh.service
  ok "SSH: keys only"
}

install_command() {
  put /usr/local/sbin/rovo 755 <<'SH' || true
#!/bin/sh
# Installed by scripts/server-bootstrap.sh.
exec /opt/rovo/scripts/server.sh "$@"
SH
  local unit changed=0
  for unit in "$ROVO_ROOT"/deploy/server/systemd/rovo-*; do
    # shellcheck disable=SC2094  # two different files
    put "/etc/systemd/system/$(basename "$unit")" <"$unit" && changed=1
  done
  [[ $changed -eq 0 ]] || systemctl daemon-reload
  systemctl enable --now rovo-backup.timer rovo-restore-check.timer rovo-monitor.timer >/dev/null 2>&1
  install -d -m 700 /etc/rovo "$BACKUP_ROOT"
  install -d -m 755 "$STATE_DIR"
  ok "the rovo command and its timers"
}

ssh_needs_confirming=0
main() {
  check_host
  base_system
  install_docker
  keep_logs
  firewall
  automatic_updates
  install_command
  operator_user
  harden_ssh
  echo >&2
  if [[ $ssh_needs_confirming -eq 1 ]]; then
    warn "KEEP THIS WINDOW OPEN. Open a second one, log in as you did before, and run there: rovo confirm-ssh"
    warn "Without that, password sign-in comes back by itself in 15 minutes."
  fi
  ok "the server is ready. Next: rovo init"
}

main "$@"; exit $?
