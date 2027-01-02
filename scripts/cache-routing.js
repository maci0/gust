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
  const finish=(title,event,cached=false,discovered=false)=>({
    title,steps,command,trace:{event,cached,...(discovered?{discovered:true}:{})}
  });
  const local=(why,title='The client compiles add.zig')=>{
    step('Client','Run Zig',why);
    step('Client','Use add.o','Gust rechecks the inputs and saves the successful result locally. The build can link the object when its other inputs are ready.');
    return finish(title,'local');
  };
  if(client==='hit'){
    step('Client','Cache hit','The compiler, target, flags and inputs match a result already in the client’s Gust cache.');
    step('Client','Restore add.o','Gust restores the verified object to Zig’s project cache. Even forced remote mode accepts this hit without contacting a worker.');
    return finish('The client reuses its own copy','hit',true);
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
    ' A previously returned this result. Gust asks for the object by key, without sending source code.':
    ' No worker has reported a copy here. Gust can now schedule a compile.'));
  if(listed&&worker==='offline'){
    step('Worker A','Unreachable','The connection fails. Gust keeps the listing because the worker may still have the file.');
    return local('No other enrolled worker can supply the object in this example. A client slot handles the job when available.');
  }
  if(copy==='stale')
    step('Worker A','Copy gone','A confirms the result is missing. Gust asks to remove only this version of the listing. This read cannot start Zig.');

  const discovered=copy==='listed';
  const cached=discovered||copy==='unlisted';
  if(discovered){
    step('Worker A','Send copy','A checks the record and the object bytes, then sends the result. Neither machine needs to run Zig for this request.');
  }else{
    if(auto&&capacity==='free')
      return local('With no verified worker copy, the free client slot gets the job before any worker submission.');
    if(worker==='offline'){
      step('Worker A','Unreachable','The only enrolled worker cannot accept the job.');
      return local('Gust uses a local slot as soon as one is available. Forced remote mode also allows this recovery.');
    }
    const placement=auto?'The client is full and A gets a slot first. ':'Remote mode offers A the job even if the client has room. ';
    step('Worker A',cached?'Find copy':'Run Zig',placement+(cached?
      'A checks its own store on submission and finds an unlisted copy. It can return add.o without compiling.':
      'A checks its own store, requests missing inputs and runs Zig to make add.o.'));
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
  return finish(cached?'Worker A sends its cached object':'Worker A compiles add.zig','remote',cached,discovered);
}

if(typeof module!=='undefined') module.exports={zigPath};
