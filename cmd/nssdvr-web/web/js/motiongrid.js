// Motion detection area editor: an 8x8 overlay on a Low live snapshot.
// Each motion_areaN row of a camera is a hex string; row N = grid row N.
import { createTile, readFrames } from "./player.js";

export const COLS = 8, ROWS = 8;

// VERIFY ON DEVICE (Task 13): bit order and the meaning of the 8 hex digits are
// unknown. Assumed: the 8 cells are the lowest 8 bits of the value, MSB on the left.
export function rowToCells(hex) {
  const v = parseInt(String(hex || "0"), 16);
  const low = Number.isNaN(v) ? 0 : v & 0xff;
  return Array.from({ length: COLS }, (_, i) => ((low >> (COLS - 1 - i)) & 1) === 1);
}

// Inverse of rowToCells. `orig` (optional) is the row's previous hex; its upper
// 24 bits are kept, since we do not know what they mean.
export function cellsToRow(cells, orig = "") {
  let low = 0;
  for (let i = 0; i < COLS; i++) if (cells[i]) low |= 1 << (COLS - 1 - i);
  const o = parseInt(String(orig || "0"), 16);
  const hi = Number.isNaN(o) ? 0 : (o >>> 8) << 8;
  return (((hi | low) >>> 0).toString(16)).padStart(8, "0");
}

// gridTemplate turns the DVR's cell proportions (system.motion_grid_ratio_x/_y,
// e.g. "4,6,6,6,6,6,6,4": the outer cells are narrower) into a CSS grid track
// list. Anything but n positive numbers gives n equal tracks.
export function gridTemplate(ratio, n) {
  const parts = String(ratio ?? "").split(",").map(x => x.trim());
  const ok = parts.length === n && parts.every(x => /^\d+(\.\d+)?$/.test(x) && Number(x) > 0);
  return ok ? parts.map(x => `${Number(x)}fr`).join(" ") : `repeat(${n}, 1fr)`;
}

// mountMotionGrid(el, {ch, section, paths}) -> cleanup
// paths: the 8 motion_areaN paths (index = grid row); section: the settings
// Section whose fields for those paths already exist (hidden), so the normal
// save pipeline sends only changed rows.
export function mountMotionGrid(el, { ch, section, paths }) {
  el.replaceChildren();
  const btn = document.createElement("button");
  btn.textContent = "Edit motion area";
  const box = document.createElement("div");
  box.className = "mg-box";
  box.style.display = "none";
  el.append(btn, box);
  let open = null;   // {abort, tile, timer}

  const input = r => section.fields.get(paths[r])?.input;
  const writable = () => paths.every(p => { const f = section.fields.get(p); return f && !f.input.disabled; });

  function close() {
    if (!open) return;
    clearInterval(open.timer);
    open.abort.abort();
    open.tile.destroy();
    open = null;
    box.replaceChildren();
    box.style.display = "none";
    btn.textContent = "Edit motion area";
  }
  function openIt() {
    box.style.display = "";
    btn.textContent = "Close motion area";
    const stage = document.createElement("div");
    stage.className = "mg-stage";
    const tile = createTile(stage, { label: "" });
    tile.el.style.cursor = "default";
    const over = document.createElement("div");
    over.className = "mg-over";
    const vals = section.data?.values || {};   // the DVR's real cell proportions
    over.style.gridTemplateColumns = gridTemplate(vals["system.motion_grid_ratio_x"], COLS);
    over.style.gridTemplateRows = gridTemplate(vals["system.motion_grid_ratio_y"], ROWS);
    const cells = [];
    for (let r = 0; r < ROWS; r++) for (let c = 0; c < COLS; c++) {
      const d = document.createElement("div");
      d.className = "mg-cell";
      d.dataset.r = r; d.dataset.c = c;
      over.append(d); cells.push(d);
    }
    stage.append(over);
    const hint = document.createElement("div");
    hint.className = "muted";
    box.append(stage, hint);

    const redraw = () => {
      const ok = writable();
      hint.textContent = ok ? "Click or drag cells to toggle the motion area (Save below to apply)."
        : "Read-only: change on site.";
      for (let r = 0; r < ROWS; r++) {
        const cs = rowToCells(input(r)?.value);
        for (let c = 0; c < COLS; c++) cells[r * COLS + c].classList.toggle("on", cs[c]);
      }
    };
    const setCell = (r, c, v) => {
      const inp = input(r);
      if (!inp || inp.disabled) return;
      const cs = rowToCells(inp.value);
      if (cs[c] === v) return;
      cs[c] = v;
      inp.value = cellsToRow(cs, inp.value);
      redraw();
    };
    let paint = null;
    over.onpointerdown = e => {
      const d = e.target.closest(".mg-cell");
      if (!d) return;
      e.preventDefault();
      paint = !d.classList.contains("on");
      setCell(+d.dataset.r, +d.dataset.c, paint);
    };
    over.onpointerover = e => {
      const d = e.target.closest(".mg-cell");
      if (d && paint !== null && e.buttons) setCell(+d.dataset.r, +d.dataset.c, paint);
    };
    const up = () => { paint = null; };
    document.addEventListener("pointerup", up);

    const abort = new AbortController();
    open = { abort, tile, timer: setInterval(redraw, 1000) };
    const cleanupUp = () => document.removeEventListener("pointerup", up);
    abort.signal.addEventListener("abort", cleanupUp);
    redraw();
    (async () => {   // Low live stream of this channel; the canvas is the snapshot
      while (!abort.signal.aborted) {
        try {
          const resp = await fetch(`/stream?ch=${ch}&q=sub`, { cache: "no-store", signal: abort.signal });
          if (resp.status === 401) { location.href = "/login.html"; return; }
          if (!resp.ok) throw new Error(`HTTP ${resp.status}`);
          await readFrames(resp, (key, ts, data) => tile.feed(key, ts, data));
        } catch (e) {
          if (abort.signal.aborted) return;
          tile.reset();
          tile.msg.style.display = "flex";
          tile.msg.textContent = `no video (${e.message})`;
        }
        await new Promise(r => setTimeout(r, 1500));
      }
    })();
  }
  btn.onclick = () => (open ? close() : openIt());
  return close;
}
