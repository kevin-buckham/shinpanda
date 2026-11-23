const test = require("node:test");
const assert = require("node:assert/strict");
require("./whiteboard-formats.js");
const { plan } = globalThis.WhiteboardFormats;
const entrants = n => Array.from({length: n}, (_, i) => `Entrant ${i + 1}`);

test("ten-person format comparisons count only played bouts", () => {
  for (const [format, count] of [["round-robin",45],["single-elimination",9],["opening-split",13]]) {
    const result = plan(entrants(10), format);
    assert.equal(result.bouts.length, count);
    assert.equal(result.minBouts, count);
    assert.equal(result.maxBouts, count);
  }
  const double = plan(entrants(10), "double-elimination");
  assert.deepEqual([double.minBouts,double.maxBouts,double.previewOnly],[18,19,true]);
});

test("every round-robin pair occurs once including odd fields", () => {
  for (let n = 2; n <= 17; n++) {
    const names = entrants(n);
    const { bouts } = plan(names, "round-robin");
    const pairs = bouts.map(b => [b.red,b.white].sort().join("/"));
    assert.equal(new Set(pairs).size,n*(n-1)/2);
    assert.equal(bouts.length,pairs.length);
    for (const name of names) assert.equal(bouts.filter(b => [b.red,b.white].includes(name)).length,n-1);
  }
});

test("balanced pools feed configured qualifiers into elimination", () => {
  for (const [qualifiers,total] of [[1,14],[2,17]]) {
    const result = plan(entrants(10),"pools-knockout",{poolCount:3,qualifiers});
    assert.deepEqual(result.pools.map(p => p.length),[4,3,3]);
    assert.deepEqual([result.minBouts,result.maxBouts,result.bouts.length],[total,total,total]);
  }
});

test("odd split gives a three-person opening pool and schedules both ladders", () => {
  const result = plan(entrants(9),"opening-split");
  assert.equal(result.bouts.length,13);
  assert.equal(result.bouts.filter(b => b.stage.includes("Opening pool")).length,3);
  assert.ok(result.bouts.some(b => b.stage.includes("Consolation")));
  assert.ok(result.bouts.some(b => b.stage.includes("Main")));
});

test("every entrant has two fought bouts in even opening splits", () => {
  for (let n = 4; n <= 32; n += 2) {
    const names = entrants(n);
    names[0] = "Winner of B1";
    const counts = new Map(names.map(name => [name, 0]));
    const feeds = new Map();
    const { bouts } = plan(names, "opening-split");
    for (const bout of bouts) {
      const red = bout.redDirect ? bout.red : feeds.get(bout.red);
      const white = bout.whiteDirect ? bout.white : feeds.get(bout.white);
      for (const name of [red, white]) {
        assert.ok(counts.has(name));
        counts.set(name, counts.get(name) + 1);
      }
      assert.notEqual(red, white);
      feeds.set(`Winner of ${bout.id}`, red);
      feeds.set(`Loser of ${bout.id}`, white);
    }
    assert.ok(Math.min(...counts.values()) >= 2);
  }
});

test("two qualifiers from the same pool can only meet in the final", () => {
  for (let poolCount = 2; poolCount <= 20; poolCount++) {
    const result = plan(entrants(poolCount * 2), "pools-knockout", {poolCount, qualifiers:2});
    const bracket = result.bouts.filter(bout => bout.stage.startsWith("Knockout"));
    const leaves = new Map();
    for (const bout of bracket) {
      const left = leaves.get(bout.red) || [bout.red];
      const right = leaves.get(bout.white) || [bout.white];
      if (bout === bracket.at(-1)) {
        for (const half of [left,right]) {
          assert.equal(half.length, poolCount);
          assert.equal(new Set(half.map(slot => slot.split(" in ")[1])).size, poolCount);
        }
      }
      leaves.set("Winner of " + bout.id, [...left,...right]);
    }
  }
});

test("a single pool can crown its winner directly or send two to a final", () => {
  for (const [qualifiers,total] of [[1,6],[2,7]]) {
    const result = plan(entrants(4), "pools-knockout", {poolCount:1,qualifiers});
    assert.equal(result.bouts.length,total);
  }
  assert.equal(plan(entrants(1),"pools-knockout",{poolCount:4,qualifiers:2}).bouts.length,0);
});
