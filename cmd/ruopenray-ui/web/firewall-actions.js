import { hydrateFirewallDraftFromStatus } from './firewall-state.js';

export function createFirewallActions({
  state,
  request,
  render,
  refresh = null,
  delay,
  firewallPayload,
  firewallCommands,
  firewallSafetyCheck,
  firewallReadyStatus
}) {
  async function applyFirewallWithRetry(attempts = 2, options = {}) {
    let lastResult = null;
    for (let attempt = 0; attempt < attempts; attempt += 1) {
      if (attempt > 0) await delay(1200);
      options.beforeAttempt?.();
      const payload = firewallPayload();
      if (options.compatConfirmed) payload.compatConfirmed = true;
      lastResult = await request('/api/firewall/apply', {
        method: 'POST',
        body: JSON.stringify(payload)
      });
      state.firewallStatus = lastResult.status || lastResult;
      if (lastResult?.needsConfirmation) return lastResult;
      if (lastResult.ok && firewallReadyStatus(state.firewallStatus)) return lastResult;

      await delay(800);
      const status = await request('/api/firewall/status').catch(() => null);
      if (status) state.firewallStatus = status;
      if (firewallReadyStatus(state.firewallStatus)) {
        return { ok: true, status: state.firewallStatus, retried: attempt > 0 };
      }
    }
    return lastResult || { ok: false, status: state.firewallStatus };
  }

  async function applyFirewall(options = {}) {
    const safety = typeof firewallSafetyCheck === 'function' ? firewallSafetyCheck() : null;
    if (safety?.hasDanger && !state.firewallSafetyAccepted) {
      state.message = 'Firewall не применен: подтвердите опасные правила в блоке безопасности.';
      render();
      return;
    }
    const busyAction = options.busyAction || 'applyFirewall';
    state.firewallSaving = true;
    state.busyAction = busyAction;
    state.busyLabel = options.busyLabel || '';
    render();
    try {
      let result = await applyFirewallWithRetry(options.attempts || 3, { compatConfirmed: options.compatConfirmed });
      if (result?.needsConfirmation && !options.compatConfirmed) {
        state.firewallGeoExpansion = result?.geoExpansion || null;
        state.firewallPreflightPrompt = {
          preflight: result.preflight || {},
          attempts: options.attempts || 3,
          successMessage: options.successMessage || '',
          busyAction,
          busyLabel: options.busyLabel || ''
        };
        state.message = result.error || 'Найдены сторонние правила перехвата. Проверьте предупреждение перед применением.';
        return result;
      }
      state.firewallGeoExpansion = result?.geoExpansion || null;
      const ready = firewallReadyStatus(state.firewallStatus);
      state.message = result.ok && ready
        ? (options.successMessage || 'Firewall-правила применены и сохранены для автозагрузки')
        : (result.error || 'Не удалось применить перехват');
      return result;
    } finally {
      state.firewallSaving = false;
      if (state.busyAction === busyAction) state.busyAction = '';
      state.busyLabel = '';
      render();
    }
  }

  async function disableFirewall() {
    state.firewallSaving = true;
    state.busyAction = 'disableFirewall';
    render();
    try {
      const result = await request('/api/firewall/disable', { method: 'POST' });
      state.firewallStatus = result.status || result;
      state.message = result.ok ? 'Firewall-правила отключены' : 'Не удалось полностью отключить firewall-правила';
    } finally {
      state.firewallSaving = false;
      if (state.busyAction === 'disableFirewall') state.busyAction = '';
      render();
    }
  }

  async function stopRuOpenRayMode() {
    state.firewallSaving = true;
    state.busyAction = 'stopRuOpenRayMode';
    render();
    try {
      const result = await request('/api/compat/stop-ruopenray', { method: 'POST' });
      state.firewallStatus = result.status || result.firewall?.status || state.firewallStatus;
      if (state.status && result.serviceAfter) state.status.service = result.serviceAfter;
      state.message = result.ok
        ? 'Режим RuOpenRay остановлен: перехват снят, панель осталась доступна'
        : (result.error || result.xrayStop?.stderr || 'Не удалось полностью остановить режим RuOpenRay');
      return result;
    } finally {
      state.firewallSaving = false;
      if (state.busyAction === 'stopRuOpenRayMode') state.busyAction = '';
      render();
    }
  }

  async function refreshFirewallStatus() {
    state.busyAction = 'refreshFirewallStatus';
    render();
    try {
      state.firewallStatus = await request('/api/firewall/status');
      hydrateFirewallDraftFromStatus(state, state.firewallStatus);
    } finally {
      if (state.busyAction === 'refreshFirewallStatus') state.busyAction = '';
      render();
    }
  }

  async function downloadFirewallRules() {
    state.firewallSaving = true;
    state.busyAction = 'downloadFirewallRules';
    render();
    try {
      const payload = firewallPayload();
      const preview = await request('/api/firewall/preview', {
        method: 'POST',
        body: JSON.stringify(payload)
      });
      state.firewallGeoExpansion = preview?.geoExpansion || null;
      const status = preview.status || await request('/api/firewall/status').catch(() => null);
      const report = [
        'RuOpenRay UI firewall report',
        `Generated: ${new Date().toISOString()}`,
        '',
        '== UI payload ==',
        JSON.stringify(payload, null, 2),
        '',
        '== Generated nftables ==',
        preview.nft || '',
        '',
        '== Active nftables on router ==',
        status?.nft?.stdout || 'not available',
        '',
        '== Policy routing ==',
        '-- ip rule show --',
        status?.ipRules?.stdout || 'not available',
        '',
        '-- ip route show table 100 --',
        status?.ipRoutes?.stdout || 'not available',
        '',
        '== Firewall status ==',
        JSON.stringify(status || {}, null, 2),
        '',
        '== Manual commands preview ==',
        typeof firewallCommands === 'function' ? firewallCommands() : '',
        ''
      ].join('\n');
      downloadText(`ruopenray-firewall-${dateStamp()}.txt`, report);
      state.message = 'Отчет по правилам firewall скачан';
    } catch (error) {
      state.message = error?.message || 'Не удалось скачать отчет по firewall';
    } finally {
      state.firewallSaving = false;
      if (state.busyAction === 'downloadFirewallRules') state.busyAction = '';
      render();
    }
  }

  function setFirewallBypassMode(mode) {
    resetFirewallSafetyAccept();
    state.firewallBypassMode = ['off', 'bypass', 'redirect'].includes(mode) ? mode : 'off';
    render();
  }

  function setFirewallRouterMode(mode) {
    resetFirewallSafetyAccept();
    state.firewallRouterMode = ['tproxy', 'redirect'].includes(mode) ? mode : 'tproxy';
    render();
  }

  function setFirewallDeviceMode(mode) {
    resetFirewallSafetyAccept();
    state.firewallDeviceMode = ['all', 'selected', 'exclude'].includes(mode) ? mode : 'all';
    render();
  }

  function setFirewallPortMode(mode) {
    resetFirewallSafetyAccept();
    state.firewallPortMode = mode === 'all' ? 'all' : 'custom';
    render();
  }

  function toggleFirewallDevice(ip, enabled, p2p = false) {
    resetFirewallSafetyAccept();
    const key = p2p ? 'firewallP2PUdp' : 'firewallSelectedDevices';
    const selected = new Set(state[key]);
    if (enabled) selected.add(ip);
    else selected.delete(ip);
    state[key] = [...selected];
    render();
  }

  function setFirewallBlockQuic(enabled) {
    resetFirewallSafetyAccept();
    state.firewallBlockQuic = Boolean(enabled);
    render();
  }

  function setQuicPolicy(policy) {
    setFirewallBlockQuic(policy === 'block');
  }

  function setFirewallKillSwitchEnabled(enabled) {
    resetFirewallSafetyAccept();
    state.firewallKillSwitchEnabled = Boolean(enabled);
    render();
  }

  function setFirewallKillSwitchDeviceMode(mode) {
    resetFirewallSafetyAccept();
    state.firewallKillSwitchDeviceMode = ['all', 'selected', 'exclude'].includes(mode) ? mode : 'all';
    render();
  }

  function toggleFirewallKillSwitchDevice(ip, enabled) {
    resetFirewallSafetyAccept();
    const selected = new Set(state.firewallKillSwitchSelectedDevices || []);
    if (enabled) selected.add(ip);
    else selected.delete(ip);
    state.firewallKillSwitchSelectedDevices = [...selected];
    render();
  }

  function setFirewallKillSwitchDomainMode(mode) {
    resetFirewallSafetyAccept();
    state.firewallKillSwitchDomainMode = mode === 'nftset' ? 'nftset' : 'dns-block';
    render();
  }

  function setFirewallKillSwitchTargets(value) {
    resetFirewallSafetyAccept();
    state.firewallKillSwitchTargets = value;
  }

  function resetFirewallSafetyAccept() {
    state.firewallSafetyAccepted = false;
  }

  function closeFirewallPreflight() {
    state.firewallPreflightPrompt = null;
    state.message = 'Перехват не применен: подтверждение совместимости отменено.';
    render();
  }

  async function confirmFirewallPreflight() {
    const prompt = state.firewallPreflightPrompt || {};
    state.firewallPreflightPrompt = null;
    const hasApplySteps = Array.isArray(state.applySteps) && state.applySteps.some((step) => step.id === 'apply-firewall');
    const updateApplyStep = (id, status, label = '') => {
      if (!hasApplySteps) return;
      state.applySteps = state.applySteps.map((step) => (step.id === id ? { ...step, status, label: label || step.label } : step));
    };
    if (hasApplySteps) updateApplyStep('apply-firewall', 'running');
    render();
    const result = await applyFirewall({
      attempts: prompt.attempts || 3,
      successMessage: prompt.successMessage || '',
      busyAction: prompt.busyAction || 'applyFirewall',
      busyLabel: prompt.busyLabel || '',
      compatConfirmed: true
    });
    if (!hasApplySteps) return result;
    const ready = Boolean(result?.ok && firewallReadyStatus(result.status || state.firewallStatus));
    if (!ready) {
      updateApplyStep('apply-firewall', 'error', 'Применение firewall: ошибка');
      render();
      return result;
    }
    updateApplyStep('apply-firewall', 'done', 'Firewall применен');
    if (typeof refresh === 'function') {
      updateApplyStep('refresh', 'running', 'Обновляю состояние панели');
      render();
      try {
        await refresh({ renderAfter: false });
        updateApplyStep('refresh', 'done', 'Состояние обновлено');
      } catch (error) {
        updateApplyStep('refresh', 'error', 'Обновление состояния: ошибка');
        throw error;
      } finally {
        render();
      }
    } else {
      render();
    }
    return result;
  }

  return {
    applyFirewallWithRetry,
    applyFirewall,
    closeFirewallPreflight,
    confirmFirewallPreflight,
    disableFirewall,
    stopRuOpenRayMode,
    refreshFirewallStatus,
    downloadFirewallRules,
    setFirewallBypassMode,
    setFirewallRouterMode,
    setFirewallDeviceMode,
    setFirewallPortMode,
    toggleFirewallDevice,
    setFirewallKillSwitchDeviceMode,
    toggleFirewallKillSwitchDevice,
    setFirewallBlockQuic,
    setQuicPolicy,
    setFirewallKillSwitchEnabled,
    setFirewallKillSwitchDomainMode,
    setFirewallKillSwitchTargets
  };
}

function downloadText(filename, content) {
  const blob = new Blob([content], { type: 'text/plain;charset=utf-8' });
  const url = URL.createObjectURL(blob);
  const link = document.createElement('a');
  link.href = url;
  link.download = filename;
  document.body.appendChild(link);
  link.click();
  link.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

function dateStamp() {
  return new Date().toISOString().replace(/[:.]/g, '-');
}
