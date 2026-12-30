# Per-camera quality (mixed Low/High on one page) — plan

**Question (owner, 2026-12-25):** can one page show camera 1 Low, camera 2 High, camera 3 Low?
**Answer:** yes. The server already supports it; only the UI is missing.

## Why it already works server-side
- Each tile opens its own `/stream?ch=N&q=main|sub`.
- `cmd/nssdvr-web/live.go` keeps two independent hubs ("main", "sub"); each holds one DVR `monitor.cgi`
  connection for all connected cameras and fans frames out per channel/quality.
- The UI already mixes today: the enlarged camera is forced to High (`effectiveQ` in `web/js/live.js`).

## Cost
- Mixed qualities = both DVR connections open: High ≈ 3 × 3.4 Mbit/s + Low ≈ 3 × 0.26 Mbit/s on the DVR↔box LAN (fine).
- Box → browser carries only what is shown, e.g. Low/High/Low ≈ 4 Mbit/s instead of ≈ 10 for all High (matters on LTE).
- **Unverified:** that the DVR accepts concurrent MAIN + SUB connections for a long time → Task 13.

## Steps
1. `web/js/live.js`: per-tile L/H toggle (clickable HIGH/LOW badge); `localStorage` key per channel
   (`quality.ch<N>`); toolbar Low/High + keys L/H = "set all", shows "Mixed" when they differ;
   enlarged camera stays High; remote default all Low (`defaultQuality(info)`).
2. Go test (no server change): concurrent `/stream?ch=0&q=main` and `/stream?ch=1&q=sub` against the fake DVR both deliver frames.
3. Optional, only if the DVR struggles: the main hub streams only channels with High viewers
   (mask change ⇒ reconnect ⇒ ~1 s gap for the other High tiles).
4. Task 13 addition: High + Low streams together for 10 min — no "connection capacity full", no dropped frames, DVR load.

Size: one small task (step 1 + 2), reviewable before the owner reconnects.
