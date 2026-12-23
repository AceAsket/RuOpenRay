export function isAuthError(error) {
  return error?.status === 401 || /Authentication|authorization|авторизац/i.test(String(error?.message || ''));
}

function timeoutError(path) {
  const error = new Error(`Timeout while loading ${path}`);
  error.name = 'TimeoutError';
  return error;
}

async function optionalRequest(request, path, fallback, timeoutMs = 3500) {
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(timeoutError(path)), timeoutMs);
  try {
    return await request(path, { signal: controller.signal });
  } catch {
    return fallback;
  } finally {
    clearTimeout(timer);
  }
}

async function fetchConfigDraftWithRetry(request) {
  for (let attempt = 0; attempt < 3; attempt += 1) {
    try {
      return await request('/api/config/draft');
    } catch (error) {
      if ((error?.status === 409 || error?.payload?.busy === true) && attempt < 2) {
        await new Promise((resolve) => setTimeout(resolve, 200 * (attempt + 1)));
        continue;
      }
      return { ok: false, exists: false };
    }
  }
  return { ok: false, exists: false };
}

export async function loadAppSnapshot({
  request,
  text,
  logsUrl,
  appChannel = 'stable',
  includeReleases = true,
  includeDomainMonitor = true,
  includeStorageReport = true,
  includeLogs = true,
  slices = null
}) {
  const want = (key) => !slices || slices.includes(key);
  const [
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
  ] = await loadSnapshotJobs([
    () => (want('status') ? request('/api/status') : Promise.resolve(undefined)),
    () => (want('profiles') ? request('/api/profiles') : Promise.resolve(undefined)),
    () => (want('config') ? request('/api/config') : Promise.resolve(undefined)),
    () => (want('config') || want('configDraft') ? fetchConfigDraftWithRetry(request) : Promise.resolve(undefined)),
    () => (want('logs') && includeLogs ? text(logsUrl()) : Promise.resolve(undefined)),
    () => (want('leases') ? request('/api/dhcp/leases').catch(() => ({ leases: [] })) : Promise.resolve(undefined)),
    () => (want('releases') && includeReleases ? optionalRequest(request, '/api/core/releases', { releases: [], asset: '', error: true }, 15000) : Promise.resolve(null)),
    () => (want('appRelease') && includeReleases ? optionalRequest(request, `/api/app/releases?channel=${appChannel}`, null) : Promise.resolve(null)),
    () => (want('geo') ? optionalRequest(request, '/api/geo/status', null) : Promise.resolve(undefined)),
    () => (want('domainMonitor') && includeDomainMonitor ? request('/api/domain-monitor?limit=1200').catch(() => null) : Promise.resolve(undefined)),
    () => (want('logging') ? request('/api/settings/logging').catch(() => null) : Promise.resolve(undefined)),
    () => (want('serviceSettings') ? request('/api/settings/service').catch(() => null) : Promise.resolve(undefined)),
    () => (want('storageReport') && includeStorageReport ? optionalRequest(request, '/api/storage/report', null) : Promise.resolve(undefined)),
    () => (want('tcpFastOpen') ? request('/api/network/tcp-fast-open').catch(() => null) : Promise.resolve(undefined)),
    () => (want('lanDns') ? request('/api/dns/lan-upstream').catch(() => null) : Promise.resolve(undefined)),
    () => (want('firewallStatus') ? request('/api/firewall/status').catch(() => null) : Promise.resolve(undefined)),
    () => (want('subscriptions') ? request('/api/subscriptions').catch(() => ({ pools: [] })) : Promise.resolve(undefined)),
    () => (want('disabledRoutes') ? request('/api/routing/disabled').catch(() => null) : Promise.resolve(undefined)),
    () => (want('routeNames') ? request('/api/routing/names').catch(() => null) : Promise.resolve(undefined)),
    () => (want('routePresets') ? request('/api/routing/presets').catch(() => null) : Promise.resolve(undefined)),
    () => (want('serverMeta') ? request('/api/server-meta').catch(() => null) : Promise.resolve(undefined))
  ]);
  return {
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
  };
}

async function loadSnapshotJobs(jobs) {
  const results = new Array(jobs.length);
  let next = 0;
  let failed = false;
  async function worker() {
    while (!failed && next < jobs.length) {
      const index = next++;
      try {
        results[index] = await jobs[index]();
      } catch (error) {
        failed = true;
        throw error;
      }
    }
  }
  // Keep router-side commands from all sections from starting at once.
  await Promise.all(Array.from({ length: Math.min(4, jobs.length) }, worker));
  return results;
}

export function createRefreshTimers({
  state,
  request,
  refreshLogs,
  refreshDomainMonitor,
  logsEventUrl = null,
  onLiveLogs = null,
  domainMonitorEventUrl = null,
  onLiveDomainMonitor = null,
  recordStatus,
  backgroundRender,
  clearAuth,
  setMessage,
  isRefreshing = () => false,
  getRefreshVersion = () => 0
}) {
  let logGeneration = 0;
  let statusGeneration = 0;
  let logsInFlight = false;
  let statusInFlight = false;
  let logEventSource = null;
  const visible = () => globalThis.document?.visibilityState !== 'hidden';

  function closeLogStream() {
    if (logEventSource) {
      try { logEventSource.close(); } catch {}
      logEventSource = null;
    }
  }

  function startLogPolling(generation, liveLogs, liveDomainMonitor) {
    if (state.logTimer) {
      clearInterval(state.logTimer);
      state.logTimer = null;
    }
    const interval = Math.max(1, Number(state.logIntervalSec) || 2) * 1000;
    state.logTimer = setInterval(async () => {
      if (!state.token || !visible() || logsInFlight || isRefreshing()) return;
      const token = state.token;
      const refreshVersion = getRefreshVersion();
      const isCurrent = () => generation === logGeneration && token === state.token && refreshVersion === getRefreshVersion() && visible();
      logsInFlight = true;
      try {
        if (liveLogs && state.logLive) {
          await refreshLogs(true, true, { isCurrent });
        }
        if (liveDomainMonitor && !state.domainMonitorPaused) {
          await refreshDomainMonitor(false, { isCurrent });
          if (isCurrent()) backgroundRender();
        }
      } catch (error) {
        if (!isCurrent()) return;
        if (isAuthError(error)) {
          clearAuth();
          configureLogTimer();
        }
        setMessage(error.message);
        backgroundRender();
      } finally {
        logsInFlight = false;
      }
    }, interval);
  }

  function configureLogTimer() {
    const generation = ++logGeneration;
    closeLogStream();
    if (state.logTimer) {
      clearInterval(state.logTimer);
      state.logTimer = null;
    }
    const liveLogs = state.tab === 'diagnostics' && state.diagnosticsView === 'live';
    const liveDomainMonitor = state.tab === 'diagnostics' && ['domains', 'devices'].includes(state.diagnosticsView);
    if (!state.token || (!liveLogs && !liveDomainMonitor)) return;
    if (liveLogs && state.logLive && typeof globalThis.EventSource === 'function' && typeof logsEventUrl === 'function' && typeof onLiveLogs === 'function') {
      try {
        const token = state.token;
        const refreshVersion = getRefreshVersion();
        const stream = new globalThis.EventSource(logsEventUrl());
        logEventSource = stream;
        stream.addEventListener('logs', (event) => {
          if (generation !== logGeneration || token !== state.token || refreshVersion !== getRefreshVersion() || !visible() || !state.logLive) return;
          try {
            const payload = JSON.parse(event.data || '{}');
            if (typeof payload.logs === 'string') onLiveLogs(payload.logs);
          } catch {}
        });
        stream.onerror = () => {
          if (logEventSource !== stream) return;
          closeLogStream();
          if (generation === logGeneration && token === state.token && state.tab === 'diagnostics' && state.diagnosticsView === 'live' && state.logLive) {
            startLogPolling(generation, liveLogs, liveDomainMonitor);
          }
        };
        return;
      } catch {
        closeLogStream();
      }
    }
    if (liveDomainMonitor && !state.domainMonitorPaused && typeof globalThis.EventSource === 'function' && typeof domainMonitorEventUrl === 'function' && typeof onLiveDomainMonitor === 'function') {
      try {
        const token = state.token;
        const refreshVersion = getRefreshVersion();
        const stream = new globalThis.EventSource(domainMonitorEventUrl());
        logEventSource = stream;
        stream.addEventListener('domains', (event) => {
          if (generation !== logGeneration || token !== state.token || refreshVersion !== getRefreshVersion() || !visible() || state.domainMonitorPaused) return;
          try {
            const payload = JSON.parse(event.data || '{}');
            if (payload && typeof payload === 'object') {
              onLiveDomainMonitor(payload);
              backgroundRender();
            }
          } catch {}
        });
        stream.onerror = () => {
          if (logEventSource !== stream) return;
          closeLogStream();
          if (generation === logGeneration && token === state.token && state.tab === 'diagnostics' && ['domains', 'devices'].includes(state.diagnosticsView) && !state.domainMonitorPaused) {
            startLogPolling(generation, liveLogs, liveDomainMonitor);
          }
        };
        return;
      } catch {
        closeLogStream();
      }
    }
    startLogPolling(generation, liveLogs, liveDomainMonitor);
  }

  function configureStatusTimer() {
    const generation = ++statusGeneration;
    if (state.statusTimer) {
      clearInterval(state.statusTimer);
      state.statusTimer = null;
    }
    if (!state.token) return;
    state.statusTimer = setInterval(async () => {
      if (!state.token || !visible() || statusInFlight || isRefreshing()) return;
      if (state.tab !== 'dashboard' && state.tab !== 'servers' && !(state.tab === 'diagnostics' && state.diagnosticsView === 'traffic')) return;
      const token = state.token;
      const refreshVersion = getRefreshVersion();
      statusInFlight = true;
      try {
        const status = await request('/api/status');
        if (generation !== statusGeneration || token !== state.token || refreshVersion !== getRefreshVersion() || !visible()) return;
        recordStatus(status);
        backgroundRender();
      } catch (error) {
        if (generation !== statusGeneration || token !== state.token || refreshVersion !== getRefreshVersion()) return;
        if (isAuthError(error)) {
          clearAuth();
          configureLogTimer();
          configureStatusTimer();
        }
      } finally {
        statusInFlight = false;
      }
    }, 5000);
  }

  return { configureLogTimer, configureStatusTimer };
}
