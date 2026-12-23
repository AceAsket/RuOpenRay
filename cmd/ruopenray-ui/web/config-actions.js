import { configTestFailureDetails } from './xray-error-details.js';
import { recordServerValidation } from './server-validation-state.js';
import { createApplyOperationId, watchConfigApplyProgress } from './config-apply-progress.js';

export function createConfigActions({
  state,
  request,
  render,
  refresh,
  keepOperationVisible,
  recordXrayStatsSample,
  xrayStatsResetAtStorageKey,
  cancelServerDraftSave,
  scheduleServerDraftSave,
  syncConfig,
  activeProxyTag
}) {
  let applyGeneration = 0;
  let activeApplyProgress = null;

  async function testConfig() {
    const startedAt = Date.now();
    state.configTesting = true;
    const original = state.jsonDraft;
    const token = state.token;
    state.coreMigration = null;
    state.messageDetails = null;
    state.message = 'Проверяю конфигурацию Xray...';
    state.configTestLog = { ok: false, at: new Date().toISOString(), message: 'Проверка выполняется' };
    render();
    try {
      const config = materializeProxyAliases(JSON.parse(state.jsonDraft), activeProxyTag);
      const checkedCoreVersion = String(state.status?.core?.version || '').trim();
      const [result, analysis] = await Promise.all([
        request('/api/config/test', { method: 'POST', body: JSON.stringify({ config }) }),
        request('/api/config/analyze', { method: 'POST', body: JSON.stringify({ config }) })
      ]);
      if (token !== state.token || original !== state.jsonDraft) return;
      recordServerValidation(state, result, config, checkedCoreVersion);
      state.configAnalysis = analysis;
      if (result.geoStatus) {
        state.geoStatus = result.geoStatus;
      } else if (result.geoAudit) {
        state.geoStatus = { ...(state.geoStatus || {}), audit: result.geoAudit };
      }
      await keepOperationVisible(startedAt);
      if (token !== state.token || original !== state.jsonDraft) return;
      state.configTestLog = {
        ok: Boolean(result.ok),
        at: new Date().toISOString(),
        stdout: result.stdout || '',
        stderr: result.stderr || '',
        message: result.message || ''
      };
      state.message = configTestSummary(result, analysis);
      if (state.jsonDraft === original && state.token === token && result.ok && result.coreChanges?.length) {
        state.coreMigration = { original, token, version: checkedCoreVersion, changes: result.coreChanges, message: state.message };
      }
      state.messageDetails = configTestFailureDetails(result, analysis, state.message);
      const warnings = [result.stdout, result.stderr].join('\n').split(/\r?\n/).filter((line) => /\[warning\]/i.test(line));
      if (result.ok && warnings.length) {
        state.messageDetails = {
          forMessage: state.message, summary: `Предупреждения Xray (${warnings.length})`,
          technical: state.privacyMode ? 'Подробности скрыты в режиме приватности.' : warnings.join('\n')
        };
      }
    } catch (error) {
      if (token !== state.token) return;
      state.message = `Проверка не завершена: ${error.message}`;
      state.messageDetails = null;
      state.configTestLog = { ok: false, at: new Date().toISOString(), message: state.message };
    } finally {
      if (token === state.token) {
        state.configTesting = false;
        render();
      }
    }
  }

  async function applyConfig(options = {}) {
    const token = state.token;
    const startedAt = Date.now();
    if (typeof cancelServerDraftSave === 'function') await cancelServerDraftSave();
    if (state.token !== token) return;
    const expectedDraftRevision = state.serverDraftRevision || '';
    const generation = ++applyGeneration;
    activeApplyProgress?.stop();
    let progress = null;
    state.configApplying = true;
    state.messageDetails = null;
    state.configTestLog = null;
    state.message = options.progressMessage || state.message || 'Проверяю и применяю конфигурацию Xray...';
    render();
    try {
      const parsed = materializeProxyAliases(JSON.parse(state.jsonDraft), activeProxyTag);
      const checkedCoreVersion = String(state.status?.core?.version || '').trim();
      const sessionToken = String(state.token || '');
      const operationId = typeof options.onProgress === 'function' ? createApplyOperationId() : '';
      let result;
      try {
        const applyBody = { config: parsed, expectedDraftRevision };
        if (state.activeConfigRevision) applyBody.expectedConfigRevision = state.activeConfigRevision;
        if (operationId) applyBody.operationId = operationId;
        const pending = request('/api/config/apply', { method: 'POST', body: JSON.stringify(applyBody) });
        if (operationId) {
          progress = watchConfigApplyProgress({ operationId, request, onProgress: options.onProgress,
            isCurrent: () => generation === applyGeneration && String(state.token || '') === sessionToken
              && String(state.status?.core?.version || '').trim() === checkedCoreVersion });
          activeApplyProgress = progress;
        }
        result = await pending;
        if (token !== state.token || generation !== applyGeneration) return;
        progress?.observe(result?.progress);
        if (result?.ok !== true) {
          throw Object.assign(new Error(result?.error || result?.restart?.stderr || result?.restart?.message || 'Не удалось применить конфигурацию. Черновик сохранён.'), { payload: result });
        }
      } catch (error) {
        if (token !== state.token || generation !== applyGeneration) return;
        const payload = error.payload;
        progress?.observe(payload?.progress);
        if (error.status === 409 && payload?.conflict === true) state.activeConfigConflict = true;
        if (payload?.test && typeof payload.test === 'object') recordServerValidation(state, payload.test, parsed, checkedCoreVersion);
        const failure = configApplyFailure(error);
        state.message = failure.message;
        state.messageDetails = failure.details;
        state.lastApplyBackup = payload?.backup || state.lastApplyBackup;
        if (payload?.test && typeof payload.test === 'object') {
          state.configTestLog = { ...payload.test, at: new Date().toISOString() };
          state.configAnalysis = payload.analysis || payload.test.analysis || null;
        }
        error.message = state.message;
        throw error;
      }
      if (result.test && typeof result.test === 'object') recordServerValidation(state, result.test, parsed, checkedCoreVersion);
      state.appliedConfigText = JSON.stringify(parsed, null, 2);
      state.jsonDraft = state.appliedConfigText;
      state.serverDraftExists = Boolean(result.draft?.exists);
      state.serverDraftRevision = result.draft?.revision || '';
      if (typeof result.draft?.activeRevision === 'string' && result.draft.activeRevision) {
        state.activeConfigRevision = result.draft.activeRevision;
        state.activeConfigConflict = false;
      }
      state.serverDraftSavedAt = '';
      state.serverDraftError = '';
      state.configAnalysis = result.analysis || null;
      state.lastApplyBackup = result.backup || state.lastApplyBackup;
      state.message = result.restart?.mode === 'hot-routing' ? result.restart.stdout
        : options.successMessage || result.restart?.stdout || result.test?.stdout || 'Конфигурация применена';
      state.messageDetails = null;
      if (options.refreshAfter !== false) await refresh({ renderAfter: false });
      if (typeof options.onProgress !== 'function') await keepOperationVisible(startedAt, 900);
      return result;
    } finally {
      progress?.stop();
      if (activeApplyProgress === progress) activeApplyProgress = null;
      if (generation === applyGeneration) {
        state.configApplying = false;
        if (token === state.token) render();
      }
    }
  }

  async function setXrayStats(enabled) {
    const result = await request('/api/xray/stats/settings', {
      method: 'POST',
      body: JSON.stringify({ enabled })
    });
    state.lastApplyBackup = result.backup || state.lastApplyBackup;
    state.configAnalysis = result.analysis || state.configAnalysis;
    if (result?.ok === false) {
      state.message = result.stderr || result.error || result.restart?.stderr || 'Не удалось изменить настройки статистики Xray';
      render();
      return;
    }
    state.xrayTrafficHistory = [];
    state.message = enabled
      ? 'Статистика Xray включена, сервис перезапущен'
      : 'Статистика Xray выключена, сервис перезапущен';
    await refresh({ slices: ['status', 'config'] });
  }

  async function resetXrayStats() {
    if (!confirm('Сбросить счетчики Xray? Это обнулит только статистику трафика в панели и не перезапустит Xray.')) return;
    const result = await request('/api/xray/stats/reset', { method: 'POST', body: JSON.stringify({}) });
    state.xrayTrafficHistory = [];
    state.xrayStatsResetAt = new Date().toISOString();
    globalThis.localStorage?.setItem(xrayStatsResetAtStorageKey, state.xrayStatsResetAt);
    state.status = { ...(state.status || {}), xrayStats: result };
    recordXrayStatsSample(state.status);
    state.message = result.ok ? 'Счетчики Xray сброшены' : (result.stderr || 'Не удалось сбросить счетчики Xray');
    render();
  }

  async function analyzeConfig() {
    const parsed = materializeProxyAliases(JSON.parse(state.jsonDraft), activeProxyTag);
    state.configAnalysis = await request('/api/config/analyze', { method: 'POST', body: JSON.stringify({ config: parsed }) });
    const errors = state.configAnalysis.errors?.length || 0;
    const warnings = state.configAnalysis.warnings?.length || 0;
    state.message = `Проверка правил: ошибок ${errors}, предупреждений ${warnings}`;
    render();
  }

  async function restoreLatestBackup() {
    const result = await request('/api/backup/restore', { method: 'POST', body: JSON.stringify({ path: state.lastApplyBackup || '' }) });
    state.configAnalysis = result.analysis || null;
    state.message = result.ok ? `Откат выполнен: ${result.path}` : result.stderr || 'Откат не удался';
    await refresh();
  }

  function downloadConfig({ anonymized = false } = {}) {
    let config;
    try {
      config = JSON.parse(state.jsonDraft || '{}');
    } catch (error) {
      state.message = `Не удалось скачать config: JSON сейчас невалидный (${error.message})`;
      render();
      return;
    }
    const payload = anonymized ? anonymizeConfig(config) : config;
    const suffix = anonymized ? 'anonymized' : 'full';
    const filename = `ruopenray-config-${suffix}-${dateTimeStamp()}.json`;
    downloadJSON(filename, payload);
    state.message = anonymized
      ? 'Скачан обезличенный config: адреса серверов, теги proxy и ключи заменены масками'
      : 'Скачан полный config Xray';
    render();
  }

  async function fixCoreSettings() {
    const plan = state.coreMigration;
    const current = () => plan && state.coreMigration === plan && plan.original === state.jsonDraft &&
      plan.token === state.token && plan.version === String(state.status?.core?.version || '').trim();
    if (!current()) throw new Error('Черновик или версия Xray изменились. Повторите проверку.');
    const config = materializeProxyAliases(JSON.parse(plan.original), activeProxyTag);
    const result = await request('/api/config/test', {
      method: 'POST', body: JSON.stringify({ config, prepareMigration: true })
    });
    if (!current()) throw new Error('Черновик изменился. Повторите проверку.');
    if (!result.ok || !result.config) throw new Error(result.error || result.stderr || 'Повторите проверку конфигурации Xray.');
    state.coreMigration = null;
    syncConfig(result.config);
    state.message = 'Настройки Xray обновлены в черновике. Проверьте и примените изменения.';
    render();
  }

  async function enableHotRouting() {
    const original = state.jsonDraft;
    const token = state.token;
    const result = await request('/api/config/routing-api', { method: 'POST', body: JSON.stringify({ config: JSON.parse(original) }) });
    if (state.jsonDraft !== original || state.token !== token) throw new Error('Черновик изменился во время подготовки API. Повторите действие.');
    if (!result?.ok || !result.config) throw new Error(result?.error || 'Не удалось подготовить локальный API');
    if (typeof syncConfig === 'function') syncConfig(result.config);
    else {
      state.config = result.config;
      state.jsonDraft = JSON.stringify(result.config, null, 2);
      scheduleServerDraftSave?.(result.config);
    }
    state.message = 'Локальный API подготовлен в черновике. Примените изменения один раз с перезапуском Xray.';
    render();
  }

  return {
    enableHotRouting,
    fixCoreSettings,
    testConfig,
    applyConfig,
    setXrayStats,
    resetXrayStats,
    analyzeConfig,
    restoreLatestBackup,
    downloadConfig,
    downloadAnonymizedConfig: () => downloadConfig({ anonymized: true })
  };
}

function materializeProxyAliases(config, activeProxyTag) {
  const next = JSON.parse(JSON.stringify(config || {}));
  const outbounds = Array.isArray(next.outbounds) ? next.outbounds : [];
  removeTransparentCatchAllRules(next);
  if (outbounds.some((outbound) => outbound?.tag === 'proxy')) return next;
  const systemTags = new Set(['direct', 'block', 'dns-out', 'ruopenray-api']);
  const replacement = typeof activeProxyTag === 'function'
    ? String(activeProxyTag() || '').trim()
    : '';
  const fallback = replacement || String(outbounds.find((outbound) => {
    const tag = String(outbound?.tag || '').trim();
    return tag && !systemTags.has(tag) && !['freedom', 'blackhole', 'dns'].includes(outbound?.protocol);
  })?.tag || '').trim();
  if (!fallback) return next;
  const rules = Array.isArray(next.routing?.rules) ? next.routing.rules : [];
  for (const rule of rules) {
    if (rule && rule.outboundTag === 'proxy') rule.outboundTag = fallback;
  }
  return next;
}

function removeTransparentCatchAllRules(config) {
  const rules = Array.isArray(config?.routing?.rules) ? config.routing.rules : [];
  if (!rules.length) return;
  config.routing.rules = rules.filter((rule) => !isTransparentCatchAllRoute(rule));
}

function isTransparentCatchAllRoute(rule) {
  if (!Array.isArray(rule?.inboundTag) || !rule.inboundTag.includes('transparent_ipv4')) return false;
  return !(
    (Array.isArray(rule.domain) && rule.domain.length) ||
    (Array.isArray(rule.ip) && rule.ip.length) ||
    (Array.isArray(rule.source) && rule.source.length) ||
    rule.network ||
    rule.port ||
    rule.balancerTag
  );
}

function configTestSummary(result = {}, analysis = {}) {
  const errors = Array.isArray(analysis.errors) ? analysis.errors.length : 0;
  const warnings = Array.isArray(analysis.warnings) ? analysis.warnings.length : 0;
  const geoMissing = Number(result.geoAudit?.summary?.missing || 0);
  const geoTotal = Number(result.geoAudit?.summary?.total || 0);
  if (geoMissing > 0) return `Конфигурация не прошла Geo Doctor: проблем ${geoMissing} из ${geoTotal || geoMissing}`;
  if (result.ok) {
    if (result.coreChanges?.length) return 'Xray принял конфигурацию после преобразования настроек. При применении панель выполнит перенос автоматически.';
    if (warnings > 0) return `Конфигурация корректна, но есть предупреждения: ${warnings}`;
    return 'Конфигурация корректна. Xray принял черновик без ошибок.';
  }
  if (errors > 0) return `Конфигурация не прошла проверку: ошибок ${errors}`;
  return 'Конфигурация не прошла проверку. Подробности сохранены в техническом выводе.';
}

function configApplyFailure(error) {
  const payload = error?.payload;
  if (payload?.test && payload.test.ok !== true) {
    const analysis = payload.analysis || payload.test.analysis || {};
    const message = `${configTestSummary(payload.test, analysis)} Применение остановлено; черновик сохранён.`;
    return { message, details: configTestFailureDetails(payload.test, analysis, message) };
  }
  if (payload?.restart && payload.restart.ok !== true) {
    const reason = payload.error || payload.restart.stderr || payload.restart.message || 'Сервис не подтвердил запуск';
    const hotRouting = payload.restart.mode === 'hot-routing';
    const message = `${hotRouting ? 'Не удалось применить правила без перезапуска Xray' : 'Не удалось перезапустить Xray'}: ${reason}. Черновик сохранён.`;
    const rollback = payload.restart.rollback;
    const recovery = rollback?.ok === true ? 'Предыдущая конфигурация восстановлена.'
      : rollback?.ok === false ? 'Не удалось подтвердить восстановление предыдущей конфигурации. Проверьте состояние Xray.' : '';
    return { message, details: {
      forMessage: message,
      summary: 'Показать причину',
      title: hotRouting ? 'Ошибка горячего применения правил' : 'Ошибка перезапуска Xray',
      body: [String(reason), recovery, 'Черновик сохранён.'].filter(Boolean).join('\n'),
      technical: JSON.stringify(payload.restart, null, 2)
    } };
  }
  if (error?.status === 409 && payload?.conflict === true) {
    const message = String(payload?.error || 'Активная конфигурация изменилась. Загрузите изменения перед применением; ваш черновик сохранён.');
    return { message, details: {
      forMessage: message,
      summary: 'Технические подробности',
      title: 'Конфликт версий конфигурации',
      body: 'Конфигурация на роутере изменилась после последней загрузки. Ваш черновик сохранён — нажмите «Загрузить актуальный черновик», чтобы синхронизироваться с роутером перед применением.',
      technical: JSON.stringify(payload, null, 2)
    } };
  }
  const hasResponse = typeof error?.status === 'number' || payload !== undefined;
  const reason = String(payload?.error || error?.message || 'Неизвестная ошибка');
  const message = hasResponse ? reason : `Не получен результат применения: ${reason}. Черновик сохранён.`;
  return { message, details: {
    forMessage: message,
    summary: 'Подробности применения',
    title: hasResponse ? 'Применение не завершено' : 'Не получен результат применения',
    body: hasResponse
      ? 'Черновик сохранён в панели. Ниже приведён ответ сервера.'
      : 'Черновик сохранён в панели. Проверьте состояние Xray перед повторной попыткой: запрос мог выполниться на роутере.',
    technical: payload === undefined ? reason : typeof payload === 'string' ? payload : JSON.stringify(payload, null, 2)
  } };
}

function dateTimeStamp(date = new Date()) {
  const pad = (value) => String(value).padStart(2, '0');
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}-${pad(date.getHours())}-${pad(date.getMinutes())}-${pad(date.getSeconds())}`;
}

export function anonymizeConfig(config) {
  const cloned = JSON.parse(JSON.stringify(config || {}));
  const tagMap = new Map();
  const systemTags = new Set(['direct', 'block', 'dns-out', 'ruopenray-api']);
  let proxyIndex = 1;

  for (const outbound of Array.isArray(cloned.outbounds) ? cloned.outbounds : []) {
    const tag = String(outbound?.tag || '');
    if (!tag || systemTags.has(tag)) continue;
    tagMap.set(tag, `proxy-${proxyIndex}`);
    outbound.tag = `proxy-${proxyIndex}`;
    proxyIndex += 1;
  }

  const masked = redactConfigValue(cloned, tagMap);
  masked._ruopenray_export = {
    anonymized: true,
    note: 'Sensitive server addresses, credentials and user proxy tags were masked by RuOpenRay UI.'
  };
  return masked;
}

function redactConfigValue(value, tagMap, key = '', parentKey = '') {
  if (Array.isArray(value)) {
    return value.map((item) => redactConfigValue(item, tagMap, key, parentKey));
  }
  if (!value || typeof value !== 'object') {
    if (typeof value === 'string') return redactString(value, key, parentKey, tagMap);
    return value;
  }
  const out = {};
  for (const [rawKey, rawValue] of Object.entries(value)) {
    if (key === 'dns' && rawKey === 'hosts') {
      out[rawKey] = {};
    } else if (isSensitiveKey(rawKey, key)) {
      out[rawKey] = maskedValue(rawValue, rawKey);
    } else {
      out[rawKey] = redactConfigValue(rawValue, tagMap, rawKey, key);
    }
  }
  return out;
}

function redactString(value, key, parentKey, tagMap) {
  if (tagMap.has(value)) return tagMap.get(value);
  if (key === 'selector' && value) {
    for (const [originalTag, replacement] of tagMap.entries()) {
      if (originalTag.startsWith(value)) return replacement;
    }
  }
  // DNS servers can be plain URL strings, including Basic Auth credentials.
  // Redact URLs wherever they occur, independently of the containing key.
  if (/^[a-z][a-z0-9+.-]*:\/\//i.test(value)) {
    try {
      const url = new URL(value);
      url.username = '';
      url.password = '';
      for (const name of new Set(url.searchParams.keys())) {
        if (isSensitiveKey(name, 'url') || /^(key|auth|credentials?|session|sig|signature)$/i.test(name)) {
          url.searchParams.set(name, '[masked]');
        }
      }
      return url.toString();
    } catch {
      return '[masked:url]';
    }
  }
  return value;
}

function isSensitiveKey(key, parentKey) {
  const normalized = String(key || '').toLowerCase().replace(/[-_]/g, '');
  if (['password', 'pass', 'secret', 'secretkey', 'endpoint', 'url', 'subscriptionurl', 'token', 'privatekey', 'publickey', 'presharedkey', 'shortid', 'shortids', 'spiderx', 'path',
    'servicename', 'user', 'username', 'email',
    'apikey', 'accesskey', 'accesskeyid', 'secretaccesskey', 'accesstoken', 'refreshtoken', 'clientsecret'].includes(normalized)) return true;
  if (['id', 'uuid', 'alterid'].includes(normalized)) return true;
  if (['address', 'server', 'servername', 'sni', 'host', 'dest'].includes(normalized)) return true;
  if (String(parentKey).toLowerCase() === 'headers'
    && ['host', 'authorization', 'proxyauthorization', 'cookie', 'setcookie', 'xapikey', 'xauthtoken'].includes(normalized)) return true;
  return false;
}

function maskedValue(value, key) {
  if (Array.isArray(value)) return value.map((item) => maskedValue(item, key));
  if (value && typeof value === 'object') return '[masked]';
  if (typeof value === 'number') return 0;
  if (typeof value === 'boolean') return value;
  return `[masked:${key}]`;
}

function downloadJSON(filename, payload) {
  const text = JSON.stringify(payload, null, 2);
  const blob = new Blob([text], { type: 'application/json;charset=utf-8' });
  const url = URL.createObjectURL(blob);
  const link = document.createElement('a');
  link.href = url;
  link.download = filename;
  link.rel = 'noopener';
  document.body.appendChild(link);
  link.click();
  link.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}
