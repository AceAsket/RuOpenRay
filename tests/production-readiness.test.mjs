import assert from 'node:assert/strict';
import test from 'node:test';

import { createDashboardView } from '../cmd/ruopenray-ui/web/dashboard-view.js';
import { createSettingsView } from '../cmd/ruopenray-ui/web/settings-view.js';
import { createXrayConfigModel } from '../cmd/ruopenray-ui/web/xray-config-model.js';
import { byteSize, escapeHtml } from '../cmd/ruopenray-ui/web/formatters.js';

function makeDashboard(statusOverrides = {}) {
  const state = {
    activeServerTag: 'proxy',
    config: {
      outbounds: [
        { tag: 'proxy', protocol: 'vless', settings: { vnext: [{ address: '203.0.113.8', port: 443 }] } },
        { tag: 'direct', protocol: 'freedom' },
      ],
      routing: { rules: [{ outboundTag: 'proxy', domain: ['domain:example.com'] }] },
      dns: { servers: ['https://dns.google/dns-query'] },
    },
    serverMeta: {},
    status: {
      app: { version: '0.7.0', defaultPassword: false },
      service: { running: true },
      core: { available: true, version: 'Xray test' },
      config: { outbounds: 2, routingRules: 1, path: '/etc/xray/config.json' },
      ...statusOverrides,
    },
    firewallStatus: { active: true, routerMode: 'tproxy', ipRule: true, ipRoute: true },
    leases: [],
    serverCheckMode: 'http',
    serverChecks: {},
    serverCheckingTags: [],
    dashboardSelectedServerTag: '',
  };
  const view = createDashboardView({
    state,
    labels: { available: 'Доступно', missing: 'Не найден' },
    escapeHtml,
    routeStats: () => ({ proxy: 1, direct: 0, block: 0, other: 0 }),
    deviceStats: () => ({ proxy: 0 }),
    dnsStats: () => ({ servers: 1, doh: 1 }),
    coreUpdateInfo: () => ({}),
    proxyOutbounds: () => state.config.outbounds.filter((outbound) => outbound.protocol === 'vless'),
    deviceRules: () => [],
    outboundAddress: (outbound) => outbound?.settings?.vnext?.[0]?.address || '',
    logsPanel: () => '',
    byteSize,
    fmtUptime: () => '',
    byteRate: (value) => `${Number(value || 0)} B/s`,
    numberValue: (value) => Number(value || 0),
    activeProxyTag: () => state.activeServerTag,
    configOutbounds: () => state.config.outbounds,
    releaseDate: () => '',
    coreReleaseBadge: () => '',
    outboundTransport: () => 'tcp',
    proxyDirectionSummary: () => ({ outbounds: new Map([['proxy', { rules: 1 }]]), balancers: new Map(), total: 1 }),
    proxyDirectionDetail: () => '1 направление',
    checkForTag: () => null,
    checkLabel: () => '',
    checkMethodLabel: () => '',
    serverLocationChip: () => '',
    configHasUnappliedChanges: () => false,
  });
  return view.dashboard();
}

function makeSettings(overrides = {}) {
  const state = {
    settingsView: 'security',
    uiTheme: 'dark',
    status: {
      service: { running: true },
      core: { available: true, version: 'Xray 26.10' },
      app: { version: '0.7.0', defaultPassword: true },
      config: { path: '/etc/xray/config.json', routingRules: 5 },
    },
    loggingLevel: 'warning',
    loggingAccessLog: false,
    loggingErrorLog: false,
    loggingDnsLog: false,
    loggingMaxSizeMb: '2',
    loggingRotateCopies: '1',
    config: { inbounds: [] },
    storageReport: { disk: { free: 64 * 1024 * 1024, total: 128 * 1024 * 1024, usedPercent: '50%' }, items: {} },
    activeSessions: [
      { id: 'abc', remoteIp: '192.168.50.10', userAgent: 'Chrome', lastSeen: '2026-12-01T00:00:00Z', current: true, remember: false },
    ],
    auditLog: [
      { at: '2026-12-01T00:00:00Z', action: 'login', actorIp: '192.168.50.10', ok: true, detail: 'обычная сессия' },
    ],
    failoverSettings: { enabled: true, intervalSec: 60, failThreshold: 3, cooldownSec: 300, targetTag: 'proxy', notifyLowDiskPct: 10 },
    failoverRuntime: { switchesTotal: 2, consecutiveFails: 0, lastSwitchAt: '2026-12-01T00:10:00Z' },
    notifySettings: { enabled: true, provider: 'telegram', telegramChatId: '-100123', hasTelegramToken: true, events: { failover: true, degraded: true, lowDisk: true, subscriptionError: true } },
    portableIncludeSecrets: false,
    portableBundleText: '{"format":"ruopenray-portable-v1"}',
    portableBundleFileName: 'backup.json',
    portableComponents: ['config', 'failover'],
    portablePreview: {
      version: '0.7.0',
      createdAt: '2026-12-01T00:00:00Z',
      includeSecrets: false,
      configValid: true,
      warnings: ['Секреты не включены'],
      components: [
        { key: 'config', label: 'Активная конфигурация Xray', present: true, detail: 'outbounds: 2 -> 2' },
        { key: 'failover', label: 'Автопереключение', present: true, detail: 'enabled=true' },
      ],
    },
    ...overrides,
  };
  return createSettingsView({ state, byteSize, escapeHtml }).settingsPanel();
}

test('Dashboard shows default password warning banner only when defaultPassword is true', () => {
  const safeHtml = makeDashboard({ app: { version: '0.7.0', defaultPassword: false } });
  assert.doesNotMatch(safeHtml, /default-password-banner/);

  const warnHtml = makeDashboard({ app: { version: '0.7.0', defaultPassword: true } });
  assert.match(warnHtml, /default-password-banner/);
  assert.match(warnHtml, /data-settings-view-jump="security"/);
});

test('Dashboard health panel reports IPv6 leak risk and failover consecutive failures', () => {
  const html = makeDashboard({
    ipv6: { leakRisk: true, summary: 'Обнаружен глобальный IPv6 при активном IPv4 TPROXY' },
    failover: { enabled: true, consecutiveFails: 2 },
  });
  assert.match(html, /Обнаружен глобальный IPv6 при активном IPv4 TPROXY/);
  assert.match(html, /Failover watchdog: 2 неудачных проверок/);
});

test('Settings security view renders default password warning, active sessions, and audit log', () => {
  const html = makeSettings({ settingsView: 'security' });
  assert.match(html, /Стандартный пароль admin/);
  assert.match(html, /Активные сессии/);
  assert.match(html, /192\.168\.50\.10/);
  assert.match(html, /data-action="revokeOtherSessions"/);
  assert.match(html, /Журнал действий \(Audit Log\)/);
  assert.match(html, /<code>login<\/code>/);
});

test('Settings service view renders Failover Watchdog and Notifications with saved token placeholder', () => {
  const html = makeSettings({ settingsView: 'service' });
  assert.match(html, /Автопереключение туннеля \(Failover Watchdog\)/);
  assert.match(html, /data-action="saveFailoverSettings"/);
  assert.match(html, /Уведомления и алерты/);
  assert.match(html, /Токен сохранён/);
  assert.match(html, /data-action="testNotification"/);
});

test('Settings storage view renders Portable JSON backup export and diff preview', () => {
  const html = makeSettings({ settingsView: 'storage' });
  assert.match(html, /Портативный перенос и бэкап \(JSON\)/);
  assert.match(html, /\/api\/backup\/portable\?includeSecrets=0/);
  assert.match(html, /data-action="previewPortableBundle"/);
  assert.match(html, /data-portable-component="config"/);
  assert.match(html, /data-action="restorePortableBundle"/);
});

test('createXrayConfigModel safely handles null state.config after logout/re-login', () => {
  const state = { config: null };
  const model = createXrayConfigModel(state);
  assert.deepEqual(model.configOutbounds(), []);
  assert.deepEqual(model.configInbounds(), []);
  assert.deepEqual(state.config, { outbounds: [], inbounds: [] });
});
