// Illustrate the two independent compiler calls in examples/zig-objects.
if(page==='architecture'){
  const el=id=>byId('calc-'+id);
  const play=el('play');
  let step=0,timer,steps;

  function path(part,kind,place){
    el(part+'-site').dataset.kind=kind;
    el(part+'-place').textContent=place;
    el(part+'-file').textContent={
      worker:'Return object file',client:'Local object file',cache:'Reused object file'
    }[kind];
  }

  function configure(){
    const route=el('route').value;
    const remote=route==='remote',auto=route==='auto',edit=el('code').value==='edit';
    const add=remote?'Worker A':'Client';
    const mul=edit?'Client cache':remote?'Worker B':auto?'Worker A':'Client';
    path('add',remote?'worker':'client',add);
    path('mul',edit?'cache':route==='local'?'client':'worker',mul);
    el('mul-action').textContent=edit?'Reuse multiplication':'Compile multiplication';
    el('result').textContent=edit?'49':'42';

    const settings='GUST_ROUTE='+route+(remote?' GUST_WORKER_SLOTS=1':auto?' GUST_LOCAL_JOBS=1':'');
    el('command').textContent=settings+' gust --trace=json zig build -j2 -Doptimize=small';
    el('change').textContent=edit?
      'After the original build, change add.zig to return a + b + 1. Keep Gust’s cache and rebuild. Run ./zig-out/bin/calc to see 49.':
      'Start with no copies of either result. After the build, run ./zig-out/bin/calc to see 42.';
    const notes={
      remote:edit?'A worker recompiles addition. The client already has multiplication.':
        'This example requests workers first. Each compiles one uncached object.',
      auto:edit?'The client has room to recompile addition and a saved copy of multiplication.':
        'Automatic is the default. Here we allow one local job, so a ready worker can take the second.',
      local:edit?'The client recompiles addition and keeps its copy of multiplication.':
        'The client compiles both parts. Neither object is cached.'
    };
    el('example').textContent=settings+' · '+notes[route];
    const compiling=edit?(remote?add:'The client')+' recompiles addition. The client restores multiplication from its own cache.':
      route==='local'?'The client runs both compiler calls.':
      (auto?'The client':add)+' compiles addition while '+mul+' compiles multiplication.';
    const transfer=remote?(edit?'Worker A returns add.o. The client already has mul.o.':
      'Worker A returns add.o and Worker B returns mul.o to the client.'):
      auto&&!edit?'Worker A returns mul.o. The client produced add.o itself.':'Both object files are already on the client.';
    steps=[
      edit?'The edited function adds 1 to the sum. Only addition and the executable need rebuilding. The answer changes from 42 to (1 + 5 + 1) × 7 = 49.':
        'Zig requests addition and multiplication separately. Each object file contains the machine code for one function. The finished program calculates (1 + 5) × 7 = 42.',
      edit?'Only add.zig changed. Gust finds a verified local copy of mul.o.':
        'Zig requests two independent objects. Gust finds no previous result for either one.',
      compiling,transfer,
      'The client checks the objects and inputs. Zig links both objects with main.zig into one executable, calc.',
      edit?'Run calc separately on the client. Adding 1 to the sum changes the result from 42 to 49.':
        'Run calc separately on the client. It calculates (1 + 5) × 7 and prints 42.'
    ];
    reset();
  }

  function show(){
    el('flow').dataset.step=step;
    el('caption').textContent=(step?'Step '+step+' of '+(steps.length-1)+' · ':'')+steps[step];
    play.textContent=timer?'Pause':step===steps.length-1?'Replay':step?'Resume':'Play';
  }
  function pause(){
    clearInterval(timer);
    timer=undefined;
  }
  function reset(){
    pause();
    step=0;
    show();
  }
  function advance(){
    step=step===steps.length-1?1:step+1;
    if(step===steps.length-1)pause();
    show();
  }
  play.onclick=()=>{
    if(timer){pause();show();return}
    timer=setInterval(advance,4500);
    if(!step||step===steps.length-1)advance();
    else show();
  };
  el('step').onclick=()=>{pause();advance()};
  el('reset').onclick=reset;
  el('route').onchange=el('code').onchange=configure;
  configure();
}
