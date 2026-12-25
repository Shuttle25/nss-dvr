// Headless Chrome check over CDP (Node 22, global WebSocket/fetch).
//   node tools/headless/check.mjs <url> <expressions.json> [chrome flags...]
// expressions.json: [{"wait_ms": 3000, "eval": "js expression (may await)"}, ...]
// Each step waits wait_ms, evaluates in the page, prints the result as JSON.
// Chrome runs in its own process group and is always killed (group, SIGKILL fallback)
// and its profile removed, also on errors, timeouts and SIGINT.
// A final screenshot is written to ./shot.png. Exit code 1 if an eval threw.
import { spawn } from "node:child_process";
import { readFileSync, writeFileSync, mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

const [url, stepsFile, ...extra] = process.argv.slice(2);
if (!url || !stepsFile) { console.error("usage: check.mjs <url> <expressions.json> [chrome flags]"); process.exit(2); }
const steps = JSON.parse(readFileSync(stepsFile, "utf8"));
const port = 9300 + Math.floor(Math.random() * 500);
const prof = mkdtempSync(join(tmpdir(), "chk-"));
const sleep = ms => new Promise(r => setTimeout(r, ms));
const CMD_TIMEOUT = 30000;

let chrome = null, exited = null, ws = null, cleaned = false;
function killGroup(sig) { try { process.kill(-chrome.pid, sig); } catch {} }
async function cleanup() {
  if (cleaned) return; cleaned = true;
  try { ws?.close(); } catch {}
  if (chrome && exited) {
    killGroup("SIGTERM");
    await Promise.race([exited, sleep(3000)]);
    killGroup("SIGKILL");           // stragglers in the group
    await Promise.race([exited, sleep(1000)]);
  }
  try { rmSync(prof, { recursive: true, force: true }); } catch {}
}
process.on("exit", () => { if (!cleaned && chrome) killGroup("SIGKILL"); try { rmSync(prof, { recursive: true, force: true }); } catch {} });
for (const sig of ["SIGINT", "SIGTERM"]) process.on(sig, () => cleanup().then(() => process.exit(130)));

let failed = false;
try {
  chrome = spawn("google-chrome", ["--headless=new", `--user-data-dir=${prof}`, `--remote-debugging-port=${port}`,
    "--window-size=1600,900", "--no-first-run", ...extra, "about:blank"], { stdio: "ignore", detached: true });
  const spawnErr = new Promise((_, rej) => chrome.on("error", rej));
  exited = new Promise(r => chrome.on("exit", r));
  spawnErr.catch(() => {});

  const connect = async () => {
    for (let i = 0; i < 60; i++) {
      try {
        const p = (await (await fetch(`http://127.0.0.1:${port}/json`)).json()).find(x => x.type === "page");
        if (p) return new WebSocket(p.webSocketDebuggerUrl);
      } catch {}
      await sleep(250);
    }
    throw new Error("chrome did not start");
  };
  ws = await Promise.race([connect(), spawnErr]);
  await new Promise((res, rej) => { ws.onopen = res; ws.onerror = () => rej(new Error("websocket error")); });
  ws.onerror = e => console.log("ws error", e.message || "");
  let id = 0; const pend = new Map();
  ws.onmessage = e => {
    const m = JSON.parse(e.data);
    if (m.id && pend.has(m.id)) { pend.get(m.id)(m); pend.delete(m.id); }
    if (m.method === "Runtime.consoleAPICalled") console.log("console." + m.params.type, m.params.args.map(a => a.value ?? a.description).join(" "));
    if (m.method === "Runtime.exceptionThrown") console.log("EXC", m.params.exceptionDetails.exception?.description);
  };
  const cmd = (method, params = {}) => new Promise((resolve, reject) => {
    const i = ++id;
    const t = setTimeout(() => { pend.delete(i); reject(new Error(`CDP ${method} timed out`)); }, CMD_TIMEOUT);
    pend.set(i, m => { clearTimeout(t); resolve(m); });
    ws.send(JSON.stringify({ id: i, method, params }));
  });
  await cmd("Runtime.enable"); await cmd("Page.enable");
  await cmd("Page.navigate", { url });

  for (const [i, s] of steps.entries()) {
    await sleep(s.wait_ms || 0);
    const r = (await cmd("Runtime.evaluate", { expression: s.eval, returnByValue: true, awaitPromise: true })).result;
    if (r.exceptionDetails) { failed = true; console.log(`[${i}] ERROR`, r.exceptionDetails.exception?.description || r.exceptionDetails.text); }
    else console.log(`[${i}]`, JSON.stringify(r.result.value));
  }
  const shot = (await cmd("Page.captureScreenshot", { format: "png" })).result;
  writeFileSync("shot.png", Buffer.from(shot.data, "base64"));
} catch (e) {
  failed = true;
  console.error("check failed:", e.message);
} finally {
  await cleanup();
}
process.exit(failed ? 1 : 0);
