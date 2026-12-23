import { parseServerEditJson, patchServerEditField, serverFragmentCompatibility, stringifyServerEditOutbound, validateServerEndpoint, validateServerEditFragment } from './server-edit-model.js';
import { inferredCountryForOutbound } from './server-location.js';
import { proxyDisplayName } from './proxy-label.js';

export function createServerActions({
  state,
  request,
  render,
  refresh,
  syncConfig,
  keepOperationVisible,
  configOutbounds,
  proxyOutbounds,
  proxyRuleStrategyStats,
  setActiveProxyDraft,
  setActiveServerTag,
  saveDisabledRouteRules = null,
  applyConfig
}) {
  let subscriptionFallbackAbort = null;
  let subscriptionFallbackTimer = 0;

  const serverName = (tag) => proxyDisplayName(tag, state.serverMeta?.[tag]);
  const candidateName = (candidate, fallback) => proxyDisplayName(candidate?.displayTag || candidate?.tag || candidate?.address || fallback, state.serverMeta?.[candidate?.tag]);

  function restoreServerEditScroll(top) {
    const restore = () => {
      const modal = typeof document === 'undefined' ? null : document.querySelector('.server-edit-dialog');
      if (modal) modal.scrollTop = top;
    };
    if (typeof requestAnimationFrame === 'function') requestAnimationFrame(restore);
    else setTimeout(restore, 0);
  }

  function renderServerEdit({ preserveScroll = false } = {}) {
    const modal = typeof document === 'undefined' ? null : document.querySelector('.server-edit-dialog');
    const top = preserveScroll ? Number(modal?.scrollTop || 0) : 0;
    state.serverEditScrollTop = top;
    render();
    if (preserveScroll && top > 0) restoreServerEditScroll(top);
  }

  function clearSubscriptionFallbackState() {
    if (subscriptionFallbackTimer) clearInterval(subscriptionFallbackTimer);
    subscriptionFallbackTimer = 0;
    subscriptionFallbackAbort = null;
    state.subscriptionFallbackTag = '';
    state.subscriptionFallbackStartedAt = 0;
    state.subscriptionFallbackMessage = '';
    state.subscriptionFallbackTotal = 0;
    state.subscriptionFallbackChecked = 0;
    state.subscriptionFallbackCurrent = '';
    state.subscriptionFallbackTick = 0;
  }

  function rememberSubscriptionCandidateChecks(tag, results = []) {
    if (!tag || !Array.isArray(results)) return;
    const next = { ...(state.subscriptionCandidateChecks || {}) };
    const poolChecks = { ...(next[tag] || {}) };
    for (const item of results) {
      const index = Number(item?.index);
      if (!Number.isFinite(index) || index < 0) continue;
      poolChecks[index] = {
        ...item,
        checkedAt: item?.checkedAt || new Date().toISOString(),
        method: item?.method || state.serverCheckMode
      };
    }
    next[tag] = poolChecks;
    state.subscriptionCandidateChecks = next;
  }

  async function persistServerMeta(items = state.serverMeta) {
    const result = await request('/api/server-meta', {
      method: 'POST',
      body: JSON.stringify({ items: items || {} })
    });
    if (result?.ok === false) throw new Error(result.error || 'Не удалось сохранить метаданные серверов');
    if (result?.items && typeof result.items === 'object') state.serverMeta = result.items;
    return result;
  }

  async function persistInferredServerMeta(outbounds = [], { tagMap = {} } = {}) {
    const nextMeta = { ...(state.serverMeta || {}) };
    let changed = 0;
    for (const outbound of outbounds || []) {
      if (!outbound?.tag) continue;
      const targetTag = tagMap[outbound.tag] || outbound.tag;
      const current = nextMeta[targetTag] || {};
      if (current.country) continue;
      const country = inferredCountryForOutbound(outbound, current);
      if (!country) continue;
      nextMeta[targetTag] = { ...current, country };
      changed += 1;
    }
    if (!changed) return 0;
    state.serverMeta = nextMeta;
    await persistServerMeta(nextMeta);
    return changed;
  }

  async function persistPoolActiveCandidateMeta(result, tag) {
    const active = result?.pool?.activeCandidate || {};
    if (!result?.ok || !active?.tag) return 0;
    return persistInferredServerMeta([active], {
      tagMap: { [active.tag]: tag }
    });
  }

  function openServerEditor(index) {
    const outbound = configOutbounds()[index];
    if (!outbound) return;
    state.serverEditDialog = true;
    state.serverEditIndex = index;
    state.serverEditJson = JSON.stringify(outbound, null, 2);
    state.serverEditCountry = state.serverMeta?.[outbound.tag]?.country || '';
    state.serverEditCountrySearch = '';
    state.serverEditError = '';
    state.serverEditFragmentCustom = false;
    state.serverEditScrollTop = 0;
    render();
  }

  function closeServerEditor() {
    state.serverEditDialog = false;
    state.serverEditIndex = -1;
    state.serverEditJson = '';
    state.serverEditCountry = '';
    state.serverEditCountrySearch = '';
    state.serverEditError = '';
    state.serverEditFragmentCustom = false;
    state.serverEditScrollTop = 0;
    render();
  }

  function setServerEditCountry(country) {
    state.serverEditCountry = String(country || '').trim().toUpperCase();
    state.serverEditCountrySearch = '';
    renderServerEdit({ preserveScroll: true });
  }

  function updateServerEditField(field, value, { rerender = false } = {}) {
    const parsed = parseServerEditJson(state.serverEditJson || '{}');
    if (parsed.error) {
      state.serverEditError = parsed.error;
      if (rerender) renderServerEdit({ preserveScroll: true });
      return;
    }
    try {
      if (['fragmentPreset', 'fragmentLength', 'fragmentInterval', 'fragmentPackets'].includes(field) && !(field === 'fragmentPreset' && value === 'off')) {
        const compatibility = serverFragmentCompatibility(state.status?.core?.version);
        if (!compatibility.supported) throw new Error(compatibility.notice);
      }
      const outbound = patchServerEditField(parsed.outbound, field, value);
      state.serverEditJson = stringifyServerEditOutbound(outbound);
      if (field === 'fragmentPreset') state.serverEditFragmentCustom = value === 'custom';
      state.serverEditError = '';
    } catch (error) {
      state.serverEditError = error.message;
      renderServerEdit({ preserveScroll: true });
      return;
    }
    if (rerender) renderServerEdit({ preserveScroll: true });
  }

  function replaceRouteTargetReferences(config, oldTag, newTag) {
    if (!oldTag || !newTag || oldTag === newTag) return config;
    const routing = config.routing && typeof config.routing === 'object' ? config.routing : {};
    if (Array.isArray(routing.rules)) {
      routing.rules = routing.rules.map((rule) => {
        if (!rule || typeof rule !== 'object') return rule;
        const next = { ...rule };
        if (next.outboundTag === oldTag) next.outboundTag = newTag;
        return next;
      });
    }
    if (Array.isArray(routing.balancers)) {
      routing.balancers = routing.balancers.map((balancer) => {
        if (!balancer || typeof balancer !== 'object') return balancer;
        const next = { ...balancer };
        if (next.fallbackTag === oldTag) next.fallbackTag = newTag;
        if (Array.isArray(next.selector)) {
          next.selector = next.selector.map((selector) => selector === oldTag ? newTag : selector);
        }
        return next;
      });
    }
    config.routing = routing;
    for (const observerKey of ['observatory', 'burstObservatory']) {
      const observer = config[observerKey];
      if (observer && typeof observer === 'object' && Array.isArray(observer.subjectSelector)) {
        config[observerKey] = {
          ...observer,
          subjectSelector: observer.subjectSelector.map((selector) => selector === oldTag ? newTag : selector)
        };
      }
    }
    return config;
  }

  function mergeSubscriptionOutbounds(config, outbounds) {
    const next = JSON.parse(JSON.stringify(config || {}));
    const imported = (outbounds || []).filter(Boolean).map((outbound) => JSON.parse(JSON.stringify(outbound)));
    const tags = new Set(imported.map((outbound) => outbound?.tag).filter(Boolean));
    const current = Array.isArray(next.outbounds) ? next.outbounds : [];
    const systemTags = new Set(['direct', 'block', 'dns-out']);
    const system = current.filter((outbound) => systemTags.has(outbound?.tag) || outbound?.protocol === 'freedom' || outbound?.protocol === 'blackhole' || outbound?.protocol === 'dns');
    const regular = current.filter((outbound) => !system.includes(outbound) && !tags.has(outbound?.tag));
    next.outbounds = [...imported, ...regular, ...system];
    return next;
  }

  async function saveServerEdit() {
    const index = Number(state.serverEditIndex);
    const current = configOutbounds()[index];
    if (!current) return;
    let outbound = null;
    const parsed = parseServerEditJson(state.serverEditJson || '{}');
    if (parsed.error) {
      state.serverEditError = parsed.error;
      render();
      return;
    }
    outbound = parsed.outbound;
    const fragmentError = validateServerEndpoint(outbound) || validateServerEditFragment(outbound);
    if (fragmentError) {
      state.serverEditError = fragmentError;
      render();
      return;
    }
    const oldTag = String(current.tag || '').trim();
    const oldName = serverName(oldTag);
    const newTag = String(outbound.tag || '').trim();
    if (!newTag) {
      state.serverEditError = 'У сервера должен быть outbound tag';
      render();
      return;
    }
    const duplicate = configOutbounds().some((item, itemIndex) => itemIndex !== index && item?.tag === newTag);
    if (duplicate) {
      state.serverEditError = `Тег ${serverName(newTag)} уже используется другим направлением`;
      render();
      return;
    }
    const next = JSON.parse(JSON.stringify(state.config || {}));
    if (!Array.isArray(next.outbounds)) next.outbounds = [];
    next.outbounds[index] = outbound;
    replaceRouteTargetReferences(next, oldTag, newTag);
    let disabledUpdated = false;
    if (oldTag && oldTag !== newTag && Array.isArray(state.disabledRouteRules)) {
      state.disabledRouteRules = state.disabledRouteRules.map((item) => {
        if (!item?.rule || item.rule.outboundTag !== oldTag) return item;
        disabledUpdated = true;
        return { ...item, rule: { ...item.rule, outboundTag: newTag } };
      });
    }
    const nextMeta = { ...(state.serverMeta || {}) };
    const preservedMeta = { ...(oldTag ? nextMeta[oldTag] : null), ...(nextMeta[newTag] || {}) };
    if (oldTag && oldTag !== newTag) delete nextMeta[oldTag];
    const country = String(state.serverEditCountry || '').trim().toUpperCase();
    if (country) preservedMeta.country = country;
    else delete preservedMeta.country;
    if (preservedMeta.country || preservedMeta.label) nextMeta[newTag] = preservedMeta;
    else delete nextMeta[newTag];
    state.serverMeta = nextMeta;
    syncConfig(next);
    if (disabledUpdated && typeof saveDisabledRouteRules === 'function') saveDisabledRouteRules();
    if (state.activeServerTag === oldTag && oldTag !== newTag && typeof setActiveServerTag === 'function') setActiveServerTag(newTag);
    await persistServerMeta(nextMeta);
    state.message = oldTag === newTag
      ? `Сервер ${serverName(newTag)} обновлен в черновике`
      : `Сервер ${oldName} переименован в ${serverName(newTag)}, ссылки в правилах обновлены`;
    closeServerEditor();
  }

  function removeOutbound(index) {
    const outbound = configOutbounds()[index];
    const tag = outbound?.tag || '';
    const name = tag ? serverName(tag) : index + 1;
    if (['direct', 'block', 'dns-out'].includes(tag)) {
      state.message = 'Служебные направления direct, block и dns-out лучше не удалять';
      render();
      return;
    }
    const next = JSON.parse(JSON.stringify(state.config || {}));
    next.outbounds = configOutbounds().filter((_, itemIndex) => itemIndex !== index);
    if (tag && state.serverMeta?.[tag]) {
      const nextMeta = { ...(state.serverMeta || {}) };
      delete nextMeta[tag];
      state.serverMeta = nextMeta;
      persistServerMeta(nextMeta).catch(() => {});
    }
    syncConfig(next);
    state.message = `Сервер ${name} удален из черновика`;
    render();
  }

  async function routeAllToOutbound(tag, { apply = true } = {}) {
    if (state.configApplying) return;
    const name = serverName(tag);
    const beforeTargets = (state.config?.routing?.rules || []).map((rule) => ({ outboundTag: rule?.outboundTag, balancerTag: rule?.balancerTag }));
    state.pendingServerTag = tag;
    state.message = `Подключаю ${name}: меняю основное proxy-направление...`;
    render();
    const change = setActiveProxyDraft(tag);
    const after = proxyRuleStrategyStats(tag);
    const nextRules = state.config?.routing?.rules || [];
    const switched = change?.changedExisting ?? beforeTargets.filter((rule, index) => rule.outboundTag !== nextRules[index]?.outboundTag || rule.balancerTag !== nextRules[index]?.balancerTag).length;
    const added = change?.addedCatchAll ?? Math.max(0, nextRules.length - beforeTargets.length);
    const counts = `Переключено существующих правил: ${switched}; добавлено правил по умолчанию: ${added}`;
    const pinned = after.pinned ? `, закрепленных на других серверах не тронуто: ${after.pinned}` : '';
    if (!apply) {
      state.pendingServerTag = '';
      state.message = `Основное proxy-направление теперь ведет в ${name}. ${counts}${pinned}`;
      render();
      return;
    }
    state.message = `Подключаю ${name}: меняю proxy-направление, записываю config.json и перезапускаю Xray...`;
    render();
    try {
      await applyConfig({
        successMessage: `Подключен ${name}. ${counts}${pinned}`
      });
    } finally {
      state.pendingServerTag = '';
      render();
    }
  }

  async function checkServers(tags = [], options = {}) {
    if (state.serverChecking) return;
    const startedAt = Date.now();
    const renderAfter = options.renderAfter !== false;
    const requestedTags = tags.length
      ? tags
      : proxyOutbounds().map((outbound) => outbound?.tag).filter(Boolean);
    state.serverChecking = true;
    state.serverCheckingTags = requestedTags;
    state.message = requestedTags.length === 1 ? 'Проверяю выбранный прокси...' : 'Проверяю все прокси...';
    if (renderAfter) render();
    try {
      const result = await request('/api/outbounds/check', {
        method: 'POST',
        body: JSON.stringify({
          tags: requestedTags,
          timeoutMs: Number(state.serverCheckTimeout) || 5000,
          attempts: Number(state.serverCheckAttempts) || 1,
          mode: state.serverCheckMode,
          url: state.serverCheckUrl
        })
      });
      const results = result.results || [];
      if (result.ok === false && !results.length) throw new Error(result.error || 'Сервер не вернул результаты');
      for (const item of results) {
        if (item.tag) state.serverChecks[item.tag] = item;
      }
      const alive = results.filter((item) => item.ok).length;
      const tcpOnly = (result.mode || state.serverCheckMode) === 'endpoint';
      state.serverCheckHistory = [
        {
          at: new Date().toISOString(),
          total: results.length,
          alive,
          results
        },
        ...state.serverCheckHistory
      ].slice(0, 12);
      const summary = requestedTags.length === 1 && results.length === 1
        ? (tcpOnly ? (alive ? 'TCP-порт открыт' : 'TCP-порт не подтвердился') : (alive ? 'Туннель доступен' : 'Туннель не подтвердился'))
        : `Проверено серверов: ${results.length}, ${tcpOnly ? 'открыт TCP-порт' : 'работает туннель'} у ${alive}`;
      state.message = [result.ok === false ? result.error : '', summary, result.saved === false ? 'Историю проверок не удалось записать.' : ''].filter(Boolean).join(' ');
    } catch (error) {
      state.message = `Проверка прокси не завершилась: ${error.message || error}`;
    } finally {
      await keepOperationVisible(startedAt);
      state.serverChecking = false;
      state.serverCheckingTags = [];
      if (renderAfter) render();
    }
  }

  async function saveServerCheckHistorySettings() {
    if (state.serverCheckHistorySaving) return;
    state.serverCheckHistorySaving = true;
    render();
    try {
      const result = await request('/api/outbounds/check-history/settings', {
        method: 'POST',
        body: JSON.stringify({
          limit: Math.max(0, Number(state.serverCheckHistoryLimit) || 0),
          retentionHours: Math.max(1, Number(state.serverCheckHistoryRetentionHours) || 168)
        })
      });
      if (!result?.ok) throw new Error(result?.error || 'Не удалось сохранить настройки истории проверок');
      state.serverCheckHistoryEdited = false;
      if (result?.settings) {
        state.serverCheckHistoryLimit = String(result.settings.limit ?? state.serverCheckHistoryLimit);
        state.serverCheckHistoryRetentionHours = String(result.settings.retentionHours ?? state.serverCheckHistoryRetentionHours);
      }
      if (result?.history && typeof result.history === 'object') {
        state.serverCheckHistoryByTag = result.history;
      }
      state.message = 'История проверок серверов сохранена';
    } catch (error) {
      state.message = error.message;
    } finally {
      state.serverCheckHistorySaving = false;
      render();
    }
  }

  async function fallbackSubscriptionPool(tag) {
    if (!tag || subscriptionFallbackAbort) return;
    const pool = (state.subscriptionPools || []).find((item) => item?.tag === tag);
    const total = Array.isArray(pool?.candidates) ? pool.candidates.length : Number(pool?.count || 0);
    const controller = new AbortController();
    subscriptionFallbackAbort = controller;
    const current = () => controller === subscriptionFallbackAbort;
    state.subscriptionFallbackTag = tag;
    state.subscriptionFallbackStartedAt = Date.now();
    state.subscriptionFallbackTotal = total;
    state.subscriptionFallbackChecked = 0;
    state.subscriptionFallbackCurrent = '';
    state.subscriptionFallbackMessage = total
      ? `Проверяю туннели кандидатов по очереди: до ${total}`
      : 'Проверяю туннели подписки';
    render();
    let polling = false;
    subscriptionFallbackTimer = setInterval(() => {
      if (!current() || polling) return;
      polling = true;
      state.subscriptionFallbackTick += 1;
      request(`/api/subscriptions/fallback-progress?tag=${encodeURIComponent(tag)}`, { signal: controller.signal })
        .then((progress) => {
          if (!current() || !progress?.active || state.subscriptionFallbackTag !== tag) return;
          state.subscriptionFallbackChecked = Number(progress.checked || 0);
          state.subscriptionFallbackTotal = Number(progress.total || state.subscriptionFallbackTotal || 0);
          state.subscriptionFallbackCurrent = [progress.currentTag ? serverName(progress.currentTag) : '', progress.currentAddress, progress.currentPort ? `:${progress.currentPort}` : '']
            .filter(Boolean)
            .join(' ');
          render();
        })
        .catch(() => {})
        .finally(() => { polling = false; });
    }, 1000);
    try {
      const result = await request('/api/subscriptions/fallback', {
        method: 'POST',
        signal: controller.signal,
        body: JSON.stringify({
          tag,
          url: state.serverCheckUrl,
          timeoutMs: Math.max(5000, Number(state.serverCheckTimeout) || 5000),
          attempts: Math.max(3, Number(state.serverCheckAttempts) || 3),
          restart: true
        })
      });
      if (!current()) return;
      state.message = result.ok
        ? `Подписка ${serverName(tag)}: выбран ${candidateName(result.selected, 'новый сервер')}`
        : `Подписка ${serverName(tag)}: ${result.error || 'доступный сервер не найден'}`;
      rememberSubscriptionCandidateChecks(tag, result.results || []);
      await persistPoolActiveCandidateMeta(result, tag);
      if (!current()) return;
      await refresh({ slices: ['subscriptions', 'config', 'status', 'serverMeta'] });
    } catch (error) {
      if (!current()) return;
      if (error?.name === 'AbortError') {
        state.message = `Поиск доступного сервера подписки ${serverName(tag)} остановлен`;
        render();
        return;
      }
      throw error;
    } finally {
      if (current()) {
        clearSubscriptionFallbackState();
        render();
      }
    }
  }

  function cancelSubscriptionFallback() {
    if (!subscriptionFallbackAbort) return;
    subscriptionFallbackAbort.abort();
  }

  async function selectSubscriptionCandidate(tag, index) {
    if (!tag) return;
    const result = await request('/api/subscriptions/select', {
      method: 'POST',
      body: JSON.stringify({ tag, index: Number(index), restart: true })
    });
    state.message = result.ok
      ? `Подписка ${serverName(tag)}: выбран ${candidateName(result.selected, 'сервер')}`
      : `Подписка ${serverName(tag)}: ${result.error || 'не удалось выбрать сервер'}`;
    await persistPoolActiveCandidateMeta(result, tag);
    await refresh({ slices: ['subscriptions', 'config', 'status', 'serverMeta'] });
  }

  async function checkSubscriptionCandidate(tag, index) {
    if (!tag) return;
    const numericIndex = Number(index);
    if (!Number.isInteger(numericIndex) || numericIndex < 0) return;
    const key = `${tag}:${numericIndex}`;
    if (state.subscriptionCandidateChecking) return;
    state.subscriptionCandidateChecking = key;
    state.subscriptionCandidateError = null;
    render();
    try {
      const result = await request('/api/subscriptions/check-candidate', {
        method: 'POST',
        body: JSON.stringify({
          tag,
          index: numericIndex,
          mode: state.serverCheckMode,
          url: state.serverCheckUrl,
          timeoutMs: Number(state.serverCheckTimeout) || 5000,
          attempts: Number(state.serverCheckAttempts) || 1
        })
      });
      if (result?.result) {
        rememberSubscriptionCandidateChecks(tag, [result.result]);
        const label = candidateName(result.result, numericIndex + 1);
        const tcpOnly = (result.result.method || state.serverCheckMode) === 'endpoint';
        state.message = result.result.ok
          ? `${label} · ${tcpOnly ? 'TCP открыт' : 'туннель доступен'}`
          : `${label} · ${result.result.error || (tcpOnly ? 'TCP не подтверждён' : 'туннель не подтверждён')}`;
      } else {
        throw new Error(result?.error || `Не удалось проверить сервер подписки ${serverName(tag)}`);
      }
    } catch (error) {
      state.message = error.message;
      state.subscriptionCandidateError = { key, text: error.message };
    } finally {
      state.subscriptionCandidateChecking = '';
      render();
    }
  }

  async function refreshSubscriptionPool(tag) {
    if (!tag) return;
    const result = await request('/api/subscriptions/refresh', {
      method: 'POST',
      body: JSON.stringify({ tag, applyActive: true, restart: true })
    });
    const activeApplied = Number(result?.activeApply?.updated || 0);
    state.message = result.ok
      ? `Подписка ${serverName(tag)}: обновлено серверов ${result.before} → ${result.count}${activeApplied ? ', активный proxy обновлен в Xray' : ''}${result.activeMissing ? ', активный сервер исчез из подписки' : ''}`
      : `Подписка ${serverName(tag)}: ${result.error || 'не удалось обновить список серверов'}`;
    await persistPoolActiveCandidateMeta(result, tag);
    await refresh({ slices: ['subscriptions', 'config', 'status', 'serverMeta'] });
  }

  async function refreshAllSubscriptions() {
    const result = await request('/api/subscriptions/refresh-all', {
      method: 'POST',
      body: JSON.stringify({ applyActive: true, restart: true })
    });
    state.subscriptionSchedule = result.schedule || state.subscriptionSchedule;
    const missing = Array.isArray(result.results) ? result.results.filter((item) => item?.activeMissing).length : 0;
    const activeApplied = Number(result?.activeApply?.updated || 0);
    state.message = result.ok
      ? `Подписки обновлены: ${result.updated || 0} из ${result.total || 0}${activeApplied ? `, активных proxy в Xray: ${activeApplied}` : ''}${missing ? `, активных исчезло: ${missing}` : ''}`
      : `Подписки обновлены с ошибками: ${result.updated || 0} из ${result.total || 0}, ошибок ${result.failed || 0}${activeApplied ? `, активных proxy в Xray: ${activeApplied}` : ''}${missing ? `, активных исчезло: ${missing}` : ''}`;
    await refresh({ slices: ['subscriptions', 'config', 'status', 'serverMeta'] });
  }

  async function saveSubscriptionSchedule(options = {}) {
    const enabled = typeof options.enabled === 'boolean'
      ? options.enabled
      : Boolean(document.querySelector('#subscriptionScheduleEnabled')?.checked);
    const time = options.time || document.querySelector('#subscriptionScheduleTime')?.value || state.subscriptionSchedule?.time || '04:10';
    const result = await request('/api/subscriptions/schedule', {
      method: 'POST',
      body: JSON.stringify({ enabled, time })
    });
    state.subscriptionSchedule = result.schedule || state.subscriptionSchedule;
    state.message = result.ok
      ? `Расписание подписок сохранено: ${enabled ? `ежедневно в ${state.subscriptionSchedule?.time || time}` : 'выключено'}`
      : `Не удалось сохранить расписание подписок: ${result.stderr || result.error || 'ошибка cron'}`;
    await refresh({ slices: ['subscriptions'] });
  }

  async function setSubscriptionScheduleEnabled(enabled) {
    return saveSubscriptionSchedule({ enabled: Boolean(enabled) });
  }

  async function exportSubscriptionCandidates(tag, indexes = [], { all = false } = {}) {
    if (!tag) return;
    const result = await request('/api/subscriptions/export', {
      method: 'POST',
      body: JSON.stringify({ tag, indexes, all })
    });
    if (!result?.ok || !Array.isArray(result.outbounds) || !result.outbounds.length) {
      state.message = `Подписка ${serverName(tag)}: ${result?.error || 'серверы не выбраны'}`;
      render();
      return;
    }
    syncConfig(mergeSubscriptionOutbounds(state.config, result.outbounds));
    const inferred = await persistInferredServerMeta(result.outbounds);
    state.message = `Подписка ${serverName(tag)}: добавлено в черновик прокси-серверов: ${result.outbounds.length}`;
    if (inferred) state.message += `, флагов определено: ${inferred}`;
    render();
  }

  async function deleteSubscriptionPool(tag) {
    if (!tag) return;
    if (!confirm(`Удалить подписку ${serverName(tag)}? Сервер в профиле и правила маршрутизации останутся на месте.`)) return;
    const result = await request('/api/subscriptions/delete', {
      method: 'POST',
      body: JSON.stringify({ tag })
    });
    state.message = result.ok
      ? `Подписка ${serverName(tag)} удалена из списка. Сервер в профиле не удалялся.`
      : `Не удалось удалить подписку ${serverName(tag)}`;
    await refresh({ slices: ['subscriptions'] });
  }

  return {
    removeOutbound,
    openServerEditor,
    closeServerEditor,
    setServerEditCountry,
    updateServerEditField,
    saveServerEdit,
    persistServerMeta,
    routeAllToOutbound,
    checkServers,
    saveServerCheckHistorySettings,
    fallbackSubscriptionPool,
    resetSubscriptionFallback() {
      cancelSubscriptionFallback();
      clearSubscriptionFallbackState();
    },
    cancelSubscriptionFallback,
    selectSubscriptionCandidate,
    checkSubscriptionCandidate,
    refreshSubscriptionPool,
    refreshAllSubscriptions,
    saveSubscriptionSchedule,
    setSubscriptionScheduleEnabled,
    exportSubscriptionCandidates,
    deleteSubscriptionPool
  };
}
