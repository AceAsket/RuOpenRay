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
import { createV075Actions } from '../cmd/ruopenray-ui/web/v075-actions.js';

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
