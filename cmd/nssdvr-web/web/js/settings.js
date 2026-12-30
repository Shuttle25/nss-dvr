// Settings tab: Basic (hand-made groups) and Advanced (generic renderer).
import { getJSON, postJSON } from "./api.js";
import { Section, h, statusLine, mountAdvanced, closeModal } from "./advanced.js";
import { mountMotionGrid } from "./motiongrid.js";

let stop = [];   // cleanup callbacks of the mounted view
let info = null;
let refreshControl = null; // set by the Basic page: re-reads the recording status

export function onInfo(i) { info = i; }
export function unmount() { for (const f of stop) f(); stop = []; }

export function mount(el, lastInfo) {
  info = lastInfo;
  const bar = h("div", { class: "seg settings-tabs" });
  const page = h("div", { class: "settings-page" });
  const tb = {
    basic: h("button", { text: "Basic", onclick: () => select("basic") }),
    advanced: h("button", { text: "Advanced", onclick: () => select("advanced") }),
  };
  bar.append(tb.basic, tb.advanced);
  const banner = h("div", { class: "warn-banner", style: "display:none" });
  Section.onWarning = msg => {
    banner.replaceChildren(h("span", { text: msg }), h("button", { text: "Dismiss", onclick: () => { banner.style.display = "none"; } }));
    banner.style.display = "";
    refreshControl?.();
  };
  el.append(banner, bar, page);
  let cleanup = null;
  function select(name) {
    unmount2();
    for (const k in tb) tb[k].classList.toggle("on", k === name);
    page.replaceChildren();
    cleanup = name === "basic" ? mountBasic(page) : mountAdvanced(page);
  }
  function unmount2() { if (cleanup) cleanup(); cleanup = null; refreshControl = null; closeModal(); }
  stop.push(unmount2, () => { Section.onWarning = null; });
  select("basic");
}

const num2 = n => String(n).padStart(2, "0");
const rec = ch => `mode_00.channel_${num2(ch)}`;

function group(title) {
  const st = statusLine();
  const g = h("section", { class: "group" }, h("h3", { text: title }));
  return { g, st };
}

function saveButton(sec, paths, st) {
  const b = h("button", { class: "save", text: "Save" });
  b.onclick = async () => {
    b.disabled = true;
    try { await sec.save(paths(), st.fn); } finally { b.disabled = false; }
  };
  return h("div", { class: "savebar" }, b, st.el);
}

function mountBasic(page) {
  let dead = false;
  const timers = [];
  let channels = [], names = [];
  const gridCleanups = [];
  // Only channels present in /api/info are shown; fetch it if the poll has not run yet.
  const infoP = (info ? Promise.resolve(info) : getJSON("/api/info").catch(() => ({}))).then(i => {
    channels = i.channels || []; names = i.names || [];
  });
  const chName = ch => names[ch] ? `${ch + 1} · ${names[ch]}` : `${ch + 1}`;
  const secs = { record: new Section("record"), camera: new Section("camera"), system: new Section("system") };

  // Recording status ------------------------------------------------------------
  const rs = group("Recording status");
  const rsText = h("span", { class: "rs-text", text: "…" }), rsHdd = h("span", { class: "rs-hdd" });
  const bStart = h("button", { text: "Start recording" }), bStop = h("button", { text: "Stop recording" });
  const rsMsg = statusLine();
  rs.g.append(h("div", { class: "frow" }, rsText, rsHdd), h("div", { class: "savebar" }, bStart, bStop, rsMsg.el));
  let ctl = null, syncB = null;
  const busyBtns = new Set(), syncBtn = () => syncB;
  const clockText = h("span", { class: "clock-text", text: "…" });
  async function control() {
    try {
      ctl = await getJSON("/api/control");
    } catch (e) { rsText.textContent = "DVR not reachable: " + e.message; return; }
    if (dead) return;
    rsText.textContent = ctl.recording ? "Recording: ON" : "Recording: OFF";
    rsText.className = "rs-text " + (ctl.recording ? "ok" : "err");
    rsHdd.textContent = "Hard disk: " + (ctl.hdd_ok ? "OK" : `PROBLEM (DVR says "${ctl.hdd_raw ?? "?"}")`);
    rsHdd.className = "rs-hdd " + (ctl.hdd_ok ? "ok" : "err");
    noDiskStart();
    if (ctl.alert) rsMsg.fn(ctl.alert, "err");
    const a = Date.parse((ctl.dvr_time || "").replace(/\//g, "-").replace(" ", "T"));
    const b = Date.parse((ctl.box_time || "").replace(/\//g, "-").replace(" ", "T"));
    const drift = isNaN(a) || isNaN(b) ? null : Math.round((a - b) / 1000);
    clockText.textContent = `DVR ${ctl.dvr_time || "?"} · this box ${ctl.box_time || "?"}` +
      (ctl.box_tz ? ` ${ctl.box_tz}` : "") +
      (drift === null ? "" : ` · drift ${drift > 0 ? "+" : ""}${drift} s (DVR minus box)`);
  }
  async function action(a, st) {
    if (busyBtns.has(a)) return;
    busyBtns.add(a);
    const btns = a === "clock_sync" ? [syncBtn()] : [bStart, bStop];
    btns.forEach(b => b && (b.disabled = true));
    try { await action1(a, st); } finally { busyBtns.delete(a); btns.forEach(b => b && (b.disabled = false)); noDiskStart(); }
  }
  // Without a disk the DVR answers "success" to Start but does not record, and
  // locks its setup until it is restarted (seen on the device), so Start is off.
  function noDiskStart() {
    const noDisk = !!ctl && !ctl.hdd_ok;
    bStart.disabled = noDisk || busyBtns.has("record_start") || busyBtns.has("record_stop");
    bStart.title = noDisk ? "No hard disk: the DVR cannot record, and starting would lock its setup until it is restarted" : "";
  }
  async function action1(a, st) {
    st.fn("Working…", "info");
    try {
      const r = await postJSON("/api/control", { action: a });
      const body = await r.json().catch(() => ({}));
      if (!r.ok) st.fn("Failed: " + (body.error || "HTTP " + r.status), "err");
      else if (body.warning) st.fn("Done, but " + body.warning, "warn");
      else st.fn("Done.", "ok");
    } catch (e) { st.fn("Failed: " + e.message, "err"); }
    await control();
  }
  bStart.onclick = () => action("record_start", rsMsg);
  bStop.onclick = () => action("record_stop", rsMsg);
  control();
  refreshControl = control;
  timers.push(setInterval(control, 4000));

  // Per camera (record) ---------------------------------------------------------
  const pc = group("Per camera (record)");
  const pcBody = h("div", { class: "loading", text: "Loading…" });
  pc.g.append(pcBody);
  // General (record) ------------------------------------------------------------
  const gen = group("General (record)");
  const genBody = h("div", { class: "loading", text: "Loading…" });
  gen.g.append(genBody);
  // Cameras (camera) ------------------------------------------------------------
  const cm = group("Cameras");
  const cmBody = h("div", { class: "loading", text: "Loading…" });
  cm.g.append(cmBody);
  // Clock (system) --------------------------------------------------------------
  const ck = group("Clock");
  const ckBody = h("div", { class: "loading", text: "Loading…" });
  ck.g.append(ckBody);

  page.append(rs.g, pc.g, gen.g, cm.g, ck.g);

  const fail = (body, name, e) => body.replaceChildren(h("div", { class: "status err", text: `Cannot read ${name}: ${e.message}` }));

  function fieldsGrid(sec, items) {
    const grid = h("div", { class: "fgrid" });
    const paths = [];
    for (const [path, label] of items) {
      if (!sec.has(path)) continue;
      paths.push(path);
      grid.append(sec.field(path, label));
    }
    return { grid, paths };
  }

  (async () => {
    await infoP;
    try { await secs.record.load(); } catch (e) { fail(pcBody, "record", e); fail(genBody, "record", e); return; }
    if (dead) return;
    const r = secs.record;
    // per camera: one table row per channel
    const cols = [["normal_use", "Normal"], ["normal_fps", "Normal fps"], ["normal_quality", "Normal quality"],
      ["event_use", "Event"], ["event_fps", "Event fps"], ["event_quality", "Event quality"],
      ["resolution", "Resolution"], ["event_source.motion_flag", "Motion source"]];
    const tbl = h("table", { class: "ptable" });
    tbl.append(h("tr", {}, h("th", { text: "Camera" }), ...cols.map(c => h("th", { text: c[1] }))));
    const pcPaths = [];
    for (const ch of channels) {
      const tr = h("tr", {}, h("th", { text: chName(ch) }));
      for (const [leaf] of cols) {
        const path = `${rec(ch)}.${leaf}`;
        const td = h("td");
        if (r.has(path)) {
          pcPaths.push(path);
          const row = r.field(path, "");
          row.title = path;
          td.append(row);
        }
        tr.append(td);
      }
      tbl.append(tr);
    }
    pcBody.replaceWith(h("div", {}, tbl, saveButton(r, () => pcPaths, pc.st)));
    const g = fieldsGrid(r, [["general.overwrite", "Overwrite old recordings"], ["general.preserve_limit", "Keep recordings for"],
      ["general.pre_record_time", "Pre-record time (s)"], ["general.post_record_time", "Post-record time (s)"],
      ["general.bootup_record", "Record at power-up"], ["general.schedule_use", "Use schedule"]]);
    genBody.replaceWith(h("div", {}, g.grid, saveButton(r, () => g.paths, gen.st)));
  })();

  (async () => {
    await infoP;
    try { await secs.camera.load(); } catch (e) { fail(cmBody, "camera", e); return; }
    if (dead) return;
    const c = secs.camera;
    const wrap = h("div");
    const all = [];
    for (const ch of channels) {
      const p = n => `channel_${num2(ch)}.${n}`;
      const g = fieldsGrid(c, [[p("title"), "Name"], [p("brightness"), "Brightness"], [p("contrast"), "Contrast"],
        [p("color"), "Color"], [p("saturation"), "Saturation"], [p("motion_level"), "Motion sensitivity"]]);
      all.push(...g.paths);
      // Motion area rows: hidden fields registered with the Section (so Save sends only
      // changed rows); the grid editor reads and writes their inputs.
      const mpaths = [];
      for (let m = 0; m < 8; m++) {
        const mp = p(`motion_area${m}`);
        if (!c.has(mp)) break;
        mpaths.push(mp);
        const row = c.field(mp, `Motion area row ${m + 1}`);
        row.style.display = "none";
        wrap.append(row);
      }
      all.push(...mpaths);
      const mg = h("div", { class: "motion-grid", "data-channel": ch });
      wrap.append(h("h4", { text: `Camera ${chName(ch)}` }), g.grid, mg);
      if (mpaths.length === 8) gridCleanups.push(mountMotionGrid(mg, { ch, section: c, paths: mpaths }));
    }
    wrap.append(saveButton(c, () => all, cm.st));
    cmBody.replaceWith(wrap);
  })();

  (async () => {
    await infoP;
    try { await secs.system.load(); } catch (e) { fail(ckBody, "system", e); return; }
    if (dead) return;
    const s = secs.system;
    const g = fieldsGrid(s, [["time.ntp_sync", "Sync with an NTP server"], ["time.ntp_server", "NTP server"]]);
    const sync = h("button", { text: "Sync now" });
    syncB = sync;
    const syncSt = statusLine();
    sync.onclick = () => action("clock_sync", syncSt);
    ckBody.replaceWith(h("div", {}, h("div", { class: "frow" }, clockText, sync, syncSt.el), g.grid,
      saveButton(s, () => g.paths, ck.st)));
  })();

  return () => { dead = true; timers.forEach(clearInterval); gridCleanups.forEach(f => f()); };
}
