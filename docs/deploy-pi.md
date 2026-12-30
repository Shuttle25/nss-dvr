# Onsite box: Raspberry Pi + Cloudflare Tunnel

How to run `nssdvr-web` on a Raspberry Pi next to the DVR, and reach it from anywhere
through a Cloudflare Tunnel. Everything here is opt-in: `deploy/pi/install.sh` installs
files only and enables nothing.

```
phone / laptop ──HTTPS──> Cloudflare ──tunnel (outgoing from the Pi)──> Pi 127.0.0.1:8091 (remote listener, login)
                                                                         Pi ──Ethernet──> DVR :7000
on site / SSH:   ssh -L 8090:127.0.0.1:8090 pi   ──>   Pi 127.0.0.1:8090 (local listener, full rights)
```

- The Pi connects **out** to Cloudflare, so no port forwarding is needed and it works
  behind an LTE modem (carrier NAT).
- Cloudflare provides HTTPS, which browsers require for live video (WebCodecs).
- The tunnel points **only** at the remote listener: login required, risky settings
  (network, accounts, config restore) refused. The local listener is reachable only on
  the Pi itself or through an SSH port-forward.

## 1. Build the binary (on your computer)

```bash
GOOS=linux GOARCH=arm64 go build -o nssdvr-web-arm64 ./cmd/nssdvr-web
scp -r deploy/pi nssdvr-web-arm64 pi@<pi-address>:~/nssdvr/
```

(64-bit Raspberry Pi OS. For 32-bit use `GOARCH=arm GOARM=7`.)

## 2. Install (on the Pi)

```bash
cd ~/nssdvr/pi && sudo ./install.sh ../nssdvr-web-arm64
```

This creates the `nssdvr` system user, `/usr/local/bin/nssdvr-web`,
`/etc/nssdvr/nssdvr.yaml` (from the example, only if missing) and two systemd units,
`nssdvr-web` and `nssdvr-tunnel`. **Neither is enabled or started.**

## 3. Configure

Edit `/etc/nssdvr/nssdvr.yaml`: the DVR address and password. Then set the remote login:

```bash
/usr/local/bin/nssdvr-web -hash-password     # type a long password, paste the hash:
sudoedit /etc/nssdvr/nssdvr.yaml             # remote_password_hash: "$2a$10$..."
```

Without `remote_password_hash` the remote listener does not start at all.

## 4. Network: the DVR on the Pi's Ethernet port

The modem provides the internet (default route); Ethernet only reaches the DVR.
With NetworkManager (Raspberry Pi OS Bookworm), assuming the DVR is `192.168.1.100`:

```bash
sudo nmcli con add type ethernet ifname eth0 con-name dvr \
  ipv4.method manual ipv4.addresses 192.168.1.200/24 \
  ipv4.never-default yes ipv6.method disabled
sudo nmcli con up dvr
curl -s -o /dev/null -w '%{http_code}\n' http://192.168.1.100:7000/   # expect 200 or 401
```

### Try it before enabling anything

```bash
sudo systemctl start nssdvr-web               # runs until reboot; not enabled
# from your computer:
ssh -L 8090:127.0.0.1:8090 pi@<pi-address>    # then open http://127.0.0.1:8090
```

## 5. Cloudflare Tunnel

You need a domain whose DNS is on Cloudflare (a free Cloudflare account is enough).

```bash
# install cloudflared (Cloudflare's apt repository: see developers.cloudflare.com, "Downloads")
cloudflared tunnel login                      # opens a browser link: pick your domain
cloudflared tunnel create nssdvr              # prints the tunnel ID, writes ~/.cloudflared/<ID>.json
sudo install -m 0640 -o root -g nssdvr ~/.cloudflared/<ID>.json /etc/nssdvr/
cloudflared tunnel route dns nssdvr dvr.example.com
sudo cp /etc/nssdvr/cloudflared.example.yml /etc/nssdvr/cloudflared.yml
sudoedit /etc/nssdvr/cloudflared.yml          # tunnel ID, credentials file, hostname
cloudflared tunnel --config /etc/nssdvr/cloudflared.yml ingress validate
cloudflared tunnel --config /etc/nssdvr/cloudflared.yml ingress rule https://dvr.example.com/
#   must say: service: http://127.0.0.1:8091  (never 8090)
```

If `cloudflared` was installed after `install.sh`, run `install.sh` again so the tunnel
unit points at the right `cloudflared` path.

**Quick test without a domain** (random address, for testing only, stops with Ctrl+C):

```bash
cloudflared tunnel --url http://127.0.0.1:8091
```

### Recommended: Cloudflare Access in front

In the Cloudflare dashboard, Zero Trust → Access → Applications → Add → Self-hosted,
hostname `dvr.example.com`, policy "Allow" for your e-mail address. Visitors then get a
one-time code by e-mail before the page loads, in addition to the app's own login.

## 6. Enable (when you decide to)

```bash
sudo systemctl enable --now nssdvr-web
sudo systemctl enable --now nssdvr-tunnel
journalctl -u nssdvr-web -u nssdvr-tunnel -f
```

To switch remote access off again: `sudo systemctl disable --now nssdvr-tunnel`.

## Limits and costs

- Cloudflare's terms discourage serving lots of video through the free proxy. Occasional
  checking is fine; remote viewers start on Low (about 0.33 Mbit/s per camera, so three
  cameras for an hour is about 0.45 GB of mobile data). High is about 1.6 Mbit/s per camera.
- Clip downloads are captured in real time; through the tunnel, downloads longer than
  about a minute may time out.
- Clock sync uses the DVR's own time zone, so the Pi's time zone does not matter for it.
  The Pi's own clock should be right (NTP over the modem), since it is the reference.

## Security checklist

- [ ] The tunnel's ingress rule points at `127.0.0.1:8091`, never `8090`.
- [ ] `remote_password_hash` is set, from a long password.
- [ ] `/etc/nssdvr/*.yaml` and the tunnel credentials are mode 0640, group `nssdvr`.
- [ ] Cloudflare Access is on for the hostname (recommended).
- [ ] The DVR's own password is not the factory default.
