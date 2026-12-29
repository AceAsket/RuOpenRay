import { clearAuthToken, saveAuthToken } from './storage.js';

export function clearSensitiveSessionState(state, resetSubscriptionFallback) {
  resetSubscriptionFallback?.();
  state.password = '';
  state.settingsCurrentPassword = '';
  state.settingsNewPassword = '';
  state.settingsConfirmPassword = '';
  state.readOnlyTokenStatus = null;
  state.readOnlyTokenPlain = '';
  state.tlsSettings = null;
  state.activeSessions = [];
  state.auditLog = [];
  state.failoverSettings = null;
  state.failoverRuntime = null;
  state.failoverDraft = null;
  state.notifySettings = null;
  state.notifyDraft = null;
  state.notifyTestResult = null;
  state.portableBundleText = '';
  state.portableBundleFileName = '';
  state.portablePreview = null;
  state.portableRestoreResult = null;
  state.b4UpdateInfo = null;
  state.b4UpdateResult = null;
  state.config = {};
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
  Object.assign(state, {
    storageReport: null, storageCleaning: '', auditLogLoading: false, activeSessionsLoading: false,
    settingsPasswordSaving: false, activeSessionsSaving: false, serviceSettingsSaving: false, loggingSaving: false,
    tcpFastOpenSaving: false, readOnlyTokenSaving: false, tlsSettingsSaving: false, failoverSaving: false,
    notifySaving: false, notifyTesting: false, configHistoryLoading: false, deviceSaving: false,
    dnsSpeedTestRunning: false, doctorFixing: false, configHistoryRestoring: false,
    portablePreviewing: false, portableRestoring: false, appUpdating: false,
    configTesting: false, configApplying: false,
    warpEndpoint: '', warpLoading: false, doctorLoading: false, supportSummaryLoading: false,
    coreMigration: null, configAnalysis: null, configTestLog: null, profileEditDraft: '',
    configHistoryOpen: false, configHistoryItems: [], quickAddMenuOpen: false,
    serverEditJson: '', serverEditError: '', serverEditIndex: -1,
    amneziaConfigLoaded: false, amneziaImportDialog: false, amneziaPreflight: null,
    importLink: '', importPreview: null, importDialog: '', subscriptionUrl: '',
    subscriptionSendHwid: false, subscriptionUserAgent: '', subscriptionInitialServer: 0,
    subscriptionAuthUser: '', subscriptionAuthPassword: '', subscriptionPreview: null, subscriptionPools: [],
    dnsAuthPassword: '', adguardPassword: '', installPassword: '', deviceRegistry: [], deviceEditorOpen: false,
    dnsSpeedTestResult: null, warpPrivateKey: '', warpPeerPublicKey: '', warpStatus: null,
    warpFormSynced: false, warpSyncedSnapshot: null, warpDirtyFields: {}, doctorReport: null, supportSummaryText: '',
    sessionsTab: 'active', sessionsDevice: '', sessionsRoute: '', sessionsQuery: '', sessionsReport: null,
    sessionsLoading: false, sessionsStale: false, sessionsRequestSeq: (state.sessionsRequestSeq || 0) + 1,
    sessionsClosing: false, sessionsError: '', sessionsActionMessage: '', sessionsActionError: '',
    switchHistory: [], flightEvents: [], recorderError: '', recorderActionMessage: '', recorderActionError: '',
    restoringPrimary: false, networkTuning: null, networkTuningDraft: null, networkTuningSaving: false,
    networkTuningMessage: '', networkTuningError: ''
  });
}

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
  cancelServerDraftSave,
  resetSubscriptionFallback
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
    const session = state.token;
    try {
      if (typeof cancelServerDraftSave === 'function') await cancelServerDraftSave();
      if (session !== state.token) return;
      await request('/api/logout', { method: 'POST', body: '{}' });
    } catch {
      // Even if the session was already revoked or the router is unreachable, clear local auth state.
    }
    if (session === state.token) {
      state.token = '';
      state.rememberPassword = false;
      clearSensitiveSessionState(state, resetSubscriptionFallback);
      clearAuthToken();
      state.message = '';
      state.tab = 'dashboard';
      configureLogTimer();
      configureStatusTimer();
      render();
    }
  }

  async function changePanelPassword() {
    const session = state.token;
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
      if (session !== state.token) return;
      if (!result.ok) {
        state.message = result.stderr || 'Не удалось изменить пароль';
      } else {
        if (typeof cancelServerDraftSave === 'function') await cancelServerDraftSave();
        if (session !== state.token) return;
        state.token = '';
        state.rememberPassword = false;
        clearSensitiveSessionState(state, resetSubscriptionFallback);
        clearAuthToken();
        configureLogTimer();
        configureStatusTimer();
        state.message = 'Пароль изменён. Войдите заново.';
      }
    } finally {
      if (session === state.token) state.settingsPasswordSaving = false;
    }
    render();
  }

  async function saveLoggingSettings() {
    const session = state.token;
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
          accessLogInRam: Boolean(state.loggingAccessInRam),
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
      if (session !== state.token) return;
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
      if (typeof result.activeRevision === 'string' && result.activeRevision) {
        state.activeConfigRevision = result.activeRevision;
        state.activeConfigConflict = false;
      }
      state.message = result.stdout || result.restart?.stdout || (
        restart
          ? 'Логирование сохранено и применено через перезапуск Xray'
          : 'Логирование сохранено в конфигурацию Xray и применится после перезапуска Xray'
      );
      await refreshLogs(true, true).catch(() => {});
      if (typeof refresh === 'function') await refresh({ background: true, slices: ['status', 'config', 'logging'] }).catch(() => {});
    } finally {
      if (session === state.token) {
        state.loggingSaving = false;
        render();
      }
    }
  }

  async function clearLoggingFiles() {
    const session = state.token;
    if (state.loggingSaving) return;
    state.loggingSaving = true;
    state.message = 'Очищаю файлы логов...';
    render();
    try {
      const result = await request('/api/settings/logging/clear', { method: 'POST', body: '{}' });
      if (session !== state.token) return;
      if (!state.loggingSettingsEdits) syncLoggingSettings(result.settings);
      if (result.ok) state.logs = '';
      const detail = result.stderr || result.error || result.errors?.join('\n');
      state.message = result.ok
        ? result.stdout || 'Логи очищены'
        : [result.stdout, detail || 'Очистка логов завершилась с ошибкой'].filter(Boolean).join('\n');
      if (!result.ok) await refreshLogs(false).catch(() => {});
    } finally {
      if (session === state.token) {
        state.loggingSaving = false;
        render();
      }
    }
  }

  async function refreshDhcpLeases() {
    const session = state.token;
    const result = await request('/api/dhcp/leases');
    if (session !== state.token) return;
    state.leases = result.leases || [];
    state.leasesSource = result.source || '';
    state.message = state.leases.length
      ? `DHCP leases обновлены: ${state.leases.length}`
      : 'DHCP leases пока не найдены';
    render();
  }

  async function saveServiceSettings() {
    const session = state.token;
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
      if (session !== state.token) return;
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
      if (session === state.token) {
        state.serviceSettingsSaving = false;
        render();
      }
    }
  }

  async function refreshStorageReport() {
    const session = state.token;
    state.storageCleaning = 'refresh';
    try {
      const report = await request('/api/storage/report');
      if (session !== state.token) return;
      state.storageReport = report;
      state.message = 'Отчёт по памяти обновлён';
    } finally {
      if (session === state.token) state.storageCleaning = '';
    }
    render();
  }

  async function cleanupStorage(target, successMessage) {
    const session = state.token;
    state.storageCleaning = target;
    state.message = 'Очищаю память роутера...';
    render();
    try {
      const result = await request('/api/storage/cleanup', {
        method: 'POST',
        body: JSON.stringify({ target })
      });
      if (session !== state.token) return;
      state.storageReport = result.report || state.storageReport;
      state.storageLastCleanup = result;
      const removedBytes = Number(result.removedBytes ?? result.freed ?? 0);
      const freeDelta = Number(result.freeDelta ?? result.freed ?? 0);
      state.message = result.ok
        ? `${successMessage}: удалено файлов на ${formatStorageBytes(removedBytes)}, overlay ${freeDelta >= 0 ? '+' : ''}${formatStorageBytes(freeDelta)}`
        : (Array.isArray(result.errors) && result.errors.length ? result.errors.join('\n') : 'Очистка завершилась с ошибкой');
    } finally {
      if (session === state.token) {
        state.storageCleaning = '';
      }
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
    const session = state.token;
    state.tcpFastOpenSaving = true;
    state.message = enabled ? 'Включаю TCP Fast Open в системе...' : 'Выключаю TCP Fast Open в системе...';
    render();
    try {
      const result = await request('/api/network/tcp-fast-open', {
        method: 'POST',
        body: JSON.stringify({ enabled })
      });
      if (session !== state.token) return;
      state.tcpFastOpen = result.status || result;
      state.message = result.ok
        ? result.stdout || (enabled ? 'TCP Fast Open включен в системе' : 'TCP Fast Open выключен в системе')
        : result.stderr || result.error || 'Не удалось настроить TCP Fast Open';
    } finally {
      if (session === state.token) {
        state.tcpFastOpenSaving = false;
      }
    }
    render();
  }

  async function refreshReadOnlyToken() {
    const session = state.token;
    if (!state.token) return;
    try {
      const result = await request('/api/settings/readonly-token');
      if (session !== state.token) return;
      if (result?.ok) state.readOnlyTokenStatus = result;
    } catch {}
    render();
  }

  async function generateReadOnlyToken() {
    const session = state.token;
    if (state.readOnlyTokenSaving) return;
    state.readOnlyTokenSaving = true;
    state.readOnlyTokenPlain = '';
    render();
    try {
      const result = await request('/api/settings/readonly-token', {
        method: 'POST',
        body: JSON.stringify({ action: 'generate' })
      });
      if (session !== state.token) return;
      if (!result?.ok) {
        state.message = result?.error || 'Не удалось создать read-only токен';
      } else {
        state.readOnlyTokenStatus = result;
        state.readOnlyTokenPlain = result.token || '';
        state.message = result.stdout || 'Read-only токен создан';
      }
    } finally {
      if (session === state.token) {
        state.readOnlyTokenSaving = false;
      }
    }
    render();
  }

  async function revokeReadOnlyToken() {
    const session = state.token;
    if (state.readOnlyTokenSaving) return;
    state.readOnlyTokenSaving = true;
    render();
    try {
      const result = await request('/api/settings/readonly-token', {
        method: 'POST',
        body: JSON.stringify({ action: 'revoke' })
      });
      if (session !== state.token) return;
      if (!result?.ok) {
        state.message = result?.error || 'Не удалось отозвать read-only токен';
      } else {
        state.readOnlyTokenStatus = result;
        state.readOnlyTokenPlain = '';
        state.message = result.stdout || 'Read-only токен отозван';
      }
    } finally {
      if (session === state.token) {
        state.readOnlyTokenSaving = false;
      }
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
    const session = state.token;
    if (!state.token) return;
    try {
      const result = await request('/api/settings/tls');
      if (session !== state.token) return;
      if (result?.ok) {
        state.tlsSettings = result;
        render();
      }
    } catch {}
  }

  async function toggleTLSEnabled() {
    const session = state.token;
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
      if (session !== state.token) return;
      if (!result?.ok) {
        state.message = result?.error || 'Не удалось сохранить настройки HTTPS/TLS';
      } else {
        state.tlsSettings = result;
        state.message = result.stdout || (nextEnabled ? 'HTTPS включён в UCI. Перезапустите ruopenray-ui.' : 'HTTPS отключён в UCI. Перезапустите ruopenray-ui.');
      }
    } catch (error) {
      if (session !== state.token) return;
      state.message = error.message;
    } finally {
      if (session === state.token) {
        state.tlsSettingsSaving = false;
      }
    }
    render();
  }

  async function refreshActiveSessions() {
    const session = state.token;
    if (!state.token) return;
    state.activeSessionsLoading = true;
    render();
    try {
      const result = await request('/api/auth/sessions');
      if (session !== state.token) return;
      if (result?.ok) state.activeSessions = Array.isArray(result.sessions) ? result.sessions : [];
    } catch {}
    if (session !== state.token) return;
    state.activeSessionsLoading = false;
    render();
  }

  async function revokeOtherSessions() {
    const session = state.token;
    if (state.activeSessionsSaving) return;
    state.activeSessionsSaving = true;
    render();
    try {
      const result = await request('/api/auth/sessions/revoke-all', {
        method: 'POST',
        body: JSON.stringify({ keepCurrent: true })
      });
      if (session !== state.token) return;
      if (result?.ok) {
        state.activeSessions = Array.isArray(result.sessions) ? result.sessions : [];
        state.message = 'Остальные сессии завершены.';
      } else {
        state.message = result?.error || 'Не удалось завершить сессии';
      }
    } finally {
      if (session === state.token) {
        state.activeSessionsSaving = false;
      }
    }
    render();
  }

  async function revokeAllSessions() {
    const session = state.token;
    if (state.activeSessionsSaving) return;
    state.activeSessionsSaving = true;
    render();
    try {
      const result = await request('/api/auth/sessions/revoke-all', {
        method: 'POST',
        body: JSON.stringify({ keepCurrent: false })
      });
      if (session !== state.token) return;
      if (result?.ok) {
        if (typeof cancelServerDraftSave === 'function') await cancelServerDraftSave();
        if (session !== state.token) return;
        state.token = '';
        state.rememberPassword = false;
        clearSensitiveSessionState(state, resetSubscriptionFallback);
        clearAuthToken();
        configureLogTimer();
        configureStatusTimer();
        state.message = 'Все сессии завершены. Войдите заново.';
      } else {
        state.message = result?.error || 'Не удалось завершить все сессии';
      }
    } finally {
      if (session === state.token) state.activeSessionsSaving = false;
    }
    render();
  }

  async function refreshAuditLog() {
    const session = state.token;
    if (!state.token) return;
    state.auditLogLoading = true;
    render();
    try {
      const result = await request('/api/audit-log?limit=50');
      if (session !== state.token) return;
      if (result?.ok) state.auditLog = Array.isArray(result.entries) ? result.entries : [];
    } catch {}
    if (session !== state.token) return;
    state.auditLogLoading = false;
    render();
  }

  async function refreshFailoverSettings() {
    const session = state.token;
    if (!state.token) return;
    try {
      const result = await request('/api/settings/failover');
      if (session !== state.token) return;
      if (result?.ok) {
        state.failoverSettings = result.settings || null;
        state.failoverRuntime = result.runtime || null;
        state.failoverDraft = null;
        render();
      }
    } catch {}
  }

  async function saveFailoverSettings() {
    const session = state.token;
    if (state.failoverSaving) return;
    const merged = { ...(state.failoverSettings || {}), ...(state.failoverDraft || {}) };
    state.failoverSaving = true;
    render();
    try {
      const result = await request('/api/settings/failover', {
        method: 'POST',
        body: JSON.stringify({
          enabled: Boolean(merged.enabled),
          intervalSec: Number(merged.intervalSec) || 60,
          failThreshold: Number(merged.failThreshold) || 3,
          fastJointFailure: Boolean(merged.fastJointFailure),
          cooldownSec: Number(merged.cooldownSec) || 300,
          targetTag: String(merged.targetTag || '').trim(),
          ...(Array.isArray(merged.groups) ? { groups: merged.groups } : {}),
          notifyLowDiskPct: Number(merged.notifyLowDiskPct ?? 10)
        })
      });
      if (session !== state.token) return;
      if (!result?.ok) {
        state.message = result?.error || 'Не удалось сохранить настройки Failover';
      } else {
        state.failoverSettings = result.settings || merged;
        state.failoverRuntime = result.runtime || state.failoverRuntime;
        if (state.status && result.runtime) state.status.failover = result.runtime;
        state.failoverDraft = null;
        state.message = 'Настройки Failover Watchdog сохранены';
      }
    } finally {
      if (session === state.token) {
        state.failoverSaving = false;
      }
    }
    render();
  }

  async function refreshNotifySettings() {
    const session = state.token;
    if (!state.token) return;
    try {
      const result = await request('/api/settings/notifications');
      if (session !== state.token) return;
      if (result?.ok) {
        state.notifySettings = result.settings || null;
        state.notifyDraft = null;
        render();
      }
    } catch {}
  }

  async function saveNotifySettings() {
    const session = state.token;
    if (state.notifySaving) return;
    const base = state.notifySettings || {};
    const draft = state.notifyDraft || {};
    const merged = { ...base, ...draft, events: { ...(base.events || {}), ...(draft.events || {}) } };
    state.notifySaving = true;
    state.notifyTestResult = null;
    render();
    try {
      const payload = {
        enabled: Boolean(merged.enabled),
        provider: merged.provider || 'telegram',
        telegramChatId: String(merged.telegramChatId || '').trim(),
        ntfyUrl: String(merged.ntfyUrl || 'https://ntfy.sh').trim(),
        ntfyTopic: String(merged.ntfyTopic || '').trim(),
        webhookUrl: String(merged.webhookUrl || '').trim(),
        events: merged.events
      };
      if (draft.telegramBotToken) payload.telegramBotToken = String(draft.telegramBotToken).trim();
      if (draft.webhookToken) payload.webhookToken = String(draft.webhookToken).trim();
      const result = await request('/api/settings/notifications', {
        method: 'POST',
        body: JSON.stringify(payload)
      });
      if (session !== state.token) return;
      if (!result?.ok) {
        state.message = result?.error || 'Не удалось сохранить настройки уведомлений';
      } else {
        state.notifySettings = result.settings || state.notifySettings;
        state.notifyDraft = null;
        state.message = 'Настройки уведомлений сохранены';
      }
    } finally {
      if (session === state.token) {
        state.notifySaving = false;
      }
    }
    render();
  }

  async function testNotification() {
    const session = state.token;
    if (state.notifyTesting) return;
    state.notifyTesting = true;
    state.notifyTestResult = null;
    render();
    try {
      const result = await request('/api/settings/notifications/test', {
        method: 'POST',
        body: '{}'
      });
      if (session !== state.token) return;
      state.notifyTestResult = result;
      state.message = result?.ok ? 'Тестовое уведомление отправлено' : (result?.error || 'Ошибка отправки уведомления');
    } finally {
      if (session === state.token) {
        state.notifyTesting = false;
      }
    }
    render();
  }

  async function previewPortableBundle() {
    const session = state.token;
    if (state.portablePreviewing || !state.portableBundleText) return;
    let parsed;
    try {
      parsed = JSON.parse(state.portableBundleText);
    } catch {
      state.message = 'Выбранный файл не является корректным JSON';
      render();
      return;
    }
    state.portablePreviewing = true;
    state.portableRestoreResult = null;
    render();
    try {
      const result = await request('/api/backup/portable/preview', {
        method: 'POST',
        body: JSON.stringify({ bundle: parsed })
      });
      if (session !== state.token) return;
      if (!result?.ok) {
        state.portablePreview = null;
        state.message = result?.error || 'Пакет не прошёл проверку';
      } else {
        state.portablePreview = result;
        state.portableComponents = (result.components || []).filter((item) => item.present).map((item) => item.key);
        state.message = 'Пакет проверен: проверьте список компонентов перед восстановлением';
      }
    } finally {
      if (session === state.token) {
        state.portablePreviewing = false;
      }
    }
    render();
  }

  async function restorePortableBundle() {
    const session = state.token;
    if (state.portableRestoring || !state.portableBundleText) return;
    let parsed;
    try {
      parsed = JSON.parse(state.portableBundleText);
    } catch {
      state.message = 'Некорректный JSON-пакет';
      render();
      return;
    }
    state.portableRestoring = true;
    render();
    try {
      const result = await request('/api/backup/portable/restore', {
        method: 'POST',
        body: JSON.stringify({
          bundle: parsed,
          components: state.portableComponents,
          restart: true
        })
      });
      if (session !== state.token) return;
      state.portableRestoreResult = result;
      if (result?.ok) {
        state.message = 'Портативный бэкап восстановлен';
        await refresh({ background: true }).catch(() => {});
      } else {
        state.message = result?.error || 'Восстановление завершилось с ошибкой';
      }
    } finally {
      if (session === state.token) {
        state.portableRestoring = false;
      }
    }
    render();
  }

  async function service(action) {
    const session = state.token;
    const result = await request('/api/service', { method: 'POST', body: JSON.stringify({ action }) });
    if (session !== state.token) return;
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
    refreshActiveSessions,
    revokeOtherSessions,
    revokeAllSessions,
    refreshAuditLog,
    refreshFailoverSettings,
    saveFailoverSettings,
    refreshNotifySettings,
    saveNotifySettings,
    testNotification,
    previewPortableBundle,
    restorePortableBundle,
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
