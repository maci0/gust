import {test} from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import routing from './cache-routing.js';

const example={mode:'auto',client:'miss',connection:'direct',capacity:'busy',copy:'listed',worker:'ready'};
const path=changes=>routing.zigPath({...example,...changes});
const labels=changes=>path(changes).steps.map(s=>s.label);
const choices={
  mode:['auto','local','remote','flag','off'],client:['miss','hit'],connection:['direct','open','cold'],
  capacity:['busy','free','late'],copy:['listed','empty','stale','unlisted'],worker:['ready','offline','reject']
};

test('commands use the CLI settings and trace fields of this checkout',()=>{
  const source=file=>readFileSync('internal/'+file,'utf8');
  const config=source('fleet/config.go'), app=source('app/app.go'), trace=source('app/trace.go');
  const modes=config.match(/switch c.Route = os.Getenv\("GUST_ROUTE"\); c.Route \{\s*case (.*):/)[1];
  assert.deepEqual([...modes.matchAll(/"(\w+)"/g)].map(m=>m[1]).sort(),choices.mode.slice(0,3));
  assert.match(source('fleet/route.go'),/defaultRoute\s+= "auto"/);
  assert.match(config,/os.Getenv\("GUST_WORKERS"\)/);
  assert.match(config,/names != "off"/);
  for(const flag of ['--local','--trace=json']) assert.ok(app.includes('case "'+flag+'":'));
  const prefixes=['GUST_ROUTE=auto gust','GUST_ROUTE=local gust','GUST_ROUTE=remote gust','gust --local','GUST_WORKERS=off gust'];
  for(const [i,mode] of choices.mode.entries()) assert.equal(path({mode}).command,prefixes[i]+' --trace=json zig build');
  for(const key of ['event','cached','discovered']) assert.ok(trace.includes('json:"'+key));
  for(const event of ['hit','remote','local']) assert.ok(trace.includes('case "'+event+'"'));
});

test('trace and placement invariants hold for every combination of example conditions',()=>{
  function check(settings,keys){
    if(keys.length){
      const [k,...rest]=keys;
      for(const value of choices[k]) check({...settings,[k]:value},rest);
      return;
    }
    const {mode,client,connection,capacity,copy,worker}=settings;
    const {steps,trace}=path(settings);
    const places=steps.map(s=>s.who);
    const job=JSON.stringify(settings);
    assert.equal(places[0],'Client',job);
    assert.equal(places.at(-1),'Client',job);
    assert.equal(trace.event==='hit',client==='hit',job);
    if(client==='hit'||['local','flag','off'].includes(mode)){
      assert.ok(places.every(p=>p==='Client'),job);
    }
    if(client==='miss'&&mode==='remote') assert.ok(places.includes('Worker A'),job);
    if(client==='miss'&&mode==='auto'){
      assert.equal(places.includes('Directory'),connection!=='cold'||capacity!=='free',job);
      if(capacity==='free'||capacity==='late') assert.ok(trace.event==='local'||trace.discovered,job);
    }
    if(worker!=='ready') assert.notEqual(trace.event,'remote',job);
    if(trace.event==='remote'){
      assert.equal(trace.cached,copy==='listed'||copy==='unlisted',job);
      assert.equal(Boolean(trace.discovered),copy==='listed',job);
      assert.equal(steps.at(-1).label,'Verify add.o',job);
    }
    if(trace.event==='local'){
      assert.deepEqual(steps.slice(-2).map(s=>s.label),['Run Zig','Use add.o'],job);
      assert.equal(trace.cached,false,job);
    }
  }
  check({},Object.keys(choices));
});

test('a directory read can avoid a compile, decline it, or fail before normal placement',()=>{
  assert.deepEqual(labels({capacity:'free'}),['Cache miss','Try worker A','Send copy','Verify add.o']);
  assert.deepEqual(labels({capacity:'free',connection:'cold'}),['Cache miss','Run Zig','Use add.o']);
  assert.deepEqual(labels({mode:'remote',capacity:'free',connection:'cold'}),labels({}));
  assert.deepEqual(labels({copy:'stale'}),['Cache miss','Try worker A','Copy gone','Run Zig','Verify add.o']);
  assert.deepEqual(labels({copy:'unlisted'}),['Cache miss','No listing','Find copy','Verify add.o']);
  assert.deepEqual(labels({worker:'offline'}),['Cache miss','Try worker A','Unreachable','Run Zig','Use add.o']);
  assert.deepEqual(labels({mode:'remote',worker:'reject'}),['Cache miss','Try worker A','Send copy','Reject result','Run Zig','Use add.o']);
  assert.deepEqual(path({copy:'empty',capacity:'late'}).steps.slice(-3).map(s=>s.who),['Worker A','Client','Client']);
  assert.deepEqual(path({mode:'remote',copy:'empty',capacity:'late'}).trace,{event:'remote',cached:false});
});
