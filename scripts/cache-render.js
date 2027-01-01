const byId=id=>document.getElementById(id);
const fmt=n=>n.toLocaleString('en-US',{maximumFractionDigits:2});
const percent=n=>fmt(n*100)+'%';
const labels={baseline:'Before discovery',candidate:'With discovery'};
const phases={
  first:['1 · Build this version','Checkout A starts with an empty client cache. Each trial changes the numbered programs. Workers may still have results for shared inputs that stayed the same across trials.'],
  warm:['2 · Rebuild in the same checkout','The client builds the same code again in checkout A. It can reuse results saved in step 1 without contacting a worker. Workers still have their copies.'],
  fresh:['3 · Rebuild with an empty client cache','The client builds the same code again in clean checkout B. Its new cache is empty. If a worker compiled an object in step 1, it can send that object back now. If only the client had a copy, Gust must compile it again.'],
  edit:['4 · Rebuild after changing one input','The client changes one embedded value in checkout B without changing its length. Both the client and workers keep their step 3 results. Only actions affected by the edit need a different result.']
};
const routes={
  natural:['Automatic scheduling · Larger build','Gust chooses the job count and where to compile.'],
  fleet:['Automatic scheduling · Small build','Gust chose where to compile. Four Sortie VMs were available, but the client finished every compilation itself. No worker returned a result.'],
  remote:['Forced remote compilation','Gust sent eligible work to four Sortie VMs. Steps that require the client still ran locally.'],
  control:['X570 local simulation','The client and four worker processes ran on the same X570 machine. No remote VMs took part.']
};
const requested=new URLSearchParams(location.search).get('route');
let route=Object.hasOwn(routes,requested)?requested:(requested===null&&data.naturalStatus!=='pilots'?'natural':'fleet');
const buttons=[...document.querySelectorAll('[data-route]')];
for(const b of buttons) b.onclick=()=>{route=b.dataset.route;render()};
let phase='fresh';
const steps=[...document.querySelectorAll('[data-step]')];
for(const b of steps) b.onclick=()=>{phase=b.dataset.step;render()};
byId('scope').onchange=compareRoutes;
const armNames=Object.keys(labels);
const link=arm=>'<a href="https://github.com/ywy50/gust/commit/'+data.revisions[arm]+'">'+labels[arm]+' · '+data.revisions[arm].slice(0,8)+'</a>';
byId('revisions').innerHTML=armNames.filter(arm=>data.revisions[arm]).map(link).join('');
byId('pilot-revisions').innerHTML=byId('revisions').innerHTML;
const pages={
  caveats:['Caveats','What got more expensive, where the work actually ran and which conclusions the measurements support.'],
  sustained:['Sustained load','Can a bigger build move more compilation onto workers? We test the version before cache discovery and the version with it.']
};
const requestedPage=new URLSearchParams(location.search).get('tab');
const page=Object.hasOwn(pages,requestedPage)?requestedPage:'cache';
for(const key of ['cache',...Object.keys(pages)]){
  byId(key+'-view').hidden=key!==page;
  byId(key+'-link').ariaCurrent=key===page?'page':null;
}
byId('download').hidden=page==='caveats';
byId('methods-link').hidden=page!=='cache';
if(page!=='cache'){
  const [title,description]=pages[page];
  document.title=title+' · Gust';
  byId('page-title').textContent=title;
  byId('subtitle').textContent=description;
  if(page==='caveats'){
    byId('kicker').textContent='Build performance / Evidence and limits';
    byId('study-costs').innerHTML=studyCosts();
  }
  if(page==='sustained') renderScreen(data.sustained);
}
function renderScreen({builds,confirm,rejected}){
  const defaults=builds.filter(r=>r.automatic.Mode==='default');
  const peak=Math.max(...defaults.map(r=>r.remote/r.automatic.Programs));
  byId('screen-outcome').textContent=confirm?'CPU confirmation required':rejected?'No default size qualified':'Pilot in progress';
  byId('screen-reason').textContent=confirm?
    'Both versions met the work share and participation requirements. Three more pairs must establish sustained CPU use.':
    'Across '+defaults.length+' default builds, the highest share of new programs delivered by workers was '+percent(peak)+'. Both versions need at least 25% and results from all four VMs. CPU overlap has not been tested.';
  const charts=[];
  for(let i=0;i<builds.length;i+=2){
    const pair=builds.slice(i,i+2).sort((a,b)=>armNames.indexOf(a.automatic.Arm)-armNames.indexOf(b.automatic.Arm));
    const {Mode,Programs}=pair[0].automatic;
    const diag=Mode==='j64';
    const result=diag?'Diagnostic only':pair.every(r=>r.passes)?'Check CPU next':'Below requirements';
    const shares=pair.map(r=>{
      const ratio=r.remote/Programs;
      return '<div class="share"><span>'+labels[r.automatic.Arm]+'</span><div class="track" aria-hidden="true">'+
        '<i class="worker" style="width:'+100*ratio+'%"></i></div><strong>'+
        fmt(r.remote)+' / '+fmt(Programs)+' · '+percent(ratio)+'</strong></div>';
    }).join('');
    charts.push('<article class="panel workload'+(diag?' diagnostic':'')+'"><div class="line"><h3>'+fmt(Programs)+' programs · '+
      (diag?'Wider queue (<code>-j64</code>)':'Default')+'</h3><span class="badge pending">'+result+'</span></div>'+shares+
      '<p class="note">'+fmt(Programs/4)+' worker results required · All four VMs contributed in '+pair.filter(r=>r.vms.every(Boolean)).length+' of 2 builds.</p></article>');
  }
  byId('screen-charts').innerHTML=charts.join('');
  const name=r=>[fmt(r.automatic.Programs)+(r.automatic.Mode==='j64'?' · -j64':''),labels[r.automatic.Arm]];
  byId('screen-machines').innerHTML=table('New numbered programs by machine, in run order. Supporting actions excluded.',
    ['Programs','Version','Client','VM 1','VM 2','VM 3','VM 4','Local wins'],
    builds.map(r=>[...name(r),fmt(r.local),...r.vms,fmt(r.LocalOvertakes)]));
  byId('screen-resources').innerHTML=table('Whole build including six supporting actions. All hits are on supporting actions. A miss requires compilation.',
    ['Programs','Version','Hits','Misses','Action bytes','Directory bytes','Elapsed','Avg. client CPU'],
    builds.map(r=>[...name(r),r.WorkerHits,fmt(r.RemoteCompiles+r.LocalCompiles),fmt(r.WireSent+r.WireReceived),
      fmt(r.directory_sent_bytes+r.directory_received_bytes),fmt(r.WallUS/1e6)+' s',percent(r.CPUUS/r.WallUS/32)]));
}
function studyCosts(){
  const pair=(key,step='fresh')=>armNames.map(a=>data[key][a]?.filter(r=>r.Phase===step));
  if(['natural','fleet','remote','control'].some(key=>pair(key).some(rows=>rows?.length!==100))){
    return '<p>Waiting for complete paired observations.</p>';
  }
  const [a,b]=pair('natural').map(summary);
  const bytes=s=>s.total('WireSent')+s.total('WireReceived');
  const width=Math.max(bytes(a),bytes(b));
  const bar=(title,s)=>'<span>'+title+'<strong>'+fmt(bytes(s))+' B</strong></span><i style="width:'+100*bytes(s)/width+'%"></i>';
  const slower=key=>{
    const [before,after]=pair(key);
    return after.filter((r,i)=>r.WallUS>before[i].WallUS).length;
  };
  const card=(label,cost,title,detail,url)=>'<article class="panel"><span class="eyebrow">'+label+'</span><strong class="number cost">'+cost+'</strong><h3>'+title+'</h3><p>'+detail+'</p><a href="'+url+'">Inspect evidence →</a></article>';
  const first=pair('natural','first')[1], initial=summary(first);
  const [small,forced,control]=['fleet','remote','control'].map(key=>pair(key).map(summary));
  const [x,y]=forced;
  const screens=data.sustained.builds.filter(r=>r.automatic.Mode==='default');
  const localWins=screens.reduce((n,r)=>n+r.LocalOvertakes,0);
  const peak=Math.max(...screens.map(r=>r.remote/r.automatic.Programs));
  const seconds=n=>fmt(n/1e6)+' s';
  return '<section class="panel summary"><div><b class="amount">'+fmt(bytes(b)/bytes(a))+'×</b><h2>Worker protocol traffic</h2>'+
    '<p>Same code, empty client cache. With discovery, workers supplied '+fmt(b.worker+b.remote)+' accepted results, up from '+fmt(a.worker+a.remote)+'. Source uploads fell from '+fmt(a.total('Sent'))+' to '+fmt(b.total('Sent'))+' bytes. Returned output grew from '+fmt(a.total('Received')/1e6)+' to '+fmt(b.total('Received')/1e6)+' MB before compression.</p></div>'+
    '<div class="meter">'+bar('Before discovery',a)+bar('With discovery',b)+'</div></section>'+
    '<p class="note rule">Totals for 100 clean checkouts per version in the <a href="?route=natural">160-program study</a>. These are bytes sent and received for accepted worker actions. They exclude connection setup and discarded work. Directory reads were local. The counters cannot attribute the entire increase to one cause.</p>'+
    '<h2 class="space">What the hit rate leaves out</h2><div class="overview">'+
    card('First build · Automatic',percent(initial.remote/(initial.remote+initial.local)),'of new results came from VMs',
      'With discovery, workers compiled '+fmt(initial.remote)+' results and the client compiled '+fmt(initial.local)+'. All four VMs contributed in '+first.filter(r=>compilingVMs(r)===4).length+' of 100 builds. Those counts cannot show simultaneous CPU use.','?route=natural#proof')+
    card('Clean checkout · Automatic',percent(b.hit),'of all actions were hits',
      'The worker-only rate was '+percent(b.worker/(b.worker+b.remote))+'. That counts just '+fmt(b.worker+b.remote)+' worker results. Across all '+fmt(b.eligible)+' actions, worker hits rose from '+fmt(a.worker)+' to '+fmt(b.worker)+'. The client compiled '+fmt(b.local)+'.','?route=natural')+
    card('Clean checkout · Automatic',slower('natural')+' / 100','pairs took longer',
      'The median fell by '+percent(1-b.median('WallUS')/a.median('WallUS'))+', while the 95th percentile rose from '+seconds(a.p95('WallUS'))+' to '+seconds(b.p95('WallUS'))+'. CPU measurements cover the client and its children only.','?route=natural')+
    card('Small build · Automatic',fmt(small[1].contacts)+' / 100','builds used a worker result',
      'Both versions compiled all '+fmt(small[1].local)+' actions locally. The new directory exchanged '+fmt(small[1].total('directory_sent_bytes')+small[1].total('directory_received_bytes'))+' bytes via the gateway. Reserving a worker does not mean it compiled anything.','?route=fleet')+
    card('Small build · Forced','+'+percent(y.median('WallUS')/x.median('WallUS')-1),'median elapsed time',
      'Worker hits rose from '+fmt(x.worker)+' to '+fmt(y.worker)+', but '+slower('remote')+' of 100 pairs took longer. Forcing remote compilation changes what gets stored on the workers.','?route=remote')+
    card('X570 · Simulation',fmt(bytes(control[1])/bytes(control[0]))+'×','worker protocol traffic',
      'Hits rose from '+fmt(control[0].worker)+' to '+fmt(control[1].worker)+' on four processes sharing the client host. Trial 58 timed out and restarted with new stores. Its cache history changed.','?route=control')+
    '</div><p class="note rule">Except for the first-build card, these figures compare clean checkouts of previously built code. Shared caches and host load connect successive trials. The distribution of outcomes may differ on other projects.</p>'+
    '<aside class="panel space"><span class="eyebrow">Sustained load · Separate pilot</span><h3>What happens when the client finishes first?</h3>'+
    '<p class="intro">Across '+screens.length+' first builds at default parallelism, the client won '+fmt(localWins)+' recorded races against workers on numbered programs. The highest accepted worker share in a single build was '+percent(peak)+'. The trace omits the cost of discarded work. These runs cannot show how much CPU the workers spent.</p><a href="?tab=sustained">See the four-VM pilot →</a></aside>';
}
function parts(s,dir){
  return [['client',s.client],['worker',s.worker],['miss',s.remote+s.local]].map(([k,n])=>
    '<i class="'+k+'" style="'+dir+':'+100*n/s.eligible+'%"></i>').join('');
}
function card(arm,rows,s){
  const start='<article class="panel"><div class="line"><h3>'+labels[arm]+'</h3>';
  if(!s) return start+'<span class="badge pending">Pending</span></div><div class="score"><b>Awaiting verified trials</b></div><p class="note">Results appear here after all four phases of a trial match plain Zig. Missing observations stay blank.</p></article>';
  return start+'<span class="badge '+(rows.length===100?'':'pending')+'">'+rows.length+' / 100 trials</span></div>'+
    '<div class="score"><span class="amount">'+percent(s.hit)+'</span><span>of '+fmt(s.eligible)+' actions reused</span></div>'+
    '<div class="bar" aria-hidden="true">'+parts(s,'width')+'</div><div class="counts">'+
    [['client','Client hits',s.client],['worker','Worker hits',s.worker],['miss','Misses',s.remote+s.local]].map(([k,name,n])=>
      '<div><small><i class="key '+k+'"></i>'+name+'</small><b>'+fmt(n)+'</b></div>').join('')+
    '</div><p class="rule note">Workers returned results in <b>'+s.contacts+' of '+rows.length+'</b> builds. The client compiled '+fmt(s.local)+' actions and workers compiled '+fmt(s.remote)+'.</p></article>';
}
function plot(arm,rows){
  return '<div class="chartTitle"><span class="legend">'+labels[arm]+'</span> <small> · '+rows.length+' builds</small></div>'+
    '<div class="plot" aria-hidden="true">'+Array.from({length:100},(_,i)=>{
      const r=rows[i];
      if(!r) return '<span class="sample"></span>';
      return '<span class="sample" title="Trial '+r.Trial+' · '+r.ClientHits+' client hits · '+r.WorkerHits+' worker hits · '+(r.LocalCompiles+r.RemoteCompiles)+' compiled">'+parts(summary([r]),'height')+'</span>';
    }).join('')+'</div>';
}
function table(caption,head,rows){
  return '<caption>'+caption+'</caption><thead><tr>'+head.map(h=>'<th scope="col">'+h+'</th>').join('')+'</tr></thead><tbody>'+
    rows.map(([name,...values])=>'<tr><th scope="row">'+name+'</th>'+values.map(v=>'<td>'+v+'</td>').join('')+'</tr>').join('')+'</tbody>';
}
function compareRoutes(){
  const all=byId('scope').value==='all';
  const rows=[];
  for(const key of ['fleet','remote']){
    const cohort=data[key];
    const end=cohort.candidate?.length||cohort.baseline?.length;
    for(const arm of armNames){
      const actions=cohort[arm]?.slice(0,end).filter(r=>all||r.Phase===phase);
      if(!actions?.length) continue;
      const s=summary(actions);
      const traffic=['WireSent','WireReceived','directory_sent_bytes','directory_received_bytes']
        .reduce((n,k)=>n+s.total(k),0);
      rows.push([key==='fleet'?'Automatic · Small build':'Forced remote',labels[arm],actions.length,percent(s.hit),
        fmt(s.client),fmt(s.worker),fmt(s.local+s.remote),fmt(s.worker+s.remote),fmt(traffic),
        fmt(s.median('CPUUS')/1000),fmt(s.median('WallUS')/1000)]);
    }
  }
  byId('routesTable').innerHTML=table((all?'All four steps':phases[phase][0])+' · Counts and bytes are totals. CPU and elapsed are medians per build. Scroll for all metrics.',
    ['Route','Version','Builds','Reuse','Client hits','Worker hits','Misses','Worker results','Bytes','CPU ms','Elapsed ms'],rows);
}
function finding(phase,a,b){
  if(!a.length) return 'Only pilot runs have been published. <a href="#pilots">See which workloads reached the workers.</a>';
  if(!b.length) return '<b>Baseline only.</b> '+(summary(a).contacts===0?'Every result came from the client. No worker returned a result. ':'')+
    'The change in hit rate needs matched before and after trials.';
  const {wins,losses,ties,deltas,p}=paired(a,b);
  const n=deltas.length;
  const metric=route==='natural'&&phase==='fresh'?'Larger automatic build':route==='fleet'&&phase==='fresh'?'Original primary comparison':'Additional comparison';
  const before=summary(a), after=summary(b);
  const saved=before.local+before.remote-after.local-after.remote;
  const elapsed=after.median('WallUS')/before.median('WallUS')-1;
  const slower=b.filter((r,i)=>r.WallUS>a[i].WallUS).length;
  const work=saved===0?'The number of compilations was unchanged.':
    'The build needed '+fmt(Math.abs(saved))+(saved>0?' fewer':' more')+' newly compiled results across these trials.';
  const clock='Median elapsed time '+(elapsed===0?'was unchanged':(elapsed>0?'rose ':'fell ')+percent(Math.abs(elapsed)))+
    '. The candidate took longer in '+slower+' of '+n+' pairs.';
  const wire=s=>s.total('WireSent')+s.total('WireReceived');
  const traffic=wire(before)||wire(after)?' Worker action traffic went from '+fmt(wire(before))+' to '+fmt(wire(after))+' bytes.':'';
  return '<p><b>'+work+'</b>'+traffic+' '+clock+' Timing also reflects machine load and network conditions.</p>'+
    '<p style="margin-top:10px"><b>'+metric+' · '+n+' matched trials'+(n<100?' so far':'')+'.</b> '+
    'The hit rate rose in '+wins+', stayed the same in '+ties+' and fell in '+losses+'. '+
    'Median change '+fmt(quantile(deltas,.5))+' percentage points, ranging from '+fmt(Math.min(...deltas))+' to '+fmt(Math.max(...deltas))+'. '+
    (p===null?'All pairs tied. There is no evidence of a change.':('Two-sided sign test, p = '+Number(p.toPrecision(4))+'.'))+'</p>';
}
function showRestart(before,after){
  const panel=byId('restart');
  panel.hidden=route!=='control'||after.length<58;
  if(panel.hidden) return;
  const report=(name,filter)=>{
    const a=before.filter(filter), b=after.filter(filter);
    const {wins,ties,losses}=paired(a,b);
    return '<p class="note"><b>'+name+'</b> · '+percent(summary(a).hit)+' → '+percent(summary(b).hit)+
      ' reused. Higher in '+wins+', tied in '+ties+', lower in '+losses+'.</p>';
  };
  panel.innerHTML='<h3>One interrupted control trial</h3>'+
    '<p class="intro">The first attempt at trial 58 timed out setting up checkout B in step 3, before that step contacted a worker. Trial 58 restarted with its original seed and empty worker caches. The two completed steps from the interrupted attempt are <a href="https://github.com/ywy50/gust/blob/main/docs/reports/cache-discovery/control-interrupted.jsonl">preserved separately</a>.</p>'+
    report('Before the restart',r=>r.Trial<58)+report('Omitting pair 58',r=>r.Trial!==58);
}
const measures=[
  ['Local compilations',s=>s.local],['Worker compilations',s=>s.remote],
  ['Worker reservations¹',s=>s.total('workers_requested')],['Worker results',s=>s.worker+s.remote],
  ['Worker hits / worker results',s=>s.worker+s.remote?percent(s.worker/(s.worker+s.remote)):'No worker results'],
  ['Retries',s=>s.total('Retries')],['Pass-throughs',s=>s.total('Passes')],
  ['Directory requests',s=>s.total('directory_requests')],['Result lookups',s=>s.total('result_lookups')],
  ['Fetch attempts',s=>s.total('result_fetches')],['Confirmed stale copies',s=>s.total('result_misses')],
  ['Hits via discovery',s=>s.total('result_hits')],
  ['Source sent · bytes',s=>s.total('Sent')],['Results received · bytes',s=>s.total('Received')],
  ['Action protocol · bytes',s=>s.total('WireSent')+s.total('WireReceived')],
  ['Directory protocol · bytes',s=>s.total('directory_sent_bytes')+s.total('directory_received_bytes')],
  ['Median wall time · ms',s=>s.median('WallUS')/1000],['95th percentile · ms',s=>s.p95('WallUS')/1000],
  ['Median client CPU · ms',s=>s.median('CPUUS')/1000],['Median peak RSS · MiB',s=>s.median('PeakKiB')/1024],
  ['Input blocks',s=>s.total('InBlocks')],['Output blocks',s=>s.total('OutBlocks')]
];
function compilingVMs(r){
  return r.automatic.Compiles.filter(n=>n>0).length;
}
function renderPilots(){
  const rows=data.pilots.map(p=>{
    const sample=armNames.map(arm=>{
      const first=p[arm].filter(r=>r.Phase==='first');
      return {max:Math.max(...first.map(compilingVMs)),repeat:p[arm].some(r=>r.Phase==='fresh'&&r.Workers>0)};
    });
    const workload=p.baseline[0].automatic.Workload;
    const name=workload?'JSON':'Small';
    const client=workload==='json-direct'?'5950X · Direct':'7950X · Gateway';
    return [name+' · '+p.size,client,...sample.map(s=>s.max),...sample.map(s=>s.repeat?'Yes':'No'),
      sample.every(s=>s.max>=2&&s.repeat)?'Qualified':'Rejected'];
  });
  byId('attempts').innerHTML=table('Each row is a separate workload. The two VM columns measure new compilations. Step 3 checks whether any VM returned a result.',
    ['Programs','Client','VMs before','VMs after','Step 3 before','Step 3 after','Decision'],rows);
}
function renderMachines(rows){
  const panel=byId('proof');
  panel.hidden=route!=='natural'||!rows[0].length;
  if(panel.hidden) return;
  byId('participation').textContent=armNames.map(arm=>{
    const builds=data.natural[arm].filter(r=>r.Phase==='first');
    const any=builds.filter(r=>r.RemoteCompiles>0).length;
    const several=builds.filter(r=>compilingVMs(r)>1).length;
    return labels[arm]+', workers compiled new code in '+any+' of '+builds.length+
      ' step 1 builds. At least two VMs compiled in '+several+'.';
  }).join(' ');
  const counts=Array.from({length:4},(_,i)=>['VM '+(i+1),...rows.flatMap(list=>
    ['Compiles','Hits'].map(k=>fmt(list.reduce((total,r)=>total+r.automatic[k][i],0))))]);
  byId('machines').innerHTML=table(phases[phase][0]+' · Actions completed by each worker in the selected step.',
    ['Worker','Compiled before','Hits before','Compiled after','Hits after'],counts);
}
function render(){
  compareRoutes();
  for(const b of steps) b.setAttribute('aria-pressed',b.dataset.step===phase);
  for(const b of buttons) b.setAttribute('aria-pressed',b.dataset.route===route);
  const rows=armNames.map(k=>(data[route][k]||[]).filter(r=>r.Phase===phase));
  const published=rows[0].length;
  if(rows[1].length) rows[0]=rows[0].slice(0,rows[1].length);
  const stats=rows.map(r=>r.length?summary(r):null);
  const status=route==='natural'?({pilots:'Pilots only',incomplete:'Incomplete',complete:'100 matched trials'})[data.naturalStatus]:
    (route==='fleet'&&phase==='fresh'?'Original primary outcome':'Additional view');
  byId('tag').textContent=routes[route][0]+' · '+status;
  byId('heading').textContent=phases[phase][0];
  const graph=rows[0][0]?.automatic;
  const host=graph?.Workload==='json-direct'?' The X570 client talks directly to four Sortie VMs.':'';
  byId('experiment').textContent=routes[route][1]+host+(graph?' Each build has '+(graph.Programs+6)+
    ' compiler actions, including '+graph.Programs+(graph.Workload?' generated Zig programs that parse JSON.':' generated Zig programs.'):'');
  byId('setup').textContent=phases[phase][1]+(rows[0].length<published?
    ' Showing the first '+rows[0].length+' matched trials. The CSV includes all '+published+' baseline trials.':'');
  byId('cards').innerHTML=armNames.map((a,i)=>card(a,rows[i],stats[i])).join('');
  byId('finding').innerHTML=finding(phase,...rows);
  renderMachines(rows);
  showRestart(...rows);
  const distribution=new Map();
  for(const delta of paired(...rows).deltas){
    const value=Number(delta.toFixed(8));
    distribution.set(value,(distribution.get(value)||0)+1);
  }
  byId('distribution').innerHTML=distribution.size?
    '<b>Hit-rate changes</b> '+[...distribution].sort(([a],[b])=>a-b).map(([value,n])=>
      '<span>'+fmt(value)+' points · '+n+' '+(n===1?'pair':'pairs')+'</span>').join(''):'';
  byId('measured').hidden=!rows[0].length;
  byId('download').disabled=!rows[0].length;
  byId('plots').innerHTML=armNames.map((a,i)=>rows[i].length?plot(a,rows[i]):'').join('');
  byId('resources').innerHTML=table('Totals across the trials shown, except where labeled. ¹Requested workers summed over builds, including unused reservations.',
    ['Metric','Before','With discovery'],measures.map(([label,f])=>[label,...stats.map(s=>{
      if(!s) return '—';
      const value=f(s);
      return typeof value==='number'?fmt(value):value;
    })]));
  byId('runs').innerHTML=table('All verified builds for this phase. Scroll across for timing and CPU.',
    ['Version','Trial','Client hits','Worker hits','Compiled locally','Compiled on VMs','Wall ms','CPU ms'],
    rows.flatMap((rs,i)=>rs.map(r=>[labels[armNames[i]],r.Trial,r.ClientHits,r.WorkerHits,r.LocalCompiles,r.RemoteCompiles,fmt(r.WallUS/1000),fmt(r.CPUUS/1000)])));
}
byId('download').onclick=()=>{
  if(page==='sustained'){
    const csv=['Mode,Arm,Revision,Programs,Seed,Client,VM1,VM2,VM3,VM4,LocalOvertakes,AllHits,AllMisses,ActionBytes,DirectoryBytes,WallUS,ClientCPUUS,PeakKiB'];
    for(const r of data.sustained.builds){
      const {Mode,Arm,Programs}=r.automatic;
      csv.push([Mode,Arm,data.revisions[Arm],Programs,r.Seed,r.local,...r.vms,r.LocalOvertakes,r.WorkerHits,
        r.LocalCompiles+r.RemoteCompiles,r.WireSent+r.WireReceived,r.directory_sent_bytes+r.directory_received_bytes,
        r.WallUS,r.CPUUS,r.PeakKiB].join(','));
    }
    return saveCsv(csv,'sustained');
  }
  const fields=Object.keys(data[route].baseline[0]).filter(k=>k!=='automatic');
  const detail=route==='natural'?['Programs','Workload','Mode',...['Compiles','Hits'].flatMap(k=>
    [1,2,3,4].map(i=>'VM'+i+k))]:[];
  const csv=[['Route','Arm','Revision',...fields,...detail].join(',')];
  for(const arm of armNames) for(const r of data[route][arm]||[]){
    const e=r.automatic;
    csv.push([route,arm,data.revisions[arm],...fields.map(k=>r[k]),
      ...(e?[e.Programs,e.Workload||'small',e.Mode,...e.Compiles,...e.Hits]:[])].join(','));
  }
  saveCsv(csv,route);
};
function saveCsv(csv,name){
  const a=document.createElement('a');
  a.href=URL.createObjectURL(new Blob([csv.join('\r\n')+'\r\n'],{type:'text/csv'}));
  a.download='gust-'+name+'.csv';
  a.click();
  setTimeout(()=>URL.revokeObjectURL(a.href),1000);
}
if(page==='cache'){
  renderPilots();
  render();
}

const cases=[...document.querySelectorAll('[data-case]')];
function renderPlacement(which) {
  for(const b of cases) b.setAttribute('aria-pressed',b.dataset.case===which);
  const totals=data.placement.map(d=>d[which].reduce((counts,o)=>({
    hits:counts.hits+Number(o.hit),source:counts.source+o.source,wire:counts.wire+o.wire
  }),{hits:0,source:0,wire:0}));
  byId('paths').innerHTML=data.placement.map((d,i)=>{
    const t=totals[i];
    return '<div class="panel"><div class="line"><h3>'+labels[armNames[i]]+'</h3><span class="badge">'+t.hits+' / 2 hits</span></div>'+
      d[which].map(o=>'<div class="flow-row"><span><b>Worker '+o.worker+'</b><small><strong class="'+(o.hit?'':'compiled')+'">'+
        (o.hit?'Cache hit':'Compiled')+'</strong></small></span><span aria-hidden="true"></span><span><b>'+o.name+'.o</b><small>'+
        (o.name==='add'?'Addition':'Multiplication')+' object</small></span></div>').join('')+
      '<div class="destination"><b>Client receives both object files</b>Links them into <code>calc</code></div>'+
      '<div class="line note"><span>Source uploaded</span><b>'+fmt(t.source)+' bytes</b></div>'+
      '<div class="line note"><span>Action protocol</span><b>'+fmt(t.wire)+' bytes</b></div></div>';
  }).join('');
  const diff=totals[1].wire-totals[0].wire;
  byId('traffic').textContent='Discovery saved '+fmt(totals[0].source-totals[1].source)+' source bytes. '+
    'The action protocol used '+fmt(Math.abs(diff))+(diff>0?' more':' fewer')+' bytes in this run.';
}
if(page==='cache'){
  for(const b of cases) b.onclick=()=>renderPlacement(b.dataset.case);
  renderPlacement('scarce');
  const maxBytes=Math.max(...data.scale.map(r=>r.bytes));
  const midpoint=(list,key)=>quantile(list.map(row=>row[key]),.5);
  byId('scales').innerHTML=table('Per pair of requests. Three samples per range. Bars start at zero. Directory reads were timed separately on the X570 host.',
    ['Range size','Matching heap, B','Relative heap','Allocations','Matching, ns','Directory, µs'],
    data.scale.map(r=>[fmt(r.count),fmt(r.bytes),'<div class="proportions"><i aria-hidden="true" class="stripe" style="width:'+100*r.bytes/maxBytes+'%"></i></div>',r.allocations,fmt(r.median),fmt(midpoint(data.lookup.range[r.count],'ns')/1000)]));
  byId('copies').innerHTML=table('Median of three samples with 200 warm reads each. One key in a simulated range of 100 million.',
    ['Copies','Page requests','Allocated bytes','Full scan, µs'],
    Object.entries(data.lookup.copies).map(([count,rows])=>[fmt(Number(count)),rows[0].pages,fmt(midpoint(rows,'bytes')),fmt(midpoint(rows,'ns')/1000)]));
}
