import assert from 'node:assert/strict';
import test from 'node:test';
import { escapeHtml } from '../cmd/ruopenray-ui/web/formatters.js';
import { anonymizeConfig } from '../cmd/ruopenray-ui/web/config-actions.js';
import { createServerModeActions } from '../cmd/ruopenray-ui/web/server-mode-actions.js';
import { randomPanelPassword } from '../cmd/ruopenray-ui/web/storage.js';
import { createImportActions } from '../cmd/ruopenray-ui/web/import-actions.js';
import { createXrayDraftActions } from '../cmd/ruopenray-ui/web/xray-draft-actions.js';
import { createServerActions } from '../cmd/ruopenray-ui/web/server-actions.js';
import { createUpdatesActions } from '../cmd/ruopenray-ui/web/updates-actions.js';
import { createFirewallActions } from '../cmd/ruopenray-ui/web/firewall-actions.js';
import { loadAppSnapshot } from '../cmd/ruopenray-ui/web/refresh.js';

test('escapeHtml escapes single quotes along with HTML metacharacters', () => {
  assert.equal(
    escapeHtml(`"a" 'b' <c> & d`),
    '&quot;a&quot; &#39;b&#39; &lt;c&gt; &amp; d'
  );
});

test('anonymizeConfig masks extended credentials and balancer selector prefixes', () => {
  const exported = anonymizeConfig({
    outbounds: [
      {
        tag: 'secret-office-vpn-1',
        protocol: 'vless',
        settings: {
          apiKey: 'ak-live-123',
          presharedKey: 'psk-secret',
          vnext: [{ address: 'vpn.corp.example', port: 443, users: [{ id: '11111111-2222-3333-4444-555555555555' }] }]
        },
        streamSettings: {
          realitySettings: { shortIds: ['abcdef01'], publicKey: 'pub-secret' }
        }
      }
    ],
    routing: {
      balancers: [{ tag: 'bal', selector: ['secret-office'] }],
      rules: [{ type: 'field', outboundTag: 'secret-office-vpn-1', domain: ['domain:example.com'] }]
    }
  });
  const text = JSON.stringify(exported);
  assert.doesNotMatch(text, /secret-office|ak-live-123|psk-secret|vpn\.corp\.example|abcdef01|pub-secret/);
  assert.equal(exported.outbounds[0].tag, 'proxy-1');
  assert.equal(exported.routing.balancers[0].selector[0], 'proxy-1');
});

test('serverMode blocks prototype pollution keys and allocates non-colliding AWG peer IPs', () => {
  const state = {
    serverModeDraft: {
      version: 1,
      enabled: true,
      xray: [],
      awg: [
        {
          id: 'awg-1',
          addressCidr: '10.66.66.1/24',
          peers: [
            { id: 'p1', allowedIps: '10.66.66.2/32' },
            { id: 'p2', allowedIps: '10.66.66.4/32' }
          ]
        }
      ]
    }
  };
  const actions = createServerModeActions({ state, request: async () => ({ ok: true }), render() {} });
  actions.updateServerModeField({
    dataset: { serverModeField: '__proto__.polluted' },
    type: 'text',
    value: 'yes'
  });
  assert.equal(({}).polluted, undefined);
  actions.addServerModeAWGPeer({ dataset: { serverModeAwg: '0' } });
  const added = state.serverModeDraft.awg[0].peers[2];
  assert.equal(added.allowedIps, '10.66.66.3/32');
});

test('randomPanelPassword generates cryptographic passwords from the expected alphabet', () => {
  const pwd = randomPanelPassword(24);
  assert.equal(pwd.length, 24);
  assert.match(pwd, /^[A-HJ-NP-Za-km-z2-9]{24}$/);
});

test('importToCurrent syncs activeConfigRevision after activating a profile before applyConfig', async () => {
  let appliedWithRevision = '';
  const state = {
    importLink: 'vless://00000000-0000-0000-0000-000000000000@example.com:443',
    importOutboundTag: 'vpn-new',
    importPreview: {
      outbound: { tag: 'vpn-new', protocol: 'vless', settings: {} }
    },
    profileName: '',
    profiles: [{ name: 'default', active: false }],
    activeConfigRevision: 'stale-rev',
    config: { outbounds: [{ tag: 'direct', protocol: 'freedom' }], routing: { rules: [] } }
  };
  const actions = createImportActions({
    state,
    request: async (path) => {
      if (path === '/api/profiles/activate') return { ok: true, activeRevision: 'fresh-rev-42' };
      return { ok: true };
    },
    render() {},
    refresh: async () => {},
    syncConfig: (cfg) => { state.config = cfg; },
    applyConfig: async () => { appliedWithRevision = state.activeConfigRevision; },
    isSystemOutbound: (o) => o?.tag === 'direct',
    cloneOutboundWithTag: (o, tag) => ({ ...o, tag }),
    routeRules: () => state.config.routing.rules,
    activeProxyTag: () => '',
    setRoutingDraft: (rules) => { state.config.routing.rules = rules; },
    setActiveServerTag: () => {}
  });
  await actions.importToCurrent(true);
  assert.equal(appliedWithRevision, 'fresh-rev-42');
});

test('disabling FakeDNS strips fakedns from inbound sniffing destOverride', () => {
  const state = {
    config: {
      inbounds: [{ tag: 'transparent_ipv4', protocol: 'dokodemo-door', sniffing: { enabled: true, destOverride: ['http', 'tls', 'fakedns'] } }],
      outbounds: [],
      routing: { rules: [] },
      dns: { fakeDNS: [{ ipPool: '198.18.0.0/15' }], servers: [{ address: 'fakedns' }, 'https://dns.google/dns-query'] }
    }
  };
  const actions = createXrayDraftActions({
    state,
    render() {},
    syncConfig: (cfg) => { state.config = cfg; },
    advancedInbounds: () => state.config.inbounds,
    currentSnifferSettings: () => ({ mode: 'http-tls', routeOnly: true, excluded: '' }),
    proxyOutbounds: () => [],
    normalizeSetupRules: () => {},
    firewallCommands: () => '',
    githubInstallCommand: () => ''
  });
  actions.setDnsModeDraft('normal');
  assert.equal(state.config.dns.fakeDNS, undefined);
  assert.deepEqual(state.config.inbounds[0].sniffing.destOverride, ['http', 'tls']);
});

test('renaming a server preserves label metadata and updates observatory and disabled rules', async () => {
  let disabledSaved = false;
  const state = {
    config: {
      outbounds: [{ tag: 'old-vpn', protocol: 'vless', settings: { address: 'example.test', port: 443 } }],
      routing: { rules: [{ type: 'field', outboundTag: 'old-vpn' }] },
      observatory: { subjectSelector: ['old-vpn', 'other'] },
      burstObservatory: { subjectSelector: ['old-vpn'] }
    },
    disabledRouteRules: [{ id: 'd1', rule: { type: 'field', outboundTag: 'old-vpn' } }],
    serverMeta: { 'old-vpn': { label: 'My Fast Node', country: 'DE' } },
    serverEditIndex: 0,
    serverEditJson: JSON.stringify({ tag: 'new-vpn', protocol: 'vless', settings: { address: 'example.test', port: 443 } }),
    serverEditCountry: ''
  };
  const actions = createServerActions({
    state,
    request: async () => ({ ok: true }),
    render() {},
    refresh: async () => {},
    syncConfig: (cfg) => { state.config = cfg; },
    keepOperationVisible: async () => {},
    configOutbounds: () => state.config.outbounds,
    proxyOutbounds: () => state.config.outbounds,
    proxyRuleStrategyStats: () => ({ primary: 0, pinned: 0 }),
    setActiveProxyDraft: () => ({}),
    setActiveServerTag: () => {},
    saveDisabledRouteRules: () => { disabledSaved = true; },
    applyConfig: async () => {}
  });
  await actions.saveServerEdit();
  assert.deepEqual(state.serverMeta['new-vpn'], { label: 'My Fast Node' });
  assert.equal(state.serverMeta['old-vpn'], undefined);
  assert.deepEqual(state.config.observatory.subjectSelector, ['new-vpn', 'other']);
  assert.deepEqual(state.config.burstObservatory.subjectSelector, ['new-vpn']);
  assert.equal(state.disabledRouteRules[0].rule.outboundTag, 'new-vpn');
  assert.equal(disabledSaved, true);
});

test('loadGeoCatalog with forceReload reloads open catalog instead of closing it', async () => {
  const calls = [];
  const state = { geoCatalog: { kind: 'geosite', file: 'geosite.dat', categories: [] }, geoCatalogLoading: false };
  const actions = createUpdatesActions({
    state,
    request: async (path) => {
      calls.push(path);
      return { ok: true, kind: 'geosite', file: 'geosite.dat', categories: [{ code: 'ru', count: 10 }] };
    },
    render() {},
    refresh: async () => {},
    geoSelectedPresetIds: () => []
  });
  await actions.loadGeoCatalog('geosite', 'geosite.dat', { forceReload: true });
  assert.equal(calls.length, 1);
  assert.equal(state.geoCatalog.categories.length, 1);
});

test('confirmFirewallPreflight completes applySteps and runs final refresh', async () => {
  let refreshed = false;
  const state = {
    firewallPreflightPrompt: { attempts: 1, busyAction: 'apply' },
    applySteps: [
      { id: 'apply-firewall', label: 'Apply firewall', status: 'pending' },
      { id: 'refresh', label: 'Refresh', status: 'pending' }
    ]
  };
  const actions = createFirewallActions({
    state,
    request: async () => ({ ok: true, status: { ready: true } }),
    render() {},
    refresh: async () => { refreshed = true; },
    delay: async () => {},
    firewallPayload: () => ({}),
    firewallCommands: () => '',
    firewallSafetyCheck: () => ({ hasDanger: false }),
    firewallReadyStatus: (s) => Boolean(s?.ready)
  });
  await actions.confirmFirewallPreflight();
  assert.equal(refreshed, true);
  assert.deepEqual(state.applySteps.map((step) => step.status), ['done', 'done']);
});

test('loadAppSnapshot can skip external GitHub release checks when includeReleases is false', async () => {
  const calls = [];
  const snapshot = await loadAppSnapshot({
    request: async (path) => { calls.push(path); return { ok: true }; },
    text: async (path) => { calls.push(path); return ''; },
    logsUrl: () => '/api/logs?lines=50',
    appChannel: 'stable',
    includeReleases: false
  });
  assert.equal(calls.some((p) => p.includes('/api/core/releases') || p.includes('/api/app/releases')), false);
  assert.equal(snapshot.releases, null);
  assert.equal(snapshot.appRelease, null);
});

test('appVersionPill reads ruopenray-version meta tag before /api/status loads', async (t) => {
  const { createSetupView } = await import('../cmd/ruopenray-ui/web/setup-view.js');
  const prevDoc = globalThis.document;
  t.after(() => { globalThis.document = prevDoc; });
  globalThis.document = {
    querySelector: (sel) => sel === 'meta[name="ruopenray-version"]'
      ? { getAttribute: (name) => (name === 'content' ? 'v0.6.3-test' : null) }
      : null
  };
  const view = createSetupView({ state: { status: null }, escapeHtml, byteSize: String, shellQuote: String });
  const html = view.appVersionPill();
  assert.match(html, /RuOpenRay v0\.6\.3-test/);
  assert.doesNotMatch(html, /RuOpenRay dev/);
});

test('settings security section renders read-only token controls and one-time generated token', async () => {
  const { createSettingsView } = await import('../cmd/ruopenray-ui/web/settings-view.js');
  const html = createSettingsView({
    state: {
      settingsView: 'security',
      readOnlyTokenStatus: { enabled: true, prefix: 'rro_12345678...' },
      readOnlyTokenPlain: 'rro_test_secret_token_value'
    },
    byteSize: String,
    escapeHtml
  }).settingsPanel();
  assert.match(html, /Токен мониторинга \(read-only\)/);
  assert.match(html, /GET \/api\/metrics/);
  assert.match(html, /rro_12345678\.\.\./);
  assert.match(html, /rro_test_secret_token_value/);
  assert.match(html, /data-action="revokeReadOnlyToken"/);
});

test('openSetupWizard preserves AdGuard/upstream DNS by default and renders Russian DNS summary and plurals', async () => {
  const { createSetupActions } = await import('../cmd/ruopenray-ui/web/setup-actions.js');
  const { createSetupView } = await import('../cmd/ruopenray-ui/web/setup-view.js');
  const state = {
    tab: 'dashboard',
    setupStep: 'launch',
    setupFallbackMode: 'direct',
    setupLanDnsMode: 'xray',
    setupLanDnsEdited: false,
    firewallRouterMode: 'tproxy',
    status: { core: { available: true }, service: { running: true } },
    lanDnsStatus: { mode: 'upstream', adguardLanActive: true, servers: ['127.0.0.1#10536'] },
    config: {
      outbounds: [
        { tag: 'vpn-1', protocol: 'vless' },
        { tag: 'vpn-2', protocol: 'vless' },
        { tag: 'direct', protocol: 'freedom' }
      ],
      routing: { rules: [] }
    },
    installPlan: {}
  };
  const actions = createSetupActions({
    state,
    request: async () => ({ ok: true }),
    render() {},
    restoreSetupSnapshot: async () => null,
    setupFallbackModeFromConfig: () => 'direct'
  });
  await actions.openSetupWizard();
  assert.equal(state.setupLanDnsMode, 'keep');

  const html = createSetupView({
    state,
    escapeHtml,
    byteSize: String,
    shellQuote: String,
    setupReadiness: () => ({ canApply: true, proxyRuleCount: 3, items: [] }),
    loadSetupSnapshot: () => null
  }).setupPage();
  assert.match(html, /DNS: AdGuard Home \(без изменений\)/);
  assert.doesNotMatch(html, /DNS: keep/);
  assert.match(html, /Сохранит текущий DNS/);
  assert.match(html, /3 правила/);
  assert.match(html, /2 доступных выхода/);
});

test('settings security section renders TLS status card and toggle action', async () => {
  const { createSettingsView } = await import('../cmd/ruopenray-ui/web/settings-view.js');
  const html = createSettingsView({
    state: {
      settingsView: 'security',
      tlsSettings: { ok: true, active: false, enabled: true, scheme: 'http', certSource: 'самоподписанный (авто)', uciAvailable: true, restartRequired: true }
    },
    byteSize: String,
    escapeHtml
  }).settingsPanel();
  assert.match(html, /HTTPS \/ TLS для веб-панели/);
  assert.match(html, /Требуется перезапуск сервиса/);
  assert.match(html, /data-action="toggleTLSEnabled"/);
});

test('dashboard health panel shows proxy check history uptime and latency summary', async () => {
  const { createDashboardView } = await import('../cmd/ruopenray-ui/web/dashboard-view.js');
  const state = {
    activeServerTag: 'vpn-eu',
    status: { core: { available: true, version: 'Xray test' }, service: { running: true }, config: { outbounds: 2, routingRules: 0 }, system: {} },
    config: { outbounds: [{ tag: 'vpn-eu', protocol: 'vless', settings: { vnext: [{ address: '192.0.2.10', port: 443 }] } }, { tag: 'direct', protocol: 'freedom' }], routing: { rules: [] }, dns: { servers: [] } },
    firewallStatus: { active: true, routerMode: 'tproxy', ipRule: true, ipRoute: true },
    leases: [],
    serverCheckHistoryByTag: {
      'vpn-eu': [
        { ok: true, latencyMs: 100, checkedAt: '2026-12-01T00:02:00Z' },
        { ok: false, latencyMs: 0, checkedAt: '2026-12-01T00:01:00Z' },
        { ok: true, latencyMs: 140, checkedAt: '2026-12-01T00:00:00Z' }
      ]
    },
    trafficHistory: [],
    xrayTrafficHistory: [],
    serverChecks: {},
    serverCheckingTags: [],
    serverCheckMode: 'http',
    dashboardSelectedServerTag: '',
    serverMeta: { 'vpn-eu': { label: 'EU Fast' } }
  };
  const html = createDashboardView({
    state,
    labels: { available: 'Доступно', missing: 'Не найден' },
    escapeHtml,
    routeStats: () => ({ proxy: 0, direct: 0, block: 0, other: 0 }),
    deviceStats: () => ({ proxy: 0 }),
    dnsStats: () => ({ servers: 0, doh: 0 }),
    coreUpdateInfo: () => ({}),
    proxyOutbounds: () => state.config.outbounds.filter((item) => item.protocol === 'vless'),
    deviceRules: () => [],
    outboundAddress: () => '192.0.2.10:443',
    logsPanel: () => '',
    byteSize: String,
    fmtUptime: () => '',
    byteRate: () => '0 B/s',
    numberValue: (v) => Number(v || 0),
    activeProxyTag: () => 'vpn-eu',
    configOutbounds: () => state.config.outbounds,
    releaseDate: () => '',
    coreReleaseBadge: () => '',
    outboundTransport: () => 'tcp',
    proxyDirectionSummary: () => ({ outbounds: new Map(), balancers: new Map(), total: 0 }),
    proxyDirectionDetail: () => '',
    checkForTag: () => null,
    checkLabel: () => '',
    checkMethodLabel: () => '',
    serverLocationChip: () => '',
    configHasUnappliedChanges: () => false
  }).dashboard();
  assert.match(html, /История проверок \(EU Fast\): доступность 66\.7% · ср\. 120 мс · проверок: 3 · переключений: 2/);
});

test('import dialog uses modal-head with collapsible country picker and install wizard masks password', async () => {
  const { createImportDialogView } = await import('../cmd/ruopenray-ui/web/import-dialog-view.js');
  const { createSetupView } = await import('../cmd/ruopenray-ui/web/setup-view.js');
  const importHtml = createImportDialogView({
    state: { profileName: '', importLink: '', importOutboundTag: '', importCountry: '', importCountrySearch: '' },
    escapeHtml,
    checkForTag: () => null,
    checkLabel: () => '',
    outboundTransport: () => '',
    outboundAddress: () => '',
    serverCheckButton: () => '',
    suggestedSubscriptionBalancerTag: () => 'sub',
    serverImportPreviewItem: () => null
  }).importDialog('server');
  assert.match(importHtml, /<div class="modal-head">/);
  assert.match(importHtml, /<details class="country-picker-details"/);

  const installHtml = createSetupView({
    state: { installWizardOpen: true, installPassword: 'secret-pass-value', installPasswordVisible: false, installPlan: { steps: [] }, status: { core: { available: true } } },
    escapeHtml,
    byteSize: String,
    shellQuote: (v) => `'${v}'`
  }).installWizardDialog();
  assert.match(installHtml, /id="installPassword" type="password"/);
  assert.doesNotMatch(installHtml, /RUOPENRAY_PASSWORD='secret-pass-value'/);
  assert.doesNotMatch(installHtml, /class="install-summary"/);
});

test('createRefreshTimers streams domain monitor over SSE and updates state', async (t) => {
  const { createRefreshTimers } = await import('../cmd/ruopenray-ui/web/refresh.js');
  const prevES = globalThis.EventSource;
  const prevDoc = globalThis.document;
  let lastStream = null;
  class FakeEventSource {
    constructor(url) {
      this.url = url;
      this.listeners = {};
      this.closed = false;
      lastStream = this;
    }
    addEventListener(name, fn) { this.listeners[name] = fn; }
    close() { this.closed = true; }
  }
  globalThis.EventSource = FakeEventSource;
  globalThis.document = { visibilityState: 'visible' };
  t.after(() => {
    if (prevES === undefined) delete globalThis.EventSource; else globalThis.EventSource = prevES;
    if (prevDoc === undefined) delete globalThis.document; else globalThis.document = prevDoc;
  });
  let received = null;
  let renders = 0;
  const state = { token: 'tok', tab: 'diagnostics', diagnosticsView: 'domains', domainMonitorPaused: false };
  const timers = createRefreshTimers({
    state,
    request: async () => ({}),
    refreshLogs: async () => {},
    refreshDomainMonitor: async () => {},
    domainMonitorEventUrl: () => '/api/events/domain-monitor?limit=1200',
    onLiveDomainMonitor: (payload) => { received = payload; },
    recordStatus: () => {},
    backgroundRender: () => { renders += 1; },
    clearAuth: () => {},
    setMessage: () => {}
  });
  timers.configureLogTimer();
  assert.equal(lastStream?.url, '/api/events/domain-monitor?limit=1200');
  lastStream.listeners.domains({ data: JSON.stringify({ running: true, events: [{ host: 'example.com' }] }) });
  assert.deepEqual(received, { running: true, events: [{ host: 'example.com' }] });
  assert.equal(renders, 1);
  state.tab = 'dashboard';
  timers.configureLogTimer();
  assert.equal(lastStream.closed, true);
});
