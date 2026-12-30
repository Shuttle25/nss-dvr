# Onsite box: recording + remote access — capability notes (2026-12-25)

Measured on the real DVR (see protocol.md, verified section):

| | per camera | 3 cameras |
|---|---|---|
| Bitrate (1080p H.264, 15 fps) | ~425 KB/s = 3.4 Mbit/s | ~10 Mbit/s |
| Storage | ~1.5 GB/h | ~4.6 GB/h = ~110 GB/day |

- About 80% of the bitrate is I-frames (~120 KB every 5 frames). Sending only keyframes saves almost nothing.
- `stream=1` returns the same 1080p stream. No low-res substream has been found yet.
- The DVR has no HDD (`HardDiskOK: NO`), so any recording has to happen on the onsite box.

## Can a small PC do it?
- **Recording** = copy H.264 into MP4 segments, with no decoding. CPU load is close to zero, like nssdvr-web (3% on the laptop).
  Any Raspberry Pi 3/4/5 or Zero 2 W can handle it. Storage is the real limit: use a USB SSD, not an SD card or USB stick.
  - 256 GB ≈ 2 days continuous, 1 TB ≈ 9 days. Motion-only recording would cut this a lot.
- **Network**: the Pi's ethernet port goes to the DVR (same static setup as the laptop), and the USB modem provides internet.
- **Remote live over a USB LTE modem**: the full rate of 10 Mbit/s up, 24/7, is unrealistic: uplink is typically 2–20 Mbit/s, and data plans are capped.
  At ~1.5 GB/h per camera, on-demand viewing works, but always-on streaming does not. Lower-bitrate remote viewing would need
  re-encoding. A Pi 4 has a hardware H.264 encoder; a Pi 5 does not, but its CPU can encode 1080p30 in software (RPi white paper).
  A downscaled remote view (3×640×360) is lighter than that, so a Pi 5 is enough. Correction: the earlier "too heavy" claim was overstated.
  The cheap alternative is periodic JPEG snapshots.
- **Mobile networks are usually behind CGNAT**: nothing can connect *in*. The box has to dial *out*.
  That points to a Cloudflare Tunnel, Tailscale, or WireGuard to your own VPS.
- **WebCodecs needs HTTPS** when the page is opened from anywhere other than localhost. That is fine with Cloudflare (HTTPS) and with Tailscale (`tailscale serve` provides certificates).
  A plain http://VPN-IP would not decode.
- Cloudflare's terms restrict bulk video through their proxy. Occasional personal viewing is generally fine,
  but they are a grey area for continuous streaming.

## Decisions / answers (2026-12-25)
- The box may connect out (no restrictions).
- **DVR recording**: the NSD5000AHD-H series takes an internal SATA HDD. The 4ch model ships with 2 TB and takes up to 8 TB.
  Recording modes: normal / schedule / motion / alarm. Motion recording is off by default; sensitivity is 1–20 and the detection area is configurable (NSS manual v3.0).
  Our unit's firmware is older (Server: PDR-M800/1.0), so check its menu before relying on these details.
  - Sizing at ~110 GB/day continuous for 3 cameras: 2 TB ≈ 18 days, 4 TB ≈ 36 days. Motion-only recording stretches this a lot. Use a surveillance HDD (WD Purple / Seagate SkyHawk).
- **Playback from the DVR HDD in our software**: not verified. /playback.cgi has to be reverse-engineered once a disk with recordings exists.
  It most likely uses the same PDVR/H26P format. Playback on the DVR's own monitor output works in any case.
- **Box**: Raspberry Pi 5 4GB is recommended; a Pi 4 4GB is also fully sufficient.
  - Bill of materials: Pi 5 4GB, official 27 W USB-C PSU, Active Cooler, case, 64 GB high-endurance microSD,
    short ethernet cable (Pi↔DVR). The USB modem must be Linux-compatible; a HiLink (USB-ethernet mode) modem is best.
    Optional: a USB3 SSD for off-DVR copies, and an RTC battery.

## Usage (user, 2026-12-25)
- Remote: **open occasionally to check that everything is fine**. Mostly **going back through recordings later**.
  → Live view on demand is enough; remote playback/search of recordings is the main feature.
- Shopping lists: docs/shopping-raspberry-pi.md, docs/shopping-hdd.md.
- Playback/recording API is now known (protocol.md). It can only be verified once an HDD is installed and has recordings.
- The DVR's "Dual" stream mode (menu → Network) should give a low-res SUB stream for viewing over the modem.
