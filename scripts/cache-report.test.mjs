import {test} from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import {runInNewContext} from 'node:vm';
import {build,trialRows} from './cache-report.mjs';
import study from './cache-study.js';

const sample=readFileSync('docs/reports/cache-discovery/fleet-baseline.jsonl','utf8')
  .trim().split('\n').slice(0,4).map(r=>JSON.parse(r));
const lines=rows=>rows.map(r=>JSON.stringify(r)).join('\n');
const parse=rows=>trialRows(lines(rows),'baseline','fleet');
test('accept only complete sanitized observations in trial order',()=>{
  assert.deepEqual(parse(sample),sample);
  assert.throws(()=>parse(sample.slice(1)));
  assert.throws(()=>parse([...sample,...sample]));
  for (const change of [{path:'x'},{Trial:2},{Seed:-1},{Phase:'warm'},{Workers:5},
    {ClientHits:15},{CPUUS:'0'},{WireSent:-1},{Passes:1.5},{WallUS:0}]) {
    assert.throws(()=>parse([{...sample[0],...change},...sample.slice(1)]));
  }
  assert.throws(()=>trialRows(lines(sample),'candidate','fleet'));
  assert.throws(()=>trialRows(lines(sample),'baseline','remote'));
});
test('sign test drops ties and uses both tails',()=>{
  const miss={ClientHits:0,WorkerHits:0,Passes:0};
  const hit={...miss,WorkerHits:1};
  const a=Array(100).fill(miss);
  const b=Array(100).fill(hit);
  assert.equal(study.paired(a,a).p,null);
  assert.equal(study.paired(a,[...b.slice(0,6),...a.slice(6)]).p,0.03125);
  const compare=n=>study.paired([...a.slice(0,n),...b.slice(n)],[...b.slice(0,n),...a.slice(n)]);
  assert.ok(compare(60).p>.05 && compare(61).p<.05);
  assert.equal(compare(39).p,compare(61).p);
  assert.equal(study.quantile([3,2,8,1],.5),2.5);
  assert.equal(study.rate({...hit,Passes:4}),.1);
});
test('offline report runs on all phases and routes without an external script',()=>{
  const html=build();
  assert.doesNotMatch(html,/<script[^>]+src|\/\*observations\*\/|<!--gust-->/);
  const elements=Object.fromEntries([...html.matchAll(/id="([\w-]+)"/g)].map(m=>[m[1],{}]));
  const buttons=['fleet','control','remote'].map(route=>({dataset:{route},setAttribute(){}}));
  const document={getElementById:id=>elements[id],querySelectorAll:()=>buttons};
  elements.phase.value='fresh';
  runInNewContext(html.split('<script>')[1].split('</script>')[0],{document},{timeout:3000});
  assert.match(elements.cards.innerHTML,/actions reused/);
  for(const button of buttons){
    button.onclick();
    for(const phase of ['first','warm','fresh','edit']){
      elements.phase.value=phase;
      elements.phase.onchange();
      for(const e of Object.values(elements)) assert.doesNotMatch(e.innerHTML||'',/NaN|undefined|Infinity/);
    }
  }
});
