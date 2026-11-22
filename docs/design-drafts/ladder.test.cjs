const { test } = require('node:test');
const assert = require('node:assert/strict');
require('./ladder.js');
const { matches, dojoCode, displayName } = globalThis.DraftLadder;
const byId = overrides => Object.fromEntries(matches(overrides).map(b => [b.id, b]));

test('sixteen distinct entrants fill eight opening bouts and feed all four quarterfinals', () => {
  const bouts = matches();
  assert.equal(bouts.length, 15);
  assert.equal(new Set(bouts.slice(0, 8).flatMap(b => b.names)).size, 16);
  assert.deepEqual(bouts.slice(8, 12).map(b => b.names), [
    ['Mara Chen', 'Emi Kato'], ['Avery Tsang', 'Min-jae Park'],
    ['Clara Kim', 'Haru Ono'], ['Rowan Fraser', 'Kai Ueda'],
  ]);
  assert.deepEqual(bouts.slice(8, 12).map(b => [b.id,b.state]), [['Q1','live'],['Q2','pending'],['Q3','pending'],['Q4','pending']]);
  assert.deepEqual(bouts[12].names, [null, null]);
  assert.equal(bouts.at(-1).id, 'F');
});

test('dojo codes follow the competitor while results retain their original names', () => {
  const bouts = byId({Q1:{state:'done',winner:'Mara Chen'},Q2:{state:'done',winner:'Avery Tsang'}});
  for (const bout of Object.values(bouts).slice(0, 8)) {
    for (const name of bout.names) assert.ok(dojoCode(name));
  }
  assert.equal(bouts.S1.names[0], 'Mara Chen');
  assert.equal(displayName(bouts.S1.names[0]), 'Mara Chen (UVIC)');
  assert.equal(displayName(bouts.S1.names[1]), 'Avery Tsang (RNB)');
  assert.equal(displayName('Min-jae Park'), 'Min-jae Park (STV)');
  assert.deepEqual(bouts.Q3.names.map(dojoCode), ['UBC','SFU']);
  assert.deepEqual(bouts.Q4.names.map(dojoCode), ['VAN','YOU']);
  const openingCodes = Object.values(bouts).slice(0, 8).flatMap(b => b.names.map(dojoCode));
  for (const code of ['RNF','TOZ','LAN','MK']) assert.ok(openingCodes.includes(code));
  for (const name of ['Winner of Q3', 'Unknown', 'Avery Tsang (RNB)']) {
    assert.equal(dojoCode(name), '');
    assert.equal(displayName(name), name);
  }
});

test('the new pairing assigns ribbons by slot irrespective of the previous side', () => {
  const bouts = byId({Q1:{state:'done', winner:'Emi Kato'}});
  assert.equal(bouts.Q1.names[1], 'Emi Kato');
  assert.deepEqual(bouts.S1.names, ['Emi Kato', null]);
  assert.equal(bouts.R3.names[1], bouts.Q2.names[0]);
});

test('moves, draws and corrections flow through both sides of the final', () => {
  const overrides = {
    Q1:{state:'done',winner:'Mara Chen'}, Q3:{court:'B',state:'done',winner:'Clara Kim'},
    Q2:{state:'done',winner:'Avery Tsang'}, Q4:{state:'done',winner:'Kai Ueda'}, S1:{state:'done',winner:'Avery Tsang'},
    S2:{state:'done',winner:'Clara Kim'},
  };
  const bouts = byId(overrides);
  assert.deepEqual(bouts.F.names, ['Avery Tsang','Clara Kim']);
  assert.equal(bouts.Q3.court, 'B');
  assert.equal(bouts.S2.court, 'C');
  overrides.Q3.winner = null;
  assert.deepEqual(byId(overrides).F.names, ['Avery Tsang',null]);
  overrides.Q3.winner = 'Haru Ono';
  assert.deepEqual(byId(overrides).S2.names, ['Haru Ono','Kai Ueda']);
  assert.equal(byId(overrides).F.names[1], null);
});

test('a late correction changes pending pairings while started bouts keep actual contestants', () => {
  const overrides = {
    Q1:{state:'done',winner:'Emi Kato'}, Q2:{state:'done',winner:'Min-jae Park'},
    S1:{state:'pending',names:['Emi Kato','Avery Tsang']},
  };
  assert.deepEqual(byId(overrides).S1.names, ['Emi Kato','Min-jae Park']);
  overrides.S1.state = 'live';
  assert.deepEqual(byId(overrides).S1.names, ['Emi Kato','Avery Tsang']);
  overrides.S1.state = 'done';
  overrides.S1.winner = 'Avery Tsang';
  assert.equal(byId(overrides).F.names[0], 'Avery Tsang');
});

test('orientation, progress styling and scroll position survive draw updates', () => {
  const fs = require('node:fs');
  const vm = require('node:vm');
  const source = fs.readFileSync(require.resolve('./ladder.js'), 'utf8');
  function element(tag) {
    const el = {
      tag, children: [], style: {}, attrs: {}, className: '', scrollWidth: 800,
      append(...children) { for (const child of children) {this.children.push(child); child.parentNode = this} },
      replaceChildren(...children) {this.children = []; this.append(...children)},
      setAttribute(key, value) {this.attrs[key] = value},
      all() {return [this, ...this.children.flatMap(child => child.all())]},
      querySelector(selector) {return this.all().find(child => child.className.split(' ').includes(selector.slice(1)))},
    };
    el.classList = {add: name => {el.className += ' ' + name}};
    return el;
  }
  function open(storage) {
    const context = vm.createContext({document:{createElement:element},localStorage:storage});
    vm.runInContext(source, context);
    return context.DraftLadder;
  }
  let saved;
  const storage = {getItem:()=>saved, setItem:(_key,value)=>{saved=value}};
  const view = open(storage), host = element('section');
  const completedQ2 = {Q2:{state:'done',winner:'Avery Tsang',score:'1–0'}};
  view.render(host, completedQ2);
  const [bar, panel] = host.children;
  assert.ok(panel.all().some(el => el.textContent === 'Avery Tsang (RNB) won · 1–0'));
  assert.ok(panel.all().some(el => el.textContent === 'Winner of Q3'));
  const [report, bracket, direction] = bar.children;
  const [select] = direction.children;
  assert.equal(direction.hidden, true);
  assert.equal(panel.all().filter(e => e.className.includes('dl-unresolved')).length, 5);
  bracket.onclick();
  assert.equal(direction.hidden, false);
  assert.ok(panel.all().some(el => el.textContent === 'Mara Chen (UVIC)'));
  let scroll = panel.querySelector('.dl-scroll');
  assert.match(scroll.attrs['aria-label'], /final on the right/);
  assert.equal(scroll.scrollLeft, 0);
  assert.equal(panel.querySelector('.dl-heading').style.gridColumn, 1);
  assert.equal(panel.all().filter(e => e.className.includes('dl-incomplete')).length, 3);
  select.value = 'left'; select.onchange();
  scroll = panel.querySelector('.dl-scroll');
  assert.match(scroll.attrs['aria-label'], /final on the left/);
  assert.equal(scroll.scrollLeft, scroll.scrollWidth);
  assert.equal(panel.querySelector('.dl-heading').style.gridColumn, 4);
  scroll.scrollLeft = 110;
  report.onclick(); bracket.onclick();
  view.render(host, {...completedQ2,Q1:{state:'done',winner:'Emi Kato'}});
  assert.equal(panel.querySelector('.dl-scroll').scrollLeft, 110);
  assert.equal(panel.all().filter(e => e.className.includes('dl-incomplete')).length, 2);
  assert.equal(saved, 'left');
  const reopened = element('section');
  open(storage).render(reopened, {}, {view:'ladder'});
  assert.match(reopened.querySelector('.dl-scroll').attrs['aria-label'], /final on the left/);
  const restricted = element('section');
  open({getItem(){throw Error()},setItem(){throw Error()}}).render(restricted, {}, {view:'ladder'});
  const localSelect = restricted.querySelector('.dl-direction').children[0];
  localSelect.value = 'left'; localSelect.onchange();
  assert.ok(restricted.querySelector('.dl-final-left'));
});

test('calling from the middle wraps the skipped bouts in their original order', () => {
  const order = Object.freeze(['Q1', 'Q2', 'Q3', 'Q4']);
  assert.deepEqual(DraftLadder.callFrom(order, 'Q3'), ['Q3','Q4','Q1','Q2']);
  assert.deepEqual(DraftLadder.callFrom(order, 'Q1'), order);
  assert.deepEqual(DraftLadder.callFrom(order, 'unknown'), []);
});

test('reporting orders a court’s pending rows while the ladder preserves the draw', () => {
  const all = matches({
    Q1:{state:'pending',court:'A',parked:true,score:'1–0',queuePosition:2,names:['Mara Chen','Emi Kato']},
    Q2:{queuePosition:3}, Q3:{state:'live'}, Q4:{queuePosition:1},
  });
  const quarters=all.filter(b=>b.round===1);
  assert.deepEqual(DraftLadder.reportingOrder(quarters).map(b=>b.id),['Q3','Q4','Q1','Q2']);
  assert.deepEqual(quarters.map(b=>b.id),['Q1','Q2','Q3','Q4']);
  assert.equal(quarters[0].parked,true);
});

test('consolation slots take the confirmed loser of their assigned opening bout', () => {
  const field = overrides => matches(overrides, {consolation:true});
  const slot = (overrides, id) => field(overrides).find(b => b.id === id);
  assert.equal(field({}).length, 19);
  assert.deepEqual(slot({R8:{state:'live'}}, 'C4').names, ['Tomo Arai', null]);
  assert.deepEqual(slot({R8:{winner:'Jamie Lau'}}, 'C4').names, ['Tomo Arai','Kai Ueda']);
  const fought = {state:'live',names:['Tomo Arai','Jamie Lau']};
  assert.deepEqual(slot({R8:{winner:'Jamie Lau'}, C4:fought}, 'C4').names, fought.names);
});
