import {test} from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import {runInNewContext} from 'node:vm';
import {build} from './cache-report.mjs';

const html=build();
const view=html.match(/<main id="architecture-view"[\s\S]*?<\/main>/)[0];
const read=path=>readFileSync(path,'utf8');

function openPage(){
  const elements=Object.fromEntries([...html.matchAll(/id="([\w-]+)"/g)].map(([,id])=>[id,{dataset:{}}]));
  const el=id=>elements['calc-'+id];
  for(const [,id,value] of view.matchAll(/<select id="([\w-]+)"><option value="(\w+)"/g)){
    elements[id].value=value;
  }
  let tick;
  runInNewContext(html.split('<script>')[1].split('</script>')[0],{
    document:{getElementById:id=>elements[id],querySelectorAll:()=>[]},
    location:{search:'?tab=architecture',hash:''},URLSearchParams,
    setInterval(fn){assert.equal(tick,undefined);tick=fn;return 1},
    clearInterval(){tick=undefined}
  },{timeout:3000});
  assert.equal(elements['architecture-view'].hidden,false);
  assert.equal(elements['architecture-link'].ariaCurrent,'page');
  assert.equal(elements['page-title'].textContent,'How Gust works');
  for(const [id,item] of Object.entries(elements)){
    if(id.endsWith('-view')&&id!=='architecture-view')assert.equal(item.hidden,true,id);
  }
  const choose=(id,value)=>{
    assert.ok(view.includes('value="'+value+'"'));
    el(id).value=value;
    el(id).onchange();
  };
  return {el,choose,clock:()=>tick};
}

test('the build diagram agrees with the calculator sources and the two-worker check',()=>{
  const fixture=file=>read('examples/zig-objects/'+file);
  const graph=fixture('build.zig');
  assert.match(graph,/inline for .*"add", "mul"/);
  assert.match(graph,/b\.addObject\([\s\S]+app\.addObjectFile\(obj\.getEmittedBin\(\)\)/);
  assert.match(graph,/b\.addExecutable\(.+\.name = "calc"/);
  assert.match(fixture('main.zig'),/mul\(add\(1, 5\), 7\)/);
  assert.match(fixture('add.zig'),/return a \+ b;/);
  assert.match(fixture('mul.zig'),/return a \* b;/);
  assert.match(fixture('placement.jq'),/\.cached == false[\s\S]+unique \| length\) == 2[\s\S]+\.name == "calc" and \.event == "local"/);
  assert.match(view,/add\.zig[\s\S]+add\.o[\s\S]+mul\.zig[\s\S]+mul\.o[\s\S]+Client verifies both objects[\s\S]+main\.zig[\s\S]+Run <code>calc/);
  const {el}=openPage();
  const guide=read('docs/guides/zig.md');
  assert.ok(guide.includes(el('command').textContent));
  assert.match(guide,/a \+ b \+ 1.+printed .49./);
  assert.match(html,/href="\?tab=architecture">How Gust works/);
  assert.match(html,/@media\(prefers-reduced-motion:no-preference\)/);
  assert.match(view,/id="calc-caption" role="status" aria-atomic="true"/);
  assert.doesNotMatch(view,/<details[^>]+ open/);
});

test('changing the route and code updates both objects, settings and final result',()=>{
  const {el,choose}=openPage();
  const config=read('docs/contracts/configuration.md');
  for(const [route,add,mul] of [['remote','Worker A','Worker B'],['auto','Client','Worker A'],['local','Client','Client']]){
    choose('route',route);
    for(const code of ['original','edit']){
      choose('code',code);
      const edited=code==='edit';
      assert.equal(el('add-place').textContent,add);
      assert.equal(el('mul-place').textContent,edited?'Client cache':mul);
      assert.equal(el('mul-action').textContent,edited?'Reuse multiplication':'Compile multiplication');
      assert.equal(el('add-file').textContent,route==='remote'?'Return object file':'Local object file');
      assert.equal(el('mul-file').textContent,edited?'Reused object file':route==='local'?'Local object file':'Return object file');
      assert.equal(el('result').textContent,edited?'49':'42');
      const flags=el('command').textContent.split(' gust ')[0].split(' ');
      assert.equal(flags[0],'GUST_ROUTE='+route);
      assert.equal(flags.includes('GUST_LOCAL_JOBS=1'),route==='auto');
      assert.equal(flags.includes('GUST_WORKER_SLOTS=1'),route==='remote');
      for(const flag of flags)assert.ok(config.includes('| `'+flag.split('=')[0]+'` |'));
      assert.match(el('example').textContent,new RegExp('^GUST_ROUTE='+route));
      for(let i=1;i<=5;i++){
        el('step').onclick();
        assert.equal(el('flow').dataset.step,i);
        assert.match(el('caption').textContent,new RegExp('^Step '+i+' of 5'));
        if(i===3)assert.equal(el('caption').textContent.includes('returns'),route==='remote'||route==='auto'&&!edited);
      }
      assert.ok(el('caption').textContent.includes(el('result').textContent));
    }
  }
});

test('play starts on demand, stops after the run and clears timers on settings changes',()=>{
  const {el,choose,clock}=openPage();
  assert.equal(clock(),undefined);
  const play=el('play');
  play.onclick();
  assert.equal(play.textContent,'Pause');
  clock()();
  play.onclick();
  assert.equal(clock(),undefined);
  assert.equal(el('flow').dataset.step,2);
  play.onclick();
  for(let i=3;i<=5;i++)clock()();
  assert.equal(clock(),undefined);
  assert.equal(play.textContent,'Replay');
  play.onclick();
  assert.equal(el('flow').dataset.step,1);
  el('step').onclick();
  assert.equal(clock(),undefined);
  assert.equal(el('flow').dataset.step,2);
  for(const action of [()=>choose('route','auto'),()=>choose('code','edit'),()=>el('reset').onclick()]){
    play.onclick();
    action();
    assert.equal(clock(),undefined);
    assert.equal(el('flow').dataset.step,0);
    assert.equal(play.textContent,'Play');
  }
});
