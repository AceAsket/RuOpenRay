import test from 'node:test';
import assert from 'node:assert/strict';

import { createRoutingActions } from '../cmd/ruopenray-ui/web/routing-actions.js';
import { createRoutingModel } from '../cmd/ruopenray-ui/web/routing-model.js';
import { createFirewallModel } from '../cmd/ruopenray-ui/web/firewall-model.js';
import { firewallDraftFromStatus } from '../cmd/ruopenray-ui/web/firewall-state.js';
import { routeKinds } from '../cmd/ruopenray-ui/web/presets.js';
import { loadPrivacyMode, savePrivacyMode } from '../cmd/ruopenray-ui/web/storage.js';

function makeRoutingHarness(initialRules = []) {
  const state = {
    config: {
      outbounds: [
        { tag: 'proxy', protocol: 'vless' },
        { tag: 'direct', protocol: 'freedom' },
        { tag: 'block', protocol: 'blackhole' },
      ],
      routing: { rules: initialRules },
    },
    routeNames: {},
    disabledRouteRules: [],
    selectedRouteRuleIndexes: [],
    serverMeta: {},
    subscriptionPools: [],
    routeDefaultLast: true,
    message: '',
  };
  const model = createRoutingModel({
    state,
    managedRouteTags: { 'dns-out': 'DNS', 'ruopenray-api': 'API' },
    routeBundles: {},
    routeKinds,
    routePresets: {},
    proxyOutbounds: () => state.config.outbounds.filter((o) => o.protocol === 'vless'),
    checkForTag: () => null,
    checkLabel: () => '',
    outboundAddress: () => '',
    persistRouteNames: () => {},
  });
  const actions = createRoutingActions({
    state,
    render: () => {},
    escapeHtml: (v) => String(v ?? ''),
    routeKinds,
    routePresets: {},
    routeBundles: {},
    hiddenBuiltinRoutePresetKeys: new Set(),
    parseRoutingDsl: () => ({ rules: [], warnings: [] }),
    isDslDefaultRule: () => false,
    dslPreviewStats: () => ({}),
    dslPreviewView: () => '',
    routeRules: model.routeRules,
    setRoutingDraft: (next) => { state.config.routing.rules = next; },
    activeProxyTag: () => 'proxy',
    balancerOptions: model.balancerOptions,
    splitRouteValues: model.splitRouteValues,
    routeTarget: model.routeTarget,
    routeRuleKey: model.routeRuleKey,
    readableRouteTag: model.readableRouteTag,
    encodedRouteTarget: model.encodedRouteTarget,
    isRuOpenRayManagedRoute: model.isRuOpenRayManagedRoute,
    routeRuleName: model.routeRuleName,
    setRouteRuleName: model.setRouteRuleName,
    copyRouteRuleName: model.copyRouteRuleName,
    describeRouteRule: model.describeRouteRule,
    routeTargetFlagMarkup: model.routeTargetFlagMarkup,
    routeTargetStatus: model.routeTargetStatus,
    routeSectionDefinitions: model.routeSectionDefinitions,
    routeCategoryForRule: model.routeCategoryForRule,
    routeRuleSource: model.routeRuleSource,
    routeTargetOptions: model.routeTargetOptions,
    saveRouteNames: () => {},
    saveDisabledRouteRules: () => {},
  });
  return { state, model, actions };
}

test('duplicateRoutingRule clones rule right below original without ruleTag', () => {
  const { state, actions } = makeRoutingHarness([
    { type: 'field', inboundTag: ['ruopenray-api'], outboundTag: 'ruopenray-api' },
    { type: 'field', ruleTag: 'ruopenray-rule:abc', domain: ['domain:example.com'], outboundTag: 'proxy' },
  ]);
  actions.duplicateRoutingRule(0);
  assert.equal(state.config.routing.rules.length, 2, 'managed rule must not duplicate');

  actions.duplicateRoutingRule(1);
  assert.equal(state.config.routing.rules.length, 3);
  assert.deepEqual(state.config.routing.rules[2].domain, ['domain:example.com']);
  assert.equal(state.config.routing.rules[2].ruleTag, undefined);
});

test('setBitTorrentPolicy switches between off, direct, and block cleanly', () => {
  const { state, model, actions } = makeRoutingHarness([
    { type: 'field', inboundTag: ['ruopenray-api'], outboundTag: 'ruopenray-api' },
    { type: 'field', domain: ['domain:example.com'], outboundTag: 'proxy' },
  ]);
  assert.equal(actions.bitTorrentPolicy(), 'off');

  actions.setBitTorrentPolicy('direct');
  assert.equal(actions.bitTorrentPolicy(), 'direct');
  assert.deepEqual(state.config.routing.rules[1], { type: 'field', ruleTag: 'ruopenray-rule:bittorrent-policy', protocol: ['bittorrent'], outboundTag: 'direct' });
  assert.equal(model.describeRouteRule(state.config.routing.rules[1]).kind, 'Протокол');

  actions.setBitTorrentPolicy('block');
  assert.equal(actions.bitTorrentPolicy(), 'block');
  assert.equal(state.config.routing.rules.filter((r) => Array.isArray(r.protocol)).length, 1);
  assert.equal(state.config.routing.rules[1].outboundTag, 'block');

  actions.setBitTorrentPolicy('off');
  assert.equal(actions.bitTorrentPolicy(), 'off');
  assert.equal(state.config.routing.rules.length, 2);
});

test('BitTorrent quick policy preserves scoped and untagged manual rules', () => {
  const scoped = { type: 'field', protocol: ['bittorrent'], user: ['example-user'], outboundTag: 'direct' };
  const manual = { type: 'field', protocol: ['bittorrent'], outboundTag: 'proxy' };
  const { state, actions } = makeRoutingHarness([scoped, manual]);
  assert.equal(actions.bitTorrentPolicy(), 'off');
  for (const mode of ['block', 'direct']) {
    actions.setBitTorrentPolicy(mode);
    const [exception, policy, fallback] = state.config.routing.rules;
    assert.deepEqual(exception, scoped);
    assert.equal(policy.outboundTag, mode);
    assert.deepEqual(fallback, manual);
  }
  actions.setBitTorrentPolicy('off');
  assert.deepEqual(state.config.routing.rules, [scoped, manual]);
});

test('privacy mode persists via localStorage helper', () => {
  const store = new Map();
  globalThis.localStorage = {
    getItem: (k) => (store.has(k) ? store.get(k) : null),
    setItem: (k, v) => { store.set(k, String(v)); },
    removeItem: (k) => { store.delete(k); },
  };
  assert.equal(loadPrivacyMode(), false);
  assert.equal(savePrivacyMode(true), true);
  assert.equal(loadPrivacyMode(), true);
  assert.equal(savePrivacyMode(false), false);
  assert.equal(loadPrivacyMode(), false);
});

test('firewall serviceBypass round-trips through status hydration and payload expansion', () => {
  const draft = firewallDraftFromStatus({
    active: true,
    persistent: true,
    routerMode: 'tproxy',
    bypassMode: 'off',
    deviceMode: 'all',
    portMode: 'custom',
    ports: ['80', '443'],
    serviceBypass: ['192.168.50.50/tcp/8090', 'udp/51820'],
  });
  assert.equal(draft.firewallServiceBypass, '192.168.50.50/tcp/8090\nudp/51820');

  const state = {
    firewallRouterMode: 'tproxy',
    firewallBypassMode: 'off',
    firewallDeviceMode: 'all',
    firewallSelectedDevices: [],
    firewallKillSwitchDeviceMode: 'all',
    firewallKillSwitchSelectedDevices: [],
    firewallPortMode: 'custom',
    firewallPorts: '80,443',
    firewallServiceBypass: '192.168.50.50/all/8090\nudp/51820\nbad-line',
    firewallBlockQuic: true,
    firewallDnsIntercept: true,
    firewallKillSwitchEnabled: false,
    firewallKillSwitchTargets: '',
    firewallKillSwitchDomainMode: 'dns-block',
  };
  const fw = createFirewallModel({
    state,
    configInbounds: () => [{ tag: 'transparent_ipv4', port: 52345, streamSettings: { sockopt: { tproxy: 'tproxy' } } }],
    configOutbounds: () => [{ tag: 'dns-out', protocol: 'dns' }],
    routeRules: () => [],
    splitRouteValues: (v) => String(v || '').split(/[\n,]+/).map((s) => s.trim()).filter(Boolean),
    deviceRules: () => [],
    routeRuleName: () => '',
    describeRouteRule: () => ({}),
  });
  const payload = fw.firewallPayload();
  assert.deepEqual(payload.serviceBypass, ['192.168.50.50/tcp/8090', '192.168.50.50/udp/8090', 'udp/51820']);
  state.firewallStatus = { ipv6Policy: 'block-lan-ipv6' };
  state.firewallKillSwitchEnabled = true;
  state.firewallRouterMode = 'redirect';
  state.firewallPortMode = 'all';
  assert.equal(fw.firewallPayload().ipv6Policy, 'block-lan-ipv6');
  assert.match(fw.firewallCommands(), /DNS UDP guard/);
  assert.doesNotMatch(fw.firewallCommands(), /DNS Intercept/);
  state.firewallDnsIntercept = false;
  assert.doesNotMatch(fw.firewallCommands(), /DNS UDP guard/);
});

test('routeExplanationView renders server-side matched rule and shadowed matches', async () => {
  const { routeExplanationView } = await import('../cmd/ruopenray-ui/web/routing-insights.js');
  const html = routeExplanationView({
    routeExplainInput: 'cdn42.nexus-cdn.com',
    routeExplainRemote: {
      ok: true,
      domain: 'cdn42.nexus-cdn.com',
      strategy: 'AsIs',
      rulesScanned: 10,
      matched: { ruleNumber: 2, destination: 'outbound:de-server', matchedBy: ['regexp:^cdn[0-9]+'] },
      shadowedMatches: [{ ruleNumber: 7, destination: 'outbound:cloudone', matchedBy: ['domain:nexus-cdn.com'] }],
      uncertain: false,
      uncertainEarlier: [],
      trace: [],
    },
  }, (v) => String(v ?? ''));
  assert.match(html, /Сработало правило №2/);
  assert.match(html, /Перекрытые правила ниже \(1\)/);
  assert.match(html, /№7/);
});

test('diagnostics model filters anomalies cleanly', async () => {
  const { createDiagnosticsModel } = await import('../cmd/ruopenray-ui/web/diagnostics-model.js');
  const state = {
    domainMonitor: {
      domains: [
        { host: 'ok.example.com', hits: 3, protocols: ['TCP'] },
        { host: 'bad.example.com', hits: 40, protocols: ['TCP'], anomaly: 'retry-storm', anomalyDetail: 'Шторм повторов' },
      ],
    },
    domainMonitorFilter: 'anomalies',
    domainMonitorQuery: '',
    domainMonitorSort: 'hits',
    domainMonitorDeviceFilter: '',
  };
  const dm = createDiagnosticsModel({
    state,
    routeRules: () => [],
    describeRouteRule: () => ({}),
    isIpLiteral: () => false,
  });
  const counts = dm.domainMonitorFilterCounts();
  assert.equal(counts.anomalies, 1);
  const rows = dm.monitoredDomains();
  assert.equal(rows.length, 1);
  assert.equal(rows[0].host, 'bad.example.com');
});
