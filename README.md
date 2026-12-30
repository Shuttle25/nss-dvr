# nssdvr - client for NSS / Raysharp DVRs

An open-source, cross-platform client for NSS DVRs of the Raysharp PDR-M800 family
(for example NSD5000AHD-H and NSD5004AHD-H). It replaces the proprietary Windows
ActiveX viewer (no Windows or Internet Explorer needed). It is written in Go and
builds to single static binaries.

The protocol was reverse engineered; see [`docs/protocol.md`](docs/protocol.md).
The DVR speaks HTTP on port 7000 with Digest authentication and a `CMSID` cookie, and
streams a proprietary container carrying H.264 video.

Components:

| Binary | What it is |
|---|---|
| `nssdvr` | Command-line client (status, live proxy, search, config; `ptz` is legacy and untested) |
| `nssdvr-web` | Web app: live view, recordings (calendar, timeline, playback, MP4 download), DVR settings, config backups, audit log |
| `nssdvr-gui` | Older Wails + Svelte desktop client (optional) |
| `fakedvr` | Fake DVR for development and tests (no real device needed) |

## Install and build

Requires Go (see `go.mod`).

```bash
go build -o nssdvr ./cmd/nssdvr
go build -o nssdvr-web ./cmd/nssdvr-web

# Cross-compile for a Raspberry Pi (64-bit Linux), no cgo needed
GOOS=linux GOARCH=arm64 go build -o nssdvr-web-arm64 ./cmd/nssdvr-web
```

The web assets are embedded in the binary; there is no frontend build step.

## Configuration: `~/.nssdvr.yaml`

All site-specific values (DVR address, passwords, camera names) live in one private
file, never in the source. Copy [`nssdvr.example.yaml`](nssdvr.example.yaml) to
`~/.nssdvr.yaml` and edit it. Command-line flags override the file.

| Key | Default | Meaning |
|---|---|---|
| `host` | - (required) | DVR address |
| `port` | `7000` | DVR HTTP port |
| `username` | `admin` | DVR user (factory default) |
| `password` | `000000` | DVR password (factory default; change it on the DVR) |
| `listen` | `127.0.0.1:8090` | Local web listener of `nssdvr-web` |
| `remote_listen` | `127.0.0.1:8091` | Remote web listener of `nssdvr-web` |
| `remote_password_hash` | empty | bcrypt hash of the remote password; empty disables the remote listener |
| `data_dir` | `~/.local/share/nssdvr` (use an absolute path in the file) | Config backups, audit log, temporary clips |
| `backups_keep` | `50` | Number of automatic config backups kept |
| `cameras` | none | Optional display names by 0-based channel, overriding titles set on the DVR |

## CLI: `nssdvr`

```bash
nssdvr config                       # create/show ~/.nssdvr.yaml
nssdvr status                       # device status
nssdvr live --channel 0             # live proxy for a channel
nssdvr search --channel 0 --start 2026-03-25T00:00:00Z --end 2026-03-26T00:00:00Z
nssdvr status --host 192.168.1.100 --port 7000 --user admin --pass <password>
nssdvr --config /path/to/custom.yaml status
```

`nssdvr ptz` is a legacy command kept from early experiments; it is untested on a
real device. To download recordings, use `nssdvr-web` (Recordings tab, MP4).

## nssdvr-web

```bash
./nssdvr-web                       # then open http://127.0.0.1:8090
./nssdvr-web -channels 0001        # only camera 1 (hex channel mask; default: auto)
./nssdvr-web -config /path/to/file.yaml
./nssdvr-web -host 192.168.1.100 -pass <password>   # without a config file
```

Flags: `-config`, `-host`, `-port`, `-user`, `-pass`, `-channels`, `-listen`, `-hash-password`.

### Features

- **Live view.** One DVR connection serves all cameras, with automatic reconnect.
  H.264 is passed through without re-encoding and decoded by the browser (WebCodecs,
  hardware accelerated). Each camera has its own L | H switch for the SUB (small)
  or MAIN (full HD) stream, remembered per camera, so one camera can be High while
  the others stay Low; "All cameras: Low | High" (keys L / H) sets every camera.
  Remote users default to Low to save bandwidth. Click a camera to enlarge it
  (always High); keys 1-4, Esc, F.
- **Recordings.** Calendar of days with recordings, a 24 h timeline per camera,
  in-browser playback with speed control, and clip download as a standard MP4
  (H.264 remuxed, not re-encoded) that plays on phones and in VLC.
  Clips are captured from the DVR in real time: a 10-minute clip takes about
  10 minutes before the download starts. Only one download runs at a time (for
  both listeners together), and it needs at least 2 GiB free in `data_dir/tmp`
  (clips are written there, not to `/tmp`, which is RAM on a Raspberry Pi).
  Through a Cloudflare tunnel, downloads longer than about a minute may time out.
- **Settings.** A Basic page with the settings that matter (recording status and
  start/stop, per-camera recording, clock and NTP, camera image, motion) and an
  Advanced tab that renders every other setting from the DVR's own option lists.
  Only changed keys are sent, values are validated against the DVR's allowed
  lists and ranges, and a save is reported successful only after the DVR is read
  back and shows the new values. If the DVR refuses a save because it is
  recording, the UI offers stop recording, save, restart recording. If it refuses
  while not recording ("Current OSD Setup Entered"), its setup is locked: close
  the DVR's on-screen menu or restart the DVR.
  "Start recording" is disabled while the DVR reports no hard disk: without one,
  this DVR answers "success", does not record, and locks its setup until restarted.
  Saving anything in the `network` section asks you to type `CHANGE NETWORK` first.
- **Clock.** "Sync now" sets the DVR to the current time in the DVR's own time
  zone (its `time_zone_data` setting), whatever zone the box is in. Daylight-saving
  zones are refused (set the clock on the DVR). The Basic page shows the DVR clock
  and the box clock in the DVR's zone, with the drift.
- **Config backup.** Before every save, the full DVR config (`pdr_config.dat`) is
  downloaded and kept as a timestamped backup in `data_dir` (the newest
  `backups_keep` are kept). Restoring a backup is possible from the local listener only.
- **Audit log.** Every change is appended to a log: time, listener (local/remote),
  section, key, old and new value.

### Local and remote listeners

`nssdvr-web` runs two HTTP listeners. A listener's role is fixed at startup and is
not derived from the client IP (behind a tunnel every request comes from 127.0.0.1).

| Listener | Default | Login | Rights |
|---|---|---|---|
| local | `127.0.0.1:8090` | none | everything, including risky settings and config restore |
| remote | `127.0.0.1:8091` | required | everything except risky settings |

> **Warning: never bind the local listener to a non-loopback address, and never
> port-forward, proxy or tunnel it.** It has no login and full rights, including
> network settings and config restore. Only the remote listener goes behind a
> tunnel or reverse proxy.

- The local listener should stay on localhost. This keeps WebCodecs working
  (localhost is a secure context) and avoids exposing a no-login listener to a
  LAN or VPN. Use an SSH port-forward to reach it from another machine.
  As defense in depth, a request on the local listener that carries
  `Cf-Connecting-IP` or `X-Forwarded-For` is treated as remote, and requests whose
  `Host` header is not `127.0.0.1`, `localhost`, `[::1]` (or the host of a
  non-wildcard `listen` address) are refused, which blocks DNS-rebinding attacks
  from web pages. Both listeners forbid being shown in frames.
- The remote listener only starts when `remote_password_hash` is set. Point your
  tunnel or reverse proxy at it and serve it over HTTPS (WebCodecs needs a secure
  context). It has its own login (session cookie) on top of whatever the tunnel
  enforces, so it stays safe if the tunnel is misconfigured. Credential values
  (passwords, user IDs, SNMP communities, keys) are blanked in settings and in the
  audit log on the remote listener.
- Create the hash with `nssdvr-web -hash-password`: it reads a password from
  stdin, prints the bcrypt hash, and exits. Put the output in `remote_password_hash`.

### What is local-only, and why

Anything that could lock you out of the DVR or destroy data is local-only, so a
remote user, or someone who bypasses the UI with crafted requests, cannot do it:

- the whole `network` section (IP/DHCP, port, bandwidth, stream mode, DDNS, email,
  SNMP, RTSP, PPPoE ...), because a wrong value can make the DVR unreachable;
- user accounts and passwords and other `system` settings (except time/NTP/time zone);
- the `disk` and `backup` sections (writes are local-only). Disk format and factory
  reset are not implemented at all, on either listener;
- restoring a config file (the endpoints are not even registered on the remote listener).

Safety model:

- **Allow-list.** Remote writes are allowed only for keys on an explicit safe
  list (recording, camera, display, device, and clock settings, plus record
  start/stop, clock sync and config backup). Anything unknown is local-only, and
  malformed paths are rejected. The check runs in the server, not just the UI.
- **Never implemented, even locally:** firmware upgrade, disk format, factory
  reset. Network and account changes are never made remotely.
- **Backup before every save**, and read-back verification after it.
- Reading all settings is allowed on both listeners; local-only items are
  shown read-only on the remote one.

## Onsite box (Raspberry Pi) and Cloudflare Tunnel

`deploy/pi/` holds systemd units, a tunnel config template and an install script for
running `nssdvr-web` on a Raspberry Pi next to the DVR, with remote access through a
Cloudflare Tunnel pointed at the remote listener only. The script installs files and
enables nothing. Step by step: [docs/deploy-pi.md](docs/deploy-pi.md).

## Development with the fake DVR

`fakedvr` serves recorded menus and synthetic streams, applies stored keys, and can
simulate a recording DVR. Automated tests never contact a real device.

```bash
go run ./cmd/fakedvr                         # listens on 127.0.0.1:7070
go run ./cmd/fakedvr -recording -refuse      # simulate "recording, refuses saves"
./nssdvr-web -host 127.0.0.1 -port 7070
go vet ./... && go test ./...
```

`fakedvr` flags: `-listen`, `-data` (test data directory), `-recording`, `-refuse`,
`-search-day N` (report day N of the current month as recorded), `-playback-at
YYYYMMDDhhmmss` (serve the synthetic stream as playback at that time).

## Network helper: `scripts/dvr-net.sh`

Creates a NetworkManager profile `nss-dvr` for a USB-Ethernet adapter connected to
the DVR: a static address on the DVR's subnet, with no gateway and no DNS
(`never-default`), so the default route stays on Wi-Fi. Edit `LOCAL_IP` and
`DVR_IP` at the top of the script for your network.

```bash
scripts/dvr-net.sh setup     # create the profile once
scripts/dvr-net.sh up        # bring it up (it also comes up when the adapter is plugged in)
scripts/dvr-net.sh status    # DVR ping / TCP 7000 / internet check
scripts/dvr-net.sh remove    # delete the profile
```

If your Wi-Fi network uses the same subnet as the DVR, the addresses will conflict;
disable the profile while on that network.

## Desktop GUI (optional, Wails + Svelte)

```bash
sudo apt install libwebkit2gtk-4.1-dev libgtk-3-dev     # Linux
cd cmd/nssdvr-gui/frontend && npm install && npm run build && cd ../../..
cd cmd/nssdvr-gui && wails build -tags webkit2_41
```

## Security notes

- Never commit `~/.nssdvr.yaml`, config backups, or footage; `.gitignore` excludes them.
- Change the DVR's factory password and set a strong remote password.

## License

Copyright (C) 2026 Al.

This program is free software: you can redistribute it and/or modify it under the
terms of the GNU Affero General Public License as published by the Free Software
Foundation, either version 3 of the License, or (at your option) any later version
(AGPL-3.0-or-later). See [LICENSE](LICENSE).

If you run a modified version as a network service, the AGPL requires you to offer
its source code to the users of that service.

Versions published before 2026-12-30 (up to commit `7fa4f0d`) were released under
the MIT license; copies obtained under those terms keep them.

