#!/usr/bin/env bash
# Install nssdvr-web (and the Cloudflare tunnel unit) on the onsite box.
# Installs files only: nothing is enabled or started. See docs/deploy-pi.md.
#
# Usage (on the Pi, from a copy of this folder):
#   sudo ./install.sh ./nssdvr-web        # path to the linux/arm64 binary
set -euo pipefail

bin="${1:-}"
here="$(cd "$(dirname "$0")" && pwd)"
[[ $EUID -eq 0 ]] || { echo "run as root (sudo)" >&2; exit 1; }
[[ -n "$bin" && -x "$bin" ]] || { echo "usage: sudo $0 /path/to/nssdvr-web" >&2; exit 1; }

id nssdvr >/dev/null 2>&1 || useradd --system --home-dir /var/lib/nssdvr --shell /usr/sbin/nologin nssdvr
install -m 0755 "$bin" /usr/local/bin/nssdvr-web
install -d -m 0750 -o root -g nssdvr /etc/nssdvr
if [[ ! -e /etc/nssdvr/nssdvr.yaml ]]; then
  install -m 0640 -o root -g nssdvr "$here/nssdvr.pi.example.yaml" /etc/nssdvr/nssdvr.yaml
  echo "wrote /etc/nssdvr/nssdvr.yaml from the example: edit it"
else
  echo "kept existing /etc/nssdvr/nssdvr.yaml"
fi
install -m 0644 "$here/cloudflared.example.yml" /etc/nssdvr/cloudflared.example.yml
install -m 0644 "$here/nssdvr-web.service" /etc/systemd/system/nssdvr-web.service

cf="$(command -v cloudflared || true)"
if [[ -n "$cf" ]]; then
  sed "s#/usr/local/bin/cloudflared#$cf#" "$here/nssdvr-tunnel.service" > /etc/systemd/system/nssdvr-tunnel.service
  chmod 0644 /etc/systemd/system/nssdvr-tunnel.service
else
  install -m 0644 "$here/nssdvr-tunnel.service" /etc/systemd/system/nssdvr-tunnel.service
  echo "cloudflared is not installed yet (docs/deploy-pi.md step 5); the tunnel unit expects /usr/local/bin/cloudflared"
fi
if [[ -d /run/systemd/system ]]; then systemctl daemon-reload; fi

cat <<'MSG'

Installed. Nothing is enabled or running. When you are ready:
  sudo systemctl enable --now nssdvr-web      # the app (local + remote listeners on localhost)
  sudo systemctl enable --now nssdvr-tunnel   # remote access, after the tunnel is set up
Logs: journalctl -u nssdvr-web -u nssdvr-tunnel -f
MSG
