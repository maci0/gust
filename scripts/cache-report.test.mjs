import {test} from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import {runInNewContext} from 'node:vm';
import {build,trialRows,placement,scaleTable,directoryTable} from './cache-report.mjs';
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
  assert.equal(study.rate({...hit,automatic:{Programs:192}}),1/198);
});
test('only complete measured placements and consistent scale rows reach the page',()=>{
  const cases=JSON.parse(readFileSync('docs/reports/cache-discovery/after.json','utf8'));
  assert.deepEqual(placement(cases).scarce.map(o=>o.worker),['A','B']);
  assert.deepEqual(placement(cases)['only-B'].map(o=>o.worker),['B','B']);
  cases.find(c=>c.phase==='scarce').objects[0].worker='other';
  assert.throws(()=>placement(cases));
  const report=readFileSync('docs/reports/routing.md','utf8');
  assert.equal(scaleTable(report).length,7);
  assert.throws(()=>scaleTable(report.replace('427.9, 417.6, 411.6','1, 2, 3')));
  const csv=readFileSync('docs/reports/result-directory.csv','utf8');
  assert.equal(directoryTable(csv).copies[1025][2].pages,65);
  assert.throws(()=>directoryTable(csv.replace('copies,16,1,','copies,16,2,')));
  assert.throws(()=>directoryTable(csv.replace(',1025,65,',',1025,64,')));
});
test('offline report runs on all phases and routes without an external script',async()=>{
  const html=build();
  assert.doesNotMatch(html,/<script[^>]+src|\/\*observations\*\/|<!--gust-->/);
  const elements=Object.fromEntries([...html.matchAll(/id="([\w-]+)"/g)].map(m=>[m[1],{}]));
  const buttons=['natural','fleet','control','remote'].map(route=>({dataset:{route},setAttribute(){}}));
  const scenarios=['scarce','only-B'].map(name=>({dataset:{case:name},setAttribute(){}}));
  const steps=[...html.matchAll(/<button data-step="(\w+)">/g)].map(m=>({
    dataset:{step:m[1]},setAttribute(key,value){this[key]=value}
  }));
  assert.deepEqual(steps.map(b=>b.dataset.step),['first','warm','fresh','edit']);
  assert.match(html,/Workers keep their caches throughout/);
  assert.doesNotMatch(html,/fresh[- ]client/i);
  let name,download;
  const document={getElementById:id=>elements[id],querySelectorAll:q=>({'[data-case]':scenarios,'[data-route]':buttons,'[data-step]':steps})[q],
    createElement:()=>({click(){name=this.download}})};
  const url={createObjectURL(blob){download=blob;return 'blob:study'},revokeObjectURL(){}};
  const execute=search=>runInNewContext(html.split('<script>')[1].split('</script>')[0],
    {document,location:{search},URLSearchParams,URL:url,Blob,setTimeout:fn=>fn()},{timeout:3000});
  execute('?tab=sustained');
  assert.equal(elements['sustained-link'].ariaCurrent,'page');
  assert.equal(elements['cache-view'].hidden,true);
  assert.equal(elements['sustained-view'].hidden,false);
  assert.equal(elements.download.hidden,false);
  elements.download.onclick();
  assert.equal(name,'gust-sustained.csv');
  const pilotCsv=(await download.text()).trim().split('\r\n');
  assert.match(pilotCsv[0],/Client,VM1,VM2,VM3,VM4,LocalOvertakes,AllHits,AllMisses/);
  assert.match(pilotCsv[1],/512,600000000,512,0,0,0,0,9,0,518,/);
  assert.equal(pilotCsv.length,1+JSON.parse(html.match(/const data=(.*);/)[1]).sustained.builds.length);
  assert.match(html,/≥ 25%/);
  assert.match(html,/4 of 4/);
  assert.match(html,/≥ 85%/);
  assert.match(html,/Matched pairs · blocked/);
  assert.match(elements['screen-charts'].innerHTML,/512 programs · Default/);
  assert.match(elements['screen-charts'].innerHTML,/128 worker results required/);
  assert.match(elements['screen-machines'].innerHTML,/Local wins/);
  assert.match(elements['screen-resources'].innerHTML,/Avg. client CPU/);
  assert.match(elements['screen-reason'].textContent,/CPU overlap has not been tested/);
  execute('?tab=caveats');
  assert.equal(elements.download.hidden,true);
  assert.match(elements['study-costs'].innerHTML,/recorded races against workers/);
  assert.equal(elements['caveats-link'].ariaCurrent,'page');
  assert.equal(elements['sustained-view'].hidden,true);
  assert.equal(elements['caveats-view'].hidden,false);
  for(const text of ['8.54×','991,239 B','8,463,239 B','14 of 100 builds','1.41%','3.32%','75.58%',
    '39 / 100','108,342 bytes','26.15%','95 of 100 pairs','Trial 58']){
    assert.ok(elements['study-costs'].innerHTML.includes(text),text);
  }
  execute('?tab=unknown&route=control');
  assert.equal(elements['sustained-view'].hidden,true);
  assert.equal(elements['cache-view'].hidden,false);
  assert.equal(elements.download.hidden,false);
  assert.match(elements.tag.textContent,/X570 local simulation/);
  assert.match(elements.experiment.textContent,/same X570 machine/);
  execute('?route=remote');
  assert.match(elements.tag.textContent,/Forced remote compilation/);
  assert.match(elements.experiment.textContent,/four Sortie VMs/);
  const remote=JSON.parse(html.match(/const data=(.*);/)[1]).remote;
  if(!remote.candidate||remote.candidate.length===400) assert.match(elements.resources.innerHTML,/52.17%/);
  if(remote.candidate.length===400) {
    assert.match(elements.finding.innerHTML,/574 fewer newly compiled results/);
    assert.match(elements.finding.innerHTML,/rose 26.15%/);
    assert.match(elements.finding.innerHTML,/longer in 95 of 100 pairs/);
  }
  execute('?route=__proto__');
  assert.match(elements.tag.textContent,/Automatic scheduling/);
  assert.match(elements.experiment.textContent,/No worker returned a result/);
  assert.match(elements.resources.innerHTML,/No worker results/);
  assert.match(elements.finding.innerHTML,/number of compilations was unchanged/);
  const {natural,pilots,revisions}=JSON.parse(html.match(/const data=(.*);/)[1]);
  for(const rows of [natural.baseline,natural.candidate]){
    assert.equal(rows.length,400);
    assert.equal(rows[0].automatic.Programs,160);
    assert.equal(rows[0].automatic.Workload,'json-direct');
  }
  execute('');
  assert.match(elements.tag.textContent,/Larger build · 100 matched trials/);
  assert.match(elements.finding.innerHTML,/528 fewer newly compiled results/);
  assert.match(elements.finding.innerHTML,/991,239 to 8,463,239 bytes/);
  assert.match(elements.participation.textContent,/At least two VMs compiled in 59/);
  assert.match(elements.participation.textContent,/At least two VMs compiled in 53/);
  execute('?route=natural');
  assert.match(elements.tag.textContent,/Larger build/);
  assert.equal(elements.proof.hidden,natural.baseline.length===0);
  assert.equal(elements.download.disabled,natural.baseline.length===0);
  for(const {size} of pilots) assert.match(elements.attempts.innerHTML,new RegExp(' · '+size+'<'));
  assert.match(elements.attempts.innerHTML,/7950X · Gateway/);
  if(pilots.some(p=>p.baseline[0].automatic.Workload==='json-direct')){
    assert.match(elements.attempts.innerHTML,/5950X · Direct/);
  }
  if(natural.baseline.length){
    if(natural.baseline[0].automatic.Workload==='json-direct') assert.match(elements.experiment.textContent,/directly to four Sortie VMs/);
    assert.match(elements.attempts.innerHTML,/Qualified/);
    assert.match(elements.machines.innerHTML,/VM 4/);
    assert.match(elements.participation.textContent,/workers compiled new code/);
  }
  execute('?route=fleet');
  assert.match(elements.cards.innerHTML,/actions reused/);
  assert.match(elements.routesTable.innerHTML,/Rebuild with an empty client cache/);
  assert.match(elements.setup.textContent,/worker compiled an object in step 1/);
  elements.scope.value='all';
  elements.scope.onchange();
  assert.match(elements.routesTable.innerHTML,/All four steps/);
  assert.match(elements.routesTable.innerHTML,/46.43%/);
  assert.doesNotMatch(elements.routesTable.innerHTML,/X570/);
  elements.scope.value='phase';
  const matched=JSON.parse(html.match(/const data=(.*);/)[1]).fleet.candidate.length/4;
  const control=JSON.parse(html.match(/const data=(.*);/)[1]).control.candidate.length/4;
  assert.equal(elements.cards.innerHTML.split('>'+matched+' / 100 trials').length-1,2);
  assert.match(elements.finding.innerHTML,new RegExp(matched+' matched trials'));
  assert.match(elements.paths.innerHTML,/Multiplication object/);
  assert.match(elements.traffic.textContent,/2,772 more/);
  scenarios[1].onclick();
  assert.match(elements.traffic.textContent,/3,951 fewer/);
  assert.match(elements.scales.innerHTML,/1,000,000,000/);
  assert.match(elements.copies.innerHTML,/1,673,247/);
  assert.match(html,/href="index.html" download="gust-worker-cache.html"/);
  for(const button of buttons){
    button.onclick();
    const key=button.dataset.route;
    if(elements.download.disabled){
      assert.equal(key,'natural');
      assert.match(elements.finding.innerHTML,/Only pilot runs/);
      continue;
    }
    elements.download.onclick();
    assert.equal(name,'gust-'+key+'.csv');
    const [header,...csv]=(await download.text()).trim().split('\r\n');
    const fields=header.split(',').slice(3);
    const expected=['baseline','candidate'].flatMap(arm=>{
      const path='docs/reports/cache-discovery/'+key+'-'+arm+'.jsonl';
      return readFileSync(path,'utf8').trim().split('\n').map(line=>{
        const row=JSON.parse(line);
        if(key==='natural'){
          const e=row.automatic;
          delete row.automatic;
          Object.assign(row,{Programs:e.Programs,Workload:e.Workload||'small',Mode:e.Mode});
          for(const k of ['Compiles','Hits']) e[k].forEach((n,i)=>row['VM'+(i+1)+k]=n);
        }
        assert.deepEqual(fields.toSorted(),Object.keys(row).sort());
        return [key,arm,revisions[arm],...fields.map(k=>row[k])].join(',');
      });
    });
    assert.deepEqual(csv,expected);
    assert.equal(elements.restart.hidden,button.dataset.route!=='control'||control<58);
    if(!elements.restart.hidden) assert.match(elements.restart.innerHTML,/Omitting pair 58/);
    for(const [i,step] of steps.entries()){
      step.onclick();
      assert.equal(steps.filter(b=>b['aria-pressed']).length,1);
      assert.equal(step['aria-pressed'],true);
      assert.equal(elements.heading.textContent[0],String(i+1));
      assert.match(elements.setup.textContent,[/shared inputs/,/checkout A/,/checkout B/,/embedded value/][i]);
      for(const e of Object.values(elements)) assert.doesNotMatch(e.innerHTML||'',/NaN|undefined|Infinity/);
    }
  }
});
