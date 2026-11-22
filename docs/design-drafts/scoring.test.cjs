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

test('future division settings are independent of other divisions and prepared bout clocks', () => {
  const [open, junior] = DraftScoring.divisions;
  const initial = [junior.regulationSeconds, junior.enchoSeconds];
  const bout = junior.createClock();
  const next = [91, 44];
  try {
    assert.equal(junior.configure(...next), true);
    assert.deepEqual([bout.regulationSeconds, bout.enchoSeconds], initial);
    assert.equal(junior.createClock().initialSeconds, 91);
    assert.equal(open.regulationSeconds, 180);
    assert.equal(junior.configure(90, 0), false);
    assert.equal(junior.regulationSeconds, 91);
  } finally { junior.configure(...initial); }
});

test('editing a stopped period preserves elapsed time even across shorter and longer limits', () => {
  let time = 0;
  const timer = clock(120, () => time);
  timer.start();
  time = 12500;
  assert.equal(timer.configure(20, 30), false);
  timer.stop();
  assert.equal(timer.configure(10, 30), true);
  assert.equal(timer.remaining(), 0);
  assert.equal(timer.configure(20, 30), true);
  assert.equal(timer.remaining(), 8);
  assert.equal(timer.prepareEncho(0), true);
  assert.equal(timer.remaining(), 30);
  timer.start();
  assert.equal(timer.prepareEncho(0), false);
  time += 3000;
  timer.stop();
  timer.reset();
  assert.deepEqual([timer.period, timer.remaining(), timer.enchoNumber], ['encho', 30, 1]);
});

test('encho counts the deciding scoring mark, including carried penalties and corrections', () => {
  const timer = clock();
  const events = [{side:'red', type:'hansoku'}];
  timer.prepareEncho(events.length);
  events.push({side:'red', type:'hansoku'});
  assert.equal(timer.atPointLimit(events), true);
  events[1].voided = true;
  assert.equal(timer.atPointLimit(events), false);
  timer.prepareEncho(events.length);
  events[1].voided = false;
  assert.equal(timer.atPointLimit(events), true);
});

test('pulse is issued once per expiry, and a fresh start rearms it', () => {
  let time = 0;
  const timer = clock(1, () => time);
  const first = {dataset:{}}, other = {dataset:{}};
  timer.start(); time = 1100;
  DraftScoring.paintClock(first, timer);
  assert.equal(first.dataset.expiryPulse, 'true');
  DraftScoring.paintClock(first, timer);
  assert.equal(first.dataset.expiryPulse, 'true');
  DraftScoring.paintClock(other, timer);
  assert.equal(other.dataset.expiryPulse, undefined);
  DraftScoring.paintClock(first, null);
  assert.deepEqual(first.dataset, {});
  timer.reset(); timer.start(); time += 1100;
  DraftScoring.paintClock(other, timer);
  assert.equal(other.dataset.expiryPulse, 'true');
  assert.equal(other.dataset.clockState, 'Time expired');
});

test('correcting regulation leaves a later golden point in encho until that point is undone', () => {
  const timer = clock();
  const calls = [{side:'red', type:'men'}, {side:'white', type:'kote'}];
  timer.prepareEncho(calls.length);
  calls.push({side:'white', type:'do'});
  calls[1].voided = true;
  assert.equal(timer.atPointLimit(calls), true);
  assert.equal(marks(calls)[2].first, true);
  calls[2].voided = true;
  assert.equal(timer.atPointLimit(calls), false);
  assert.equal(timer.enchoNumber, 1);
  calls.push({side:'red', type:'kote'});
  assert.equal(timer.atPointLimit(calls), true);
});

test('the higher displayed score suggests its outcome and tied quarters need a decision', () => {
  const { suggestedResult } = globalThis.DraftScoring;
  assert.equal(suggestedResult(2, 1, 'A', 'B'), 'A');
  assert.equal(suggestedResult(0, 1, 'A', 'B'), 'B');
  assert.equal(suggestedResult(1, 1, 'A', 'B'), '');
  assert.equal(suggestedResult(0, 0, 'A', 'B'), '');
});

test('BC division timing and unlimited periods are independent bout settings', () => {
  const [open,,, senior] = DraftScoring.divisions;
  let time = 0;
  const timer = open.createClock(() => time);
  assert.deepEqual([timer.regulationSeconds, timer.enchoSeconds, timer.enchoPolicy], [180, 120, 'single']);
  assert.equal(senior.createClock().enchoPolicy, 'unlimited');
  assert.equal(timer.configure(180, 180, 'unlimited'), true);
  assert.equal(open.enchoSeconds, 120);
  assert.equal(open.enchoPolicy, 'single');
  const calls = [{side:'white', type:'men'}, {side:'red', type:'do'}];
  for (let period = 1; period <= 3; period++) {
    assert.equal(timer.prepareEncho(calls.length), true);
    assert.deepEqual([timer.remaining(), timer.running(), timer.enchoNumber], [180, false, period]);
    timer.start();
    time += 181000;
    assert.deepEqual([timer.remaining(), timer.running()], [0, false]);
    const panel = {dataset:{}};
    DraftScoring.paintClock(panel, timer);
    assert.equal(panel.dataset.expiryPulse, 'true');
    assert.equal(timer.atPointLimit(calls), false);
  }
  calls.push({side:'white', type:'kote'});
  assert.equal(timer.atPointLimit(calls), true);
});

test('advancing an unfinished encho requires the referee-called period control', () => {
  require('./timer-settings.js');
  for (const policy of ['single', 'unlimited']) {
    let time = 0;
    const timer = clock(180, () => time);
    timer.configure(180, 120, policy);
    const button = {setAttribute() {}};
    const host = {append() {}};
    const document = globalThis.document;
    globalThis.document = {createElement: () => button};
    function label() {
      DraftTimerSettings.attach(host, {clock: timer, canEncho: () => true});
      return button.textContent;
    }
    try {
      assert.equal(label(), 'Prepare encho');
      timer.prepareEncho(0);
      assert.equal(label(), 'Record referee-called period');
      timer.start();
      time += 30000;
      timer.stop();
      assert.equal(label(), 'Record referee-called period');
      timer.start();
      time += 90000;
      assert.equal(label(), policy === 'single' ? 'Record extra encho' : 'Prepare encho');
    } finally {
      if (document === undefined) delete globalThis.document;
      else globalThis.document = document;
    }
  }
});

test('scoreline places penalty awards in point order and shows only outstanding hansoku', () => {
  const { scoreline } = DraftScoring;
  const events = [
    { side: 'white', type: 'hansoku' },
    { side: 'white', type: 'men' },
    { side: 'red', type: 'hansoku' },
    { side: 'white', type: 'hansoku' },
    { side: 'red', type: 'do' },
  ];
  assert.deepEqual(scoreline(events), {
    points: [
      { side: 'white', type: 'men', first: true },
      { side: 'red', type: 'penalty', first: true },
      { side: 'red', type: 'do', first: false },
    ],
    hansoku: { red: true, white: false },
  });
  events[0].voided = true;
  events[1].voided = true;
  assert.deepEqual(scoreline(events), {
    points: [{ side: 'red', type: 'do', first: true }],
    hansoku: { red: true, white: true },
  });
});

test('bout circling follows the opening effective ippon through corrections', () => {
  const events = [
    {side:'white', type:'hansoku'}, {side:'white', type:'hansoku'},
    {side:'white', type:'do'}, {side:'red', type:'men'},
  ];
  assert.equal(marks(events, 'bout')[1].awardFirst, true);
  assert.deepEqual(DraftScoring.scoreline(events, 'bout').points.map(p => p.first), [true, false, false]);
  events[0].voided = true;
  assert.deepEqual(DraftScoring.scoreline(events, 'bout').points.map(p => p.first), [true, false]);
});
