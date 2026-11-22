const { test } = require('node:test');
const assert = require('node:assert/strict');
require('./ladder.js');
const { matches } = globalThis.DraftLadder;
const byId = overrides => Object.fromEntries(matches(overrides).map(b => [b.id, b]));

test('sixteen distinct entrants fill eight opening bouts and feed all four quarterfinals', () => {
  const bouts = matches();
  assert.equal(bouts.length, 15);
  assert.equal(new Set(bouts.slice(0, 8).flatMap(b => b.names)).size, 16);
  assert.deepEqual(bouts.slice(8, 12).map(b => b.names), [
    ['Nao Sato', 'Emi Kato'], ['Aki Mori', 'Ren Ito'],
    ['Yui Noda', 'Haru Ono'], ['Sora Abe', 'Kai Ueda'],
  ]);
  assert.deepEqual(bouts[12].names, [null, 'Aki Mori']);
  assert.equal(bouts.at(-1).id, 'F');
});

test('the new pairing assigns ribbons by slot irrespective of the previous side', () => {
  const bouts = byId({Q1:{state:'done', winner:'Emi Kato'}});
  assert.equal(bouts.Q1.names[1], 'Emi Kato');
  assert.deepEqual(bouts.S1.names, ['Emi Kato', 'Aki Mori']);
  assert.equal(bouts.R3.names[1], bouts.Q2.names[0]);
});

test('moves, draws and corrections flow through both sides of the final', () => {
  const overrides = {
    Q1:{state:'done',winner:'Nao Sato'}, Q3:{court:'B',state:'done',winner:'Yui Noda'},
    Q4:{state:'done',winner:'Kai Ueda'}, S1:{state:'done',winner:'Aki Mori'},
    S2:{state:'done',winner:'Yui Noda'},
  };
  const bouts = byId(overrides);
  assert.deepEqual(bouts.F.names, ['Aki Mori','Yui Noda']);
  assert.equal(bouts.Q3.court, 'B');
  assert.equal(bouts.S2.court, 'C');
  overrides.Q3.winner = null;
  assert.deepEqual(byId(overrides).F.names, ['Aki Mori',null]);
  overrides.Q3.winner = 'Haru Ono';
  assert.deepEqual(byId(overrides).S2.names, ['Haru Ono','Kai Ueda']);
  assert.equal(byId(overrides).F.names[1], null);
});

test('a late correction changes pending pairings while started bouts keep actual contestants', () => {
  const overrides = {
    Q1:{state:'done',winner:'Emi Kato'}, Q2:{state:'done',winner:'Ren Ito'},
    S1:{state:'pending',names:['Emi Kato','Aki Mori']},
  };
  assert.deepEqual(byId(overrides).S1.names, ['Emi Kato','Ren Ito']);
  overrides.S1.state = 'live';
  assert.deepEqual(byId(overrides).S1.names, ['Emi Kato','Aki Mori']);
  overrides.S1.state = 'done';
  overrides.S1.winner = 'Aki Mori';
  assert.equal(byId(overrides).F.names[0], 'Aki Mori');
});
