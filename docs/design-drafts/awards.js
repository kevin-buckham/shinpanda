'use strict';
const DraftAwards=(()=>{
  // Records represent confirmed bouts in individual divisions and whole
  // encounters in team divisions. A missing winner leaves a result open.
  function result(red,white,winner){
    return {names:[red,white],winner,confirmed:!!winner};
  }
  const fixtures=[
    {id:'masters',label:'Masters individual',semis:[
      result('Joanne Leung','Yori Fusa','Joanne Leung'),result('Jae-won Seo','Blair Vincent','Jae-won Seo')],
      final:result('Joanne Leung','Jae-won Seo','Jae-won Seo')},
    {id:'junior-teams',label:'Junior teams',team:true,semis:[
      result('Cedar Juniors','Maple Juniors','Cedar Juniors'),result('Harbour Juniors','Inlet Juniors','Inlet Juniors')],
      final:result('Cedar Juniors','Inlet Juniors','Cedar Juniors')},
    {id:'senior-teams',label:'Senior teams',team:true,semis:[
      result('Maple Seniors','Cedar Seniors','Maple Seniors'),result('Inlet Seniors','Harbour Seniors','Inlet Seniors')],
      final:result('Maple Seniors','Inlet Seniors','Inlet Seniors'),playoff:result('Cedar Seniors','Harbour Seniors',null)},
    {id:'mixed-teams',label:'Mixed teams',team:true,semis:[
      result('Harbour Mixed','Cedar Mixed','Harbour Mixed'),result('Inlet Mixed','Maple Mixed',null)]}
  ];
  function confirmed(record){
    if(!record?.confirmed || record.names.length!==2)return null;
    const [red,white]=record.names;
    if(record.bye && !!red!==!!white && record.winner===(red || white)){
      return {winner:record.winner,loser:null,bye:true};
    }
    if(!red || !white || red===white || !record.names.includes(record.winner))return null;
    return {winner:record.winner,loser:red===record.winner?white:red};
  }
  function conflicts(record,expected){
    return record?.confirmed && (!expected.every(Boolean) || !expected.every(name=>record.names.includes(name)));
  }
  function places(division){
    if(division.pool)return {status:'Awaiting final standings',medals:[null,null,null]};
    const semis=(division.semis || [null,null]).map(confirmed);
    const winners=semis.map(r=>r?.winner),losers=semis.map(r=>r?.loser || null);
    if(division.conflict || conflicts(division.final,winners) || conflicts(division.playoff,losers)){
      return {status:'Review feeders',medals:Array(division.playoff?3:4).fill(null)};
    }
    const final=division.final?.bye?null:confirmed(division.final);
    const bronze=division.playoff?[confirmed(division.playoff)?.winner || null]:losers.filter((_,i)=>!semis[i]?.bye);
    const medals=[final?.winner || null,final?.loser || null,...bronze];
    return {medals,status:medals.every(Boolean)?'Ready':medals.some(Boolean)?'Partial':'Pending'};
  }
  return {fixtures,places};
})();
if(typeof module!=='undefined')module.exports=DraftAwards;
