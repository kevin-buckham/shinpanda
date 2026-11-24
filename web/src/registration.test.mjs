import test from "node:test";
import assert from "node:assert/strict";
import { pasteNames } from "./registration.mjs";

test("preview preserves punctuation and order unless comma separation is chosen", () => {
  assert.deepEqual(pasteNames(" Birch, Fern\n\n  Rowan  "), [
    "Birch, Fern",
    "Rowan",
  ]);
  assert.deepEqual(pasteNames("Birch, Fern,\r\n Rowan", "commas"), [
    "Birch",
    "Fern",
    "Rowan",
  ]);
});
