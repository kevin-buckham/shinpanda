const { test } = require('node:test');
const assert = require('node:assert/strict');
require('./scoring.js');
const { marks, clock, clockStatus, symbol, formatTime } = globalThis.DraftScoring;

test('paired penalties and wave-offs recalculate both sides’ first point in order', () => {
  const events = [
    { side: 'red', type: 'hansoku' },
    { side: 'red', type: 'men' },
    { side: 'red', type: 'hansoku' },
    { side: 'white', type: 'do' },
    { side: 'red', type: 'kote' },
  ];
  const before = marks(events);
  assert.equal(before[1].first, true);
  assert.equal(before[2].awardSide, 'white');
  assert.equal(before[2].awardFirst, true);
  assert.equal(before[3].first, false);
  events[0].voided = true;
  events[1].voided = true;
  const after = marks(events);
  assert.equal(after[2].awardSide, null);
  assert.equal(after[3].first, true);
  assert.equal(after[4].first, true);
  assert.equal(symbol('men', true), 'メ');
  assert.equal(symbol('hansoku', false), '△');
});

test('clock preserves partial seconds, signals a pause and stays expired', () => {
  let now = 0;
  const timer = clock(3, () => now);
  assert.equal(clockStatus(timer), 'Ready');
  timer.start();
  now = 1300;
  timer.start();
  assert.equal(formatTime(timer.remaining()), '0:02');
  timer.stop();
  now = 10000;
  assert.equal(clockStatus(timer), 'Clock stopped');
  timer.start();
  now += 1700;
  assert.equal(timer.remaining(), 0);
  assert.equal(clockStatus(timer), 'Time expired');
  timer.start();
  assert.equal(timer.running(), false);
});

test('timekeeper’s call follows the selected score notation', () => {
  assert.equal(globalThis.DraftScoring.expiryCall(false), '“TIME!”');
  assert.equal(globalThis.DraftScoring.expiryCall(true), '“時間です！” (Jikan desu!)');
});
