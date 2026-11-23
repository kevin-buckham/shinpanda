const test = require('node:test');
const assert = require('node:assert/strict');
require('./whiteboard-double.js');
require('./whiteboard-formats.js');
require('./whiteboard-projection.js');
const {plan} = globalThis.WhiteboardFormats;
const {resolve, standings} = globalThis.WhiteboardProjection;
const names = n => Array.from({length:n}, (_,i) => 'Player ' + (i+1));
const score = (red,white,winner) => ({red,white,winner,redPoints:Number(winner === 'red'),whitePoints:Number(winner === 'white')});

test('every non-champion in a double elimination draw leaves with exactly two losses', () => {
  for (let n=2; n<=32; n++) {
    const field = names(n);
    field[0] = 'Winner of B1';
    const draw = plan(field,'double-elimination');
    assert.deepEqual([draw.minBouts,draw.maxBouts],[2*n-2,2*n-1]);
    assert.ok(resolve(draw,() => null).every(b => !b.result));
    for (const reset of [true,false]) {
      const losses = new Map(field.map(name => [name,0]));
      let calls = 0;
      const rows = resolve(draw,(id,red,white) => {
        assert.ok(losses.get(red) < 2 && losses.get(white) < 2);
        assert.notEqual(red,white);
        const winner = id === draw.bouts.at(-2).id ? (reset ? 'white' : 'red') : (calls%3 === 0 ? 'white' : 'red');
        const loser = winner === 'red' ? white : red;
        losses.set(loser,losses.get(loser)+1);
        calls++;
        return score(red,white,winner);
      });
      assert.equal(rows.at(-1).skip,!reset);
      assert.equal(calls,reset ? draw.maxBouts : draw.minBouts);
      assert.equal([...losses.values()].filter(l => l===2).length,n-1);
    }
  }
});

test('a corrected opener displaces an old semifinal card until the actual opponents agree', () => {
  const draw = plan(names(4),'single-elimination');
  const old = resolve(draw,(_id,r,w) => score(r,w,'red'));
  const revised = resolve(draw,(id,r,w) => id === 'B1' ? score(r,w,'white') : old[Number(id.slice(1))-1].result);
  assert.equal(revised.at(-1).red,old[0].white);
  assert.equal(revised.at(-1).result,null);
});

test('rank feeds wait for an organizer to decide ties after equal points and ippon', () => {
  const field = names(6);
  const draw = plan(field,'pools-knockout',{poolCount:2,qualifiers:1});
  const poolResults = (id,r,w) => +id.slice(1) <= 6 ? score(r,w,'draw') : null;
  const unresolved = resolve(draw,poolResults);
  assert.ok(unresolved.at(-1).redTie && !unresolved.at(-1).redDirect);
  const qualified = resolve(draw,poolResults,(pool,rank,candidates) => candidates[rank-1]);
  assert.ok(qualified.at(-1).redDirect && qualified.at(-1).whiteDirect);
  assert.deepEqual(standings(draw,qualified).map(p => p.rows.map(r => r.rank)),[[1,1,1],[1,1,1]]);
  assert.ok(standings(draw,qualified).every(p => p.complete));
});

test('round robin shows standings before and after the final bout', () => {
  const draw = plan(names(3),'round-robin');
  const rows = resolve(draw,(id,r,w) => id === 'B3' ? null : score(r,w,'red'));
  const [pool] = standings(draw,rows);
  assert.equal(pool.complete,false);
  assert.equal(pool.rows.reduce((sum,r)=>sum+r.played,0),4);
  assert.equal(pool.rows.reduce((sum,r)=>sum+r.points,0),6);
  assert.equal(standings(draw,resolve(draw,(_id,r,w)=>score(r,w,'white')))[0].complete,true);
});
