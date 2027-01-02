// This is a first-build pilot. None of its observations belong to the
// earlier four-phase study or the proposed 100 matched pairs.
function renderSustained({builds,confirm,rejected}){
  const normal=builds.filter(r=>r.automatic.Mode==='default');
  const wider=builds.filter(r=>r.automatic.Mode==='j64');
  const totals=arm=>normal.filter(r=>r.automatic.Arm===arm)
    .reduce((s,r)=>({programs:s.programs+r.automatic.Programs,remote:s.remote+r.remote}),{programs:0,remote:0});
  const [old,current]=armNames.map(totals);
  const describe=r=>fmt(r.remote)+' of '+fmt(r.programs);
  const answer=confirm?'Both versions passed the first two checks.':rejected?'No build met the requirements.':'The pilot is in progress.';
  const result=old.remote===current.remote?
    'With the usual settings, workers supplied only '+describe(old)+' programs across the four builds of each version.':
    'With the usual settings, workers supplied '+describe(old)+' programs on the old version and '+describe(current)+' on the new one.';
  byId('screen-answer').innerHTML='<b>'+answer+'</b> '+result+' The computer running the build, called the client, compiled the rest.';
  const comparison=[];
  for(let i=0;i<normal.length;i+=2){
    const n=normal[i].automatic.Programs;
    const counts=armNames.map(arm=>normal.slice(i,i+2).find(r=>r.automatic.Arm===arm).remote);
    comparison.push([fmt(n),fmt(n/4),...counts.map(fmt)]);
  }
  byId('screen-sizes').innerHTML=table('New programs the build accepted from workers. Each row is one build per version.',
    ['Programs','Required','Old version','New version'],comparison);
  byId('screen-diagnostic').hidden=!wider.length;
  if(wider.length){
    const shares=wider.map(r=>fmt(r.remote)+' of '+fmt(r.automatic.Programs)+' ('+percent(r.remote/r.automatic.Programs)+')');
    byId('screen-wide').textContent='The old version used '+shares[0]+' programs from workers. The new version used '+shares[1]+'.';
  }
  const name=r=>[fmt(r.automatic.Programs)+(r.automatic.Mode==='j64'?' · -j64':''),r.automatic.Arm==='baseline'?'Old':'New'];
  byId('screen-machines').innerHTML=table('Accepted programs by machine in run order. Workers 1 to 4 are four different virtual machines.',
    ['Programs','Version','Client','Worker 1','Worker 2','Worker 3','Worker 4'],
    builds.map(r=>[...name(r),fmt(r.local),...r.vms]));
  byId('screen-work').innerHTML=table('Reused and compiled jobs include the six supporting jobs. Local wins count numbered programs only.',
    ['Programs','Version','Local wins','Reused','Compiled','Elapsed','Average client CPU'],
    builds.map(r=>[...name(r),fmt(r.LocalOvertakes),r.WorkerHits,fmt(r.RemoteCompiles+r.LocalCompiles),fmt(r.WallUS/1e6)+' s',percent(r.CPUUS/r.WallUS/32)]));
  byId('screen-traffic').innerHTML=table('Gust counts bytes sent and received in both directions.',
    ['Programs','Version','Worker requests and replies','Directory lookups'],
    builds.map(r=>[...name(r),fmt(r.WireSent+r.WireReceived),fmt(r.directory_sent_bytes+r.directory_received_bytes)]));
  byId('screen-download').onclick=()=>{
    const csv=['Mode,Arm,Revision,Programs,Seed,Client,VM1,VM2,VM3,VM4,LocalOvertakes,AllHits,AllMisses,ActionBytes,DirectoryBytes,WallUS,ClientCPUUS,PeakKiB'];
    for(const r of builds){
      const {Mode,Arm,Programs}=r.automatic;
      csv.push([Mode,Arm,data.revisions[Arm],Programs,r.Seed,r.local,...r.vms,r.LocalOvertakes,r.WorkerHits,
        r.LocalCompiles+r.RemoteCompiles,r.WireSent+r.WireReceived,r.directory_sent_bytes+r.directory_received_bytes,
        r.WallUS,r.CPUUS,r.PeakKiB].join(','));
    }
    saveCsv(csv,'sustained');
  };
}

if(page==='sustained') renderSustained(data.sustained);
if(page==='caveats'){
  const defaults=data.sustained.builds.filter(r=>r.automatic.Mode==='default');
  const wins=defaults.reduce((n,r)=>n+r.LocalOvertakes,0);
  const [before,after]=armNames.map(arm=>summary(defaults.filter(r=>r.automatic.Arm===arm)));
  byId('screen-cost').textContent='Across '+defaults.length+' builds with the usual settings, the client finished first in '+
    fmt(wins)+' recorded races against workers. Only the winning result counts. We do not know how much CPU time the workers spent on discarded work.';
  byId('screen-directory').textContent='The new version found '+after.worker+' cached results, all for supporting jobs. Looking up results through the gateway cost '+
    fmt(after.total('directory_sent_bytes')+after.total('directory_received_bytes'))+' bytes. Traffic for accepted jobs rose from '+
    fmt(before.total('WireSent')+before.total('WireReceived'))+' to '+fmt(after.total('WireSent')+after.total('WireReceived'))+' bytes. These were first builds of new code, separate from the clean checkouts in the main test.';
}
