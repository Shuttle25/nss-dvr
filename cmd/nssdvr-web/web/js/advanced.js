// Generic settings renderer plus the shared field/save machinery used by the Basic page.
// All server-provided strings are inserted with textContent only.
import { getJSON, postJSON } from "./api.js";

export const SECTIONS = ["record", "network", "display", "device", "camera", "system", "disk", "backup"];

export function h(tag, props = {}, ...kids) {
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

// Modal yes/no dialog (in-page, so it can be driven by scripts). Resolves true/false.
let openModal = null;
// Closes an open confirm dialog as "cancel" (used when the view goes away).
export function closeModal() { if (openModal) openModal(false); }
export function confirmDialog(text, yes = "Continue", no = "Cancel") {
  closeModal();
  return new Promise(resolve => {
    const done = v => { back.remove(); if (openModal === done) openModal = null; resolve(v); };
    openModal = done;
    const back = h("div", { class: "modal-back" },
      h("div", { class: "modal", role: "dialog" },
        h("p", { class: "modal-text", text }),
        h("div", { class: "modal-btns" },
          h("button", { class: "modal-yes", text: yes, onclick: () => done(true) }),
          h("button", { class: "modal-no", text: no, onclick: () => done(false) }))));
    document.body.append(back);
  });
}

// Modal dialog that only confirms once `phrase` has been typed exactly.
export function typedConfirmDialog(text, phrase, yes = "Continue", no = "Cancel") {
  closeModal();
  return new Promise(resolve => {
    const done = v => { back.remove(); if (openModal === done) openModal = null; resolve(v); };
    openModal = done;
    const ok = h("button", { class: "modal-yes", text: yes, disabled: "", onclick: () => done(input.value === phrase) });
    const input = h("input", { class: "modal-input", type: "text", autocomplete: "off", spellcheck: "false", placeholder: phrase });
    input.oninput = () => { ok.disabled = input.value !== phrase; };
    const back = h("div", { class: "modal-back" },
      h("div", { class: "modal", role: "dialog" },
        h("p", { class: "modal-text", text }),
        h("p", {}, h("span", { text: "Type " }), h("b", { text: phrase }), h("span", { text: " to confirm:" })),
        input,
        h("div", { class: "modal-btns" }, ok,
          h("button", { class: "modal-no", text: no, onclick: () => done(false) }))));
    document.body.append(back);
    input.focus();
  });
}

export const NETWORK_PHRASE = "CHANGE NETWORK";

// One settings section: values loaded from the DVR, widgets created per path.
export class Section {
  constructor(name) {
    this.name = name;
    this.data = null;
    this.base = {};      // values as loaded; sent as `base` for the changed keys
    this.fields = new Map(); // path -> {input, get, set, err}
  }
  // Reload from the DVR. With `only`, just those paths are reset; other fields
  // keep their pending edits (and the base those edits were made against).
  async load(only) {
    const d = await getJSON(`/api/settings/${this.name}`);
    const old = this.base;
    this.data = d;
    const keep = only ? new Set(only) : null;
    this.base = { ...d.values };
    for (const [path, f] of this.fields) {
      const edited = !f.input.disabled && f.get() !== (old[path] ?? "");
      if (keep && !keep.has(path) && edited) { this.base[path] = old[path] ?? ""; continue; }
      f.set(d.values[path] ?? "");
      f.setErr("");
    }
  }
  has(path) { return this.data && path in this.data.values; }
  writable(path) { return !!this.data.writable[path]; }

  // Build a field widget for path; label may be omitted for the raw path only.
  field(path, label, opts = {}) {
    const d = this.data, cur = d.values[path] ?? "";
    const leaf = path.split(".").pop();
    const choices = d.options[leaf], rg = d.ranges[path];
    const wr = this.writable(path) && !opts.readonly;
    let input, get, set;
    if (choices && choices.length) {
      input = h("select");
      set = v => {
        if (v !== "" && !choices.includes(v) && ![...input.options].some(o => o.value === v)) input.append(h("option", { value: v, text: v }));
        input.value = v;
      };
      for (const c of choices) input.append(h("option", { value: c, text: c }));
      get = () => input.value;
    } else if (cur === "true" || cur === "false") {
      input = h("input", { type: "checkbox" });
      set = v => { input.checked = v === "true"; };
      get = () => String(input.checked);
    } else if (rg) {
      input = h("input", { type: "number", min: rg.min, max: rg.max, step: rg.step || 1 });
      set = v => { input.value = v; };
      get = () => input.value;
    } else {
      input = h("input", { type: "text" });
      set = v => { input.value = v; };
      get = () => input.value;
    }
    input.dataset.path = path;
    set(cur);
    if (!wr) { input.disabled = true; input.title = "change on site"; }
    const err = h("span", { class: "ferr" });
    const f = { input, get, set, err, path, setErr: m => { err.textContent = m; } };
    this.fields.set(path, f);
    const row = h("label", { class: "frow" },
      h("span", { class: "flabel", text: label || path }),
      input, err,
      label ? h("span", { class: "fpath", text: path }) : null);
    return row;
  }

  // Edited fields among paths (default: all fields created so far).
  changes(paths) {
    const out = {};
    for (const p of paths || this.fields.keys()) {
      const f = this.fields.get(p);
      if (f && !f.input.disabled && f.get() !== (this.base[p] ?? "")) out[p] = f.get();
    }
    return out;
  }

  // Save the edited fields among paths. `status(msg, kind)` reports to the UI.
  // Resolves true when saved.
  async save(paths, status) {
    if (this.busy) { status("Another save is in progress.", "info"); return false; }
    this.busy = true;
    try { return await this.save1(paths, status); } finally { this.busy = false; }
  }
  async save1(paths, status) {
    const changes = this.changes(paths);
    if (!Object.keys(changes).length) { status("No changes.", "info"); return false; }
    for (const f of this.fields.values()) f.setErr("");
    const base = {};
    for (const k of Object.keys(changes)) base[k] = this.base[k] ?? "";
    let restart = false;
    for (;;) {
      status("Saving…", "info");
      let resp, body = {};
      try {
        resp = await postJSON(`/api/settings/${this.name}`, { base, changes, restartRecording: restart });
        body = await resp.json().catch(() => ({}));
      } catch (e) { status("Save failed: " + e.message, "err"); return false; }
      if (resp.ok) {
        let reloaded = true;
        try { await this.load(Object.keys(changes)); } catch { reloaded = false; }
        if (body.warning) { status("Saved, but: " + body.warning, "warn"); Section.onWarning?.(body.warning); }
        else if (!reloaded) status("Saved, but reload failed — refresh the page", "warn");
        else status(body.unchanged ? "No changes on the DVR." : "Saved.", "ok");
        return true;
      }
      if (resp.status === 409 && body.error === "recording" && !restart) {
        if (!(await confirmDialog("The DVR is recording. Stop recording, save, then restart recording?", "Stop, save, restart"))) {
          status("Not saved (DVR is recording).", "info");
          return false;
        }
        restart = true;
        continue;
      }
      if (resp.status === 409 && body.error === "conflict") {
        try { await this.load(Object.keys(changes)); } catch {}
        status("Changed on the DVR meanwhile — reloaded", "warn");
        return false;
      }
      if (body.stored) { // written to the DVR, but the read-back failed
        const restart = body.restarted === true ? " Recording was restarted." : "";
        if (body.warning) { Section.onWarning?.(body.warning); status(`Saved, but ${body.error}. ${body.warning}`, "warn"); }
        else status(`Saved, but ${body.error}.${restart} Refresh to check.`, "warn");
        return true;
      }
      const f = body.key && this.fields.get(body.key);
      const msg = body.error || `HTTP ${resp.status}`;
      if (f) { f.setErr(msg); status("Not saved: see the marked field.", "err"); }
      else status("Not saved: " + msg, "err");
      if (body.warning) Section.onWarning?.(body.warning);
      if (body.warning) status((f ? "Not saved: see the marked field. " : "Not saved: " + msg + ". ") + body.warning, "warn");
      return false;
    }
  }
}

export function statusLine() {
  const el = h("span", { class: "status" });
  const fn = (msg, kind = "info") => { el.textContent = msg; el.className = "status " + kind; };
  return { el, fn };
}

// ---- Advanced tab -----------------------------------------------------------------

export function mountAdvanced(el) {
  const sub = h("div", { class: "seg" });
  const body = h("div", { class: "adv-body" });
  el.append(sub, body);
  let token = 0;
  const btns = {};
  for (const s of SECTIONS) {
    btns[s] = h("button", { text: s, onclick: () => open(s) });
    sub.append(btns[s]);
  }
  async function open(name) {
    const my = ++token;
    for (const s of SECTIONS) btns[s].classList.toggle("on", s === name);
    body.replaceChildren(h("div", { class: "placeholder", text: "Loading…" }));
    const sec = new Section(name);
    try { await sec.load(); } catch (e) {
      if (my === token) body.replaceChildren(h("div", { class: "status err", text: `Cannot read ${name}: ${e.message}` }));
      return;
    }
    if (my !== token) return;
    render(sec);
  }
  function render(sec) {
    const st = statusLine();
    const save = h("button", { class: "save", text: "Save", onclick: async () => {
      save.disabled = true;
      try {
        // A wrong network setting can cut this box (and every viewer) off the DVR.
        if (sec.name === "network" && Object.keys(sec.changes()).length &&
            !(await typedConfirmDialog("Network changes can make the DVR unreachable from this box and from every viewer; " +
              "fixing that may need someone on site at the DVR.", NETWORK_PHRASE, "Save network settings"))) {
          st.fn("Not saved.", "info");
          return;
        }
        await sec.save(null, st.fn);
      } finally { save.disabled = false; }
    } });
    const bar = h("div", { class: "savebar" }, save, st.el);
    const groups = new Map();
    const caps = [];
    for (const path of sec.data.order) {
      if (path === "system" || path.startsWith("system.") || path.startsWith("system[")) { caps.push(path); continue; }
      const top = path.includes(".") ? path.split(".")[0] : "(general)";
      if (!groups.has(top)) groups.set(top, []);
      groups.get(top).push(path);
    }
    const wrap = h("div", { class: "adv" });
    for (const [top, paths] of groups) {
      const d = h("details", {}, h("summary", { text: `${top} (${paths.length})` }));
      let filled = false;
      d.ontoggle = () => {
        if (!d.open || filled) return;
        filled = true; // rendered lazily: some groups hold hundreds of keys
        for (const p of paths) d.append(sec.field(p, p.split(".").pop().replace(/_/g, " ")));
      };
      wrap.append(d);
      if (groups.size === 1) d.open = true;
    }
    if (caps.length) {
      const d = h("details", {}, h("summary", { text: `system capabilities, read-only (${caps.length})` }));
      let filled = false;
      d.ontoggle = () => {
        if (!d.open || filled) return;
        filled = true;
        for (const p of caps) d.append(h("div", { class: "frow" }, h("span", { class: "flabel", text: p }),
          h("span", { class: "ro", text: sec.data.values[p] ?? "" })));
      };
      wrap.append(d);
    }
    body.replaceChildren(bar, wrap);
  }
  open("record");
  return () => { token++; closeModal(); };
}
