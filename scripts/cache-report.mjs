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

export function build() {
  const revisions=JSON.parse(read(root+'/revisions.json'));
  if (Object.entries(revisions).some(([k,v])=>!['baseline','candidate'].includes(k)||typeof v!=='string'||!/^\w{40}$/.test(v)||/[^a-f0-9]/.test(v))) throw Error('Invalid revisions');
  const data={revisions};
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
