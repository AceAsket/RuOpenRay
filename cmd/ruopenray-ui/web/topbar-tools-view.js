import { modalNoticeView } from './notice-view.js';
import { byteSize } from './formatters.js';
import { proxyDisplayName } from './proxy-label.js';

export const deviceIconOptions = [
  ['device', 'Устройство', '◎'],
  ['phone', 'Телефон', '📱'],
  ['laptop', 'ПК / Ноутбук', '💻'],
  ['tv', 'Телевизор / ТВ', '📺'],
  ['console', 'Консоль', '🎮'],
  ['router', 'Роутер / Сеть', '🌐'],
  ['iot', 'Умный дом', '💡'],
  ['server', 'Сервер / NAS', '🖥']
];

export function deviceIconGlyph(icon) {
  const found = deviceIconOptions.find(([key]) => key === icon);
  return found ? found[2] : '◎';
}

export function deviceDisplayName(device, privacyMode = false) {
  if (privacyMode) return 'Устройство LAN';
  const custom = String(device?.customName || '').trim();
  if (custom) return custom;
  const name = String(device?.name || device?.hostname || '').trim();
  if (name && name !== '*') return name;
  return String(device?.ip || device?.mac || 'Устройство');
}

export function quickAddMenuView({ state, escapeHtml }) {
  const open = Boolean(state?.quickAddMenuOpen);
  return `<div class="topbar-quick-add-wrap">
    <button class="topbar-quick-add-btn ${open ? 'active' : ''}" type="button" data-action="toggleQuickAddMenu" data-busy="0" title="Быстро добавить сервер, подписку, WARP или туннель" aria-label="Добавить подключение" aria-expanded="${open ? 'true' : 'false'}">
      <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 5v14M5 12h14"/></svg>
      <span>Добавить</span>
    </button>
    ${open ? `<div class="topbar-quick-add-menu" role="menu" aria-label="Быстрое добавление">
      <button type="button" role="menuitem" data-quick-add="server"><strong>Сервер по ссылке</strong><span>VLESS, VMess, Trojan, Shadowsocks</span></button>
      <button type="button" role="menuitem" data-quick-add="subscription"><strong>Подписка</strong><span>URL, Clash YAML или Xray JSON</span></button>
      <button type="button" role="menuitem" data-quick-add="warp"><strong>Cloudflare WARP</strong><span>Чистый IP напрямую или поверх VPN</span></button>
      <button type="button" role="menuitem" data-quick-add="amnezia"><strong>AmneziaWG</strong><span>Импорт client.conf и туннель AWG</span></button>
      <button type="button" role="menuitem" data-quick-add="serverMode"><strong>Входящий сервер</strong><span>Подключить свои устройства к роутеру</span></button>
      <button type="button" role="menuitem" data-quick-add="device"><strong>Имя LAN-устройства</strong><span>Подписать ТВ, телефон или NAS в реестре</span></button>
    </div>` : ''}
  </div>`;
}

export function configHistoryDialogView({ state, escapeHtml }) {
  if (!state?.configHistoryOpen) return '';
  const items = Array.isArray(state.configHistoryItems) ? state.configHistoryItems : [];
  const loading = Boolean(state.configHistoryLoading);
  const error = String(state.configHistoryError || '');
  const restoring = String(state.configHistoryRestoring || '');
  const formatTime = (iso) => {
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return String(iso || '—');
    return d.toLocaleString('ru-RU', { day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit', second: '2-digit' });
  };
  return `<div class="modal-backdrop" data-action="closeConfigHistory">
    <section class="modal config-history-dialog" role="dialog" aria-modal="true" aria-labelledby="configHistoryTitle" data-modal>
      <div class="modal-head">
        <div>
          <h2 id="configHistoryTitle">История конфигураций</h2>
          <span>Автоматические снимки перед применением и откатом. Перед восстановлением проверяется <code>xray -test</code> и сохраняется текущая копия.</span>
        </div>
        <button class="icon-btn" type="button" data-action="closeConfigHistory" aria-label="Закрыть">×</button>
      </div>
      ${error ? `<div class="settings-warning compact danger"><strong>Ошибка</strong><span>${escapeHtml(error)}</span></div>` : ''}
      ${loading ? '<p class="muted">Загружаю список резервных копий…</p>' : ''}
      ${!loading && !items.length ? '<div class="empty-state compact"><div><strong>Снимков пока нет</strong><span>Резервная копия создаётся автоматически при каждом применении конфигурации Xray.</span></div></div>' : ''}
      ${items.length ? `<div class="config-history-list">
        ${items.map((item, idx) => {
          const busy = restoring === item.path;
          const validationState = String(item.validationState || (item.validJson ? 'valid' : 'invalid'));
          const isInvalid = validationState === 'invalid';
          const isUnchecked = validationState === 'unchecked';
          const countsLabel = isUnchecked
            ? 'крупный снимок · проверка при откате'
            : isInvalid
              ? 'повреждённый JSON'
              : `${Number(item.outboundsCount || 0)} вых. · ${Number(item.rulesCount || 0)} прав.${item.balancersCount ? ` · ${Number(item.balancersCount)} бал.` : ''}`;
          return `<article class="config-history-row">
            <div class="config-history-meta">
              <strong>${escapeHtml(item.reason || 'Снимок')}${idx === 0 ? ' <em class="tag">последний</em>' : ''}${isInvalid ? ' <em class="tag">повреждён</em>' : ''}</strong>
              <span>${escapeHtml(formatTime(item.modifiedAt))} · ${escapeHtml(byteSize(item.size || 0))} · ${escapeHtml(countsLabel)}</span>
              <small>${escapeHtml(item.name || '')}</small>
            </div>
            <button type="button" class="btn secondary compact ${busy ? 'is-busy' : ''}" data-history-restore="${escapeHtml(item.path)}" ${restoring || isInvalid ? 'disabled' : ''}>${busy ? 'Откатываю…' : 'Откатить'}</button>
          </article>`;
        }).join('')}
      </div>` : ''}
      ${modalNoticeView(state, escapeHtml, 'configHistory')}
      <div class="modal-actions">
        <button type="button" class="btn secondary" data-action="refreshConfigHistory" ${loading ? 'disabled' : ''}>Обновить список</button>
        <button type="button" class="btn primary" data-action="closeConfigHistory">Закрыть</button>
      </div>
    </section>
  </div>`;
}

export function deviceRegistryDialogView({ state, escapeHtml }) {
  if (!state?.deviceEditorOpen) return '';
  const editingExisting = Boolean(state.deviceEditOriginalId);
  const icon = state.deviceEditIcon || 'device';
  const saving = Boolean(state.deviceSaving);
  return `<div class="modal-backdrop" data-action="closeDeviceEditor">
    <section class="modal device-registry-dialog" role="dialog" aria-modal="true" aria-labelledby="deviceEditorTitle" data-modal>
      <div class="modal-head">
        <div>
          <h2 id="deviceEditorTitle">${editingExisting ? 'Редактировать устройство LAN' : 'Добавить или подписать устройство LAN'}</h2>
          <span>Имя и иконка устройства автоматически отображаются в «Перехвате LAN», правилах маршрутизации и симуляторе карты firewall.</span>
        </div>
        <button class="icon-btn" type="button" data-action="closeDeviceEditor" aria-label="Закрыть">×</button>
      </div>
      <div class="form-grid">
        <div class="form-row">
          <label for="deviceEditName">Понятное имя</label>
          <input id="deviceEditName" value="${escapeHtml(state.deviceEditName || '')}" placeholder="Например: Apple TV Гостиная" maxlength="64" />
        </div>
        <div class="form-row">
          <label>Тип устройства</label>
          <div class="device-icon-picker" role="radiogroup" aria-label="Тип устройства">
            ${deviceIconOptions.map(([key, label, glyph]) => `<button type="button" class="device-icon-choice ${icon === key ? 'active' : ''}" data-device-icon="${key}" title="${escapeHtml(label)}"><i>${glyph}</i><span>${escapeHtml(label)}</span></button>`).join('')}
          </div>
        </div>
        <div class="form-row">
          <label for="deviceEditIp">IPv4-адрес</label>
          <input id="deviceEditIp" value="${escapeHtml(state.deviceEditIp || '')}" placeholder="192.168.50.10" />
        </div>
        <div class="form-row">
          <label for="deviceEditMac">MAC-адрес (необязательно)</label>
          <input id="deviceEditMac" value="${escapeHtml(state.deviceEditMac || '')}" placeholder="aa:bb:cc:dd:ee:ff" />
        </div>
        <div class="form-row">
          <label for="deviceEditNote">Заметка (необязательно)</label>
          <input id="deviceEditNote" value="${escapeHtml(state.deviceEditNote || '')}" placeholder="Например: всегда через EU сервер" maxlength="160" />
        </div>
      </div>
      ${modalNoticeView(state, escapeHtml, 'deviceEditor')}
      <div class="modal-actions">
        ${editingExisting ? `<button type="button" class="btn danger secondary" data-action="deleteDeviceRegistryEntry" ${saving ? 'disabled' : ''}>Удалить имя</button>` : ''}
        <button type="button" class="btn secondary" data-action="closeDeviceEditor" ${saving ? 'disabled' : ''}>Отмена</button>
        <button type="button" class="btn primary ${saving ? 'is-busy' : ''}" data-action="saveDeviceRegistryEntry" ${saving ? 'disabled' : ''}>${saving ? 'Сохраняю…' : 'Сохранить'}</button>
      </div>
    </section>
  </div>`;
}

export function ruleLogicPreviewMarkup({ state, routeKinds, outboundTargetOptions, escapeHtml }) {
  const kind = String(state?.routeKind || 'domain');
  const rawValue = String(state?.routeValue || '').trim();
  const values = rawValue
    .split(/[\n,;]+/)
    .map((item) => item.trim())
    .filter(Boolean);
  const net = String(state?.routeNetwork || 'tcp,udp').toLowerCase();
  const netLabel = net === 'tcp' ? 'TCP' : net === 'udp' ? 'UDP' : 'TCP/UDP';
  const targetType = state?.routeTargetType === 'balancer' ? 'balancer' : 'outbound';
  const targetTag = targetType === 'balancer' ? String(state?.routeBalancer || '') : String(state?.routeOutbound || '');
  const matchedOption = (outboundTargetOptions || []).find((opt) => opt.tag === targetTag);
  const targetLabel = state?.privacyMode && !/^(direct|direct-b4|block|blackhole|out-amnezia|out-warp)$/i.test(targetTag)
    ? (targetType === 'balancer' ? 'Группу серверов' : 'Выбранный сервер')
    : (matchedOption?.label || (targetTag ? proxyDisplayName(targetTag) : 'выбранное направление'));

  const summarizeList = (items, mask = false) => {
    if (!items.length) return '';
    if (mask) return items.length === 1 ? 'скрытое значение' : `${items.length} скрытых значений`;
    if (items.length <= 2) return items.join(', ');
    return `${items.slice(0, 2).join(', ')} и ещё ${items.length - 2}`;
  };

  let conditionText = '';
  if (kind === 'default') {
    conditionText = 'весь остальной трафик, который не совпал с правилами выше';
  } else if (!values.length) {
    conditionText = `условие «${routeKinds?.[kind] || kind}» (введите значение выше)`;
  } else if (kind === 'source') {
    const leases = Array.isArray(state?.leases) ? state.leases : [];
    const named = values.map((ip) => {
      if (state?.privacyMode) return 'Устройство LAN';
      const found = leases.find((l) => l?.ip === ip);
      const label = found ? deviceDisplayName(found, false) : '';
      return label && label !== ip ? `${label} (${ip})` : ip;
    });
    conditionText = `трафик с устройства ${summarizeList(named, false)}`;
  } else if (kind === 'domain') {
    conditionText = `запрос к домену ${summarizeList(values, state.privacyMode)}`;
  } else if (kind === 'ip') {
    conditionText = `трафик на IP/подсеть ${summarizeList(values, state.privacyMode)}`;
  } else if (kind === 'port') {
    conditionText = `${netLabel}-трафик на порт ${summarizeList(values, state.privacyMode)}`;
  } else if (kind === 'protocol') {
    conditionText = `протокол ${summarizeList(values, state.privacyMode)}`;
  } else if (kind === 'inboundTag') {
    conditionText = `входящий поток ${summarizeList(values, state.privacyMode)}`;
  } else {
    conditionText = `${routeKinds?.[kind] || kind}: ${summarizeList(values, state.privacyMode)}`;
  }

  return `<div class="route-logic-preview" aria-live="polite">
    <span class="route-logic-preview-label">Логика правила</span>
    <p>Если <strong>${escapeHtml(conditionText)}</strong> → отправить в <strong>${escapeHtml(targetLabel)}</strong>.</p>
  </div>`;
}

export function dnsSpeedTestCardView({ state, escapeHtml }) {
  const running = Boolean(state?.dnsSpeedTestRunning);
  const res = state?.dnsSpeedTestResult;
  const err = String(state?.dnsSpeedTestError || '');
  const rows = Array.isArray(res?.results) ? res.results : [];
  const fastestDoh = rows.find((item) => item.ok && item.protocol === 'doh');
  const fastestAny = rows.find((item) => item.ok);
  const maxLatency = rows.reduce((max, item) => (item.ok && item.latencyMs > max ? item.latencyMs : max), 1);

  return `<div class="dns-speedtest-box">
    <div class="dns-speedtest-head">
      <div>
        <strong>Замер скорости DNS-серверов</strong>
        <span>Измеряет реальную задержку DoH, DoT и UDP резолверов прямо с роутера.</span>
      </div>
      <div class="split-actions">
        ${fastestDoh ? `<button type="button" class="btn secondary compact" data-dns-speed-apply="${escapeHtml(fastestDoh.address)}">Выбрать лучший DoH (${fastestDoh.latencyMs} мс)</button>` : ''}
        <button type="button" class="btn primary compact ${running ? 'is-busy' : ''}" data-action="runDnsSpeedTest" ${running ? 'disabled' : ''}>${running ? 'Замеряю…' : 'Замерить скорость DNS'}</button>
      </div>
    </div>
    ${err ? `<div class="settings-warning compact danger"><strong>Ошибка замера</strong><span>${escapeHtml(err)}</span></div>` : ''}
    ${rows.length ? `<div class="dns-speedtest-list">
      ${rows.map((item, idx) => {
        const pct = item.ok ? Math.max(10, Math.min(100, Math.round((item.latencyMs / maxLatency) * 100))) : 100;
        const tone = !item.ok ? 'is-bad' : item.latencyMs <= 90 ? 'is-fast' : item.latencyMs <= 180 ? 'is-mid' : 'is-slow';
        const isBest = fastestAny && item.id === fastestAny.id;
        const xraySupported = item.xraySupported !== false && item.protocol !== 'dot' && !/^tls:\/\//i.test(String(item.address || ''));
        const canApply = Boolean(item.ok && xraySupported);
        return `<div class="dns-speedtest-row ${tone}">
          <div class="dns-speedtest-name">
            <span class="server-protocol ${item.protocol === 'doh' ? 'doh' : ''}">${escapeHtml(String(item.protocol || '').toUpperCase())}</span>
            <div>
              <strong>${escapeHtml(item.name)}${isBest ? ' <em class="tag">быстрее всех</em>' : ''}</strong>
              <small>${escapeHtml(item.address)}</small>
            </div>
          </div>
          <div class="dns-speedtest-bar-wrap">
            ${item.ok
              ? `<div class="dns-speedtest-bar"><i style="width:${pct}%"></i></div><span class="dns-speedtest-ms">${item.latencyMs} мс</span>`
              : `<span class="dns-speedtest-err" title="${escapeHtml(item.error || 'Недоступен')}">Недоступен</span>`}
          </div>
          ${canApply
            ? `<button type="button" class="btn ghost compact" data-dns-speed-apply="${escapeHtml(item.address)}">В черновик</button>`
            : `<button type="button" class="btn ghost compact" disabled title="${escapeHtml(item.ok ? 'Xray не поддерживает DoT (tls://) — используйте DoH (https://) или AdGuard Home' : 'Сервер недоступен')}">${item.ok ? 'Только замер' : 'В черновик'}</button>`}
        </div>`;
      }).join('')}
    </div>` : ''}
  </div>`;
}
