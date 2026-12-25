// Recordings tab: month calendar, per-channel day timeline, playback with speed
// and jumps, and clip download. DVR times are wall clock: always formatted with
// UTC getters, never converted to the browser's timezone.
import { getJSON, api, errorText, defaultQuality } from "./api.js";
import { createTile, readFrames } from "./player.js";

const SPEEDS = [1, 2, 4, 8, 16];
const DAY_MS = 86400000;

const p2 = n => String(n).padStart(2, "0");
// ms (wall clock stored as UTC) -> "YYYYMMDDhhmmss"
const stamp = ms => { const d = new Date(ms); return `${d.getUTCFullYear()}${p2(d.getUTCMonth() + 1)}${p2(d.getUTCDate())}${p2(d.getUTCHours())}${p2(d.getUTCMinutes())}${p2(d.getUTCSeconds())}`; };
const pretty = ms => { const d = new Date(ms); return `${d.getUTCFullYear()}-${p2(d.getUTCMonth() + 1)}-${p2(d.getUTCDate())} ${p2(d.getUTCHours())}:${p2(d.getUTCMinutes())}:${p2(d.getUTCSeconds())}`; };
const inputVal = ms => pretty(ms).replace(" ", "T");               // for <input type=datetime-local step=1>
const parseInput = v => { const m = /^(\d{4})-(\d\d)-(\d\d)[T ](\d\d):(\d\d)(?::(\d\d))?/.exec(v || ""); return m ? Date.UTC(+m[1], m[2] - 1, +m[3], +m[4], +m[5], +(m[6] || 0)) : NaN; };
const parseStamp = s => /^\d{14}$/.test(s || "") ? Date.UTC(+s.slice(0, 4), +s.slice(4, 6) - 1, +s.slice(6, 8), +s.slice(8, 10), +s.slice(10, 12), +s.slice(12, 14)) : NaN;

function el(tag, props = {}, ...kids) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(props)) {
    if (k === "class") e.className = v;
    else if (k === "text") e.textContent = v;
    else if (k.startsWith("on")) e[k] = v;
    else e.setAttribute(k, v);
  }
  for (const k of kids) if (k != null) e.append(k);
  return e;
}

let S = null;   // state of the mounted view, null when unmounted
const requests = [];   // test hook: playback stream URLs requested

export function mount(root, lastInfo) {
  const now = new Date();
  let ym = { y: now.getFullYear(), m: now.getMonth() + 1 };
  // Prefer the DVR clock when the stats carry one.
  const stats = Object.values((lastInfo && lastInfo.streams) || {}).map(x => Object.values(x.stats || {})[0]).find(Boolean);
  const dm = /(\d{4})\D(\d\d)\D(\d\d)/.exec((stats && stats.last) || "");
  if (dm) ym = { y: +dm[1], m: +dm[2] };

  S = {
    root, info: lastInfo || {}, ym, days: new Set(), hddOk: null, day: null, dayData: null,
    speed: 1, qChosen: !!localStorage.getItem("rec_quality"),
    quality: localStorage.getItem("rec_quality") || defaultQuality(lastInfo, location.hostname),
    sel: "all",             // "all" or a channel number
    cur: NaN,               // current DVR time, ms
    playing: false, gen: 0, tiles: new Map(), aborts: [], dead: false,
  };
  const s = S;
  root.innerHTML = "";
  const page = el("div", { class: "rec-page" });
  s.ui = {
    banner: el("div", { class: "warn-banner", style: "display:none", text: "No recordings — DVR reports no hard disk" }),
    month: el("b"), cal: el("div", { class: "cal" }), err: el("span", { class: "status err" }),
    tl: el("div", { class: "tl" }), grid: el("div", { id: "recgrid" }),
    time: el("b", { class: "rec-time", text: "—" }), msg: el("span", { class: "muted" }),
  };
  const ui = s.ui;
  ui.chsel = el("select", { onchange: () => { s.sel = ui.chsel.value === "all" ? "all" : +ui.chsel.value; if (s.playing) play(s.cur); else buildTiles(); } });
  ui.qLow = el("button", { text: "Low", onclick: () => setQ("sub") });
  ui.qHigh = el("button", { text: "High", onclick: () => setQ("main") });
  ui.speeds = SPEEDS.map(v => el("button", { text: `${v}×`, "data-speed": v, onclick: () => { s.speed = v; syncUI(); if (s.playing) play(s.cur); } }));
  ui.pp = el("button", { text: "▶", title: "play / pause", onclick: () => (s.playing ? pause() : play(s.cur)) });
  const jumps = [[-300, "−5m"], [-30, "−30s"], [30, "+30s"], [300, "+5m"]].map(([d, t]) =>
    el("button", { text: t, "data-jump": d, onclick: () => jump(d) }));

  ui.dlFrom = el("input", { type: "datetime-local", step: "1" });
  ui.dlTo = el("input", { type: "datetime-local", step: "1" });
  ui.dlCh = el("select");
  ui.dlBtn = el("button", { text: "Download", class: "dl-btn", disabled: "", onclick: () => download() });
  ui.dlNote = el("span", { class: "muted" });
  ui.dlMsg = el("span", { class: "status dl-msg" });
  for (const x of [ui.dlFrom, ui.dlTo, ui.dlCh]) x.onchange = () => { S.dlTouched = true; syncDL(false); };

  page.append(
    ui.banner,
    el("div", { class: "rec-top" },
      el("button", { text: "◀", onclick: () => shiftMonth(-1) }), ui.month,
      el("button", { text: "▶", onclick: () => shiftMonth(1) }),
      el("span", { class: "muted", text: "Camera:" }), ui.chsel,
      el("span", { class: "seg", title: "Low = little data (default when remote) · High = full quality" }, ui.qLow, ui.qHigh), ui.err),
    el("div", { class: "rec-top" }, ui.cal),
    ui.tl,
    el("div", { class: "rec-bar" }, ui.pp, el("span", { class: "seg" }, ...ui.speeds), el("span", { class: "seg" }, ...jumps), ui.time, ui.msg),
    ui.grid,
    el("div", { class: "rec-bar" }, el("span", { text: "Download clip:" }), ui.dlCh, el("span", { text: "from" }), ui.dlFrom,
      el("span", { text: "to" }), ui.dlTo, ui.dlBtn, ui.dlNote, ui.dlMsg),
    el("div", { class: "muted dl-help", text: "Clips are captured in real time (a 10-minute clip takes about 10 minutes). " +
      "Through a Cloudflare tunnel, downloads longer than ~1 minute may time out." }));
  root.append(page);
  fillChannels();
  syncUI();
  loadMonth();
}

export function onInfo(i) {
  if (!S) return;
  S.info = i;
  const q = defaultQuality(i, location.hostname);
  if (!S.qChosen && q !== S.quality) { S.quality = q; syncUI(); if (S.playing) play(S.cur); }
}

export function unmount() {
  if (!S) return;
  S.dead = true;
  S.dlAbort?.abort();   // leaving the tab cancels a clip capture (frees the server's download slot)
  stopStreams();
  for (const t of S.tiles.values()) t.destroy();
  S.tiles.clear();
  S.root.innerHTML = "";
  S = null;
}

// ---- helpers -----------------------------------------------------------------

function channels() { return (S.info.channels || []); }
function chName(ch) { const n = (S.info.names || [])[ch]; return n ? `${ch + 1} · ${n}` : `CH ${ch + 1}`; }
function selected() { return S.sel === "all" ? channels() : [S.sel]; }

function fillChannels() {
  const { chsel, dlCh } = S.ui;
  chsel.replaceChildren(el("option", { value: "all", text: "All" }));
  dlCh.replaceChildren();
  for (const ch of channels()) {
    chsel.append(el("option", { value: ch, text: chName(ch) }));
    dlCh.append(el("option", { value: ch, text: chName(ch) }));
  }
  chsel.value = String(S.sel);
}

function syncUI() {
  const u = S.ui;
  u.qLow.classList.toggle("on", S.quality === "sub");
  u.qHigh.classList.toggle("on", S.quality === "main");
  for (const b of u.speeds) b.classList.toggle("on", +b.dataset.speed === S.speed);
  u.pp.textContent = S.playing ? "❚❚" : "▶";
}
function setQ(q) { S.quality = q; S.qChosen = true; localStorage.setItem("rec_quality", q); syncUI(); if (S.playing) play(S.cur); }

// ---- calendar and day --------------------------------------------------------

function shiftMonth(d) {
  let { y, m } = S.ym; m += d;
  if (m < 1) { m = 12; y--; } else if (m > 12) { m = 1; y++; }
  S.ym = { y, m };
  S.day = null; S.dayData = null;
  renderTimeline();
  loadMonth();
}

async function loadMonth() {
  const my = S, { y, m } = S.ym;
  S.ui.err.textContent = "";
  let r = {};
  try { r = await getJSON(`/api/recordings/search?year=${y}&month=${m}`); }
  catch (e) { if (my !== S) return; S.ui.err.textContent = "Search failed: " + e.message; }
  if (my !== S || my.ym.y !== y || my.ym.m !== m) return;
  S.days = new Set(r.Days || []);
  S.hddOk = r.hdd_ok;
  S.ui.banner.style.display = r.hdd_ok === false ? "" : "none";
  renderCalendar();
}

function renderCalendar() {
  const { y, m } = S.ym, cal = S.ui.cal;
  S.ui.month.textContent = `${y}-${p2(m)}`;
  cal.replaceChildren(...["Mo", "Tu", "We", "Th", "Fr", "Sa", "Su"].map(t => el("div", { class: "dow", text: t })));
  const first = new Date(Date.UTC(y, m - 1, 1));
  const lead = (first.getUTCDay() + 6) % 7;
  const n = new Date(Date.UTC(y, m, 0)).getUTCDate();
  for (let i = 0; i < lead; i++) cal.append(el("div"));
  for (let d = 1; d <= n; d++) {
    const b = el("button", { class: "day" + (S.days.has(d) ? " has" : "") + (S.day === d ? " sel" : ""), text: String(d), "data-day": d });
    b.onclick = () => selectDay(d);
    cal.append(b);
  }
}

async function selectDay(d) {
  const my = S, { y, m } = S.ym;
  S.day = d;
  S.dayData = { hours: [], spans: [] };
  renderCalendar();
  renderTimeline();
  let r = {};
  try { r = await getJSON(`/api/recordings/search?year=${y}&month=${m}&day=${d}`); }
  catch (e) { if (my !== S) return; S.ui.err.textContent = "Search failed: " + e.message; }
  if (my !== S || S.day !== d || S.ym.y !== y || S.ym.m !== m) return;
  S.dayData = { hours: r.Hours || [], spans: r.Spans || [] };
  renderTimeline();
}

function dayStart() { return Date.UTC(S.ym.y, S.ym.m - 1, S.day); }

function renderTimeline() {
  const tl = S.ui.tl;
  tl.replaceChildren();
  if (S.day === null) return;
  const t0 = dayStart(), dd = S.dayData || { hours: [], spans: [] };
  for (const ch of selected()) {
    const bar = el("div", { class: "bar", "data-ch": ch, title: "click to play from here" });
    // VERIFY ON DEVICE (Task 13): span channel numbering assumed 0-based, same as /api/info channels.
    const spans = dd.spans.filter(sp => sp.Channel === ch);
    if (dd.spans.length) {
      for (const sp of spans) {
        const a = Math.max(Date.parse(sp.Start) - t0, 0), b = Math.min(Date.parse(sp.End) - t0, DAY_MS);
        if (!(b > a)) continue;
        bar.append(el("div", { class: "seg-rec" + (sp.Event ? " ev" : ""), style: `left:${a / DAY_MS * 100}%;width:${(b - a) / DAY_MS * 100}%` }));
      }
    } else {
      for (const hr of dd.hours) bar.append(el("div", { class: "seg-rec", style: `left:${hr / 24 * 100}%;width:${100 / 24}%` }));
    }
    bar.append(el("div", { class: "cursor", style: "display:none" }));
    bar.onclick = e => {
      const r = bar.getBoundingClientRect();
      const f = Math.min(Math.max((e.clientX - r.left) / r.width, 0), 0.99999);
      const ms = Math.floor((t0 + f * DAY_MS) / 1000) * 1000;
      play(ms);   // all selected channels start at the clicked time
    };
    tl.append(el("div", { text: chName(ch) }), bar);
  }
  const ticks = el("div", { class: "ticks" });
  for (let h = 0; h <= 24; h += 3) ticks.append(el("span", { text: p2(h) }));
  tl.append(ticks);
  moveCursor();
}

function moveCursor() {
  if (S.day === null || isNaN(S.cur)) return;
  const f = (S.cur - dayStart()) / DAY_MS;
  for (const c of S.ui.tl.querySelectorAll(".cursor")) {
    c.style.display = f >= 0 && f <= 1 ? "" : "none";
    c.style.left = `${f * 100}%`;
  }
}

// ---- playback ------------------------------------------------------------------

function stopStreams() {
  S.gen++;
  for (const a of S.aborts) a.abort();
  S.aborts = [];
}

function buildTiles() {
  const want = selected();
  for (const [ch, t] of [...S.tiles]) if (!want.includes(ch)) { t.destroy(); S.tiles.delete(ch); }
  for (const ch of want) if (!S.tiles.has(ch)) S.tiles.set(ch, createTile(S.ui.grid, { label: chName(ch) }));
  const n = Math.max(want.length, 1), cols = Math.ceil(Math.sqrt(n));
  S.ui.grid.style.gridTemplateColumns = `repeat(${cols}, 1fr)`;
}

function setTime(ms, prefill = false) {
  S.cur = ms;
  S.ui.time.textContent = pretty(ms);
  moveCursor();
  if (prefill) syncDL(true);
}

function pause() {
  if (!S.playing) return;
  S.playing = false;
  stopStreams();
  syncUI();
}

function jump(d) {
  if (isNaN(S.cur)) return;
  play(S.cur + d * 1000);
}

// (Re)start every selected channel at DVR time ms.
function play(ms) {
  if (isNaN(ms)) { S.ui.msg.textContent = "Pick a time on a timeline first."; return; }
  stopStreams();
  S.playing = true;
  setTime(ms, true);
  syncUI();
  S.ui.msg.textContent = "";
  buildTiles();
  const gen = S.gen, my = S;
  for (const ch of selected()) runChannel(my, gen, ch, ms);
}

async function runChannel(my, gen, ch, ms) {
  const tile = my.tiles.get(ch);
  const ac = new AbortController();
  my.aborts.push(ac);
  tile.reset();
  tile.msg.style.display = "flex";
  tile.msg.textContent = "loading…";
  let first = true;
  try {
    const url = `/api/recordings/stream?ch=${ch}&t=${stamp(ms)}&speed=${my.speed}&q=${my.quality}`;
    requests.push(url);
    const resp = await fetch(url, { cache: "no-store", signal: ac.signal });
    if (resp.status === 401) { location.href = "/login.html"; return; }
    if (resp.status === 404) { tile.msg.textContent = "no video at this time"; end(my, gen); return; }
    if (!resp.ok) throw new Error((await resp.json().catch(() => ({}))).error || `HTTP ${resp.status}`);
    const start = parseStamp(resp.headers.get("X-Start"));
    const base = isNaN(start) ? ms : start;
    await readFrames(resp, (key, ts, data) => {
      if (my !== S || gen !== my.gen) return;
      tile.feed(key, ts, data);
      // Shown time = the latest frame across channels; channels differ by little.
      const t = base + ts / 1000;
      if (first || t > my.cur) { first = false; setTime(t); }
    });
    if (my === S && gen === my.gen) { tile.msg.style.display = "flex"; tile.msg.textContent = "end of recording"; end(my, gen); }
  } catch (e) {
    if (e.name === "AbortError" || my !== S || gen !== my.gen) return;
    tile.msg.style.display = "flex";
    tile.msg.textContent = "playback failed: " + e.message;
    end(my, gen);
  }
}

// A channel's stream ended on its own; with one channel that stops playback.
function end(my, gen) {
  if (my !== S || gen !== my.gen) return;
  if (selected().length === 1) { my.playing = false; syncUI(); }
}

// ---- download ------------------------------------------------------------------

// prefill=true sets from/to to the current time ±5 min (unless the user edited them).
function syncDL(prefill) {
  const u = S.ui;
  if (prefill && !isNaN(S.cur) && !S.dlTouched) {
    u.dlFrom.value = inputVal(S.cur - 300000);
    u.dlTo.value = inputVal(S.cur + 300000);
  }
  const a = parseInput(u.dlFrom.value), b = parseInput(u.dlTo.value), ch = u.dlCh.value;
  S.dlURL = "";
  if (!S.dlBusy) u.dlBtn.disabled = true;
  if (isNaN(a) || isNaN(b) || ch === "") { u.dlNote.textContent = ""; return; }
  if (b <= a) { u.dlNote.textContent = "to must be after from"; return; }
  if (b - a > 3600000) { u.dlNote.textContent = "at most 1 hour"; return; }
  u.dlNote.textContent = "";
  S.dlURL = `/api/recordings/download?ch=${ch}&from=${stamp(a)}&to=${stamp(b)}`;
  if (!S.dlBusy) u.dlBtn.disabled = false;
}

// filenameFrom reads the file name from a Content-Disposition header.
function filenameFrom(cd) {
  const m = /filename\*?=(?:UTF-8'')?"?([^";]+)"?/i.exec(cd || "");
  return m ? decodeURIComponent(m[1]) : "clip.mp4";
}

// download fetches the clip first, so server errors (busy, low disk, no video)
// show up here instead of as a broken browser download.
async function download() {
  const my = S, u = S.ui, url = S.dlURL;
  if (!url || S.dlBusy) return;
  S.dlBusy = true;
  u.dlBtn.disabled = true;
  u.dlMsg.className = "status dl-msg info";
  u.dlMsg.textContent = "Capturing clip… (takes as long as the clip)";
  my.dlAbort = new AbortController();
  try {
    const resp = await api(url, { signal: my.dlAbort.signal });
    if (!resp.ok) {
      const msg = await errorText(resp);
      if (my !== S) return;
      u.dlMsg.className = "status dl-msg err";
      u.dlMsg.textContent = `Download failed (${resp.status}): ${msg}`;
      return;
    }
    const blob = await resp.blob();
    if (my !== S) return;
    const href = URL.createObjectURL(blob);
    const a = el("a", { href, download: filenameFrom(resp.headers.get("Content-Disposition")), style: "display:none" });
    document.body.append(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(href), 60000);
    const cut = resp.headers.get("X-Truncated") === "1";
    u.dlMsg.className = "status dl-msg " + (cut ? "warn" : "ok");
    u.dlMsg.textContent = cut ? "Downloaded, but the clip was cut short." : "Downloaded.";
  } catch (e) {
    if (my !== S || e.name === "AbortError") return;
    u.dlMsg.className = "status dl-msg err";
    u.dlMsg.textContent = "Download failed: " + e.message;
  } finally {
    my.dlBusy = false;
    my.dlAbort = null;
    if (my === S) u.dlBtn.disabled = !S.dlURL;
  }
}

// ---- test hook -----------------------------------------------------------------

export function debugState() {
  return S && { requests: [...requests], cur: S.cur, playing: S.playing, day: S.day, days: [...S.days], hddOk: S.hddOk,
    bannerShown: S.ui.banner.style.display !== "none", tiles: S.tiles.size, quality: S.quality,
    dlURL: S.dlURL, dlMsg: S.ui.dlMsg.textContent, dlDisabled: S.ui.dlBtn.disabled };
}
