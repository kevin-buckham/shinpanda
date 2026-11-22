const test=require('node:test');
const assert=require('node:assert/strict');
const {places,fixtures}=require('./awards.js');
const junior=fixtures.find(d=>d.id==='junior-teams');
test('shared bronze follows both confirmed team semifinals',()=>{
  const result=places(junior);
  assert.deepEqual(result.medals,['Cedar Juniors','Inlet Juniors','Maple Juniors','Harbour Juniors']);
  assert.equal(result.status,'Ready');
});
test('playoff bronze waits for its own encounter',()=>{
  const senior=fixtures.find(d=>d.id==='senior-teams');
  assert.deepEqual(places(senior).medals,['Inlet Seniors','Maple Seniors',null]);
});
test('a changed feeder holds the division for review',()=>{
  const division=structuredClone(junior);
  division.semis[0].winner='Maple Juniors';
  assert.equal(places(division).status,'Review feeders');
  assert.deepEqual(places(division).medals,[null,null,null,null]);
});
test('unconfirmed, drawn, bye and nonparticipant results yield no medals',()=>{
  for(const change of [{winner:null},{confirmed:false},{names:['Cedar Juniors',null]},{winner:'Other'}]){
    const division=structuredClone(junior);
    Object.assign(division.semis[0],change);
    assert.ok(!places(division).medals.includes('Maple Juniors'));
    assert.notEqual(places(division).status,'Ready');
  }
});
test('pool samples wait for final standings',()=>{
  assert.deepEqual(places({pool:true}),{status:'Awaiting final standings',medals:[null,null,null]});
});
test('confirmed third-place playoff replaces shared bronze',()=>{
  const division=structuredClone(fixtures.find(d=>d.id==='senior-teams'));
  Object.assign(division.playoff,{confirmed:true,winner:'Harbour Seniors'});
  assert.deepEqual(places(division),{medals:['Inlet Seniors','Maple Seniors','Harbour Seniors'],status:'Ready'});
});
test('a recorded semifinal bye advances the entrant and leaves no bronze recipient',()=>{
  const division=structuredClone(fixtures[0]);
  Object.assign(division.semis[0],{names:['Joanne Leung',null],bye:true});
  assert.deepEqual(places(division),{status:'Ready',medals:['Jae-won Seo','Joanne Leung','Blair Vincent']});
});
