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
import { createFirewallModel } from '../cmd/ruopenray-ui/web/firewall-model.js';
import { createDiagnosticsDomainView } from '../cmd/ruopenray-ui/web/diagnostics-domain-view.js';
import { maskPrivateView } from '../cmd/ruopenray-ui/web/privacy-view.js';
import { createSettingsView } from '../cmd/ruopenray-ui/web/settings-view.js';
import { createGeoView } from '../cmd/ruopenray-ui/web/geo-view.js';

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

test('firewallPendingReasons reports P2P UDP bypass drift instead of returning false', () => {
  const state = {
    firewallRouterMode: 'tproxy',
    firewallBypassMode: 'off',
    firewallDeviceMode: 'all',
    firewallPortMode: 'custom',
    firewallPorts: ['80', '443'],
    firewallDnsIntercept: true,
    firewallBlockQuic: false,
    firewallKillSwitchEnabled: false,
    firewallP2PUdp: ['192.168.1.50'],
    firewallStatus: {
      active: true,
      persistent: true,
      routerMode: 'tproxy',
      ipRule: true,
      ipRoute: true,
      hotplug: true,
      bypassMode: 'off',
      deviceMode: 'all',
      devices: [],
      portMode: 'custom',
      ports: ['80', '443'],
      serviceBypass: [],
      dnsIntercept: true,
      blockQuic: false,
      killSwitch: false,
      p2pUdpBypass: []
    }
  };
  const model = createFirewallModel({
    state,
    configInbounds: () => [],
    configOutbounds: () => [],
    routeRules: () => [],
    splitRouteValues: () => [],
    deviceRules: () => [],
    routeRuleName: () => '',
    describeRouteRule: () => ''
  });
  assert.equal(model.firewallReadyStatus(state.firewallStatus), false);
  const reasons = model.firewallPendingReasons(state.firewallStatus);
  assert.ok(Array.isArray(reasons));
  assert.ok(reasons.some((item) => item.includes('P2P UDP')));
});

test('diagnosticsDomainView keeps data-domain-to-route intact in privacyMode', () => {
  const state = { privacyMode: true, logs: '' };
  const view = createDiagnosticsDomainView({
    state,
    escapeHtml: String,
    accessLogRows: () => [],
    accessLogTable: () => '',
    aggregateLogDomains: () => [{ host: 'youtube.com', devices: new Set(['192.168.1.2']), protocols: new Set(['tcp']), outbound: new Set(['proxy']) }],
    domainDiagnosticRows: () => [],
    proxyOutbounds: () => []
  });
  const html = view.diagnosticsDomainView();
  assert.match(html, /<strong>Домен<\/strong>/);
  assert.match(html, /data-domain-to-route="youtube\.com"/);
});

test('maskPrivateView preserves timestamps, filenames and paths while redacting secrets and IPs', () => {
  const textNode = {
    nodeType: 3,
    data: '04:30:12 config.json geoip.dat /etc/ruopenray-ui/profiles/default.json 192.168.50.1 fe80::1 youtube.com AbCdEf1234567890GhIjKl1234567890',
    parentElement: { tagName: 'DIV', closest: () => null, hasAttribute: () => false }
  };
  const optionText = {
    nodeType: 3,
    data: 'youtube.com',
    attrs: new Map(),
    parentElement: {
      tagName: 'OPTION',
      textContent: 'youtube.com',
      closest: () => null,
      hasAttribute(name) { return optionText.attrs.has(name); },
      setAttribute(name, value) { optionText.attrs.set(name, value); }
    }
  };
  const inputNode = {
    value: '192.168.50.1',
    id: 'plain',
    type: 'text',
    autocomplete: '',
    getAttribute: () => null,
    closest: () => null,
    matches: (selector) => selector.includes('input'),
    querySelectorAll: () => [],
    ownerDocument: {
      createTreeWalker: () => {
        const nodes = [textNode, optionText];
        let idx = 0;
        return {
          get currentNode() { return nodes[idx - 1]; },
          nextNode() { return idx++ < nodes.length; }
        };
      }
    }
  };
  maskPrivateView(inputNode);
  assert.equal(inputNode.type, 'password');
  assert.equal(optionText.attrs.get('value'), 'youtube.com');
  assert.equal(optionText.data, '••••');
  assert.match(textNode.data, /04:30:12/);
  assert.match(textNode.data, /config\.json/);
  assert.match(textNode.data, /geoip\.dat/);
  assert.match(textNode.data, /\/etc\/ruopenray-ui\/profiles\/default\.json/);
  assert.doesNotMatch(textNode.data, /192\.168\.50\.1|fe80::1|youtube\.com|AbCdEf1234567890/);
});

test('settingsPanel prefers state.status.failover over stale state.failoverRuntime', () => {
  const state = {
    settingsView: 'service',
    status: { failover: { switchesTotal: 7, consecutiveFails: 2, lastError: 'fresh-err' } },
    failoverRuntime: { switchesTotal: 1, consecutiveFails: 0, lastError: 'stale-err' },
    failoverSettings: { enabled: true },
    notifySettings: { events: {} }
  };
  const { settingsPanel } = createSettingsView({ state, byteSize: () => '0 B', escapeHtml: String });
  const html = settingsPanel();
  assert.match(html, /fresh-err/);
  assert.doesNotMatch(html, /stale-err/);
  assert.match(html, /<strong>7<\/strong>/);
});

test('routeRuleKey does not mutate legacy routeNames while both rules resolve their label', () => {
  const legacy = JSON.stringify({ type: 'field', outboundTag: 'proxy', balancerTag: '', network: '', kind: 'domain', values: ['example.org'] });
  const state = { routeNames: { [legacy]: 'LegacyLabel' } };
  const model = createRoutingModel({ state });
  const a = { type: 'field', outboundTag: 'proxy', domain: ['example.org'], port: '80' };
  const b = { type: 'field', outboundTag: 'proxy', domain: ['example.org'], port: '443' };
  assert.equal(model.routeRuleName(a), 'LegacyLabel');
  assert.equal(model.routeRuleName(b), 'LegacyLabel');
  assert.equal(Object.hasOwn(state.routeNames, legacy), true);
  assert.equal(Object.keys(state.routeNames).length, 1);
});

test('geoPanel renders skipUnusedGeoip toggle state from geoSkipUnusedGeoip', () => {
  const state = {
    geoStatus: { presets: [], files: [], disk: {}, storage: {}, audit: {} },
    geoBasePreset: 'loyalsoldier',
    geoExtraPresets: [],
    geoCustomSources: [],
    geoCustomSourceIds: [],
    geoUserLists: [],
    geoScheduleEnabled: true,
    geoScheduleInterval: 'daily',
    geoScheduleWeekday: '0',
    geoScheduleTime: '04:30',
    geoSkipUnusedGeoip: true
  };
  const { geoPanel } = createGeoView({ state, escapeHtml: String, stat: () => '' });
  const html = geoPanel();
  assert.match(html, /id="geoSkipUnusedGeoip"[^>]*checked/);
});
