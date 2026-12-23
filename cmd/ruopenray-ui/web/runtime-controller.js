import { createRefreshTimers, isAuthError, loadAppSnapshot } from './refresh.js';
import { hydrateFirewallDraftFromStatus } from './firewall-state.js';

export function createRuntimeController({
  state,
  api,
  request,
  render,
  numberValue,
  activeProxyTag,
  syncConfig,
  proxyOutbounds,
  setActiveServerTag,
  inferredActiveProxyTag,
  syncLanDnsStatus,
  syncLoggingSettings,
  syncServiceSettings,
  clearAuth,
  afterRefresh = () => {}
}) {
  let activeRefreshes = 0;
  let refreshGeneration = 0;
  let fullRefreshGeneration = 0;
  const sliceGenerations = new Map();
  const allRefreshSlices = [
    'status', 'profiles', 'config', 'configDraft', 'logs', 'leases', 'releases', 'appRelease',
    'geo', 'domainMonitor', 'logging', 'serviceSettings', 'storageReport', 'tcpFastOpen',
    'lanDns', 'firewallStatus', 'subscriptions', 'disabledRoutes', 'routeNames', 'routePresets', 'serverMeta'
  ];
  let logRequestGeneration = 0;
  let domainRequestGeneration = 0;
  let releasesLoadedToken = '';
  function logsUrl() {
    const params = new URLSearchParams({
      kind: state.logKind,
      level: state.logLevel,
      q: state.logQuery,
      sort: 'desc',
      lines: state.logLines
    });
    return `/api/logs?${params.toString()}`;
  }
  
  function displayLogText(text) {
    if (state.logSort !== 'asc') return text;
    const lines = String(text || '').split('\n');
    if (lines.length <= 1) return text;
    return lines.reverse().join('\n');
  }
  
  async function refreshLogs(renderAfter = true, patchOnly = false, options = {}) {
    const generation = ++logRequestGeneration;
    const token = state.token;
    const url = logsUrl();
    const sort = state.logSort;
    const isCurrent = () => generation === logRequestGeneration && token === state.token
      && url === logsUrl() && sort === state.logSort && (!options.isCurrent || options.isCurrent());
    let logs;
    try {
      logs = await api.text(url);
    } catch (error) {
      if (!isCurrent()) return;
      throw error;
    }
    if (!isCurrent()) return;
    state.logs = displayLogText(logs);
    if (!renderAfter) return;
    if (patchOnly) {
      const consoles = document.querySelectorAll('.log-console');
      if (consoles.length) {
        consoles.forEach((node) => {
          node.textContent = state.logs;
        });
        scrollLogsToBottom();
        return;
      }
      return;
    }
    render();
  }
  
  async function refreshDomainMonitor(renderAfter = true, options = {}) {
    if (state.domainMonitorPaused && !options.force) {
      if (renderAfter) render();
      return state.domainMonitor;
    }
    const generation = ++domainRequestGeneration;
    const token = state.token;
    const isCurrent = () => generation === domainRequestGeneration && token === state.token
      && (!state.domainMonitorPaused || options.force) && (!options.isCurrent || options.isCurrent());
    let monitor;
    try {
      monitor = await request('/api/domain-monitor?limit=1200');
    } catch (error) {
      if (!isCurrent()) return state.domainMonitor;
      throw error;
    }
    if (!isCurrent()) return state.domainMonitor;
    state.domainMonitor = monitor;
    if (renderAfter) render();
    return state.domainMonitor;
  }
  
  async function controlDomainMonitor(action, extra = {}) {
    const result = await request('/api/domain-monitor', {
      method: 'POST',
      body: JSON.stringify({ action, ...extra })
    });
    if (!result.ok) {
      await refreshDomainMonitor(true, { force: true });
      throw new Error(result.stderr || 'Не удалось изменить состояние монитора');
    }
    state.message = result.stdout || result.stderr || 'SNI-монитор обновлен';
    await refreshDomainMonitor(true, { force: true });
  }
  
  async function probeMonitoredDomain(host) {
    const token = state.token;
    const cleanHost = String(host || '').trim();
    if (!cleanHost) return;
    const tag = String(state.domainProbeTag || activeProxyTag() || '').trim();
    const probeKey = `${cleanHost}\u0000${tag}`;
    state.domainProbeChecking = probeKey;
    state.message = `Проверяю ${cleanHost}: напрямую и через proxy...`;
    render();
    try {
      const result = await request('/api/diagnostics/domain-probe', {
        method: 'POST',
        body: JSON.stringify({
          host: cleanHost,
          tag,
          timeoutMs: Math.max(1500, Number(state.serverCheckTimeout || 5000))
        })
      });
      if (token !== state.token || probeKey !== state.domainProbeChecking) return;
      state.domainProbeResults = { ...state.domainProbeResults, [probeKey]: result };
      state.message = result.ok
        ? `${cleanHost}: ${result.verdict?.label || 'проверено'}`
        : result.stderr || result.error || 'Не удалось проверить домен';
    } catch (error) {
      if (token !== state.token || probeKey !== state.domainProbeChecking) return;
      state.domainProbeResults = {
        ...state.domainProbeResults,
        [probeKey]: { ok: false, stderr: error.message, host: cleanHost, tag }
      };
      state.message = error.message;
    } finally {
      if (token === state.token && state.domainProbeChecking === probeKey) {
        state.domainProbeChecking = '';
        render();
      }
    }
  }
  
  function scrollLogsToBottom() {
    if (!state.logFollow || state.logSort === 'desc') return;
    requestAnimationFrame(() => {
      document.querySelectorAll('.log-console').forEach((node) => {
        node.scrollTop = node.scrollHeight;
      });
    });
  }
  
  function shouldDeferBackgroundRender() {
    if (state._pointerActive) return true;
    if (document.querySelector('[data-modal], .modal-backdrop, .route-target-select.open, .profile-more[open]')) return true;
    if (document.querySelector('details[open]:not(.dashboard-log-details)')) return true;
    if (state.tab === 'dashboard' && state.configExpanded) return true;
    const active = document.activeElement;
    if (!active || active === document.body) return false;
    const tag = active.tagName;
    return tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || active.isContentEditable;
  }
  
  function backgroundRender() {
    if (shouldDeferBackgroundRender()) {
      state.pendingBackgroundRender = true;
      return;
    }
    state.pendingBackgroundRender = false;
    render();
  }
  
  function flushPendingBackgroundRender() {
    if (!state.pendingBackgroundRender || shouldDeferBackgroundRender()) return;
    state.pendingBackgroundRender = false;
    render();
  }
  
  function recordTrafficSample(status = state.status) {
    const sys = status?.system || {};
    const cpuVal = Number(sys.cpu?.percent);
    const memVal = Number(sys.memory?.usedPercent);
    if (Number.isFinite(cpuVal) || Number.isFinite(memVal)) {
      const prevSys = Array.isArray(state.systemHistory) ? state.systemHistory : [];
      state.systemHistory = [...prevSys, {
        at: Date.now(),
        cpu: Number.isFinite(cpuVal) ? Math.max(0, Math.min(100, cpuVal)) : null,
        mem: Number.isFinite(memVal) ? Math.max(0, Math.min(100, memVal)) : null
      }].slice(-36);
    }
    const traffic = sys.traffic || {};
    if (!traffic.interface && traffic.rxRate === undefined && traffic.txRate === undefined) return;
    const previous = state.trafficHistory[state.trafficHistory.length - 1];
    const sample = {
      at: Date.now(),
      iface: traffic.interface || previous?.iface || 'WAN',
      rxRate: Math.max(0, numberValue(traffic.rxRate)),
      txRate: Math.max(0, numberValue(traffic.txRate)),
      rxBytes: Math.max(0, numberValue(traffic.rxBytes)),
      txBytes: Math.max(0, numberValue(traffic.txBytes))
    };
    state.trafficHistory = [...state.trafficHistory, sample].slice(-72);
  }
  
  function recordXrayStatsSample(status = state.status) {
    const stats = status?.xrayStats || {};
    if (!stats.enabled || !Array.isArray(stats.outbounds)) return;
    const active = state.activeServerTag || activeProxyTag();
    const outbound = stats.outbounds.find((item) => item.tag === active) || stats.outbounds.find((item) => item.kind === 'proxy');
    if (!outbound) return;
    const sample = {
      at: Date.now(),
      tag: outbound.tag || active || 'proxy',
      downRate: Math.max(0, numberValue(outbound.downRate)),
      upRate: Math.max(0, numberValue(outbound.upRate)),
      downlink: Math.max(0, numberValue(outbound.downlink)),
      uplink: Math.max(0, numberValue(outbound.uplink))
    };
    state.xrayTrafficHistory = [...state.xrayTrafficHistory.filter((item) => item.tag === sample.tag), sample].slice(-72);
  }
  
  function recordStatusSnapshot(status) {
    state.status = status;
    if (status?.amnezia && typeof status.amnezia === 'object') {
      state.amneziaStatus = status.amnezia;
      const profiles = status.amnezia.clientConfig?.profiles || {};
      if (Array.isArray(profiles.policyRules)) state.amneziaPolicyRules = profiles.policyRules;
      if (!state.amneziaPoolEdited) {
        if (Array.isArray(profiles.selectedIds)) state.amneziaSelectedProfileIds = profiles.selectedIds.filter(Boolean);
        if (profiles.strategy) state.amneziaPoolStrategy = profiles.strategy;
        if (profiles.mode) state.amneziaIntegrationMode = profiles.mode;
      }
    }
    if (status?.serverChecks?.results && typeof status.serverChecks.results === 'object' && !Array.isArray(status.serverChecks.results)) {
      const next = { ...state.serverChecks };
      for (const [tag, check] of Object.entries(status.serverChecks.results)) {
        if (!next[tag] || Date.parse(check?.checkedAt) > (Date.parse(next[tag].checkedAt) || 0)) next[tag] = check;
      }
      state.serverChecks = next;
    }
    if (status?.serverChecks?.history && typeof status.serverChecks.history === 'object' && !Array.isArray(status.serverChecks.history)) {
      state.serverCheckHistoryByTag = status.serverChecks.history;
    }
    if (!state.serverCheckHistorySaving && !state.serverCheckHistoryEdited && status?.serverChecks?.historySettings && typeof status.serverChecks.historySettings === 'object') {
      const settings = status.serverChecks.historySettings;
      state.serverCheckHistoryLimit = String(settings.limit ?? state.serverCheckHistoryLimit ?? '24');
      state.serverCheckHistoryRetentionHours = String(settings.retentionHours ?? state.serverCheckHistoryRetentionHours ?? '168');
    }
    if (status?.serverChecks?.subscriptionCandidates && typeof status.serverChecks.subscriptionCandidates === 'object' && !Array.isArray(status.serverChecks.subscriptionCandidates)) {
      const next = { ...(state.subscriptionCandidateChecks || {}) };
      Object.entries(status.serverChecks.subscriptionCandidates).forEach(([tag, checks]) => {
        if (!checks || typeof checks !== 'object' || Array.isArray(checks)) return;
        const poolChecks = { ...next[tag] };
        for (const [index, check] of Object.entries(checks)) {
          const current = poolChecks[index];
          if (!current || Date.parse(check?.checkedAt) > (Date.parse(current.checkedAt) || 0)) {
            poolChecks[index] = check;
          }
        }
        next[tag] = poolChecks;
      });
      state.subscriptionCandidateChecks = next;
    }
    recordTrafficSample(status);
    recordXrayStatsSample(status);
  }

  function patchLiveLogs(rawLogs) {
    state.logs = displayLogText(rawLogs);
    const consoles = document.querySelectorAll('.log-console');
    if (consoles.length) {
      consoles.forEach((node) => {
        node.textContent = state.logs;
      });
      scrollLogsToBottom();
    }
  }

  const refreshTimers = createRefreshTimers({
    state,
    request,
    refreshLogs,
    refreshDomainMonitor,
    logsEventUrl: () => logsUrl().replace('/api/logs', '/api/events/logs'),
    onLiveLogs: patchLiveLogs,
    domainMonitorEventUrl: () => '/api/events/domain-monitor?limit=1200',
    onLiveDomainMonitor: (payload) => {
      state.domainMonitor = payload;
    },
    recordStatus: recordStatusSnapshot,
    backgroundRender,
    clearAuth,
    setMessage: (message) => {
      state.message = message;
    },
    isRefreshing: () => activeRefreshes > 0,
    getRefreshVersion: () => refreshGeneration
  });

  function configureLogTimer() {
    refreshTimers.configureLogTimer();
  }

  function configureStatusTimer() {
    refreshTimers.configureStatusTimer();
  }

  function hasConfigSurface(config) {
    return Boolean(config && typeof config === 'object' && (
      Array.isArray(config.inbounds)
      || Array.isArray(config.outbounds)
      || (config.routing && typeof config.routing === 'object')
      || (config.dns && typeof config.dns === 'object')
    ));
  }

  async function refresh(options = {}) {
    const token = state.token;
    const slices = Array.isArray(options.slices) && options.slices.length ? options.slices : null;
    const includeReleases = options.includeReleases ?? (!slices && (
      releasesLoadedToken !== token
      || (state.tab === 'settings' && state.settingsView === 'updates')
      || Boolean(state.coreDialogOpen)
    ));
    const includeDomainMonitor = options.includeDomainMonitor ?? (
      (slices ? slices.includes('domainMonitor') : (state.tab === 'diagnostics' && ['domains', 'devices'].includes(state.diagnosticsView)))
    );
    const includeStorageReport = options.includeStorageReport ?? (
      (slices ? slices.includes('storageReport') : (state.tab === 'settings' && state.settingsView === 'storage'))
    );
    const includeLogs = options.includeLogs ?? (
      (slices ? slices.includes('logs') : (state.tab === 'dashboard' || (state.tab === 'diagnostics' && state.diagnosticsView === 'live')))
    );
    const targetSlices = slices
      ? [...new Set(slices.includes('config') ? [...slices, 'configDraft'] : slices)]
      : allRefreshSlices;
    if (!slices) {
      fullRefreshGeneration += 1;
      refreshGeneration += 1;
    } else if (targetSlices.includes('status')) {
      refreshGeneration += 1;
    }
    const baseFullGen = fullRefreshGeneration;
    const expectedSliceGen = new Map();
    for (const key of targetSlices) {
      const next = (sliceGenerations.get(key) || 0) + 1;
      sliceGenerations.set(key, next);
      expectedSliceGen.set(key, next);
    }
    const canApply = (key) => (
      token === state.token
      && baseFullGen === fullRefreshGeneration
      && sliceGenerations.get(key) === expectedSliceGen.get(key)
    );
    const isCurrent = () => (
      token === state.token
      && baseFullGen === fullRefreshGeneration
      && (!slices || targetSlices.some((key) => sliceGenerations.get(key) === expectedSliceGen.get(key)))
    );
    const snapshotLogUrl = logsUrl();
    const snapshotLogSort = state.logSort;
    const snapshotLogGeneration = includeLogs ? ++logRequestGeneration : logRequestGeneration;
    const snapshotDomainGeneration = includeDomainMonitor ? ++domainRequestGeneration : domainRequestGeneration;
    const previousLoggingSettings = state.loggingSettings;
    const previousServiceSettings = state.serviceSettings;
    activeRefreshes++;
    const renderAfter = options.renderAfter !== false;
    const background = Boolean(options.background);
    try {
      const {
        status,
        profiles,
        config,
        configDraft,
        logs,
        leases,
        releases,
        appRelease,
        geo,
        domainMonitor,
        logging,
        serviceSettings,
        storageReport,
        tcpFastOpen,
        lanDns,
        firewallStatus,
        subscriptions,
        disabledRoutes,
        routeNames,
        routePresets,
        serverMeta
      } = await loadAppSnapshot({
        request,
        text: api.text,
        logsUrl: () => snapshotLogUrl,
        appChannel: state.appChannel,
        includeReleases,
        includeDomainMonitor,
        includeStorageReport,
        includeLogs,
        slices
      });
      if (!isCurrent()) {
        if (options.throwOnError) throw new Error('Состояние панели изменилось во время обновления. Повторите проверку.');
        return;
      }
      if (includeReleases && canApply('releases')) releasesLoadedToken = token;
      if (status !== undefined && canApply('status')) recordStatusSnapshot(status);
      if (profiles !== undefined && canApply('profiles')) state.profiles = Array.isArray(profiles) ? profiles : [];
      if ((config !== undefined || configDraft !== undefined) && (canApply('config') || canApply('configDraft'))) {
        const snapshotConfig = configDraft?.activeConfig || config;
        const activeConfig = hasConfigSurface(snapshotConfig) ? snapshotConfig : state.config;
        const usableDraft = configDraft?.exists && hasConfigSurface(configDraft.config);
        const draftConfig = usableDraft ? configDraft.config : activeConfig;
        const draftState = configDraft?.exists && !usableDraft
          ? { ...configDraft, exists: false, error: configDraft.error || 'Черновик config.json пустой и не используется' }
          : configDraft;
        syncConfig(draftConfig, {
          activeConfig,
          fromServer: true,
          persist: false,
          forceDraft: usableDraft && !state.serverDraftSaving && (!state.jsonDraft || state.jsonDraft === state.appliedConfigText),
          serverDraft: draftState
        });
        if (!state.activeServerTag || !proxyOutbounds().some((outbound) => outbound?.tag === state.activeServerTag)) {
          setActiveServerTag(inferredActiveProxyTag());
        }
      }
      if (logs !== undefined && canApply('logs') && snapshotLogGeneration === logRequestGeneration && snapshotLogUrl === logsUrl() && snapshotLogSort === state.logSort) {
        state.logs = displayLogText(logs);
      }
      if (leases !== undefined && canApply('leases')) {
        state.leases = leases.leases || [];
        state.leasesSource = leases.source || '';
      }
      if (releases && canApply('releases')) {
        const loadedCoreReleases = Array.isArray(releases?.releases) ? releases.releases : [];
        state.coreReleasesError = releases?.error ? 'Не удалось загрузить список релизов Xray-core с GitHub. Попробуйте открыть выбор версии еще раз.' : '';
        if (loadedCoreReleases.length || !state.coreReleases.length) {
          state.coreReleases = loadedCoreReleases;
        }
        state.coreAsset = releases?.asset || state.coreAsset || '';
        state.coreArch = releases?.arch || state.coreArch || null;
      }
      if (appRelease !== undefined && appRelease !== null && canApply('appRelease')) {
        state.appRelease = appRelease?.release || null;
      } else if (includeReleases && canApply('appRelease')) {
        state.appRelease = null;
      }
      if (!state.selectedCoreVersion) {
        const latestStable = state.coreReleases.find((release) => release.assetUrl && !release.prerelease);
        const latestInstallable = state.coreReleases.find((release) => release.assetUrl);
        state.selectedCoreVersion = latestStable?.tag || latestInstallable?.tag || state.coreReleases[0]?.tag || '';
      }
      if (geo !== undefined && canApply('geo')) state.geoStatus = geo;
      if (storageReport !== undefined && canApply('storageReport')) state.storageReport = storageReport;
      if (domainMonitor !== undefined && canApply('domainMonitor') && snapshotDomainGeneration === domainRequestGeneration && (!state.domainMonitorPaused || !state.domainMonitor)) {
        state.domainMonitor = domainMonitor;
      }
      if (tcpFastOpen !== undefined && canApply('tcpFastOpen')) state.tcpFastOpen = tcpFastOpen;
      if (lanDns !== undefined && canApply('lanDns')) syncLanDnsStatus(lanDns);
      if (firewallStatus !== undefined && canApply('firewallStatus')) {
        state.firewallStatus = firewallStatus;
        hydrateFirewallDraftFromStatus(state, firewallStatus);
      }
      if (subscriptions !== undefined && canApply('subscriptions')) {
        state.subscriptionPools = Array.isArray(subscriptions?.pools) ? subscriptions.pools : [];
        if (subscriptions?.schedule && typeof subscriptions.schedule === 'object') {
          state.subscriptionSchedule = subscriptions.schedule;
        }
      }
      if (disabledRoutes !== undefined && canApply('disabledRoutes') && Array.isArray(disabledRoutes?.rules)) {
        state.disabledRouteRules = disabledRoutes.rules.filter((item) => item && item.rule);
      }
      if (routeNames !== undefined && canApply('routeNames')) {
        if (routeNames?.names && typeof routeNames.names === 'object' && !Array.isArray(routeNames.names)) {
          state.routeNames = Object.fromEntries(Object.entries(routeNames.names).filter(([, value]) => String(value || '').trim()));
        } else {
          state.routeNames = {};
        }
        state.legacyRouteNames = {};
      }
      if (routePresets !== undefined && canApply('routePresets')) {
        if (routePresets?.presets && typeof routePresets.presets === 'object' && !Array.isArray(routePresets.presets)) {
          state.customRoutePresets = routePresets.presets;
        } else {
          state.customRoutePresets = {};
        }
        if (routePresets?.externalPresets && typeof routePresets.externalPresets === 'object' && !Array.isArray(routePresets.externalPresets)) {
          state.externalRoutePresets = routePresets.externalPresets;
        } else {
          state.externalRoutePresets = {};
        }
        state.routePresetSources = Array.isArray(routePresets?.sources) ? routePresets.sources : [];
        state.legacyCustomRoutePresets = {};
      }
      if (serverMeta !== undefined && canApply('serverMeta') && serverMeta?.items && typeof serverMeta.items === 'object' && !Array.isArray(serverMeta.items)) {
        state.serverMeta = Object.fromEntries(
          Object.entries(serverMeta.items)
            .filter(([tag, item]) => String(tag || '').trim() && item && typeof item === 'object')
            .map(([tag, item]) => [String(tag).trim(), {
              country: String(item.country || '').trim().toUpperCase(),
              label: String(item.label || '').trim()
            }])
        );
      }
      if (logging !== undefined && canApply('logging') && !state.loggingSaving && !state.loggingSettingsEdits && previousLoggingSettings === state.loggingSettings) {
        syncLoggingSettings(logging);
      }
      if (serviceSettings !== undefined && canApply('serviceSettings') && !state.serviceSettingsSaving && !state.serviceSettingsEdits && previousServiceSettings === state.serviceSettings) {
        syncServiceSettings(serviceSettings);
      }
      if (geo !== undefined && canApply('geo')) {
        state.geoCustomSources = Array.isArray(geo?.customSources) ? geo.customSources : state.geoCustomSources;
        state.geoPresetOverrides = geo?.presetOverrides && typeof geo.presetOverrides === 'object' && !Array.isArray(geo.presetOverrides) ? geo.presetOverrides : state.geoPresetOverrides;
        state.geoUserLists = Array.isArray(geo?.userLists) ? geo.userLists : state.geoUserLists;
        if (geo?.schedule && !state.geoScheduleLoaded) {
          const schedule = geo.schedule;
          state.geoScheduleLoaded = true;
          state.geoScheduleEnabled = Boolean(schedule.enabled);
          state.geoScheduleInterval = schedule.interval || 'weekly';
          state.geoScheduleWeekday = String(schedule.weekday ?? '0');
          state.geoScheduleTime = schedule.time || '04:20';
          state.geoBackup = schedule.backup !== false;
          state.geoSkipUnusedGeoip = Boolean(schedule.skipUnusedGeoip);
          const scheduledPresets = Array.isArray(schedule.presets) ? schedule.presets : [schedule.preset || 'loyalsoldier'];
          const presetList = Array.isArray(geo?.presets) ? geo.presets : [];
          const base = scheduledPresets.find((id) => presetList.find((preset) => preset.id === id && !['extra-geosite', 'extra-geoip'].includes(preset.mode))) || 'loyalsoldier';
          state.geoBasePreset = base;
          state.geoPreset = base;
          state.geoExtraPresets = scheduledPresets.filter((id) => presetList.find((preset) => preset.id === id && ['extra-geosite', 'extra-geoip'].includes(preset.mode)));
          state.geoCustomSourceIds = Array.isArray(schedule.customSourceIds) ? schedule.customSourceIds : [];
        }
      }
      if (renderAfter) {
        if (background) backgroundRender();
        else render();
      }
      if (isCurrent()) afterRefresh();
    } catch (error) {
      if (!isCurrent()) {
        if (options.throwOnError) throw error;
        return;
      }
      if (isAuthError(error)) {
        clearAuth();
        configureLogTimer();
        configureStatusTimer();
      }
      state.message = error.message;
      if (renderAfter) {
        if (background) backgroundRender();
        else render();
      }
      if (options.throwOnError) throw error;
    } finally {
      activeRefreshes--;
    }
  }

  return {
    logsUrl,
    displayLogText,
    refreshLogs,
    refreshDomainMonitor,
    controlDomainMonitor,
    probeMonitoredDomain,
    scrollLogsToBottom,
    shouldDeferBackgroundRender,
    backgroundRender,
    flushPendingBackgroundRender,
    recordTrafficSample,
    recordXrayStatsSample,
    recordStatusSnapshot,
    configureLogTimer,
    configureStatusTimer,
    refresh
  };
}
