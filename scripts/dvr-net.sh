#!/usr/bin/env bash
# DVR link over USB-Ethernet while keeping internet on Wi-Fi.
# The DVR is reached via the cable; the default route stays on Wi-Fi
# because this profile sets never-default + no gateway + no DNS.
#
# Usage: scripts/dvr-net.sh setup|up|down|status|remove
# The DVR address comes from DVR_IP, else "host:" in ~/.nssdvr.yaml, else the
# example 192.168.1.100. The laptop takes .200 in the DVR's /24; LOCAL_IP
# (with /prefix) overrides that.
set -euo pipefail

CON="nss-dvr"
# host: value without quotes, comment or :port
cfg_host=$(sed -n 's/^host:[[:space:]]*["'"'"']\{0,1\}\([^"'"'"' #:]*\).*/\1/p' "${HOME}/.nssdvr.yaml" 2>/dev/null | head -n1 || true)
DVR_IP="${DVR_IP:-${cfg_host:-192.168.1.100}}"
if ! [[ "$DVR_IP" =~ ^[0-9]{1,3}(\.[0-9]{1,3}){3}$ ]]; then
  echo "DVR address must be an IPv4 address, got: $DVR_IP (set DVR_IP=...)" >&2
  exit 1
fi
if [[ "${DVR_IP##*.}" == 200 ]]; then def_host=201; else def_host=200; fi
LOCAL_IP="${LOCAL_IP:-${DVR_IP%.*}.${def_host}/24}"   # laptop address on the DVR LAN (change if taken)
DVR_PORT=7000

usb_ifname() {
  nmcli -t -f DEVICE,TYPE device | awk -F: '$2=="ethernet"{print $1; exit}'
}

case "${1:-status}" in
  setup)
    nmcli -t -f NAME connection show | grep -qx "$CON" && nmcli connection delete "$CON"
    # No ifname: binds to whichever wired adapter is plugged in (USB names are enx<mac>).
    nmcli connection add type ethernet con-name "$CON" \
      ipv4.method manual ipv4.addresses "$LOCAL_IP" \
      ipv4.never-default yes ipv4.ignore-auto-dns yes ipv4.ignore-auto-routes yes \
      ipv6.method disabled \
      connection.autoconnect yes connection.autoconnect-priority 10
    echo "Profile '$CON' created. Plug in the adapter (or run: $0 up)."
    ;;
  up)
    IF=$(usb_ifname); [ -n "$IF" ] || { echo "No wired adapter found"; exit 1; }
    nmcli connection up "$CON" ifname "$IF"
    ;;
  down)   nmcli connection down "$CON" ;;
  remove) nmcli connection delete "$CON" ;;
  status)
    ip -br addr
    echo "--- routes"; ip route
    echo "--- DVR path:";      ip route get "$DVR_IP"
    echo "--- internet path:"; ip route get 1.1.1.1
    ping -c1 -W1 "$DVR_IP" >/dev/null && echo "DVR ping: OK" || echo "DVR ping: FAIL"
    timeout 2 bash -c "</dev/tcp/$DVR_IP/$DVR_PORT" 2>/dev/null && echo "DVR tcp/$DVR_PORT: OPEN" || echo "DVR tcp/$DVR_PORT: closed"
    ping -c1 -W2 1.1.1.1 >/dev/null && echo "Internet: OK" || echo "Internet: FAIL"
    ;;
  *) echo "Usage: $0 setup|up|down|status|remove"; exit 1 ;;
esac
