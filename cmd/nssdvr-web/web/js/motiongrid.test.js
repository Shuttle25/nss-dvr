import test from "node:test";
import assert from "node:assert/strict";
import { rowToCells, cellsToRow } from "./motiongrid.js";

test("round trip 000000ff", () => {
  assert.equal(cellsToRow(rowToCells("000000ff")), "000000ff");
  assert.deepEqual(rowToCells("000000ff"), Array(8).fill(true));
});
test("MSB on the left", () => {
  assert.deepEqual(rowToCells("00000080"), [true, ...Array(7).fill(false)]);
  assert.deepEqual(rowToCells("00000001"), [...Array(7).fill(false), true]);
  assert.equal(cellsToRow([true, false, false, false, false, false, false, false]), "00000080");
});
test("all rows round trip", () => {
  for (let v = 0; v < 256; v++) {
    const hex = v.toString(16).padStart(8, "0");
    assert.equal(cellsToRow(rowToCells(hex)), hex);
  }
});
test("upper bits kept when orig given; garbage is empty", () => {
  assert.equal(cellsToRow(rowToCells("12345678"), "12345678"), "12345678");
  assert.equal(cellsToRow(rowToCells("zz")), "00000000");
});

test("gridTemplate uses the DVR's cell proportions", async () => {
  const { gridTemplate } = await import("./motiongrid.js");
  assert.equal(gridTemplate("4,6,6,6,6,6,6,4", 8), "4fr 6fr 6fr 6fr 6fr 6fr 6fr 4fr");
  assert.equal(gridTemplate(" 3, 4,4,4,4,4,4,3 ", 8), "3fr 4fr 4fr 4fr 4fr 4fr 4fr 3fr");
  assert.equal(gridTemplate("1.5,1,1,1,1,1,1,1.5", 8), "1.5fr 1fr 1fr 1fr 1fr 1fr 1fr 1.5fr");
});

test("gridTemplate falls back to equal cells on anything odd", async () => {
  const { gridTemplate } = await import("./motiongrid.js");
  for (const bad of [undefined, "", "4,6,6", "4,6,6,6,6,6,6,4,4", "4,6,6,6,x,6,6,4", "4,6,6,6,0,6,6,4",
    "4,6,6,6,-6,6,6,4", "4,6,6,6,1e3,6,6,4", "4,6,6,6,,6,6,4"]) {
    assert.equal(gridTemplate(bad, 8), "repeat(8, 1fr)", String(bad));
  }
});
