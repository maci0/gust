import test from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import {naturalStudy,trialRows} from './cache-report.mjs';

// Test inputs only. No generated trial is written to the report directory.
const original=JSON.parse(readFileSync('docs/reports/cache-discovery/fleet-baseline.jsonl','utf8').split('\n')[0]);
const lines=rows=>rows.map(r=>JSON.stringify(r)).join('\n');
function observations(arm,size,pilot,n=pilot?2:10) {
  const rows=[];
  for(let trial=1;trial<=n;trial++) {
    const seed=130000000+size*100000+trial*211+(pilot?50000:0)+
      ((arm==='candidate')===(trial%2===1)?97:0);
    for(const phase of ['first','warm','fresh','edit']) {
      const first=phase==='first', fresh=phase==='fresh';
      const automatic={Arm:arm,Mode:'default',Programs:size,Pilot:pilot,
        Compiles:first?[1,0,0,2]:[0,0,0,0],Hits:fresh?[1,0,0,1]:[0,0,0,0]};
      if([48,96,192,384,768,1024].includes(size))automatic.Workload='json';
      if([80,160,320,640,960].includes(size))automatic.Workload='json-direct';
      rows.push({...original,Trial:trial,Seed:seed,Phase:phase,automatic,workers_requested:4,
        ClientHits:phase==='warm'?size+6:0,WorkerHits:fresh?2:0,RemoteCompiles:first?3:0,
        LocalCompiles:size+6-(first?3:fresh?2:phase==='warm'?size+6:0),
        Workers:first||fresh?2:0,WireSent:first||fresh?24:0,WireReceived:first||fresh?48:0});
    }
  }
  return rows;
}
function local(row) {
  row.LocalCompiles+=row.WorkerHits+row.RemoteCompiles;
  row.WorkerHits=row.RemoteCompiles=row.Workers=row.WireSent=row.WireReceived=0;
  row.automatic.Compiles.fill(0);
  row.automatic.Hits.fill(0);
}
function pair(files,size,pilot,change=()=>{},n) {
  for(const arm of ['baseline','candidate']) {
    const rows=observations(arm,size,pilot,n);
    change(rows,arm);
    files.set((pilot?'pilot-'+size:'natural')+'-'+arm+'.jsonl',lines(rows));
  }
  return files;
}
const passingPilots=()=>pair(new Map(),64,true);
const measured=(change,n)=>pair(passingPilots(),64,false,change,n);

test('reservations, single workers and cache-only hits do not qualify either arm',()=>{
  for(const target of ['baseline','candidate']) {
    for(const mode of ['reservations','hits','one-worker','different-builds','no-replay']) {
      const files=pair(new Map(),64,true,(rows,arm)=>{
        if(arm!==target)return;
        for(const r of rows){
          if(mode==='no-replay') {
            if(r.Phase==='fresh')local(r);
          } else if(r.Phase==='first') {
            if(mode==='reservations')local(r);
            if(mode==='hits'){
              r.WorkerHits=r.RemoteCompiles;
              r.RemoteCompiles=0;
              r.automatic.Hits=r.automatic.Compiles;
              r.automatic.Compiles=[0,0,0,0];
            }
            if(mode==='one-worker'||mode==='different-builds'){
              r.Workers=1;
              r.automatic.Compiles=mode==='different-builds'&&r.Trial===2?[0,0,3,0]:[3,0,0,0];
            }
          }
        }
      });
      const audit=naturalStudy(files);
      assert.equal(audit.naturalStatus,'pilots');
      assert.equal(audit.pilots[0][target].length,8);
      assert.deepEqual(audit.natural,{baseline:[],candidate:[]});
      assert.throws(()=>naturalStudy(pair(files,64,false)),/Both pilot arms/);
    }
  }
});

test('select only the first jointly qualified size and retain prior pilot attempts',()=>{
  const files=pair(new Map(),64,true,rows=>rows.forEach(local));
  pair(files,128,true);
  pair(files,128,false);
  assert.deepEqual(naturalStudy(files).pilots.map(p=>p.size),[64,128]);
  for(const name of files.keys()) {
    const missing=new Map(files);
    missing.delete(name);
    assert.throws(()=>naturalStudy(missing),/Missing/);
  }
  assert.throws(()=>naturalStudy(pair(new Map(),128,true)),/out-of-order/);
  assert.throws(()=>naturalStudy(pair(passingPilots(),128,true)),/out-of-order/);
  assert.throws(()=>naturalStudy(pair(passingPilots(),128,false)),/invalid observation/);
  assert.throws(()=>naturalStudy(pair(new Map(),64,true,undefined,3)),/two pilot/);
  assert.throws(()=>naturalStudy(new Map([['pilot-1024-baseline.jsonl','']])),/out-of-order/);
});

test('a JSON workload cannot replace, skip, or be mixed with earlier pilots',()=>{
  const files=new Map();
  const fail=rows=>rows.forEach(local);
  for(const size of [64,128,256,512])pair(files,size,true,fail);
  for(const size of [48,96,192,384,768,1024]) {
    const matched=pair(pair(new Map(files),size,true),size,false);
    const study=naturalStudy(matched);
    assert.equal(study.pilots.at(-1).size,size);
    assert.equal(study.natural.candidate[0].automatic.Workload,'json');
    pair(files,size,true,fail);
  }
  assert.equal(naturalStudy(files).naturalStatus,'pilots');
  const change=(size,workload)=>{
    const trials=observations('baseline',size,true);
    trials[1].automatic.Workload=workload;
    return ()=>trialRows(lines(trials),'baseline','natural',size,true);
  };
  assert.throws(change(48,undefined),/invalid observation/);
  assert.throws(change(96,'other'),/invalid observation/);
  assert.throws(change(64,'json'),/invalid observation/);
  assert.throws(()=>naturalStudy(pair(new Map(),48,true)),/out-of-order/);
  assert.throws(change(80,'json'),/invalid observation/);
  assert.throws(change(48,'json-direct'),/invalid observation/);
  assert.throws(()=>naturalStudy(pair(new Map(),80,true)),/out-of-order/);
  for(const size of [80,160,320,640,960]){
    const study=naturalStudy(pair(pair(new Map(files),size,true),size,false));
    assert.equal(study.natural.candidate[0].automatic.Workload,'json-direct');
    pair(files,size,true,fail);
  }
});

test('cohort must independently demonstrate distribution including an early compilation',()=>{
  for(const target of ['baseline','candidate']) {
    for(const mode of ['all-local','late','one-worker','minority','no-replay']) {
      const files=measured((rows,arm)=>{
        if(arm!==target)return;
        for(const r of rows){
          if(mode==='no-replay' && r.Phase==='fresh')local(r);
          if(r.Phase!=='first')continue;
          if(mode==='one-worker'){
            r.Workers=1;
            r.automatic.Compiles=[0,3,0,0];
          }
          if(mode==='all-local'||(mode==='late'&&r.Trial<=5)||(mode==='minority'&&r.Trial>4))local(r);
        }
      });
      assert.throws(()=>naturalStudy(files),new RegExp(target+' (failed|did not)'));
    }
  }
});

test('keep local-only trials, match full blocks and distinguish partial evidence',()=>{
  const result=naturalStudy(measured(rows=>{
    for(const r of rows)if(r.Trial%2===0)local(r);
  }));
  assert.equal(result.naturalStatus,'incomplete');
  assert.equal(result.natural.candidate.length,40);
  assert.equal(result.natural.candidate[4].RemoteCompiles,0);
  assert.equal(naturalStudy(measured(undefined,100)).naturalStatus,'complete');
  for(const n of [1,9,11,99,101])assert.throws(()=>naturalStudy(measured(undefined,n)));
  assert.throws(()=>naturalStudy(measured((rows,arm)=>{
    if(arm==='candidate')rows.splice(0,4);
  })),/invalid observation/);
  assert.throws(()=>naturalStudy(measured((rows,arm)=>{
    if(arm==='baseline')rows.splice(0,4,...rows.slice(4,8));
  })),/invalid observation/);
  assert.throws(()=>naturalStudy(measured((rows,arm)=>{
    if(arm==='candidate')rows.splice(40);
  },20)),/matching blocks/);
});

test('reject routing overrides, invalid worker evidence and extra fields',()=>{
  const sample=observations('baseline',64,false);
  const first=sample[0], e=first.automatic;
  const reject=r=>assert.throws(()=>trialRows(lines([r,...sample.slice(1)]),'baseline','natural',64));
  for(const change of [{Mode:'remote'},{Arm:'candidate'},{Programs:128},{Pilot:true},{Name:'VM'},
    {Hits:[0,0,0,1]},{Compiles:[1,2]},{Compiles:[1,1,-1,2]},{Compiles:[1,1.5,0,.5]},
    {Compiles:[0,0,0,3]},{Compiles:[2,0,0,2]}]) reject({...first,automatic:{...e,...change}});
  for(const change of [{automatic:undefined},{Passes:1},{workers_requested:1},{workers_requested:5},
    {Workers:0},{Workers:3},{WireSent:0},{result_lookups:1},{directory_requests:1},
    {Phase:'fresh'},{Seed:original.Seed},{path:'invalid'}])reject({...first,...change});
  assert.throws(()=>trialRows(lines(sample),'baseline','remote'));
  assert.throws(()=>trialRows(lines(sample),'baseline','other'));
});

test('legacy data cannot relabel reservations as returning workers',()=>{
  const rows=readFileSync('docs/reports/cache-discovery/fleet-baseline.jsonl','utf8')
    .split('\n').slice(0,4).map(line=>JSON.parse(line));
  for(const change of [{Workers:1},{WireReceived:1},{directory_sent_bytes:1},
    {RemoteCompiles:1,LocalCompiles:13},{result_misses:1},{result_fetches:1}]) {
    assert.throws(()=>trialRows(lines([{...rows[0],...change},...rows.slice(1)]),'baseline','fleet'));
  }
});
