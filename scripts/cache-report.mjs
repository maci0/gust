import {existsSync, mkdirSync, readFileSync, writeFileSync} from 'node:fs';
import {resolve} from 'node:path';
import {fileURLToPath} from 'node:url';

const read = path => readFileSync(path, 'utf8');
const root = 'docs/reports/cache-discovery';
const phases = ['first','warm','fresh','edit'];
const fields = ('Trial Seed Phase ClientHits WorkerHits RemoteCompiles LocalCompiles Passes Retries Workers Sent Received WireSent WireReceived ' +
  'directory_requests directory_sent_bytes directory_received_bytes result_lookups result_fetches result_misses result_hits workers_requested ' +
  'WallUS CPUUS PeakKiB InBlocks OutBlocks').split(' ');

// Reject extra fields, including any incidental paths, names or trace strings.
export function trialRows(source, side, route) {
  const rows = source.trim().split('\n').map(line => JSON.parse(line));
  if (rows.length % 4 || rows.length > 400) throw Error('Expected 1 to 100 complete trials');
  rows.forEach((r,i) => {
    const trial = Math.floor(i/4)+1;
    const seed = (route === 'remote' ? 79700000 : 70000000) + trial*194 +
      ((trial%2===1) === (side==='candidate') ? 97 : 0);
    if (Object.keys(r).length !== fields.length ||
        fields.some(k => k !== 'Phase' && (!Number.isSafeInteger(r[k]) || r[k]<0)) ||
        r.Trial !== trial || r.Seed !== seed || r.Phase !== phases[i%4] ||
        r.ClientHits+r.WorkerHits+r.RemoteCompiles+r.LocalCompiles+r.Passes !== 14 ||
        r.Passes === 14 || r.Workers > 4 || r.Workers > r.WorkerHits+r.RemoteCompiles ||
        r.result_hits > r.WorkerHits || !r.WallUS) {
      throw Error(route+' '+side+' invalid observation at line '+(i+1));
    }
  });
  return rows;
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
  const data={revisions,placement:['before','after'].map(arm=>placement(JSON.parse(read(root+'/'+arm+'.json')))),
    scale:scaleTable(read('docs/reports/routing.md')),lookup:directoryTable(read('docs/reports/result-directory.csv'))};
  if(data.scale.some(r=>!data.lookup.range[r.count])) throw Error('Missing directory range');
  for(const route of ['fleet','control','remote']) {
    data[route]={};
    for(const arm of ['baseline','candidate']) {
      const path=root+'/'+route+'-'+arm+'.jsonl';
      if (!existsSync(path)) continue;
      if (!revisions[arm]) throw Error('Missing revision for '+path);
      data[route][arm]=trialRows(read(path),arm,route);
    }
    if ((data[route].candidate?.length||0) > (data[route].baseline?.length||0)) throw Error('Unpaired candidate data');
  }
  if (!data.fleet.baseline) throw Error('No primary results');
  return read('docs/assets/cache-report.html')
    .replace('<!--gust-->',()=>read('docs/assets/logo-dark.svg'))
    .replace('/*study*/',()=>read('scripts/cache-study.js'))
    .replace('/*render*/',()=>read('scripts/cache-render.js'))
    .replace('/*observations*/',()=>JSON.stringify(data));
}

if (process.argv[1] && resolve(process.argv[1])===fileURLToPath(import.meta.url)) {
  const output=process.argv[2];
  if(!output) throw Error('Supply an output directory');
  const html=build();
  mkdirSync(output,{recursive:true});
  writeFileSync(resolve(output,'index.html'),html);
}
