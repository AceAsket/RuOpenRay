export function sessionsPanelView({ state, escapeHtml, byteSize }) {
  const report = state.sessionsReport || {};
  const counts = report.counts || {};
  const tab = state.sessionsTab || 'active';
  const items = Array.isArray(report.items) ? report.items : [];
  const devices = Array.isArray(report.devices) ? report.devices : [];
  const routes = Array.isArray(report.routes) ? report.routes : [];
  const routeSupported = tab === 'blocked' || tab === 'logged';
  const canClose = report.canClose === true && !state.sessionsLoading && !state.sessionsStale;
  const closeAllDisabled = state.sessionsClosing || !canClose || tab !== 'active' || items.length === 0;
  const formatBytes = (n) => (typeof byteSize === 'function' ? byteSize(Number(n || 0)) : `${Number(n || 0)} B`);
  const tabs = [
    ['active', 'Активные', counts.active ?? 0],
    ['closed', 'Закрытые', counts.closed ?? 0],
    ['blocked', 'Заблокированные', counts.blocked ?? 0],
    ['logged', 'Журнал Xray/DNS', counts.logged ?? 0]
  ];
  return `
    <section class="panel diagnostics-sessions-panel">
      <div class="panel-title">
        <div>
          <h2>Монитор сессий (Xray + conntrack)</h2>
          <span>Живые соединения роутера, исчезнувшие из conntrack, блокировки и отдельные события Xray/DNS.</span>
        </div>
        <div class="split-actions">
          <button type="button" class="btn secondary compact ${state.sessionsLoading ? 'is-busy' : ''}" data-sessions-refresh ${state.sessionsLoading ? 'disabled' : ''}>${state.sessionsLoading ? 'Обновляю...' : 'Обновить'}</button>
          <button type="button" class="btn danger compact ${state.sessionsClosing ? 'is-busy' : ''}" data-sessions-close-all ${closeAllDisabled ? 'disabled' : ''}>${state.sessionsClosing ? 'Закрываю...' : `Закрыть показанные (${items.length})`}</button>
        </div>
      </div>

      <div class="segmented" role="tablist" aria-label="Статус соединений">
        ${tabs.map(([value, label, count]) => `<button type="button" role="tab" aria-selected="${tab === value ? 'true' : 'false'}" class="${tab === value ? 'active' : ''}" data-sessions-tab="${value}">${escapeHtml(label)} · ${Number(count)}</button>`).join('')}
      </div>

      <div class="route-tools">
        <select id="sessionsDeviceFilter" aria-label="Фильтр по LAN-устройству">
          <option value="">Все устройства</option>
          ${devices.map((ip) => `<option value="${escapeHtml(ip)}" ${state.sessionsDevice === ip ? 'selected' : ''} data-sensitive>${escapeHtml(state.privacyMode ? 'Устройство' : ip)}</option>`).join('')}
        </select>
        ${routeSupported ? `<select id="sessionsRouteFilter" aria-label="Фильтр по маршруту">
          <option value="">Все маршруты</option>
          ${routes.map((route) => `<option value="${escapeHtml(route)}" ${state.sessionsRoute === route ? 'selected' : ''}>${escapeHtml(route)}</option>`).join('')}
        </select>` : ''}
        <input id="sessionsQuery" type="search" value="${escapeHtml(state.sessionsQuery || '')}" placeholder="IP, домен, порт или статус…" />
      </div>

      ${state.sessionsActionError ? `<div class="settings-warning danger"><span>${escapeHtml(state.sessionsActionError)}</span></div>` : ''}
      ${state.sessionsActionMessage ? `<div class="settings-warning compact ok"><span>${escapeHtml(state.sessionsActionMessage)}</span></div>` : ''}
      ${state.sessionsError ? `<div class="settings-warning danger"><span>${escapeHtml(state.sessionsError)}</span></div>` : ''}
      ${report.scanError ? `<div class="settings-warning compact"><span>Ошибка чтения conntrack: ${escapeHtml(report.scanError)}</span></div>` : ''}
      ${!report.conntrackAvailable && report.ok && !report.scanError ? `<div class="settings-warning compact"><span>Таблица /proc/net/nf_conntrack недоступна на этой системе — показаны только события журналов.</span></div>` : ''}

      <div class="settings-maintenance">
        ${items.length ? items.map((item) => {
          const dst = item.host || `${item.dstIp || ''}${item.dstPort ? `:${item.dstPort}` : ''}`;
          const src = `${item.srcIp || '—'}${item.srcPort ? `:${item.srcPort}` : ''}`;
          const closable = tab === 'active' && canClose && item.source === 'conntrack' && item.srcPort > 0 && item.dstPort > 0;
          return `<article class="settings-storage-row">
            <div>
              <strong><span data-sensitive>${escapeHtml(state.privacyMode ? 'Скрыто' : dst || '—')}</span> · ${escapeHtml(String(item.proto || '').toUpperCase())} ${escapeHtml(item.state || '')}</strong>
              <span><span data-sensitive>${escapeHtml(state.privacyMode ? 'Устройство' : src)}</span>${item.route ? ` → ${escapeHtml(item.route)}` : ''} · ${escapeHtml(item.source || 'conntrack')}</span>
            </div>
            <div class="split-actions">
              ${item.bytes ? `<b>${escapeHtml(formatBytes(item.bytes))}</b>` : ''}
              ${closable ? `<button type="button" class="icon-btn danger" aria-label="Закрыть соединение" data-session-close-one data-proto="${escapeHtml(item.proto)}" data-src-ip="${escapeHtml(item.srcIp)}" data-dst-ip="${escapeHtml(item.dstIp)}" data-src-port="${escapeHtml(item.srcPort)}" data-dst-port="${escapeHtml(item.dstPort)}">×</button>` : ''}
            </div>
          </article>`;
        }).join('') : `<p class="muted">${state.sessionsLoading ? 'Загружаю соединения...' : 'Соединений по выбранным фильтрам нет.'}</p>`}
      </div>
    </section>
  `;
}

export function recorderPanelView({ state, escapeHtml }) {
  const switches = Array.isArray(state.switchHistory) ? state.switchHistory : [];
  const flight = Array.isArray(state.flightEvents) ? state.flightEvents : [];
  const reasonLabel = (reason) => ({
    failover: 'Аварийное переключение',
    recovery: 'Возврат на основной',
    manual: 'Вручную',
    initial: 'Старт'
  }[reason] || reason || '—');
  const formatTime = (value) => String(value || '').replace('T', ' ').replace('Z', '');
  return `
    <section class="panel settings-section">
      <div class="panel-title">
        <div>
          <h2>История переключений балансировщика</h2>
          <span>Последние 100 событий failover, возврата и ручных переключений.</span>
        </div>
        <div class="split-actions">
          <button type="button" class="btn primary compact ${state.restoringPrimary ? 'is-busy' : ''}" data-failover-restore-primary ${state.restoringPrimary ? 'disabled' : ''}>${state.restoringPrimary ? 'Возвращаю...' : 'Восстановить основной'}</button>
          <button type="button" class="btn secondary compact" data-switch-history-refresh>Обновить</button>
          <button type="button" class="btn secondary compact" data-switch-history-clear ${switches.length ? '' : 'disabled'}>Очистить</button>
        </div>
      </div>
      ${state.recorderActionError ? `<div class="settings-warning danger"><span>${escapeHtml(state.recorderActionError)}</span></div>` : ''}
      ${state.recorderActionMessage ? `<div class="settings-warning compact ok"><span>${escapeHtml(state.recorderActionMessage)}</span></div>` : ''}
      ${state.recorderError ? `<div class="settings-warning danger"><span>${escapeHtml(state.recorderError)}</span></div>` : ''}
      <div class="settings-maintenance">
        ${switches.length ? switches.map((ev) => `
          <article class="settings-storage-row">
            <div>
              <strong>${escapeHtml(ev.group || '—')}: <span data-sensitive>${escapeHtml(state.privacyMode ? 'Скрыто' : `${ev.from || '—'} → ${ev.to || '—'}`)}</span></strong>
              <span>${escapeHtml(reasonLabel(ev.reason))} · ${escapeHtml(formatTime(ev.at))}</span>
            </div>
            <span class="server-chip ${ev.reason === 'failover' ? 'warn' : 'ok'}">${escapeHtml(ev.reason || 'event')}</span>
          </article>
        `).join('') : '<p class="muted">Переключений пока не зафиксировано.</p>'}
      </div>
    </section>

    <section class="panel settings-section">
      <div class="panel-title">
        <div>
          <h2>Бортовой самописец (Flight Recorder)</h2>
          <span>Кольцевой буфер до 200 событий: переключения, всплески RAM (&gt;85%), P2P guard и тюнинг сети. В Support Bundle экспортируется обезличенная сводка.</span>
        </div>
        <div class="split-actions">
          <a class="btn secondary compact" href="/api/diagnostics/package" download>В Support Bundle</a>
          <button type="button" class="btn secondary compact" data-flight-clear ${flight.length ? '' : 'disabled'}>Очистить</button>
        </div>
      </div>
      <div class="settings-maintenance">
        ${flight.length ? flight.map((ev) => `
          <article class="settings-storage-row">
            <div>
              <strong>${escapeHtml(ev.summary || ev.kind || 'Событие')}</strong>
              <span>${escapeHtml(ev.kind || 'system')} · ${escapeHtml(formatTime(ev.at))}</span>
            </div>
            <span class="server-chip ${ev.severity === 'error' ? 'bad' : ev.severity === 'warn' ? 'warn' : 'info'}">${escapeHtml(ev.severity || 'info')}</span>
          </article>
        `).join('') : '<p class="muted">Записей в самописце пока нет.</p>'}
      </div>
    </section>
  `;
}
