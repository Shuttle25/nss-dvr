# AI accelerators for the onsite Raspberry Pi

Notes for the person/vehicle detection plan (`docs/design/detection-recognition-design.md`).
Prices are approximate (late 2026); check current prices and availability before buying.
Performance figures are estimates from public benchmarks and must be measured on the real Pi.

## Do I need one?

No. A Raspberry Pi 5 can run a small detector (YOLO11n / YOLO26n, NCNN) on three 352×240
sub-streams at about 2 checks per camera per second for roughly 20–30% of its processor.
An accelerator gives better accuracy at a distance (larger models, or detection on the HD
picture), more checks per second, and leaves the processor free for decoding and the web app.

## Options

| Device | Approx. price | Verdict |
|---|---|---|
| Raspberry Pi AI HAT+ 13 TOPS (Hailo-8L) | ~$70 | Enough for 3 cameras with a small/medium model and face recognition on events |
| **Raspberry Pi AI HAT+ 26 TOPS (Hailo-8)** | ~$110 | **Recommended for a remote site**: room for larger models, HD-frame detection, more cameras |
| Raspberry Pi AI HAT+ 2 (Hailo-10H) | ~$130 | Aimed at generative AI (chat models) on the Pi; no advantage for camera detection, newer and less proven with these tools |
| Google Coral USB Accelerator | ~$60 | Old design, software barely maintained; not for new builds |
| Raspberry Pi AI Camera | ~$70 | A camera with built-in detection; does not help with existing cameras |
| Intel Neural Compute Stick 2 | – | Discontinued |

## 13 vs 26 TOPS

| | 13 TOPS (Hailo-8L) | 26 TOPS (Hailo-8) |
|---|---|---|
| Base need (3 cameras × 7 fps, small model, faces on events) | Enough, with headroom | Plenty |
| Bigger models / detection on the HD picture for distant objects | At lower rates | Comfortable |
| More cameras later | Some | Many more |
| Power and heat | Lower | Somewhat higher (fine with the official 27 W supply) |

Hailo publishes raw chip throughput in its model zoo; real end-to-end rates are lower
(one Pi 5 user measured ~62 fps for YOLOv8n on the Hailo-8L against 182 fps listed). Our need
is about 21 detections per second (3 cameras × 7 fps), so both boards have headroom.

Recommendation: the 26 TOPS when the box sits somewhere that is expensive to revisit; the ~$40
difference buys room for larger models if objects turn out to be small or far away. The 13 TOPS
is technically enough and the software works on either (and without any accelerator).

## Durability and stability

- No wear mechanism: no flash storage on the board; the chip does not degrade with use in any
  practical sense. Heat is the only enemy: keep the Pi's Active Cooler or case fan, give a
  closed cabinet some airflow, and consider a small heatsink on the Hailo chip for 24/7 load.
- The real risk is software: the HailoRT runtime and compiled models (`.hef`) must match
  versions, and system updates have broken setups. Pin versions and do not auto-update them.
- The AI HAT+ uses the Pi 5's only PCIe connector, so an SSD for snapshots connects over USB 3.

## Model choices

| Job | Without accelerator (CPU, NCNN) | With AI HAT+ |
|---|---|---|
| Person/vehicle detection | YOLO26n / YOLO11n at 320 input | YOLO11s / YOLOv8s at 640 (Hailo model zoo) |
| Face detection + embedding | YuNet + SFace (OpenCV zoo, permissive) | SCRFD + ArcFace-MobileFaceNet (Hailo model zoo) |
| Vehicle appearance | small re-ID model (OSNet class) | compiled re-ID model if available, else CPU |

Licenses: Ultralytics YOLO is AGPL (compatible with this project); InsightFace-derived face
weights (ArcFace, SCRFD) are for non-commercial research use, so they are not bundled.

## Sources

- Ultralytics Raspberry Pi guide: https://docs.ultralytics.com/guides/raspberry-pi
- Arm, YOLO26 on Raspberry Pi 5: https://learn.arm.com/learning-paths/embedded-and-microcontrollers/yolo26-arm-runtime/compare-performance/
- Hailo community, real vs listed YOLOv8n rate: https://community.hailo.ai/t/yolov8n-real-performance-didnt-expected-from-hailo-model-zoo-documentation/18904
- Hailo Model Zoo: https://github.com/hailo-ai/hailo_model_zoo
