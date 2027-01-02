import {test} from 'node:test';
import assert from 'node:assert/strict';
import {affected,missing} from './cache-freshness.mjs';
import {readFileSync} from 'node:fs';

const original=readFileSync('docs/assets/cache-report.html','utf8');
const changed=view=>original.replace('id="'+view+'-view"','id="'+view+'-view" data-updated');

test('a new source file inherits the obligations of its package',()=>{
  for(const path of ['fleet/future.go','resultindex/shard.go','relay/request.go','worker/slots.go','app/trace.go'])
    assert.deepEqual(affected('internal/'+path),['routing']);
  for(const path of ['examples/zig-objects/build.zig','internal/shim/shim.zig','internal/zig/plan.go'])
    assert.deepEqual(affected(path),['architecture']);
  for(const path of ['internal/app/app.go','internal/fleet/config.go','internal/worker/server.go','internal/store/restore.go','docs/contracts/configuration.md'])
    assert.deepEqual(affected(path),['architecture','routing']);
  for(const path of ['docs/reports/cache-discovery/revisions.json','internal/worker/cache_test.go','internal/zig/testdata/fixture.zig'])
    assert.deepEqual(affected(path),[]);
});

test('editing a different view or a measurement cannot silently satisfy a change',()=>{
  const inputs=['internal/fleet/new.go','scripts/cache-architecture.js','scripts/cache-report.test.mjs'];
  assert.match(missing(inputs,original,changed('architecture'))[0],/routing covers internal\/fleet\/new.go/);
  assert.deepEqual(missing(inputs,original,changed('routing')),[]);
  assert.deepEqual(missing([...inputs,'scripts/cache-routing.test.mjs'],original,original),[]);
  assert.deepEqual(missing(['internal/fleet/config.go'],original,original).length,2);
  assert.deepEqual(missing(['internal/fleet/config.go','scripts/cache-routing.js'],original,changed('architecture')),[]);
  assert.deepEqual(missing(['internal/fleet/route.go'],original,original.replace(/\n/g,'\n ')).length,1);
});
