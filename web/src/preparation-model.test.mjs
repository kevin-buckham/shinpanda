import test from "node:test";
import assert from "node:assert/strict";
import {
  boutCount,
  courtMinutes,
  defaultTiming,
  divisionPlan,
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

test("division estimates combine inherited and custom lengths and shared allowances once", () => {
  const plan = divisionPlan({
    divisions: [
      { group: "Beginners", minutes: 3 },
      { group: "Open", minutes: 0 },
    ],
    roster: [
      { group: "Open" },
      { group: "Open" },
      { group: "Open", status: "withdrawn" },
    ],
    activities: [
      { group: "Beginners", format: "single", count: 4 },
      { group: "Team 1", format: "team", count: 5 },
    ],
  });
  assert.equal(plan.bouts, 10);
  assert.equal(plan.minutes, 45 + 4 * 4 + 3 + 5 * 3);
});

test("a saved format determines the estimate before preparing the draw", () => {
  const plan = divisionPlan({
    divisions: [{ group: "Adults", format: "single", minutes: 4 }],
    roster: Array.from({ length: 5 }, () => ({ group: "Adults" })),
  });
  assert.equal(plan.rows[0].format, "single");
  assert.equal(plan.rows[0].count, 4);
  assert.equal(plan.rows[0].court, 20);
});
