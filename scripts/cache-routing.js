// One eligible Zig call, one enrolled worker. The order follows build.compile,
// Pool.DoZig, Pool.take and Pool.do. Timing choices are example inputs.
function zigPath({mode,client,connection,capacity,copy,worker}){
  const auto=mode==='auto';
  const command=({
    local:'GUST_ROUTE=local gust',remote:'GUST_ROUTE=remote gust',auto:'GUST_ROUTE=auto gust',
    flag:'gust --local',off:'GUST_WORKERS=off gust'
  })[mode]+' --trace=json zig build';
  const steps=[];
  const step=(who,label,why)=>steps.push({who,label,why});
  const finish=(title,overview,event,cached=false,discovered=false)=>({
    title,overview,steps,command,trace:{event,cached,...(discovered?{discovered:true}:{})}
  });
  const local=(why,title='The client compiles add.zig')=>{
    step('Client','Run Zig',why);
    step('Client','Use add.o','Gust rechecks the inputs and saves the successful result locally. The build can link the object when its other inputs are ready.');
    return finish(title,why,'local');
  };
  if(client==='hit'){
    step('Client','Cache hit','The compiler, target, flags and inputs match a result already in the client’s Gust cache.');
    step('Client','Restore add.o','Gust restores the verified object to Zig’s project cache. Even forced remote mode accepts this hit without contacting a worker.');
    return finish('The client reuses its own copy',steps.at(-1).why,'hit',true);
  }
  step('Client','Cache miss','Zig needs add.o. The client starts the build and has no usable Gust result for this exact compilation.');
  if(!auto&&mode!=='remote') return local('This setting keeps the job on the client. Gust skips both worker lookup and worker compilation.');
  if(auto&&connection==='cold'&&capacity==='free')
    return local('A local slot is free. Automatic mode takes it before opening an SSH gateway, even if the gateway lists a copy.');

  const listed=copy==='listed'||copy==='stale';
  const directory=connection==='direct'?'The client checks its private directory.':
    connection==='open'?'The client checks the directory over the open gateway.':
    auto?'The client stays full past the short wait. Gust opens the gateway to check its directory.':
    'Remote mode opens the gateway without waiting for a local slot.';
  step('Directory',listed?'Try worker A':'No listing',directory+(listed?
    ' Worker A previously returned this result. Gust asks for the object by key, without sending source code.':
    ' No worker has reported a copy here. Gust can now schedule a compile.'));
  if(listed&&worker==='offline'){
    step('Worker A','Unreachable','The connection fails. Gust keeps the listing because the worker may still have the file.');
    return local('Worker A is unreachable. Gust keeps the listing and uses the next free client slot.');
  }
  if(copy==='stale')
    step('Worker A','Copy gone','Worker A confirms the result is missing. Gust asks to remove only this version of the listing. This read cannot start Zig.');

  const discovered=copy==='listed';
  const cached=discovered||copy==='unlisted';
  if(discovered){
    step('Worker A','Send copy','The worker checks the record and the object bytes, then sends the result. Neither machine needs to run Zig for this request.');
  }else{
    if(auto&&capacity==='free')
      return local('With no verified worker copy, the free client slot gets the job before any worker submission.');
    if(worker==='offline'){
      step('Worker A','Unreachable','The only enrolled worker cannot accept the job.');
      return local('The only worker is unreachable. Gust uses the next available local slot, even in forced remote mode.');
    }
    const placement=auto?'The client is full and worker A gets a slot first. ':'Remote mode offers worker A the job even if the client has room. ';
    step('Worker A',cached?'Find copy':'Run Zig',placement+(cached?
      'The worker finds an unlisted copy in its store and returns add.o without compiling.':
      'The worker checks its own store, requests missing inputs and runs Zig to make add.o.'));
    if(auto&&capacity==='late')
      return local('After dispatch a client slot opens with no new work waiting. In this example the client runs Zig, finishes first and keeps its own result.',
        'The client overtakes worker A');
  }
  if(worker==='reject'){
    step('Client','Reject result','Restoring the worker’s reply fails. Gust records a retry and does not advertise this result.');
    return local('A local slot retries the job, even in forced remote mode. This example assumes the local build succeeds.',
      'The client retries after a failed restore');
  }
  step('Client','Verify add.o','The client checks the reply, output bytes and current inputs, restores add.o and records A as a holder for future builds.');
  const overview=discovered?steps[1].why:steps.at(-2).why;
  return finish(cached?'Worker A sends its cached object':'Worker A compiles add.zig',overview,'remote',cached,discovered);
}

function showZigPath(){
  const ui=name=>byId('routing-'+name);
  const controls=['mode','client','connection','capacity','copy','worker'];
  const icons={
    Client:'M2 3h20v13H2z M12 16v4 M7 20h10',
    Directory:'M4 6a8 3 0 1 1 16 0a8 3 0 1 1-16 0v12a8 3 0 1 0 16 0V6 M4 12a8 3 0 1 0 16 0',
    'Worker A':'M3 3h18v7H3z M3 14h18v7H3z M7 6v1 M7 17v1'
  };
  const arrow='<svg aria-hidden="true" class="routing-arrow" viewBox="0 0 22 12"><path d="M1 6H20M15 1l5 5-5 5" fill="none" stroke="currentColor" stroke-width="1.7"/><circle cx="4" cy="6" r="3.5" fill="currentColor"/></svg>';
  const node=({who,label},i)=>{
    const role=who==='Worker A'?'holder':who==='Directory'?'directory':'client-step';
    return '<li class="'+role+'"><button><svg aria-hidden="true" width="26" height="26" viewBox="0 0 24 24"><path d="'+
      icons[who]+'" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linejoin="round"/></svg>'+
      who+'<b>'+label+'</b></button>'+(i?arrow:'')+'</li>';
  };
  let steps,buttons,position,timer,overview;
  function display(i,playing=false){
    clearTimeout(timer);
    timer=undefined;
    position=i;
    const last=i===steps.length-1;
    buttons.forEach((button,index)=>button.ariaCurrent=i===index?'step':null);
    ui('current').textContent=i<0?'':(i+1)+' of '+steps.length+' · '+steps[i].who+'.';
    ui('why').textContent=i<0?overview:steps[i].why;
    ui('back').disabled=i<=0;
    ui('next').disabled=last;
    ui('all').disabled=i<0;
    if(playing&&!last) timer=setTimeout(()=>display(i+1,true),5200);
    ui('play').textContent=timer!==undefined?'Pause':last?'Replay':i<0?'Play':'Resume';
  }
  function update(){
    const settings=Object.fromEntries(controls.map(name=>[name,ui(name).value]));
    const result=zigPath(settings);
    const pool=settings.client==='miss'&&['auto','remote'].includes(settings.mode);
    ui('capacity').disabled=!pool||settings.mode!=='auto';
    ui('connection').disabled=!pool;
    ui('copy').disabled=ui('worker').disabled=!result.steps.some(s=>s.who==='Directory');
    steps=result.steps;
    overview=result.overview;
    ui('command').textContent=result.command;
    ui('trace').textContent=JSON.stringify(result.trace);
    ui('outcome').textContent=result.title;
    ui('path').innerHTML=steps.map(node).join('');
    buttons=ui('path').querySelectorAll('button');
    buttons.forEach((button,i)=>button.onclick=()=>display(i));
    const playing=timer!==undefined;
    display(playing?0:-1,playing);
  }
  ui('play').onclick=()=>display(position===steps.length-1||position<0?0:position,timer===undefined);
  ui('next').onclick=()=>display(position+1);
  ui('back').onclick=()=>display(position-1);
  ui('all').onclick=()=>display(-1);
  for(const name of controls) ui(name).onchange=update;
  update();
}

if(typeof module!=='undefined') module.exports={zigPath};
else if(page==='routing') showZigPath();
