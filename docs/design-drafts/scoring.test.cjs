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

test('reset requires a stopped or expired used clock and restores its configured duration', () => {
  let now = 0;
  const timer = clock(75, () => now);
  assert.equal(timer.initialSeconds, 75);
  assert.equal(timer.reset(), false);
  timer.start();
  now += 5400;
  assert.equal(timer.reset(), false);
  assert.equal(timer.remaining(), 70);
  timer.stop();
  assert.equal(timer.reset(), true);
  assert.equal(clockStatus(timer), 'Ready');
  assert.equal(timer.remaining(), 75);
  timer.start();
  now += 75000;
  assert.equal(timer.reset(), true);
  assert.equal(timer.remaining(), 75);
  assert.equal(timer.running(), false);
});

test('the usual score buttons stop at the configured target, including awards from penalties', () => {
  const events = [
    {side:'red', type:'men'}, {side:'white', type:'kote'},
    {side:'white', type:'hansoku'}, {side:'white', type:'hansoku'}
  ];
  const { atPointLimit } = globalThis.DraftScoring;
  assert.equal(atPointLimit(events.slice(0, 2), 1), true);
  assert.equal(atPointLimit(events.slice(0, 3)), false);
  assert.equal(atPointLimit(events), true);
  assert.equal(atPointLimit(events, 3), false);
  events[2].voided = true;
  assert.equal(atPointLimit(events), false);
});
