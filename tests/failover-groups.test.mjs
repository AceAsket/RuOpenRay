import test from 'node:test';
import assert from 'node:assert/strict';
import { changeReserve, groupControls } from '../cmd/ruopenray-ui/web/failover-groups.js';

test('Independent priorities can share an exit without mutating saved settings', () => {
  const saved = [{balancerTag:'fi', reserves:['ee','nl','se']}];
  const both = changeReserve(saved,'de',0,'ee');
  const changed = changeReserve(both,'fi',1,'');
  assert.deepEqual(changed,[{balancerTag:'fi', reserves:['ee','se']},{balancerTag:'de',reserves:['ee']}]);
  assert.deepEqual(saved[0].reserves,['ee','nl','se']);
  assert.deepEqual(changeReserve(both,'de',0,''),saved);
  assert.deepEqual(changeReserve(both,'fi',2,'ee')[0].reserves,['se','nl','ee']);
});

test('Single-selector groups show recovery time and omit direct and ambiguous selectors', () => {
  const config = {
    outbounds:['foo','foo-2','de','ee'].map(tag => ({tag,protocol:'vless'})).concat([{tag:'direct',protocol:'freedom'}]),
    routing:{balancers:[{tag:'bad',selector:['foo']},{tag:'good',selector:['de']}]}
  };
  const out = groupControls({config},{groups:[{balancerTag:'good',reserves:['ee']}]},
    {groups:{good:{active:'ee',stableSec:240,favoriteOk:true}}},String);
  assert.match(out,/240 из 300 сек/);
  assert.match(out,/data-vpn-group="good"/);
  assert.doesNotMatch(out,/data-vpn-group="bad"|value="direct"/);
});
