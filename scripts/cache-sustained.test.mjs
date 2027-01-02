import test from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import {sustainedScreen} from './cache-report.mjs';

const read=()=>readFileSync('docs/reports/cache-discovery/sustained.jsonl','utf8');
const lines=rows=>rows.map(r=>JSON.stringify(r)).join('\n');
const first=()=>read().trim().split('\n').slice(0,2).map(line=>JSON.parse(line));

test('the published pilot includes every size and keeps the wider queue separate',()=>{
  const {builds,confirm,rejected}=sustainedScreen(read());
  assert.ok(rejected && !confirm);
  assert.equal(builds.length,10);
  const defaults=builds.filter(r=>r.automatic.Mode==='default');
  for(const [arm,wins,hits,actionBytes,directoryBytes] of [
    ['baseline',205,0,1581,0],['candidate',193,16,298581,1536547]
  ]){
    const rows=defaults.filter(r=>r.automatic.Arm===arm);
    const sum=k=>rows.reduce((n,r)=>n+r[k],0);
    assert.equal(sum('local'),7679);
    assert.equal(sum('remote'),1);
    assert.equal(sum('LocalOvertakes'),wins);
    assert.equal(sum('WorkerHits'),hits);
    assert.equal(sum('WireSent')+sum('WireReceived'),actionBytes);
    assert.equal(sum('directory_sent_bytes')+sum('directory_received_bytes'),directoryBytes);
    assert.ok(rows.every(r=>!r.passes && r.workers_requested===4));
  }
  const wider=builds.filter(r=>r.automatic.Mode==='j64');
  assert.deepEqual(wider.map(r=>r.vms),[[12,13,8,11],[3,7,2,2]]);
  assert.deepEqual(wider.map(r=>r.LocalOvertakes),[336,334]);
  assert.deepEqual(wider.map(r=>r.remote),[44,14]);
  assert.ok(wider.every(r=>!r.passes));
});

// Generate cases in memory only. Positions identify accepted new programs.
function build(i,counts=[0,0,0,0]){
  const k=Math.floor(i/2), j=i%2;
  const size=[512,1024,2048,4096,1024][k];
  const r=first()[0];
  r.Trial=k+1;
  r.Seed=600000000+211*k+97*j;
  r.automatic.Arm=['baseline','candidate'][(j+k)%2];
  r.automatic.Mode=k===4?'j64':'default';
  r.automatic.Programs=size;
  r.automatic.Compiles=counts;
  r.Workers=counts.filter(Boolean).length;
  r.WireSent=r.WireReceived=r.Workers*32;
  r.LocalOvertakes=0;
  const remote=counts.map((n,p)=>String(p+1).repeat(n)).join('');
  r.RemoteCompiles=remote.length;
  r.LocalCompiles=size+6-r.RemoteCompiles;
  r.Placement=remote.padEnd(size,'L');
  return r;
}

test('pilot observations are ordered, numerically complete and anonymous',()=>{
  const pilot=sustainedScreen(read());
  assert.ok(pilot.builds.length>=2);
  assert.equal(pilot.builds[0].remote,0);
  assert.equal(pilot.builds[1].remote,0);
  assert.equal(pilot.builds[1].WorkerHits,4);
  assert.equal(pilot.builds[1].passes,false);
  for(const change of [
    r=>r.pop(), r=>r.reverse(), r=>r.push(build(4),build(5)),
    r=>r[0].Seed++, r=>r[0].Retries++, r=>r[0].LocalOvertakes=513,
    r=>r[0].Placement='1'+r[0].Placement.slice(1), r=>r[0].Placement+='L',
    r=>r[0].Placement='x'.repeat(512), r=>r[0].automatic.Workload='json-direct',
    r=>r[0].automatic.Mode='remote', r=>r[1].automatic.Compiles[0]++,
    r=>r[1].automatic.Hits[0]++, r=>r[1].host='private', r=>r[0].automatic.name='private',
    r=>r[0].confirmed=true, r=>r[0].CPUUS=-1
  ]){
    const rows=first();
    change(rows);
    assert.throws(()=>sustainedScreen(lines(rows)),String(change));
  }
});

test('both arms must pass independently and only qualify for confirmation',()=>{
  const pass=[32,32,32,32];
  const pair=[build(0,pass),build(1,pass)];
  assert.equal(sustainedScreen(lines(pair)).confirm,true);
  assert.throws(()=>sustainedScreen(lines([...pair,build(2),build(3)])),/joint pass/);
  for(const counts of [[32,32,32,31],[128,0,0,0],[32,32,64,0]]){
    for(const i of [0,1]){
      const rows=[...pair];
      rows[i]=build(i,counts);
      assert.equal(sustainedScreen(lines(rows)).confirm,false);
    }
  }
  const rows=Array.from({length:8},(_,i)=>build(i));
  const diagnostic=[100,100,100,100];
  const s=sustainedScreen(lines([...rows,build(8,diagnostic),build(9,diagnostic)]));
  assert.equal(s.confirm,false);
  assert.equal(s.rejected,true);
  assert.equal(s.builds.at(-1).passes,false);
});
