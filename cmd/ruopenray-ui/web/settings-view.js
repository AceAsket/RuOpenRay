import { groupControls } from './failover-groups.js';
import { networkTuningPanelView } from './network-tuning-view.js';

export function createSettingsView({ state, byteSize, escapeHtml }) {
function settingsPanel() {
  const logLevels = [
    ['none', 'Нет'],
    ['error', 'Ошибки'],
    ['warning', 'Предупреждения'],
    ['info', 'Инфо'],
    ['debug', 'Отладка']
  ];
  const accessSize = byteSize(state.loggingSettings?.accessSize || 0);
  const errorSize = byteSize(state.loggingSettings?.errorSize || 0);
  const maintenanceEvery = state.loggingSettings?.maintenanceEvery || (state.loggingLevel === 'debug' ? '1 мин' : state.loggingLevel === 'info' ? '5 мин' : '15 мин');
  const storageReport = state.storageReport || {};
  const storageItems = storageReport.items || {};
  const storageDisk = storageReport.disk || state.status?.system?.disk || {};
  const storageItem = (key) => storageItems[key] || {};
  const storageSize = (key) => Number(storageItem(key).size || 0);
  const storageCount = (key) => Number(storageItem(key).count || 0);
  const storagePercent = (value) => Number.parseFloat(String(value || '').replace('%', '')) || 0;
  const storageFree = Number(storageDisk.free || 0);
  const storageUsedPercent = storagePercent(storageDisk.usedPercent);
  const storagePressure = storageUsedPercent >= 90 || (storageFree > 0 && storageFree < 8 * 1024 * 1024);
  const unusedDat = Array.isArray(storageReport.unusedDat) ? storageReport.unusedDat : [];
  const storageRows = [
    ['backups', 'Резервные копии RuOpenRay', storageItem('backups').path || '', 'Копии конфигураций, бинарников и geo-файлов.'],
    ['geoBase', 'Стандартные DAT', storageItem('geoBase').path || '', 'geoip.dat и geosite.dat, которые обычно нужны Xray.'],
    ['geoExtra', 'Дополнительные DAT', storageItem('geoExtra').path || '', 'Отдельные файлы для ext:"file.dat:list". Неиспользуемые можно удалить.'],
    ['logs', 'Логи', storageItem('logs').path || '', 'Access/error/DNS-логи и ротационные копии.'],
    ['packageCache', 'Кэш пакетов', storageItem('packageCache').path || '', 'apk/opkg индексы и кэш после установки пакетов.'],
    ['appBinary', 'Бинарник панели', storageItem('appBinary').path || '', 'Исполняемый файл RuOpenRay UI.']
  ];
  const cleanup = state.storageLastCleanup || null;
  const cleanupRemovedBytes = Number(cleanup?.removedBytes ?? cleanup?.freed ?? 0);
  const cleanupFreeDelta = Number(cleanup?.freeDelta ?? cleanup?.freed ?? 0);
  const cleanupFreeKnown = cleanup?.freeKnown === true;
  const cleanupFreeBefore = Number(cleanup?.freeBefore || 0);
  const cleanupFreeAfter = Number(cleanup?.freeAfter || 0);
  const cleanupDeltaText = cleanupFreeDelta < 0
    ? `-${byteSize(Math.abs(cleanupFreeDelta))}`
    : `+${byteSize(cleanupFreeDelta)}`;
  const settingsGroups = [
    {
      label: 'Основное',
      tabs: [
        ['overview', 'Обзор'],
        ['interface', 'Внешний вид'],
        ['security', 'Доступ'],
        ['updates', 'Обновления']
      ]
    },
    {
      label: 'Дополнительно',
      tabs: [
        ['logging', 'Журнал Xray'],
        ['local-proxy', 'Прокси для приложений'],
        ['storage', 'Хранилище'],
        ['service', 'Сервис']
      ]
    }
  ];
  const settingsTabs = settingsGroups.flatMap((group) => group.tabs);
  const settingsView = settingsTabs.some(([value]) => value === state.settingsView) ? state.settingsView : 'overview';
  const loggingApplyHint = state.loggingRestart
    ? 'Сохранение проверит конфигурацию Xray и перезапустит сервис, новые параметры начнут работать сразу.'
    : 'Сохранение изменит конфигурацию Xray и настройки ротации. Работающий Xray применит новые пути, уровень и DNS-лог после следующего перезапуска.';
  const loggingSections = `
    <section class="panel settings-section">
      <div class="panel-title">
        <div><div class="panel-heading-line"><h2>Журнал Xray</h2><span class="action-scope-badge is-live">Применяется сразу</span></div><span>Для постоянной работы обычно достаточно предупреждений или ошибок.</span></div>
        <button class="btn warning ${state.loggingSaving ? 'is-busy' : ''}" data-action="saveLoggingSettings" ${state.loggingSaving ? 'disabled' : ''}>${state.loggingSaving ? 'Сохраняю...' : 'Сохранить'}</button>
      </div>
      <div class="settings-log-layout">
        <div class="settings-field wide">
          <label>Уровень логирования</label>
          <div class="segmented settings-log-levels" aria-label="Уровень логирования">
            ${logLevels.map(([value, label]) => `<button type="button" class="${state.loggingLevel === value ? 'active' : ''}" data-logging-level="${value}">${label}</button>`).join('')}
          </div>
          <small>Отладка создает много записей и нужна только на время поиска проблемы.</small>
        </div>

        <label class="settings-check ${state.loggingAccessLog ? 'active' : ''}">
          <input id="loggingAccessLog" type="checkbox" ${state.loggingAccessLog ? 'checked' : ''} />
          <span><strong>Логи доступа</strong><em>Соединения, источник, назначение и исходящее направление.</em></span>
          <b>${accessSize}</b>
        </label>
        <label class="settings-check ${state.loggingAccessInRam ? 'active' : ''}">
          <input id="loggingAccessInRam" type="checkbox" ${state.loggingAccessInRam ? 'checked' : ''} ${state.loggingAccessLog ? '' : 'disabled'} />
          <span><strong>Хранить access.log в RAM (/tmp)</strong><em>Пишет журнал доступа в ОЗУ без износа flash-накопителя. Авторотация сохраняется.</em></span>
          <b>${state.loggingAccessInRam ? 'RAM' : 'Flash'}</b>
        </label>
        <label class="settings-check ${state.loggingErrorLog ? 'active' : ''}">
          <input id="loggingErrorLog" type="checkbox" ${state.loggingErrorLog ? 'checked' : ''} />
          <span><strong>Логи ошибок</strong><em>Ошибки и предупреждения Xray для диагностики запуска и правил.</em></span>
          <b>${errorSize}</b>
        </label>
        <label class="settings-check ${state.loggingDnsLog ? 'active' : ''}">
          <input id="loggingDnsLog" type="checkbox" ${state.loggingDnsLog ? 'checked' : ''} />
          <span><strong>DNS-логи Xray</strong><em>Доменные ответы встроенного DNS для диагностики правил.</em></span>
          <b>${state.loggingDnsLog ? 'включены' : 'выключены'}</b>
        </label>
      </div>
      <details class="settings-advanced-details" data-details-key="settings-logging-maintenance">
        <summary>
          <span><strong>Хранение и применение</strong><em>Пути файлов, ротация и очистка журнала</em></span>
          <b>${escapeHtml(maintenanceEvery)}</b>
        </summary>
        <div class="settings-advanced-body">
          <div class="settings-maintenance">
            <div class="settings-field">
              <label>Файл access</label>
              <input id="loggingAccessPath" value="${escapeHtml(state.loggingAccessPath)}" ${state.loggingAccessLog && !state.loggingAccessInRam ? '' : 'disabled'} />
            </div>
            <div class="settings-field">
              <label>Файл error</label>
              <input id="loggingErrorPath" value="${escapeHtml(state.loggingErrorPath)}" ${state.loggingErrorLog ? '' : 'disabled'} />
            </div>
            <div class="settings-field">
              <label>Максимальный размер файла, MB</label>
              <input id="loggingMaxSizeMb" type="number" min="1" max="200" value="${escapeHtml(state.loggingMaxSizeMb)}" />
            </div>
            <div class="settings-field">
              <label>Хранить копий после ротации</label>
              <input id="loggingRotateCopies" type="number" min="0" max="5" value="${escapeHtml(state.loggingRotateCopies)}" />
            </div>
            <label class="settings-check compact ${state.loggingClearOnRestart ? 'active' : ''}">
              <input id="loggingClearOnRestart" type="checkbox" ${state.loggingClearOnRestart ? 'checked' : ''} />
              <span><strong>Очищать при перезапуске Xray</strong><em>Удобно для временной диагностики.</em></span>
            </label>
            <label class="settings-check compact ${state.loggingRestart ? 'active' : ''}">
              <input id="loggingRestart" type="checkbox" ${state.loggingRestart ? 'checked' : ''} />
              <span><strong>Применить сразу</strong><em>RuOpenRay проверит конфигурацию и перезапустит Xray.</em></span>
            </label>
          </div>
          <p class="settings-hint">${escapeHtml(loggingApplyHint)}</p>
          <div class="settings-warning">
            <strong>Flash-память</strong>
            <span>Логи доступа при активном трафике быстро растут. Для постоянной записи лучше использовать временный каталог или внешний накопитель.</span>
          </div>
          <div class="toolbar">
            <button class="btn secondary ${state.loggingSaving ? 'is-busy' : ''}" data-action="clearLoggingFiles" ${state.loggingSaving ? 'disabled' : ''}>${state.loggingSaving ? 'Очищаю...' : 'Очистить логи'}</button>
          </div>
        </div>
      </details>
    </section>
  `;
  const localProxyDefaults = {
    socks: { tag: 'socks-in', label: 'SOCKS5', port: 10808, protocol: 'socks' },
    http: { tag: 'http-in', label: 'HTTP', port: 10809, protocol: 'http' }
  };
  const localProxyInfo = (kind) => {
    const defaults = localProxyDefaults[kind];
    const inbounds = Array.isArray(state.config?.inbounds) ? state.config.inbounds : [];
    const inbound = inbounds.find((item) => item?.tag === defaults.tag)
      || inbounds.find((item) => item?.protocol === defaults.protocol && String(item?.listen || '') === '127.0.0.1');
    const accounts = Array.isArray(inbound?.settings?.accounts) ? inbound.settings.accounts : [];
    const account = accounts[0] || {};
    const auth = inbound?.settings?.auth === 'password' || Boolean(account.user || account.pass);
    const saved = {
      ...defaults,
      enabled: Boolean(inbound),
      listen: inbound?.listen || '127.0.0.1',
      port: Number(inbound?.port || defaults.port),
      auth,
      user: account.user || '',
      pass: account.pass || '',
      udp: inbound?.settings?.udp !== false
    };
    const form = state.localProxyForm?.[kind] || {};
    const formDirty = Object.entries(form).some(([key, value]) => String(value) !== String(saved[key]));
    return { ...saved, ...form, formDirty };
  };
  const proxyCard = (kind) => {
    const info = localProxyInfo(kind);
    const name = kind === 'socks' ? 'Socks' : 'Http';
    const lanExposed = info.enabled && info.listen !== '127.0.0.1' && info.listen !== '::1';
    const authMissing = lanExposed && !info.auth;
    return `
      <article class="local-proxy-card ${info.enabled ? 'active' : 'is-disabled'} ${authMissing ? 'warn' : ''}">
        <div class="local-proxy-card-head">
          <label class="settings-check compact ${info.enabled ? 'active' : ''}">
            <input id="localProxy${name}Enabled" type="checkbox" ${info.enabled ? 'checked' : ''} />
            <span><strong>${escapeHtml(info.label)}</strong><em>${info.enabled ? `${escapeHtml(info.listen)}:${escapeHtml(String(info.port))}` : 'выключен'}</em></span>
          </label>
          <span class="local-proxy-status ${info.formDirty ? '' : info.enabled ? 'ok' : ''}">${info.formDirty ? 'не добавлено в черновик' : info.enabled ? 'в черновике' : 'выключен'}</span>
        </div>
        <div class="local-proxy-form">
          <div class="settings-field">
            <label>Слушать адрес</label>
            <input id="localProxy${name}Listen" list="localProxyListenPresets" value="${escapeHtml(info.listen)}" placeholder="127.0.0.1" />
            <small>127.0.0.1 — только роутер, 0.0.0.0 или LAN-IP — доступно из сети.</small>
          </div>
          <div class="settings-field">
            <label>Порт</label>
            <input id="localProxy${name}Port" type="number" min="1" max="65535" value="${escapeHtml(String(info.port))}" />
          </div>
          <label class="settings-check compact ${info.auth ? 'active' : ''}">
            <input id="localProxy${name}Auth" type="checkbox" ${info.auth ? 'checked' : ''} />
            <span><strong>Логин и пароль</strong><em>Обязательно включайте, если прокси слушает LAN.</em></span>
          </label>
          <div class="local-proxy-creds ${info.auth ? '' : 'is-muted'}">
            <div class="settings-field">
              <label>Пользователь</label>
              <input id="localProxy${name}User" value="${escapeHtml(info.user)}" autocomplete="off" />
            </div>
            <div class="settings-field">
              <label>Пароль</label>
              <input id="localProxy${name}Pass" type="password" value="${escapeHtml(info.pass)}" autocomplete="new-password" />
            </div>
          </div>
        </div>
        ${authMissing ? `<div class="settings-warning compact danger"><strong>Открыто в LAN без пароля</strong><span>Такой прокси сможет использовать любое устройство в сети. Включите логин и пароль или оставьте 127.0.0.1.</span></div>` : ''}
      </article>
    `;
  };
  const localProxySection = `
    <section class="panel settings-section">
      <div class="panel-title">
        <div><div class="panel-heading-line"><h2>Локальные прокси Xray</h2><span class="action-scope-badge is-draft">Черновик Xray</span></div><span>SOCKS5 и HTTP-входы для ручной настройки приложений. Они используют те же правила маршрутизации Xray, что и остальная конфигурация.</span></div>
      </div>
      <datalist id="localProxyListenPresets">
        <option value="127.0.0.1">только на роутере</option>
        <option value="0.0.0.0">все интерфейсы</option>
        <option value="192.168.1.1">LAN-адрес роутера</option>
      </datalist>
      <div class="local-proxy-grid">
        ${proxyCard('socks')}
        ${proxyCard('http')}
      </div>
      <div class="settings-warning">
        <strong>Маршрутизация приложений</strong>
        <span>Для SOCKS5 или HTTP нужен отдельный входящий поток Xray. В стандартном профиле RuOpenRay уже есть SOCKS5 на 127.0.0.1:10808; здесь можно включить HTTP, поменять адрес или открыть прокси для LAN.</span>
      </div>
      <div class="toolbar">
        <button class="btn warning ${state.busyAction === 'saveLocalProxyDraft' ? 'is-busy' : ''}" data-action="saveLocalProxyDraft" ${state.busyAction === 'saveLocalProxyDraft' ? 'disabled' : ''}>${state.busyAction === 'saveLocalProxyDraft' ? 'Обновляю...' : 'Обновить черновик Xray'}</button>
        <button class="btn secondary ${state.configTesting ? 'is-busy' : ''}" data-action="test" ${state.configTesting || state.configApplying ? 'disabled' : ''}>${state.configTesting ? 'Проверяю...' : 'Проверить черновик'}</button>
      </div>
    </section>
  `;
  const roStatus = state.readOnlyTokenStatus || {};
  const roEnabled = Boolean(roStatus.enabled);
  const tls = state.tlsSettings || {};
  const tlsActive = typeof tls.active === 'boolean' ? tls.active : Boolean(state.status?.app?.tls);
  const tlsConfigured = typeof tls.enabled === 'boolean' ? tls.enabled : tlsActive;
  const tlsScheme = tls.scheme || state.status?.app?.scheme || (tlsActive ? 'https' : 'http');
  const tlsCertSource = tls.certSource || (tlsConfigured ? 'самоподписанный (авто)' : 'не используется');
  const tlsUciReady = tls.uciAvailable !== false;
  const tlsRestartPending = Boolean(tls.restartRequired);
  const defaultPasswordActive = state.status?.app?.defaultPassword === true;
  const sessions = Array.isArray(state.activeSessions) ? state.activeSessions : [];
  const auditEntries = Array.isArray(state.auditLog) ? state.auditLog : [];
  const securitySection = `
    <div class="settings-bento-grid">
      <section class="panel settings-section">
        <div class="panel-title">
          <div><div class="panel-heading-line"><h2>Пароль панели</h2><span class="action-scope-badge is-live">Применяется сразу</span></div><span>PBKDF2-SHA256. После смены активные сессии будут сброшены.</span></div>
        </div>
        ${defaultPasswordActive ? '<div class="settings-warning compact danger"><strong>Стандартный пароль admin</strong><span>Смените пароль по умолчанию перед постоянной работой в сети.</span></div>' : ''}
        <div class="settings-form">
          <div class="form-row">
            <label>Текущий пароль</label>
            <input id="settingsCurrentPassword" type="password" value="${escapeHtml(state.settingsCurrentPassword)}" autocomplete="current-password" />
          </div>
          <div class="form-row">
            <label>Новый пароль</label>
            <input id="settingsNewPassword" type="password" value="${escapeHtml(state.settingsNewPassword)}" autocomplete="new-password" placeholder="минимум 8 символов" />
          </div>
          <div class="form-row">
            <label>Повторите пароль</label>
            <input id="settingsConfirmPassword" type="password" value="${escapeHtml(state.settingsConfirmPassword)}" autocomplete="new-password" />
          </div>
        </div>
        <div class="toolbar">
          <button class="btn warning" data-action="changePanelPassword" ${state.settingsPasswordSaving ? 'disabled' : ''}>${state.settingsPasswordSaving ? 'Сохраняю...' : 'Сменить пароль'}</button>
        </div>
      </section>

      <section class="panel settings-section">
        <div class="panel-title">
          <div><h2>HTTPS / TLS для веб-панели</h2><span>Шифрование доступа к панели в LAN (самоподписанный ECDSA или сертификат <code>uhttpd</code>).</span></div>
        </div>
        <div class="settings-info-grid">
          <article><span>Протокол</span><strong>${escapeHtml(String(tlsScheme).toUpperCase())}${tlsActive ? ' (TLS)' : ''}</strong></article>
          <article><span>В UCI</span><strong>${tlsConfigured ? 'Включён' : 'Выключен'}</strong></article>
          <article><span>Сертификат</span><strong>${escapeHtml(tlsCertSource)}</strong></article>
        </div>
        ${tlsRestartPending ? '<div class="settings-warning compact"><strong>Требуется перезапуск сервиса</strong><span>Выполните <code>/etc/init.d/ruopenray-ui restart</code> на роутере, чтобы применить новый протокол.</span></div>' : ''}
        <div class="toolbar">
          <button class="btn ${tlsConfigured ? 'secondary' : 'warning'}" data-action="toggleTLSEnabled" ${state.tlsSettingsSaving || !tlsUciReady ? 'disabled' : ''}>${state.tlsSettingsSaving ? 'Сохраняю...' : (tlsConfigured ? 'Отключить HTTPS в UCI' : 'Включить HTTPS в UCI')}</button>
        </div>
      </section>

      <section class="panel settings-section">
        <div class="panel-title">
          <div><h2>Токен мониторинга (read-only)</h2><span>Чтение <code>/api/status</code>, <code>/api/metrics</code> (Prometheus) и <code>/api/health/history</code> без прав администратора.</span></div>
        </div>
        <div class="settings-info-grid">
          <article><span>Статус токена</span><strong>${escapeHtml(roEnabled ? `Активен (${roStatus.prefix || 'rro_...'})` : 'Не создан')}</strong></article>
          <article><span>Prometheus метрики</span><strong><code>GET /api/metrics</code></strong></article>
        </div>
        ${state.readOnlyTokenPlain ? `<div class="form-row">
          <label>Новый read-only токен (показывается один раз)</label>
          <input id="readOnlyTokenValue" type="text" readonly value="${escapeHtml(state.privacyMode ? '••••••••' : state.readOnlyTokenPlain)}" />
        </div>` : ''}
        <div class="toolbar">
          <button class="btn secondary" data-action="generateReadOnlyToken" ${state.readOnlyTokenSaving ? 'disabled' : ''}>${state.readOnlyTokenSaving ? 'Создаю...' : (roEnabled ? 'Перевыпустить токен' : 'Создать read-only токен')}</button>
          ${state.readOnlyTokenPlain ? '<button class="btn secondary" data-action="copyReadOnlyToken">Скопировать токен</button>' : ''}
          ${roEnabled ? `<button class="btn warning" data-action="revokeReadOnlyToken" ${state.readOnlyTokenSaving ? 'disabled' : ''}>Отозвать</button>` : ''}
        </div>
      </section>

      <section class="panel settings-section">
        <div class="panel-title">
          <div><h2>Активные сессии</h2><span>Открытые входы в панель.</span></div>
          <button class="btn secondary compact" data-action="refreshActiveSessions" ${state.activeSessionsLoading ? 'disabled' : ''}>${state.activeSessionsLoading ? 'Обновляю...' : 'Обновить'}</button>
        </div>
        ${sessions.length ? `<div class="session-list">
          ${sessions.map((item) => `<article class="session-row ${item.current ? 'current' : ''}">
            <div>
              <strong>${escapeHtml(state.privacyMode ? 'Скрыто' : item.remoteIp || 'неизвестный IP')}${item.current ? ' <span class="badge ok">Текущая</span>' : ''}${item.remember ? ' <span class="badge">Запомнен</span>' : ''}</strong>
              <small>${escapeHtml(state.privacyMode ? 'Клиент' : item.userAgent || 'браузер / API-клиент')}</small>
            </div>
            <span class="muted">${escapeHtml((item.lastSeen || item.createdAt || '').replace('T', ' ').replace('Z', ''))}</span>
          </article>`).join('')}
        </div>` : '<p class="muted">Список активных сессий пока пуст.</p>'}
        <div class="toolbar">
          <button class="btn secondary" data-action="revokeOtherSessions" ${state.activeSessionsSaving ? 'disabled' : ''}>Завершить остальные сессии</button>
          <button class="btn warning" data-action="revokeAllSessions" ${state.activeSessionsSaving ? 'disabled' : ''}>Выйти везде</button>
        </div>
      </section>
    </div>

    <section class="panel settings-section">
      <div class="panel-title">
        <div><h2>Журнал действий (Audit Log)</h2><span>Последние входы, изменения настроек и переключения failover.</span></div>
        <button class="btn secondary compact" data-action="refreshAuditLog" ${state.auditLogLoading ? 'disabled' : ''}>${state.auditLogLoading ? 'Обновляю...' : 'Обновить'}</button>
      </div>
      ${auditEntries.length ? `<div class="audit-log-table-wrap"><table class="audit-log-table">
        <thead><tr><th>Время (UTC)</th><th>Событие</th><th>IP</th><th>Статус</th><th>Детали</th></tr></thead>
        <tbody>
          ${auditEntries.slice(0, 30).map((entry) => `<tr>
            <td>${escapeHtml(String(entry.at || '').replace('T', ' ').replace('Z', ''))}</td>
            <td><code>${escapeHtml(entry.action || '')}</code></td>
            <td>${escapeHtml(state.privacyMode ? 'Скрыто' : entry.actorIp || entry.remoteIp || 'system')}</td>
            <td><span class="badge ${entry.ok ? 'ok' : 'danger'}">${entry.ok ? 'OK' : 'Ошибка'}</span></td>
            <td>${escapeHtml(state.privacyMode ? '—' : entry.detail || '—')}</td>
          </tr>`).join('')}
        </tbody>
      </table></div>` : '<p class="muted">Записей в журнале действий пока нет.</p>'}
    </section>
  `;
  const interfaceSection = `
    <section class="panel settings-section">
      <div class="panel-title">
        <div><h2>Тема интерфейса</h2><span>Выбор сохраняется в браузере и применяется сразу ко всей панели.</span></div>
      </div>
      <div class="settings-theme-grid" role="radiogroup" aria-label="Тема интерфейса">
        <button type="button" class="settings-theme-card ${state.uiTheme !== 'light' ? 'active' : ''}" data-ui-theme="dark" aria-pressed="${state.uiTheme !== 'light' ? 'true' : 'false'}">
          <span class="theme-preview dark" aria-hidden="true"><i></i><b></b><em></em></span>
          <strong>Темная</strong>
          <small>Текущий ночной вид RuOpenRay.</small>
        </button>
        <button type="button" class="settings-theme-card ${state.uiTheme === 'light' ? 'active' : ''}" data-ui-theme="light" aria-pressed="${state.uiTheme === 'light' ? 'true' : 'false'}">
          <span class="theme-preview light" aria-hidden="true"><i></i><b></b><em></em></span>
          <strong>Светлая</strong>
          <small>Более читаемая днем и на ярких экранах.</small>
        </button>
      </div>
    </section>
  `;
  const appInfo = state.status?.app || {};
  const appRelease = state.appRelease || {};
  const appHasUpdate = Boolean(appRelease.update && appRelease.assetUrl);
  const appUpdateTitle = state.appUpdate?.state === 'pending' ? 'Проверяю обновление'
    : state.appUpdate?.state === 'verification_required' ? 'Требуется проверка'
      : ['rolled_back', 'interrupted_rollback'].includes(state.appUpdate?.state) ? 'Выполнен откат'
      : state.appUpdate?.state === 'healthy' || state.appUpdate?.ok && !state.appUpdate?.state ? 'Готово' : 'Ошибка';
  const appVersion = appInfo.version || 'dev';
  const appTarget = appRelease.tag || 'не загружен';
  const appAsset = appRelease.asset || appInfo.asset || '';
  const appAssetSize = Number(appRelease.assetSize || 0);
  const currentAppSize = Number(storageItem('appBinary').size || 0);
  const appAssetSizeText = appAssetSize >= 1024 * 1024
    ? byteSize(appAssetSize)
    : currentAppSize > 0
      ? byteSize(currentAppSize)
      : 'неизвестно';
  const appAssetSizeHint = appAssetSize >= 1024 * 1024
    ? 'файл обновления'
    : currentAppSize > 0
      ? 'установленная версия'
      : '';
  const appUpdateSection = `
    <section class="panel settings-section settings-update-section">
      <div class="panel-title">
        <div><h2>Обновление RuOpenRay UI</h2><span>Обновление бинарника панели из релизов GitHub с учетом архитектуры роутера.</span></div>
        <div class="split-actions">
          <button class="btn secondary ${state.appReleaseChecking ? 'is-busy' : ''}" data-action="checkAppUpdate" ${state.appReleaseChecking || state.appUpdating ? 'disabled' : ''}>${state.appReleaseChecking ? 'Проверяю...' : 'Проверить обновления'}</button>
          <button class="btn warning" data-action="updateApp" data-busy-inline="0" ${state.appUpdating || !appHasUpdate ? 'disabled' : ''}>${appHasUpdate ? 'Обновить панель' : 'Нет обновления'}</button>
        </div>
      </div>
      <div class="settings-info-grid">
        <article><span>Установлено</span><strong>${escapeHtml(appVersion)}</strong></article>
        <article><span>Последний релиз</span><strong>${escapeHtml(appTarget)}</strong></article>
        <article><span>Архитектура</span><strong>${escapeHtml(appAsset || 'не определена')}</strong></article>
        <article><span>Размер панели</span><strong>${escapeHtml(appAssetSizeText)}</strong><small>${escapeHtml(appAssetSizeHint)}</small></article>
      </div>
      ${appRelease.reason ? `<p class="muted">${escapeHtml(appRelease.reason)}</p>` : ''}
      <div class="settings-maintenance">
        <div class="settings-field">
          <label>Канал обновлений</label>
          <select id="appChannel" ${state.appUpdating || state.appReleaseChecking ? 'disabled' : ''}>
            <option value="stable" ${state.appChannel !== 'test' ? 'selected' : ''}>Stable — стабильные релизы</option>
            <option value="test" ${state.appChannel === 'test' ? 'selected' : ''}>Test — включая предварительные релизы</option>
          </select>
        </div>
        <label class="settings-check compact ${state.appBackup ? 'active' : ''}">
          <input id="appBackup" type="checkbox" ${state.appBackup ? 'checked' : ''} />
          <span><strong>Хранить резервную копию после обновления</strong><em>Временная копия создаётся всегда; опция сохраняет её после успешного старта.</em></span>
        </label>
      </div>
      ${state.appUpdate ? `<div class="core-result">
        <strong>${appUpdateTitle}</strong>
        <span>${escapeHtml(state.appUpdate.stdout || state.appUpdate.stderr || '')}</span>
      </div>` : ''}
      ${state.appReloadRequired ? '<p>Чтобы загрузить новый интерфейс, сохраните изменения в формах и перезагрузите страницу.</p><button class="btn secondary" data-action="reloadUpdatedApp">Перезагрузить интерфейс</button>' : ''}
    </section>
  `;
  const enabledLogCount = [state.loggingAccessLog, state.loggingErrorLog, state.loggingDnsLog].filter(Boolean).length;
  const loggingLevelLabel = logLevels.find(([value]) => value === state.loggingLevel)?.[1] || 'Предупреждения';
  const enabledLocalProxyCount = ['socks', 'http'].map(localProxyInfo).filter((item) => item.enabled).length;
  const overviewCard = ({ view, eyebrow, title, value, hint, tone = '' }) => `
    <button type="button" class="settings-overview-card ${tone}" data-settings-view="${view}">
      <span class="settings-overview-card-copy">
        <em>${escapeHtml(eyebrow)}</em>
        <strong>${escapeHtml(title)}</strong>
        <small>${escapeHtml(hint)}</small>
      </span>
      <span class="settings-overview-card-state">
        <b>${escapeHtml(value)}</b>
        <i aria-hidden="true">→</i>
      </span>
    </button>
  `;
  const overviewSection = `
    <section class="panel settings-section settings-overview-section">
      <div class="panel-title">
        <div><h2>Основные настройки</h2><span>То, что обычно меняют вручную. Текущие значения видны без перехода в раздел.</span></div>
      </div>
      <div class="settings-overview-grid">
        ${overviewCard({
          view: 'interface',
          eyebrow: 'Интерфейс',
          title: 'Внешний вид',
          value: state.uiTheme === 'light' ? 'Светлая тема' : 'Темная тема',
          hint: 'Выберите оформление панели для этого браузера.'
        })}
        ${overviewCard({
          view: 'security',
          eyebrow: 'Безопасность',
          title: 'Доступ к панели',
          value: defaultPasswordActive ? 'Пароль по умолчанию' : 'Пароль установлен',
          hint: defaultPasswordActive ? 'Смените стандартный пароль admin на уникальный.' : 'Смените пароль, управляйте сессиями и журналом действий.',
          tone: defaultPasswordActive ? 'danger' : ''
        })}
        ${overviewCard({
          view: 'updates',
          eyebrow: 'RuOpenRay UI',
          title: 'Обновления',
          value: appHasUpdate ? `${appVersion} → ${appTarget}` : appVersion,
          hint: appHasUpdate ? 'Доступна новая версия панели.' : 'Проверьте наличие новой версии.',
          tone: appHasUpdate ? 'attention' : ''
        })}
      </div>
    </section>

    <section class="panel settings-section settings-overview-section">
      <div class="panel-title">
        <div><h2>Xray и роутер</h2><span>Параметры обслуживания, отказоустойчивости и локальных прокси.</span></div>
      </div>
      <div class="settings-overview-grid is-two-col">
        ${overviewCard({
          view: 'logging',
          eyebrow: 'Диагностика',
          title: 'Журнал Xray',
          value: `${loggingLevelLabel} · ${enabledLogCount}/3`,
          hint: 'Уровень, виды журналов, запись в RAM и ротация.',
          tone: state.loggingLevel === 'debug' ? 'attention' : ''
        })}
        ${overviewCard({
          view: 'local-proxy',
          eyebrow: 'Приложения',
          title: 'Локальные прокси',
          value: enabledLocalProxyCount ? `${enabledLocalProxyCount} включено` : 'Выключены',
          hint: 'SOCKS5 и HTTP для приложений на роутере или в LAN.'
        })}
        ${overviewCard({
          view: 'storage',
          eyebrow: 'Роутер',
          title: 'Хранилище и бэкапы',
          value: storageFree ? `${byteSize(storageFree)} свободно` : 'Нет данных',
          hint: storagePressure ? 'Мало места — требуется очистка.' : 'Память overlay, очистка, портативный JSON и ZIP.',
          tone: storagePressure ? 'danger' : ''
        })}
        ${overviewCard({
          view: 'service',
          eyebrow: 'Надёжность',
          title: 'Сервис, Failover и алерты',
          value: `${state.failoverSettings?.enabled || state.status?.failover?.enabled ? 'Failover вкл' : 'Failover выкл'}${state.notifySettings?.enabled ? ' · Алерты вкл' : ''}`,
          hint: 'Задержки старта, зеркало GitHub, watchdog и Telegram/ntfy.'
        })}
      </div>
    </section>
  `;
  const serviceSection = `
    <section class="panel settings-section">
      <div class="panel-title">
        <div><div class="panel-heading-line"><h2>Сервис и пути</h2><span class="action-scope-badge is-live">Применяется сразу</span></div><span>Задержки старта, лимиты памяти панели и зеркало загрузки релизов.</span></div>
        <button class="btn warning ${state.serviceSettingsSaving ? 'is-busy' : ''}" data-action="saveServiceSettings" ${state.serviceSettingsSaving ? 'disabled' : ''}>${state.serviceSettingsSaving ? 'Сохраняю...' : 'Сохранить сервис'}</button>
      </div>
      <div class="settings-env-strip">
        <span>Конфиг: <code>${escapeHtml(state.status?.config?.path || 'не определена')}</code></span>
        <span>Ядро: <strong>${escapeHtml(state.status?.core?.version || 'не найдена')}</strong></span>
        <span>Правил: <strong>${escapeHtml(state.status?.config?.routingRules ?? 0)}</strong></span>
      </div>
      <div class="settings-maintenance is-three-col">
        <div class="settings-field">
          <label>Задержка старта панели, сек</label>
          <input id="serviceStartupDelaySec" type="number" min="0" max="180" value="${escapeHtml(state.serviceStartupDelaySec)}" />
          <small>После перезагрузки роутера, пока поднимается сеть и storage.</small>
        </div>
        <div class="settings-field">
          <label>Пауза перед перезапуском Xray, сек</label>
          <input id="serviceApplyDelaySec" type="number" min="0" max="60" value="${escapeHtml(state.serviceApplyDelaySec)}" />
          <small>Дает firewall/WAN/DNS прийти в порядок перед start/restart.</small>
        </div>
        <div class="settings-field">
          <label>Лимит памяти панели (GOMEMLIMIT)</label>
          <input id="serviceGoMemLimit" value="${escapeHtml(state.serviceGoMemLimit)}" placeholder="48MiB" />
          <small>Для 256 MB RAM обычно достаточно 32–48MiB.</small>
        </div>
        <div class="settings-field">
          <label>Агрессивность GC (GOGC)</label>
          <input id="serviceGoGC" type="number" min="20" max="200" value="${escapeHtml(state.serviceGoGC)}" />
          <small>Ниже значение — меньше RAM, чуть больше CPU. По умолчанию: 60.</small>
        </div>
        <div class="settings-field">
          <label>Загрузка ядра и geo-файлов</label>
          <select id="serviceDownloadMirror">
            <option value="direct" ${state.serviceDownloadMirror !== 'custom' ? 'selected' : ''}>Напрямую</option>
            <option value="custom" ${state.serviceDownloadMirror === 'custom' ? 'selected' : ''}>Через зеркало</option>
          </select>
          <small>Для роутеров, у которых GitHub скачивается нестабильно.</small>
        </div>
        <div class="settings-field">
          <label>Префикс зеркала</label>
          <input id="serviceMirrorPrefix" value="${escapeHtml(state.serviceMirrorPrefix)}" ${state.serviceDownloadMirror === 'custom' ? '' : 'disabled'} placeholder="https://gh-proxy.example/?url={url}" />
          <small>Поддерживается {url}; иначе исходная ссылка добавится в конец.</small>
        </div>
      </div>
    </section>

    ${(() => {
      const fo = {
        enabled: false,
        intervalSec: 60,
        failThreshold: 3,
        cooldownSec: 300,
        targetTag: '',
        notifyLowDiskPct: 10,
        ...(state.failoverSettings || {}),
        ...(state.failoverDraft || {})
      };
      const foRt = state.status?.failover || state.failoverRuntime || {};
      const nt = {
        enabled: false,
        provider: 'telegram',
        telegramChatId: '',
        telegramBotToken: '',
        ntfyUrl: 'https://ntfy.sh',
        ntfyTopic: '',
        webhookUrl: '',
        webhookToken: '',
        events: { failover: true, degraded: true, lowDisk: true, subscriptionError: true },
        ...(state.notifySettings || {}),
        ...(state.notifyDraft || {}),
        events: {
          failover: true,
          degraded: true,
          lowDisk: true,
          subscriptionError: true,
          ...(state.notifySettings?.events || {}),
          ...(state.notifyDraft?.events || {})
        }
      };
      const ntSaved = state.notifySettings || {};
      return `
    <div class="settings-bento-grid">
      <section class="panel settings-section">
        <div class="panel-title">
          <div><h2>Автопереключение туннеля (Failover Watchdog)</h2><span>${fo.groups?.length ? 'Независимых групп · ' + fo.groups.length : 'Проверка активного узла подписки и переключение на резерв при серии отказов.'}</span></div>
        </div>
        <div class="settings-info-grid">
          <article><span>Состояние</span><strong>${fo.enabled ? 'Включён' : 'Выключен'}</strong></article>
          <article><span>Переключений</span><strong>${escapeHtml(foRt.switchesTotal ?? 0)}</strong></article>
          <article><span>Ошибок подряд</span><strong>${escapeHtml(foRt.consecutiveFails ?? 0)}</strong></article>
          <article><span>Последнее</span><strong>${escapeHtml(foRt.lastSwitchAt ? String(foRt.lastSwitchAt).replace('T', ' ').replace('Z', '') : 'не было')}</strong></article>
        </div>
        ${foRt.lastError ? `<div class="settings-warning compact"><strong>Последняя диагностика watchdog</strong><span>${escapeHtml(state.privacyMode ? 'Ошибка проверки VPN' : foRt.lastError)}</span></div>` : ''}
        <div class="settings-maintenance">
          <label class="settings-check compact wide ${fo.enabled ? 'active' : ''}">
            <input id="failoverEnabled" type="checkbox" ${fo.enabled ? 'checked' : ''} />
            <span><strong>Включить Failover Watchdog</strong><em>Фоновый контроль активного туннеля.</em></span>
          </label>
          <div class="settings-field">
            <label>Интервал проверки, сек (30–3600)</label>
            <input id="failoverIntervalSec" type="number" min="30" max="3600" value="${escapeHtml(fo.intervalSec)}" />
          </div>
          <div class="settings-field">
            <label>${fo.groups?.some(group => group.detectInstability) ? 'Порог отказов' : 'Порог отказов подряд'} (2–10)</label>
            <input id="failoverFailThreshold" type="number" min="2" max="10" value="${escapeHtml(fo.failThreshold)}" />
          </div>
          ${fo.groups?.length ? '' : `<div class="settings-field">
            <label>Пауза переключений, сек</label>
            <input id="failoverCooldownSec" type="number" min="60" max="86400" value="${escapeHtml(fo.cooldownSec)}" />
          </div>
          <div class="settings-field">
            <label>Тег подписки (пусто — авто)</label>
            <input id="failoverTargetTag" value="${escapeHtml(fo.targetTag || '')}" placeholder="proxy" />
          </div>`}
          <div class="settings-field wide">
            <label>Алерт о малом месте на диске, % (0 — выкл.)</label>
            <input id="failoverNotifyLowDiskPct" type="number" min="0" max="50" value="${escapeHtml(fo.notifyLowDiskPct)}" />
          </div>
        </div>
        ${groupControls(state, fo, foRt, escapeHtml)}
        <div class="toolbar">
          <button class="btn warning ${state.failoverSaving ? 'is-busy' : ''}" data-action="saveFailoverSettings" ${state.failoverSaving ? 'disabled' : ''}>${state.failoverSaving ? 'Сохраняю...' : 'Сохранить Failover'}</button>
        </div>
      </section>

      <section class="panel settings-section">
        <div class="panel-title">
          <div><h2>Уведомления и алерты</h2><span>Оповещения о failover, деградации, подписках и диске. Секреты шифруются на диске.</span></div>
        </div>
        <div class="settings-maintenance">
          <label class="settings-check compact wide ${nt.enabled ? 'active' : ''}">
            <input id="notifyEnabled" type="checkbox" ${nt.enabled ? 'checked' : ''} />
            <span><strong>Включить внешние уведомления</strong><em>Не чаще 1 раза в 10 минут на одно событие.</em></span>
          </label>
          <div class="settings-field wide">
            <label>Канал доставки</label>
            <select id="notifyProvider">
              <option value="telegram" ${nt.provider === 'telegram' ? 'selected' : ''}>Telegram Bot</option>
              <option value="ntfy" ${nt.provider === 'ntfy' ? 'selected' : ''}>ntfy</option>
              <option value="webhook" ${nt.provider === 'webhook' ? 'selected' : ''}>Generic Webhook (JSON)</option>
            </select>
          </div>
          ${nt.provider === 'telegram' ? `
            <div class="settings-field">
              <label>Telegram Chat ID</label>
              <input id="notifyTelegramChatId" value="${escapeHtml(nt.telegramChatId || '')}" placeholder="-1001234567890" />
            </div>
            <div class="settings-field">
              <label>Telegram Bot Token</label>
              <input id="notifyTelegramBotToken" type="password" value="${escapeHtml(nt.telegramBotToken || '')}" placeholder="${ntSaved.hasTelegramToken ? 'Токен сохранён (оставьте пустым чтобы не менять)' : '123456:ABC...'}" autocomplete="new-password" />
            </div>
          ` : nt.provider === 'ntfy' ? `
            <div class="settings-field">
              <label>ntfy URL</label>
              <input id="notifyNtfyUrl" value="${escapeHtml(nt.ntfyUrl || 'https://ntfy.sh')}" placeholder="https://ntfy.sh" />
            </div>
            <div class="settings-field">
              <label>ntfy Topic</label>
              <input id="notifyNtfyTopic" value="${escapeHtml(nt.ntfyTopic || '')}" placeholder="my-router-alerts" />
            </div>
            <div class="settings-field wide">
              <label>Bearer-токен (опционально)</label>
              <input id="notifyWebhookToken" type="password" value="${escapeHtml(nt.webhookToken || '')}" placeholder="${ntSaved.hasWebhookToken ? 'Токен сохранён' : 'опционально'}" autocomplete="new-password" />
            </div>
          ` : `
            <div class="settings-field">
              <label>Webhook URL</label>
              <input id="notifyWebhookUrl" value="${escapeHtml(nt.webhookUrl || '')}" placeholder="https://hooks.example.com/ruopenray" />
            </div>
            <div class="settings-field">
              <label>Bearer-токен (опционально)</label>
              <input id="notifyWebhookToken" type="password" value="${escapeHtml(nt.webhookToken || '')}" placeholder="${ntSaved.hasWebhookToken ? 'Токен сохранён' : 'опционально'}" autocomplete="new-password" />
            </div>
          `}
          <div class="settings-events-grid wide">
            <label class="settings-check compact ${nt.events.failover ? 'active' : ''}">
              <input id="notifyEventFailover" type="checkbox" ${nt.events.failover ? 'checked' : ''} />
              <span><strong>Автопереключение (Failover)</strong></span>
            </label>
            <label class="settings-check compact ${nt.events.degraded ? 'active' : ''}">
              <input id="notifyEventDegraded" type="checkbox" ${nt.events.degraded ? 'checked' : ''} />
              <span><strong>Деградация туннеля</strong></span>
            </label>
            <label class="settings-check compact ${nt.events.lowDisk ? 'active' : ''}">
              <input id="notifyEventLowDisk" type="checkbox" ${nt.events.lowDisk ? 'checked' : ''} />
              <span><strong>Мало места на диске</strong></span>
            </label>
            <label class="settings-check compact ${nt.events.subscriptionError ? 'active' : ''}">
              <input id="notifyEventSubscriptionError" type="checkbox" ${nt.events.subscriptionError ? 'checked' : ''} />
              <span><strong>Ошибки подписок</strong></span>
            </label>
          </div>
        </div>
        <div class="toolbar">
          <button class="btn warning ${state.notifySaving ? 'is-busy' : ''}" data-action="saveNotifySettings" ${state.notifySaving ? 'disabled' : ''}>${state.notifySaving ? 'Сохраняю...' : 'Сохранить уведомления'}</button>
          <button class="btn secondary ${state.notifyTesting ? 'is-busy' : ''}" data-action="testNotification" ${state.notifyTesting ? 'disabled' : ''}>${state.notifyTesting ? 'Отправляю...' : 'Отправить тест'}</button>
        </div>
        ${state.notifyTestResult ? `<p class="settings-warning compact ${state.notifyTestResult.ok ? 'ok' : 'danger'}">${escapeHtml(state.notifyTestResult.ok ? `Тестовое сообщение отправлено (${state.notifyTestResult.provider || nt.provider})` : state.notifyTestResult.error || 'Не удалось отправить тест')}</p>` : ''}
      </section>
    </div>
      `;
    })()}
    ${networkTuningPanelView({ state, escapeHtml })}
  `;
  const storageSection = `
    <section class="panel settings-section">
      <div class="panel-title">
        <div><h2>Память роутера</h2><span>Сводка по overlay и безопасная очистка для маленького NAND.</span></div>
        <button class="btn secondary compact ${state.storageCleaning === 'refresh' ? 'is-busy' : ''}" data-action="refreshStorageReport" ${state.storageCleaning ? 'disabled' : ''}>${state.storageCleaning === 'refresh' ? 'Обновляю...' : 'Обновить'}</button>
      </div>
      <div class="settings-info-grid">
        <article><span>Свободно</span><strong>${escapeHtml(storageFree ? byteSize(storageFree) : 'неизвестно')}</strong><small>${escapeHtml(storageDisk.path || storageDisk.label || 'overlay')}</small></article>
        <article><span>Занято</span><strong>${escapeHtml(storageUsedPercent ? `${storageUsedPercent}%` : 'неизвестно')}</strong><small>${escapeHtml(storageDisk.total ? `из ${byteSize(storageDisk.total)}` : '')}</small></article>
        <article><span>Резервные копии</span><strong>${escapeHtml(byteSize(storageSize('backups')))}</strong><small>${escapeHtml(`${storageCount('backups')} файлов`)}</small></article>
        <article><span>DAT-файлы</span><strong>${escapeHtml(byteSize(storageSize('geoBase') + storageSize('geoExtra')))}</strong><small>${escapeHtml(`${storageCount('geoBase') + storageCount('geoExtra')} файлов`)}</small></article>
      </div>
      ${storagePressure ? `<div class="settings-warning danger">
        <strong>Мало свободного места</strong>
        <span>Сначала очистите резервные копии и кэш пакетов. Стандартные geoip.dat/geosite.dat удаляйте только если понимаете, какие правила их используют.</span>
      </div>` : ''}
      <div class="toolbar">
        <button class="btn warning ${state.storageCleaning === 'backups' ? 'is-busy' : ''}" data-action="cleanupStorageBackups" ${state.storageCleaning ? 'disabled' : ''}>${state.storageCleaning === 'backups' ? 'Очищаю...' : 'Очистить резервные копии'}</button>
        <button class="btn secondary ${state.storageCleaning === 'package-cache' ? 'is-busy' : ''}" data-action="cleanupPackageCache" ${state.storageCleaning ? 'disabled' : ''}>${state.storageCleaning === 'package-cache' ? 'Очищаю...' : 'Очистить кэш пакетов'}</button>
        <button class="btn secondary ${state.storageCleaning === 'unused-dat' ? 'is-busy' : ''}" data-action="cleanupUnusedDat" ${state.storageCleaning || !unusedDat.length ? 'disabled' : ''}>${state.storageCleaning === 'unused-dat' ? 'Удаляю...' : 'Удалить неиспользуемые DAT'}</button>
      </div>
      ${state.storageLastCleanup ? `<div class="core-result">
        <strong>${state.storageLastCleanup.ok ? 'Готово' : 'Есть ошибки'}</strong>
        <span>Удалено файлов: ${escapeHtml(state.storageLastCleanup.deleted ?? 0)} · размер удаленного: ${escapeHtml(byteSize(cleanupRemovedBytes))}</span>
        <span>${cleanupFreeKnown
          ? `Свободное место: было ${escapeHtml(byteSize(cleanupFreeBefore))} → стало ${escapeHtml(byteSize(cleanupFreeAfter))} (${escapeHtml(cleanupDeltaText)})`
          : 'Реальную дельту свободного места не удалось получить через df.'}</span>
        <small>На overlay размер удаленных файлов может отличаться от фактического прироста свободного места.</small>
      </div>` : ''}
      <details class="settings-advanced-details" data-details-key="settings-storage-breakdown">
        <summary>
          <span><strong>Что занимает место</strong><em>Пути и размер резервных копий, DAT-файлов, логов и кэша</em></span>
          <b>${escapeHtml(`${storageRows.length} категорий`)}</b>
        </summary>
        <div class="settings-advanced-body">
          <div class="settings-maintenance storage-maintenance-list">
            ${storageRows.map(([key, label, path, hint]) => `
              <article class="settings-storage-row">
                <div>
                  <strong>${escapeHtml(label)}</strong>
                  <span>${escapeHtml(hint)}</span>
                  ${path ? `<small>${escapeHtml(path)}</small>` : ''}
                </div>
                <b>${escapeHtml(byteSize(storageSize(key)))}</b>
              </article>
            `).join('')}
          </div>
          <div class="settings-warning">
            <strong>Неиспользуемые DAT</strong>
            <span>${unusedDat.length
              ? escapeHtml(`${unusedDat.length} дополнительных файлов не найдены в активных ext-правилах: ${unusedDat.slice(0, 4).map((item) => item.name).join(', ')}${unusedDat.length > 4 ? '...' : ''}`)
              : 'Дополнительных DAT без ссылок в текущей конфигурации не найдено.'}</span>
          </div>
        </div>
      </details>
    </section>

    <div class="settings-bento-grid">
      <section class="panel settings-section">
        <div class="panel-title">
          <div><h2>Портативный перенос и бэкап (JSON)</h2><span>Перенос конфигурации, профилей, маршрутов, подписок, failover и алертов между роутерами прямо из браузера.</span></div>
        </div>
        <div class="settings-maintenance">
          <label class="settings-check compact wide ${state.portableIncludeSecrets ? 'active' : ''}">
            <input id="portableIncludeSecrets" type="checkbox" ${state.portableIncludeSecrets ? 'checked' : ''} />
            <span><strong>Включить подключения и секреты</strong><em>Добавляет Xray-конфиг, профили, подписки и ключи интеграций.</em></span>
          </label>
        </div>
        <div class="split-actions">
          <a class="btn primary" href="/api/backup/portable?includeSecrets=${state.portableIncludeSecrets ? '1' : '0'}" download>Скачать портативный JSON</a>
        </div>
        <div class="settings-maintenance">
          <div class="settings-field wide">
            <label>Восстановление из JSON-пакета (с предпросмотром diff)</label>
            <input id="portableBundleFile" type="file" accept=".json,application/json" />
            ${state.portableBundleFileName ? `<small>Выбран файл: ${escapeHtml(state.portableBundleFileName)}</small>` : '<small>Выберите файл ruopenray-portable-*.json.</small>'}
          </div>
        </div>
        <div class="toolbar">
          <button class="btn secondary ${state.portablePreviewing ? 'is-busy' : ''}" data-action="previewPortableBundle" ${state.portablePreviewing || !state.portableBundleText ? 'disabled' : ''}>${state.portablePreviewing ? 'Анализирую...' : 'Проверить и показать diff'}</button>
        </div>
        ${state.portablePreview ? (() => {
          const prev = state.portablePreview;
          const selected = Array.isArray(state.portableComponents) ? state.portableComponents : [];
          const comps = Array.isArray(prev.components) ? prev.components : [];
          const configBlocked = selected.includes('config') && prev.configValid === false;
          return `<div class="portable-diff-box">
            <div class="settings-info-grid">
              <article><span>Версия пакета</span><strong>${escapeHtml(prev.version || '—')}</strong></article>
              <article><span>Создан</span><strong>${escapeHtml(String(prev.createdAt || '').replace('T', ' ').replace('Z', ''))}</strong></article>
              <article><span>Проверка Xray</span><strong>${prev.configValid ? 'OK' : 'Ошибка'}</strong></article>
              <article><span>Секреты</span><strong>${prev.includeSecrets ? 'Включены' : 'Скрыты'}</strong></article>
            </div>
            ${Array.isArray(prev.warnings) && prev.warnings.length ? prev.warnings.map((w) => `<div class="settings-warning compact"><span>${escapeHtml(w)}</span></div>`).join('') : ''}
            <div class="portable-diff-list">
              ${comps.map((item) => `<label class="settings-check compact ${selected.includes(item.key) ? 'active' : ''}">
                <input type="checkbox" data-portable-component="${escapeHtml(item.key)}" ${selected.includes(item.key) ? 'checked' : ''} ${item.present ? '' : 'disabled'} />
                <span><strong>${escapeHtml(item.label)}</strong><em>${escapeHtml(item.detail || '')}</em></span>
              </label>`).join('')}
            </div>
            <div class="toolbar">
              <button class="btn warning ${state.portableRestoring ? 'is-busy' : ''}" data-action="restorePortableBundle" ${state.portableRestoring || configBlocked || !selected.length ? 'disabled' : ''}>${state.portableRestoring ? 'Восстанавливаю...' : 'Восстановить выбранное'}</button>
            </div>
          </div>`;
        })() : ''}
        ${state.portableRestoreResult ? `<p class="settings-warning compact ${state.portableRestoreResult.ok ? 'ok' : 'danger'}">${escapeHtml(state.portableRestoreResult.ok ? 'Портативный бэкап успешно восстановлен.' : state.portableRestoreResult.error || 'Не удалось восстановить пакет')}</p>` : ''}
      </section>

      <section class="panel settings-section">
        <div class="panel-title"><div><h2>Полная резервная копия (ZIP)</h2><span>Локальный архив на роутере: Xray, профили, LAN DNS и AdGuard.</span></div></div>
        <p class="muted">Архив содержит секреты и SHA-256 каждого файла. Журналы и временные проверки не включаются.</p>
        <div class="split-actions">
          <button class="btn primary" data-action="createFullBackup" ${state.busyAction ? 'disabled' : ''}>Создать полную копию</button>
          <button class="btn secondary" data-action="checkFullBackup" ${state.busyAction || !state.fullBackupPath ? 'disabled' : ''}>Проверить архив</button>
          ${state.fullBackupPath ? `<a class="btn secondary" href="/api/backup/full/download?path=${encodeURIComponent(state.fullBackupPath)}" download>Скачать ZIP</a>` : ''}
        </div>
        <label class="field"><span>ZIP на роутере</span><input id="fullBackupPath" value="${escapeHtml(state.fullBackupPath || '')}" placeholder="${escapeHtml(storageItem('backups').path || '/etc/ruopenray-ui/backups')}/ruopenray-full-….zip"></label>
        ${state.fullBackupResult ? `<p class="settings-warning ${state.fullBackupResult.ok ? 'ok' : ''}">${escapeHtml(state.fullBackupResult.ok ? `Архив проверен: ${state.fullBackupResult.files?.length || 0} файлов · ${state.fullBackupResult.version || ''}` : state.fullBackupResult.error || 'Архив не прошёл проверку')}</p>` : ''}
        <p class="muted">Восстановление выполняется при остановленных Xray и AdGuard через API восстановления.</p>
      </section>
    </div>
  `;
  const visibleSection = settingsView === 'overview'
    ? overviewSection
    : settingsView === 'security'
    ? securitySection
    : settingsView === 'interface'
      ? interfaceSection
    : settingsView === 'updates'
      ? appUpdateSection
    : settingsView === 'storage'
      ? storageSection
    : settingsView === 'service'
      ? serviceSection
    : settingsView === 'local-proxy'
      ? localProxySection
      : loggingSections;
  return `
    <div class="settings-subnav-groups" role="tablist" aria-label="Разделы настроек">
      ${settingsGroups.map((group) => `
        <div class="settings-subnav-group" role="presentation">
          <span>${escapeHtml(group.label)}</span>
          <div class="settings-subnav" role="presentation">
            ${group.tabs.map(([value, label]) => `<button type="button" role="tab" aria-selected="${settingsView === value ? 'true' : 'false'}" class="${settingsView === value ? 'active' : ''}" data-settings-view="${value}">${label}</button>`).join('')}
          </div>
        </div>
      `).join('')}
    </div>

    ${visibleSection}
  `;
}


  return { settingsPanel };
}
