import assert from 'node:assert/strict';
import test from 'node:test';
import { createDnsModel, explicitUdpSupported } from '../cmd/ruopenray-ui/web/dns-model.js';
import { firewallDraftFromStatus } from '../cmd/ruopenray-ui/web/firewall-state.js';
import { isBlockOutbound } from '../cmd/ruopenray-ui/web/outbound-tags.js';
import { patchServerEditField, serverEditFields } from '../cmd/ruopenray-ui/web/server-edit-model.js';
import { createRoutingModel } from '../cmd/ruopenray-ui/web/routing-model.js';
import { createSettingsActions } from '../cmd/ruopenray-ui/web/settings-actions.js';
import { createImportDialogView } from '../cmd/ruopenray-ui/web/import-dialog-view.js';
import { warpPanelView } from '../cmd/ruopenray-ui/web/warp-view.js';
import { isAuthError } from '../cmd/ruopenray-ui/web/refresh.js';

test('explicit UDP requires a stable compatible Xray, bare IPv6 checks use brackets', () => {
  const model = createDnsModel({ state: {} });
  assert.equal(model.normalizeDnsAddressInput('udp://192.0.2.1').unsupported, true);
  assert.equal(model.normalizeDnsAddressInput('2001:db8::1').check, '[2001:db8::1]:53');
  assert.equal(explicitUdpSupported('Xray 26.12.22-rc.1'), false);
  assert.equal(explicitUdpSupported('Xray 26.12.22'), true);
  assert.equal(isAuthError({ status: 401 }), true);
});

test('protocol migration preserves numeric port, removes null arrays, respects flat credentials', () => {
  const flat = { protocol: 'socks', settings: { user: 'alice', pass: 'example', servers: null } };
  const edited = patchServerEditField(flat, 'address', 'proxy.example.org');
  assert.equal(edited.settings.user, 'alice');
  assert.equal(edited.settings.servers, undefined);
  const old = { protocol: 'vless', settings: { vnext: [{ address: 'example.org', port: '443', users: [] }] } };
  const next = patchServerEditField(old, 'protocol', 'trojan');
  assert.equal(serverEditFields(next).port, 443);
  assert.equal(serverEditFields(patchServerEditField(old, 'id', 'test')).id, 'test');
});

test('firewall editor preserves geo references and UDP exceptions', () => {
  const draft = firewallDraftFromStatus({ active: true, killSwitch: true,
    killSwitchGeosite: ['one'], killSwitchGeoip: ['two'], killSwitchExt: ['ext:test.dat:three'],
    p2pUdpBypass: ['192.0.2.7'] });
  assert.deepEqual(draft.firewallP2PUdp, ['192.0.2.7']);
  assert.equal(draft.firewallKillSwitchTargets, 'geoip:two\ngeosite:one\next:test.dat:three');
  assert.equal(isBlockOutbound({ protocol: ' Freedom ', settings: { firewall: [{ action: 'block' }] } }), true);
});

test('route labels distinguish port conditions and survive object key order', () => {
  const { routeRuleKey } = createRoutingModel({ state: { routeNames: {} } });
  const a = { domain: ['example.org'], port: '80' };
  assert.notEqual(routeRuleKey(a), routeRuleKey({ ...a, port: '443' }));
  assert.equal(routeRuleKey(a), routeRuleKey({ port: '80', domain: a.domain }));
});

test('an expired storage request cannot replace the next session report', async () => {
  let complete;
  const state = { token: 'first' };
  const actions = createSettingsActions({ state, render() {}, request: () => new Promise((resolve) => { complete = resolve; }) });
  const pending = actions.refreshStorageReport();
  Object.assign(state, { token: 'second', storageCleaning: 'next', storageReport: 'next' });
  complete('stale');
  await pending;
  assert.equal(state.storageReport, 'next');
  assert.equal(state.storageCleaning, 'next');
});

test('privacy hides the WARP endpoint and subscription preview addresses', () => {
  const state = { privacyMode: true, warpEndpoint: 'secret.example.org:2408' };
  const deps = { state, escapeHtml: String };
  assert.doesNotMatch(warpPanelView(deps), /secret\.example/);
  const view = createImportDialogView(deps);
  assert.doesNotMatch(view.previewBox({ tag: 'hidden-name', address: 'secret.example.org', port: 443 }), /secret\.example|hidden-name/);
});
