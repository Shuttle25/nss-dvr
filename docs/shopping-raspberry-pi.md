# Shopping list: onsite box (Raspberry Pi)

Purpose: sits next to the DVR. Its Ethernet port connects to the DVR, a USB modem gives it internet,
and it serves live view and recordings to you remotely. It does **no** video re-encoding
(the video is passed through), so a Pi 5 is more than enough.

## Must buy

| # | Item | Exact model / what to look for | Notes |
|---|---|---|---|
| 1 | **Raspberry Pi 5, 4 GB** | "Raspberry Pi 5 4GB" (SC1112) | 2 GB would work; 4 GB gives headroom. 8 GB is not needed. |
| 2 | **Official power supply 27 W** | "Raspberry Pi 27W USB-C Power Supply" (5.1 V 5 A) | With a weaker PSU, the Pi 5 limits USB current to 600 mA, which is not enough for a modem. |
| 3 | **Active Cooler** | "Raspberry Pi Active Cooler" (official, for Pi 5) | Runs 24/7, often in a closed cabinet. Without a cooler the Pi 5 slows itself down. |
| 4 | **Case** that fits the cooler | Official "Raspberry Pi 5 Case" (has its own fan; then item 3 is optional), **or** any Pi 5 case with Active Cooler clearance | If you buy the official case, its fan is enough and you can skip item 3. |
| 5 | **microSD 64 GB, high endurance** | Samsung PRO Endurance 64 GB, or SanDisk High Endurance 64 GB | Holds the system and logs. "Endurance" types survive 24/7 writes. |
| 6 | **LAN cable, 0.5–1 m** | Cat5e/Cat6 | Pi ↔ DVR, direct connection. |
| 7 | **USB LTE modem** | Must work with Linux. Best: a **HiLink** type (shows up as a network card), e.g. Huawei E3372h-320. Check that the model supports your carrier's bands. | **Send me the exact model before buying.** I'll check Linux support. |
| 8 | **Data SIM** | A plan with enough upload | Occasional live checks: ~1.5 GB per camera per hour of watching. Reviewing recordings uses about the same. |

## Optional

| Item | When useful |
|---|---|
| USB 3 SSD 256–512 GB (e.g. Samsung T7) | Only if the Pi should also keep its own copies of recordings (backup if the DVR disk dies). |
| RTC battery for Pi 5 (official, ML-2020 lithium) | Keeps the clock right after a power cut before the modem connects. Nice to have. |
| Short USB extension cable (USB-A, 20–50 cm) | Moves the modem away from the Pi for better signal and less heat. |
| Small UPS / power bank with pass-through | Keeps the box up through short power cuts. |

## Not needed
- HATs and add-on boards: **none required.** The Pi 5 already has Ethernet (for the DVR), USB 3 (for the modem/SSD) and WiFi.
- Monitor, keyboard: setup is done over the network.
- Pi 4 vs Pi 5: either works. The Pi 4's only advantage is a hardware video encoder, and we don't need it.
