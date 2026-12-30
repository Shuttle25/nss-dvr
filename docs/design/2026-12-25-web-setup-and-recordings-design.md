# Design: DVR setup + recordings in the web viewer (nssdvr-web)

Date: 2026-12-25 · Status: approved by owner 2026-12-25 ("let's try and fix if anything is wrong")

## Intent and why

The DVR (NSS NSD5004AHD-H, "H.264 FHD Pro 4CH", 3 cameras) will stand at a site with no
Windows PC. A small box (Raspberry Pi 5, not yet bought) will sit next to it. The box connects to the DVR by
Ethernet and to the internet by a USB LTE modem, and acts as a **gateway**: the DVR does the recording (an internal HDD is
being bought), and the box serves a web page.

How the owner will use it when away: **open it now and then to check that everything is fine, and mostly go back
through recordings later.** So the two things that matter remotely are (1) finding and playing recordings, and (2) a quick
look at live view. Today the only way to change DVR settings is the DVR's own on-screen menu (or the dead
Windows ActiveX). The owner wants to set the DVR up from the same web page.

This extends `nssdvr-web` (cmd/nssdvr-web), which already shows live video from all cameras in the browser
(H.264 passed through, decoded with WebCodecs), with no transcoding.

## Goals

1. **Recordings**: calendar → day timeline per camera → playback in the browser, with speed control → download a clip as a file
   that plays on a phone/PC.
2. **Setup from the web page**, in two layers:
   - **Basic** page with the settings that matter (list below), with human labels.
   - **Advanced** tab that renders *every other* setting automatically from the DVR's own option lists.
3. **Live view quality switch**: MAIN (1080p, ~3.4 Mbit/s per camera) or SUB (352×240 ~5 fps, ~0.26 Mbit/s per camera).
   Remote users get SUB by default.
4. **Risky settings can be changed only locally, never remotely.** Not hidden behind a confirmation: remote users have no
   way to change them at all.
5. Every settings change is logged and preceded by an automatic config backup. A backup can be restored (locally).

## Non-goals (for this design)

- Deploying to the Raspberry Pi, the Cloudflare Tunnel, and the modem setup. That's a separate follow-up design once the hardware exists.
  This design only has to make the app *ready* for it (a separate remote listener, auth, low-bitrate defaults).
- PTZ (the cameras have none), two-way audio, alarm outputs.
- Firmware upgrade: **not implemented at all**, not even locally. The owner uses the DVR menu for that if it's ever needed.
- Keeping the old Wails GUI (cmd/nssdvr-gui) or the old guessed-protocol code (imf.go, the old playback/ptz/download stubs) working.
  They may be left as they are or removed; the builder decides.
- Recording on the Pi itself (option B from the discussion). It may come later as a backup of motion clips.

## Anti-goals (would be a failure even if it "works")

- A remote user can, by any route (UI, crafted HTTP request, the Advanced tab), change the network config, port, passwords/accounts,
  format the disk, restore a config file, or upgrade firmware.
- Any change locks us out of the DVR (wrong IP, port, password).
- A save silently changes keys the user did not touch. Only changed keys may be sent.
- Watching or playback over the modem uses full HD by default and burns the data plan.
- Automated tests talk to the real DVR.

## Open source (owner, 2026-12-25)

The software will be **published as open source**. It must be generic, for any DVR of this family:
- No site-specific values in source, tests, docs meant for publishing, or defaults. That covers the DVR IP, passwords, serial , camera names (the camera names), and footage.
- Site settings live in the private file `~/.nssdvr.yaml` (example: `nssdvr.example.yaml`). Camera display names come from the DVR's own titles,
  optionally overridden by `cameras:` in that file. The owner's three names are set there. (Done.)
- Before publishing, these must be replaced or excluded: `pkg/dvr/testdata/live_0007_6frames.bin` (real footage, real names) → a synthetic fixture.
  Also `backups/`, the site details in `docs/protocol.md`, `docs/onsite-box-notes.md`, the shopping lists, and `claude.md`. `.gitignore` already excludes backups and configs.

## Constraints and facts (verified on the device; details in docs/protocol.md)

- HTTP on port 7000 only, Digest auth (realm "Control"), CMSID cookie. Login admin/000000.
- **Settings read:** `GET /info.cgi?mode=menu_<section>_t`, with sections `record, network, display, device, camera, system, disk, backup`.
  The response lists allowed values first (`[key] … [/key]`), then current values in nested blocks (`<block> key: value </block>`).
  Ranges come as `min_x / max_x / step_x` in the `<system>` block.
- **Settings write:** `POST /info.cgi?mode=store.menu_<section>_t`, body `block.key=value` (dotted path), reply 200 with an empty body.
  Only the keys sent are changed (verified). Error texts known from the old client include "setup is currently being accessed,
  or is recording", "Connection capacity full", "DVR is on playback", "Require admin password".
  **The DVR may refuse saves while recording.** The UI must surface that, and it must be tested once the HDD is in.
  - Nested-path format (e.g. `mode_00.channel_00.normal_use`) is assumed by analogy with `email.event_source.alarm_flag`, which appears in the old
    client. It has not been verified yet. The first implementation step verifies it with a no-op write.
- Full config: `GET /pdr_config.dat` (XML, ~340 KB). Restore: multipart POST to `/config.cgi` (field `configfile`), **not yet tried**.
- Recording control: `/control.cgi?Cmd=State` (read). Start/stop: POST `/control.cgi` with `Cmd=RecordStart|RecordStop` (from the old client, not tried).
- **Recordings API** (from the old client binaries, endpoints answer, but no data yet because there is no HDD):
  - `search.cgi?year=Y[&month=M[&day=D[&hour=H]]]` → `[Storage] MAIN [/Storage]` + `<Day>… Dst …</Day>`. The data format with recordings present is **unknown**.
  - `playback.cgi?Channel=%04X&Audio=%04X&Time=YYYYMMDDhhmmss&Position=0&ImageQuality=HHHHHHHHHHHHHHHH&Speed=1`
    (full form: `Level, Offset, Position, Live, DST, ScreenLayout, StreamType`). It is expected to return the same PDVR/H26P stream as live.
  - `download.cgi?Begin=YYYYMMDDhhmmss&End=…&Channel=%X&SafeStream=ON` → a "SAFE" container (header seen, contents unknown).
  - Times are DVR local time (JST). Frame timestamps in the stream are local time written as if it were UTC.
- **Live**: `monitor.cgi?Channel=<mask>&StreamType=MAIN|SUB`. One connection carries all cameras. `stream_mode` is now `dual`.
- The DVR has a limited number of network connections ("Connection capacity full"). The app must share connections:
  one live connection per stream type in use, and playback connections only while someone is watching.
- **WebCodecs needs a secure context**: localhost or HTTPS. Remote access will be HTTPS (Cloudflare), so this is fine.
- No hard disk yet, so **recordings and recording control cannot be finished until the HDD is installed and has recorded something.**
  Everything that depends on the unknown formats must be written so it is easy to adjust once real data exists.
- Single static Go binary with the web assets embedded, no build step for the frontend (vanilla JS, as now), and it must
  cross-compile for linux/arm64 (the Pi). Prefer no runtime dependency on ffmpeg.
- The original DVR config is saved in `backups/pdr_config_2026-12-25_original.dat` and `backups/menus_2026-12-25_original/`.

## Approaches considered

**Overall architecture** (chosen by owner): **A. The DVR records, the Pi is a gateway.** The alternative was B (the Pi records
to its own SSD and shows its own timeline). A was preferred because recording keeps working even if the Pi or the modem fails, and no extra
storage is needed. B can be added later as a backup.

**Setup UI** (chosen by owner): **C. Hybrid.** A hand-made Basic page plus an auto-generated Advanced tab.
- A (everything auto-generated) was rejected: raw, ~300 settings, easy to make a lockout mistake.
- B (hand-made only) was rejected: anything not on the page would still need the DVR menu.
- C plus the owner's rule: **risky settings are not touched remotely at all, only locally.**

## Decided by the owner

- When the DVR refuses a save because it is recording: the app offers **"stop recording → save → restart recording"**, which the user confirms (option b).
  If the restart fails, the app shows a loud persistent warning ("SITE NOT RECORDING"), and the audit log records it.
- Remote access: **Cloudflare Tunnel first.** Before implementing it, explain to the owner how it works and get a go-ahead (separate deployment design).
- Real-DVR testing during the build: allowed for read-only calls, no-op writes, change-and-revert on the unused channel 4, record start/stop without HDD,
  and the clock fix. Config restore, saves while recording, and stop-save-restart are tested **only with the owner on site** after the HDD is in.
  Never touched: network, accounts/passwords, firmware, disk format, factory reset.

- Architecture A; setup UI C.
- Risky settings are local-only, e.g. network and firmware update. (Firmware update is further removed from scope by the builder's call below.)
- The DVR's stream mode was switched to Dual (done, 2026-12-25).

## Design

### Local vs remote access

**Builder-check answers (my calls, 2026-12-25):** the local listener binds **localhost only**, never a LAN or VPN address. On site, the owner uses
the laptop running nssdvr-web directly against the DVR (as today), or an SSH port-forward to the Pi.
This keeps WebCodecs working (localhost is a secure context) and closes the hole where a VPN interface could reach the no-login local listener.
Disk formatting is **not built**: the owner formats the new HDD once from the DVR's own menu (monitor + mouse).
NTP is **not built into the binary**: the Basic page sets `ntp_sync`/`ntp_server` and offers "sync clock now". Running an NTP server on the Pi
(chrony) belongs to the deployment design.


The server runs **two HTTP listeners**:

| Listener | Default address | Who uses it | Rights |
|---|---|---|---|
| **local** | `127.0.0.1:8090` only | the owner on site: the laptop, or an SSH port-forward to the Pi | everything, including risky settings and config restore |
| **remote** | `127.0.0.1:8091` | the target the Cloudflare Tunnel / VPN points at | everything except risky settings |

- A listener's role is fixed at startup and is not derived from the client IP. (Behind cloudflared, every request comes from 127.0.0.1, so IP checks would be wrong.)
- Defense in depth: on the local listener, a request that carries `Cf-Connecting-IP` or `X-Forwarded-For` is treated as remote.
- Risky endpoints are **not registered at all** on the remote listener. The settings-write handler on the remote listener rejects any key on the local-only list,
  even if the UI was bypassed.
- The remote listener requires an app login (a password set in the config file, stored as a hash, with a session cookie). This holds in addition to whatever the tunnel enforces,
  so it stays safe if the tunnel is misconfigured. The local listener needs no login.

**Local-only (risky) list.** The rule is: if it is not on the safe list it is local-only, so new or unknown keys default to local-only.
- The whole `network` section: IP/DHCP, port, bandwidth, stream mode, DDNS, email/SMTP, SNMP, RTSP, PPPoE, easy-connection.
- `system`: user accounts and passwords, hostname, auto-logout, anything else not on the safe list.
- `disk`: format/link/remove actions (disk status is read-only and fine remotely).
- Config restore (`/config.cgi` upload), factory reset, firmware upgrade (the last two are not implemented at all).
- `backup` FTP credentials.

**Remote-safe list (initial):** `record.*` (except anything account-related), `camera.*`, `display.*`, `device.*`
(except PTZ/keypad serial settings), `system.time.*` (date/time/NTP/date order), `system` time zone, record start/stop,
and reading everything.

### Settings: Basic page (hand-made)

| Group | Settings (DVR keys) |
|---|---|
| Recording status | NormalRecord on/off (`control.cgi Cmd=State`), Start/Stop recording buttons, HDD status/free space/SMART (`disk`), recording range available |
| Recording, per camera | continuous on/off (`mode_00.channel_NN.normal_use`), continuous fps + quality, event (motion) recording on/off (`event_use`) + fps + quality, resolution, motion as trigger (`event_source.motion_flag`) |
| Recording, general | overwrite when full, auto-delete after (`preserve_limit`), pre-record (1–5 s), post-record (5–300 s), record on boot, schedule on/off |
| Cameras | name/title (≤20 chars), brightness/contrast/color/saturation, motion sensitivity (1–20), **motion area editor**: an 8×8 grid drawn over a live snapshot (`motion_area0..7`, one hex row each) |
| Clock | DVR date/time vs the box's clock, a "sync DVR clock to box now" button (`system.time.date/time`), NTP on/off + server (`ntp_sync`, `ntp_server`). On the Pi, the box can act as the NTP server for the DVR. |

The DVR currently records nothing (`normal_use: false`) and its clock is ~3 min fast. The Basic page should make both obvious.

### Settings: Advanced tab (auto-generated)

- One sub-tab per section. Each section is fetched and parsed into a tree. Each leaf is rendered by its type:
  a dropdown if an option list `[key]` exists, a checkbox for `true/false`, a number with min/max/step if `<system>` has `min_/max_/step_`,
  otherwise a text field.
- Read-only: everything under `<system>` (these are capabilities, not settings), and everything local-only when viewed remotely.
- Save sends **only changed leaves** as `dotted.path=value`, with values validated against the option list or range before sending.

### Every save (Basic or Advanced)

1. Download `pdr_config.dat` and keep it as a timestamped backup (on the box, last N kept, e.g. 50).
2. POST only the changed keys.
3. Read the section again and compare. Report "saved" only if the DVR now shows the new values. Otherwise show the DVR's error text,
   e.g. "DVR is recording, stop recording to change this".
4. Append to an audit log: time, listener (local/remote), user, section, key, old → new.

Restore from backup: local listener only.

### Recordings

- **Calendar**: month view. Days with recordings are marked (`search.cgi?year&month`).
- **Day view**: a 24 h timeline per camera with recorded spans, and event (motion) spans marked if the search data provides them.
  Clicking a time starts playback there.
- **Player**: the existing WebCodecs tile code is reused, fed from a server endpoint that proxies `playback.cgi` (PDVR stream → our frame format).
  Controls: play/pause, speed (1×, 2×, 4×, 8×, 16×; up to 64× if it works), jump ±30 s / ±5 min, camera select or all cameras.
  Pause = stop the DVR stream; resume = new request at the current time.
- **Download clip**: choose start/end (max e.g. 1 h) → the server fetches `download.cgi` (or records the playback stream) →
  produces an **MP4** (H.264 remuxed, not re-encoded) that plays on phones and in VLC.
- **Quality for remote playback**: playback has an `ImageQuality`/`StreamType` parameter. If the DVR can serve recordings at SUB quality,
  remote defaults to it. If it can't, remote playback is full quality, and the UI shows the estimated data use (~1.5 GB per camera-hour).

### Live

- MAIN/SUB switch: **done (2026-12-25).** It's in the header (Low/High, keys L/H), remembered per browser, with local default High and remote default Low.
  An enlarged camera always uses High. Requests must send `StreamType` explicitly: in dual mode, a multi-channel request without it gets SUB.
- The hub keeps at most one DVR connection per stream type that someone is watching, and closes it when nobody is watching.

### What the UI looks like (sketch)

```
┌ NSS DVR ● connected · REC ● · HDD 3.2/4 TB · DVR time 07:40 (3 min fast) ┐
│ [Live] [Recordings] [Settings] [Log]               quality: (SUB) MAIN   │
├──────────────────────────────────────────────────────────────────────────┤
│ Recordings:  ◀ December 2026 ▶   1 2 3 … [24] [25]                       │
│ CAM 1   |████████░░░░████████████░░░░░█████|  ▲ motion marks             │
│ CAM 2   |████████░░░░████████████░░░░░█████|                             │
│ CAM 3   |███░░░░░░░░░████████████░░░░░█████|                             │
│          00    04    08    12    16    20  24                            │
│ [player tiles]  ⏮ -5m  -30s  ▶/❚❚  +30s  +5m ⏭   speed 1× 2× 4× 8× 16×   │
│ [Download clip: from 13:05 to 13:20  ▸ MP4]                              │
└──────────────────────────────────────────────────────────────────────────┘
```
Settings: tabs `Basic | Advanced (record · camera · display · device · system · disk · backup · network🔒)`.
On remote, 🔒 items are shown read-only with "change on site".

## Testing

- **Unit tests** use real responses already saved: every `menu_*_t` (backups/menus_2026-12-25_original/), the live and SUB captures, and the
  status/search/control replies. Cover the parser round-trip, changed-keys-only diffs, validation, and local-only enforcement on the remote listener.
- **Fake DVR** (an httptest server) that serves the saved menus, applies stored keys, and serves recorded PDVR files for live and playback.
  Integration tests run against it. **Automated tests never contact the real DVR's address.**
- **Manual checks on the real DVR**: no-op writes first, then a harmless change and its revert (like the border_color test), then the real
  settings. Recordings get verified after the HDD is in: record 10 min, then calendar → timeline → playback → download.
- Remote/local split: a test that walks every risky endpoint and key on the remote listener and expects refusal.

## Left to the builder

- Code layout: e.g. `pkg/dvr/settings.go`, `search.go`, `playback.go`, `safe.go`; split cmd/nssdvr-web into hub/settings/recordings/auth files;
  frontend pages/modules under `web/`.
- The MP4 muxer: a small pure-Go fMP4/MP4 writer or a library. It must cross-compile for arm64 with no cgo.
- Config file format and location for the listeners, the remote password, and the number of backups kept.
- Human labels for Basic settings, and whether Advanced shows raw key names next to labels.
- How the search/playback/SAFE parsers are structured so they can be finished quickly once real data exists.
  Until then, the UI shows "No recordings (no HDD)" from the real `HardDiskOK`/search responses.
- Whether to remove the dead guessed-protocol code and the Wails GUI.
- Note: the project folder is not a git repository, so this document is saved but not committed.
