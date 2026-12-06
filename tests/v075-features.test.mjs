import assert from 'node:assert/strict';
import test from 'node:test';

import { escapeHtml } from '../cmd/ruopenray-ui/web/formatters.js';
import {
  configHistoryDialogView,
  deviceDisplayName,
  deviceRegistryDialogView,
  dnsSpeedTestCardView,
  quickAddMenuView,
  ruleLogicPreviewMarkup,
} from '../cmd/ruopenray-ui/web/topbar-tools-view.js';
import { warpPanelView } from '../cmd/ruopenray-ui/web/warp-view.js';
import { doctorPanelView } from '../cmd/ruopenray-ui/web/doctor-view.js';
import { createV075Actions } from '../cmd/ruopenray-ui/web/v075-actions.js';
import { createDnsActions } from '../cmd/ruopenray-ui/web/dns-actions.js';
import { createFirewallModel } from '../cmd/ruopenray-ui/web/firewall-model.js';

test('quickAddMenuView renders popover items when open', () => {
  const closed = quickAddMenuView({ state: { quickAddMenuOpen: false }, escapeHtml });
  assert.doesNotMatch(closed, /topbar-quick-add-menu/);
  const open = quickAddMenuView({ state: { quickAddMenuOpen: true }, escapeHtml });
  assert.match(open, /Cloudflare WARP/);
  assert.match(open, /Имя LAN-устройства/);
});

test('configHistoryDialogView renders revision list with 1-click rollback buttons', () => {
  const html = configHistoryDialogView({
    state: {
      configHistoryOpen: true,
      configHistoryItems: [
        {
          name: 'config-before-apply-1.json',
          path: '/etc/ruopenray-ui/backups/config-before-apply-1.json',
          size: 4096,
          modifiedAt: '2026-12-06T12:00:00Z',
          reason: 'Перед применением',
          rulesCount: 12,
          outboundsCount: 5,
          balancersCount: 1,
          validJson: true,
        },
      ],
    },
    escapeHtml,
  });
  assert.match(html, /История конфигураций/);
  assert.match(html, /Перед применением/);
  assert.match(html, /data-history-restore=/);
  assert.match(html, /12 прав\./);
});

test('ruleLogicPreviewMarkup translates routing rule form into plain Russian sentence and honors privacy mode', () => {
  const state = {
    routeKind: 'source',
    routeValue: '192.168.50.10',
    routeTargetType: 'outbound',
    routeOutbound: 'proxy-de',
    leases: [{ ip: '192.168.50.10', customName: 'Apple TV Гостиная', icon: 'tv' }],
    privacyMode: false,
  };
  const html = ruleLogicPreviewMarkup({
    state,
    routeKinds: { source: 'Устройство LAN' },
    outboundTargetOptions: [{ tag: 'proxy-de', label: 'Германия DE' }],
    escapeHtml,
  });
  assert.match(html, /Apple TV Гостиная \(192\.168\.50\.10\)/);
  assert.match(html, /Германия DE/);

  state.privacyMode = true;
  const masked = ruleLogicPreviewMarkup({
    state,
    routeKinds: { source: 'Устройство LAN' },
    outboundTargetOptions: [{ tag: 'proxy-de', label: 'Германия DE' }],
    escapeHtml,
  });
  assert.doesNotMatch(masked, /192\.168\.50\.10/);
  assert.doesNotMatch(masked, /Германия DE/);
});

test('dnsSpeedTestCardView displays ranked results and fastest DoH button', () => {
  const html = dnsSpeedTestCardView({
    state: {
      dnsSpeedTestResult: {
        ok: true,
        results: [
          { id: 'cloudflare-doh', name: 'Cloudflare DoH', address: 'https://1.1.1.1/dns-query', protocol: 'doh', ok: true, latencyMs: 18 },
          { id: 'yandex-udp', name: 'Yandex UDP', address: '77.88.8.8', protocol: 'udp', ok: false, error: 'timeout' },
        ],
      },
    },
    escapeHtml,
  });
  assert.match(html, /Выбрать лучший DoH \(18 мс\)/);
  assert.match(html, /Cloudflare DoH/);
  assert.match(html, /Недоступен/);
});

test('warpPanelView renders direct and VPN-chaining controls and masks keys in privacyMode', () => {
  const state = {
    privacyMode: true,
    warpStatus: {
      configured: true,
      accountType: 'free',
      publicKey: 'SECRET_PUB_KEY_1234567890',
      addressV4: '172.16.42.99',
      endpoint: 'engage.cloudflareclient.com:2408',
      mtu: 1280,
      reserved: [1, 2, 3],
      dialerProxy: 'proxy-eu',
    },
    config: { outbounds: [{ tag: 'out-warp', protocol: 'wireguard' }] },
  };
  const html = warpPanelView({
    state,
    proxyOutbounds: [{ tag: 'proxy-eu', protocol: 'vless' }],
    escapeHtml,
  });
  assert.match(html, /Cloudflare WARP/);
  assert.match(html, /out-warp добавлен/);
  assert.doesNotMatch(html, /SECRET_PUB_KEY/);
  assert.doesNotMatch(html, /172\.16\.42\.99/);
});

test('deviceRegistryDialogView and deviceDisplayName respect privacyMode', () => {
  const html = deviceRegistryDialogView({
    state: { deviceEditorOpen: true, deviceEditName: 'PlayStation 5', deviceEditIcon: 'console', deviceEditIp: '192.168.50.30' },
    escapeHtml,
  });
  assert.match(html, /PlayStation 5/);
  assert.equal(deviceDisplayName({ ip: '192.168.50.30', customName: 'PlayStation 5' }, false), 'PlayStation 5');
  assert.equal(deviceDisplayName({ ip: '192.168.50.30', customName: 'PlayStation 5' }, true), 'Устройство LAN');
});

test('v075 actions upsert out-warp outbound draft cleanly without clobbering existing outbounds', async () => {
  const state = {
    config: { outbounds: [{ tag: 'proxy-eu', protocol: 'vless' }, { tag: 'direct', protocol: 'freedom' }] },
    warpDialerProxy: 'proxy-eu',
  };
  const actions = createV075Actions({
    state,
    render() {},
    syncConfig(next) { state.config = next; },
    async request(url) {
      if (url === '/api/warp/outbound-draft') {
        return {
          ok: true,
          outbound: { tag: 'out-warp', protocol: 'wireguard', streamSettings: { sockopt: { dialerProxy: 'proxy-eu' } } },
          status: { configured: true, dialerProxy: 'proxy-eu' },
        };
      }
      return { ok: true };
    },
  });
  await actions.applyWarpOutboundDraft();
  assert.equal(state.config.outbounds.length, 3);
  assert.equal(state.config.outbounds[2].tag, 'out-warp');
  assert.equal(state.config.outbounds[2].streamSettings.sockopt.dialerProxy, 'proxy-eu');
});

test('doctorPanelView separates problems from passed checks and exposes Support Bundle actions', () => {
  const html = doctorPanelView({
    state: {
      doctorReport: {
        ok: true,
        score: 77,
        summary: { ok: 7, warn: 2, fail: 1, total: 10 },
        checkedAt: '2026-12-06T17:30:00Z',
        checks: [
          { id: 'xray-service', title: 'Сервис Xray', status: 'fail', detail: 'Остановлен', fixLabel: 'Запустить Xray', fixAction: 'fix:start-xray' },
          { id: 'default-password', title: 'Пароль веб-панели', status: 'warn', detail: 'Стандартный пароль', fixLabel: 'Сменить пароль', fixAction: 'jump:settings/security' },
          { id: 'system-clock', title: 'Системное время', status: 'ok', detail: 'В норме' },
        ],
      },
      supportSummaryText: '{"ok":true,"redacted":true}',
    },
    escapeHtml,
  });
  assert.match(html, /Доктор роутера/);
  assert.match(html, /Найдены критические проблемы \(1\)/);
  assert.match(html, /data-doctor-fix="fix:start-xray"/);
  assert.match(html, /data-doctor-fix="jump:settings\/security"/);
  assert.match(html, /Показать \(1\)/);
  assert.match(html, /Обезличенный Support Bundle/);
  assert.match(html, /Скачать Support Bundle \(\.tar\.gz\)/);
  assert.match(html, /&quot;redacted&quot;:true/);
});

test('v075 Doctor actions navigate on jump: fixes and call API on backend fix:', async () => {
  const state = { tab: 'diagnostics', diagnosticsView: 'doctor' };
  const calls = [];
  const actions = createV075Actions({
    state,
    render() {},
    handleTabLoaded(tab) { calls.push(`loaded:${tab}`); },
    async request(url, opts) {
      calls.push(`${opts?.method || 'GET'} ${url}`);
      if (url === '/api/diagnostics/doctor/fix') {
        return { ok: true, message: 'Сервис Xray запущен.', doctor: { ok: true, score: 100, summary: { ok: 10, warn: 0, fail: 0, total: 10 }, checks: [] } };
      }
      if (url === '/api/diagnostics/support-summary') {
        return { ok: true, redacted: true };
      }
      return { ok: true };
    },
  });
  await actions.executeDoctorFix('jump:routing/intercept');
  assert.equal(state.tab, 'routing');
  assert.equal(state.routingView, 'intercept');
  assert.ok(calls.includes('loaded:routing'));

  await actions.executeDoctorFix('fix:start-xray');
  assert.ok(calls.includes('POST /api/diagnostics/doctor/fix'));
  assert.equal(state.doctorReport?.score, 100);

  await actions.copySupportSummary();
  assert.ok(calls.includes('GET /api/diagnostics/support-summary'));
  assert.match(state.supportSummaryText, /"redacted": true/);
});

test('regression #1: adding DNS from speed test skips manual DoH auth and preserves manual form fields', async () => {
  const state = {
    config: { dns: { servers: [] } },
    dnsAddress: 'https://private.corp.example/dns-query',
    dnsDomains: 'corp.local',
    dnsAuthEnabled: true,
    dnsAuthUser: 'alice',
    dnsAuthPassword: 'super-secret-password',
  };
  const dnsActions = createDnsActions({
    state,
    request: async () => ({ ok: true }),
    render() {},
    syncConfig(next) { state.config = next; },
    syncLanDnsStatus() {},
    activeProxyTag: () => 'proxy',
    splitRouteValues: (v) => String(v || '').split(',').map((s) => s.trim()).filter(Boolean),
    dnsConfig: () => state.config.dns || { servers: [] },
    normalizeDnsAddressInput: (addr) => ({ config: addr }),
    ensureDnsBootstrapHosts: () => {},
  });
  const v075 = createV075Actions({
    state,
    request: async () => ({ ok: true }),
    render() {},
    addDnsServerAddress: (addr) => dnsActions.addDnsServer({ addressOverride: addr, domainsOverride: [], skipAuth: true }),
  });

  v075.applyDnsSpeedResult('https://1.1.1.1/dns-query');
  await new Promise((r) => setTimeout(r, 10));

  assert.deepEqual(state.config.dns.servers, ['https://1.1.1.1/dns-query']);
  assert.equal(state.dnsAddress, 'https://private.corp.example/dns-query');
  assert.equal(state.dnsDomains, 'corp.local');
  assert.equal(state.dnsAuthEnabled, true);
  assert.equal(state.dnsAuthUser, 'alice');
  assert.equal(state.dnsAuthPassword, 'super-secret-password');
});

test('regression #4: editing only WARP MTU preserves IPv6 and reserved, while intentional clearing clears both', async () => {
  const serverAccount = {
    ok: true,
    configured: true,
    endpoint: 'engage.cloudflareclient.com:2408',
    mtu: 1280,
    dialerProxy: 'proxy-eu',
    peerPublicKey: 'bmXOC+F1FxEMF9dyiK2H5/1SUtzH0JuVo51h2wPfgyo=',
    addressV4: '172.16.0.2',
    addressV6: '2606:4700:110::2',
    reserved: [12, 34, 56],
  };
  const state = { config: { outbounds: [] } };
  const actions = createV075Actions({
    state,
    render() {},
    syncConfig(next) { state.config = next; },
    async request(url, opts) {
      if (url === '/api/warp') return structuredClone(serverAccount);
      if (url === '/api/warp/config') {
        const body = JSON.parse(opts.body);
        serverAccount.mtu = body.mtu;
        serverAccount.addressV6 = body.addressV6;
        serverAccount.reserved = body.reserved ? body.reserved.split(',').map((n) => Number(n.trim())) : [];
        return structuredClone(serverAccount);
      }
      return { ok: true };
    },
  });

  // Full cycle: load -> edit ONLY MTU -> save -> reload
  await actions.refreshWarpStatus();
  state.warpMtu = '1360';
  await actions.saveWarpConfig();
  await actions.refreshWarpStatus();
  assert.equal(serverAccount.mtu, 1360);
  assert.equal(serverAccount.addressV6, '2606:4700:110::2');
  assert.deepEqual(serverAccount.reserved, [12, 34, 56]);
  assert.equal(state.warpAddressV6, '2606:4700:110::2');
  assert.equal(state.warpReserved, '12, 34, 56');

  // Intentional clearing must still clear both on server
  state.warpAddressV6 = '';
  state.warpReserved = '';
  await actions.saveWarpConfig();
  assert.equal(serverAccount.addressV6, '');
  assert.deepEqual(serverAccount.reserved, []);
});

test('regression #9: configHistoryDialogView enables rollback for large unchecked backups and disables corrupted JSON', () => {
  const html = configHistoryDialogView({
    state: {
      configHistoryOpen: true,
      configHistoryItems: [
        {
          name: 'large.json',
          path: '/etc/ruopenray-ui/backups/large.json',
          size: 2 * 1024 * 1024 + 2048,
          modifiedAt: '2026-12-06T12:00:00Z',
          reason: 'Перед применением',
          validJson: false,
          validationState: 'unchecked',
        },
        {
          name: 'broken.json',
          path: '/etc/ruopenray-ui/backups/broken.json',
          size: 120,
          modifiedAt: '2026-12-06T11:00:00Z',
          reason: 'Перед применением',
          validJson: false,
          validationState: 'invalid',
        },
      ],
    },
    escapeHtml,
  });
  assert.match(html, /data-history-restore="\/etc\/ruopenray-ui\/backups\/large\.json"\s*>/);
  assert.match(html, /крупный снимок · проверка при откате/);
  assert.match(html, /data-history-restore="\/etc\/ruopenray-ui\/backups\/broken\.json"\s+disabled>/);
  assert.match(html, /повреждён/);
});

test('regression 0.7.5-r2 #1: failed WARP load shows error and saving MTU preserves IPv6, reserved, and dialerProxy', async () => {
  const serverAccount = {
    ok: true,
    configured: true,
    endpoint: 'engage.cloudflareclient.com:2408',
    mtu: 1280,
    dialerProxy: 'proxy-eu',
    peerPublicKey: 'bmXOC+F1FxEMF9dyiK2H5/1SUtzH0JuVo51h2wPfgyo=',
    addressV4: '172.16.0.2',
    addressV6: '2606:4700:110::2',
    reserved: [12, 34, 56],
  };
  let failGetWarp = true;
  let lastPostBody = null;
  const state = { config: { outbounds: [] } };
  const actions = createV075Actions({
    state,
    render() {},
    syncConfig(next) { state.config = next; },
    async request(url, opts) {
      if (url === '/api/warp') {
        if (failGetWarp) throw new Error('Router timeout while loading WARP');
        return structuredClone(serverAccount);
      }
      if (url === '/api/warp/config') {
        const body = JSON.parse(opts.body);
        lastPostBody = body;
        if (Object.hasOwn(body, 'mtu')) serverAccount.mtu = body.mtu;
        if (Object.hasOwn(body, 'addressV6')) serverAccount.addressV6 = body.addressV6;
        if (Object.hasOwn(body, 'dialerProxy')) serverAccount.dialerProxy = body.dialerProxy;
        if (Object.hasOwn(body, 'reserved')) {
          serverAccount.reserved = body.reserved ? body.reserved.split(',').map((n) => Number(n.trim())) : [];
        }
        return structuredClone(serverAccount);
      }
      return { ok: true };
    },
  });

  // Step 1: initial GET /api/warp fails -> error is visible in state and rendered UI
  await actions.refreshWarpStatus();
  assert.match(state.warpError, /Router timeout/);
  const errHtml = warpPanelView({ state, proxyOutbounds: [{ tag: 'proxy-eu', protocol: 'vless' }], escapeHtml });
  assert.match(errHtml, /Router timeout/);
  assert.match(errHtml, /data-action="refreshWarpStatus"/);

  // Step 2: user edits ONLY MTU and saves -> untouched fields are omitted so server preserves them
  state.warpMtu = '1360';
  await actions.saveWarpConfig();
  assert.deepEqual(lastPostBody, { mtu: 1360 });
  assert.equal(serverAccount.mtu, 1360);
  assert.equal(serverAccount.addressV6, '2606:4700:110::2');
  assert.deepEqual(serverAccount.reserved, [12, 34, 56]);
  assert.equal(serverAccount.dialerProxy, 'proxy-eu');

  // Step 3: after successful load, intentional clearing still clears fields on server
  failGetWarp = false;
  await actions.refreshWarpStatus();
  assert.equal(state.warpError, '');
  state.warpAddressV6 = '';
  state.warpReserved = '';
  state.warpDialerProxy = '';
  await actions.saveWarpConfig();
  assert.equal(serverAccount.addressV6, '');
  assert.deepEqual(serverAccount.reserved, []);
  assert.equal(serverAccount.dialerProxy, '');
});

test('regression 0.7.5-r2 #2: firewallDeviceChoices prefers active lease over offline registry entry on same IP regardless of order', () => {
  const activeB = { ip: '192.168.1.50', hostname: 'Device-B', mac: 'bb:bb:bb:bb:bb:bb', offline: false };
  const offlineA = { ip: '192.168.1.50', name: 'Device-A', mac: 'aa:aa:aa:aa:aa:aa', offline: true };
  const makeModel = (leases) => createFirewallModel({
    state: { leases },
    configInbounds: () => [],
    configOutbounds: () => [],
    routeRules: () => [],
    splitRouteValues: () => [],
    deviceRules: () => [],
    routeRuleName: () => '',
    describeRouteRule: () => '',
  });

  // Order 1: active lease first, stale offline registry entry second (as returned by server)
  const choices1 = makeModel([activeB, offlineA]).firewallDeviceChoices();
  assert.equal(choices1.length, 1);
  assert.deepEqual(choices1[0], { ip: '192.168.1.50', name: 'Device-B', mac: 'bb:bb:bb:bb:bb:bb' });

  // Order 2: stale offline registry entry first, active lease second
  const choices2 = makeModel([offlineA, activeB]).firewallDeviceChoices();
  assert.equal(choices2.length, 1);
  assert.deepEqual(choices2[0], { ip: '192.168.1.50', name: 'Device-B', mac: 'bb:bb:bb:bb:bb:bb' });
});
