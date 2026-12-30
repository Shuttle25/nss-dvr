import { createTile, readFrames } from "./player.js";
import { defaultQuality } from "./api.js";
import { QualityPrefs, summarize } from "./quality.js";

const tiles = new Map();     // ch -> tile state
let root = null, grid = null, info = null;
let solo = null;             // ch shown alone, or null for the grid
let active = 0;              // open /stream fetches (for tests)
// Each camera has its own quality (remembered per camera); the toolbar sets all.
const prefs = new QualityPrefs(localStorage, defaultQuality(null, location.hostname));

function effectiveQ(t) { return solo === t.ch ? "main" : prefs.get(t.ch); }   // enlarged camera => High
function applyQuality() {
  const all = summarize([...tiles.keys()].map(ch => prefs.get(ch)));
  root.querySelector("#qLow").classList.toggle("on", all === "sub");
  root.querySelector("#qHigh").classList.toggle("on", all === "main");
  root.querySelector("#qMixed").style.display = all === "mixed" ? "" : "none";
  for (const t of tiles.values()) {
    const pref = prefs.get(t.ch);
    t.qL.classList.toggle("on", pref === "sub");
    t.qH.classList.toggle("on", pref === "main");
    const q = effectiveQ(t);
    if (t.q !== q) { t.q = q; if (t.abort) t.abort.abort(); }   // runStream reconnects with the new quality
  }
}
function setQuality(q) { prefs.setAll([...tiles.keys()], q); applyQuality(); }
function setTileQuality(ch, q) { prefs.set(ch, q); applyQuality(); }

function layout() {
  const visible = [...tiles.values()].filter(t => solo === null || t.ch === solo);
  for (const t of tiles.values()) t.el.classList.toggle("hidden", !visible.includes(t));
  const n = visible.length || 1;
  const cols = Math.ceil(Math.sqrt(n));
  grid.style.gridTemplateColumns = `repeat(${cols}, 1fr)`;
  grid.style.gridTemplateRows = `repeat(${Math.ceil(n / cols)}, 1fr)`;
}
function toggleSolo(ch) { solo = (solo === ch) ? null : ch; layout(); applyQuality(); }
function toggleFullscreen() {
  document.fullscreenElement ? document.exitFullscreen() : document.documentElement.requestFullscreen();
}

function onKey(e) {
  if (e.ctrlKey || e.metaKey || e.altKey) return;
  if (e.target && /^(INPUT|TEXTAREA|SELECT)$/.test(e.target.tagName)) return;
  if (e.key === "Escape" || e.key === "0") { solo = null; layout(); applyQuality(); }
  if (e.key === "l" || e.key === "L") setQuality("sub");
  if (e.key === "h" || e.key === "H") setQuality("main");
  const n = parseInt(e.key, 10);
  const chans = [...tiles.keys()];
  if (n >= 1 && n <= chans.length) toggleSolo(chans[n - 1]);
  if (e.key === "f" || e.key === "F") toggleFullscreen();
}

function makeTile(ch, name) {
  const pt = createTile(grid, { label: name || `CH ${ch + 1}` });
  pt.ch = ch; pt.abort = null; pt.stopped = false;
  pt.el.onclick = () => toggleSolo(ch);
  pt.el.ondblclick = toggleFullscreen;
  // meta = stats text + this camera's L|H switch (built once: onInfo only updates text)
  pt.meta.innerHTML = `<span class="stats"></span><span class="seg tq" title="This camera: Low = little data, High = full detail">` +
    `<button class="tqL">L</button><button class="tqH">H</button></span>`;
  pt.stats = pt.meta.querySelector(".stats");
  pt.qL = pt.meta.querySelector(".tqL");
  pt.qH = pt.meta.querySelector(".tqH");
  for (const [b, q] of [[pt.qL, "sub"], [pt.qH, "main"]]) {
    b.onclick = e => { e.stopPropagation(); setTileQuality(ch, q); };   // not "enlarge"
    b.ondblclick = e => e.stopPropagation();
  }
  pt.q = effectiveQ(pt);
  tiles.set(ch, pt);
  applyQuality();
  runStream(pt);
  return pt;
}

async function runStream(t) {
  while (!t.stopped) {
    try {
      t.abort = new AbortController();
      active++;
      try {
        const resp = await fetch(`/stream?ch=${t.ch}&q=${t.q}`, { cache: "no-store", signal: t.abort.signal });
        if (resp.status === 401) { location.href = "/login.html"; return; }
        if (!resp.ok) throw new Error(`HTTP ${resp.status}`);
        await readFrames(resp, (key, ts, data) => t.feed(key, ts, data));
      } finally { active--; }
      throw new Error("stream closed");
    } catch (e) {
      if (t.stopped) return;
      t.reset();
      if (e.name === "AbortError") continue;      // quality switch: reconnect immediately
      t.msg.style.display = "flex";
      t.msg.textContent = `reconnecting… (${e.message})`;
      await new Promise(r => setTimeout(r, 1500));
    }
  }
}

// onInfo is called by the shell with each /api/info result.
export function onInfo(i) {
  info = i;
  prefs.setDefault(defaultQuality(info, location.hostname));   // remote => Low for cameras not picked
  if (!root) return;
  for (const ch of info.channels || []) {
    const t = tiles.get(ch) || makeTile(ch, (info.names || [])[ch]);
    const name = (info.names || [])[ch];
    if (name) t.label.textContent = name;
    const s = (((info.streams || {})[t.q] || {}).stats || {})[ch];
    const res = t.canvas.width ? `${t.canvas.width}×${t.canvas.height}` : "";
    const rate = s ? ` · ${s.fps.toFixed(0)} fps · ${(s.kbps * 8 / 1024).toFixed(2)} Mbit/s` : "";
    const enlarged = solo === ch && prefs.get(ch) === "sub" ? " (enlarged)" : "";
    t.stats.innerHTML = `<span class="q">${t.q === "main" ? "HIGH" : "LOW"}</span>${enlarged} ${res}${rate}${t.dropped ? " · drops " + t.dropped : ""} `;
  }
  layout();
  applyQuality();
}

export function mount(el, lastInfo) {
  root = el;
  if (!("VideoDecoder" in window)) {
    root = null;   // no tiles, no streams; other tabs stay usable
    el.innerHTML = `<div class="placeholder">${window.isSecureContext
      ? "This browser has no WebCodecs (VideoDecoder). Use a recent Firefox or Chrome."
      : "Live video needs WebCodecs, which requires a secure context: open this page over HTTPS or as http://localhost / http://127.0.0.1."}</div>`;
    return;
  }
  el.innerHTML = `<div class="livebar">
    <span class="muted">click a camera to enlarge · 1–4 / Esc · L / H = all cameras · F fullscreen</span>
    <span class="spacer"></span>
    <span id="qMixed" class="mixed" style="display:none" title="Cameras use different qualities (set per camera with L | H on each picture)">Mixed</span>
    <span class="muted">All cameras:</span>
    <span class="seg" title="Low = 352×240 (little data) · High = 1920×1080. Each camera also has its own L | H switch. An enlarged camera always uses High.">
      <button id="qLow">Low</button><button id="qHigh">High</button></span>
    <button id="fs">Fullscreen</button></div>
    <div id="grid"></div>`;
  grid = el.querySelector("#grid");
  el.querySelector("#fs").onclick = toggleFullscreen;
  el.querySelector("#qLow").onclick = () => setQuality("sub");
  el.querySelector("#qHigh").onclick = () => setQuality("main");
  document.addEventListener("keydown", onKey);
  applyQuality();
  if (lastInfo) onInfo(lastInfo);
}

// unmount aborts every /stream fetch and tears the tiles down.
export function unmount() {
  document.removeEventListener("keydown", onKey);
  for (const t of tiles.values()) {
    t.stopped = true;
    if (t.abort) t.abort.abort();
    t.destroy();
  }
  tiles.clear();
  solo = null;
  if (root) root.innerHTML = "";
  root = grid = null;
}

// test hook
export function debugState() {
  return {
    active,
    tiles: [...tiles.values()].map(t => ({ ch: t.ch, q: t.q, pref: prefs.get(t.ch), w: t.canvas.width, h: t.canvas.height,
      drawn: t.drawn, hidden: t.el.classList.contains("hidden") })),
  };
}
export { toggleSolo, setQuality, setTileQuality };
