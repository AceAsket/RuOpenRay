import test from 'node:test';
import assert from 'node:assert/strict';
import { changeReserve, groupControls } from '../cmd/ruopenray-ui/web/failover-groups.js';

test('Joint confirmation is opt-in and only shown for multiple groups', () => {
  const groups = [{balancerTag:'a',reserves:['r1']},{balancerTag:'b',reserves:['r2']}];
  assert.match(groupControls({}, {groups,fastJointFailure:true}, {},String), /id="failoverFastJoint" checked/);
  assert.doesNotMatch(groupControls({}, {groups}, {},String), /id="failoverFastJoint" checked/);
  assert.doesNotMatch(groupControls({}, {groups:groups.slice(1)}, {},String), /id="failoverFastJoint"/);
});

test('Intermittent checks are per group, display their own window and survive reserve edits', () => {
  const groups = [{balancerTag:'a',reserves:['r1'],detectInstability:true},{balancerTag:'b',reserves:['r2']}];
  const edited = changeReserve(groups, 'a', 1, 'r3');
  const html = groupControls({}, {groups:edited,failThreshold:3}, {groups:{a:{active:'r1',recentFails:2}}},String);
  assert.match(html,/data-vpn-instability="a" checked/);
  assert.doesNotMatch(html,/data-vpn-instability="b" checked/);
  assert.match(html,/Сбоев за последние 5 проверок · 2/);
  assert.match(groupControls({}, {groups,failThreshold:4}, {},String),/4 сбоях за последние 7 проверок/);
});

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
