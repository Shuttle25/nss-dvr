import test from "node:test";
import assert from "node:assert/strict";
import { getJSON, errorText, defaultQuality } from "./api.js";

const reply = (status, body) => new Response(typeof body === "string" ? body : JSON.stringify(body), { status });

test("getJSON throws the server's error field", async () => {
  globalThis.fetch = async () => reply(502, { error: "DVR unreachable" });
  await assert.rejects(getJSON("/api/control"), { message: "DVR unreachable" });
});

test("getJSON falls back to HTTP status for non-JSON errors", async () => {
  globalThis.fetch = async () => reply(500, "<html>oops</html>");
  await assert.rejects(getJSON("/x"), { message: "HTTP 500" });
  globalThis.fetch = async () => reply(404, {});
  await assert.rejects(getJSON("/x"), { message: "HTTP 404" });
});

test("getJSON returns the body on success", async () => {
  globalThis.fetch = async () => reply(200, { ok: true });
  assert.deepEqual(await getJSON("/x"), { ok: true });
});

test("errorText", async () => {
  assert.equal(await errorText(reply(507, { error: "not enough disk space" })), "not enough disk space");
  assert.equal(await errorText(reply(503, "")), "HTTP 503");
});

test("defaultQuality: role first, host name only without a role", () => {
  assert.equal(defaultQuality({ role: "remote" }, "127.0.0.1"), "sub");
  assert.equal(defaultQuality({ role: "local" }, "dvr.example.org"), "main");
  assert.equal(defaultQuality(null, "localhost"), "main");
  assert.equal(defaultQuality({}, "dvr.example.org"), "sub");
  assert.equal(defaultQuality(undefined, "[::1]"), "main");
});
