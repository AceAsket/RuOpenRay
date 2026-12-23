import { setAmneziaConfigExtra, setAmneziaConfigField } from './amnezia-config-editor.js';

export function createAmneziaActions({ state, request, render, syncConfig }) {
  function openAmneziaImportDialog() {
    state.amneziaProfileId = '';
    state.amneziaProfileName = 'AmneziaWG';
    state.amneziaConfigText = '';
    state.amneziaConfigLoaded = false;
    state.amneziaPreflight = null;
    state.amneziaImportDialog = true;
    state.message = '';
    render();
  }

  function closeAmneziaImportDialog() {
    state.amneziaImportDialog = false;
    state.message = '';
    render();
  }

  function updateAmneziaConfigField(input) {
    state.amneziaConfigText = setAmneziaConfigField(
      state.amneziaConfigText || '',
      input?.dataset?.amneziaSection || 'interface',
      input?.dataset?.amneziaField || '',
      input?.value || ''
    );
  }

  function updateAmneziaConfigExtra(textarea) {
    state.amneziaConfigText = setAmneziaConfigExtra(
      state.amneziaConfigText || '',
      textarea?.dataset?.amneziaExtra || 'interface',
      textarea?.value || ''
    );
  }

  function syncAmneziaStatus(result, { forcePool = false } = {}) {
    if (!result || typeof result !== 'object') return;
    state.amneziaStatus = result;
    if (state.status) state.status.amnezia = result;
    if (result.clientConfig?.preflight) state.amneziaPreflight = result.clientConfig.preflight;
    const profiles = result.clientConfig?.profiles || {};
    if (forcePool || !state.amneziaPoolEdited) {
      if (Array.isArray(profiles.selectedIds)) {
        state.amneziaSelectedProfileIds = profiles.selectedIds.filter(Boolean);
      } else if (Array.isArray(profiles.items)) {
        state.amneziaSelectedProfileIds = profiles.items.filter((item) => item.selected || item.active).map((item) => item.id).filter(Boolean);
      }
      if (profiles.strategy) state.amneziaPoolStrategy = profiles.strategy;
      if (profiles.mode) state.amneziaIntegrationMode = profiles.mode;
    }
    state.amneziaPolicyRules = Array.isArray(profiles.policyRules) ? profiles.policyRules : [];
  }

  async function refreshAmnezia({ silent = false } = {}) {
    if (!silent) {
      state.busyAction = 'refreshAmnezia';
      render();
    }
    try {
      const result = await request('/api/amnezia/status');
      syncAmneziaStatus(result);
      if (!silent) state.message = 'Статус AmneziaWG обновлен';
      return result;
    } finally {
      if (!silent && state.busyAction === 'refreshAmnezia') {
        state.busyAction = '';
        render();
      }
    }
  }

  async function loadAmneziaConfig() {
    state.busyAction = 'loadAmneziaConfig';
    render();
    try {
      const result = await request('/api/amnezia/config');
      state.amneziaConfigText = result?.config || '';
      const activeProfile = result?.profiles?.items?.find((item) => item.active);
      state.amneziaProfileId = activeProfile?.id || '';
      state.amneziaProfileName = activeProfile?.name || state.amneziaProfileName || 'AmneziaWG';
      if (Array.isArray(result?.profiles?.selectedIds)) state.amneziaSelectedProfileIds = result.profiles.selectedIds.filter(Boolean);
      if (result?.profiles?.strategy) state.amneziaPoolStrategy = result.profiles.strategy;
      if (result?.profiles?.mode) state.amneziaIntegrationMode = result.profiles.mode;
      state.amneziaPreflight = result?.preflight || result?.clientConfig?.preflight || null;
      state.amneziaConfigLoaded = true;
      state.amneziaImportDialog = true;
      state.message = result?.exists ? 'Конфиг AmneziaWG загружен в форму.' : 'Сохраненного конфига AmneziaWG пока нет.';
      render();
      return result;
    } finally {
      if (state.busyAction === 'loadAmneziaConfig') {
        state.busyAction = '';
        render();
      }
    }
  }

  async function saveAmneziaConfig() {
    const result = await request('/api/amnezia/config', {
      method: 'POST',
      body: JSON.stringify({ id: state.amneziaProfileId || '', config: state.amneziaConfigText || '', name: state.amneziaProfileName || 'AmneziaWG' })
    });
    if (!result?.ok) throw new Error(result?.error || 'Не удалось сохранить конфиг AmneziaWG');
    syncAmneziaStatus(result.status);
    const activeProfile = result.status?.clientConfig?.profiles?.items?.find((item) => item.active);
    state.amneziaProfileId = activeProfile?.id || state.amneziaProfileId || '';
    state.amneziaProfileName = activeProfile?.name || state.amneziaProfileName || 'AmneziaWG';
    state.amneziaConfigLoaded = true;
    state.amneziaImportDialog = false;
    state.message = 'Профиль AmneziaWG сохранен. Теперь можно проверить готовность и запустить туннель.';
    render();
  }

  async function deleteAmneziaConfig() {
    const result = await request('/api/amnezia/config/delete', { method: 'POST' });
    if (!result?.ok) throw new Error(result?.error || 'Не удалось удалить конфиг AmneziaWG');
    syncAmneziaStatus(result.status);
    state.amneziaConfigText = '';
    state.amneziaConfigLoaded = false;
    state.message = 'Конфиг AmneziaWG удален.';
    render();
  }

  async function loadAmneziaProfile(button) {
    const id = button?.dataset?.amneziaProfile || '';
    const result = await request('/api/amnezia/profile/load', {
      method: 'POST',
      body: JSON.stringify({ id })
    });
    if (!result?.ok) throw new Error(result?.error || 'Не удалось загрузить профиль AmneziaWG');
    state.amneziaConfigText = result.config || '';
    const profile = result.profiles?.items?.find((item) => item.id === id);
    state.amneziaProfileId = id;
    state.amneziaProfileName = profile?.name || state.amneziaProfileName || 'AmneziaWG';
    state.amneziaPreflight = result.preflight || null;
    state.amneziaConfigLoaded = true;
    state.amneziaImportDialog = true;
    state.message = 'Профиль AmneziaWG загружен в редактор.';
    render();
  }

  async function activateAmneziaProfile(button) {
    const id = button?.dataset?.amneziaProfile || '';
    const result = await request('/api/amnezia/profile/activate', {
      method: 'POST',
      body: JSON.stringify({ id })
    });
    if (!result?.ok) throw new Error(result?.error || 'Не удалось активировать профиль AmneziaWG');
    state.amneziaPoolEdited = false;
    syncAmneziaStatus(result.status, { forcePool: true });
    state.amneziaProfileId = id;
    if (!state.amneziaSelectedProfileIds.includes(id)) state.amneziaSelectedProfileIds = [...state.amneziaSelectedProfileIds, id].filter(Boolean);
    state.message = 'Профиль AmneziaWG выбран активным. Туннель не запускался.';
    render();
  }

  async function saveAmneziaProfilePool() {
    const result = await request('/api/amnezia/profile/pool', {
      method: 'POST',
      body: JSON.stringify({
        selectedIds: Array.isArray(state.amneziaSelectedProfileIds) ? state.amneziaSelectedProfileIds : [],
        strategy: state.amneziaPoolStrategy || 'single',
        mode: state.amneziaIntegrationMode || 'standby'
      })
    });
    if (!result?.ok) throw new Error(result?.error || 'Не удалось сохранить пул AmneziaWG');
    state.amneziaPoolEdited = false;
    syncAmneziaStatus(result.status, { forcePool: true });
    state.message = 'Пул профилей AmneziaWG сохранен.';
    render();
  }

  async function saveAmneziaPolicyRules(rules) {
    const result = await request('/api/amnezia/policy', {
      method: 'POST',
      body: JSON.stringify({ rules: Array.isArray(rules) ? rules : [] })
    });
    if (!result?.ok) throw new Error(result?.error || 'Не удалось сохранить правила AmneziaWG');
    syncAmneziaStatus(result.status);
    render();
    return result;
  }

  async function requestPolicyChange(path) {
    const result = await request(path, { method: 'POST' });
    if (!result?.needsConfirmation) return result;
    if (!window.confirm(result.error + '\nПродолжить изменение правил AmneziaWG?')) {
      throw new Error('Изменение правил отменено.');
    }
    return request(path, { method: 'POST', body: JSON.stringify({ compatConfirmed: true }) });
  }

  async function applyAmneziaPolicy() {
    const result = await requestPolicyChange('/api/amnezia/policy/apply');
    if (!result?.ok) throw new Error(result?.error || 'Не удалось применить AmneziaWG policy');
    syncAmneziaStatus(result.status);
    state.message = result.message || 'AmneziaWG policy применена.';
    render();
  }

  async function rollbackAmneziaPolicy() {
    const result = await requestPolicyChange('/api/amnezia/policy/rollback');
    if (!result?.ok) throw new Error(result?.error || 'Не удалось откатить AmneziaWG policy');
    syncAmneziaStatus(result.status);
    state.message = result.message || 'AmneziaWG policy снята.';
    render();
  }

  async function deleteAmneziaPolicyRule(button) {
    const id = button?.dataset?.amneziaPolicyDelete || '';
    if (!id) return;
    const rules = (Array.isArray(state.amneziaPolicyRules) ? state.amneziaPolicyRules : []).filter((rule) => rule?.id !== id);
    await saveAmneziaPolicyRules(rules);
    state.message = 'Правило AmneziaWG удалено.';
    render();
  }

  async function deleteAmneziaProfile(button) {
    const id = button?.dataset?.amneziaProfile || '';
    const result = await request('/api/amnezia/profile/delete', {
      method: 'POST',
      body: JSON.stringify({ id })
    });
    if (!result?.ok) throw new Error(result?.error || 'Не удалось удалить профиль AmneziaWG');
    syncAmneziaStatus(result.status);
    if (state.amneziaProfileId === id) {
      state.amneziaProfileId = '';
      state.amneziaConfigText = '';
    }
    state.message = 'Профиль AmneziaWG удален.';
    render();
  }

  async function checkAmneziaPreflight() {
    const result = await request('/api/amnezia/preflight', {
      method: 'POST',
      body: JSON.stringify({ id: state.amneziaProfileId || '', config: state.amneziaConfigText || '' })
    });
    if (!result?.ok) throw new Error(result?.error || 'Не удалось проверить AmneziaWG');
    state.amneziaPreflight = result.preflight || null;
    state.message = result.preflight?.ok ? 'AmneziaWG готов к запуску.' : 'Проверка нашла проблемы, которые мешают запуску.';
    render();
  }

  async function prepareAmnezia() {
    const result = await request('/api/amnezia/prepare', {
      method: 'POST',
      body: JSON.stringify({ id: state.amneziaProfileId || '', config: state.amneziaConfigText || '' })
    });
    if (!result?.ok) throw new Error(result?.error || 'Не удалось подготовить AmneziaWG');
    state.amneziaPreflight = result.preflight || null;
    state.message = result.message || 'Подготовка AmneziaWG проверена.';
    render();
  }

  async function checkAndStartAmnezia() {
    const result = await request('/api/amnezia/preflight', {
      method: 'POST',
      body: JSON.stringify({ id: state.amneziaProfileId || '', config: state.amneziaConfigText || '' })
    });
    if (!result?.ok) throw new Error(result?.error || 'Не удалось проверить AmneziaWG');
    state.amneziaPreflight = result.preflight || null;
    if (!result.preflight?.ok) {
      state.message = 'Запуск отменён: сначала исправьте отмеченные проблемы.';
      render();
      return;
    }
    await startAmnezia();
  }

  function activeAmneziaProfileSummary() {
    const profiles = state.amneziaStatus?.clientConfig?.profiles || {};
    const items = Array.isArray(profiles.items) ? profiles.items : [];
    const selected = Array.isArray(state.amneziaSelectedProfileIds) ? state.amneziaSelectedProfileIds : [];
    return items.find((item) => item.active) || items.find((item) => selected.includes(item.id)) || items[0] || null;
  }

  function amneziaXrayOutboundDraft() {
    return {
      tag: 'out-amnezia',
      protocol: 'freedom',
      settings: {},
      streamSettings: {
        sockopt: {
          mark: 0x52000000,
          domainStrategy: 'UseIP'
        }
      }
    };
  }

  function ensureAmneziaXrayOutboundDraft({ silent = false } = {}) {
    if (typeof syncConfig !== 'function') throw new Error('Редактор конфигурации не готов.');
    if (silent && (!state.config || !Object.keys(state.config).length)) return false;
    const profile = activeAmneziaProfileSummary();
    if (!profile) {
      if (silent) return false;
      throw new Error('Сначала сохраните или выберите профиль AmneziaWG.');
    }
    const next = JSON.parse(JSON.stringify(state.config || {}));
    next.outbounds = Array.isArray(next.outbounds) ? next.outbounds : [];
    const outbound = amneziaXrayOutboundDraft();
    const index = next.outbounds.findIndex((item) => item?.tag === outbound.tag);
    const existed = index >= 0;
    if (silent && existed) return false;
    if (index >= 0) {
      const existing = next.outbounds[index] && typeof next.outbounds[index] === 'object' ? next.outbounds[index] : {};
      const existingStream = existing.streamSettings && typeof existing.streamSettings === 'object' ? existing.streamSettings : {};
      const existingSockopt = existingStream.sockopt && typeof existingStream.sockopt === 'object' ? existingStream.sockopt : {};
      next.outbounds[index] = {
        ...existing,
        tag: outbound.tag,
        protocol: existing.protocol || outbound.protocol,
        settings: existing.settings && typeof existing.settings === 'object' ? existing.settings : outbound.settings,
        streamSettings: {
          ...existingStream,
          sockopt: {
            ...existingSockopt,
            mark: 0x52000000
          }
        }
      };
    } else {
      next.outbounds.push(outbound);
    }
    syncConfig(next);
    if (silent) return true;
    state.message = existed
      ? 'out-amnezia обновлен в черновике Xray. Его можно выбрать в маршрутизации.'
      : 'out-amnezia добавлен в черновик Xray. Его можно выбрать в маршрутизации.';
    render();
    return true;
  }

  async function prepareAmneziaXrayOutboundDraft() {
    return ensureAmneziaXrayOutboundDraft();
  }

  async function prepareAmneziaUserspace() {
    const result = await request('/api/amnezia/userspace/prepare', {
      method: 'POST',
      body: JSON.stringify({
        url: state.amneziaUserspaceUrl || '',
        sha256: state.amneziaUserspaceSha256 || ''
      })
    });
    if (!result?.ok) throw new Error(result?.error || 'Не удалось подготовить userspace backend');
    if (result.status?.amnezia || result.status?.clientConfig || result.status?.userspace) {
      syncAmneziaStatus(result.status);
    } else if (result.status) {
      const current = state.amneziaStatus || {};
      state.amneziaStatus = { ...current, userspace: result.status };
      if (state.status) state.status.amnezia = state.amneziaStatus;
    }
    state.message = result.message || 'Userspace backend AmneziaWG проверен.';
    render();
  }

  async function startAmnezia() {
    const result = await request('/api/amnezia/start', {
      method: 'POST',
      body: JSON.stringify({ id: state.amneziaProfileId || '', config: state.amneziaConfigText || '', backend: 'auto' })
    });
    if (!result?.ok) {
      if (result?.preflight) state.amneziaPreflight = result.preflight;
      throw new Error(result?.error || 'Не удалось запустить AmneziaWG');
    }
    if (result.preflight) state.amneziaPreflight = result.preflight;
    syncAmneziaStatus(result.status);
    state.message = result.message || 'AmneziaWG запущен.';
    render();
  }

  async function stopAmnezia() {
    const result = await requestPolicyChange('/api/amnezia/stop');
    if (!result?.ok) throw new Error(result?.error || 'Не удалось остановить AmneziaWG');
    syncAmneziaStatus(result.status);
    state.message = result.message || 'AmneziaWG остановлен.';
    render();
  }

  return {
    openAmneziaImportDialog,
    closeAmneziaImportDialog,
    updateAmneziaConfigField,
    updateAmneziaConfigExtra,
    refreshAmnezia,
    syncAmneziaStatus,
    loadAmneziaConfig,
    saveAmneziaConfig,
    deleteAmneziaConfig,
    loadAmneziaProfile,
    activateAmneziaProfile,
    saveAmneziaProfilePool,
    saveAmneziaPolicyRules,
    applyAmneziaPolicy,
    rollbackAmneziaPolicy,
    deleteAmneziaPolicyRule,
    deleteAmneziaProfile,
    checkAmneziaPreflight,
    checkAndStartAmnezia,
    prepareAmnezia,
    prepareAmneziaXrayOutboundDraft,
    prepareAmneziaUserspace,
    startAmnezia,
    stopAmnezia
  };
}
