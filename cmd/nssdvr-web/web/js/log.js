// Log tab: audit log and config backups. Local role only: download link and a
// Restore button behind a typed confirmation. Remote shows backup names only.
// All server-provided strings are inserted with textContent.
import { getJSON, postJSON } from "./api.js";

const CSS = `
.logtab { padding: 8px 12px; }
.logtab h3 { margin: 12px 0 6px; }
.logtab table { border-collapse: collapse; width: 100%; }
.logtab th, .logtab td { text-align: left; padding: 2px 8px; vertical-align: top; font-weight: normal; border-bottom: 1px solid #23262c; }
.logtab th { color: #8a8f98; }
.logtab a { color: #6aa5ff; }
.logdlg-back { position: fixed; inset: 0; background: rgba(0,0,0,.6); display: flex; align-items: center; justify-content: center; z-index: 50; }
.logdlg { background: #1b1e23; border: 1px solid #33373e; border-radius: 6px; padding: 16px; max-width: 460px; }
.logdlg .row { display: flex; gap: 8px; margin-top: 12px; justify-content: flex-end; }
`;

let styleEl = null, root = null, alive = false;

function h(tag, props, ...kids) {
  const e = document.createElement(tag);
  if (props) Object.assign(e, props);
  for (const k of kids) e.append(k);
  return e;
}

function fmtTime(t) {
  const d = new Date(t);
  return isNaN(d) ? String(t || "") : d.toLocaleString();
}

function table(headers, rows) {
  const t = h("table");
  const head = h("tr");
  for (const x of headers) head.append(h("th", null, x));
  t.append(head);
  for (const r of rows) {
    const tr = h("tr");
    for (const c of r) tr.append(h("td", null, c));
    t.append(tr);
  }
  return t;
}

export async function mount(el, lastInfo) {
  alive = true;
  styleEl = h("style", { textContent: CSS });
  document.head.append(styleEl);
  root = h("div", { className: "logtab" });
  el.append(root);
  let role = lastInfo && lastInfo.role;
  if (!role) {
    try { role = (await getJSON("/api/info")).role; } catch { /* stay remote */ }
  }
  if (!alive) return;
  await render(role === "local");
}

export function unmount() {
  alive = false;
  if (styleEl) styleEl.remove();
  styleEl = null;
  root = null;
  document.querySelectorAll(".logdlg-back").forEach(n => n.remove());
}

async function render(local) {
  if (!root) return;
  const r = root;
  const status = h("div", { className: "status" });
  const backupsBox = h("div");
  const auditBox = h("div");
  r.replaceChildren(
    h("h3", null, "Config backups"), status, backupsBox,
    h("h3", null, "Audit log"), auditBox);

  const setStatus = (msg, cls) => { status.textContent = msg; status.className = "status " + (cls || ""); };

  async function loadBackups() {
    try {
      const list = await getJSON("/api/config/backups");
      if (!alive || r !== root) return;
      if (!list.length) { backupsBox.replaceChildren(h("div", { className: "muted" }, "No backups yet.")); return; }
      const rows = list.map(b => {
        const cells = [b.name, fmtTime(b.time), `${b.size} B`];
        if (local) {
          const dl = h("a", { href: "/api/config/backup/" + encodeURIComponent(b.name), download: b.name }, "Download");
          const rb = h("button", { textContent: "Restore" });
          rb.onclick = () => confirmRestore(b.name);
          const cell = h("span");
          cell.append(dl, " ", rb);
          cells.push(cell);
        }
        return cells;
      });
      backupsBox.replaceChildren(table(local ? ["Name", "Time", "Size", ""] : ["Name", "Time", "Size"], rows));
    } catch (e) {
      backupsBox.replaceChildren(h("div", { className: "err" }, "Backups: " + e.message));
    }
  }

  async function loadAudit() {
    try {
      const list = await getJSON("/api/audit?limit=200");
      if (!alive || r !== root) return;
      if (!list.length) { auditBox.replaceChildren(h("div", { className: "muted" }, "Audit log is empty.")); return; }
      auditBox.replaceChildren(table(["Time", "Role", "Section", "Key", "Old", "New", "Result"],
        list.map(a => [fmtTime(a.time), a.role, a.section, a.key, a.old, a.new, a.result])));
    } catch (e) {
      auditBox.replaceChildren(h("div", { className: "err" }, "Audit: " + e.message));
    }
  }

  function confirmRestore(name) {
    const input = h("input", { type: "text", autocomplete: "off", placeholder: "RESTORE" });
    const ok = h("button", { textContent: "Restore", disabled: true });
    const cancel = h("button", { textContent: "Cancel" });
    const msg = h("div", { className: "muted" });
    const back = h("div", { className: "logdlg-back" },
      h("div", { className: "logdlg", role: "dialog" },
        h("b", null, "Restore config from " + name + "?"),
        h("p", null, "This overwrites the DVR configuration with this backup. The current config is backed up first. Restore is untested on a real device. Type RESTORE to confirm."),
        input, msg,
        h("div", { className: "row" }, cancel, ok)));
    const close = () => back.remove();
    input.oninput = () => { ok.disabled = input.value !== "RESTORE"; };
    cancel.onclick = close;
    ok.onclick = async () => {
      if (input.value !== "RESTORE") return;
      ok.disabled = true; input.disabled = true;
      msg.textContent = "Restoring…";
      try {
        const resp = await postJSON("/api/config/restore/" + encodeURIComponent(name));
        let body = {};
        try { body = await resp.json(); } catch { /* not json */ }
        close();
        const warn = body.warning ? " WARNING: " + body.warning + "." : "";
        if (resp.ok) setStatus("Restored " + name + "; previous config saved as " + (body.backup || "?") + "." + warn, "warn");
        else setStatus("Restore failed (HTTP " + resp.status + "): " + (body.error || "error") + "." + warn, "err");
      } catch (e) {
        close();
        setStatus("Restore failed: " + e.message, "err");
      }
      loadBackups(); loadAudit();
    };
    document.body.append(back);
    input.focus();
  }

  await Promise.all([loadBackups(), loadAudit()]);
}
