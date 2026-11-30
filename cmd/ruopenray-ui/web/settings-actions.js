import { clearAuthToken, saveAuthToken } from './storage.js';

export function createSettingsActions({
  state,
  request,
  render,
  refresh,
  refreshLogs,
  configureLogTimer,
  configureStatusTimer,
  syncLoggingSettings,
  syncServiceSettings,
  cancelServerDraftSave
}) {
  function formatStorageBytes(value) {
    const bytes = Number(value || 0);
    if (!Number.isFinite(bytes)) return '0 B';
    const sign = bytes < 0 ? '-' : '';
    const abs = Math.abs(bytes);
    if (abs >= 1024 * 1024) return `${sign}${Math.round(abs / 1024 / 102.4) / 10} MB`;
    if (abs >= 1024) return `${sign}${Math.round(abs / 102.4) / 10} KB`;
    return `${sign}${abs} B`;
  }

  function promptBrowserPasswordSave(password) {
    const Credential = globalThis.PasswordCredential;
    const credentials = globalThis.navigator?.credentials;
    if (!password || !Credential || !credentials?.store) return;
    try {
      credentials.store(new Credential({
        id: 'ruopenray',
        name: 'RuOpenRay UI',
        password
      })).catch(() => {});
    } catch {
      // Browser password managers can still detect the form fields above.
    }
  }

  function clearSensitiveSessionState() {
    state.password = '';
    state.settingsCurrentPassword = '';
    state.settingsNewPassword = '';
    state.settingsConfirmPassword = '';
    state.readOnlyTokenStatus = null;
    state.readOnlyTokenPlain = '';
    state.tlsSettings = null;
    state.config = null;
    state.jsonDraft = '';
    state.appliedConfigText = '';
    state.activeConfigRevision = '';
    state.serverDraftRevision = '';
    state.serverDraftExists = false;
    state.serverDraftConflict = false;
    state.activeConfigConflict = false;
    state.profiles = [];
    state.logs = '';
    state.amneziaConfigText = '';
    state.serverModeDraft = null;
    state.serverModeAWGClientKeys = {};
    state.serverModeAWGClientExport = null;
    state.serverModeClientExport = null;
    state.setupSnapshot = null;
    state.setupSnapshotRevision = '';
    state.setupSnapshotLoaded = false;
    state.localProxyForm = null;
    state.interfaceFormEdited = false;
    state.loggingSettingsEdits = 0;
    state.serviceSettingsEdits = 0;
    state.serverCheckHistoryEdited = false;
  }

  async function login(event) {
    event.preventDefault();
    const passwordInput = document.querySelector('#password');
    const rememberInput = document.querySelector('#rememberPassword');
    const password = passwordInput?.value || state.password;
    state.password = password;
    state.rememberPassword = Boolean(rememberInput?.checked);
    try {
      const result = await request('/api/login', {
        method: 'POST',
        body: JSON.stringify({ password, remember: state.rememberPassword })
      });
      state.token = result.token;
      saveAuthToken(result.token, state.rememberPassword);
      promptBrowserPasswordSave(password);
      state.password = '';
      if (passwordInput) passwordInput.value = '';
      state.message = '';
      render();
      refresh({ background: true }).catch((error) => {
        state.message = error.message;
        render();
      }).finally(() => {
        configureLogTimer();
        configureStatusTimer();
      });
    } catch (error) {
      state.message = error.message;
      render();
    }
  }

  async function logout() {
    try {
      if (typeof cancelServerDraftSave === 'function') await cancelServerDraftSave();
      await request('/api/logout', { method: 'POST', body: '{}' });
    } catch {
      // Even if the session was already revoked or the router is unreachable, clear local auth state.
    } finally {
      state.token = '';
      state.rememberPassword = false;
      clearSensitiveSessionState();
      clearAuthToken();
      state.message = '';
      state.tab = 'dashboard';
      configureLogTimer();
      configureStatusTimer();
      render();
    }
  }

  async function changePanelPassword() {
    if (!state.settingsNewPassword || state.settingsNewPassword.length < 8) {
      state.message = 'Новый пароль должен быть не короче 8 символов';
      render();
      return;
    }
    if (state.settingsNewPassword !== state.settingsConfirmPassword) {
      state.message = 'Пароли не совпадают';
      render();
      return;
    }
    state.settingsPasswordSaving = true;
    state.message = 'Сохраняю пароль панели...';
    render();
    try {
      const result = await request('/api/settings/password', {
        method: 'POST',
        body: JSON.stringify({
          currentPassword: state.settingsCurrentPassword,
          newPassword: state.settingsNewPassword,
          confirmPassword: state.settingsConfirmPassword
        })
      });
      if (!result.ok) {
        state.message = result.stderr || 'Не удалось изменить пароль';
      } else {
        if (typeof cancelServerDraftSave === 'function') await cancelServerDraftSave();
        state.token = '';
        state.rememberPassword = false;
        clearSensitiveSessionState();
        clearAuthToken();
        configureLogTimer();
        configureStatusTimer();
        state.message = 'Пароль изменён. Войдите заново.';
      }
    } finally {
      state.settingsPasswordSaving = false;
    }
    render();
  }

  async function saveLoggingSettings() {
    if (state.loggingSaving) return;
    const edits = state.loggingSettingsEdits;
    const restart = state.loggingRestart;
    state.loggingSaving = true;
    state.message = restart
      ? 'Проверяю config.json и перезапускаю Xray для применения логирования...'
      : 'Сохраняю логирование в config.json без перезапуска Xray...';
    render();
    try {
      const result = await request('/api/settings/logging', {
        method: 'POST',
        body: JSON.stringify({
          level: state.loggingLevel,
          accessLog: state.loggingAccessLog,
          accessPath: state.loggingAccessPath,
          errorLog: state.loggingErrorLog,
          errorPath: state.loggingErrorPath,
          dnsLog: state.loggingDnsLog,
          maxSizeMb: Number(state.loggingMaxSizeMb) || 2,
          rotateCopies: Number(state.loggingRotateCopies) || 0,
          clearOnRestart: state.loggingClearOnRestart,
          restart
        })
      });
      if (!result.ok) {
        const detail = result.restart?.stderr || result.restart?.message || result.stderr || result.error;
        state.message = result.restart?.ok === false
          ? ['Логирование записано. Xray не подтвердил применение.', detail].filter(Boolean).join(' ')
          : detail || 'Не удалось сохранить логирование';
        if (result.restart?.ok === false && result.settings?.ok) {
          state.loggingSettings = result.settings;
        }
        return;
      }
      if (state.loggingSettingsEdits === edits) {
        state.loggingSettingsEdits = 0;
        syncLoggingSettings(result.settings);
      }
      state.message = result.stdout || result.restart?.stdout || (
        restart
          ? 'Логирование сохранено и применено через перезапуск Xray'
          : 'Логирование сохранено в config.json и применится после перезапуска Xray'
      );
      await refreshLogs(true, true).catch(() => {});
    } finally {
      state.loggingSaving = false;
      render();
    }
  }

  async function clearLoggingFiles() {
    if (state.loggingSaving) return;
    state.loggingSaving = true;
    state.message = 'Очищаю файлы логов...';
    render();
    try {
      const result = await request('/api/settings/logging/clear', { method: 'POST', body: '{}' });
      if (!state.loggingSettingsEdits) syncLoggingSettings(result.settings);
      if (result.ok) state.logs = '';
      const detail = result.stderr || result.error || result.errors?.join('\n');
      state.message = result.ok
        ? result.stdout || 'Логи очищены'
        : [result.stdout, detail || 'Очистка логов завершилась с ошибкой'].filter(Boolean).join('\n');
      if (!result.ok) await refreshLogs(false).catch(() => {});
    } finally {
      state.loggingSaving = false;
      render();
    }
  }

  async function refreshDhcpLeases() {
    const result = await request('/api/dhcp/leases');
    state.leases = result.leases || [];
    state.leasesSource = result.source || '';
    state.message = state.leases.length
      ? `DHCP leases обновлены: ${state.leases.length}`
      : 'DHCP leases пока не найдены';
    render();
  }

  async function saveServiceSettings() {
    if (state.serviceSettingsSaving) return;
    const edits = state.serviceSettingsEdits;
    state.serviceSettingsSaving = true;
    state.message = 'Сохраняю настройки сервиса...';
    render();
    try {
      const result = await request('/api/settings/service', {
        method: 'POST',
        body: JSON.stringify({
          startupDelaySec: Number(state.serviceStartupDelaySec) || 0,
          applyDelaySec: Number(state.serviceApplyDelaySec) || 0,
          goMemLimit: state.serviceGoMemLimit,
          goGC: Number(state.serviceGoGC) || 60,
          downloadMirror: state.serviceDownloadMirror,
          mirrorPrefix: state.serviceMirrorPrefix
        })
      });
      if (!result.ok) {
        state.message = result.stderr || result.error || 'Не удалось сохранить настройки сервиса';
        return;
      }
      if (state.serviceSettingsEdits === edits) {
        state.serviceSettingsEdits = 0;
        syncServiceSettings(result.settings);
      }
      state.message = result.stdout || 'Настройки сервиса сохранены';
    } finally {
      state.serviceSettingsSaving = false;
      render();
    }
  }

  async function refreshStorageReport() {
    state.storageCleaning = 'refresh';
    try {
      state.storageReport = await request('/api/storage/report');
      state.message = 'Отчёт по памяти обновлён';
    } finally {
      state.storageCleaning = '';
    }
    render();
  }

  async function cleanupStorage(target, successMessage) {
    state.storageCleaning = target;
    state.message = 'Очищаю память роутера...';
    render();
    try {
      const result = await request('/api/storage/cleanup', {
        method: 'POST',
        body: JSON.stringify({ target })
      });
      state.storageReport = result.report || state.storageReport;
      state.storageLastCleanup = result;
      const removedBytes = Number(result.removedBytes ?? result.freed ?? 0);
      const freeDelta = Number(result.freeDelta ?? result.freed ?? 0);
      state.message = result.ok
        ? `${successMessage}: удалено файлов на ${formatStorageBytes(removedBytes)}, overlay ${freeDelta >= 0 ? '+' : ''}${formatStorageBytes(freeDelta)}`
        : (Array.isArray(result.errors) && result.errors.length ? result.errors.join('\n') : 'Очистка завершилась с ошибкой');
    } finally {
      state.storageCleaning = '';
    }
    render();
  }

  function cleanupStorageBackups() {
    return cleanupStorage('backups', 'Бэкапы очищены');
  }

  function cleanupPackageCache() {
    return cleanupStorage('package-cache', 'Кэш пакетов очищен');
  }

  function cleanupUnusedDat() {
    return cleanupStorage('unused-dat', 'Неиспользуемые DAT удалены');
  }

  async function setSystemTcpFastOpen(enabled) {
    state.tcpFastOpenSaving = true;
    state.message = enabled ? 'Включаю TCP Fast Open в системе...' : 'Выключаю TCP Fast Open в системе...';
    render();
    try {
      const result = await request('/api/network/tcp-fast-open', {
        method: 'POST',
        body: JSON.stringify({ enabled })
      });
      state.tcpFastOpen = result.status || result;
      state.message = result.ok
        ? result.stdout || (enabled ? 'TCP Fast Open включен в системе' : 'TCP Fast Open выключен в системе')
        : result.stderr || result.error || 'Не удалось настроить TCP Fast Open';
    } finally {
      state.tcpFastOpenSaving = false;
    }
    render();
  }

  async function refreshReadOnlyToken() {
    if (!state.token) return;
    try {
      const result = await request('/api/settings/readonly-token');
      if (result?.ok) state.readOnlyTokenStatus = result;
    } catch {}
    render();
  }

  async function generateReadOnlyToken() {
    if (state.readOnlyTokenSaving) return;
    state.readOnlyTokenSaving = true;
    state.readOnlyTokenPlain = '';
    render();
    try {
      const result = await request('/api/settings/readonly-token', {
        method: 'POST',
        body: JSON.stringify({ action: 'generate' })
      });
      if (!result?.ok) {
        state.message = result?.error || 'Не удалось создать read-only токен';
      } else {
        state.readOnlyTokenStatus = result;
        state.readOnlyTokenPlain = result.token || '';
        state.message = result.stdout || 'Read-only токен создан';
      }
    } finally {
      state.readOnlyTokenSaving = false;
    }
    render();
  }

  async function revokeReadOnlyToken() {
    if (state.readOnlyTokenSaving) return;
    state.readOnlyTokenSaving = true;
    render();
    try {
      const result = await request('/api/settings/readonly-token', {
        method: 'POST',
        body: JSON.stringify({ action: 'revoke' })
      });
      if (!result?.ok) {
        state.message = result?.error || 'Не удалось отозвать read-only токен';
      } else {
        state.readOnlyTokenStatus = result;
        state.readOnlyTokenPlain = '';
        state.message = result.stdout || 'Read-only токен отозван';
      }
    } finally {
      state.readOnlyTokenSaving = false;
    }
    render();
  }

  async function copyReadOnlyToken() {
    if (!state.readOnlyTokenPlain) return;
    await navigator.clipboard.writeText(state.readOnlyTokenPlain);
    state.message = 'Read-only токен скопирован в буфер обмена';
    render();
  }

  async function refreshTLSSettings() {
    if (!state.token) return;
    try {
      const result = await request('/api/settings/tls');
      if (result?.ok) {
        state.tlsSettings = result;
        render();
      }
    } catch {}
  }

  async function toggleTLSEnabled() {
    if (state.tlsSettingsSaving) return;
    const current = state.tlsSettings || { enabled: Boolean(state.status?.app?.tls) };
    const nextEnabled = !current.enabled;
    state.tlsSettingsSaving = true;
    render();
    try {
      const result = await request('/api/settings/tls', {
        method: 'POST',
        body: JSON.stringify({
          enabled: nextEnabled,
          certPath: current.certPath || '',
          keyPath: current.keyPath || ''
        })
      });
      if (!result?.ok) {
        state.message = result?.error || 'Не удалось сохранить настройки HTTPS/TLS';
      } else {
        state.tlsSettings = result;
        state.message = result.stdout || (nextEnabled ? 'HTTPS включён в UCI. Перезапустите ruopenray-ui.' : 'HTTPS отключён в UCI. Перезапустите ruopenray-ui.');
      }
    } catch (error) {
      state.message = error.message;
    } finally {
      state.tlsSettingsSaving = false;
    }
    render();
  }

  async function service(action) {
    const result = await request('/api/service', { method: 'POST', body: JSON.stringify({ action }) });
    const actionLabels = { start: 'запущен', stop: 'остановлен', restart: 'перезапущен' };
    state.message = result.ok
      ? result.stdout || `Сервис ${actionLabels[action] || action}`
      : result.stderr || result.message || result.error || 'Не удалось выполнить команду Xray';
    await refresh();
  }

  return {
    login,
    logout,
    changePanelPassword,
    refreshReadOnlyToken,
    generateReadOnlyToken,
    revokeReadOnlyToken,
    copyReadOnlyToken,
    refreshTLSSettings,
    toggleTLSEnabled,
    saveLoggingSettings,
    clearLoggingFiles,
    refreshDhcpLeases,
    saveServiceSettings,
    refreshStorageReport,
    cleanupStorageBackups,
    cleanupPackageCache,
    cleanupUnusedDat,
    setSystemTcpFastOpen,
    service
  };
}
