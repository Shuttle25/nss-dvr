# Person and vehicle detection and recognition on the onsite Pi: design (DRAFT for owner review)

Status: draft, 2026-12-30. Nothing built yet. Numbers marked "est." are estimates from public
benchmarks and must be measured on the real Pi (Task P0). Accelerator findings: docs/ai-accelerators.md.

## 1. Intent

The owner is mostly away. They open the system occasionally and mostly review what happened
later. They want the onsite Raspberry Pi to:

- detect **people and cars** on the 3 cameras;
- save a **snapshot with the time and camera** for each detection;
- **recognise** the same car or person again ("this car came 5 times this week"; "unknown person");
- let them browse all of this later, next to the DVR's own recordings.

Success: after a week away, the owner opens one page and sees, by day and camera, who and what
came, with pictures, and can jump to the DVR recording at that moment.

## 2. Goals, non-goals, anti-goals

Goals:
- Detection of person / car (also truck, bus, motorcycle, bicycle) on all 3 cameras, 24/7.
- An event log with snapshots, kept for a configurable period on the Pi's disk.
- Grouping of repeat visitors: faces for people, appearance (and later plates) for vehicles.
- The owner can name a group ("our car", "postman"); later events show that name.
- Works on a Pi 5 **with or without** the AI HAT+. Same features; the HAT gives better accuracy
  at a distance and leaves the processor free.

Non-goals (for now):
- Push notifications (possible later; the data model allows it).
- Recording video on the Pi (the DVR records; decided earlier).
- Any cloud AI service. Everything runs on the Pi.

Anti-goals (a failure even if it "works"):
- Hundreds of snapshots of one parked car or a tree in the wind.
- The Pi overheating or the live view stuttering because detection takes all the processor.
- Camera images leaving the Pi except to the owner's own logged-in browser.
- The developer (Claude) seeing real camera images: real-camera checks are done by the owner.

## 3. Constraints (from the project)

- DVR streams (verified 2026-12-30): SUB 352×240 at 7 fps (~0.33 Mbit/s per camera), MAIN
  1920×1080 at 7 fps (~1.6 Mbit/s per camera), both at once, stable.
- `nssdvr-web` already holds one DVR connection per stream type and fans frames out
  (`/stream?ch=N&q=main|sub`, wire format in docs/protocol.md).
- The DVR has an RTSP server, currently **off** (`rtsp_server: false`). Turning it on is a
  network setting (local-only change); not needed for the recommended approach.
- Pi 5 4 GB (shopping list). No hardware H.264 decoder on the Pi 5: decoding is software.
- License is now **AGPL-3.0-or-later**, so Ultralytics YOLO models may be used. Other model
  licenses still matter (see §6.4).
- Local number plates may use non-Latin characters as well as digits; no good open model
  reads every regional format out of the box (§6.3).
- Snapshots must live on a **USB SSD**, not the microSD (endurance). The AI HAT+ uses the Pi 5's
  PCIe slot, so the SSD connects over USB 3.

## 4. Approaches

**A. Own detector service next to nssdvr-web (recommended).** A separate process on the Pi
reads frames from nssdvr-web's local stream endpoint, runs the models, and writes events to a
small database plus JPEG files. nssdvr-web gains an "Events" tab and a "People and cars" tab.
- Pros: one app and one login, the remote/Cloudflare setup already works, full control over the
  "no flood" rules and the UI, DVR stays the recorder, no DVR settings change.
- Cons: the most work; face/vehicle grouping has to be built by us.

**B. Frigate (existing open-source NVR) fed by the DVR.** Turn on the DVR's RTSP server (or
re-stream from nssdvr-web) and run Frigate on the Pi in Docker. Frigate already does detection
(supports the Hailo HAT), face recognition and plate reading, with its own UI.
- Pros: least code; mature.
- Cons: a second, heavier app with its own UI and login; built around recording on the Pi (we
  chose "the DVR records"); needs a DVR network-setting change; its plate reader still does not
  handle every regional plate format well; less control over what is kept and shown. A good fallback if A
  stalls.

**C. Only the DVR's own motion events, no AI.** Rejected: cannot tell a person from a car or a
shadow, which is the whole point.

## 5. Design (approach A)

### 5.1 Pipeline per camera

```
SUB stream (352x240, 7 fps) --decode--> detector (person/vehicle)
                                            |  found something
                                            v
MAIN stream: keep packets since the last keyframe in memory (no constant decoding)
        --decode only the needed frame--> full-HD snapshot + crops
                                            |
                         person crop -> face detector -> face embedding -> match/group
                         vehicle crop -> appearance embedding (+ plate, later) -> match/group
                                            v
                                   events DB + JPEGs on SSD
```

- Detection runs on the **SUB** stream: it is already the right size for a fast model, so decoding
  and detection stay cheap.
- **MAIN is not decoded all the time** (three full-HD software decodes would take a big share of
  the processor). The service keeps MAIN packets since the last keyframe, and decodes only when an
  event needs a snapshot or a face/plate crop. (MAIN keyframe interval must be checked; P0.)
- Faces and plates need MAIN: at 352×240 a face is a few pixels.

### 5.2 Rate and "no flood" rules (my calls, adjustable)

- Base rate: 2 checks per camera per second. While something is present: up to the full 7 fps for
  that camera if the processor allows (lower on CPU-only).
- **Tracking:** detections are linked frame to frame into one "track" (simple IoU tracker), so
  one person walking through is **one event**, not 20.
- Per event: a snapshot at first sight, the best one (largest/clearest), and the last one. A
  stationary object (parked car) gets one event and then at most one snapshot per 10 minutes.
- Minimum confidence and minimum size per camera, plus an optional **detection zone** per camera
  (reuse the motion-area grid idea), so the road behind a fence can be ignored.

### 5.3 Recognition

**People: faces.**
- Face detector on the person crop from MAIN; face embedding; compare with known groups.
- New faces form "unknown #N" groups; the owner can name, merge or delete groups.
- Faces only work when the person is near and facing the camera. Otherwise the event stays
  "person, not recognised". Same-day re-identification by clothing (person re-ID model) is a
  possible later step.
- **Per-camera switch for face recognition**, default on only for cameras looking at the owner's
  own property, off for a camera facing a public street (passers-by; see §7).

**Vehicles: appearance first, plates later.**
- Stage 1: vehicle type and colour plus an appearance embedding (vehicle re-ID model); groups of
  "the same-looking car". Good for "our car" vs "not our car"; it can confuse two identical white
  vans.
- Stage 2 (experiment): read the plate. A first realistic target is the large 4-digit serial
  number, which is enough to tell cars apart in practice; full plate reading (region names,
  class codes, non-Latin characters) needs a model trained on the local plate format, which we would have to
  fine-tune. Whether plates are even readable depends on distance and angle: the owner checks
  real snapshots first.

### 5.4 Storage

- SQLite: events (time, camera, class, confidence, track box, group id, snapshot paths),
  groups (name, kind, embeddings sample).
- JPEGs on the USB SSD under the data dir. A full-HD snapshot is ~200–300 KB (est.); 500 events
  a day with 3 images each ≈ 0.3–0.5 GB/day.
- Retention: delete events older than N days (default 30) or when over a size cap (default
  50 GB), oldest first. Named groups are kept.

### 5.5 Web UI (nssdvr-web)

- **Events tab:** day picker, camera and type filters, a timeline with marks, thumbnail grid.
  Click → full snapshot with boxes, the group name, and "Play DVR recording at this time"
  (uses existing playback; needs the HDD).
- **People and cars tab:** groups with a few thumbnails, counts and last seen; rename, merge,
  delete; "forget this person" removes their face data.
- Live view: optional boxes over the tiles (later).
- Remote (Cloudflare) users see events; deleting/renaming groups follows the existing rights
  model (my call: allowed remotely, it does not touch the DVR).

```
Events  [< 2026-12-30 >]  Camera: [all v]  Type: [person] [car]
 00 ....|....|..x.|....|.xx.|....|....|x...|.... 24
 [img] 08:14 cam 1  person  "postman"
 [img] 08:40 cam 2  car     "our car"
 [img] 13:02 cam 3  car     unknown #4 (seen 3 times this week)
```

### 5.6 Components and technology (my calls)

- **Detector service**: Python (the AI runtimes, NCNN and Hailo's, are Python/C++; Go bindings are
  poor). Decodes with PyAV (FFmpeg). Separate systemd unit `nssdvr-detect`, installed but not
  enabled, like the others.
- Talks to nssdvr-web over localhost only: reads `/stream`, writes events to the shared SQLite
  (or posts to a local-only API; builder's choice).
- Model backends behind one interface: `cpu` (NCNN, or ONNX Runtime on the laptop for
  development) and `hailo`. Chosen in config; `auto` uses Hailo when present.

## 6. Models

### 6.1 Without the HAT (CPU, NCNN)

| Job | Model | Est. cost on Pi 5 |
|---|---|---|
| Person/vehicle detection | YOLO26n or YOLO11n, input 320 (matches SUB) | ~20–30 ms each; at 2/s × 3 cameras ≈ 20–30% of the CPU |
| Face detection | YuNet (on person crops only) | a few ms |
| Face embedding | SFace (OpenCV zoo) | ~20–40 ms per face, only on events |
| Vehicle appearance | small re-ID model (OSNet-class) | ~20–40 ms per car, only on events |

Revised estimate: at 320 input (the SUB picture is already 352×240), detection costs about a
quarter of the 640-input figures given earlier, so CPU-only is more comfortable than first stated.
Weak points: small/distant objects and night (infrared, black-and-white) pictures.

### 6.2 With the AI HAT+ (Hailo-8L 13 TOPS)

| Job | Model | Notes |
|---|---|---|
| Detection | YOLOv8s / YOLO11s at 640, from Hailo's model zoo | real-world ~60 fps for v8n reported; s-size still well above our ~21 fps need. Can run on a downscaled MAIN frame for distant objects |
| Faces | SCRFD + ArcFace-MobileFaceNet (Hailo model zoo) | more accurate than SFace |
| Vehicle re-ID | compiled re-ID model if available, else CPU | |

CPU stays mostly free for decoding and the web app. Recommended if buying hardware anyway.

### 6.3 Plates (stage 2, both setups)

Plate detector (small YOLO trained for plates) + an OCR model (e.g. fast-plate-ocr, fine-tuned).
No ready open model for the local plate format was found; plan to start with digits only.

### 6.4 Model licenses

- Ultralytics YOLO (AGPL): fine now that the project is AGPL.
- YuNet, SFace (OpenCV zoo): permissive.
- InsightFace-derived face models (ArcFace, SCRFD weights): **non-commercial research use**.
  Fine for the owner's personal use; the project should not bundle them, only download on
  request with a note. Default face pipeline = permissive models.

## 7. Privacy (owner to decide; not legal advice)

Face data and plate numbers of other people are personal data. Keeping them for a private home
is generally treated differently from a business, but a camera facing a public street records
neighbours and passers-by. Design response: per-camera recognition switches, retention limit,
"forget this group" deletes embeddings and snapshots, nothing leaves the Pi.

## 8. Phases

- **P0 (when the Pi arrives):** benchmark models on the Pi (with/without HAT), measure CPU and
  temperature; check MAIN keyframe interval. Owner-run, numbers only.
- **P1:** detector service (CPU backend), tracker, snapshots, events DB, retention, Events tab.
  Developed on the laptop with the fake DVR fed with public test images/videos containing people
  and cars (no real footage).
- **P2:** Hailo backend.
- **P3:** face recognition and the People and cars tab (naming, merge, forget).
- **P4:** vehicle appearance grouping.
- **P5:** plate reading experiment (after the owner checks plate visibility in real snapshots).

Testing on real cameras: the owner looks at events; the developer sees only counts and timings.

## 9. Open questions for the owner

1. ~~Buy the AI HAT+ now, or start CPU-only?~~ Recommendation 2026-12-30: AI HAT+ 26 TOPS
   (remote site, room for larger models); software keeps a CPU-only fallback. Details in
   docs/ai-accelerators.md.
2. Face recognition on which cameras (suggest: not on a street-facing camera)?
3. Is "same-looking car" enough at first, or is plate reading a must?

## 10. Left to the builder

Tracker details, SQLite schema, how the detector hands events to nssdvr-web, thumbnail sizes,
exact thresholds (to be tuned in P0/P1).
