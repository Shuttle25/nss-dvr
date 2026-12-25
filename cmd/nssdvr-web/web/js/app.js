import { getJSON } from "./api.js";
import * as live from "./live.js";
import * as settings from "./settings.js";
import * as recordings from "./recordings.js";
import * as log from "./log.js";

const tabs = { live, recordings, settings, log };
const view = document.getElementById("view");
let current = null, lastInfo = null;

function show(name) {
  if (!tabs[name]) name = "live";
  if (name === current) return;
  if (current) tabs[current].unmount();
  current = name;
  for (const b of document.querySelectorAll("#tabs button")) b.classList.toggle("on", b.dataset.tab === name);
  view.innerHTML = "";
  tabs[name].mount(view, lastInfo);
}
for (const b of document.querySelectorAll("#tabs button")) b.onclick = () => { location.hash = b.dataset.tab; };
window.addEventListener("hashchange", () => show(location.hash.slice(1)));

async function poll() {
  try {
    const info = await getJSON("/api/info");
    lastInfo = info;
    document.getElementById("dot").classList.toggle("ok", info.connected);
    const allStats = Object.values(info.streams || {}).map(x => x.stats || {});
    const firstStats = allStats.map(st => Object.values(st)[0]).find(Boolean) || {};
    document.getElementById("state").textContent = info.connected
      ? `connected · ${(info.channels || []).length} cameras · DVR time ${firstStats.last || "?"}`
      : `DVR disconnected${info.error ? " — " + info.error : ""}`;
    const al = document.getElementById("alert");
    al.textContent = info.alert || "";
    al.style.display = info.alert ? "" : "none";
    if (current) tabs[current].onInfo?.(info);
  } catch (e) {
    document.getElementById("dot").classList.remove("ok");
    document.getElementById("state").textContent = "viewer server not reachable";
  }
}

window.__nss = { live, show: n => { location.hash = n; } };
show(location.hash.slice(1));
poll();
setInterval(poll, 2000);
