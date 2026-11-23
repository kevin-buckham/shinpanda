const test = require('node:test');
const assert = require('node:assert/strict');
require('./whiteboard-teams.js');
const {project} = globalThis.WhiteboardTeams;
const lineup = format => ({format,red:['A','B','C','D','E'],white:['F','G','H','I','J'],representatives:{}});
const result = winner => ({winner,redPoints:Number(winner==='red'),whitePoints:Number(winner==='white')});

test('a fixed practice has five individual scorecards and no team award',() => {
  const team = lineup('practice');
  const played = project(team,0,() => result('red'));
  assert.equal(played.minBouts,5);
  assert.doesNotMatch(played.message,/wins the encounter/);
  team.red[2] = 'Reserve';
  const revised = project(team,0,id => played.rows.find(r=>r.id===id)?.result);
  assert.deepEqual(revised.rows.map(r=>Boolean(r.result)),[true,true,false,true,true]);
});

test('fixed competition uses wins, ippon, then a representative when needed',() => {
  const team = lineup('competition');
  const scores = ['red','red','white','white','draw'].map(result);
  function run() {let i=0; return project(team,0,()=>scores[i++]);}
  assert.equal(run().tied,true);
  assert.equal(run().minBouts,6);
  scores[0].redPoints++;
  assert.match(run().message,/Red wins/);
  scores[0].redPoints--;
  team.representatives = {red:4,white:1};
  scores.push(result('white'));
  assert.match(run().message,/White wins the representative/);
});

test('kachinuki advances both lines on a draw and keeps a winner on court', () => {
  const team = lineup('kachinuki');
  const scores = [result('red'),result('draw')];
  let i=0;
  const live = project(team,0,()=>scores[i++]);
  assert.deepEqual(live.rows.map(r=>[r.red,r.white]),[['A','F'],['A','G'],['B','H']]);
  assert.deepEqual([live.minBouts,live.maxBouts],[5,9]);
  team.draw = true;
  assert.match(project(team,0,()=>result('draw')).message,/recorded as a draw/);
});
