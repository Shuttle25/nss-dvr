# NSS NSD5000AHD-H / Raysharp PDR-M800 — Protocol Specification

## ✅ VERIFIED ON A REAL DEVICE (2026-12-25, firmware "PDR-M800/1.0")

Everything in this section was confirmed with live requests to 192.168.1.100:7000.
The sections below (§1 onward) are the original hypothesis from reverse engineering; where they conflict with this section, this section is correct.

### Transport and login
- **Only TCP 7000** is open. HTTP/1.1, `Server: PDR-M800/1.0`. The server stays silent until an HTTP request arrives.
- `401` → `WWW-Authenticate: Digest realm="Control", domain="PDVR M800", nonce="…", algorithm=MD5, qop="auth"`
  (realm = **"Control"**, not "DVR"). The factory default login `admin/000000` works.
- After login: `Set-Cookie: CMSID=<32 hex>`. Digest on every request also works.
- `GET /` → HTML with `<object classid="clsid:C1D592D2-D4F6-4E9C-968D-797449DC0ADC">` (WebViewerX), with parameters:
  Host, Password (64 hex — a hash, `<redacted>`), Serial=SN0000001, Port=7000, UserID, ChannelCount=4, VideoStandard=NTSC, Vendor=7.

### /status.cgi — plain text, not JSON, and the response never ends
```
CurrentTime: 2026/12/25 07:09:50
OperationTime: 0:02:13
VideoConnectedChannel: 0007      ← mask of connected cameras (3 connected)
AudioConnectedChannel: 000F
VideoRecordChannel: 0000
AlarmChannel / MotionDetection / DigitalInput / DigitalOutput / SystemCheck: 0000
BuzzerOn: NO
TotalHddSize: 0G   FreeHddSize: 0G   PossibleRecordTime: 0:00:00
BackupOn: NO  RecordOn: NO  ScheduleOn: NO  HardDiskOK: NO    ← no disk → no recordings
```
After this block the server appends `CurrentTime`/`OperationTime` once per second (long-poll). Read up to `HardDiskOK`.

### /monitor.cgi?channel=<hex mask>&stream=0 — live, PDVR format
- A single connection can carry **several cameras**: `channel=0007` → cameras 1–3 interleaved.
- `stream=1` does not change the resolution (still 1920×1080).
- Each camera: H.264 Baseline (`avc1.42002a`, level 4.2), 1920×1080, ~15 fps, an I-frame every 5 frames, ~3.3 Mbit/s.

**Stream header (once, length 0x478):**
| Offset | Field |
|---|---|
| 0x00 | `"PDVR"` |
| 0x04 | u32 BE header length (0x478) |
| 0x08 | u32 BE mask of channels in the stream |
| 0x30 | u32 BE unix time |
| 0x78 + i·0x20 | name of camera i (NUL-terminated), 16 slots: CAM 1, CAM 2, CAM 3, CAM 4…CAM 16 |

**Frame (repeated): 56-byte header + payload**
| Offset | Field |
|---|---|
| 0x00 | magic `"H26P"` (H.264 video) |
| 0x04 | u32 LE total length (header + payload) |
| 0x08 | u32 LE frame number in the stream |
| 0x0C | u8 type: 0 = I-frame, 2 = P-frame |
| 0x10 | u8 channel index (0-based) |
| 0x12 | u16 LE channel mask |
| 0x14 | u32 LE unix seconds (DVR local time, stored as if it were UTC) |
| 0x18 | u32 LE microseconds |
| 0x2C | 8 × 0xFF |
| 0x34 | u32 LE payload length |

Payload = H.264 Annex-B (`00 00 00 01`); an I-frame = SPS, PPS, SEI, IDR. No audio frames have been seen in live streams so far.
Code: `pkg/dvr/pdvr.go`, test on a real capture: `pkg/dvr/testdata/live_0007_6frames.bin`.

### The real API — from strings in PdvrServer.dll / PdvrParser.ax / WebServer.ocx + verification on the device

Parameter names start with a capital letter (Channel, Time...). Time is passed as `YYYYMMDDhhmmss` (DVR local time).

| Request | Status on the device (no HDD) |
|---|---|
| `GET /info.cgi` | ✅ model "H.264 FHD Pro 4CH", firmware AD51A-…-JB25C5-R7720, CameraCount 4, privileges (Playback, Backup, ...), feature `PbSupport64xSpeed` |
| `GET /monitor.cgi?Channel=%04X&Audio=%04X&ImageQuality=HHHHHHHHHHHHHHHH&StreamType=MAIN\|SUB` | ✅ works. **SUB initially returned the same 1080p**: the DVR menu must have Network → Stream mode = **Dual** (per the manual the substream is up to CIF at 7 fps per channel) |
| `GET /search.cgi`, `?year=Y`, `?year=Y&month=M`, `...&day=D`, `...&hour=H` | ✅ responds: `[Storage] MAIN [/Storage]` + `<Day>…Dst…</Day>`; no data — the disk is empty |
| `GET /playback.cgi?Channel=%04X&Audio=%04X&Time=YYYYMMDDhhmmss&Position=0&ImageQuality=H…&Speed=1` | ✅ 200, 0 bytes (no recordings) |
| full form (PdvrParser): `Channel, Level, Audio, Time=YYYYMMDDhhmmssmmm, Offset, Position, Live, ImageQuality, Speed, DST, ScreenLayout, StreamType` | not verified |
| `GET /download.cgi?Begin=YYYYMMDDhhmmss&End=…&Channel=%X&SafeStream=ON` (there is a variant with a `%s` prefix, probably `Storage=…&`) | ✅ 200, 112 bytes: a `SAFE` container (magic "SAFE", 0x38=56), no recordings |
| `GET /control.cgi?Cmd=State` | ✅ `<Status> NormalRecord: OFF  AutoBackup: OFF` |
| `GET /backup.cgi` | ✅ backup settings (manual/automatic/FTP, format default/avi) |
| `GET /log.cgi` | ✅ `[LogList]` is empty (the log is stored on the HDD) |
| `/config.cgi` (configuration upload/download page, `pdr_config.dat`) | page read only; **do not upload to the device** |
| `/capture.cgi?Channel=` | 400 for every parameter form tried |
| ⚠️ WRITE — do not call without the user's consent: `/control.cgi` POST `Cmd=RecordStart\|AutoBackupStart\|ScheduleOn`, `/alarmout.cgi?Mode=Control`, `/ptz.cgi?Channel=%d&mode=post&Cmd=`, `/upgrade.cgi`, `/audiocomm.cgi` | |

Next step: install an HDD, record 10 minutes, then verify search → playback → download on real data.

### DVR settings (verified, 2026-12-25)
- **Read:** `GET /info.cgi?mode=menu_<section>_t`. Sections: `record, network, display, device, camera, system, disk, backup`.
  The response first lists the allowed values as `[key] … [/key]`, then the current values in nested blocks `<block> key: value </block>`.
- **Write:** `POST /info.cgi?mode=store.menu_<section>_t`, body `block.key=value` (dotted path, e.g. `general.stream_mode=dual`),
  response 200 with an empty body. **Only the keys that are sent change** (verified on display/general.border_color: the diff against the original is empty).
  Error messages from the OCX: "Invalid password", "Require admin password", "setup is currently being accessed, or is recording",
  "Connection capacity full", "DVR is on playback".
- Full config: `GET /pdr_config.dat` (XML, ~340 KB). Restore by uploading to `/config.cgi` (POST multipart, field `configfile`).
  Take a backup of the original config (`pdr_config.dat`) and all menus before changing anything.
- Changed on the device: `network general.stream_mode: optimized → dual` (as requested). No other changes.
- Besides `menu_*_t`, the OCX also has `info.cgi?Mode=Camera|Record|Motion|Event|Schedule|Network|System|Display`
  and `Mode=Store*` (the old API). The OCX also contains `ipcam.cgi?Mode=info`, `ftpbackup.cgi?mode=Setup`, `admin.cgi?mode=live`.
- The network settings contain `rtsp_server: false`: the DVR has an RTSP server, currently disabled.

### SUB stream (after stream_mode=dual)
`StreamType=SUB` → **352×240, ~5 fps, ~33 KB/s (0.26 Mbit/s) per camera**, an I-frame roughly once per second. Same format (PDVR/H26P).
MAIN is still 1080p. For remote viewing over a modem we use SUB by default.

### Not yet verified
`/playback.cgi`, `/download.cgi`, `/ptz.cgi` and audio. There are no recordings at the moment: no HDD is installed (`HardDiskOK: NO`).

---


Result of reverse engineering the proprietary ActiveX client
(WebServer.ocx, PdvrServer.dll, PdvrParser.ax).

> Note: this section predates live verification; where it conflicts with the verified section above, the verified section is correct.

---

## 1. Transport

| Parameter | Value |
|---|---|
| Protocol | HTTP/1.1 |
| Default port | 7000 |
| Authentication | HTTP Digest (RFC 2617) + CMSID cookie |
| Stream Content-Type | `application/octet-stream` |
| Parameter encoding | ASCII, URL-encoded |

## 2. Authentication

### 2.1 HTTP Digest Auth

Standard RFC 2617. The device returns `401 Unauthorized` with the header:

```
WWW-Authenticate: Digest realm="DVR", nonce="<hex>", qop="auth"
```

The client computes:
```
HA1 = MD5(username:realm:password)
HA2 = MD5(method:uri)
response = MD5(HA1:nonce:nc:cnonce:qop:HA2)
```

And sends:
```
Authorization: Digest username="admin", realm="DVR", nonce="<redacted>",
  uri="/status.cgi", qop=auth, nc=00000001, cnonce="<redacted>", response="<redacted>"
```

### 2.2 CMSID (Session Cookie)

After successful authentication the device returns:
```
Set-Cookie: CMSID=<hex-guid>
```

All subsequent requests must include this cookie:
```
Cookie: CMSID=<hex-guid>
```

Without CMSID, repeated requests get 401 even with a valid Digest.

### 2.3 Factory default credentials

| Field | Value |
|---|---|
| Username | `admin` (factory default) |
| Password | `000000` (factory default) |

---

## 3. Channels (Channel Mask)

Channels are addressed with a **bit mask** written as a 4-character hex string:

| Channel | Mask | Bit |
|---|---|---|
| Channel 0 | `0001` | bit 0 |
| Channel 1 | `0002` | bit 1 |
| Channel 2 | `0004` | bit 2 |
| Channel 3 | `0008` | bit 3 |
| All channels | `000F` | bits 0-3 |

Formula: `mask = fmt.Sprintf("%04X", 1 << channelIndex)`

---

## 4. Endpoints

### 4.1 GET /status.cgi

Returns the overall device status.

**Parameters:** none

**Response:** JSON
```json
{
  "DeviceInfo": {
    "Serial": "SN0000001",
    "VendorID": 7,
    "Channels": 4,
    "Firmware": "V8.1.2"
  },
  "Channels": [
    {"ID": 0, "Mask": "0001", "Name": "Camera 1"},
    {"ID": 1, "Mask": "0002", "Name": "Camera 2"},
    {"ID": 2, "Mask": "0004", "Name": "Camera 3"},
    {"ID": 3, "Mask": "0008", "Name": "Camera 4"}
  ],
  "Recording": true,
  "Uptime": 86400
}
```

**curl example:**
```bash
curl --digest -u admin:000000 -b CMSID=<id> http://192.168.1.100:7000/status.cgi
```

---

### 4.2 GET /monitor.cgi — Live Stream

Returns a continuous stream in the IMF format (proprietary).

**Parameters:**

| Param | Type | Description |
|---|---|---|
| `channel` | hex mask | Channel, e.g. `0001` |
| `stream` | int | `0` = main (high resolution), `1` = sub (low) |

**Response:** an endless `application/octet-stream` with IMF frames.

**curl example:**
```bash
curl --digest -u admin:000000 -b CMSID=<id> \
  "http://192.168.1.100:7000/monitor.cgi?channel=0001&stream=0" \
  -o live_ch0.imf
```

---

### 4.3 GET /playback.cgi — Playback & Search

#### Searching recordings (action=search)

**Parameters:**

| Param | Type | Description |
|---|---|---|
| `action` | string | `search` |
| `channel` | hex mask | Channel |
| `start` | unix timestamp | Start of the range |
| `end` | unix timestamp | End of the range |

**Response:** JSON array of recordings
```json
[
  {
    "Channel": 0,
    "Start": "2026-03-25T10:00:00Z",
    "End": "2026-03-25T11:00:00Z",
    "Size": 52428800,
    "FileIndex": 142
  }
]
```

#### Playback (action=play)

**Parameters:**

| Param | Type | Description |
|---|---|---|
| `action` | string | `play` |
| `channel` | hex mask | Channel |
| `start` | unix timestamp | Start |
| `end` | unix timestamp | End |

**Response:** an IMF stream (same as /monitor.cgi).

**curl example:**
```bash
# Search
curl --digest -u admin:000000 -b CMSID=<id> \
  "http://192.168.1.100:7000/playback.cgi?action=search&channel=0001&start=1711353600&end=1711440000"

# Playback
curl --digest -u admin:000000 -b CMSID=<id> \
  "http://192.168.1.100:7000/playback.cgi?action=play&channel=0001&start=1711353600&end=1711440000" \
  -o playback.imf
```

---

### 4.4 GET /download.cgi — Download

Downloads a recording as a file.

**Parameters:**

| Param | Type | Description |
|---|---|---|
| `channel` | hex mask | Channel |
| `start` | unix timestamp | Start |
| `end` | unix timestamp | End |

**Response:** `application/octet-stream` with `Content-Length`.

**curl example:**
```bash
curl --digest -u admin:000000 -b CMSID=<id> \
  "http://192.168.1.100:7000/download.cgi?channel=0001&start=1711353600&end=1711440000" \
  -o recording.imf
```

---

### 4.5 GET /ptz.cgi — PTZ Control

Control of a pan-tilt-zoom camera.

**Parameters:**

| Param | Type | Description |
|---|---|---|
| `channel` | hex mask | Channel |
| `command` | string | Command (see table) |
| `speed` | int | Speed 1-10 (for movement) |
| `preset` | int | Preset number (for preset_set/preset_go) |

**Commands:**

| Command | Description |
|---|---|
| `up` | Up |
| `down` | Down |
| `left` | Left |
| `right` | Right |
| `zoom_in` | Zoom in |
| `zoom_out` | Zoom out |
| `stop` | Stop movement |
| `preset_set` | Save the current position as a preset |
| `preset_go` | Go to a preset |

**Interaction model:** a direction command is sent and the camera keeps moving until `stop` arrives.

**curl example:**
```bash
# Start moving right
curl --digest -u admin:000000 -b CMSID=<id> \
  "http://192.168.1.100:7000/ptz.cgi?channel=0001&command=right&speed=5"

# Stop
curl --digest -u admin:000000 -b CMSID=<id> \
  "http://192.168.1.100:7000/ptz.cgi?channel=0001&command=stop&speed=0"

# Go to preset 1
curl --digest -u admin:000000 -b CMSID=<id> \
  "http://192.168.1.100:7000/ptz.cgi?channel=0001&command=preset_go&preset=1"
```

---

## 5. iCATCH Media Format (IMF)

A proprietary binary container wrapping H.264/HEVC NAL units and audio.

### 5.1 Stream structure

```
[IMF Header][Payload][IMF Header][Payload][IMF Header][Payload]...
```

The stream is a sequence of frames with no global file header.

### 5.2 Frame header (14 bytes)

```
Offset  Size    Type        Description
------  ----    ----        -----------
0x00    4       byte[4]     Magic: 0x49 0x4D 0x46 0x00 ("IMF\0")
0x04    1       uint8       FrameType:
                              0x01 = Video (H.264/HEVC NAL unit)
                              0x02 = Audio (PCM/G.711)
                              0x03 = Event (motion, alarm, etc.)
0x05    1       uint8       Channel: channel number (0-based)
0x06    4       uint32 LE   Size: payload size in bytes
0x0A    4       uint32 LE   Timestamp: milliseconds since the start of the recording
```

### 5.3 Detection

Magic bytes: `49 4D 46 00`

```go
func DetectIMF(data []byte) bool {
    return len(data) >= 4 &&
        data[0] == 0x49 && data[1] == 0x4D &&
        data[2] == 0x46 && data[3] == 0x00
}
```

### 5.4 Video payload

- Contains raw H.264 (or HEVC) NAL units
- Starts with the NAL start code `00 00 00 01` or `00 00 01`
- I-frame / P-frame is determined by the NAL unit type
- For playback: extract the NAL units → wrap in MPEG-TS or MP4

### 5.5 Audio payload

- PCM or G.711 (mu-law / a-law)
- Sample rate: 8000 Hz (typical for a DVR)
- Mono

### 5.6 Event payload

- Structured event data (motion detection, alarm input)
- Format: binary, TBD (needs further reverse engineering)

### 5.7 ffmpeg pipeline (from raw IMF)

```bash
# Extract H.264 from IMF and convert to MP4:
nssdvr-imf-extract input.imf | ffmpeg -f h264 -i - -c copy output.mp4

# Or directly via a pipe:
curl ... "http://.../monitor.cgi?channel=0001&stream=0" | \
  nssdvr-imf-extract - | \
  ffmpeg -f h264 -i - -c copy -f mpegts - | \
  vlc -
```

---

## 6. Device (reference)

| Parameter | Value |
|---|---|
| Model | NSS NSD5000AHD-H |
| Platform | Raysharp PDR-M800 |
| Serial | SN0000001 |
| Vendor ID | 7 |
| Channels | 4 |
| IP (example) | 192.168.1.100 |
| Port | 7000 |
| Video codec | H.264 (AHD channels) |
| Main resolution | 1080p / 720p |
| Sub resolution | CIF / QCIF |

---

## 7. Client workflow

```
1. GET /status.cgi                → 401 Unauthorized
                                     WWW-Authenticate: Digest realm=..., nonce=...

2. GET /status.cgi                → 200 OK + Set-Cookie: CMSID=abc123
   Authorization: Digest ...         (JSON status body)

3. GET /monitor.cgi?channel=0001  → 200 OK (infinite IMF stream)
   Cookie: CMSID=abc123

4. Parse IMF frames:
   - Read 14-byte header
   - Read payload (header.Size bytes)
   - If FrameType == 0x01: extract H.264 NAL → display/transcode
   - If FrameType == 0x02: extract audio → play
   - Repeat
```

---

## 8. Known quirks

- **CMSID is mandatory.** Without the cookie you get 401 even with a valid Digest.
- **One CMSID per session.** A new login invalidates the previous one.
- **Channel mask, not ID.** Always 4 hex characters. `0001` = channel 0, not `1`.
- **PTZ is a continuous model.** The camera moves until `stop`. There is no "move by N degrees".
- **Response timeout.** The device may not respond for up to 10 s while booting.
- **IMF is not self-contained.** Without parsing it is binary garbage. VLC will not open it directly.
- **No HTTPS.** All traffic (including the Digest passwords) goes over HTTP.
- **At most 2-3 simultaneous streams.** The device limits parallel connections.

## 9. Verified on the device (2026-12-30)

Owner-approved tests on the real NSD5004AHD-H (no HDD, 3 cameras, Dual stream mode).
Before every write a config backup and a snapshot of all 8 menus were taken; after it,
the menus were re-read and diffed. Raw logs are kept locally, outside the repo.

### 9.1 Read-only

| Check | Result |
|---|---|
| Menus `record network display device camera system disk backup` | all read; 187 / 1249 / 55 / 380 / 277 / 124 / 0 / 19 values. `disk` is empty without an HDD |
| `GET /pdr_config.dat` | 343 521 bytes |
| `monitor.cgi … StreamType=SUB`, mask 0007 | 352×240, 7 fps, ~0.33 Mbit/s per camera |
| `monitor.cgi … StreamType=MAIN`, mask 0007 | 1920×1080, 7 fps, ~1.6 Mbit/s per camera |
| MAIN and SUB open **at the same time**, 3 minutes | both stable, no stall > 2 s, equal frame counts. Per-camera quality (mixed MAIN/SUB tiles) is supported |
| `status.cgi` | sometimes 5–9 s (once > 10 s) for the first request after a pause, then ~0.3 s |

Both streams run at the recording fps of the cameras (7 fps here).

### 9.2 Verified writes

| # | Write | Reply | Diff after |
|---|---|---|---|
| 1 | no-op: `record general.pre_record_time=5`, `camera channel_00.brightness=50`, `system time.ntp_sync=false`, `record mode_00.channel_00.normal_use=false` | 200, empty body | 0 settings changed (nested dotted paths work) |
| 2 | `camera channel_03.title` CAM 4 → TEST → CAM 4; `record mode_00.channel_03.normal_fps` off → 1 fps → off | 200; read-back showed TEST / 1 fps | 0 settings changed. Repeated with the Go client (`url.QueryEscape`, space as `+`): same |
| 3a | `POST /control.cgi` `Cmd=RecordStart` without HDD | **200 `RecordStart Commnad Process Success`** (sic), but `Cmd=State` stays `NormalRecord: OFF` | 0 settings changed |
| 3b | `Cmd=RecordStop` while not recording | **304 Not Modified**, empty body | — |
| 4 | `system time.date=YYYY/MM/DD&time.time=hh:mm:ss` (DVR's local time) | 200 | DVR clock from +176 s to within 1 s (the DVR reports whole seconds); nothing else changed |

`%2F` and `%3A` in values are decoded correctly (the Go client sends them encoded).

### 9.3 Setup lock: "Current OSD Setup Entered"

Right after test 3, **every** store was refused:

```
HTTP/1.1 406 Not Acceptable
Current OSD Setup Entered
```

It lasted over 5 minutes, with no monitor attached to the DVR (nobody in its on-screen menu),
and was cleared by a power cycle. Most likely cause: `RecordStart` without an HDD (the DVR
probably opens an on-screen notice that nobody can close). Not reproduced on purpose.

Consequences in the software:
- a store answered with this body (any status) is `ErrRecording`;
- the web UI refuses "Start recording" while the DVR reports no hard disk;
- a refused save, clock sync or restore is classified by asking the DVR whether it is
  recording: recording → "recording" (save offers stop/save/restart); not recording →
  "setup locked" (restart the DVR); state unreadable → error, never the restart advice;
- a Start the DVR answers 200 to but does not act on (recording stays OFF) is an error.

The wording of the refusal **while recording** is still unverified (needs an HDD).

### 9.4 Clock and time zone

The DVR keeps local wall-clock time in its configured zone (`system time.time_zone_data`,
e.g. `GMT+01:00 (Standard)`), which need not be the zone of the computer running the
software. Clock sync therefore sends the current time read in the DVR's zone.
The zone list has fixed `(Standard)` zones and daylight-saving ones (`European DST`,
`US DST`, ...). Only `(Standard)` zones are synced; for a DST zone clock sync is refused
(set the clock on the DVR), because the switch-over rules are not known to the software.
