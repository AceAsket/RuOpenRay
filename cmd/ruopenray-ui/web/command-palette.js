import { interfaceIcon, navGroupForTab } from './navigation-view.js';
import { proxyDisplayName } from './proxy-label.js';

const subViewEntries = [
  { id: 'sub:routing:rules', group: 'Разделы', title: 'Маршруты › Правила', keywords: 'routing rules домены ip', tab: 'routing', routingView: 'rules', icon: 'routing' },
  { id: 'sub:routing:presets', group: 'Разделы', title: 'Маршруты › Пресеты и сервисы', keywords: 'presets сценарии youtube discord games', tab: 'routing', routingView: 'presets', icon: 'routing' },
  { id: 'sub:routing:balancers', group: 'Разделы', title: 'Маршруты › Балансировщики', keywords: 'balancer failover observatory', tab: 'routing', routingView: 'balancers', icon: 'routing' },
  { id: 'sub:routing:devices', group: 'Разделы', title: 'Маршруты › Устройства LAN и Firewall', keywords: 'lan devices firewall tproxy bypass', tab: 'routing', routingView: 'devices', icon: 'devices' },
  { id: 'sub:diagnostics:connectivity', group: 'Разделы', title: 'Диагностика › Проверка соединения', keywords: 'connectivity dpi test ping', tab: 'diagnostics', diagnosticsView: 'connectivity', icon: 'diagnostics' },
  { id: 'sub:diagnostics:domains', group: 'Разделы', title: 'Диагностика › Монитор доменов', keywords: 'domain monitor аномалии шторм dns', tab: 'diagnostics', diagnosticsView: 'domains', icon: 'diagnostics' },
  { id: 'sub:diagnostics:traffic', group: 'Разделы', title: 'Диагностика › Трафик и статистика', keywords: 'traffic stats speed bytes', tab: 'diagnostics', diagnosticsView: 'traffic', icon: 'diagnostics' },
  { id: 'sub:diagnostics:logs', group: 'Разделы', title: 'Диагностика › Логи Xray', keywords: 'logs журнал ошибки', tab: 'diagnostics', diagnosticsView: 'logs', icon: 'diagnostics' },
  { id: 'sub:dns:adguard', group: 'Разделы', title: 'DNS › AdGuard Home', keywords: 'adguard doh фильтры реклама', tab: 'dns', dnsView: 'adguard', icon: 'dns' },
  { id: 'sub:dns:geo', group: 'Разделы', title: 'DNS › Geo-базы и списки', keywords: 'geosite geoip dat nidelon', tab: 'dns', dnsView: 'geo', icon: 'dns' },
  { id: 'sub:settings:security', group: 'Разделы', title: 'Настройки › Безопасность и токены', keywords: 'password пароль token mcp readonly', tab: 'settings', settingsView: 'security', icon: 'settings' },
  { id: 'sub:settings:backup', group: 'Разделы', title: 'Настройки › Резервные копии', keywords: 'backup restore архив бэкап', tab: 'settings', settingsView: 'backup', icon: 'settings' },
  { id: 'sub:settings:updates', group: 'Разделы', title: 'Настройки › Обновления и память', keywords: 'update core xray storage cleanup', tab: 'settings', settingsView: 'updates', icon: 'settings' },
];

export function buildCommandPaletteItems({
  state,
  visibleNavItems,
  proxyOutbounds = [],
  activeProxyTag = '',
  configDirty = false,
}) {
  const items = [];
  const visibleTabs = new Set((visibleNavItems || []).map(([key]) => key));

  for (const [key, title] of visibleNavItems || []) {
    items.push({
      id: `tab:${key}`,
      group: 'Разделы',
      title,
      subtitle: navGroupForTab(key),
      keywords: `${key} ${title} ${navGroupForTab(key)}`,
      icon: key,
      kind: 'tab',
      tab: key,
    });
  }

  for (const entry of subViewEntries) {
    if (!visibleTabs.has(entry.tab)) continue;
    items.push({
      ...entry,
      subtitle: 'Подраздел',
      kind: 'subview',
    });
  }

  const quickActions = [
    ...(configDirty ? [
      { id: 'act:test', title: 'Проверить черновик конфигурации', subtitle: 'Тест Xray перед применением', keywords: 'test draft проверить конфиг', action: 'test', icon: 'check' },
      { id: 'act:apply', title: 'Применить изменения конфигурации', subtitle: 'Сохранить и перезапустить', keywords: 'apply применить сохранить', action: 'apply', icon: 'check' },
    ] : []),
    { id: 'act:restart', title: 'Перезапустить Xray', subtitle: 'Сервис прокси', keywords: 'restart xray перезапуск', action: 'restart', icon: 'router' },
    { id: 'act:import-server', title: 'Импорт сервера по ссылке', subtitle: 'VLESS / VMess / Trojan / SS', keywords: 'import server vless ссылка добавить', importDialog: 'server', icon: 'servers' },
    { id: 'act:import-sub', title: 'Импорт подписки (URL / JSON / YAML)', subtitle: 'Подписки нового поколения', keywords: 'import subscription подписка clash xray_json', importDialog: 'subscription', icon: 'servers' },
    { id: 'act:privacy', title: state.privacyMode ? 'Выключить режим приватности' : 'Включить режим приватности', subtitle: 'Скрыть адреса серверов и IP (Alt+P)', keywords: 'privacy приватность скрыть alt+p', action: 'togglePrivacyMode', icon: state.privacyMode ? 'eye' : 'eyeOff' },
    { id: 'act:theme', title: state.uiTheme === 'dark' ? 'Переключить на светлую тему' : 'Переключить на тёмную тему', subtitle: 'Оформление интерфейса', keywords: 'theme тема светлая тёмная dark light', action: 'toggleUiTheme', icon: state.uiTheme === 'dark' ? 'sun' : 'moon' },
    { id: 'act:rail', title: state.sidebarCollapsed ? 'Развернуть боковое меню' : 'Свернуть боковое меню', subtitle: 'Компактная панель навигации', keywords: 'sidebar rail меню свернуть развернуть', action: 'toggleSidebar', icon: state.sidebarCollapsed ? 'railExpand' : 'railCollapse' },
    { id: 'act:refresh', title: 'Обновить состояние роутера', subtitle: 'Повторно запросить статус', keywords: 'refresh reload обновить', action: 'refresh', icon: 'diagnostics' },
  ];

  for (const act of quickActions) {
    items.push({
      group: 'Действия',
      kind: act.importDialog ? 'import' : 'action',
      ...act,
    });
  }

  for (const server of proxyOutbounds.slice(0, 24)) {
    const tag = String(server?.tag || '').trim();
    if (!tag) continue;
    const label = proxyDisplayName(tag);
    const proto = String(server?.protocol || '').toUpperCase();
    const isActive = tag === activeProxyTag;
    items.push({
      id: `server:${tag}`,
      group: 'Серверы',
      title: label,
      subtitle: `${proto || 'PROXY'}${isActive ? ' · активный' : ''}`,
      keywords: `server vpn ${tag} ${label} ${proto}`,
      icon: 'servers',
      kind: 'tab',
      tab: 'servers',
    });
  }

  for (const profile of (state.profiles || []).slice(0, 12)) {
    const name = typeof profile === 'string' ? profile : String(profile?.name || '').trim();
    if (!name) continue;
    items.push({
      id: `profile:${name}`,
      group: 'Профили',
      title: name,
      subtitle: 'Профиль конфигурации',
      keywords: `profile профиль ${name}`,
      icon: 'profiles',
      kind: 'tab',
      tab: 'profiles',
    });
  }

  return items;
}

export function filterCommandPaletteItems(items, query) {
  const clean = String(query || '').trim().toLowerCase();
  if (!clean) {
    const perGroupLimit = { 'Разделы': 10, 'Действия': 8, 'Серверы': 5, 'Профили': 3 };
    const counts = {};
    return items.filter((item) => {
      const limit = perGroupLimit[item.group] ?? 5;
      counts[item.group] = (counts[item.group] || 0) + 1;
      return counts[item.group] <= limit;
    });
  }
  const tokens = clean.split(/\s+/).filter(Boolean);
  const scored = [];
  for (const item of items) {
    const title = String(item.title || '').toLowerCase();
    const subtitle = String(item.subtitle || '').toLowerCase();
    const keywords = String(item.keywords || '').toLowerCase();
    const hay = `${title} ${subtitle} ${keywords}`;
    if (!tokens.every((tok) => hay.includes(tok))) continue;
    let score = 0;
    if (title === clean) score += 100;
    else if (title.startsWith(clean)) score += 60;
    else if (title.includes(clean)) score += 35;
    if (item.group === 'Разделы') score += 12;
    else if (item.group === 'Действия') score += 8;
    scored.push({ item, score });
  }
  scored.sort((a, b) => b.score - a.score);
  return scored.slice(0, 24).map((entry) => entry.item);
}

export function renderCommandPaletteList({ state, items, escapeHtml }) {
  const filtered = filterCommandPaletteItems(items, state.commandPaletteQuery);
  const activeIdx = filtered.length
    ? Math.max(0, Math.min(Number(state.commandPaletteIndex || 0), filtered.length - 1))
    : -1;

  let lastGroup = '';
  return filtered.length
    ? filtered.map((item, idx) => {
        const groupHeader = item.group !== lastGroup
          ? `<div class="cmdk-group">${escapeHtml(item.group)}</div>`
          : '';
        lastGroup = item.group;
        const selected = idx === activeIdx;
        return `${groupHeader}<button type="button" class="cmdk-item ${selected ? 'is-selected' : ''}" data-cmdk-index="${idx}" data-cmdk-id="${escapeHtml(item.id)}" role="option" aria-selected="${selected ? 'true' : 'false'}">${interfaceIcon(item.icon || 'servers', 'cmdk-item-icon')}<span class="cmdk-item-copy"><strong>${escapeHtml(item.title)}</strong>${item.subtitle ? `<small>${escapeHtml(item.subtitle)}</small>` : ''}</span></button>`;
      }).join('')
    : '<div class="cmdk-empty">Ничего не найдено — попробуйте другой запрос</div>';
}

export function renderCommandPalette({ state, items, escapeHtml }) {
  if (!state.commandPaletteOpen) return '';
  const rowsHtml = renderCommandPaletteList({ state, items, escapeHtml });

  return `
    <div class="modal-backdrop cmdk-backdrop" data-action="closeCommandPalette" data-busy="0">
      <div class="cmdk-dialog" data-modal role="dialog" aria-modal="true" aria-label="Быстрый поиск и команды">
        <div class="cmdk-head">
          ${interfaceIcon('search', 'cmdk-search-icon')}
          <input id="commandPaletteInput" class="cmdk-input" type="search" value="${escapeHtml(state.commandPaletteQuery || '')}" placeholder="Перейти к разделу, серверу или команде..." autocomplete="off" spellcheck="false" />
          <kbd class="cmdk-kbd">Esc</kbd>
        </div>
        <div class="cmdk-list" id="commandPaletteList" role="listbox">${rowsHtml}</div>
        <div class="cmdk-foot">
          <span><kbd>↑</kbd><kbd>↓</kbd> выбор</span>
          <span><kbd>Enter</kbd> открыть</span>
          <span><kbd>Alt+P</kbd> приватность</span>
        </div>
      </div>
    </div>
  `;
}
