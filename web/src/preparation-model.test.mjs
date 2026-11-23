import test from "node:test";
import assert from "node:assert/strict";
import {
  boutCount,
  courtMinutes,
  defaultTiming,
  entrantLabel,
} from "./preparation-model.mjs";

test("Friday plan, extra junior and training encounter", () => {
  assert.equal(boutCount("round-robin", 5), 10);
  assert.equal(boutCount("opening-split", 10), 13);
  assert.equal(courtMinutes(23, defaultTiming), 114);
  assert.equal(
    courtMinutes(boutCount("round-robin", 6) + 13, defaultTiming),
    129,
  );
  assert.equal(courtMinutes(23 + 5, defaultTiming), 129);
});

test("duplicate names within a dojo can be selected individually", () => {
  const roster = ["one", "two"].map((id) => ({
    id,
    name: "Rin",
    group: "Adults",
    dojo: "Cloud",
  }));
  assert.notEqual(
    entrantLabel(roster[0], roster),
    entrantLabel(roster[1], roster),
  );
});
