import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

import {
  buildCommandPaletteItems,
  filterCommandPaletteItems,
  renderCommandPalette,
} from '../cmd/ruopenray-ui/web/command-palette.js';
import { mobileBottomNavView, navGroupForTab } from '../cmd/ruopenray-ui/web/navigation-view.js';
import { loadSidebarCollapsed, saveSidebarCollapsed, sidebarCollapsedStorageKey } from '../cmd/ruopenray-ui/web/storage.js';

function withMockStorage(fn) {
  const prev = globalThis.localStorage;
  const map = new Map();
  globalThis.localStorage = {
    getItem: (k) => (map.has(k) ? map.get(k) : null),
    setItem: (k, v) => map.set(k, String(v)),
    removeItem: (k) => map.delete(k),
  };
  try {
    fn(map);
  } finally {
    globalThis.localStorage = prev;
  }
}

test('sidebar collapsed state defaults to slim rail and persists cleanly', () => {
  withMockStorage((map) => {
    assert.equal(loadSidebarCollapsed(), true);
    assert.equal(saveSidebarCollapsed(false), false);
    assert.equal(map.get(sidebarCollapsedStorageKey), '0');
    assert.equal(loadSidebarCollapsed(), false);
    assert.equal(saveSidebarCollapsed(true), true);
    assert.equal(map.get(sidebarCollapsedStorageKey), '1');
    assert.equal(loadSidebarCollapsed(), true);
  });
});

test('navGroupForTab and mobileBottomNavView map RuOpenRay sections cleanly', () => {
  assert.equal(navGroupForTab('dashboard'), 'Обзор');
  assert.equal(navGroupForTab('routing'), 'Сеть и VPN');
  assert.equal(navGroupForTab('settings'), 'Управление');
  const html = mobileBottomNavView([
    ['dashboard', 'Обзор'],
    ['servers', 'Серверы'],
    ['routing', 'Маршруты'],
    ['diagnostics', 'Диагностика'],
    ['settings', 'Настройки'],
  ], 'routing');
  assert.match(html, /class="mobile-bottom-nav"/);
  assert.match(html, /data-tab="routing" aria-current="page"/);
  assert.match(html, /data-action="toggleMobileNav"/);
});

test('command palette builds, ranks, and renders tabs, actions, servers, and profiles', () => {
  const state = {
    uiTheme: 'dark',
    privacyMode: false,
    sidebarCollapsed: true,
    commandPaletteOpen: true,
    commandPaletteQuery: '',
    commandPaletteIndex: 0,
    profiles: [{ name: 'home-main' }],
  };
  const items = buildCommandPaletteItems({
    state,
    visibleNavItems: [
      ['dashboard', 'Обзор'],
      ['servers', 'Серверы'],
      ['routing', 'Маршруты'],
      ['diagnostics', 'Диагностика'],
      ['dns', 'DNS'],
      ['settings', 'Настройки'],
    ],
    proxyOutbounds: [
      { tag: 'nl-vless-1', protocol: 'vless' },
    ],
    activeProxyTag: 'nl-vless-1',
    configDirty: true,
  });

  assert.ok(items.some((item) => item.id === 'act:apply'), 'dirty draft exposes Apply command');
  assert.ok(items.some((item) => item.id === 'server:nl-vless-1'), 'proxy outbound appears in palette');
  assert.ok(items.some((item) => item.id === 'profile:home-main'), 'profile appears in palette');

  const adguardHits = filterCommandPaletteItems(items, 'adguard');
  assert.equal(adguardHits[0]?.id, 'sub:dns:adguard');

  const privacyHits = filterCommandPaletteItems(items, 'приват');
  assert.equal(privacyHits[0]?.id, 'act:privacy');

  const html = renderCommandPalette({
    state: { ...state, commandPaletteQuery: 'adguard' },
    items,
    escapeHtml: (v) => String(v ?? ''),
  });
  assert.match(html, /id="commandPaletteInput"/);
  assert.match(html, /DNS › AdGuard Home/);
});

test('unified Vantage-inspired shell uses single topbar and imports 15-vantage-skin.css', () => {
  const appJs = readFileSync(new URL('../cmd/ruopenray-ui/web/app.js', import.meta.url), 'utf8');
  const stylesCss = readFileSync(new URL('../cmd/ruopenray-ui/web/styles.css', import.meta.url), 'utf8');
  assert.doesNotMatch(appJs, /<header class="device-header">/, 'duplicate device-header removed');
  assert.match(appJs, /data-action="openCommandPalette"/, 'topbar includes Ctrl+K trigger');
  assert.match(appJs, /data-action="toggleSidebar"/, 'sidebar includes collapse/expand toggle');
  assert.match(appJs, /bindRowMenusAndFoldableHelp/, 'row overflow menus and foldable hints bound');
  assert.match(stylesCss, /15-vantage-skin\.css/, 'styles.css imports 15-vantage-skin.css');
});

test('Phase 3 declutters dashboard KPIs and tucks secondary row actions into overflow menus', () => {
  const dashJs = readFileSync(new URL('../cmd/ruopenray-ui/web/dashboard-view.js', import.meta.url), 'utf8');
  const routingActionsJs = readFileSync(new URL('../cmd/ruopenray-ui/web/routing-actions.js', import.meta.url), 'utf8');
  const serversViewJs = readFileSync(new URL('../cmd/ruopenray-ui/web/servers-view.js', import.meta.url), 'utf8');

  assert.match(dashJs, /class="dashboard-status-banner/, 'dashboard renders top status banner');
  assert.match(dashJs, /class="metric-edge-bar"/, 'dashboard KPI cards render flush edge bars');

  assert.match(routingActionsJs, /<details class="row-more-menu">/, 'routing rows use overflow menu');
  assert.match(routingActionsJs, /data-route-duplicate="\$\{index\}"/, 'routing duplicate action preserved');
  assert.match(routingActionsJs, /data-route-delete="\$\{index\}"/, 'routing delete action preserved');

  assert.match(serversViewJs, /<details class="row-more-menu">/, 'server cards use overflow menu');
  assert.match(serversViewJs, /data-server-edit="\$\{index\}"/, 'server edit action preserved');
  assert.match(serversViewJs, /data-outbound-delete="\$\{index\}"/, 'server delete action preserved');
});
