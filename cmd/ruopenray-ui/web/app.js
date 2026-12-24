import { bindRowMenusAndFoldableHelp } from './row-menus.js';
import { protectPrivateView } from './privacy-view.js';
import { hiddenBuiltinRoutePresetKeys, labels, managedRouteTags, nav, routeBundles, routeKinds, routePlaceholders, routePresets, tabTitles } from './presets.js';
import { createAmneziaActions } from './amnezia-actions.js';
import { createAmneziaView } from './amnezia-view.js';
import { applyStageProgressView, applyStageProgressVisible } from './apply-progress-view.js';
import { bindActionControls } from './action-bindings.js';
import { createApiClient } from './api-client.js';
import { createAuxPanelsView } from './aux-panels-view.js';
import { createCompatActions } from './compat-actions.js';
import { createCompatView } from './compat-view.js';
import { bindB4Controls } from './b4-bindings.js';
import { createConfigActions } from './config-actions.js';
import { configApplyProgressStages } from './config-apply-progress.js';
import { bindConfigControls } from './config-bindings.js';
import { createConfigStateHelpers } from './config-state.js';
import { bindCoreControls } from './core-bindings.js';
import { createDashboardView } from './dashboard-view.js';
import { createDevicesActions } from './devices-actions.js';
import { bindDeviceControls } from './devices-bindings.js';
import { createDevicesModel } from './devices-model.js';
import { createDiagnosticsActions } from './diagnostics-actions.js';
import { bindDiagnosticsControls } from './diagnostics-bindings.js';
import { createDiagnosticsModel } from './diagnostics-model.js';
import { createDiagnosticsView } from './diagnostics-view.js';
import { createDnsActions } from './dns-actions.js';
import { createAdguardActions } from './adguard-actions.js';
import { bindDnsControls } from './dns-bindings.js';
import { createDnsModel } from './dns-model.js';
import { createDnsView } from './dns-view.js';
import { createGeoView } from './geo-view.js';
import { createFirewallActions } from './firewall-actions.js';
import { createFirewallModel } from './firewall-model.js';
import { createFirewallMapController } from './firewall-map-actions.js';
import { firewallMapPanel } from './firewall-map-view.js';
import { hotRoutingChangeLabel } from './routing-hot.js';
import { byteRate, byteSize, escapeHtml, fmtUptime, formatDuration, formatDurationCompact, numberValue } from './formatters.js';
import { createImportDialogView } from './import-dialog-view.js';
import { bindGeoControls } from './geo-bindings.js';
import { createImportActions } from './import-actions.js';
import { bindImportControls } from './import-bindings.js';
import { createLoginView } from './login-view.js';
import { interfaceIcon, mobileBottomNavView, navGroupForTab, navigationView } from './navigation-view.js';
import { buildCommandPaletteItems, filterCommandPaletteItems, renderCommandPalette, renderCommandPaletteList } from './command-palette.js';
import { bindModalControls, bindNavigationControls } from './navigation-bindings.js';
import { modalNoticeView, noticeDialogOwner, noticeView } from './notice-view.js';
import { createObservatoryActions } from './observatory-actions.js';
import { createProfileActions } from './profile-actions.js';
import { bindProfileControls } from './profile-bindings.js';
import { createRouteBalancerActions } from './route-balancer-actions.js';
import { createRoutingActions } from './routing-actions.js';
import { bindRoutingControls } from './routing-bindings.js';
import { createSettingsView } from './settings-view.js';
import { bindSettingsControls } from './settings-bindings.js';
import { createRuntimeController } from './runtime-controller.js';
import { createRoutingView } from './routing-view.js';
import { createRoutingDialogsView } from './routing-dialogs-view.js';
import { createRoutingDsl } from './routing-dsl.js';
import { createRoutingModel } from './routing-model.js';
import { orderRoutingRules } from './routing-order.js';
import { bindServerCheckControls } from './server-check-bindings.js';
import { createServerActions } from './server-actions.js';
import { createServerModeActions } from './server-mode-actions.js';
import { createServerModeView } from './server-mode-view.js';
import { createServerModel } from './server-model.js';
import { createServersView } from './servers-view.js';
import { clearSensitiveSessionState, createSettingsActions } from './settings-actions.js';
import { createSetupActions } from './setup-actions.js';
import { createSetupView, setupWizardStepIds } from './setup-view.js';
import { createUpdatesActions } from './updates-actions.js';
import { createSetupModel } from './setup-model.js';
import { createSetupNavigation } from './setup-navigation.js';
import { createSniActions } from './sni-actions.js';
import { createSniView } from './sni-view.js';
import { createInitialState } from './state.js';
import { createV075Actions } from './v075-actions.js';
import { configHistoryDialogView, deviceRegistryDialogView, quickAddMenuView } from './topbar-tools-view.js';
import { createXrayDraftActions } from './xray-draft-actions.js';
import { createXrayConfigModel } from './xray-config-model.js';
import {
  cleanupSensitiveBrowserStorage,
  clearAuthToken,
  domainMonitorFilterStorageKey,
  installPasswordStorageKey,
  normalizeUiTheme,
  savePrivacyMode,
  saveSidebarCollapsed,
  saveUiTheme,
  shellQuote,
  xrayStatsResetAtStorageKey
} from './storage.js';

cleanupSensitiveBrowserStorage();

const app = document.querySelector('#app');
const state = createInitialState();

function applyUiTheme(theme = state.uiTheme) {
  state.uiTheme = normalizeUiTheme(theme);
  document.body.dataset.theme = state.uiTheme;
  document.body.dataset.uiMode = state.uiMode === 'simple' ? 'simple' : 'advanced';
}

function setUiTheme(theme) {
  applyUiTheme(saveUiTheme(theme));
  render();
}

function toggleUiTheme() {
  setUiTheme(state.uiTheme === 'dark' ? 'light' : 'dark');
}

function applySidebarState(collapsed = state.sidebarCollapsed) {
  state.sidebarCollapsed = Boolean(collapsed);
  document.body.dataset.rail = state.sidebarCollapsed ? 'collapsed' : 'expanded';
}

function toggleSidebar() {
  applySidebarState(saveSidebarCollapsed(!state.sidebarCollapsed));
  render();
}

function openCommandPalette() {
  if (!state.token) return;
  state.commandPaletteOpen = true;
  state.commandPaletteQuery = '';
  state.commandPaletteIndex = 0;
  render();
  if (typeof requestAnimationFrame === 'function') {
    requestAnimationFrame(() => {
      const input = document.querySelector('#commandPaletteInput');
      input?.focus?.();
      input?.select?.();
    });
  }
}

function closeCommandPalette() {
  if (!state.commandPaletteOpen) return;
  state.commandPaletteOpen = false;
  state.commandPaletteQuery = '';
  state.commandPaletteIndex = 0;
  render();
}

function applyPrivacyMode(enabled = state.privacyMode) {
  state.privacyMode = Boolean(enabled);
  document.body.dataset.privacy = state.privacyMode ? 'on' : 'off';
}

function togglePrivacyMode() {
  applyPrivacyMode(savePrivacyMode(!state.privacyMode));
  state.message = state.privacyMode
    ? 'Режим приватности включён (Alt+P): адреса серверов, IP и подписки скрыты.'
    : 'Режим приватности выключен.';
  render();
}

applyUiTheme();
applyPrivacyMode();
applySidebarState();

if (typeof window !== 'undefined' && !window.__ruopenrayPrivacyHotkeyBound) {
  window.__ruopenrayPrivacyHotkeyBound = true;
  window.addEventListener('keydown', (event) => {
    const tag = String(event.target?.tagName || '').toLowerCase();
    const inField = tag === 'input' || tag === 'textarea' || tag === 'select' || event.target?.isContentEditable;
    if ((event.ctrlKey || event.metaKey) && !event.altKey && !event.shiftKey && String(event.key || '').toLowerCase() === 'k') {
      if (!state.token) return;
      event.preventDefault();
      if (state.commandPaletteOpen) closeCommandPalette();
      else openCommandPalette();
      return;
    }
    if (!event.ctrlKey && !event.metaKey && !event.altKey && !event.shiftKey && event.key === 'Escape') {
      if (state.quickAddMenuOpen || state.configHistoryOpen || state.deviceEditorOpen) {
        state.quickAddMenuOpen = false;
        state.configHistoryOpen = false;
        state.deviceEditorOpen = false;
        render();
        return;
      }
    }
    if (!event.ctrlKey && !event.metaKey && !event.altKey && !event.shiftKey && event.key === '/' && !inField && state.token && !state.commandPaletteOpen) {
      event.preventDefault();
      openCommandPalette();
      return;
    }
    if (!event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
    if (event.code !== 'KeyP') return;
    if (inField) return;
    event.preventDefault();
    togglePrivacyMode();
  });
  window.addEventListener('click', (event) => {
    if (state.quickAddMenuOpen && !event.target?.closest?.('.topbar-quick-add-wrap')) {
      state.quickAddMenuOpen = false;
      render();
    }
  });
}

function clearAuth() {
  cancelServerDraftSave();
  state.token = '';
  clearSensitiveSessionState(state, () => serverActions?.resetSubscriptionFallback());
  state.config = null;
  clearAuthToken({ preserveRemember: true });
  state.message = 'Сессия устарела. Войдите заново.';
  configureLogTimer?.();
  configureStatusTimer?.();
  render();
}

const api = createApiClient({
  getToken: () => state.token,
  onUnauthorized: clearAuth
});

function delay(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

async function keepOperationVisible(startedAt, minMs = 700) {
  const elapsed = Date.now() - startedAt;
  if (elapsed < minMs) await delay(minMs - elapsed);
}

async function request(path, options = {}) {
  return api.request(path, options);
}

async function persistServerMeta(items = state.serverMeta) {
  const result = await request('/api/server-meta', {
    method: 'POST',
    body: JSON.stringify({ items: items || {} })
  });
  if (result?.ok === false) {
    throw new Error(result.error || 'Не удалось сохранить метаданные серверов');
  }
  if (result?.items && typeof result.items === 'object') state.serverMeta = result.items;
  return result;
}

async function upload(path, formData, options = {}) {
  return api.upload(path, formData, options);
}

let serverDraftSaveTimer = null;
let serverDraftSaveSeq = 0;
let serverDraftSaveQueue = Promise.resolve();

function scheduleServerDraftSave(config) {
  if (!state.token || !config || typeof config !== 'object') return;
  if (state.serverDraftConflict) return;
  const seq = ++serverDraftSaveSeq;
  clearTimeout(serverDraftSaveTimer);
  state.serverDraftSaving = true;
  state.serverDraftError = '';
  serverDraftSaveTimer = setTimeout(() => { serverDraftSaveQueue = serverDraftSaveQueue.catch(() => {}).then(async () => {
    try {
      if (seq !== serverDraftSaveSeq || state.serverDraftConflict) return;
      const sendDraft = () => request('/api/config/draft', {
        method: 'POST',
        body: JSON.stringify({ config, expectedRevision: state.serverDraftRevision || '' })
      });
      let result;
      try {
        result = await sendDraft();
      } catch (firstError) {
        if (firstError?.payload?.busy === true) {
          await new Promise((resolve) => setTimeout(resolve, 350));
          if (seq !== serverDraftSaveSeq || state.serverDraftConflict) return;
          result = await sendDraft();
        } else {
          throw firstError;
        }
      }
      if (result.ok !== true) throw new Error(result.error || 'Черновик не сохранён');
      if (seq !== serverDraftSaveSeq) return;
      state.serverDraftRevision = result.revision || '';
      state.serverDraftExists = Boolean(result.exists);
      state.serverDraftSavedAt = result.updatedAt || '';
      state.serverDraftError = result.error || '';
    } catch (error) {
      if (seq !== serverDraftSaveSeq) return;
      if (error?.payload?.busy !== true && (error?.payload?.conflict === true || error?.status === 409 || /другой вкладке|Черновик изменился/.test(error.message || ''))) {
        state.serverDraftConflict = true;
      }
      if (seq === serverDraftSaveSeq) {
        state.serverDraftError = error.message || 'Не удалось сохранить черновик на роутере';
        render();
      }
    } finally {
      if (seq === serverDraftSaveSeq) state.serverDraftSaving = false;
    }
  }); }, 650);
}

async function cancelServerDraftSave() {
  clearTimeout(serverDraftSaveTimer);
  serverDraftSaveTimer = null;
  serverDraftSaveSeq += 1;
  state.serverDraftSaving = false;
  await serverDraftSaveQueue.catch(() => {});
}

let routeNamesSaveQueue = Promise.resolve();
function saveRouteNamesToServer(names) {
  if (!state.token) return;
  const body = JSON.stringify({ names: names || {} });
  routeNamesSaveQueue = routeNamesSaveQueue.then(async () => {
    try {
      return await request('/api/routing/names', { method: 'POST', body });
    } catch (error) {
      if (error?.status === 409 || error?.payload?.busy === true) {
        await new Promise((resolve) => setTimeout(resolve, 300));
        return await request('/api/routing/names', { method: 'POST', body });
      }
      throw error;
    }
  }).then((result) => {
    if (!result.ok) throw new Error(result.error || 'Не удалось сохранить названия маршрутов на роутере');
  }).catch((error) => {
    state.message = error.message || 'Не удалось сохранить названия маршрутов на роутере';
    render();
  });
}

const {
  syncConfig,
  syncLoggingSettings,
  syncServiceSettings,
  syncLanDnsStatus,
  lanDnsModeLabel
} = createConfigStateHelpers(state, { onDraftChange: scheduleServerDraftSave });

const routingModel = createRoutingModel({
  state,
  managedRouteTags,
  routeBundles,
  routeKinds,
  routePresets,
  proxyOutbounds: () => proxyOutbounds(),
  checkForTag: (tag) => checkForTag(tag),
  checkLabel: (result) => checkLabel(result),
  outboundAddress: (outbound) => outboundAddress(outbound),
  persistRouteNames: saveRouteNamesToServer
});
const {
  routeRules,
  routeBalancers,
  outboundOptions,
  balancerOptions,
  routeTargetOptions,
  routeTargetFlagMarkup,
  routeTargetStatus,
  encodedRouteTarget,
  splitRouteValues,
  routeTarget,
  routeRuleKey,
  compactRouteValue,
  readableRouteTag,
  routeTagValue,
  isRuOpenRayManagedRoute,
  routeRuleName,
  setRouteRuleName,
  copyRouteRuleName,
  saveRouteNames,
  describeRouteRule,
  routeStats,
  routeSectionDefinitions,
  routeCategoryForRule,
  routeRuleSource,
  routeStatsFor
} = routingModel;

function setRoutingDraft(rules) {
  const ordered = orderRoutingRules(rules, state.routeDefaultLast !== false, isRuOpenRayManagedRoute);
  if (ordered !== rules) state.selectedRouteRuleIndexes = [];
  rules = ordered;
  if (routingActions.migrateLegacyRouteGroups(rules)) saveRouteNames();
  const next = JSON.parse(JSON.stringify(state.config || {}));
  next.routing = next.routing && typeof next.routing === 'object' ? next.routing : {};
  next.routing.rules = rules;
  syncConfig(next);
}

function setRouteBalancersDraft(balancers) {
  const next = JSON.parse(JSON.stringify(state.config || {}));
  next.routing = next.routing && typeof next.routing === 'object' ? next.routing : {};
  next.routing.balancers = balancers;
  syncConfig(next);
}

function cloneRules(rules) {
  return JSON.parse(JSON.stringify(Array.isArray(rules) ? rules : []));
}

function cloneOutboundWithTag(outbound, tag) {
  const next = JSON.parse(JSON.stringify(outbound || {}));
  next.tag = tag;
  return next;
}

let disabledRoutesSaveQueue = Promise.resolve();
function saveDisabledRouteRules() {
  if (!state.token) return;
  const body = JSON.stringify({ rules: state.disabledRouteRules });
  disabledRoutesSaveQueue = disabledRoutesSaveQueue.then(() => request('/api/routing/disabled', {
    method: 'POST',
    body
  })).then((result) => {
    if (result?.ok === false) throw new Error(result.error || 'Не удалось сохранить отключенные правила на роутере');
  }).catch((error) => {
    state.message = error.message || 'Не удалось сохранить отключенные правила на роутере';
    render();
  });
}

async function refreshDisabledRouteRules() {
  try {
    const result = await request('/api/routing/disabled');
    if (Array.isArray(result.rules)) {
      state.disabledRouteRules = result.rules.filter((item) => item && item.rule);
    }
  } catch {
    state.disabledRouteRules = [];
  }
}



const xrayConfigModel = createXrayConfigModel(state);
const {
  configInbounds,
  configOutbounds,
  advancedInbounds,
  currentSnifferSettings,
  tcpFastOpenDraftEnabled,
  currentDnsMode,
  outboundAddress,
  outboundTransport
} = xrayConfigModel;

let serverActions;
const checkServers = (...args) => serverActions.checkServers(...args);

const observatoryActions = createObservatoryActions({
  state,
  syncConfig,
  render,
  routeBalancers,
  proxyOutbounds: () => proxyOutbounds(),
  checkServers
});
const {
  strategyObserverType,
  observatoryConfig,
  burstObservatoryConfig,
  observatorySelectors,
  burstObservatorySelectors,
  outboundMatchesSelectors,
  observatoryMatchedOutbounds,
  observatoryRequiredBalancers,
  applyObserverForStrategy,
  observerLabel,
  balancerStrategyLabel,
  enableObservatoryForProxy,
  checkObservatoryTargets
} = observatoryActions;

const activeProxyTagForRouting = (...args) => activeProxyTag(...args);

function resolveRoutingAlias(tag) {
  const value = String(tag || '').trim();
  if (value === 'proxy') return activeProxyTagForRouting() || 'proxy';
  return value;
}

const routingDsl = createRoutingDsl({
  state,
  escapeHtml,
  resolveRoutingAlias,
  routeStatsFor
});
const {
  parseRoutingDsl,
  isDslDefaultRule,
  dslPreviewStats,
  dslPreviewView
} = routingDsl;





const routingActions = createRoutingActions({
  state,
  render,
  escapeHtml,
  routeKinds,
  routePresets,
  routeBundles,
  hiddenBuiltinRoutePresetKeys,
  request,
  parseRoutingDsl,
  isDslDefaultRule,
  dslPreviewStats,
  dslPreviewView,
  routeRules,
  setRoutingDraft,
  activeProxyTag: activeProxyTagForRouting,
  balancerOptions,
  splitRouteValues,
  routeTarget,
  routeRuleKey,
  readableRouteTag,
  encodedRouteTarget,
  isRuOpenRayManagedRoute,
  routeRuleName,
  setRouteRuleName,
  copyRouteRuleName,
  saveRouteNames,
  describeRouteRule,
  routeTargetFlagMarkup,
  routeTargetStatus,
  routeSectionDefinitions,
  routeCategoryForRule,
  routeRuleSource,
  routeTargetOptions,
  saveDisabledRouteRules
});
const {
  previewRoutingDsl,
  configAnalysisView,
  applyRoutingDsl,
  addRoutingRule,
  testRouteRuleTarget,
  resetRouteRuleForm,
  routeRuleFromForm,
  openRoutingRuleEditor,
  duplicateRoutingRule,
  bitTorrentPolicy,
  setBitTorrentPolicy,
  saveRoutingRuleEdit,
  addRoutingPreset,
  normalizePresetRule,
  applySelectedRoutingPresets,
  routePresetRules,
  routePresetTitle,
  routePresetDetail,
  routeRuleConditionCount,
  routePresetConditionCount,
  routePresetInstallSummary,
  routePresetInstallLabel,
  builtinRoutePresetEntries,
  ruleCountLabel,
  customRoutePreset,
  customRoutePresetEntries,
  saveCustomRoutePresets,
  scenarioIdFromTitle,
  routeRuleToDslLines,
  clearRoutePresetEditor,
  newRoutingPreset,
  editRoutingPreset,
  previewRoutePresetEdit,
  routePresetCheckResultView,
  applyRoutePresetEdit,
  saveRoutePresetEdit,
  deleteCustomRoutePreset,
  checkRoutePresetSource,
  saveRoutePresetSource,
  updateRoutePresetSources,
  deleteRoutePresetSource,
  toggleRoutePresetSource,
  removeRoutingRule,
  removeRoutingRuleRange,
  disableRoutingRule,
  disableRoutingRuleRange,
  removeSelectedRoutingRules,
  disableSelectedRoutingRules,
  restoreDisabledRouteRule,
  deleteDisabledRouteRule,
  visibleRoutingRuleItems,
  managedRoutingRuleItems,
  routeRowHtml,
  orderedRouteList,
  disableVisibleRoutingRules,
  restoreAllDisabledRouteRules,
  updateRoutingTarget,
  updateRoutingTargetRange,
  openRouteTargetReplaceDialog,
  openSelectedRouteTargetReplaceDialog,
  closeRouteTargetReplaceDialog,
  applyRouteTargetReplacement,
  routeTargetReplacementSummary,
  moveRoutingRule,
  moveRoutingRuleInsideGroup,
  moveRoutingRuleRange,
  reorderRoutingRule,
  reorderRoutingRuleInsideGroup,
  reorderRoutingRuleRange,
  renameRoutingRule,
  selectedRouteRuleIndexes,
  toggleRouteRuleSelection,
  toggleRouteRuleSelectionIndexes,
  clearRouteRuleSelection,
  selectVisibleRouteRules,
  openSelectedRouteGroupDialog,
  closeSelectedRouteGroupDialog,
  createSelectedRouteGroup,
  groupRoutingRuleWithNext,
  renameRoutingRuleGroup,
  openRoutingRuleGroupEditor
} = routingActions;


const serverModel = createServerModel({
  state,
  configOutbounds,
  routeRules,
  routeBalancers,
  routeTarget,
  outboundAddress,
  outboundTransport,
  outboundMatchesSelectors,
  observatorySelectors,
  burstObservatorySelectors,
  strategyObserverType,
  observerLabel,
  checkForTag,
  checkLabel,
  ruleCountLabel,
  escapeHtml,
  splitRouteValues
});
const {
  outboundUsage,
  serverStats,
  isSystemOutbound,
  proxyOutbounds,
  inferredActiveProxyTag,
  activeProxyTag,
  activeProxyOutbound,
  setActiveServerTag,
  proxyRuleStrategyStats,
  proxyRuleSampleLabel,
  proxyDirectionSummary,
  proxyDirectionTitle,
  proxyDirectionDetail,
  dashboardProxyDirectionCards,
  balancerSelectorMatches,
  balancerTargetOptions,
  balancerMatchesTag,
  serverSubscriptionPool,
  serverBalancerLinks,
  serverObserverLabels,
  serverLocationChip,
  serverMetaChips,
  balancerObserverSummary,
  balancerMembersView
} = serverModel;

const routeBalancerActions = createRouteBalancerActions({
  state,
  render,
  routeBalancers,
  routeRules,
  splitRouteValues,
  setRouteBalancersDraft,
  syncConfig,
  balancerTargetOptions
});
const {
  resetRouteBalancerForm,
  openRouteBalancerDialog,
  closeRouteBalancerDialog,
  setRouteBalancerSelector,
  moveRouteBalancerSelector,
  saveRouteBalancer,
  removeRouteBalancer
} = routeBalancerActions;

function checkForTag(tag) {
  const result = state.serverChecks[tag];
  if (!result) return null;
  const outbound = configOutbounds().find((item) => item?.tag === tag);
  if (!outbound) return null;
  const endpoint = outbound.settings?.servers?.[0] || outbound.settings?.vnext?.[0] || outbound.settings;
  if (result.protocol !== undefined && result.protocol !== outbound.protocol) return null;
  if (result.address !== undefined && result.address !== (endpoint?.address || '')) return null;
  if (result.port !== undefined && Number(result.port || 0) !== Number(endpoint?.port || 0)) return null;
  if (result.network !== undefined && result.network !== (outbound.streamSettings?.network || 'tcp')) return null;
  if (result.security !== undefined && result.security !== (outbound.streamSettings?.security || 'none')) return null;
  return result;
}

function checkLabel(result) {
  if (!result) return 'не проверен';
  if (result.skipped) return 'нет адреса для проверки';
  if (!result.ok && result.errorCode) return ({ dns: 'Ошибка DNS', tls: 'Ошибка TLS', auth: 'Ошибка авторизации', timeout: 'Таймаут туннеля', connect: 'Нет соединения', http: 'Ошибка проверочного сайта', core: 'Ошибка запуска Xray', mixed: 'Несколько ошибок проверки', tunnel: 'Ошибка туннеля' })[result.errorCode] || 'Ошибка проверки';
  if (result.httpOk === false && result.endpointOk) {
    const error = String(result.error || '').toLowerCase();
    if (error.includes('timeout') || error.includes('deadline')) return 'порт открыт, HTTP таймаут';
    return 'порт открыт, HTTP не прошел';
  }
  if (result.httpOk === false) return 'HTTP не прошел';
  if (result.ok && result.httpOk === true) return `${result.httpLatencyMs || result.latencyMs || 0} мс`;
  if (result.ok && result.method === 'http') return `${result.latencyMs || 0} мс`;
  if (result.endpointOk) return 'порт открыт';
  if (result.pingOk) return 'ping есть';
  return 'нет ответа';
}

function checkMethodLabel(result) {
  if (!result) return 'не проверен';
  if (result.method === 'http') return 'HTTP';
  return 'порт сервера';
}

function proxyInboundTags() {
  const tags = configInbounds()
    .map((item) => item?.tag)
    .filter((tag) => tag && /transparent|rule|socks|http/.test(tag));
  return tags.length ? [...new Set(tags)] : undefined;
}

const devicesModel = createDevicesModel({
  state,
  routeRules,
  routeRuleName,
  describeRouteRule,
  splitRouteValues,
  escapeHtml,
  formatDuration
});
const {
  leaseByIp,
  leaseSearchText,
  routeLeasePicker,
  deviceRules,
  deviceStats,
  normalizeDeviceIp
} = devicesModel;

const dnsModel = createDnsModel({ state });
const {
  dnsConfig,
  describeDnsServer,
  dnsAddressHasPort,
  normalizeDnsAddressInput,
  dnsStats,
  dnsAnswerText,
  ensureDnsServer
} = dnsModel;

const firewallModel = createFirewallModel({
  state,
  configInbounds,
  configOutbounds,
  routeRules,
  splitRouteValues,
  deviceRules,
  routeRuleName,
  describeRouteRule
});
const {
  firewallInfo,
  firewallPorts,
  firewallDeviceChoices,
  firewallSelectedDevices,
  firewallPolicyPreview,
  firewallCommands,
  firewallPayload,
  firewallSafetyCheck,
  firewallReadyStatus,
  firewallPendingReasons
} = firewallModel;

const firewallActions = createFirewallActions({
  state,
  request,
  render,
  refresh: (...args) => runtimeController.refresh(...args),
  delay,
  firewallPayload,
  firewallCommands,
  firewallSafetyCheck,
  firewallReadyStatus
});
const firewallMapController = createFirewallMapController({ state, request, render });
const {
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
  setFirewallBlockQuic,
  setQuicPolicy,
  setFirewallKillSwitchEnabled,
  setFirewallKillSwitchDomainMode,
  setFirewallKillSwitchDeviceMode,
  toggleFirewallKillSwitchDevice,
  setFirewallKillSwitchTargets
} = firewallActions;

const runtimeController = createRuntimeController({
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
  afterRefresh: () => updatesActions.resumeAppUpdate()
});
const {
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
} = runtimeController;

const compatActions = createCompatActions({
  state,
  request,
  render,
  refresh,
  syncConfig,
  refreshDomainMonitor
});
const {
  refreshCompatibility,
  controlB4,
  b4Connect,
  b4Api,
  b4PrepareDirect,
  b4Direct
} = compatActions;

const serverModeActions = createServerModeActions({
  state,
  request,
  render
});
const {
  refreshServerMode,
  ensureServerModeLoaded,
  setServerModeEnabled,
  addServerModeXrayInbound,
  addServerModeClient,
  addServerModeAWGServer,
  addServerModeAWGPeer,
  generateServerModeAWGServerKey,
  generateServerModeAWGPeerKey,
  exportServerModeAWGPeer,
  downloadServerModeAWGClientExport,
  generateServerModeRealityKey,
  exportServerModeClient,
  downloadServerModeClientExport,
  saveServerMode,
  previewServerMode,
  previewServerModeFirewall,
  applyServerModeFirewall,
  disableServerModeFirewall,
  applyServerModeAWGRuntime,
  disableServerModeAWGRuntime,
  applyServerMode,
  deleteServerModeInbound,
  deleteServerModeClient,
  deleteServerModeAWGServer,
  deleteServerModeAWGPeer,
  updateServerModeField,
  setServerModeAccessMode
} = serverModeActions;

const amneziaActions = createAmneziaActions({
  state,
  request,
  render,
  syncConfig
});
const {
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
} = amneziaActions;

const setupModel = createSetupModel({
  state,
  byteSize,
  firewallInfo,
  firewallReadyStatus,
  proxyOutbounds,
  request,
  syncConfig,
  ensureDnsServer
});
const {
  setupReadiness,
  loadSetupSnapshot,
  saveSetupSnapshot,
  restoreSetupSnapshot,
  persistSetupSnapshot,
  clearSetupSnapshot,
  captureSetupSnapshot,
  lanDnsRestorePayload,
  setupRuleSignature,
  isIpLiteral,
  hostnameFromUrl,
  serverBootstrapDomains,
  ensureDnsBootstrapHosts,
  isSetupManagedRule,
  normalizeSetupRules,
  setupFallbackModeFromConfig,
  prepareSetupDraft
} = setupModel;

const setupActions = createSetupActions({
  state,
  request,
  render,
  refresh,
  syncLanDnsStatus,
  lanDnsModeLabel,
  setupReadiness,
  loadSetupSnapshot,
  restoreSetupSnapshot,
  persistSetupSnapshot,
  captureSetupSnapshot,
  clearSetupSnapshot,
  lanDnsRestorePayload,
  setupFallbackModeFromConfig,
  prepareSetupDraft,
  applyFirewallWithRetry,
  firewallReadyStatus,
  cancelServerDraftSave
});
const {
  openInstallWizard,
  openSetupWizard,
  setupPrepareDraft,
  waitForLanDnsReadiness,
  runSetupWizard,
  rollbackSetupWizard
} = setupActions;

const settingsActions = createSettingsActions({
  state,
  request,
  render,
  refresh,
  refreshLogs,
  configureLogTimer,
  configureStatusTimer,
  syncLoggingSettings,
  syncServiceSettings,
  resetSubscriptionFallback: () => serverActions?.resetSubscriptionFallback(),
  cancelServerDraftSave
});
const {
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
} = settingsActions;

const loginViewController = createLoginView({
  state,
  app,
  escapeHtml,
  login
});
const { loginView } = loginViewController;

const updatesActions = createUpdatesActions({
  state,
  request,
  upload,
  render,
  refresh,
  canReloadApp: () => !state.interfaceFormEdited && !configHasUnappliedChanges() && !firewallHasUnappliedChanges()
    && !state.setupApplying && !state.setupRollbacking
    && (!state.busyAction || state.busyAction === 'updateApp')
    && !document.querySelector('[role="dialog"], [data-modal]'),
  reloadApp: () => location.reload(),
  geoSelectedPresetIds: (...args) => geoSelectedPresetIds(...args)
});
const {
  updateCore,
  updateApp,
  reloadUpdatedApp,
  checkAppUpdate,
  appVersionClick,
  updateGeo,
  checkGeoAudit,
  saveGeoSchedule,
  installCorePackage,
  cleanupGeoBackups,
  uploadGeoFile,
  deleteGeoFile,
  cleanupExtraGeoDat,
  cleanGeoSourcePayload,
  saveGeoSources,
  addGeoSource,
  editGeoPreset,
  resetGeoPresetOverride,
  editGeoSource,
  cancelGeoSourceEdit,
  removeGeoSource,
  toggleGeoSourceEnabled,
  addGeoList,
  editGeoList,
  cancelGeoListEdit,
  loadGeoCatalog,
  openGeoCatalogCategory,
  saveGeoCatalogCategory,
  removeGeoList,
  toggleGeoListEnabled
} = updatesActions;

function addGeoListToRouting(id) {
  const list = state.geoUserLists.find((item) => item.id === id);
  if (!list || !Array.isArray(list.items) || !list.items.length) return;
  const target = ['direct', 'block'].includes(list.target) ? list.target : activeProxyTagForRouting();
  const rule = {
    type: 'field',
    outboundTag: target,
  };
  if (list.kind === 'ip') rule.ip = [...list.items];
  else rule.domain = [...list.items];
  setRoutingDraft([...cloneRules(routeRules()), rule]);
  setRouteRuleName(rule, list.name || 'Geo-список');
  saveRouteNames();
  state.message = `Geo-список «${list.name || id}» добавлен в черновик маршрутизации`;
  render();
}

const configActions = createConfigActions({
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
});
const {
  enableHotRouting,
  testConfig,
  applyConfig,
  setXrayStats,
  resetXrayStats,
  analyzeConfig,
  restoreLatestBackup,
  downloadConfig,
  downloadAnonymizedConfig
} = configActions;

async function applyConfigAndFirewall() {
  const configDirty = configHasUnappliedChanges();
  const firewallDirty = firewallHasUnappliedChanges();
  if (!configDirty && !firewallDirty) {
    state.message = 'Непримененных изменений нет';
    render();
    return;
  }

  const steps = [
    configDirty ? { id: 'check-xray', label: 'Проверяю черновик Xray перед применением', status: 'pending' } : null,
    configDirty ? { id: 'apply-xray', label: 'Применяю конфигурацию Xray', status: 'pending' } : null,
    firewallDirty ? { id: 'apply-firewall', label: 'Применяю nftables без перезапуска Xray', status: 'pending' } : null,
    { id: 'refresh', label: 'Обновляю состояние панели', status: 'pending' }
  ].filter(Boolean);
  const setSteps = (updates) => {
    state.applySteps = (state.applySteps.length ? state.applySteps : steps).map((step) => {
      const update = updates.find((item) => item.id === step.id);
      return update ? { ...step, ...update, label: update.label || step.label } : step;
    });
    const current = state.applySteps.find((step) => step.status === 'running') || state.applySteps.find((step) => step.status === 'pending');
    state.busyLabel = current?.label || 'Применяю изменения';
    render();
  };
  const setStep = (id, status, label = '') => setSteps([{ id, status, label }]);
  state.applySteps = steps;
  state.applyAttemptDraftText = state.jsonDraft;
  state.busyAction = 'apply';
  state.busyLabel = steps[0]?.label || 'Применяю изменения';
  render();
  try {
    if (configDirty) {
      setStep('check-xray', 'running');
      const applied = await applyConfig({
        refreshAfter: false,
        onProgress: (snapshot) => setSteps(configApplyProgressStages(snapshot)),
        progressMessage: firewallDirty
          ? 'Проверяю и применяю конфигурацию Xray, затем обновлю firewall...'
          : 'Проверяю и применяю конфигурацию Xray...',
        successMessage: firewallDirty
          ? 'Xray применен, применяю firewall...'
          : 'Конфигурация Xray применена'
      });
      setStep('check-xray', 'done', 'Черновик Xray проверен');
      setStep('apply-xray', 'done', applied?.restart?.mode === 'hot-routing' ? 'Правила применены без перезапуска Xray' : 'Xray перезапущен с новой конфигурацией');
    }

    if (firewallDirty || firewallHasUnappliedChanges()) {
      setStep('apply-firewall', 'running');
      const result = await applyFirewall({
        busyAction: 'apply',
        busyLabel: configDirty ? 'Применяю firewall без перезапуска Xray' : '',
        successMessage: configDirty
          ? 'Xray и firewall применены'
          : 'Firewall-правила применены и сохранены для автозагрузки'
      });
      if (!state.busyAction) state.busyAction = 'apply';
      if (result?.needsConfirmation) {
        setStep('apply-firewall', 'pending', 'Требуется подтверждение правил firewall');
        return result;
      }
      if (result?.ok !== true || !firewallReadyStatus(result.status || state.firewallStatus)) {
        throw new Error(result?.error || state.message || 'Firewall не подтвердил применение правил');
      }
      setStep('apply-firewall', 'done', 'Firewall применен');
    }
    setStep('refresh', 'running', 'Обновляю состояние панели');
    await refresh({ renderAfter: false });
    setStep('refresh', 'done', 'Состояние обновлено');
  } catch (error) {
    if (!state.applySteps.some((step) => step.status === 'error')) {
      if (error?.payload?.test?.ok === true) setStep('check-xray', 'done', 'Черновик Xray проверен');
      const current = state.applySteps.find((step) => step.status === 'running') || state.applySteps.find((step) => step.status === 'pending');
      if (current) {
        const isConflict = error?.status === 409 && error?.payload?.conflict === true;
        setStep(current.id, 'error', isConflict ? 'Конфликт версий конфигурации' : `${current.label}: ошибка`);
      }
    }
    throw error;
  } finally {
    if (state.busyAction === 'apply') state.busyAction = '';
    state.busyLabel = '';
    render();
  }
}

async function discardPendingChanges() {
  if (state.configApplying || state.firewallSaving || state.busyAction === 'apply') return;
  await cancelServerDraftSave();
  state.serverDraftSaving = false;
  state.serverDraftError = '';
  await request('/api/config/draft', { method: 'DELETE', body: JSON.stringify({ expectedRevision: state.serverDraftRevision || '' }) });
  state.serverDraftRevision = '';
  state.serverDraftConflict = false;
  state.applySteps = [];
  state.localProxyForm = null;
  await refresh({ renderAfter: false });
  state.message = 'Черновик удалён. Показана действующая конфигурация роутера.';
  render();
}

async function reloadServerDraft() {
  if (!confirm('Загрузить актуальный черновик с роутера? Локальные несохранённые изменения будут заменены.')) return;
  await cancelServerDraftSave();
  const draft = await request('/api/config/draft');
  const activeConfig = draft.activeConfig || await request('/api/config');
  syncConfig(draft.exists ? draft.config : activeConfig, { activeConfig, fromServer: true, forceDraft: true, serverDraft: draft });
  state.localProxyForm = null;
  state.serverDraftConflict = false;
  state.activeConfigConflict = false;
  state.message = 'Загружен актуальный черновик роутера.';
  render();
}








const importActions = createImportActions({
  state,
  request,
  render,
  refresh,
  syncConfig,
  applyConfig,
  isSystemOutbound,
  cloneOutboundWithTag,
  routeRules,
  activeProxyTag,
  setRoutingDraft,
  setActiveServerTag,
  persistServerMeta
});
const {
  importLink,
  serverImportPreviewItem,
  activeProfileName,
  suggestedSubscriptionBalancerTag,
  setActiveProxyDraft,
  importToCurrent,
  importSubscriptionToCurrent,
  previewImport,
  previewSubscription,
  importSubscription
} = importActions;

serverActions = createServerActions({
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
  saveDisabledRouteRules,
  applyConfig
});
const {
  removeOutbound,
  openServerEditor,
  closeServerEditor,
  setServerEditCountry,
  updateServerEditField,
  saveServerEdit,
  routeAllToOutbound,
  saveServerCheckHistorySettings,
  fallbackSubscriptionPool,
  cancelSubscriptionFallback,
  selectSubscriptionCandidate,
  checkSubscriptionCandidate,
  refreshSubscriptionPool,
  refreshAllSubscriptions,
  saveSubscriptionSchedule,
  setSubscriptionScheduleEnabled,
  exportSubscriptionCandidates,
  deleteSubscriptionPool
} = serverActions;

const profileActions = createProfileActions({
  state,
  request,
  render,
  refresh
});
const {
  activateProfile,
  openProfileEditor,
  closeProfileEditor,
  saveProfileEditor,
  deleteProfile,
  downloadProfile,
  createProfileFromCurrent,
  saveProfile,
  backup
} = profileActions;










































const sniActions = createSniActions({
  state,
  request,
  render,
  outboundAddress,
  activeProxyOutbound
});
const {
  scanSni,
  focusSniResult
} = sniActions;

const devicesActions = createDevicesActions({
  state,
  render,
  normalizeDeviceIp,
  proxyInboundTags,
  routeRules,
  setRoutingDraft
});
const {
  addDeviceRule,
  updateDeviceRule,
  removeDeviceRule
} = devicesActions;

const dnsActions = createDnsActions({
  state,
  request,
  render,
  syncConfig,
  syncLanDnsStatus,
  activeProxyTag,
  splitRouteValues,
  dnsConfig,
  normalizeDnsAddressInput,
  ensureDnsBootstrapHosts
});
const {
  addDnsServer,
  saveDnsHost,
  editDnsHost,
  removeDnsHost,
  applyDnsGuardPreset,
  removeDnsServer,
  moveDnsServer,
  prioritizeDohDnsServers,
  editDnsPolicy,
  saveDnsPolicy,
  clearDnsPolicy,
  checkDnsServer,
  checkDnsDiagnostics,
  applyLanDnsUpstream,
  applyDnsBootstrapHosts,
  previewLanDnsUpstream
} = dnsActions;

const adguardActions = createAdguardActions({ state, request, render, syncLanDnsStatus, refreshDomainMonitor });

const v075Actions = createV075Actions({
  state,
  request,
  render,
  syncConfig,
  refresh: () => refresh(),
  handleTabLoaded: (tab) => handleTabLoaded(tab),
  addDnsServerAddress: (addr) => {
    void addDnsServer({ addressOverride: addr, domainsOverride: [], skipAuth: true });
  },
  routeKinds,
  routeTargetOptions,
});

const setupView = createSetupView({
  state,
  shellQuote,
  escapeHtml,
  byteSize,
  setupReadiness,
  loadSetupSnapshot,
  firewallReadyStatus,
  firewallPorts,
});
const {
  normalizeCoreVersion,
  versionParts,
  compareCoreVersions,
  installedCoreVersion,
  releaseDate,
  filteredCoreReleases,
  coreUpdateInfo,
  coreReleaseBadge,
  appVersionPill,
  coreArchitectureText,
  githubInstallCommand
} = setupView;

const xrayDraftActions = createXrayDraftActions({
  state,
  render,
  syncConfig,
  advancedInbounds,
  currentSnifferSettings,
  proxyOutbounds,
  normalizeSetupRules,
  firewallCommands,
  githubInstallCommand
});
const {
  setSnifferDraft,
  setTcpFastOpenDraft,
  setDnsModeDraft,
  prepareTransparentDraft,
  prepareDnsInboundDraft,
  prepareAdguardAfterXrayDraft,
  prepareAdguardBeforeXrayDraft,
  disableAdguardCompatDraft,
  saveLocalProxyDraft,
  copyFirewallCommands,
  copyInstallCommand
} = xrayDraftActions;

const {
  setupPage,
  installWizardDialog,
  coreUpdateDialog
} = setupView;
const dashboardView = createDashboardView({
  state,
  labels,
  escapeHtml,
  routeStats,
  deviceStats,
  dnsStats,
  coreUpdateInfo,
  proxyOutbounds,
  deviceRules,
  outboundAddress,
  logsPanel: (...args) => logsPanel(...args),
  byteSize,
  fmtUptime,
  byteRate,
  numberValue,
  activeProxyTag,
  configOutbounds,
  releaseDate,
  coreReleaseBadge,
  outboundTransport,
  proxyDirectionSummary,
  proxyDirectionTitle,
  proxyDirectionDetail,
  dashboardProxyDirectionCards,
  checkForTag,
  checkLabel,
  checkMethodLabel,
  serverLocationChip,
  configHasUnappliedChanges,
  pendingApplyProgressVisible,
  mainApplyFallbackVisible,
});
const {
  checkModeLabel,
  coreStat,
  dashboard,
  dashboardServerSwitch,
  dashboardSystemStats,
  flowStep,
  isCheckingServer,
  metricIcon,
  metricStat,
  operationProgressView,
  quickAction,
  serverCheckButton,
  serverTrafficView,
  stat,
  trafficMetricStat,
  trafficMonitor,
  xrayActiveGraph,
  xrayActiveStats,
  xrayCoreDashboard,
  xrayDashboardStats,
  xrayStatsGroupLabel,
  xrayStatsOutbound,
  xrayStatsOutboundConfig,
  xrayStatsPanel,
  xrayStatsPeriodLabel,
  xrayStatsSeriesPath,
  xrayStatsShare,
  xrayStatsTotals
} = dashboardView;

const importDialogView = createImportDialogView({
  state,
  escapeHtml,
  checkForTag,
  checkLabel,
  outboundTransport,
  outboundAddress,
  serverCheckButton,
  suggestedSubscriptionBalancerTag,
  serverImportPreviewItem,
});
const {
  importButton,
  serverMini,
  emptyMini,
  importDialog,
  previewBox
} = importDialogView;

const serversView = createServersView({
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
  routingBalancersPanel: (...args) => routingBalancersPanel(...args),
  serverCheckButton,
  serverLocationChip,
  serverMetaChips,
  serverStats,
  serverTrafficView,
  state,
  stat,
});
const {
  serverCard,
  subscriptionPoolCard,
  serverAvailabilityPanel,
  serversPanel
} = serversView;

const sniView = createSniView({
  state,
  escapeHtml,
  stat,
  outboundAddress,
  activeProxyOutbound,
});
const {
  clamp,
  ipParts,
  sniRadar,
  sniPanel
} = sniView;

const geoView = createGeoView({ state, escapeHtml, stat });
const {
  fileSize,
  geoSelectedPresetIds,
  geoSelectedPresets,
  geoRequiredSpace,
  geoDiskWarning,
  selectedGeoPreset,
  geoActionLabel,
  geoNandCard,
  geoPurposeLabel,
  geoEditorPanel,
  geoPanel
} = geoView;

const dnsView = createDnsView({
  activeProxyTag,
  configInbounds,
  currentDnsMode,
  describeDnsServer,
  dnsAnswerText,
  dnsConfig,
  dnsStats,
  escapeHtml,
  lanDnsModeLabel,
  routeRules,
  state,
  stat,
});
const { dnsPanel } = dnsView;

const compatView = createCompatView({
  state,
  escapeHtml
});
const { compatPanel } = compatView;

const serverModeView = createServerModeView({
  state,
  escapeHtml
});
const { serverModePanel } = serverModeView;

const amneziaView = createAmneziaView({
  state,
  escapeHtml
});
const { amneziaPanel } = amneziaView;

const auxPanelsView = createAuxPanelsView({
  state,
  labels,
  escapeHtml,
  stat,
  deviceRules,
  deviceStats,
  outboundOptions,
  leaseSearchText,
  formatDuration,
  leaseByIp,
});
const {
  devicesPanel,
  profilesPanel,
  logsPanel,
  accessLogRows,
  accessLogTable
} = auxPanelsView;

function applyLeaseSearch(scope, query) {
  const text = String(query || '').trim().toLowerCase();
  let visible = 0;
  scope.querySelectorAll('[data-lease-search-item]').forEach((item) => {
    const match = !text || String(item.dataset.leaseSearchText || '').includes(text);
    item.hidden = !match;
    if (match) visible += 1;
  });
  scope.querySelectorAll('[data-lease-search-empty]').forEach((item) => {
    item.hidden = visible !== 0 || !text;
  });
}

const diagnosticsModel = createDiagnosticsModel({
  state,
  routeRules,
  describeRouteRule,
  isIpLiteral,
});
const {
  domainDiagnosticRows,
  isPrivateIp,
  cleanLogHost,
  logEvents,
  aggregateLogDevices,
  aggregateLogDomains,
  domainMonitorProtocols,
  domainMonitorDevicesText,
  domainMonitorHost,
  domainMonitorMatchesFilter,
  domainMonitorMatchesDevice,
  domainMonitorMatchesQuery,
  domainMonitorRows,
  domainMonitorFilterCounts,
  currentDomainMonitor,
  monitoredDomains,
  monitoredDevices,
  monitoredEvents,
  monitorSourceLabel,
  selectedDomainMonitorDevice,
  domainMonitorDomainQuality
} = diagnosticsModel;

const diagnosticsActions = createDiagnosticsActions({
  state,
  request,
  render,
  byteSize,
  xrayActiveStats,
  activeProxyTag,
});
const {
  nftBytes,
  totalXrayStatsBytes,
  triggerBrowserTraffic,
  runConnectivityDiagnostics,
  runDpiDiagnostics,
  startClientTrafficTest,
  finishClientTrafficTest
} = diagnosticsActions;

const diagnosticsView = createDiagnosticsView({
  accessLogRows,
  accessLogTable,
  activeProxyTag,
  aggregateLogDomains,
  burstObservatoryConfig,
  burstObservatorySelectors,
  byteRate,
  byteSize,
  checkForTag,
  checkLabel,
  configInbounds,
  deviceRules,
  domainDiagnosticRows,
  domainMonitorDevicesText,
  domainMonitorDomainQuality,
  domainMonitorFilterCounts,
  domainMonitorHost,
  domainMonitorMatchesFilter,
  domainMonitorMatchesDevice,
  domainMonitorMatchesQuery,
  domainMonitorProtocols,
  domainMonitorRows,
  currentDomainMonitor,
  escapeHtml,
  isIpLiteral,
  logsPanel,
  monitorSourceLabel,
  monitoredDevices,
  monitoredDomains,
  monitoredEvents,
  selectedDomainMonitorDevice,
  observatoryConfig,
  observatoryMatchedOutbounds,
  observatoryRequiredBalancers,
  observatorySelectors,
  outboundAddress,
  outboundMatchesSelectors,
  proxyOutbounds,
  sniPanel,
  stat,
  state,
  strategyObserverType,
  trafficMonitor,
  xrayActiveStats,
  xrayStatsPanel,
  xrayStatsTotals,
});
const {
  clientTrafficTestView,
  diagnosticsChainView,
  diagnosticsPanel,
  observatoryPanel
} = diagnosticsView;
const routingView = createRoutingView({
  state,
  firewallMapPanel: () => firewallMapPanel(state, escapeHtml),
  escapeHtml,
  operationProgressView,
  stat,
  routeRules,
  routeStats,
  routeTargetOptions,
    visibleRoutingRuleItems,
    managedRoutingRuleItems,
    routeSectionDefinitions,
  orderedRouteList,
  bitTorrentPolicy,
  describeRouteRule,
  routeRuleName,
  routeCategoryForRule,
  resolveRoutingAlias,
  dslPreviewView,
  configAnalysisView,
  builtinRoutePresetEntries,
  customRoutePresetEntries,
  ruleCountLabel,
  routePresetConditionCount,
  routePresetInstallSummary,
  routePresetInstallLabel,
  routeBalancers,
  observatoryPanel,
  balancerSelectorMatches,
  balancerObserverSummary,
  balancerStrategyLabel,
  balancerMembersView,
  currentSnifferSettings,
  tcpFastOpenDraftEnabled,
  firewallInfo,
  firewallReadyStatus,
  firewallPendingReasons,
  firewallPolicyPreview,
  firewallSafetyCheck,
  firewallDeviceChoices,
  firewallSelectedDevices,
  firewallCommands,
  geoEditorPanel,
  geoPanel,
});
const {
  routingRulesPanel,
  routingScenariosPanel,
  routingBalancersPanel,
  interceptAdvancedSections,
  interceptAdvancedAccordion,
  routingPanel,
  firewallPanel,
  firewallApplyPanel
} = routingView;

function placeholder(title, body) {
  return `
    <section class="panel">
      <div class="panel-title"><div><h2>${title}</h2><span>${body}</span></div></div>
      <p class="muted">Раздел подготовлен в MVP и будет подключен следующим шагом: визуальные правила маршрутизации, firewall/TProxy, GeoIP/GeoSite и настройки.</p>
    </section>
  `;
}

function loadingDashboard() {
  return `
    <section class="dash-hero is-loading">
      <div class="dash-status">
        <span class="eyebrow">Состояние роутера</span>
        <h2>Проверяем Xray</h2>
        <p>Получаем статус сервиса, ядра и активной конфигурации с OpenWrt.</p>
      </div>
      <div class="dash-actions">
        <button class="btn secondary" data-action="refresh">Обновить статус</button>
      </div>
    </section>

    <section class="stats stats-dashboard">
      ${stat('Сервис', 'Проверяем', 'Ждём ответ OpenWrt service manager')}
      ${stat('Ядро', 'Проверяем', 'Пока не показываем действия установки')}
    </section>

    <section class="panel">
      <div class="panel-title">
        <div><h2>Загрузка панели</h2><span>Это занимает пару секунд после обновления страницы или перезапуска сервиса.</span></div>
      </div>
      <p class="muted">Если статус долго не появляется, проверьте доступность RuOpenRay UI и повторите обновление.</p>
    </section>
  `;
}

const settingsView = createSettingsView({ state, byteSize, escapeHtml });
const { settingsPanel } = settingsView;

let cachedDraftRaw = null;
let cachedDraftNormalized = '';
let cachedDraftParsed = null;
let cachedAppliedRaw = null;
let cachedAppliedParsed = null;
let cachedPendingAppliedRaw = null;
let cachedPendingDraftRaw = null;
let cachedPendingItems = [];
let cachedHotRoutingLabel = '';

function normalizedConfigDraftText() {
  const raw = state.jsonDraft || '';
  if (raw === cachedDraftRaw) return cachedDraftNormalized;
  cachedDraftRaw = raw;
  try {
    const parsed = JSON.parse(raw || '{}');
    cachedDraftParsed = parsed;
    cachedDraftNormalized = JSON.stringify(parsed, null, 2);
  } catch {
    cachedDraftParsed = null;
    cachedDraftNormalized = raw;
  }
  return cachedDraftNormalized;
}

function configHasUnappliedChanges() {
  return Boolean(state.appliedConfigText && normalizedConfigDraftText() !== state.appliedConfigText);
}

function parseConfigText(text) {
  const raw = text || '';
  if (raw === state.appliedConfigText && raw === cachedAppliedRaw) return cachedAppliedParsed;
  if (raw === state.jsonDraft && raw === cachedDraftRaw) return cachedDraftParsed;
  try {
    const parsed = JSON.parse(raw || '{}');
    if (raw === state.appliedConfigText) {
      cachedAppliedRaw = raw;
      cachedAppliedParsed = parsed;
    }
    return parsed;
  } catch {
    return null;
  }
}

function safeConfigArray(config, path) {
  let current = config;
  for (const key of path) current = current && typeof current === 'object' ? current[key] : undefined;
  return Array.isArray(current) ? current : [];
}

function sameJsonValue(before, after) {
  return JSON.stringify(before ?? null) === JSON.stringify(after ?? null);
}

function compactCountDiff(label, before, after) {
  return before === after ? `${label} изменены` : `${label}: ${before} -> ${after}`;
}

function configProxyTags(config) {
  return safeConfigArray(config, ['outbounds'])
    .filter((outbound) => outbound?.tag && !['proxy', 'direct', 'block', 'dns-out', 'ruopenray-api'].includes(outbound.tag))
    .filter((outbound) => !['freedom', 'blackhole', 'dns'].includes(outbound?.protocol))
    .map((outbound) => outbound.tag);
}

function configTagDiff(beforeTags, afterTags) {
  const before = new Set(beforeTags);
  const after = new Set(afterTags);
  const added = afterTags.filter((tag) => !before.has(tag));
  const removed = beforeTags.filter((tag) => !after.has(tag));
  const parts = [];
  if (added.length) parts.push(`добавлено ${added.slice(0, 2).join(', ')}${added.length > 2 ? ` +${added.length - 2}` : ''}`);
  if (removed.length) parts.push(`удалено ${removed.slice(0, 2).join(', ')}${removed.length > 2 ? ` +${removed.length - 2}` : ''}`);
  return parts.join(' · ');
}

function computePendingXrayDiff() {
  const applied = state.appliedConfigText || '';
  const draft = state.jsonDraft || '';
  if (applied === cachedPendingAppliedRaw && draft === cachedPendingDraftRaw) {
    return { items: cachedPendingItems, hotLabel: cachedHotRoutingLabel };
  }
  cachedPendingAppliedRaw = applied;
  cachedPendingDraftRaw = draft;
  if (!configHasUnappliedChanges()) {
    cachedPendingItems = [];
    cachedHotRoutingLabel = '';
    return { items: cachedPendingItems, hotLabel: cachedHotRoutingLabel };
  }
  const before = parseConfigText(applied);
  const after = parseConfigText(draft);
  if (!after) {
    cachedPendingItems = ['Xray: черновик JSON не читается, сначала исправьте синтаксис'];
    cachedHotRoutingLabel = '';
    return { items: cachedPendingItems, hotLabel: cachedHotRoutingLabel };
  }
  if (!before) {
    cachedPendingItems = ['Xray: будет применен новый черновик конфигурации'];
    cachedHotRoutingLabel = '';
    return { items: cachedPendingItems, hotLabel: cachedHotRoutingLabel };
  }

  const items = [];
  const beforeProxyTags = configProxyTags(before);
  const afterProxyTags = configProxyTags(after);
  if (!sameJsonValue(beforeProxyTags, afterProxyTags) || !sameJsonValue(safeConfigArray(before, ['outbounds']), safeConfigArray(after, ['outbounds']))) {
    const tagDiff = configTagDiff(beforeProxyTags, afterProxyTags);
    items.push(`Xray: proxy-серверы ${beforeProxyTags.length} -> ${afterProxyTags.length}${tagDiff ? ` · ${tagDiff}` : ''}`);
  }

  const beforeRules = safeConfigArray(before, ['routing', 'rules']);
  const afterRules = safeConfigArray(after, ['routing', 'rules']);
  if (!sameJsonValue(beforeRules, afterRules)) items.push(`Xray: ${compactCountDiff('правила маршрутизации', beforeRules.length, afterRules.length)}`);

  const beforeBalancers = safeConfigArray(before, ['routing', 'balancers']);
  const afterBalancers = safeConfigArray(after, ['routing', 'balancers']);
  if (!sameJsonValue(beforeBalancers, afterBalancers)) items.push(`Xray: ${compactCountDiff('группы серверов', beforeBalancers.length, afterBalancers.length)}`);

  const beforeInbounds = safeConfigArray(before, ['inbounds']);
  const afterInbounds = safeConfigArray(after, ['inbounds']);
  if (!sameJsonValue(beforeInbounds, afterInbounds)) items.push(`Xray: ${compactCountDiff('входящие потоки', beforeInbounds.length, afterInbounds.length)}`);

  const beforeDnsServers = safeConfigArray(before, ['dns', 'servers']);
  const afterDnsServers = safeConfigArray(after, ['dns', 'servers']);
  if (!sameJsonValue(before?.dns, after?.dns)) {
    items.push(`Xray: DNS ${beforeDnsServers.length} -> ${afterDnsServers.length}${!sameJsonValue(before?.dns?.hosts, after?.dns?.hosts) ? ' · hosts изменены' : ''}`);
  }

  if (!sameJsonValue(before?.stats, after?.stats) || !sameJsonValue(before?.policy, after?.policy)) items.push('Xray: статистика и policy изменены');
  if (!sameJsonValue(before?.log, after?.log)) items.push('Xray: настройки логирования изменены');
  if (!sameJsonValue(before?.observatory, after?.observatory) || !sameJsonValue(before?.burstObservatory, after?.burstObservatory)) items.push('Xray: наблюдение серверов изменено');

  cachedPendingItems = items.length ? items : ['Xray: черновик конфигурации отличается от примененной версии'];
  cachedHotRoutingLabel = hotRoutingChangeLabel(before, after) || '';
  return { items: cachedPendingItems, hotLabel: cachedHotRoutingLabel };
}

function pendingXrayChangeItems() {
  return computePendingXrayDiff().items;
}

function firewallHasUnappliedChanges() {
  if (!state.firewallStatus || typeof firewallReadyStatus !== 'function') return false;
  return !firewallReadyStatus(state.firewallStatus);
}

function pendingApplyRisks(configDirty, firewallDirty) {
  const risks = [];
  if (configDirty) {
    const missingGeo = Number(state.geoStatus?.audit?.summary?.missing || 0);
    const warnings = Number(state.geoStatus?.audit?.summary?.warnings || 0);
    if (missingGeo > 0) {
      risks.push({ level: 'danger', text: `Geo Doctor: ${missingGeo} ссылок не найдены в текущих dat-файлах` });
    } else if (warnings > 0) {
      risks.push({ level: 'warn', text: `Geo Doctor: есть ${warnings} предупреждений перед проверкой Xray` });
    }
  }
  if (firewallDirty && typeof firewallSafetyCheck === 'function') {
    const safety = firewallSafetyCheck();
    const items = Array.isArray(safety?.items) ? safety.items : [];
    items
      .filter((item) => item?.level === 'danger' || item?.level === 'warn')
      .slice(0, 3)
      .forEach((item) => risks.push({
        level: item.level,
        text: `${item.title || 'Firewall'}: ${item.detail || 'проверьте правило перед применением'}`
      }));
  }
  if (firewallDirty && state.firewallPortMode === 'all') {
    risks.push({ level: 'warn', text: 'Перехват всех портов: проверьте исключения роутера и локальной сети' });
  }
  return risks;
}

function mainPageContent({ hasApplySteps, hasApplyFallback }) {
  const applyProgressActive = hasApplyFallback || (hasApplySteps && state.busyAction === 'apply');
  return `
    ${applyProgressActive || noticeDialogOwner(state) ? '' : noticeView(state, escapeHtml, { className: 'page-result-notice', live: true })}
    ${state.tab === 'setup' ? '' : pendingChangesBanner()}
    ${hasApplyFallback ? operationProgressView({ globalFallback: true }) : ''}
    ${content()}
  `;
}

function pendingApplyProgressVisible() {
  return state.tab !== 'setup' && applyStageProgressVisible(state)
    && (configHasUnappliedChanges() || firewallHasUnappliedChanges() || state.busyAction === 'apply');
}

function mainApplyFallbackVisible() {
  return !pendingApplyProgressVisible() && Boolean(state.configApplying || state.firewallSaving);
}

function pendingChangesBanner() {
  const configDirty = configHasUnappliedChanges();
  const firewallDirty = firewallHasUnappliedChanges();
  const applying = state.configApplying || state.firewallSaving || state.busyAction === 'apply';
  const applySteps = applyStageProgressVisible(state) ? state.applySteps : [];
  if (!configDirty && !firewallDirty && !(state.busyAction === 'apply' && applySteps.length)) return '';
  const firewallReasons = firewallDirty && typeof firewallPendingReasons === 'function'
    ? firewallPendingReasons(state.firewallStatus || {})
    : [];
  const visibleFirewallReasons = firewallReasons.slice(0, 4);
  const xrayReasons = pendingXrayChangeItems();
  const visibleXrayReasons = xrayReasons.slice(0, 5);
  const changeItems = [
    configDirty ? hotRoutingChangeLabel(parseConfigText(state.appliedConfigText), parseConfigText(state.jsonDraft)) : '',
    firewallDirty ? 'Firewall: nftables и policy routing применятся без перезапуска Xray' : '',
    ...visibleXrayReasons,
    firewallDirty ? `Firewall: ${visibleFirewallReasons.join(' · ') || 'выбранные настройки перехвата будут применены в nftables'}` : '',
  ].filter(Boolean);
  const applyLabel = applying ? 'Применяю изменения...' : 'Применить изменения';
  const risks = pendingApplyRisks(configDirty, firewallDirty);
  const totalChanges = changeItems.length
    + Math.max(0, xrayReasons.length - visibleXrayReasons.length)
    + Math.max(0, firewallReasons.length - visibleFirewallReasons.length);
  const summary = !configDirty && !firewallDirty && applying
    ? 'Завершаю применение настроек'
    : `${totalChanges} ${totalChanges === 1 ? 'изменение' : totalChanges < 5 ? 'изменения' : 'изменений'}${risks.length ? ` · рисков: ${risks.length}` : ''}`;
  return `
    <section class="pending-changes" ${applySteps.length || mainApplyFallbackVisible() ? 'aria-label="Применение изменений"' : 'role="status" aria-live="polite"'}>
      <div class="pending-summary">
        <div>
          <strong>${applying ? 'Применение изменений' : 'Есть непримененные изменения'}</strong>
          <span>${escapeHtml(summary)}</span>
        </div>
      </div>
      <details class="pending-details">
        <summary>Что изменится</summary>
        <div class="pending-details-body">
          <ul class="pending-change-list">
            ${changeItems.map((item) => `<li>${escapeHtml(item)}</li>`).join('')}
          </ul>
          ${xrayReasons.length > visibleXrayReasons.length ? `<small class="pending-more">Еще ${xrayReasons.length - visibleXrayReasons.length} ${xrayReasons.length - visibleXrayReasons.length === 1 ? 'отличие' : 'отличия'} в черновике Xray</small>` : ''}
          ${firewallReasons.length > visibleFirewallReasons.length ? `<small class="pending-more">Еще ${firewallReasons.length - visibleFirewallReasons.length} ${firewallReasons.length - visibleFirewallReasons.length === 1 ? 'отличие' : 'отличия'} в настройках перехвата</small>` : ''}
          ${risks.length ? `<div class="pending-risk-list">
            ${risks.map((item) => `<article class="${escapeHtml(item.level)}"><i></i><span>${escapeHtml(item.text)}</span></article>`).join('')}
          </div>` : ''}
        </div>
      </details>
      <div class="pending-actions">
        ${state.serverDraftConflict || state.activeConfigConflict ? '<button class="btn secondary" data-action="reloadServerDraft">Загрузить актуальный черновик</button>' : ''}
        <button class="btn secondary ${state.busyAction === 'discardPendingChanges' ? 'is-busy' : ''}" data-action="discardPendingChanges" ${applying || state.configTesting ? 'disabled' : ''}>Отменить</button>
        <button class="btn ${risks.length ? 'warning' : ''} ${applying ? 'is-busy' : ''}" data-action="apply" ${applying || state.configTesting ? 'disabled' : ''}>${applyLabel}</button>
      </div>
      ${applyStageProgressView(applySteps, escapeHtml, { live: applying || !state.message, failure: state.messageDetails?.forMessage === state.message ? state.messageDetails : null })}
    </section>
  `;
}

function setupStepOrder() {
  return [...setupWizardStepIds];
}

function setupStepGate(step) {
  const readiness = setupReadiness();
  const byKey = new Map((readiness.items || []).map((item) => [item.key, item]));
  const proxyCount = proxyOutbounds().length;
  const notice = (level, title, detail) => ({ ok: false, notice: { step, level, title, detail } });
  if (step === 'connection') {
    if (!byKey.get('core')?.ok) return notice('bad', 'Сначала установите Xray', 'Нажмите «Установить Xray», дождитесь завершения и вернитесь в мастер.');
    if (proxyCount < 1) return notice('bad', 'Добавьте подключение', 'Вставьте ссылку на сервер или адрес подписки. Мастер продолжит после появления хотя бы одного подключения.');
    if (!byKey.get('geo')?.ok) {
      return {
        ok: true,
        notice: {
          step,
          level: 'warn',
          title: 'Каталог сайтов пока не загружен',
          detail: 'Можно продолжить. Он понадобится только сценариям, использующим категории стран и сервисов.'
        }
      };
    }
  }
  if (step === 'scenarios') {
    if (!byKey.get('core')?.ok) return notice('bad', 'Сначала установите Xray', 'Вернитесь к подключению и установите Xray перед запуском.');
    if (proxyCount < 1) return notice('bad', 'Нет подключения', 'Вернитесь назад и добавьте сервер или подписку.');
    if (state.setupFallbackMode !== 'proxy' && readiness.proxyRuleCount < 1) {
      return notice('bad', 'Выберите, что направлять', 'Добавьте готовый сценарий, своё правило или выберите режим «Весь интернет».');
    }
    return {
      ok: true,
      notice: {
        step,
        level: 'ok',
        title: 'Всё готово к запуску',
        detail: 'DNS, перехват локальной сети и защита firewall будут настроены автоматически.'
      }
    };
  }
  return { ok: true, notice: null };
}

const setupNavigation = createSetupNavigation({ state, render, stepIds: setupStepOrder(), stepGate: setupStepGate });

function content() {
  if (!state.status) return loadingDashboard();
  if (state.tab === 'dashboard') return dashboard();
  if (state.tab === 'setup') return setupPage();
  if (state.tab === 'servers') return serversPanel();
  if (state.tab === 'serverMode') return serverModePanel();
  if (state.tab === 'diagnostics') return diagnosticsPanel();
  if (state.tab === 'sni') return sniPanel();
  if (state.tab === 'geo') return geoPanel();
  if (state.tab === 'devices') return devicesPanel();
  if (state.tab === 'dns') return dnsPanel();
  if (state.tab === 'amnezia') return amneziaPanel();
  if (state.tab === 'compat') return compatPanel();
  if (state.tab === 'profiles') return profilesPanel();
  if (state.tab === 'logs') return logsPanel();
  if (state.tab === 'routing') return routingPanel();
  if (state.tab === 'firewall') return firewallPanel();
  if (state.tab === 'settings') return settingsPanel();
  return placeholder('Настройки', 'Пароль панели, адрес привязки, имя сервиса и канал обновлений.');
}

function compatibilityDetected() {
  const compat = state.compatStatus || {};
  const adguard = compat.adguardHome || state.lanDnsStatus?.adguardHome || {};
  const b4 = compat.b4 || state.status?.b4 || {};
  return Boolean(
    adguard.available || adguard.configPath ||
    b4.available || b4.active || b4.running
  );
}

function visibleNavItems() {
  return nav.filter(([key]) => {
    if (key === 'compat') return state.tab === 'compat' || compatibilityDetected();
    return true;
  });
}

const routingDialogsView = createRoutingDialogsView({
  state,
  escapeHtml,
  routeKinds,
  routePlaceholders,
  customRoutePresetEntries,
  builtinRoutePresetEntries,
  ruleCountLabel,
  routePresetConditionCount,
  routePresetInstallSummary,
  routePresetInstallLabel,
  routeTargetOptions,
  balancerOptions,
  routeLeasePicker,
  dslPreviewView,
  routeBalancers,
  balancerTargetOptions,
  splitRouteValues,
  balancerSelectorMatches,
  strategyObserverType,
  observerLabel,
  routeRules,
  balancerStrategyLabel,
  routePresetCheckResultView,
  describeRouteRule,
  routePresetRules,
  routeTargetReplacementSummary,
});

function routeRuleDialog(...args) {
  return routingDialogsView.routeRuleDialog(...args);
}

function routeBalancerDialog(...args) {
  return routingDialogsView.routeBalancerDialog(...args);
}

function routePresetDialog(...args) {
  return routingDialogsView.routePresetDialog(...args);
}

function selectedRouteGroupDialog(...args) {
  return routingDialogsView.selectedRouteGroupDialog(...args);
}

function routeTargetReplaceDialog(...args) {
  return routingDialogsView.routeTargetReplaceDialog(...args);
}

function captureRenderState() {
  if (typeof document === 'undefined' || typeof window === 'undefined') {
    return { tab: state.tab, scrollY: 0, details: { ...(state.openDetails || {}) }, domainMonitorScrollTop: 0 };
  }
  const details = { ...(state.openDetails || {}) };
  document.querySelectorAll('details[data-details-key]').forEach((node) => {
    const key = node.getAttribute('data-details-key');
    if (key) details[key] = node.open;
  });
  state.openDetails = details;
  const domainMonitorScrollNode = document.querySelector('.domain-monitor-scroll-window');
  const domainMonitorScrollTop = domainMonitorScrollNode ? Number(domainMonitorScrollNode.scrollTop || 0) : Number(state.domainMonitorScrollTop || 0);
  state.domainMonitorScrollTop = domainMonitorScrollTop;
  return {
    tab: state.tab,
    scrollY: window.scrollY || 0,
    details,
    diagnosticsView: state.diagnosticsView,
    domainMonitorMode: state.domainMonitorMode,
    domainMonitorScrollTop,
    logScrollTop: Array.from(document.querySelectorAll('.log-console'), (node) => Number(node.scrollTop || 0)),
  };
}

function restoreRenderState(snapshot) {
  if (!snapshot || typeof document === 'undefined') return;
  const details = { ...(state.openDetails || {}), ...(snapshot.details || {}) };
  const detailsByKey = new Map();
  document.querySelectorAll('details[data-details-key]').forEach((item) => {
    const key = item.getAttribute('data-details-key');
    if (key && !detailsByKey.has(key)) detailsByKey.set(key, item);
  });
  Object.entries(details).forEach(([key, open]) => {
    const node = detailsByKey.get(key);
    if (node) node.open = Boolean(open);
  });
  if (typeof window === 'undefined' || snapshot.tab !== state.tab) return;
  const top = Number(snapshot.scrollY || 0);
  requestAnimationFrame(() => window.scrollTo({ top, left: 0 }));
  if ((!state.logFollow || state.logSort === 'desc') && snapshot.diagnosticsView === state.diagnosticsView) {
    requestAnimationFrame(() => {
      document.querySelectorAll('.log-console').forEach((node, index) => {
        if (snapshot.logScrollTop?.[index] !== undefined) node.scrollTop = snapshot.logScrollTop[index];
      });
    });
  }
  if (state.tab === 'diagnostics' && snapshot.diagnosticsView === state.diagnosticsView && snapshot.domainMonitorMode === state.domainMonitorMode) {
    const scrollTop = Number(snapshot.domainMonitorScrollTop || state.domainMonitorScrollTop || 0);
    requestAnimationFrame(() => {
      const node = document.querySelector('.domain-monitor-scroll-window');
      if (node) node.scrollTop = scrollTop;
    });
  }
}

function firewallPreflightDialog() {
  const prompt = state.firewallPreflightPrompt;
  if (!prompt) return '';
  const preflight = prompt.preflight || {};
  const issues = Array.isArray(preflight.issues) ? preflight.issues : [];
  const issueHtml = issues.length
    ? issues.map((issue) => `
      <article class="firewall-preflight-issue ${escapeHtml(issue.severity || 'warn')}">
        <strong>${escapeHtml(issue.title || issue.source || 'Предупреждение')}</strong>
        <span>${escapeHtml(issue.detail || '')}</span>
      </article>
    `).join('')
    : '<article class="firewall-preflight-issue"><strong>Подробностей нет</strong><span>Сервер вернул запрос подтверждения без списка конфликтов.</span></article>';
  return `
    <div class="modal-backdrop" data-action="closeFirewallPreflight">
      <section class="modal firewall-preflight-dialog" role="dialog" aria-modal="true" aria-labelledby="firewallPreflightTitle" data-modal>
        <div class="modal-head">
          <div>
            <h2 id="firewallPreflightTitle">Перед применением перехвата</h2>
            <span>${escapeHtml(preflight.summary || 'Найдены сторонние правила перехвата.')}</span>
          </div>
          <button class="icon-btn" type="button" data-action="closeFirewallPreflight" aria-label="Закрыть">×</button>
        </div>
        ${modalNoticeView(state, escapeHtml, 'firewallPreflight')}
        <div class="firewall-preflight-body">
          <p>RuOpenRay обнаружил B4 или похожие правила DNS, NFQUEUE и policy routing. Первый запрос остановлен до записи nftables и reload firewall.</p>
          <div class="firewall-preflight-meta">
            <span>Режим: ${escapeHtml(preflight.routerMode || 'неизвестно')}</span>
            <span>DNS-перехват: ${preflight.dnsIntercept ? 'включен' : 'выключен'}</span>
          </div>
          <div class="firewall-preflight-list">
            ${issueHtml}
          </div>
          <p class="firewall-preflight-note">Продолжайте только если вы уже развели зоны ответственности: кто управляет LAN-перехватом, DNS и policy routing.</p>
        </div>
        <div class="modal-actions">
          <button class="btn secondary" type="button" data-action="closeFirewallPreflight">Отмена</button>
          <button class="btn warning" type="button" data-action="confirmFirewallPreflight">Применить всё равно</button>
        </div>
      </section>
    </div>
  `;
}

function currentCommandPaletteItems() {
  return buildCommandPaletteItems({
    state,
    visibleNavItems: visibleNavItems(),
    proxyOutbounds: proxyOutbounds(),
    activeProxyTag: activeProxyTag(),
    configDirty: configHasUnappliedChanges(),
  });
}

function handleTabLoaded(tab) {
  if (tab === 'routing' && state.routingView === 'map') void firewallMapController.load();
  if (tab === 'servers' && state.serversView === 'warp') void v075Actions.refreshWarpStatus();
  if (tab === 'diagnostics' && state.diagnosticsView === 'doctor') void v075Actions.runDoctor();
  if (tab === 'diagnostics' && ['domains', 'devices'].includes(state.diagnosticsView) && !state.domainMonitor) {
    void refreshDomainMonitor(false);
  }
  if (tab === 'diagnostics' && state.diagnosticsView === 'live' && !state.logs) {
    void refreshLogs(false);
  }
  if (tab === 'diagnostics' && state.diagnosticsView === 'sessions') {
    void refreshSessionsMonitor();
  }
  if (tab === 'diagnostics' && state.diagnosticsView === 'recorder') {
    void refreshRecorderPanels();
  }
  if (tab === 'settings' && state.settingsView === 'storage' && !state.storageReport) {
    void refreshStorageReport();
  }
  if (tab === 'settings' && state.settingsView === 'security') {
    void refreshReadOnlyToken();
    void refreshTLSSettings();
    void refreshActiveSessions();
    void refreshAuditLog();
  }
  if (tab === 'settings' && state.settingsView === 'service') {
    void refreshFailoverSettings();
    void refreshNotifySettings();
    void refreshNetworkTuning();
  }
  const pending = tab === 'compat' ? Promise.all([
    refreshCompatibility({ silent: true }),
    ...(state.compatView === 'amnezia' ? [refreshAmnezia({ silent: true })] : [])
  ])
    : tab === 'serverMode' ? ensureServerModeLoaded()
    : tab === 'setup' ? openSetupWizard()
    : tab === 'dns' && state.dnsView === 'adguard' ? adguardActions.adguardRefresh() : null;
  const token = state.token;
  pending?.catch((error) => { if (token !== state.token) return; state.message = error.message; render(); });
}

function executeCommandPaletteItem(item) {
  if (!item) return;
  state.commandPaletteOpen = false;
  state.commandPaletteQuery = '';
  state.commandPaletteIndex = 0;
  if (item.kind === 'tab' || item.kind === 'subview') {
    state.tab = item.tab;
    if (item.routingView) state.routingView = item.routingView;
    if (item.serversView) state.serversView = item.serversView;
    if (item.diagnosticsView) state.diagnosticsView = item.diagnosticsView;
    if (item.dnsView) state.dnsView = item.dnsView;
    if (item.settingsView) state.settingsView = item.settingsView;
    state.mobileNavOpen = false;
    render();
    handleTabLoaded(state.tab);
    configureLogTimer();
    return;
  }
  if (item.kind === 'import' && item.importDialog) {
    state.tab = 'servers';
    state.importDialog = item.importDialog;
    render();
    return;
  }
  if (item.kind === 'action' && item.action) {
    const directMap = {
      togglePrivacyMode,
      toggleUiTheme,
      toggleUiMode: v075Actions.toggleUiMode,
      openConfigHistory: v075Actions.openConfigHistory,
      runDnsSpeedTestJump: () => {
        state.tab = 'dns';
        state.dnsView = 'servers';
        render();
        return v075Actions.runDnsSpeedTest();
      },
      runDoctorJump: () => {
        state.tab = 'diagnostics';
        state.diagnosticsView = 'doctor';
        render();
        return v075Actions.runDoctor();
      },
      toggleSidebar,
      refresh,
      test: testConfig,
      apply: applyConfigAndFirewall,
      restart: () => service('restart'),
    };
    const fn = directMap[item.action];
    if (typeof fn === 'function') {
      render();
      const token = state.token;
      void Promise.resolve().then(() => fn()).catch((error) => {
        if (token !== state.token) return;
        state.message = error?.message || String(error);
        render();
      });
      return;
    }
  }
  render();
}

function render() {
  const renderSnapshot = captureRenderState();
  state.pendingBackgroundRender = false;
  applyUiTheme();
  applyPrivacyMode();
  applySidebarState();
  if (!state.token) {
    protectPrivateView(app, false);
    return loginView();
  }
  document.body.classList.remove('is-login-page');
  const statusLoaded = Boolean(state.status);
  const running = state.status?.service?.running;
  const serviceManaged = Boolean(state.status?.service?.managed);
  const xrayUptime = Number(state.status?.service?.uptime || 0);
  const xrayOwner = state.status?.service?.external && state.status?.service?.owner
    ? ` через ${state.status.service.owner}`
    : '';
  const coreVersionText = String(state.status?.core?.version || '').split('\n')[0];
  const coreVersionMatch = coreVersionText.match(/Xray\s+([vV]?\d+(?:\.\d+){1,3}(?:[-+][^\s]+)?)/i);
  const xrayVersionLabel = coreVersionMatch?.[1]?.replace(/^v/i, '') || '';
  const xrayUpdate = statusLoaded ? coreUpdateInfo() : {};
  const xrayUpdateTarget = xrayUpdate.target?.tag || '';
  const xrayVersionTitle = xrayUpdate.hasUpdate
    ? `Доступно обновление Xray: ${xrayUpdate.current || xrayVersionLabel || 'текущая версия'} → ${xrayUpdateTarget}`
    : (state.status?.core?.available ? 'Версия и обновление Xray' : 'Установить Xray');
  const serviceBusy = ['start', 'stop', 'restart'].includes(state.busyAction);
  const xrayStatusDetail = statusLoaded
    ? running
      ? `Xray${xrayVersionLabel ? ` ${xrayVersionLabel}` : ''} · работает${xrayOwner}${xrayUptime > 0 ? ` · ${fmtUptime(xrayUptime)}` : ''}`
      : `Xray${xrayVersionLabel ? ` ${xrayVersionLabel}` : ''} · остановлен`
    : 'Проверяем Xray';
  const xrayStatusText = statusLoaded
    ? running
      ? `Xray${xrayVersionLabel ? ` ${xrayVersionLabel}` : ''}`
      : `Xray · стоп`
    : 'Xray…';
  const xrayPillTitle = `${xrayStatusDetail} — ${xrayVersionTitle}`;
  const activeProfile = activeProfileName();
  const hasApplySteps = pendingApplyProgressVisible();
  const hasApplyFallback = mainApplyFallbackVisible();
  const hasAppUpdateProgress = state.busyAction === 'checkAppUpdate' || state.appReleaseChecking;
  const hasLocalOperationProgress = hasApplyFallback || state.configTesting || state.serverChecking || hasApplySteps || hasAppUpdateProgress;
  const showTopActionPill = state.busyAction && !hasAppUpdateProgress && !hasApplySteps && !hasApplyFallback;
  const ruOpenRayModeBusy = state.busyAction === 'stopRuOpenRayMode';
  const showRuOpenRayStop = statusLoaded && (
    Boolean(state.firewallStatus?.active || state.firewallStatus?.persistent)
    || Boolean(running && serviceManaged)
    || Boolean(state.status?.b4?.active)
  );
  const serviceModeButton = showRuOpenRayStop
    ? `<button class="service-mode-stop ${ruOpenRayModeBusy ? 'is-busy' : ''}" data-action="stopRuOpenRayMode" title="Остановить режим RuOpenRay: снять перехват и остановить управляемый Xray" aria-label="Остановить RuOpenRay" ${state.firewallSaving || ruOpenRayModeBusy ? 'disabled' : ''}><svg aria-hidden="true" viewBox="0 0 24 24"><path d="M12 2v10"></path><path d="M6.35 5.35a8 8 0 1 0 11.3 0"></path></svg><span class="service-mode-stop-label">Стоп</span></button>`
    : '';
  const xrayServiceButtons = [
    !statusLoaded
      ? null
      : running
        ? null
        : `<button class="service-icon ${state.busyAction === 'start' ? 'is-busy' : ''}" data-action="start" title="Запустить Xray" aria-label="Запустить Xray" ${serviceBusy ? 'disabled' : ''}><svg aria-hidden="true" viewBox="0 0 24 24"><path class="fill" d="m8 5 11 7-11 7z"></path></svg></button>`,
    statusLoaded && running && serviceManaged
      ? `<button class="service-icon ${state.busyAction === 'restart' ? 'is-busy' : ''}" data-action="restart" title="Перезапустить Xray" aria-label="Перезапустить Xray" ${serviceBusy ? 'disabled' : ''}><svg aria-hidden="true" viewBox="0 0 24 24"><path d="M20 11a8 8 0 1 0-2.34 5.66"></path><path d="M20 4v7h-7"></path></svg></button>`
      : null,
    statusLoaded && running && serviceManaged
      ? `<button class="service-icon danger ${state.busyAction === 'stop' ? 'is-busy' : ''}" data-action="stop" title="Остановить Xray" aria-label="Остановить Xray" ${serviceBusy ? 'disabled' : ''}><svg aria-hidden="true" viewBox="0 0 24 24"><rect class="fill" x="7" y="7" width="10" height="10" rx="1"></rect></svg></button>`
      : null,
  ].filter(Boolean).join('');
  const serviceButtons = `${serviceModeButton}${serviceModeButton && xrayServiceButtons ? '<span class="service-controls-divider" aria-hidden="true"></span>' : ''}${xrayServiceButtons ? `<span class="service-secondary-actions">${xrayServiceButtons}</span>` : ''}`;
  const navEntries = visibleNavItems();
  const paletteItems = state.commandPaletteOpen ? currentCommandPaletteItems() : [];
  const hostLabel = state.privacyMode ? 'OpenWrt' : globalThis.location?.host || 'OpenWrt';
  const groupLabel = navGroupForTab(state.tab);
  const pageTitle = tabTitles[state.tab] || state.tab;
  app.innerHTML = `
    ${routeRuleDialog()}
    ${routeBalancerDialog()}
    ${routeTargetReplaceDialog()}
    ${importDialog(state.importDialog)}
    ${firewallPreflightDialog()}
    ${configHistoryDialogView({ state, escapeHtml })}
    ${deviceRegistryDialogView({ state, escapeHtml })}
    ${state.commandPaletteOpen ? renderCommandPalette({ state, items: paletteItems, escapeHtml }) : ''}
    <div class="shell">
      <aside class="sidebar ${state.mobileNavOpen ? 'nav-open' : ''}">
        <div class="brand" title="RuOpenRay · ${escapeHtml(hostLabel)}">
          <img class="brand-mark" src="/assets/ruopenray-icon-512.png" alt="" />
          <div class="brand-copy"><strong>RuOpenRay</strong><span>${escapeHtml(hostLabel)}</span></div>
        </div>
        <button class="mobile-menu-toggle" data-action="toggleMobileNav" type="button" aria-expanded="${state.mobileNavOpen ? 'true' : 'false'}">
          <span>${state.mobileNavOpen ? 'Закрыть меню' : 'Меню'}</span>
        </button>
        <nav class="nav" aria-label="Основная навигация">
          ${navigationView(navEntries, state.tab)}
        </nav>
        <div class="sidebar-footer">
          <button class="rail-pin-button" data-action="toggleSidebar" data-busy="0" type="button" title="${state.sidebarCollapsed ? 'Развернуть боковую панель' : 'Свернуть боковую панель'}" aria-label="${state.sidebarCollapsed ? 'Развернуть боковую панель' : 'Свернуть боковую панель'}" aria-pressed="${state.sidebarCollapsed ? 'false' : 'true'}">
            ${interfaceIcon(state.sidebarCollapsed ? 'railExpand' : 'railCollapse', 'nav-icon')}
            <span class="nav-label">${state.sidebarCollapsed ? 'Развернуть' : 'Свернуть'}</span>
          </button>
          <button class="logout-button" data-action="logout" type="button" title="Выйти из панели" aria-label="Выйти из панели">
            ${interfaceIcon('logout', 'nav-icon')}
            <span class="nav-label">Выйти</span>
          </button>
        </div>
      </aside>
      ${state.mobileNavOpen ? '<div class="mobile-nav-scrim" data-action="toggleMobileNav" data-busy="0" aria-hidden="true"></div>' : ''}
      <main class="main main-${escapeHtml(state.tab)}">
        ${state.busyAction && !hasLocalOperationProgress ? `
          <div class="global-action-progress" role="status" aria-live="polite">
            <span>${escapeHtml(state.busyLabel || 'Выполняю действие')}</span>
            <i></i>
          </div>
        ` : ''}
        <header class="topbar">
          <div class="title topbar-crumbs">
            <button class="topbar-mobile-menu" data-action="toggleMobileNav" data-busy="0" type="button" title="Меню" aria-label="Меню" aria-expanded="${state.mobileNavOpen ? 'true' : 'false'}">${interfaceIcon('menu')}</button>
            <span class="topbar-group">${escapeHtml(groupLabel)}</span>
            <span class="topbar-sep" aria-hidden="true">›</span>
            <h1>${escapeHtml(pageTitle)}</h1>
            ${state.status ? '' : '<p>Загрузка статуса роутера</p>'}
          </div>
          <div class="top-actions">
            ${quickAddMenuView({ state, escapeHtml })}
            <button class="topbar-search" type="button" data-action="openCommandPalette" data-busy="0" title="Быстрый переход (Ctrl+K или /)" aria-label="Поиск разделов и команд (Ctrl+K)">
              ${interfaceIcon('search', 'topbar-search-icon')}
              <span class="topbar-search-label">Поиск разделов…</span>
              <kbd class="topbar-search-kbd">Ctrl K</kbd>
            </button>
            ${showTopActionPill ? `<span class="pill action-pill"><i></i>${escapeHtml(state.busyLabel || 'Выполняю действие')}</span>` : ''}
            <div class="topbar-meta">
            ${appVersionPill()}
            <button class="pill xray-version-pill ${xrayUpdate.hasUpdate ? 'has-update' : ''}" type="button" data-action="${state.status?.core?.available ? 'openCoreDialog' : 'openInstallWizard'}" title="${escapeHtml(xrayPillTitle)}" aria-label="${escapeHtml(xrayPillTitle)}" ${statusLoaded ? '' : 'disabled'}><i class="dot ${xrayUpdate.hasUpdate ? 'warn' : running ? 'ok' : ''}"></i><span>${escapeHtml(xrayStatusText)}</span>${xrayUpdate.hasUpdate ? '<span class="xray-update-indicator" aria-hidden="true">↑</span>' : ''}</button>
            <button class="pill profile-pill" data-tab-jump="profiles" type="button" title="Выбрать профиль"><svg class="profile-pill-icon" aria-hidden="true" viewBox="0 0 24 24"><circle cx="12" cy="8" r="3.25"></circle><path d="M5.75 19c.75-3.25 3-5 6.25-5s5.5 1.75 6.25 5"></path></svg><span>${escapeHtml(activeProfile)}</span></button>
            </div>
            ${serviceButtons ? `<div class="service-controls" aria-label="Управление сервисом Xray">${serviceButtons}</div>` : ''}
            <div class="topbar-utility-tools">
              <button class="device-theme-toggle topbar-history-btn ${state.configHistoryOpen ? 'active' : ''}" type="button" data-action="openConfigHistory" data-busy="0" title="История конфигураций и откат в 1 клик" aria-label="История конфигураций"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M3 12a9 9 0 1 0 3-6.7L3 8"/><path d="M3 3v5h5"/><path d="M12 7v5l3 2"/></svg></button>
              <button class="device-theme-toggle topbar-mode-btn ${state.uiMode === 'simple' ? 'active' : ''}" type="button" data-action="toggleUiMode" data-busy="0" title="${state.uiMode === 'simple' ? 'Обычный режим (нажмите для расширенного)' : 'Расширенный режим (нажмите для обычного)'}" aria-label="Переключить обычный и расширенный режим" aria-pressed="${state.uiMode === 'simple' ? 'true' : 'false'}"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M4 7h10"/><circle cx="17" cy="7" r="2.5"/><path d="M20 17H10"/><circle cx="7" cy="17" r="2.5"/></svg></button>
              <button class="device-theme-toggle device-privacy-toggle ${state.privacyMode ? 'active' : ''}" type="button" data-action="togglePrivacyMode" data-busy="0" title="Режим приватности (Alt+P) — скрыть серверы, IP и подписки" aria-label="Режим приватности (Alt+P)" aria-pressed="${state.privacyMode ? 'true' : 'false'}">${interfaceIcon(state.privacyMode ? 'eyeOff' : 'eye')}</button>
              <div class="device-theme-switch" role="group" aria-label="Цветовая тема">${[['light', 'sun', 'Светлая'], ['dark', 'moon', 'Тёмная']].map(([theme, icon, title]) => `<button class="device-theme-toggle ${state.uiTheme === theme ? 'active' : ''}" type="button" data-ui-theme="${theme}" title="${title} тема" aria-label="${title} тема" aria-pressed="${state.uiTheme === theme}">${interfaceIcon(icon)}</button>`).join('')}</div>
            </div>
          </div>
        </header>
        ${mainPageContent({ hasApplySteps, hasApplyFallback })}
      </main>
      ${mobileBottomNavView(navEntries, state.tab)}
    </div>
    ${installWizardDialog()}
    ${coreUpdateDialog()}
    ${selectedRouteGroupDialog()}
    ${routePresetDialog()}
  `;
  enhanceFormAccessibility();
  protectPrivateView(app, state.privacyMode);
  bind();
  bindDetailsPersistence();
  bindRowMenusAndFoldableHelp();
  decorateBusyActionButtons();
  restoreConfigScroll();
  restoreRenderState(renderSnapshot);
  scrollLogsToBottom();
}

function bindDetailsPersistence() {
  document.querySelectorAll('details[data-details-key]').forEach((node) => {
    const key = node.getAttribute('data-details-key');
    if (!key) return;
    node.addEventListener('toggle', () => {
      state.openDetails = { ...(state.openDetails || {}), [key]: node.open };
    });
  });
}

function decorateBusyActionButtons() {
  if (!state.busyAction) return;
  document.querySelectorAll('[data-action]').forEach((button) => {
    if (button.dataset.action !== state.busyAction) return;
    if (!(button instanceof HTMLButtonElement)) return;
    if (button.dataset.busyInline === '0') return;
    button.classList.add('is-busy');
    if (button.dataset.busyDisabled !== '0') button.disabled = true;
    const label = busyButtonLabel(state.busyAction, state.busyLabel || button.textContent || '');
    if (!label || button.dataset.busyLabelInline === '0') return;
    button.textContent = label;
    if (button.classList.contains('service-icon')) {
      button.classList.add('is-busy-label');
      button.setAttribute('aria-label', label);
      button.title = label;
    }
  });
}

function busyButtonLabel(action, fallback = '') {
  const map = {
    start: 'Запускаю',
    stop: 'Останавливаю',
    restart: 'Перезапускаю',
    refresh: 'Обновляю',
    test: 'Проверяю',
    apply: 'Применяю изменения',
    discardPendingChanges: 'Отменяю изменения',
    applyFirewall: 'Применяю firewall',
    disableFirewall: 'Отключаю',
    refreshFirewallStatus: 'Обновляю',
    downloadFirewallRules: 'Готовлю файл',
    prepareTransparent: 'Готовлю',
    prepareDnsInbound: 'Готовлю',
    checkServers: 'Проверяю',
    checkDns: 'Проверяю DNS',
    runSetupWizard: 'Применяю',
    setupPrepareDraft: 'Готовлю',
    installCorePackage: 'Устанавливаю',
    updateCore: 'Устанавливаю',
    updateGeo: 'Обновляю',
    checkGeoAudit: 'Проверяю geo',
    saveLoggingSettings: 'Сохраняю',
    saveServiceSettings: 'Сохраняю',
    previewLanDnsUpstream: 'Проверяю',
    applyLanDnsUpstream: 'Применяю DNS'
  };
  return map[action] || String(fallback || '').replace(/\s+/g, ' ').trim() || 'Выполняю';
}

function restoreConfigScroll() {
  const node = document.querySelector('#jsonDraft');
  if (!node || !state.configScrollTop) return;
  requestAnimationFrame(() => {
    const current = document.querySelector('#jsonDraft');
    if (current) current.scrollTop = state.configScrollTop;
  });
}

function openRoutePresetPicker() {
  resetRouteRuleForm();
  state.routeRuleDialog = true;
  state.routeRuleMode = 'presets';
  state.selectedRoutePresets = [];
  state.message = '';
  render();
}

async function loadCoreReleases({ force = false } = {}) {
  if (state.coreReleaseChecking) return;
  if (!force && state.coreReleases.length) return;
  state.coreReleaseChecking = true;
  state.coreReleasesError = '';
  if (force) state.message = 'Проверяю обновления Xray-core...';
  render();
  try {
    const result = await request('/api/core/releases');
    const loaded = Array.isArray(result?.releases) ? result.releases : [];
    state.coreReleases = loaded;
    state.coreAsset = result?.asset || state.coreAsset || '';
    state.coreArch = result?.arch || state.coreArch || null;
    state.coreReleasesError = loaded.length ? '' : 'GitHub вернул пустой список релизов Xray-core.';
    const selectedStillExists = state.selectedCoreVersion && loaded.some((release) => release.tag === state.selectedCoreVersion);
    if (!selectedStillExists) {
      const latestStable = loaded.find((release) => release.assetUrl && !release.prerelease);
      const latestInstallable = loaded.find((release) => release.assetUrl);
      state.selectedCoreVersion = latestStable?.tag || latestInstallable?.tag || loaded[0]?.tag || '';
    }
    if (force) {
      const info = coreUpdateInfo();
      state.message = info.hasUpdate
        ? `Доступно обновление Xray-core: ${info.current || 'текущая'} → ${info.target?.tag || state.selectedCoreVersion}`
        : state.coreReleasesError || 'Список релизов Xray-core обновлен';
    }
  } catch (error) {
    state.coreReleasesError = error.message || 'Не удалось загрузить список релизов Xray-core.';
    if (force) state.message = state.coreReleasesError;
  } finally {
    state.coreReleaseChecking = false;
    render();
  }
}

async function refreshSessionsMonitor() {
  const token = state.token;
  const seq = (state.sessionsRequestSeq || 0) + 1;
  state.sessionsRequestSeq = seq;
  state.sessionsLoading = true;
  state.sessionsStale = true;
  state.sessionsError = '';
  const tab = state.sessionsTab || 'active';
  const route = tab === 'blocked' || tab === 'logged' ? (state.sessionsRoute || '') : '';
  render();
  try {
    const params = new URLSearchParams({
      tab,
      device: state.sessionsDevice || '',
      route,
      q: state.sessionsQuery || '',
    });
    const res = await request(`/api/diagnostics/sessions?${params.toString()}`);
    if (token !== state.token || seq !== state.sessionsRequestSeq) return;
    if (res?.ok) {
      state.sessionsReport = res;
      state.sessionsStale = false;
    } else {
      state.sessionsError = res?.error || 'Не удалось загрузить сессии';
    }
  } catch (error) {
    if (token !== state.token || seq !== state.sessionsRequestSeq) return;
    state.sessionsError = error?.message || 'Ошибка загрузки сессий';
  } finally {
    if (token === state.token && seq === state.sessionsRequestSeq) {
      state.sessionsLoading = false;
      render();
    }
  }
}

async function closeActiveSessions(payload) {
  const token = state.token;
  state.sessionsClosing = true;
  state.sessionsActionError = '';
  state.sessionsActionMessage = '';
  render();
  try {
    const res = await request('/api/diagnostics/sessions/close', { method: 'POST', body: JSON.stringify(payload) });
    if (token !== state.token) return;
    if (!res?.ok) {
      state.sessionsActionError = res?.error || 'Не удалось закрыть соединения';
    } else {
      const parts = [`Закрыто соединений: ${res.closed ?? 0}`];
      if (res.skippedAdmin) parts.push(`защищено: ${res.skippedAdmin}`);
      if (res.failed) parts.push(`ошибок: ${res.failed}`);
      if (res.remaining) parts.push(`осталось: ${res.remaining}`);
      state.sessionsActionMessage = parts.join(' · ');
    }
  } catch (error) {
    if (token !== state.token) return;
    state.sessionsActionError = error?.message || 'Ошибка закрытия соединений';
  } finally {
    if (token === state.token) {
      state.sessionsClosing = false;
      await refreshSessionsMonitor();
    }
  }
}

async function refreshRecorderPanels() {
  const token = state.token;
  state.recorderError = '';
  try {
    const [sw, fl] = await Promise.all([
      request('/api/diagnostics/switch-history'),
      request('/api/diagnostics/flight-recorder'),
    ]);
    if (token !== state.token) return;
    if (sw?.ok) state.switchHistory = sw.events || [];
    else if (sw?.error) state.recorderError = sw.error;
    if (fl?.ok) state.flightEvents = fl.events || [];
    else if (fl?.error) state.recorderError = fl.error;
  } catch (error) {
    if (token !== state.token) return;
    state.recorderError = error?.message || 'Не удалось загрузить самописец';
  } finally {
    if (token === state.token) render();
  }
}

async function clearRecorderEndpoint(endpoint, okMessage) {
  const token = state.token;
  state.recorderActionError = '';
  state.recorderActionMessage = '';
  try {
    const res = await request(endpoint, { method: 'POST', body: '{}' });
    if (token !== state.token) return;
    if (!res?.ok) state.recorderActionError = res?.error || 'Не удалось очистить журнал';
    else state.recorderActionMessage = okMessage;
  } catch (error) {
    if (token !== state.token) return;
    state.recorderActionError = error?.message || 'Ошибка очистки журнала';
  } finally {
    if (token === state.token) await refreshRecorderPanels();
  }
}

async function restorePrimaryFailover() {
  const token = state.token;
  state.restoringPrimary = true;
  state.recorderActionError = '';
  state.recorderActionMessage = '';
  render();
  try {
    const res = await request('/api/failover/restore-primary', { method: 'POST', body: JSON.stringify({}) });
    if (token !== state.token) return;
    if (!res?.ok) state.recorderActionError = res?.error || 'Не удалось восстановить основной выход';
    else state.recorderActionMessage = res.restored?.length ? `Восстановлено: ${res.restored.join(', ')}` : 'Все группы уже на основном выходе';
  } catch (error) {
    if (token !== state.token) return;
    state.recorderActionError = error?.message || 'Ошибка возврата на основной выход';
  } finally {
    if (token === state.token) {
      state.restoringPrimary = false;
      await refreshRecorderPanels();
    }
  }
}

async function refreshNetworkTuning() {
  const token = state.token;
  state.networkTuningError = '';
  try {
    const res = await request('/api/network/tuning');
    if (token !== state.token) return;
    if (res?.ok) {
      state.networkTuning = res;
      if (!state.networkTuningDraft) state.networkTuningDraft = { ...(res.config || {}) };
    }
  } catch (error) {
    if (token !== state.token) return;
    state.networkTuningError = error?.message || 'Не удалось загрузить сетевой тюнинг';
  } finally {
    if (token === state.token) render();
  }
}

async function saveNetworkTuning(scope) {
  const token = state.token;
  const draft = state.networkTuningDraft || state.networkTuning?.config || {};
  const body = scope === 'tcp'
    ? {
      scope: 'tcp',
      congestionControl: draft.congestionControl || '',
      tcpFastOpen: Number(draft.tcpFastOpen ?? -1),
    }
    : {
      scope: 'sqm',
      sqmMode: draft.sqmMode || 'off',
      sqmInterface: draft.sqmInterface || '',
      sqmUploadKbps: Math.max(0, Number(draft.sqmUploadKbps) || 0),
      confirmReplaceForeign: Boolean(draft.confirmReplaceForeign),
    };
  state.networkTuningSaving = true;
  state.networkTuningError = '';
  state.networkTuningMessage = '';
  render();
  try {
    const res = await request('/api/network/tuning', { method: 'POST', body: JSON.stringify(body) });
    if (token !== state.token) return;
    if (!res?.ok) state.networkTuningError = res?.error || 'Не удалось применить настройки сети';
    else {
      state.networkTuning = res;
      state.networkTuningDraft = { ...(res.config || {}) };
      state.networkTuningMessage = scope === 'tcp' ? 'Параметры TCP применены' : 'Параметры SQM применены';
    }
  } catch (error) {
    if (token !== state.token) return;
    state.networkTuningError = error?.message || 'Ошибка сохранения настроек сети';
  } finally {
    if (token === state.token) {
      state.networkTuningSaving = false;
      render();
    }
  }
}

function bindSessionsAndTuningControls() {
  document.querySelectorAll('[data-sessions-tab]').forEach((btn) => {
    btn.addEventListener('click', () => {
      state.sessionsTab = btn.dataset.sessionsTab || 'active';
      if (state.sessionsTab === 'active' || state.sessionsTab === 'closed') state.sessionsRoute = '';
      void refreshSessionsMonitor();
    });
  });
  document.querySelector('[data-sessions-refresh]')?.addEventListener('click', () => void refreshSessionsMonitor());
  document.querySelector('[data-sessions-close-all]')?.addEventListener('click', () => {
    const count = state.sessionsReport?.items?.length || 0;
    if (!count || state.sessionsStale || state.sessionsLoading) return;
    if (typeof window !== 'undefined' && typeof window.confirm === 'function' && !window.confirm(`Закрыть показанные активные соединения (${count})?`)) return;
    void closeActiveSessions({
      mode: 'all',
      confirm: true,
      device: state.sessionsDevice || '',
      q: state.sessionsQuery || '',
    });
  });
  document.querySelectorAll('[data-session-close-one]').forEach((btn) => {
    btn.addEventListener('click', () => void closeActiveSessions({
      mode: 'single',
      proto: btn.dataset.proto,
      srcIp: btn.dataset.srcIp,
      dstIp: btn.dataset.dstIp,
      srcPort: btn.dataset.srcPort,
      dstPort: btn.dataset.dstPort,
    }));
  });
  document.querySelector('#sessionsDeviceFilter')?.addEventListener('change', (ev) => {
    state.sessionsDevice = ev.target.value || '';
    void refreshSessionsMonitor();
  });
  document.querySelector('#sessionsRouteFilter')?.addEventListener('change', (ev) => {
    state.sessionsRoute = ev.target.value || '';
    void refreshSessionsMonitor();
  });
  document.querySelector('#sessionsQuery')?.addEventListener('change', (ev) => {
    state.sessionsQuery = ev.target.value || '';
    void refreshSessionsMonitor();
  });
  document.querySelector('[data-failover-restore-primary]')?.addEventListener('click', () => void restorePrimaryFailover());
  document.querySelector('[data-switch-history-refresh]')?.addEventListener('click', () => void refreshRecorderPanels());
  document.querySelector('[data-switch-history-clear]')?.addEventListener('click', () => void clearRecorderEndpoint('/api/diagnostics/switch-history/clear', 'История переключений очищена'));
  document.querySelector('[data-flight-clear]')?.addEventListener('click', () => void clearRecorderEndpoint('/api/diagnostics/flight-recorder/clear', 'Журнал самописца очищен'));
  const ensureTuningDraft = () => {
    if (!state.networkTuningDraft) state.networkTuningDraft = { ...(state.networkTuning?.config || {}) };
    return state.networkTuningDraft;
  };
  document.querySelector('#tuningCongestionControl')?.addEventListener('change', (ev) => { ensureTuningDraft().congestionControl = ev.target.value || ''; });
  document.querySelector('#tuningTcpFastOpen')?.addEventListener('change', (ev) => { ensureTuningDraft().tcpFastOpen = Number(ev.target.value); });
  document.querySelector('#tuningSqmMode')?.addEventListener('change', (ev) => { ensureTuningDraft().sqmMode = ev.target.value || 'off'; render(); });
  document.querySelector('#tuningSqmInterface')?.addEventListener('input', (ev) => { ensureTuningDraft().sqmInterface = ev.target.value || ''; });
  document.querySelector('#tuningSqmUploadKbps')?.addEventListener('input', (ev) => { ensureTuningDraft().sqmUploadKbps = Math.max(0, Number(ev.target.value) || 0); });
  document.querySelector('#tuningConfirmReplaceForeign')?.addEventListener('change', (ev) => { ensureTuningDraft().confirmReplaceForeign = Boolean(ev.target.checked); });
  document.querySelector('[data-network-tuning-save-tcp]')?.addEventListener('click', () => void saveNetworkTuning('tcp'));
  document.querySelector('[data-network-tuning-save-sqm]')?.addEventListener('click', () => void saveNetworkTuning('sqm'));
}

function bind() {
  bindNavigationControls({ state, render, configureLogTimer, onSetupStepChange: setupNavigation.selectSetupStep,
    onRoutingViewChange: (view) => { if (view === 'map') void firewallMapController.load(); },
    onSettingsViewChange: (view) => {
      if (view === 'security') { void refreshReadOnlyToken(); void refreshTLSSettings(); void refreshActiveSessions(); void refreshAuditLog(); }
      if (view === 'service') { void refreshFailoverSettings(); void refreshNotifySettings(); void refreshNetworkTuning(); }
      if (view === 'storage' && !state.storageReport) { void refreshStorageReport(); }
    },
    onTabChange: (tab) => {
      handleTabLoaded(tab);
    } });
  bindSessionsAndTuningControls();
  bindModalControls();
  bindActionControls({
    state,
    render,
    handlers: {
      start: () => service('start'),
      stop: () => service('stop'),
      restart: () => service('restart'),
      toggleMobileNav: () => {
        state.mobileNavOpen = !state.mobileNavOpen;
        render();
      },
      toggleSidebar,
      toggleUiTheme,
      openCommandPalette,
      closeCommandPalette,
      togglePrivacyMode,
      logout,
      refresh,
      changePanelPassword,
      generateReadOnlyToken,
      revokeReadOnlyToken,
      copyReadOnlyToken,
      toggleTLSEnabled,
      refreshActiveSessions,
      revokeOtherSessions,
      revokeAllSessions,
      refreshAuditLog,
      saveFailoverSettings,
      saveNotifySettings,
      testNotification,
      previewPortableBundle,
      restorePortableBundle,
      saveLoggingSettings,
      clearLoggingFiles,
      refreshDhcpLeases,
      saveServiceSettings,
      appVersionClick,
      checkAppUpdate,
      updateApp,
      reloadUpdatedApp,
      test: testConfig,
      enableHotRouting,
      fixCoreSettings: configActions.fixCoreSettings,
      apply: applyConfigAndFirewall,
      discardPendingChanges,
      reloadServerDraft,
      applyFirewall,
      closeFirewallPreflight,
      confirmFirewallPreflight,
      disableFirewall,
      stopRuOpenRayMode,
      refreshCompatibility,
      refreshServerMode,
      addServerModeXrayInbound,
      addServerModeClient,
      addServerModeAWGServer,
      addServerModeAWGPeer,
      generateServerModeAWGServerKey,
      generateServerModeAWGPeerKey,
      exportServerModeAWGPeer,
      downloadServerModeAWGClientExport,
      generateServerModeRealityKey,
      exportServerModeClient,
      downloadServerModeClientExport,
      saveServerMode,
      previewServerMode,
      previewServerModeFirewall,
      applyServerModeFirewall,
      disableServerModeFirewall,
      applyServerModeAWGRuntime,
      disableServerModeAWGRuntime,
      applyServerMode,
      deleteServerModeInbound,
      deleteServerModeClient,
      deleteServerModeAWGServer,
      deleteServerModeAWGPeer,
      openAmneziaImportDialog,
      closeAmneziaImportDialog,
      refreshAmnezia,
      loadAmneziaConfig,
      saveAmneziaConfig,
      deleteAmneziaConfig,
      loadAmneziaProfile,
      activateAmneziaProfile,
      saveAmneziaProfilePool,
      applyAmneziaPolicy,
      rollbackAmneziaPolicy,
      prepareAmneziaXrayOutboundDraft,
      deleteAmneziaProfile,
      checkAmneziaPreflight,
      checkAndStartAmnezia,
      prepareAmnezia,
      prepareAmneziaUserspace,
      startAmnezia,
      stopAmnezia,
      controlB4: (button) => controlB4(button.dataset.b4Action || 'status'),
      b4Connect,
      b4Api,
      b4PrepareDirect,
      b4Direct,
      refreshFirewallStatus,
      downloadFirewallRules,
      enableXrayStats: () => setXrayStats(true),
      disableXrayStats: () => setXrayStats(false),
      resetXrayStats,
      analyzeConfig,
      openCoreDialog: async () => {
        state.coreDialogOpen = true;
        render();
        await loadCoreReleases();
        const info = coreUpdateInfo();
        state.selectedCoreVersion = state.selectedCoreVersion || info.target?.tag || filteredCoreReleases().find((release) => release.assetUrl)?.tag || '';
        render();
      },
      checkCoreUpdates: () => loadCoreReleases({ force: true }),
      closeCoreDialog: () => {
        state.coreDialogOpen = false;
        render();
      },
      openRouteRuleDialog: () => {
        resetRouteRuleForm();
        state.routeRuleDialog = true;
        state.routeRuleMode = 'single';
        state.message = '';
        render();
      },
      openRouteRulePresets: () => openRoutePresetPicker(),
      openRoutePresetDialog: () => openRoutePresetPicker(),
      closeRouteRuleDialog: () => {
        state.routeRuleDialog = false;
        resetRouteRuleForm();
        state.selectedRoutePresets = [];
        state.message = '';
        render();
      },
      openRouteBalancerDialog,
      openBalancerView: () => {
        state.tab = 'servers';
        state.serversView = 'balancers';
        render();
      },
      closeRouteBalancerDialog,
      saveRouteBalancer,
      newRoutePreset: newRoutingPreset,
      closeRoutePresetDialog: () => {
        state.routePresetDialog = false;
        clearRoutePresetEditor();
        render();
      },
      backToRoutePresets: () => {
        clearRoutePresetEditor();
        state.message = '';
        render();
      },
      selectAllRoutePresets: () => {
        state.selectedRoutePresets = [
          ...customRoutePresetEntries().map(([key]) => key),
          ...builtinRoutePresetEntries().map(([key]) => key)
        ].filter((key) => !routePresetInstallSummary(key).installed);
        render();
      },
      clearRoutePresets: () => {
        state.selectedRoutePresets = [];
        render();
      },
      applyRoutePresets: applySelectedRoutingPresets,
      openSelectedRouteGroupDialog,
      openRouteTargetReplaceDialog,
      openSelectedRouteTargetReplaceDialog,
      closeRouteTargetReplaceDialog,
      applyRouteTargetReplacement,
      disableSelectedRouteRules: disableSelectedRoutingRules,
      removeSelectedRouteRules: removeSelectedRoutingRules,
      clearRouteRuleSelection,
      selectVisibleRouteRules,
      closeSelectedRouteGroupDialog,
      createSelectedRouteGroup,
      checkRoutePresetSource,
      saveRoutePresetSource,
      updateRoutePresetSources: () => updateRoutePresetSources(),
      previewRoutePresetEdit,
      saveRoutePresetEdit,
      applyRoutePresetEdit,
      openInstallWizard,
      openSetupWizard,
      closeSetupWizard: () => {
        state.setupWizardOpen = false;
        render();
      },
      setupStepBack: setupNavigation.setupStepBack,
      setupStepNext: setupNavigation.setupStepNext,
      setupPrepareDraft,
      runSetupWizard,
      rollbackSetupWizard,
      clearSetupSnapshot: async () => {
        await clearSetupSnapshot();
        render();
      },
      refreshInstallPlan: async () => {
        state.installPlan = await request('/api/install/plan');
        render();
      },
      closeInstallWizard: () => {
        state.installWizardOpen = false;
        render();
      },
      updateCore,
      installCorePackage,
      updateGeo,
      checkGeoAudit,
      saveGeoSchedule,
      cleanupGeoBackups,
      refreshStorageReport,
      cleanupStorageBackups,
      cleanupPackageCache,
      cleanupUnusedDat,
      uploadGeoFile,
      cleanupExtraGeoDat,
      addGeoSource,
      addGeoList,
      saveGeoCatalogCategory,
      refreshLogs: () => refreshLogs(true, true),
      runConnectivityDiagnostics,
      runDpiDiagnostics,
      runTLSStability: diagnosticsActions.runTLSStability,
      refreshDomainMonitor: () => refreshDomainMonitor(true, { force: true }),
      startDomainMonitor: () => controlDomainMonitor('start'),
      stopDomainMonitor: () => controlDomainMonitor('stop'),
      clearDomainMonitor: () => controlDomainMonitor('clear'),
      enableDnsmasqLogqueries: () => controlDomainMonitor('dnsmasq-logqueries', { enabled: true }),
      disableDnsmasqLogqueries: () => controlDomainMonitor('dnsmasq-logqueries', { enabled: false }),
      toggleConfig: () => {
        state.configExpanded = !state.configExpanded;
        render();
      },
      downloadConfig,
      downloadAnonymizedConfig,
      import: importLink,
      previewImport,
      importToCurrent: () => importToCurrent(false),
      importActive: () => importToCurrent(true),
      previewSubscription,
      importSubscription,
      importSubscriptionToCurrent: () => importSubscriptionToCurrent(false),
      importSubscriptionActive: () => importSubscriptionToCurrent(true),
      closeImport: () => {
        state.importDialog = '';
        state.subscriptionSendHwid = false;
        state.subscriptionPreview = null;
        state.subscriptionInitialServer = 0;
        state.importCountry = '';
        state.importCountrySearch = '';
        render();
      },
      closeServerEdit: closeServerEditor,
      saveServerEdit,
      addRoute: addRoutingRule,
      testRouteRuleTarget,
      saveRouteEdit: saveRoutingRuleEdit,
      previewRouteDsl: previewRoutingDsl,
      appendRouteDsl: () => applyRoutingDsl('append'),
      appendRouteDslFromDialog: () => applyRoutingDsl('append', true),
      replaceRouteDsl: () => applyRoutingDsl('replace'),
      filterRoutes: render,
      disableVisibleRoutes: disableVisibleRoutingRules,
      restoreAllDisabledRoutes: restoreAllDisabledRouteRules,
      enableTcpFastOpenSystem: () => setSystemTcpFastOpen(true),
      disableTcpFastOpenSystem: () => setSystemTcpFastOpen(false),
      enableTcpFastOpenDraft: () => setTcpFastOpenDraft(true),
      disableTcpFastOpenDraft: () => setTcpFastOpenDraft(false),
      prepareTransparent: prepareTransparentDraft,
      prepareDnsInbound: prepareDnsInboundDraft,
      prepareAdguardAfterXray: prepareAdguardAfterXrayDraft,
      prepareAdguardBeforeXray: prepareAdguardBeforeXrayDraft,
      disableAdguardCompat: disableAdguardCompatDraft,
      saveLocalProxyDraft,
      copyFirewall: copyFirewallCommands,
      copyInstallCommand: () => copyInstallCommand(),
      copyInstallWithXrayCommand: () => copyInstallCommand(true),
      toggleInstallPassword: () => {
        state.installPasswordVisible = !state.installPasswordVisible;
        render();
      },
      startClientTrafficTest,
      finishClientTrafficTest,
      addDevice: addDeviceRule,
      addDns: addDnsServer,
      saveDnsHost,
      saveDnsPolicy,
      clearDnsPolicy,
      previewLanDnsUpstream,
      applyLanDnsUpstream,
      ...adguardActions,
      toggleUiMode: v075Actions.toggleUiMode,
      toggleQuickAddMenu: v075Actions.toggleQuickAddMenu,
      openConfigHistory: v075Actions.openConfigHistory,
      closeConfigHistory: v075Actions.closeConfigHistory,
      refreshConfigHistory: v075Actions.refreshConfigHistory,
      openDeviceEditor: () => v075Actions.openDeviceEditor({}),
      closeDeviceEditor: v075Actions.closeDeviceEditor,
      saveDeviceRegistryEntry: v075Actions.saveDeviceRegistryEntry,
      deleteDeviceRegistryEntry: v075Actions.deleteDeviceRegistryEntry,
      runDnsSpeedTest: v075Actions.runDnsSpeedTest,
      refreshWarpStatus: v075Actions.refreshWarpStatus,
      registerWarp: v075Actions.registerWarp,
      saveWarpConfig: v075Actions.saveWarpConfig,
      applyWarpOutboundDraft: v075Actions.applyWarpOutboundDraft,
      deleteWarp: v075Actions.deleteWarp,
      runDoctor: v075Actions.runDoctor,
      copySupportSummary: v075Actions.copySupportSummary,
      dnsWizardSecure: () => applyDnsGuardPreset('secure'),
      dnsWizardRu: () => applyDnsGuardPreset('ru'),
      dnsWizardStrict: () => applyDnsGuardPreset('strict'),
      checkDns: checkDnsServer,
      checkDnsDiagnostics,
      applyDnsBootstrapHosts,
      checkServers,
      saveServerCheckHistorySettings,
      checkObservatoryTargets,
      enableObservatoryForProxy,
      fallbackSubscription: (button) => fallbackSubscriptionPool(button.dataset.subscriptionFallback || ''),
      cancelSubscriptionFallback,
      selectSubscriptionCandidate: (button) => selectSubscriptionCandidate(button.dataset.subscriptionSelect || '', button.dataset.subscriptionCandidateIndex || 0),
      checkSubscriptionCandidate: (button) => checkSubscriptionCandidate(button.dataset.subscriptionCheck || '', button.dataset.subscriptionCandidateIndex || 0),
      refreshSubscription: (button) => refreshSubscriptionPool(button.dataset.subscriptionRefresh || ''),
      refreshAllSubscriptions,
      saveSubscriptionSchedule,
      exportSubscriptionSelected: (button) => {
        const tag = button.dataset.subscriptionExport || '';
        const indexes = [...document.querySelectorAll(`[data-subscription-candidate-pick="${CSS.escape(tag)}"]:checked`)].map((item) => Number(item.value));
        return exportSubscriptionCandidates(tag, indexes);
      },
      exportSubscriptionAll: (button) => exportSubscriptionCandidates(button.dataset.subscriptionExport || '', [], { all: true }),
      deleteSubscription: (button) => deleteSubscriptionPool(button.dataset.subscriptionDelete || ''),
      scanSni,
      closeProfileEdit: closeProfileEditor,
      saveProfileEditor,
      createProfileFromCurrent,
      saveProfile,
      backup,
      createFullBackup: profileActions.createFullBackup,
      checkFullBackup: profileActions.checkFullBackup,
      restoreLatestBackup,
    },
  });
  bindCoreControls({
    state,
    render,
    filteredCoreReleases,
  });
  if (state.commandPaletteOpen) {
    const cmdkInput = document.querySelector('#commandPaletteInput');
    const cmdkList = document.querySelector('#commandPaletteList');
    const allCmdkItems = currentCommandPaletteItems();
    const filteredCmdk = () => filterCommandPaletteItems(allCmdkItems, state.commandPaletteQuery);
    const bindCmdkRows = () => {
      cmdkList?.querySelectorAll('[data-cmdk-index]').forEach((button) => {
        button.addEventListener('click', () => {
          const list = filteredCmdk();
          const idx = Number(button.dataset.cmdkIndex);
          if (Number.isInteger(idx) && list[idx]) executeCommandPaletteItem(list[idx]);
        });
      });
    };
    const updateCmdkList = () => {
      if (!cmdkList) return;
      cmdkList.innerHTML = renderCommandPaletteList({ state, items: allCmdkItems, escapeHtml });
      bindCmdkRows();
      cmdkList.querySelector('.cmdk-item.is-selected')?.scrollIntoView?.({ block: 'nearest' });
    };
    bindCmdkRows();
    cmdkInput?.addEventListener('input', (event) => {
      state.commandPaletteQuery = event.target.value;
      state.commandPaletteIndex = 0;
      updateCmdkList();
    });
    cmdkInput?.addEventListener('keydown', (event) => {
      const list = filteredCmdk();
      if (event.key === 'ArrowDown') {
        event.preventDefault();
        if (list.length) {
          state.commandPaletteIndex = (Number(state.commandPaletteIndex || 0) + 1) % list.length;
          updateCmdkList();
        }
      } else if (event.key === 'ArrowUp') {
        event.preventDefault();
        if (list.length) {
          state.commandPaletteIndex = (Number(state.commandPaletteIndex || 0) - 1 + list.length) % list.length;
          updateCmdkList();
        }
      } else if (event.key === 'Enter') {
        event.preventDefault();
        const item = list[Math.max(0, Math.min(Number(state.commandPaletteIndex || 0), list.length - 1))];
        if (item) executeCommandPaletteItem(item);
      } else if (event.key === 'Escape') {
        event.preventDefault();
        closeCommandPalette();
      }
    });
  }
  const activeTab = state.tab;
  const hasRoutingDialog = Boolean(
    state.routeRuleDialog || state.routeBalancerDialog || state.routePresetDialog ||
    state.routeTargetReplaceDialog || state.routeGroupDialog
  );
  const needsSettingsBindings = activeTab === 'settings'
    || activeTab === 'setup'
    || Boolean(state.coreDialogOpen || state.installWizardOpen || state.importDialog);
  if (needsSettingsBindings) {
    bindSettingsControls({
      state,
      render,
      setUiTheme,
      installPasswordStorageKey,
      githubInstallCommand,
    });
  } else {
    document.querySelectorAll('[data-ui-theme]').forEach((button) => {
      button.addEventListener('click', () => setUiTheme(button.dataset.uiTheme));
    });
  }
  if (activeTab === 'geo' || (activeTab === 'routing' && (state.routingView === 'geo' || state.routingView === 'geo-editor'))) {
    bindGeoControls({
      state,
      render,
      toggleGeoSourceEnabled,
      removeGeoSource,
      editGeoPreset,
      resetGeoPresetOverride,
      editGeoSource,
      cancelGeoSourceEdit,
      deleteGeoFile,
      toggleGeoListEnabled,
      removeGeoList,
      editGeoList,
      cancelGeoListEdit,
      loadGeoCatalog,
      openGeoCatalogCategory,
      saveGeoCatalogCategory,
      addGeoListToRouting,
    });
  }
  if (activeTab === 'devices' || (activeTab === 'routing' && state.routingView === 'devices')) {
    bindDeviceControls({
      state,
      render,
      updateDeviceRule,
      removeDeviceRule,
    });
  }
  if (activeTab === 'dns' || activeTab === 'setup') {
    bindDnsControls({
      state,
      render,
      removeDnsServer,
      moveDnsServer,
      prioritizeDohDnsServers,
      editDnsHost,
      removeDnsHost,
      editDnsPolicy,
      setDnsModeDraft,
    });
  }
  if (activeTab === 'routing' || activeTab === 'servers' || activeTab === 'dashboard' || hasRoutingDialog) {
    bindRoutingControls({
      state,
      render,
      addRoutingPreset,
      editRoutingPreset,
      deleteCustomRoutePreset,
      deleteRoutePresetSource,
      toggleRoutePresetSource,
      updateRoutePresetSources,
      removeRoutingRule,
      removeRoutingRuleRange,
      disableRoutingRule,
      disableRoutingRuleRange,
      removeSelectedRoutingRules,
      disableSelectedRoutingRules,
      restoreDisabledRouteRule,
      deleteDisabledRouteRule,
      moveRoutingRule,
      moveRoutingRuleInsideGroup,
      reorderRoutingRuleInsideGroup,
      moveRoutingRuleRange,
      toggleRouteRuleSelection,
      toggleRouteRuleSelectionIndexes,
      setRouteDefaultLast: routingActions.setRouteDefaultLast,
      isRuOpenRayManagedRoute,
      groupRoutingRuleWithNext,
      renameRoutingRuleGroup,
      openRoutingRuleGroupEditor,
      openRoutingRuleEditor,
      duplicateRoutingRule,
      setBitTorrentPolicy,
      explainRouteRemote: async (target, context = {}) => {
        state.routeExplainLoading = true;
        state.routeExplainRemote = null;
        render();
        try {
          state.routeExplainRemote = await request('/api/routing/explain', {
            method: 'POST',
            body: JSON.stringify({
              target,
              network: context.network || '',
              port: context.port || '',
              source: context.source || '',
              inbound: context.inbound || '',
              protocol: context.protocol || '',
              config: state.config || {},
            }),
          });
        } catch (error) {
          state.routeExplainRemote = { ok: false, error: error.message || 'Не удалось выполнить route_explain' };
        } finally {
          state.routeExplainLoading = false;
          render();
        }
      },
      openRouteBalancerDialog,
      removeRouteBalancer,
      setFirewallBypassMode,
      setFirewallRouterMode,
      setFirewallDeviceMode,
      toggleFirewallDevice,
      reorderRoutingRule,
      reorderRoutingRuleRange,
      routeRules,
      describeRouteRule,
      routeTargetFlagMarkup,
      routeTargetStatus,
      updateRoutingTarget,
      updateRoutingTargetRange,
      removeOutbound,
      openServerEditor,
      setServerEditCountry,
      updateServerEditField,
      setSubscriptionScheduleEnabled,
      routeAllToOutbound,
      checkServers,
      setSnifferDraft,
      setQuicPolicy,
      currentSnifferSettings,
      setFirewallPortMode,
      setFirewallBlockQuic,
      setFirewallKillSwitchEnabled,
      setFirewallKillSwitchDomainMode,
      setFirewallKillSwitchDeviceMode,
      toggleFirewallKillSwitchDevice,
      setFirewallKillSwitchTargets,
      applyLeaseSearch,
      setRouteBalancerSelector,
      moveRouteBalancerSelector,
      balancerOptions,
    });
  }
  if (activeTab === 'diagnostics' || activeTab === 'dashboard' || activeTab === 'sni' || activeTab === 'logs') {
    bindDiagnosticsControls({
      state,
      render,
      domainMonitorFilterStorageKey,
      activeProxyTag,
      runDpiDiagnostics,
      probeMonitoredDomain,
      focusSniResult,
      refreshLogs,
      configureLogTimer,
      scrollLogsToBottom,
    });
  }
  if (activeTab === 'profiles') {
    bindProfileControls({ state, render, activateProfile, openProfileEditor, deleteProfile, downloadProfile });
  }
  if (activeTab === 'config' || (activeTab === 'dashboard' && state.configExpanded)) {
    bindConfigControls({ state, scheduleServerDraftSave });
  }
  if (state.importDialog || activeTab === 'servers' || activeTab === 'setup' || activeTab === 'profiles') {
    bindImportControls({ state, render });
  }
  if (activeTab === 'compat' || activeTab === 'amnezia') {
    bindB4Controls({ state });
  }
  if (activeTab === 'servers' || activeTab === 'dashboard') {
    bindServerCheckControls({ state, render });
  }
  if (activeTab === 'routing' && state.routingView === 'map') {
    firewallMapController.bind();
  }
  v075Actions.bindControls();
  if (activeTab === 'serverMode') {
    document.querySelectorAll('[data-server-mode-field]').forEach((input) => {
      input.addEventListener('input', () => updateServerModeField(input));
      input.addEventListener('change', () => {
        updateServerModeField(input);
        if (input.dataset.serverModeField === 'enabled') setServerModeEnabled(input.checked);
        else render();
      });
    });
  }
  document.querySelectorAll('[data-server-mode-access-base]').forEach((select) => {
    select.addEventListener('change', () => setServerModeAccessMode(select));
  });
  document.querySelectorAll('[data-amnezia-config]').forEach((textarea) => {
    textarea.addEventListener('input', () => {
      state.amneziaConfigText = textarea.value;
    });
  });
  document.querySelectorAll('[data-amnezia-field]').forEach((input) => {
    input.addEventListener('input', () => {
      updateAmneziaConfigField(input);
      const raw = document.querySelector('[data-amnezia-config]');
      if (raw) raw.value = state.amneziaConfigText || '';
    });
  });
  document.querySelectorAll('[data-amnezia-extra]').forEach((textarea) => {
    textarea.addEventListener('input', () => {
      updateAmneziaConfigExtra(textarea);
      const raw = document.querySelector('[data-amnezia-config]');
      if (raw) raw.value = state.amneziaConfigText || '';
    });
  });
  document.querySelectorAll('[data-amnezia-name]').forEach((input) => {
    input.addEventListener('input', () => {
      state.amneziaProfileName = input.value;
    });
  });
  document.querySelectorAll('[data-amnezia-pool]').forEach((input) => {
    input.addEventListener('change', () => {
      const id = input.dataset.amneziaPool || '';
      const selected = new Set(Array.isArray(state.amneziaSelectedProfileIds) ? state.amneziaSelectedProfileIds : []);
      if (input.checked && id) selected.add(id);
      if (!input.checked) selected.delete(id);
      state.amneziaSelectedProfileIds = [...selected];
      state.amneziaPoolEdited = true;
      render();
    });
  });
  document.querySelectorAll('[data-amnezia-strategy]').forEach((select) => {
    select.addEventListener('change', () => {
      state.amneziaPoolStrategy = select.value || 'single';
      state.amneziaPoolEdited = true;
      render();
    });
  });
  document.querySelectorAll('[data-amnezia-mode]').forEach((select) => {
    select.addEventListener('change', () => {
      state.amneziaIntegrationMode = select.value || 'standby';
      state.amneziaPoolEdited = true;
      render();
    });
  });
  document.querySelectorAll('[data-amnezia-policy-delete]').forEach((button) => {
    button.addEventListener('click', async () => {
      try {
        await deleteAmneziaPolicyRule(button);
      } catch (error) {
        state.message = error.message || String(error);
        render();
      }
    });
  });
  document.querySelectorAll('[data-amnezia-userspace-url]').forEach((input) => {
    input.addEventListener('input', () => {
      state.amneziaUserspaceUrl = input.value;
    });
  });
  document.querySelectorAll('[data-amnezia-userspace-sha256]').forEach((input) => {
    input.addEventListener('input', () => {
      state.amneziaUserspaceSha256 = input.value;
    });
  });

}

const nonEditingControlSelector = '[type="search"], #geoCatalogSearch, #routeSearch, #routePresetSearch, #leaseSearch, #domainMonitorQuery, #domainMonitorFilter, #domainMonitorSort, #domainMonitorMode, #domainMonitorDeviceFilter, #logKind, #logLevel, #logQuery, #logLines, #logSort, #logIntervalSec, #logLive, #logFollow, #firewallMapQuery, #firewallMapFamily, #firewallMapScenario, #firewallMapHook, #firewallMapRuleLimit, #firewallMapSimTarget, #firewallMapSimSource, [data-subscription-candidate-search]';
for (const eventName of ['input', 'change']) {
  app.addEventListener(eventName, (event) => {
    const target = event.target;
    if (state.token && target?.matches?.('input, select, textarea') && !target.matches(nonEditingControlSelector)) {
      state.interfaceFormEdited = true;
    }
  });
}

if (typeof window !== 'undefined' && typeof window.addEventListener === 'function') {
  window.addEventListener('beforeunload', (event) => {
    if (!state.token || state.appReloadRequired) return;
    if (!configHasUnappliedChanges() && !firewallHasUnappliedChanges()) return;
    event.preventDefault();
    event.returnValue = '';
  });
}

render();
if (state.token) {
  refresh({ background: true }).finally(() => {
    configureLogTimer();
    configureStatusTimer();
  });
}

function enhanceFormAccessibility() {
  document.querySelectorAll('input:not([type="hidden"]), select, textarea').forEach((control) => {
    if (control.hasAttribute('aria-label') || control.hasAttribute('aria-labelledby')) return;
    if (control.closest('label')) return;
    if (control.id && document.querySelector(`label[for="${CSS.escape(control.id)}"]`)) return;
    const container = control.closest('.form-row, .settings-field, .server-mode-export-field, .route-field, .field');
    const visibleLabel = container?.querySelector(':scope > label, :scope > span, :scope > strong');
    const label = String(visibleLabel?.textContent || control.getAttribute('placeholder') || control.id || '')
      .replace(/\s+/g, ' ')
      .trim();
    if (label) control.setAttribute('aria-label', label);
  });
}

let pointerReleaseTimer = null;
document.addEventListener('pointerdown', () => {
  state._pointerActive = true;
  clearTimeout(pointerReleaseTimer);
}, true);
document.addEventListener('focusout', () => {
  setTimeout(flushPendingBackgroundRender, 80);
}, true);
for (const evt of ['pointerup', 'pointercancel']) {
  document.addEventListener(evt, () => {
    clearTimeout(pointerReleaseTimer);
    pointerReleaseTimer = setTimeout(() => {
      state._pointerActive = false;
      flushPendingBackgroundRender();
    }, 180);
  }, true);
}
