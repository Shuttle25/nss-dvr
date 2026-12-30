# Shopping list: HDD for the DVR (NSS NSD5000AHD-H, 4ch, "H.264 FHD Pro 4CH")

## What the DVR takes
- **1 × internal 3.5" SATA HDD** (4ch model). There is also eSATA ×1 and USB ×1 for external storage or backup. (NSS manual v1.0, spec table)
- The series ships with 2 TB as standard. Sellers list the 4ch model as expandable up to **8 TB**.
  Our unit runs older firmware (AD51A … R7720) and the manual gives no maximum. **4 TB is the safe choice.**
- The DVR formats the disk itself: menu → Disk → "録画ディスクに指定" (set as recording disk). No PC needed.
- Overwrite when full is ON by default (oldest recordings are deleted first). You can also set auto-delete after 12 h … 30 days.

## Recommended disk

| Choice | Model | Why |
|---|---|---|
| **Best pick** | **WD Purple 4 TB — WD43PURZ** (or WD40PURZ) | Built for DVRs (24/7 writing, many streams, 3-year warranty). Installers report the fewest problems. |
| Equal alternative | **Seagate SkyHawk 4 TB — ST4000VX016** | Same class, often a bit cheaper. Includes data-recovery service on some versions. |
| Budget | Toshiba S300 4 TB (HDWT840UZSVA) | Works, but the 4 TB version is reportedly SMR (slower rewrites). Fine for a single-disk DVR, but last choice. |

**Avoid:** desktop "Blue/Barracuda" drives (not rated for 24/7 recording), 2.5" laptop drives, SSDs (unnecessary and wear out),
and anything above 8 TB (this DVR is unlikely to support it).
"WD Purple **Pro**" is overkill (it's meant for 16-channel NVRs).

Rough prices from US trackers (Dec 2026): about $80–155 for 4 TB, varying widely. Check local price trackers.

## How long it records (3 cameras, 1080p, measured bitrate ~3.4 Mbit/s per camera)

| Disk | Continuous 24/7 | Motion-only (rough, quiet site ~10–20% activity) |
|---|---|---|
| 2 TB | ~18 days | 3–6 months |
| **4 TB** | **~36 days** | 6+ months |
| 8 TB | ~72 days | a year+ |

The DVR also lets you lower recording quality (4 levels) and frame rate per camera, which stretches these numbers further.

## Recommended DVR recording setup (after install)
- Mode: **continuous + motion events** together. The manual says normal and event recording can run at the same time.
  During motion it switches to event quality, and events are searchable in the event list.
- Pre-record: 5 s (the maximum). Post-record: 30–60 s.
- Overwrite: ON.
- Also fix the DVR clock: it runs about 3 minutes fast.

## Also check when installing
- Power the DVR off and unplug it. Inside should be a SATA data cable and a SATA power cable, plus screws for the bay.
  If either cable is missing, buy a standard SATA data cable (and screws: 6-32 UNC for 3.5" drives).
- After formatting, the DVR's status should change to `HardDiskOK: YES`. Our viewer shows this, and so does `./nssdvr status`.
