import test from "node:test";
import assert from "node:assert/strict";
import { QualityPrefs, summarize } from "./quality.js";

function store(init = {}) {
  const m = new Map(Object.entries(init));
  return { getItem: k => (m.has(k) ? m.get(k) : null), setItem: (k, v) => m.set(k, String(v)), removeItem: k => m.delete(k), m };
}

test("unset cameras follow the default; the default can change (remote role arrives)", () => {
  const p = new QualityPrefs(store(), "main");
  assert.equal(p.get(0), "main");
  p.setDefault("sub");
  assert.equal(p.get(0), "sub");
  assert.equal(p.get(2), "sub");
});

test("a per-camera pick is remembered and wins over the default", () => {
  const s = store();
  const p = new QualityPrefs(s, "sub");
  p.set(1, "main");
  assert.deepEqual([p.get(0), p.get(1), p.get(2)], ["sub", "main", "sub"]);
  const again = new QualityPrefs(s, "sub");   // page reload
  assert.equal(again.get(1), "main");
  again.setDefault("main");
  assert.equal(again.get(0), "main");
  assert.equal(again.get(1), "main");
  assert.equal(s.getItem("quality.ch1"), "main");
});

test("set all overwrites every camera's pick", () => {
  const s = store();
  const p = new QualityPrefs(s, "main");
  p.set(0, "sub");
  p.setAll([0, 1, 2], "main");
  assert.deepEqual([0, 1, 2].map(c => p.get(c)), ["main", "main", "main"]);
  assert.equal(s.getItem("quality.ch0"), "main");
});

test("the old single 'quality' key still applies to cameras without their own pick", () => {
  const p = new QualityPrefs(store({ quality: "sub" }), "main");
  assert.equal(p.get(0), "sub");
  p.set(0, "main");
  assert.equal(p.get(0), "main");
  assert.equal(p.get(1), "sub");
});

test("garbage in storage is ignored", () => {
  const p = new QualityPrefs(store({ "quality.ch0": "ultra", quality: "x" }), "sub");
  assert.equal(p.get(0), "sub");
});

test("summarize: all Low, all High, or mixed", () => {
  assert.equal(summarize(["sub", "sub"]), "sub");
  assert.equal(summarize(["main"]), "main");
  assert.equal(summarize(["sub", "main", "sub"]), "mixed");
  assert.equal(summarize([]), null);
});
