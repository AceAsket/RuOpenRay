import { countryPickerView } from './server-location-view.js';
import { modalNoticeView } from './notice-view.js';
import { browserFingerprintOptions, fragmentPresets, parseServerEditJson, serverEditFields, serverFragmentCompatibility } from './server-edit-model.js';
import { countryFlagMarkup, countryNames, serverLocation } from './server-location.js';
import { fragmentOutboundDetail, isFragmentOutboundTag, serviceOutboundLabel } from './outbound-tags.js';
import { proxyDisplayName } from './proxy-label.js';
import { humanServerValidationReason, serverValidationIssue } from './server-validation-state.js';
import { byteSize } from './formatters.js';
import { warpPanelView } from './warp-view.js';

export function createServersView(deps) {
  const {
    activeProxyTag,
    checkForTag,
    configOutbounds,
    escapeHtml,
    isSystemOutbound,
    operationProgressView,
    outboundAddress,
    outboundTransport,
    outboundUsage,
    proxyOutbounds,
    proxyRuleStrategyStats,
    routingBalancersPanel,
    serverCheckButton,
    serverLocationChip,
    serverMetaChips,
    serverStats,
    serverTrafficView,
    state,
    stat,
  } = deps;

function serverActionButton({ label, icon, tone = 'secondary', attrs = '', busy = false, disabled = false }) {
  const icons = {
    check: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M20 12a8 8 0 1 1-2.34-5.66"/><path d="M20 4v5h-5"/></svg>',
    edit: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 20h9"/><path d="m16.5 3.5 4 4L8 20l-5 1 1-5Z"/></svg>',
    connect: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M5 12h14"/><path d="m13 6 6 6-6 6"/></svg>',
    active: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M20 6 9 17l-5-5"/></svg>',
    delete: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M3 6h18"/><path d="M8 6V4h8v2"/><path d="m19 6-1 14H6L5 6"/><path d="M10 11v5"/><path d="M14 11v5"/></svg>',
    search: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="m21 21-4.35-4.35"/><circle cx="11" cy="11" r="7"/></svg>',
    refresh: '<svg width="20" height="20" viewBox="0 0 24 24" aria-hidden="true" focusable="false"><path d="M3 12a9 9 0 0 1 15.36-6.36L21 8M21 3v5h-5"/><path d="M21 12a9 9 0 0 1-15.36 6.36L3 16M3 21v-5h5"/></svg>',
    stop: '<svg viewBox="0 0 24 24" aria-hidden="true"><rect x="7" y="7" width="10" height="10" rx="2"/></svg>',
  };
  const safeLabel = escapeHtml(label);
  return `<button type="button" class="server-action-icon ${tone} ${busy ? 'is-busy' : ''}" ${attrs} data-busy-label-inline="0" ${disabled ? 'disabled' : ''} title="${safeLabel}" aria-label="${safeLabel}">
    ${icons[icon] || ''}
  </button>`;
}

function serverActionState(label) {
  const safeLabel = escapeHtml(label);
  return `<span class="server-action-icon active" title="${safeLabel}" aria-label="${safeLabel}" role="status">
    <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M20 6 9 17l-5-5"/></svg>
  </span>`;
}

function serverDisplayName(outbound) {
  if (state.privacyMode) return 'Сервер';
  const tag = String(outbound?.tag || '').trim();
  const configured = String(state.serverMeta?.[tag]?.label || '').trim();
  if (configured) return proxyDisplayName(configured);
  const address = String(outboundAddress(outbound) || '').trim();
  const host = address.replace(/^\[/, '').split(']')[0].split(':')[0];
  const firstLabel = host.includes('.') ? host.split('.')[0] : '';
  if (firstLabel && !/^\d+$/.test(firstLabel)) {
    return firstLabel
      .split(/[-_]+/)
      .filter(Boolean)
      .map((part) => part.charAt(0).toUpperCase() + part.slice(1))
      .join(' ');
  }
  return tag ? proxyDisplayName(tag) : 'Сервер';
}

function subscriptionCandidateStatus(check, checking = false) {
  if (checking) return '<span class="server-chip warn subscription-check-status"><i></i>проверяю</span>';
  if (!check) return '<span class="server-chip warn subscription-check-status"><i></i>не проверен</span>';
  const tcpOnly = check.method === 'endpoint';
  const latency = Number(check.latencyMs || (tcpOnly ? check.endpointLatencyMs : check.httpLatencyMs) || 0);
  const failure = ({
    dns: 'Ошибка DNS', tls: 'Ошибка TLS', auth: 'Ошибка авторизации', timeout: 'Таймаут туннеля',
    connect: 'Нет соединения', http: 'Ошибка проверочного сайта', core: 'Ошибка Xray', mixed: 'Ошибки проверки'
  })[check.errorCode] || 'Туннель не подтверждён';
  const label = check.ok
    ? `${tcpOnly ? 'TCP открыт' : 'Туннель доступен'}${latency > 0 ? ` · ${latency} мс` : ''}`
    : tcpOnly ? 'TCP не подтверждён' : failure;
  const tcp = !tcpOnly && typeof check.endpointOk === 'boolean'
    ? (check.endpointOk ? 'TCP открыт' : 'TCP не подтверждён')
    : '';
  const probe = (check.probeResults || []).find((item) => item.ok);
  const detail = [check.error, probe?.target && `Ответил ${probe.target}`, tcp].filter(Boolean).join(' · ');
  return `<div class="subscription-check-status" title="${escapeHtml(state.privacyMode ? label : detail || label)}">
    <span class="server-chip ${check.ok ? 'ok' : 'bad'}"><i></i>${escapeHtml(label)}</span>
    ${tcp ? `<small>${tcp}</small>` : ''}
  </div>`;
}

function subscriptionCandidateSearchText(candidate, index, location, address) {
  return [
    index + 1,
    candidate?.displayTag,
    candidate?.tag,
    candidate?.address,
    candidate?.port,
    candidate?.network,
    candidate?.security,
    location?.code,
    location?.label,
    countryNames[location?.code] || '',
    address
  ].filter(Boolean).join(' ').toLowerCase();
}

function serverCard(outbound, index, activeTag) {
  const tag = outbound?.tag || `outbound-${index + 1}`;
  const displayName = serverDisplayName(outbound);
  const usage = outboundUsage(tag);
  const check = checkForTag(tag);
  const active = tag === activeTag;
  const connecting = state.pendingServerTag === tag;
  const checking = state.serverChecking && (!state.serverCheckingTags.length || state.serverCheckingTags.includes(tag));
  const meta = serverMetaChips(outbound, usage, check);
  const validationIssue = serverValidationIssue(state, outbound);
  const plan = state.coreMigration;
  const migration = plan && plan.original === state.jsonDraft && plan.token === state.token &&
    plan.version === String(state.status?.core?.version || '').trim() &&
    plan.changes?.find((item) => item.tag === outbound?.tag);
  return `<article class="server-row server-card ${active ? 'is-active' : ''} ${validationIssue ? 'has-xray-error' : ''}">
    <div class="server-identity">
      <span class="server-protocol">${escapeHtml(outbound?.protocol || 'unknown')}</span>
      <div class="server-main">
        <strong title="${state.privacyMode ? 'Сервер' : escapeHtml(proxyDisplayName(tag, state.serverMeta?.[tag]))}">${serverLocationChip(outbound)}${escapeHtml(displayName)}</strong>
        <span data-sensitive>${escapeHtml(outboundAddress(outbound))}</span>
        ${meta}
        ${migration ? `<div class="server-config-rejection" role="status">
          <span class="server-chip warn">${escapeHtml(migration.message)}</span>
          <button type="button" class="btn secondary" data-action="fixCoreSettings">Исправить все в черновике</button>
        </div>` : ''}
        ${validationIssue ? `<div class="server-config-rejection" role="status">
          <span class="server-chip bad"><i></i>Xray не принимает</span>
          <small data-sensitive title="${state.privacyMode ? '' : escapeHtml(validationIssue.message)}">${escapeHtml(humanServerValidationReason(validationIssue.message))}</small>
        </div>` : ''}
      </div>
    </div>
    ${serverTrafficView(tag)}
    <div class="server-actions">
      ${active ? serverActionState('Основной proxy') : serverActionButton({ label: connecting ? 'Подключаю сервер' : 'Подключиться', icon: 'connect', tone: 'warning', attrs: `data-route-all="${escapeHtml(tag)}"`, busy: connecting, disabled: connecting })}
      ${serverActionButton({ label: checking ? 'Проверяю сервер' : 'Проверить сервер', icon: 'check', attrs: `data-server-check="${escapeHtml(tag)}"`, busy: checking, disabled: checking })}
      <details class="row-more-menu">
        <summary class="server-action-icon secondary row-more-trigger" title="Ещё действия" aria-label="Ещё действия с сервером">⋯</summary>
        <div class="row-more-popover" role="menu">
          <button type="button" class="row-more-item" role="menuitem" data-server-edit="${index}"><span aria-hidden="true">✎</span><span>Править прокси</span></button>
          <button type="button" class="row-more-item danger" role="menuitem" data-outbound-delete="${index}"><span aria-hidden="true">×</span><span>Удалить прокси</span></button>
        </div>
      </details>
    </div>
  </article>`;
}

function subscriptionPoolCard(pool) {
  const active = pool?.activeCandidate || {};
  const missing = pool?.missingCandidate || {};
  const activeMissing = pool?.activeMissing === true;
  const tag = pool?.tag || '';
  const connecting = state.pendingServerTag === tag;
  const candidates = Array.isArray(pool?.candidates) ? pool.candidates : [];
  const activeIndex = Number(pool?.active ?? 0);
  const fallbackActive = state.subscriptionFallbackTag === tag;
  const fallbackTotal = state.subscriptionFallbackTotal || candidates.length || pool?.count || 0;
  const fallbackElapsed = fallbackActive && state.subscriptionFallbackStartedAt
    ? Math.max(1, Math.round((Date.now() - state.subscriptionFallbackStartedAt) / 1000))
    : 0;
  const fallbackMessage = state.subscriptionFallbackMessage || `Проверяю кандидатов подписки${fallbackTotal ? `: до ${fallbackTotal}` : ''}`;
  const fallbackChecked = Math.min(Number(state.subscriptionFallbackChecked || 0), fallbackTotal || Number(state.subscriptionFallbackChecked || 0));
  const fallbackCountText = fallbackTotal
    ? `${fallbackChecked} из ${fallbackTotal}`
    : `${fallbackChecked} проверено`;
  const fallbackCurrent = state.subscriptionFallbackCurrent ? proxyDisplayName(state.subscriptionFallbackCurrent) : '';
  const search = String(state.subscriptionCandidateSearch?.[tag] || '').trim();
  const query = search.toLowerCase();
  const candidateChecks = state.subscriptionCandidateChecks?.[tag] || {};
  const candidateEntries = candidates.map((candidate, index) => {
    const address = [candidate?.address, candidate?.port].filter(Boolean).join(':');
    const candidateTitle = proxyDisplayName(candidate?.displayTag || candidate?.tag || `server-${index + 1}`, state.serverMeta?.[candidate?.tag]);
    const selected = index === activeIndex;
    const location = serverLocation(candidate, {});
    const searchText = subscriptionCandidateSearchText(candidate, index, location, address);
    const visible = !query || searchText.includes(query);
    const countryCode = location?.code || '';
    const countryTitle = countryCode ? `${countryCode} · ${location.label || countryCode}` : 'Локация не определена';
    const savedCheck = candidateChecks[index] || null;
    const checkMatchesCandidate = savedCheck && ['tag', 'protocol', 'address', 'port', 'network', 'security']
      .every((field) => String(savedCheck[field] ?? '') === String(candidate?.[field] ?? ''));
    const check = checkMatchesCandidate ? savedCheck : null;
    const checkKey = `${tag}:${index}`;
    const checking = state.subscriptionCandidateChecking === checkKey;
    return {
      visible,
      markup: `<article class="subscription-candidate ${selected ? 'selected' : ''}" data-subscription-candidate-row="${escapeHtml(tag)}" data-subscription-candidate-text="${escapeHtml(searchText)}" ${visible ? '' : 'hidden'}>
      <label class="subscription-candidate-pick" title="Добавить этот сервер как отдельный proxy">
        <input type="checkbox" data-subscription-candidate-pick="${escapeHtml(tag)}" value="${index}" />
        <span></span>
      </label>
      <span class="subscription-candidate-flag" title="${escapeHtml(countryTitle)}">${countryFlagMarkup(countryCode)}</span>
      <div class="subscription-candidate-main">
        <strong data-sensitive>${escapeHtml(candidateTitle)}</strong>
        <span data-sensitive>${escapeHtml([address, candidate?.network, candidate?.security].filter(Boolean).join(' · '))}</span>
      </div>
      ${subscriptionCandidateStatus(check, checking)}
      <button class="btn secondary compact subscription-candidate-check" data-action="checkSubscriptionCandidate" data-busy="0" data-subscription-check="${escapeHtml(tag)}" data-subscription-candidate-index="${index}" ${state.subscriptionCandidateChecking ? 'disabled' : ''}>${checking ? 'Проверяю' : 'Проверить'}</button>
      ${selected
        ? '<span class="server-chip ok subscription-candidate-default">по умолчанию</span>'
        : `<button class="btn secondary compact" data-action="selectSubscriptionCandidate" data-subscription-select="${escapeHtml(tag)}" data-subscription-candidate-index="${index}">Сделать основным</button>`}
      ${state.subscriptionCandidateError?.key === checkKey ? `<p class="subscription-candidate-error" role="alert" data-sensitive>${escapeHtml(state.subscriptionCandidateError.text)}</p>` : ''}
    </article>`
    };
  });
  const visibleCount = candidateEntries.filter((entry) => entry.visible).length;
  const candidateRows = candidateEntries.map((entry) => entry.markup).join('');
  const activeName = active?.displayTag || active?.tag ? proxyDisplayName(active.displayTag || active.tag, state.serverMeta?.[active.tag]) : '';
  const missingName = missing?.displayTag || missing?.tag ? proxyDisplayName(missing.displayTag || missing.tag, state.serverMeta?.[missing.tag]) : '';
  const activeText = activeName
    ? `активен ${activeName} · ${[active.address, active.port].filter(Boolean).join(':')}`
    : activeMissing
      ? `активный удален из подписки${missingName ? `: ${missingName}` : ''}`
      : 'активный сервер не выбран';
  const missingText = [missingName, [missing?.address, missing?.port].filter(Boolean).join(':')].filter(Boolean).join(' · ');
  const canConnect = Boolean(active?.tag) && !activeMissing;
  const quota = pool?.userInfo || null;
  const quotaPct = Number(quota?.usedPercent || 0);
  const quotaExpired = Boolean(quota?.expire && quota.expire * 1000 < Date.now());
  const quotaTone = quotaExpired || quotaPct >= 95 ? 'bad' : quotaPct >= 80 ? 'warn' : '';
  const quotaText = quota
    ? [
      quota.total > 0 ? `${byteSize(quota.used || 0)} / ${byteSize(quota.total)} (${quotaPct}%)` : byteSize(quota.used || 0),
      quota.expire ? `${quotaExpired ? 'истекла' : 'до'} ${new Date(quota.expire * 1000).toLocaleDateString('ru-RU')}` : ''
    ].filter(Boolean).join(' · ')
    : '';
  const poolBadges = [
    pool?.format && pool.format !== 'links' ? pool.format : '',
    pool?.userAgent ? `UA: ${pool.userAgent}` : '',
    pool?.sendHwid === false ? 'без HWID' : ''
  ].filter(Boolean);
  return `<article class="server-row subscription-pool-row">
    <div class="server-identity">
      <span class="server-protocol">pool</span>
      <div class="server-main">
        <strong data-sensitive>${escapeHtml(proxyDisplayName(tag || 'subscription', state.serverMeta?.[tag]))}${pool?.profileTitle ? ` <small class="muted">(${escapeHtml(pool.profileTitle)})</small>` : ''}</strong>
        <span data-sensitive>${escapeHtml(pool?.url || 'subscription URL')}</span>
        ${poolBadges.length ? `<small>${escapeHtml(poolBadges.join(' · '))}</small>` : ''}
      </div>
    </div>
    <div class="server-health">
      <span class="check-badge ok">${escapeHtml(`${pool?.count || 0} кандидатов`)}</span>
      <small data-sensitive>${escapeHtml(activeText)}</small>
      ${quotaText ? `<div class="subscription-quota-bar">
        <small>${escapeHtml(quotaText)}</small>
        ${quota?.total > 0 ? `<div class="subscription-quota-track ${quotaTone}"><i style="width:${Math.min(100, Math.max(0, quotaPct))}%"></i></div>` : ''}
      </div>` : ''}
    </div>
    <div class="server-actions">
      ${serverActionButton({ label: 'Обновить список серверов подписки', icon: 'refresh', attrs: `data-action="refreshSubscription" data-subscription-refresh="${escapeHtml(tag)}"` })}
      ${fallbackActive
        ? serverActionButton({ label: 'Остановить поиск доступного сервера', icon: 'stop', tone: 'danger', attrs: 'data-action="cancelSubscriptionFallback"' })
        : serverActionButton({ label: 'Найти доступный сервер', icon: 'search', attrs: `data-action="fallbackSubscription" data-subscription-fallback="${escapeHtml(tag)}"` })}
      ${serverActionButton({ label: activeMissing ? 'Выберите сервер' : connecting ? 'Подключаю подписку' : 'Подключиться', icon: 'connect', tone: 'warning', attrs: `data-route-all="${escapeHtml(tag)}"`, busy: connecting, disabled: connecting || !canConnect })}
      ${serverActionButton({ label: 'Удалить подписку', icon: 'delete', tone: 'danger', attrs: `data-action="deleteSubscription" data-subscription-delete="${escapeHtml(tag)}"` })}
    </div>
    ${fallbackActive ? `<div class="subscription-fallback-progress">
      <div>
        <strong>Ищу доступный сервер</strong>
        <span>${escapeHtml(`${fallbackMessage} · проверено ${fallbackCountText} · прошло ${fallbackElapsed} с`)}${fallbackCurrent ? ` · сейчас <span data-sensitive>${escapeHtml(fallbackCurrent)}</span>` : ''}</span>
      </div>
      <button class="btn danger compact" data-action="cancelSubscriptionFallback">Остановить</button>
      <i aria-hidden="true"></i>
    </div>` : ''}
    ${activeMissing ? `<div class="subscription-missing-active">
      <strong>Активный сервер больше не найден в подписке</strong>
      <span data-sensitive>${escapeHtml(missingText ? `Был выбран ${missingText}. Выберите новый сервер вручную или запустите поиск доступного.` : 'Выберите новый сервер вручную или запустите поиск доступного.')}</span>
    </div>` : ''}
    ${candidates.length ? `<details class="subscription-candidates" data-details-key="subscription-candidates-${escapeHtml(tag)}">
      <summary>Серверы подписки · ${candidates.length}</summary>
      <div class="subscription-candidate-tools">
        <input data-subscription-candidate-search="${escapeHtml(tag)}" value="${escapeHtml(search)}" placeholder="Найти сервер, страну, адрес..." />
        <span data-subscription-candidate-count="${escapeHtml(tag)}">${escapeHtml(`Показано ${visibleCount} из ${candidates.length}`)}</span>
      </div>
      <div class="subscription-candidate-actions">
        <button class="btn secondary compact" data-action="exportSubscriptionSelected" data-subscription-export="${escapeHtml(tag)}">Добавить выбранные как прокси</button>
        <button class="btn secondary compact" data-action="exportSubscriptionAll" data-subscription-export="${escapeHtml(tag)}">Добавить все как прокси</button>
      </div>
      <div class="subscription-candidate-list">${candidateRows || '<p class="muted">В подписке нет серверов.</p>'}</div>
    </details>` : ''}
  </article>`;
}

function subscriptionSchedulePanel() {
  const schedule = state.subscriptionSchedule || {};
  const enabled = schedule.enabled === true;
  const time = schedule.time || '04:10';
  const lastRunAt = schedule.lastRunAt ? new Date(schedule.lastRunAt) : null;
  const lastResult = schedule.lastResult || null;
  const lastText = lastRunAt && !Number.isNaN(lastRunAt.getTime())
    ? `Последний запуск: ${lastRunAt.toLocaleString('ru-RU')}${lastResult ? ` · обновлено ${lastResult.updated || 0} из ${lastResult.total || 0}` : ''}`
    : 'Автообновление еще не запускалось.';
  return `<div class="subscription-schedule">
    <label class="settings-check compact ${enabled ? 'active' : ''}">
      <input id="subscriptionScheduleEnabled" type="checkbox" data-subscription-schedule-enabled ${enabled ? 'checked' : ''} />
      <span><strong>Обновлять ежедневно</strong><em>RuOpenRay обновит кандидатов подписок без перезапуска Xray.</em></span>
    </label>
    <div class="subscription-schedule-controls">
      <div class="settings-field subscription-schedule-time">
        <label for="subscriptionScheduleTime">Время</label>
        <input id="subscriptionScheduleTime" type="time" value="${escapeHtml(time)}" />
      </div>
      <button class="btn warning" data-action="saveSubscriptionSchedule">Сохранить расписание</button>
      <button class="btn secondary" data-action="refreshAllSubscriptions" ${state.subscriptionPools.length ? '' : 'disabled'}>Обновить все сейчас</button>
    </div>
    <small>${escapeHtml(lastText)}</small>
  </div>`;
}

function serverAvailabilityPanel() {
  const activeTag = activeProxyTag();
  const proxyStats = proxyRuleStrategyStats(activeTag);
  return `
    <section class="panel server-check-panel">
      <div class="panel-title">
        <div><h2>Проверка прокси</h2><span>Разовая проверка перед ручным переключением сервера. Результаты сразу видны в списке ниже.</span></div>
      <button class="btn" data-action="checkServers" data-busy="0" ${state.serverChecking ? 'disabled' : ''}>Проверить все</button>
      </div>
      <div class="availability-settings">
        <div class="form-row">
          <label>Таймаут, мс</label>
          <input id="serverCheckTimeout" type="number" min="300" max="15000" step="100" value="${escapeHtml(state.serverCheckTimeout)}" />
        </div>
        <div class="form-row">
          <label>Попыток</label>
          <input id="serverCheckAttempts" type="number" min="1" max="5" step="1" value="${escapeHtml(state.serverCheckAttempts)}" />
        </div>
        <div class="form-row method-row">
          <label>Метод</label>
          <select id="serverCheckMode">
            <option value="http" ${state.serverCheckMode === 'http' ? 'selected' : ''}>Трафик через Xray</option>
            <option value="endpoint" ${state.serverCheckMode === 'endpoint' ? 'selected' : ''}>Только TCP-порт сервера</option>
          </select>
        </div>
        <div class="form-row check-url-row">
          <label>URL проверки</label>
          <input id="serverCheckUrl" value="${escapeHtml(state.serverCheckUrl)}" placeholder="https://www.gstatic.com/generate_204" />
          <small>Тестовый сайт открывается через выбранное подключение Xray. HTTP-сайт на порту VLESS или Trojan не нужен. Проверка TCP-порта не проверяет пароль, TLS и передачу трафика.</small>
        </div>
        <div class="availability-note">
          <strong>Активный сервер: <span data-sensitive>${escapeHtml(proxyDisplayName(activeTag || 'не выбран', state.serverMeta?.[activeTag]))}</span></strong>
          <span>Подключение меняет основное proxy-направление: ${proxyStats.primary} правил. Правила, закрепленные на других серверах, не трогаются: ${proxyStats.pinned}.</span>
        </div>
      </div>
      ${state.serverCheckHistory.length ? `<div class="health-history">
        ${state.serverCheckHistory.slice(0, 5).map((item) => `<article>
          <strong>${new Date(item.at).toLocaleTimeString()} · ${item.alive}/${item.total}</strong>
          <span data-sensitive>${escapeHtml(item.results.filter((result) => result.ok).map((result) => `${proxyDisplayName(result.tag, state.serverMeta?.[result.tag])} ${result.latencyMs || 0}мс`).join(' · ') || 'нет доступных')}</span>
        </article>`).join('')}
      </div>` : ''}
    </section>
  `;
}

function serverEditDialog() {
  if (!state.serverEditDialog) return '';
  const outbound = configOutbounds()[state.serverEditIndex] || {};
  const parsed = parseServerEditJson(state.serverEditJson || '{}');
  const editable = serverEditFields(parsed.outbound || outbound);
  if (state.serverEditFragmentCustom && !editable.fragmentReadOnly && editable.fragmentSource !== 'none') editable.fragmentPreset = 'custom';
  const protocol = editable.protocol || 'vless';
  const streamSecurity = editable.security || 'none';
  const option = (value, label, selected = editable.protocol) => `<option value="${escapeHtml(value)}" ${selected === value ? 'selected' : ''}>${escapeHtml(label)}</option>`;
  const fragmentCompatibility = serverFragmentCompatibility(state.status?.core?.version);
  const fragmentCustomEditable = editable.fragmentPreset === 'custom' && !editable.fragmentReadOnly && fragmentCompatibility.supported;
  const fragmentHint = [
    'Фрагментация задаётся в finalmask.tcp и применяется к TCP-соединению с прокси. Профили используют TLS ClientHello; для работы нужен Xray 26.3.27 или новее.',
    editable.fragmentNotice,
    !editable.fragmentReadOnly && fragmentCompatibility.notice
  ].filter(Boolean).join(' ');
  const fragmentPresetOption = (value, label) => `<option value="${escapeHtml(value)}" ${editable.fragmentPreset === value ? 'selected' : ''} ${value !== 'off' && !fragmentCompatibility.supported ? 'disabled' : ''}>${escapeHtml(label)}</option>`;
  const fingerprintOptions = browserFingerprintOptions.some((item) => item.value === editable.fingerprint)
    ? browserFingerprintOptions
    : [...browserFingerprintOptions, { value: editable.fingerprint, label: `Текущее: ${editable.fingerprint}` }];
  const fingerprintOption = (item) => `<option value="${escapeHtml(item.value)}" ${editable.fingerprint === item.value ? 'selected' : ''}>${escapeHtml(item.label)}</option>`;
  const field = (name, label, placeholder = '', type = 'text') => `
    <div class="form-row">
      <label for="serverEdit_${escapeHtml(name)}">${escapeHtml(label)}</label>
      <input id="serverEdit_${escapeHtml(name)}" data-server-edit-field="${escapeHtml(name)}" type="${escapeHtml(type)}" value="${escapeHtml(editable[name] ?? '')}" placeholder="${escapeHtml(placeholder)}" />
    </div>`;
  return `
    <div class="modal-backdrop" data-action="closeServerEdit">
      <section class="modal server-edit-dialog" role="dialog" aria-modal="true" aria-labelledby="serverEditTitle" data-modal>
        <div class="modal-head">
          <div>
            <h2 id="serverEditTitle">Редактировать прокси</h2>
            <span>Основные параметры меняются полями ниже. JSON оставлен для редких настроек Xray.</span>
          </div>
          <button class="icon-btn" type="button" data-action="closeServerEdit" aria-label="Закрыть">×</button>
        </div>
        ${modalNoticeView(state, escapeHtml, 'serverEditor')}
        <div class="server-edit-layout">
          <div class="server-edit-form">
            <div class="server-edit-section">
              <h3>Подключение</h3>
              <div class="server-edit-fields">
                ${field('tag', 'Outbound tag', 'cloudone-vless')}
                <div class="form-row">
                  <label for="serverEdit_protocol">Протокол</label>
                  <select id="serverEdit_protocol" data-server-edit-field="protocol">
                    ${option('vless', 'VLESS')}
                    ${option('vmess', 'VMess')}
                    ${option('trojan', 'Trojan')}
                    ${option('shadowsocks', 'Shadowsocks')}
                    ${option('http', 'HTTP')}
                    ${option('socks', 'SOCKS')}
                  </select>
                </div>
                ${field('address', 'Адрес', 'example.com')}
                ${field('port', 'Порт', '443', 'number')}
              </div>
            </div>
            <div class="server-edit-section">
              <h3>${protocol === 'trojan' || protocol === 'shadowsocks' ? 'Доступ' : 'Пользователь'}</h3>
              <div class="server-edit-fields">
                ${protocol === 'http' || protocol === 'socks'
                  ? `${field('user', 'Логин')}${field('pass', 'Пароль', '', 'password')}`
                  : protocol === 'trojan' || protocol === 'shadowsocks'
                  ? `${field('password', 'Пароль', '', 'password')}${field('userSecurity', protocol === 'shadowsocks' ? 'Метод шифрования' : 'Метод', 'chacha20-ietf-poly1305')}`
                  : `${field('id', 'UUID / ID', 'xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx')}${field('userSecurity', protocol === 'vmess' ? 'Security' : 'Encryption', protocol === 'vmess' ? 'auto' : 'none')}${field('flow', 'Flow', 'xtls-rprx-vision')}`}
              </div>
            </div>
            <div class="server-edit-section">
              <h3>Транспорт и TLS</h3>
              <div class="server-edit-fields">
                <div class="form-row">
                  <label for="serverEdit_network">Transport</label>
                  <select id="serverEdit_network" data-server-edit-field="network">
                    ${['tcp', 'ws', 'grpc', 'http', 'httpupgrade', 'splithttp', 'kcp'].map((value) => `<option value="${value}" ${editable.network === value ? 'selected' : ''}>${value}</option>`).join('')}
                  </select>
                </div>
                <div class="form-row">
                  <label for="serverEdit_security">Security</label>
                  <select id="serverEdit_security" data-server-edit-field="security">
                    ${['none', 'reality', 'tls'].map((value) => `<option value="${value}" ${streamSecurity === value ? 'selected' : ''}>${value}</option>`).join('')}
                  </select>
                </div>
                ${field('sni', 'SNI / serverName', 'cloudone.example.com')}
                <div class="form-row">
                  <label for="serverEdit_fingerprint">Fingerprint</label>
                  <select id="serverEdit_fingerprint" data-server-edit-field="fingerprint">
                    ${fingerprintOptions.map(fingerprintOption).join('')}
                  </select>
                </div>
                ${streamSecurity === 'reality' ? `${field('publicKey', 'Reality public key', 'base64url key')}${field('shortId', 'Short ID', '2fb9438cd4858c37')}${field('spiderX', 'SpiderX', '/')}` : ''}
                ${editable.network && editable.network !== 'tcp' ? field('path', editable.network === 'grpc' ? 'gRPC serviceName' : 'Path', '/') : ''}
              </div>
            </div>
            <div class="server-edit-section">
              <h3>Рукопожатие с прокси</h3>
              <p id="serverEdit_fragmentHelp" class="server-edit-section-note">${escapeHtml(fragmentHint)}</p>
              <div class="server-edit-fields">
                <div class="form-row">
                  <label for="serverEdit_fragmentPreset">Фрагментация</label>
                  <select id="serverEdit_fragmentPreset" data-server-edit-field="fragmentPreset" aria-describedby="serverEdit_fragmentHelp" ${editable.fragmentReadOnly ? 'disabled' : ''}>
                    ${editable.fragmentReadOnly ? '<option value="unsupported" selected>Настроено в JSON</option>' : ''}
                    ${Object.entries(fragmentPresets).map(([value, preset]) => fragmentPresetOption(value, preset.label)).join('')}
                  </select>
                </div>
                <div class="form-row ${fragmentCustomEditable ? '' : 'muted-field'}">
                  <label for="serverEdit_fragmentPackets">Пакеты</label>
                  <input id="serverEdit_fragmentPackets" data-server-edit-field="fragmentPackets" value="${escapeHtml(editable.fragmentPackets ?? '')}" placeholder="tlshello, 1-2; пусто — все" ${fragmentCustomEditable ? '' : 'disabled'} />
                </div>
                <div class="form-row ${fragmentCustomEditable ? '' : 'muted-field'}">
                  <label for="serverEdit_fragmentLength">Длина фрагмента</label>
                  <input id="serverEdit_fragmentLength" data-server-edit-field="fragmentLength" value="${escapeHtml(editable.fragmentLength ?? '')}" placeholder="100-200" ${fragmentCustomEditable ? '' : 'disabled'} />
                </div>
                <div class="form-row ${fragmentCustomEditable ? '' : 'muted-field'}">
                  <label for="serverEdit_fragmentInterval">Задержка, мс</label>
                  <input id="serverEdit_fragmentInterval" data-server-edit-field="fragmentInterval" value="${escapeHtml(editable.fragmentInterval ?? '')}" placeholder="10-20" ${fragmentCustomEditable ? '' : 'disabled'} />
                </div>
              </div>
            </div>
            <details class="server-json-details">
              <summary>Расширенный JSON</summary>
              <div class="form-row">
                <label>Параметры outbound</label>
                <textarea id="serverEditJson" class="code-textarea server-json-editor" spellcheck="false">${escapeHtml(state.serverEditJson)}</textarea>
                <small class="muted">Если меняете tag, RuOpenRay обновит ссылки в правилах и балансировщиках.</small>
              </div>
            </details>
          </div>
          ${countryPickerView({
            escapeHtml,
            selected: state.serverEditCountry,
            search: state.serverEditCountrySearch,
            target: 'serverEdit',
            inputId: 'serverEditCountrySearch',
            title: 'Флаг и страна'
          })}
        </div>
        ${state.serverEditError ? `<p class="notice danger">${escapeHtml(state.serverEditError)}</p>` : ''}
        <div class="modal-actions">
          <button class="btn secondary" type="button" data-action="closeServerEdit">Отмена</button>
          <span class="muted" data-sensitive>${escapeHtml(outbound?.tag ? proxyDisplayName(outbound.tag, state.serverMeta?.[outbound.tag]) : '')}</span>
          <button class="btn warning" type="button" data-action="saveServerEdit">Сохранить прокси</button>
        </div>
      </section>
    </div>
  `;
}

function serversPanel() {
  const outbounds = configOutbounds();
  const outboundEntries = outbounds.map((outbound, index) => ({ outbound, index }));
  const serverEntries = outboundEntries.filter(({ outbound }) => !isSystemOutbound(outbound));
  const systemEntries = outboundEntries.filter(({ outbound }) => isSystemOutbound(outbound));
  const stats = serverStats();
  const activeTag = activeProxyTag();
  const proxyServers = proxyOutbounds();
  const alive = proxyServers.filter((outbound) => checkForTag(outbound?.tag || '')?.ok).length;
  const activeServer = proxyServers.find((outbound) => outbound?.tag === activeTag);
  const activeName = activeServer ? serverDisplayName(activeServer) : 'не выбран';
  const serverTabs = [
    ['list', 'Прокси'],
    ['balancers', 'Балансировка'],
    ['subscriptions', 'Подписки'],
    ['warp', 'WARP'],
    ['system', 'Служебные']
  ];
  const requestedView = state.serversView === 'check' ? 'balancers' : state.serversView;
  const view = serverTabs.some(([value]) => value === requestedView) ? requestedView : 'list';
  return `
    <div class="servers-overview" aria-label="Сводка подключений">
      <article><span>Подключения</span><strong>${proxyServers.length}</strong></article>
      <article><span>Используются</span><strong>${stats.used}</strong></article>
      <article class="${alive === proxyServers.length && proxyServers.length ? 'is-ok' : ''}"><span>Доступны</span><strong>${alive} из ${proxyServers.length}</strong></article>
      <article class="servers-overview-active"><span>Основное</span><strong title="${escapeHtml(state.privacyMode ? activeName : proxyDisplayName(activeTag, state.serverMeta?.[activeTag]))}">${escapeHtml(activeName)}</strong></article>
    </div>

    <section class="servers-nav-panel">
      <div class="routing-subnav" role="tablist" aria-label="Подменю серверов">
        ${serverTabs.map(([value, label]) => `<button type="button" class="${view === value ? 'active' : ''}" data-servers-view="${value}" ${value === 'system' ? 'data-advanced-only="1"' : ''}>${label}</button>`).join('')}
      </div>
    </section>

    ${view === 'list' ? `
    <section class="panel">
      <div class="panel-title">
        <div><h2>Прокси <span class="action-scope-badge is-draft">Черновик Xray</span></h2><span>Адреса, транспорт${state.status?.xrayStats?.enabled ? ', трафик по outbound' : ''}, ручная проверка и выбор активного proxy-направления.</span></div>
        <div class="split-actions server-validation-actions">
          <button type="button" class="btn secondary" data-action="test" ${state.configTesting || state.configApplying ? 'disabled' : ''}>${state.configTesting ? 'Проверяю Xray...' : 'Проверить конфигурацию серверов'}</button>
          <button class="btn secondary" data-action="checkServers" data-busy="0" ${state.serverChecking ? 'disabled' : ''}>Проверить все</button>
          <button class="btn" data-import-dialog="choose">Добавить прокси</button>
        </div>
      </div>
      <p class="server-config-validation-note" data-help-fold="1">Проверка конфигурации выполняется установленным Xray без применения изменений. Доступность в сети проверяется отдельно кнопкой «Проверить все».</p>
      <div class="server-list">
        ${state.serverChecking ? operationProgressView() : ''}
        ${serverEntries
          .map(({ outbound, index }) => serverCard(outbound, index, activeTag))
          .join('') || '<p class="muted">В конфигурации пока нет proxy-серверов. Добавьте VLESS/VMess/Trojan ссылкой или подпиской.</p>'}
      </div>
    </section>
    ` : ''}

    ${view === 'balancers' ? routingBalancersPanel() : ''}

    ${view === 'subscriptions' ? `<section class="panel subscription-pools-panel">
      <div class="panel-title">
        <div><h2>Подписки и резерв</h2><span>Стабильный тег направления остается в правилах, а RuOpenRay переключает сервер внутри него.</span></div>
        <button class="btn secondary" data-import-dialog="subscription">Добавить подписку</button>
      </div>
      ${subscriptionSchedulePanel()}
      <div class="server-list">
        ${state.subscriptionPools.length ? state.subscriptionPools.map(subscriptionPoolCard).join('') : `<div class="empty-state compact subscription-empty-state"><div><strong>Подписок пока нет</strong><span>Добавьте ссылку на подписку — RuOpenRay сохранит стабильный тег для правил и сможет автоматически переключать резервные серверы.</span></div><button class="btn primary compact" type="button" data-import-dialog="subscription">Добавить подписку</button></div>`}
      </div>
    </section>` : ''}

    ${view === 'warp' ? warpPanelView({ state, proxyOutbounds: proxyServers, escapeHtml }) : ''}

    ${view === 'system' ? `<section class="panel system-outbounds-panel">
      <div class="panel-title">
        <div><h2>Системные выходы</h2><span>Это технические outbounds Xray для прямого доступа, блокировки и DNS. Они не являются серверами.</span></div>
      </div>
      <div class="server-list">
        ${systemEntries.length ? systemEntries.map(({ outbound, index }) => {
          const tag = outbound?.tag || `outbound-${index + 1}`;
          const usage = outboundUsage(tag);
          const label = serviceOutboundLabel(outbound);
          const detail = fragmentOutboundDetail(tag) || outboundAddress(outbound);
          const protocolLabel = isFragmentOutboundTag(tag) ? 'fragment' : (outbound?.protocol || 'unknown');
          return `<article class="server-row system-row">
            <div class="server-protocol">${escapeHtml(protocolLabel)}</div>
            <div class="server-main">
              <strong title="${state.privacyMode ? 'Сервер' : escapeHtml(proxyDisplayName(tag, state.serverMeta?.[tag]))}">${escapeHtml(proxyDisplayName(label))}</strong>
              <span data-sensitive>${escapeHtml(detail)}</span>
            </div>
            <div class="server-meta">
              <span>${escapeHtml(outboundTransport(outbound))}</span>
              <span>${usage} правил</span>
            </div>
            <div class="server-actions">
              <span class="tag">системный</span>
              <button class="btn secondary" data-outbound-delete="${index}" disabled>Удалить</button>
            </div>
          </article>`;
        }).join('') : '<p class="muted">Системные выходы не найдены.</p>'}
      </div>
    </section>` : ''}
    ${serverEditDialog()}
  `;
}

  return {
    serverAvailabilityPanel,
    serverCard,
    serverEditDialog,
    serversPanel,
    subscriptionPoolCard,
  };
}
