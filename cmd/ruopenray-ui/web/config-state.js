import { pruneServerValidation } from './server-validation-state.js';

export function createConfigStateHelpers(state, { onDraftChange } = {}) {
  function hasSelectedAmneziaProfile() {
    const profiles = state.amneziaStatus?.clientConfig?.profiles || {};
    const items = Array.isArray(profiles.items) ? profiles.items : [];
    return items.some((item) => item.selected || item.active) ||
      (Array.isArray(profiles.selectedIds) && profiles.selectedIds.length > 0) ||
      (Array.isArray(state.amneziaSelectedProfileIds) && state.amneziaSelectedProfileIds.length > 0);
  }

  function ensureAutomaticAmneziaOutbound(config) {
    if (!config || typeof config !== 'object' || !hasSelectedAmneziaProfile()) return config;
    config.outbounds = Array.isArray(config.outbounds) ? config.outbounds : [];
    if (config.outbounds.some((outbound) => outbound?.tag === 'out-amnezia')) return config;
    config.outbounds.push({
      tag: 'out-amnezia',
      protocol: 'freedom',
      settings: {},
      streamSettings: { sockopt: { mark: 0x52000000, domainStrategy: 'UseIP' } }
    });
    return config;
  }

  function syncConfig(config, options = {}) {
    config = ensureAutomaticAmneziaOutbound(config);
    const nextText = JSON.stringify(config, null, 2);
    const draftWasClean = !state.jsonDraft || state.jsonDraft === state.appliedConfigText || state.configApplying;
    const activeText = options.activeConfig
      ? JSON.stringify(options.activeConfig, null, 2)
      : options.fromServer
        ? nextText
        : state.appliedConfigText || nextText;
    const replaceDraft = !options.fromServer || draftWasClean || options.forceDraft;
    if (replaceDraft) { state.config = config; state.jsonDraft = nextText; }
    pruneServerValidation(state);
    state.appliedConfigText = activeText;
    if (options.serverDraft && options.serverDraft.ok !== false) {
      if (replaceDraft || !state.activeConfigRevision) {
        state.activeConfigRevision = options.serverDraft.activeRevision || '';
        state.activeConfigConflict = false;
      } else if (state.activeConfigRevision !== options.serverDraft.activeRevision) {
        state.activeConfigConflict = true;
      }
      if (replaceDraft || !state.serverDraftSaving && state.serverDraftRevision === (options.serverDraft.revision || '')) {
        state.serverDraftRevision = options.serverDraft.revision || '';
        state.serverDraftConflict = false;
      } else if (!state.serverDraftSaving && state.serverDraftRevision !== (options.serverDraft.revision || '')) {
        state.serverDraftConflict = true;
      }
      state.serverDraftExists = Boolean(options.serverDraft.exists);
      state.serverDraftSavedAt = options.serverDraft.updatedAt || '';
      state.serverDraftError = state.serverDraftConflict ? 'Черновик изменился в другой вкладке. Ваши локальные изменения сохранены; обновите черновик перед записью.' : options.serverDraft.error || '';
    }
    if (!options.fromServer && options.persist !== false && typeof onDraftChange === 'function') {
      onDraftChange(config);
    }
  }
  
  function syncLoggingSettings(settings) {
    if (!settings?.ok) return;
    state.loggingSettings = settings;
    state.loggingLevel = settings.level || 'warning';
    state.loggingAccessLog = Boolean(settings.accessLog);
    state.loggingAccessInRam = Boolean(settings.accessLogInRam);
    state.loggingAccessPath = settings.accessPath || '/etc/ruopenray-ui/logs/access.log';
    state.loggingErrorLog = Boolean(settings.errorLog);
    state.loggingErrorPath = settings.errorPath || '/etc/ruopenray-ui/logs/error.log';
    state.loggingDnsLog = Boolean(settings.dnsLog);
    state.loggingMaxSizeMb = String(settings.maxSizeMb ?? 2);
    state.loggingRotateCopies = String(settings.rotateCopies ?? 1);
    state.loggingClearOnRestart = Boolean(settings.clearOnRestart);
  }
  
  function syncServiceSettings(settings) {
    if (!settings?.ok) return;
    state.serviceSettings = settings;
    state.serviceStartupDelaySec = String(settings.startupDelaySec ?? 0);
    state.serviceApplyDelaySec = String(settings.applyDelaySec ?? 0);
    state.serviceGoMemLimit = settings.goMemLimit || '48MiB';
    state.serviceGoGC = String(settings.goGC ?? 60);
    state.serviceDownloadMirror = settings.downloadMirror || 'direct';
    state.serviceMirrorPrefix = settings.mirrorPrefix || '';
  }
  
  function syncLanDnsStatus(status, { force = false } = {}) {
    if (!status) return;
    state.lanDnsStatus = status;
    if (force || !state.lanDnsEdited) {
      const plannedMode = status.plan?.mode;
      if (plannedMode) state.lanDnsMode = plannedMode;
      else if (status.mode === 'adguard-redirect') state.lanDnsMode = status.dnsmasqMode || 'system';
      else if (status.mode && status.mode !== 'manual' && status.mode !== 'unknown') state.lanDnsMode = status.mode;
      if (Array.isArray(status.servers) && status.servers.length && status.mode === 'upstream') {
        state.lanDnsUpstream = status.servers[0];
      }
      const target = String(status.xrayTarget || status.suggestedXrayTarget || '');
      const targetPort = target.includes('#') ? target.split('#').pop() : '';
      if (!state.dnsInboundPort && targetPort) state.dnsInboundPort = targetPort;
    }
    if (status.plan) {
      state.lanDnsPreview = status.plan;
    }
  }
  
  function lanDnsModeLabel(mode) {
    return ({
      'adguard-redirect': 'Напрямую в AdGuard Home (DNAT)',
      xray: 'DNS через Xray',
      upstream: 'Внешний DNS / Pi-hole / AdGuard',
      system: 'Как в OpenWrt',
      manual: 'Ручная настройка',
      unknown: 'Неизвестно'
    })[mode] || 'Неизвестно';
  }

  return {
    syncConfig,
    syncLoggingSettings,
    syncServiceSettings,
    syncLanDnsStatus,
    lanDnsModeLabel
  };
}
