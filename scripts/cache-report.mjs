import {existsSync, mkdirSync, readdirSync, readFileSync, writeFileSync} from 'node:fs';
import {resolve} from 'node:path';
import {fileURLToPath} from 'node:url';

const read = path => readFileSync(path, 'utf8');
const root = 'docs/reports/cache-discovery';
const phases = ['first','warm','fresh','edit'];
const fields = ('Trial Seed Phase ClientHits WorkerHits RemoteCompiles LocalCompiles Passes Retries Workers Sent Received WireSent WireReceived ' +
  'directory_requests directory_sent_bytes directory_received_bytes result_lookups result_fetches result_misses result_hits workers_requested ' +
  'WallUS CPUUS PeakKiB InBlocks OutBlocks').split(' ');

const arms = ['baseline', 'candidate'];
const jsonSizes = [48, 96, 192, 384, 768, 1024];
const directSizes=[80,160,320,640,960];
const sizes = [64, 128, 256, 512, ...jsonSizes,...directSizes];
const automaticFields = ['Arm','Mode','Programs','Pilot','Compiles','Hits'];
const count = n => Number.isSafeInteger(n) && n >= 0;
const exactKeys = (obj, keys) => obj && typeof obj === 'object' &&
  Object.keys(obj).length === keys.length && keys.every(k => Object.hasOwn(obj,k));

function validPlacement(r,side,size,pilot,mode='default',workload) {
  const e=r.automatic;
  const json=workload||jsonSizes.includes(size)||directSizes.includes(size);
  if (!exactKeys(e,json?[...automaticFields,'Workload']:automaticFields) ||
      (json && e.Workload!==(workload??(directSizes.includes(size)?'json-direct':'json'))) || e.Arm!==side || e.Mode!==mode ||
      e.Programs!==size || e.Pilot!==pilot) return false;
  for (const list of [e.Compiles,e.Hits]) {
    if (!Array.isArray(list) || list.length!==4 || !list.every(count)) return false;
  }
  const total=list=>list.reduce((n,v)=>n+v,0);
  return total(e.Compiles)===r.RemoteCompiles && total(e.Hits)===r.WorkerHits &&
    e.Compiles.filter((c,i)=>c>0 || e.Hits[i]>0).length===r.Workers;
}

function invalidCounts(r,size,side){
  return fields.some(k => k!=='Phase' && !count(r[k])) ||
    r.ClientHits+r.WorkerHits+r.RemoteCompiles+r.LocalCompiles+r.Passes !== size+6 ||
    r.Passes===size+6 || !r.WallUS || r.workers_requested>4 || r.Workers>r.workers_requested ||
    r.Workers>r.WorkerHits+r.RemoteCompiles || (!r.Workers && (r.WorkerHits || r.RemoteCompiles)) ||
    (r.Workers ? !r.WireSent || !r.WireReceived : r.Sent || r.Received || r.WireSent || r.WireReceived) ||
    (['first','fresh'].includes(r.Phase) && r.ClientHits) ||
    (side==='baseline' && r.directory_requests) ||
    (!r.directory_requests && (r.directory_sent_bytes || r.directory_received_bytes || r.result_lookups)) ||
    (!r.result_lookups && r.result_fetches) || r.result_misses>r.result_fetches ||
    r.result_hits>r.WorkerHits || (r.result_hits && !r.result_fetches);
}

// Read only the public numeric counters and the explicitly enumerated fields.
// The four VM positions are anonymous and apply only within this experiment.
export function trialRows(source, side, route, size=8, pilot=false) {
  const natural=route==='natural';
  if (!arms.includes(side) || (natural ? !sizes.includes(size) :
      !['control','remote','fleet'].includes(route) || size!==8 || pilot)) {
    throw Error('Unknown study or workload');
  }
  const keys=natural ? [...fields,'automatic'] : fields;
  const rows = source.trim().split('\n').map(line => JSON.parse(line));
  if (rows.length % 4 || rows.length > 400 || (pilot && rows.length!==8)) {
    throw Error('Expected four phases per trial, two pilot trials or up to 100 measured trials');
  }
  rows.forEach((r,i) => {
    const trial = Math.floor(i/4)+1;
    const base = natural ? 130000000+size*100000+trial*211+(pilot?50000:0) :
      (route==='remote'?79700000:70000000)+trial*194;
    const seed = base+((trial%2===1) === (side==='candidate') ? 97 : 0);
    if (!exactKeys(r,keys) || invalidCounts(r,size,side) ||
        r.Trial !== trial || r.Seed !== seed || r.Phase !== phases[i%4] ||
        (natural && !validPlacement(r,side,size,pilot))) {
      throw Error(route+' '+side+' invalid observation at line '+(i+1));
    }
  });
  return rows;
}

// A passing screen only authorizes CPU confirmation. This format cannot
// represent a confirmed cohort or a single measured pair.
export function sustainedScreen(source) {
  const sizes=[512,1024,2048,4096,1024];
  const rows=source.trim().split('\n').map(line=>JSON.parse(line));
  if(rows.length%2 || rows.length>2*sizes.length) throw Error('Expected complete sustained pilot pairs');
  const keys=[...fields,'automatic','Placement','LocalOvertakes'];
  let confirm=false;
  const builds=rows.map((r,i)=>{
    const k=Math.floor(i/2), j=i%2, size=sizes[k], side=arms[(k+j)%2];
    const mode=k===4?'j64':'default';
    if(!exactKeys(r,keys) || invalidCounts(r,size,side) || r.Phase!=='first' ||
       r.Trial!==k+1 || r.Seed!==600000000+211*k+97*j || r.Passes || r.Retries ||
       !validPlacement(r,side,size,true,mode,'json') || !count(r.LocalOvertakes) ||
       typeof r.Placement!=='string' || r.Placement.length!==size || /[^L1234]/.test(r.Placement))
      throw Error('Invalid sustained pilot at line '+(i+1));
    const places=[0,0,0,0,0];
    for(const c of r.Placement) places[c==='L'?0:Number(c)]++;
    const [local,...vms]=places, remote=size-local;
    if(local>r.LocalCompiles || r.LocalOvertakes>local || vms.some((n,p)=>n>r.automatic.Compiles[p]))
      throw Error('Inconsistent numbered program counts');
    const passes=mode==='default' && vms.every(n=>n>0) && remote*4>=size;
    return {...r,local,vms,remote,passes};
  });
  for(let i=0;i<builds.length;i+=2){
    if(confirm) throw Error('Unexpected pilot after a joint pass');
    confirm=builds[i].passes && builds[i+1].passes;
  }
  return {builds,confirm,rejected:!confirm && builds.length>=8};
}

// Reservations and cache hits alone are insufficient. Both workers must
// compile in the same first build, even if the other trial stayed local.
function distributed(rows) {
  const first=rows.filter(r=>r.Phase==='first');
  return first.some(r=>r.automatic.Compiles.filter(n=>n>0).length>=2) &&
    first.filter(r=>r.RemoteCompiles>0).length*2>=first.length &&
    rows.some(r=>r.Phase==='fresh' && r.Workers>0);
}

// Retain every failed pilot and choose the first qualifying size. Reject a
// mismatched pair, a skipped attempt or a subsequent change of workload.
export function naturalStudy(files) {
  const pilots=[];
  const natural={baseline:[],candidate:[]};
  const pending=new Set(files.keys());
  function pair(prefix,size,pilot) {
    const result={};
    for(const arm of arms) {
      const name=prefix+'-'+arm+'.jsonl';
      if (!pending.delete(name)) throw Error('Missing '+name);
      result[arm]=trialRows(files.get(name),arm,'natural',size,pilot);
    }
    return result;
  }
  let selected;
  for(const size of sizes) {
    const prefix='pilot-'+size;
    if(!arms.some(arm=>pending.has(prefix+'-'+arm+'.jsonl'))) break;
    const sample=pair(prefix,size,true);
    pilots.push({size,...sample});
    if(arms.every(arm=>distributed(sample[arm]))) {
      selected=size;
      break;
    }
  }
  let naturalStatus='pilots';
  if(arms.some(arm=>pending.has('natural-'+arm+'.jsonl'))) {
    if(!selected) throw Error('Both pilot arms must demonstrate automatic distribution');
    Object.assign(natural,pair('natural',selected,false));
    const n=natural.baseline.length;
    if(n!==natural.candidate.length || n%40) throw Error('Publish complete matching blocks of ten trials');
    for(const arm of arms) {
      const rows=natural[arm];
      if(!rows.some(r=>r.Trial<=5 && r.Phase==='first' && r.RemoteCompiles>0)) {
        throw Error(arm+' failed the first five trials');
      }
      if(!distributed(rows)) throw Error(arm+' did not demonstrate automatic distribution');
    }
    naturalStatus=n===400?'complete':'incomplete';
  }
  if(pending.size) throw Error('Unexpected or out-of-order pilot or cohort file');
  return {pilots,natural,naturalStatus};
}

// Only materialize the two fresh-client diagnostics and their numeric metrics.
export function placement(rows) {
  return Object.fromEntries(['scarce','only-B'].map(phase=>{
    const matches=rows.filter(r=>r.phase===phase);
    const objects=matches[0]?.objects;
    if(matches.length!==1 || objects?.length!==2) throw Error('Missing placement for '+phase);
    const caseRows=['add','mul'].map(name=>{
      const obj=objects.find(o=>o.name===name);
      if(obj?.event!=='remote' || !['A','B'].includes(obj.worker) || typeof obj.cached!=='boolean' ||
         ![obj.sent_bytes,obj.wire_sent_bytes,obj.wire_received_bytes].every(v=>Number.isSafeInteger(v)&&v>=0))
        throw Error('Invalid placement for '+name);
      return {name,worker:obj.worker,hit:obj.cached,source:obj.sent_bytes,wire:obj.wire_sent_bytes+obj.wire_received_bytes};
    });
    return [phase,caseRows];
  }));
}

export function scaleTable(report) {
  const section=report.split('### Matching with simulated enrollment\n')[1]?.split('\n### ')[0];
  if(!section) throw Error('Missing simulated enrollment section');
  const results=section.split('\n').filter(s=>/^\| \d/.test(s)).map(s=>{
    const [positions,samples,median,bytes,allocations]=s.split('|').slice(1,-1).map(x=>x.trim());
    const ns=samples.split(', ').map(Number);
    const count=Number(positions.replaceAll(',',''));
    if(ns.length!==3 || ns.some(n=>!Number.isFinite(n)||n<=0) || ns.sort((a,b)=>a-b)[1]!==Number(median) ||
       ![count,Number(bytes),Number(allocations)].every(x=>Number.isSafeInteger(x)&&x>0)) throw Error('Bad simulated measurement');
    return {count,ns,median:Number(median),bytes:Number(bytes),allocations:Number(allocations)};
  });
  if(results.map(r=>r.count).join(',')!=='2,10000,100000,1000000,10000000,100000000,1000000000')
    throw Error('Unexpected simulated enrollment sizes');
  return results;
}

export function directoryTable(csv) {
  const [header,...rows]=csv.trim().split('\n');
  if(header!=='experiment,range_or_copies,run,iterations,ns_per_lookup,records,requests,heap_bytes,allocations')
    throw Error('Unknown directory measurements');
  const samples={range:{},copies:{}};
  for(const row of rows){
    const [type,...fields]=row.split(',');
    const [size,run,iterations,ns,records,pages,bytes,allocs]=fields.map(Number);
    if(!Object.hasOwn(samples,type)||fields.length!==8||!fields.every(n=>Number.isSafeInteger(+n)&&+n>0)||
      iterations!==200||records!==(type==='range'?3:size)||pages!==1+Math.floor(records/16))
      throw Error('Invalid directory sample');
    const group=samples[type][size]??=[];
    if(group.length+1!==run) throw Error('Missing or duplicate directory run');
    group.push({ns,records,pages,bytes,allocs});
  }
  for(const group of Object.values(samples)) {
    if(!Object.keys(group).length||Object.values(group).some(list=>list.length!==3)) throw Error('Incomplete directory samples');
  }
  return samples;
}

export function build() {
  const revisions=JSON.parse(read(root+'/revisions.json'));
  if (Object.entries(revisions).some(([k,v])=>!['baseline','candidate'].includes(k)||typeof v!=='string'||!/^\w{40}$/.test(v)||/[^a-f0-9]/.test(v))) throw Error('Invalid revisions');
  const files=new Map(readdirSync(root).filter(name=>/^(pilot|natural)-/.test(name))
    .map(name=>[name,read(root+'/'+name)]));
  const data={revisions,...naturalStudy(files),placement:['before','after'].map(arm=>placement(JSON.parse(read(root+'/'+arm+'.json')))),
    scale:scaleTable(read('docs/reports/routing.md')),lookup:directoryTable(read('docs/reports/result-directory.csv'))};
  if(data.scale.some(r=>!data.lookup.range[r.count])) throw Error('Missing directory range');
  for(const route of ['fleet','control','remote']) {
    data[route]={};
    for(const arm of arms) {
      const path=root+'/'+route+'-'+arm+'.jsonl';
      if (!existsSync(path)) continue;
      if (!revisions[arm]) throw Error('Missing revision for '+path);
      data[route][arm]=trialRows(read(path),arm,route);
    }
    if ((data[route].candidate?.length||0) > (data[route].baseline?.length||0)) throw Error('Unpaired candidate data');
  }
  if (!data.fleet.baseline) throw Error('No primary results');
  const pilot=root+'/sustained.jsonl';
  data.sustained=sustainedScreen(read(pilot));
  return read('docs/assets/cache-report.html')
    .replace('<!--gust-->',()=>read('docs/assets/logo-dark.svg'))
    .replace('/*study*/',()=>read('scripts/cache-study.js'))
    .replace('/*render*/',()=>read('scripts/cache-render.js')+'\n'+read('scripts/cache-sustained.js'))
    .replace('/*observations*/',()=>JSON.stringify(data));
}

if (process.argv[1] && resolve(process.argv[1])===fileURLToPath(import.meta.url)) {
  const output=process.argv[2];
  if(!output) throw Error('Supply an output directory');
  const html=build();
  mkdirSync(output,{recursive:true});
  writeFileSync(resolve(output,'index.html'),html);
}
