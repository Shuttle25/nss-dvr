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
