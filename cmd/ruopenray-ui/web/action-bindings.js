const busyLabels = {
  start: 'Запускаю Xray',
  stop: 'Останавливаю Xray',
  restart: 'Перезапускаю Xray',
  refresh: 'Обновляю состояние',
  test: 'Проверяю конфигурацию',
  fixCoreSettings: 'Проверяю обновлённые настройки Xray',
  apply: 'Применяю изменения',
  discardPendingChanges: 'Отменяю изменения',
  applyFirewall: 'Применяю правила перехвата',
  disableFirewall: 'Отключаю правила перехвата',
  stopRuOpenRayMode: 'Останавливаю режим RuOpenRay',
  refreshCompatibility: 'Обновляю совместимость',
  refreshServerMode: 'Обновляю входящие подключения',
  addServerModeXrayInbound: 'Добавляю вход Xray',
  addServerModeClient: 'Добавляю клиента',
  addServerModeAWGServer: 'Добавляю сервер AWG',
  addServerModeAWGPeer: 'Добавляю peer AWG',
  generateServerModeAWGServerKey: 'Создаю ключи AWG-сервера',
  generateServerModeAWGPeerKey: 'Создаю ключи AWG-клиента',
  exportServerModeAWGPeer: 'Готовлю client.conf',
  downloadServerModeAWGClientExport: 'Скачиваю client.conf',
  generateServerModeRealityKey: 'Генерирую Reality key',
  exportServerModeClient: 'Готовлю профиль клиента',
  saveServerMode: 'Сохраняю серверный режим',
  previewServerMode: 'Проверяю server-mode',
  previewServerModeFirewall: 'Проверяю WAN firewall',
  applyServerModeFirewall: 'Открываю WAN-порты',
  disableServerModeFirewall: 'Закрываю WAN-порты',
  applyServerModeAWGRuntime: 'Запускаю AWG server',
  disableServerModeAWGRuntime: 'Останавливаю AWG server',
  applyServerMode: 'Записываю server-mode в Xray',
  deleteServerModeInbound: 'Удаляю вход',
  deleteServerModeClient: 'Удаляю клиента',
  deleteServerModeAWGServer: 'Удаляю сервер AWG',
  deleteServerModeAWGPeer: 'Удаляю peer AWG',
  refreshAmnezia: 'Обновляю AmneziaWG',
  loadAmneziaConfig: 'Загружаю конфиг AmneziaWG',
  saveAmneziaConfig: 'Сохраняю конфиг AmneziaWG',
  deleteAmneziaConfig: 'Удаляю конфиг AmneziaWG',
  loadAmneziaProfile: 'Загружаю профиль AmneziaWG',
  activateAmneziaProfile: 'Выбираю профиль AmneziaWG',
  saveAmneziaProfilePool: 'Сохраняю пул AmneziaWG',
  applyAmneziaPolicy: 'Применяю AmneziaWG policy',
  rollbackAmneziaPolicy: 'Откатываю AmneziaWG policy',
  prepareAmneziaXrayOutboundDraft: 'Готовлю out-amnezia',
  deleteAmneziaProfile: 'Удаляю профиль AmneziaWG',
  checkAmneziaPreflight: 'Проверяю AmneziaWG',
  checkAndStartAmnezia: 'Проверяю и запускаю AmneziaWG',
  prepareAmnezia: 'Готовлю AmneziaWG',
  prepareAmneziaUserspace: 'Готовлю userspace backend',
  startAmnezia: 'Запускаю AmneziaWG',
  stopAmnezia: 'Останавливаю AmneziaWG',
  controlB4: 'Управляю B4',
  b4Connect: 'Подключаю API B4',
  b4Api: 'Обновляю B4',
  b4PrepareDirect: 'Готовлю выход direct-b4',
  b4Direct: 'Настраиваю очередь B4',
  refreshFirewallStatus: 'Проверяю firewall',
  downloadFirewallRules: 'Готовлю правила firewall',
  enableXrayStats: 'Включаю статистику Xray',
  disableXrayStats: 'Выключаю статистику Xray',
  resetXrayStats: 'Сбрасываю счетчики Xray',
  changePanelPassword: 'Меняю пароль панели',
  saveLoggingSettings: 'Сохраняю логирование',
  clearLoggingFiles: 'Очищаю логи',
  saveServiceSettings: 'Сохраняю параметры сервиса',
  saveFailoverSettings: 'Сохраняю настройки Failover',
  saveNotifySettings: 'Сохраняю уведомления',
  testNotification: 'Отправляю тестовое уведомление',
  revokeOtherSessions: 'Завершаю другие сессии',
  revokeAllSessions: 'Завершаю все сессии',
  previewPortableBundle: 'Проверяю портативный пакет',
  restorePortableBundle: 'Восстанавливаю портативный пакет',
  checkAppUpdate: 'Проверяю обновления панели',
  updateApp: 'Обновляю RuOpenRay UI',
  updateCore: 'Устанавливаю выбранную версию Xray',
  installCorePackage: 'Устанавливаю Xray',
  updateGeo: 'Обновляю geo-файлы',
  uploadGeoFile: 'Загружаю dat-файл',
  checkGeoAudit: 'Проверяю geo-списки',
  saveGeoSchedule: 'Сохраняю расписание geo',
  cleanupGeoBackups: 'Очищаю резервные копии geo',
  cleanupExtraGeoDat: 'Удаляю лишние geo-файлы',
  refreshStorageReport: 'Обновляю отчёт по памяти',
  cleanupStorageBackups: 'Очищаю резервные копии',
  cleanupPackageCache: 'Очищаю кэш пакетов',
  cleanupUnusedDat: 'Удаляю неиспользуемые DAT',
  refreshLogs: 'Обновляю логи',
  runConnectivityDiagnostics: 'Проверяю цепочку подключения',
  runDpiDiagnostics: 'Проверяю сайт на DPI',
  refreshDomainMonitor: 'Обновляю монитор доменов',
  startDomainMonitor: 'Запускаю монитор доменов',
  stopDomainMonitor: 'Останавливаю монитор доменов',
  clearDomainMonitor: 'Очищаю монитор доменов',
  enableDnsmasqLogqueries: 'Включаю dnsmasq parser',
  disableDnsmasqLogqueries: 'Выключаю dnsmasq parser',
  previewImport: 'Распознаю ссылку сервера',
  importToCurrent: 'Добавляю сервер',
  importActive: 'Добавляю и выбираю сервер',
  previewSubscription: 'Проверяю подписку',
  importSubscriptionToCurrent: 'Добавляю подписку',
  importSubscriptionActive: 'Добавляю и выбираю подписку',
  importSubscription: 'Импортирую подписку',
  testRouteRuleTarget: 'Проверяю правило',
  saveRoutePresetEdit: 'Сохраняю подборку',
  runSetupWizard: 'Включаю активный режим',
  rollbackSetupWizard: 'Откатываю изменения мастера',
  refreshInstallPlan: 'Проверяю установку',
  setupPrepareDraft: 'Готовлю черновик',
  enableTcpFastOpenSystem: 'Включаю TCP Fast Open',
  disableTcpFastOpenSystem: 'Выключаю TCP Fast Open',
  prepareTransparent: 'Готовлю входящий поток перехвата',
  prepareDnsInbound: 'Готовлю DNS-вход Xray',
  prepareAdguardAfterXray: 'Готовлю Xray → AdGuard',
  prepareAdguardBeforeXray: 'Готовлю AdGuard → Xray',
  disableAdguardCompat: 'Отключаю AdGuard из Xray DNS',
  saveLocalProxyDraft: 'Обновляю локальные прокси',
  startClientTrafficTest: 'Начинаю замер трафика',
  finishClientTrafficTest: 'Проверяю трафик клиента',
  previewLanDnsUpstream: 'Проверяю LAN DNS',
  applyLanDnsUpstream: 'Применяю LAN DNS',
  checkDns: 'Проверяю DNS',
  checkDnsDiagnostics: 'Проверяю DNS роутера',
  adguardRefresh: 'Обновляю AdGuard',
  adguardUpstreamCheck: 'Измеряю ответы DoH',
  adguardUpstreamSave: 'Проверяю и сохраняю DoH',
  adguardUpstreamReset: 'Загружаю DNS AdGuard',
  adguardFiltersRefresh: 'Обновляю списки AdGuard',
  runTLSStability: 'Проверяю стабильность TLS',
  createFullBackup: 'Создаю и проверяю полный архив',
  checkFullBackup: 'Проверяю резервную копию',
  adguardFilterAdd: 'Добавляю список AdGuard',
  adguardFilterToggle: 'Меняю состояние списка',
  adguardFilterRemove: 'Удаляю список AdGuard',
  adguardConfigure: 'Подключаю AdGuard',
  adguardProtection: 'Меняю фильтрацию',
  adguardClientRedirect: 'Настраиваю клиентов AdGuard',
  adguardSync: 'Синхронизирую DNS',
  adguardCheck: 'Проверяю домен',
  adguardExceptionAdd: 'Добавляю исключение',
  adguardExceptionRemove: 'Удаляю исключение',
  applyDnsBootstrapHosts: 'Добавляю DNS-записи для серверов',
  checkServers: 'Проверяю прокси-серверы',
  saveServerCheckHistorySettings: 'Сохраняю историю проверок',
  saveServerEdit: 'Сохраняю прокси',
  checkObservatoryTargets: 'Проверяю автопроверку серверов',
  enableObservatoryForProxy: 'Включаю наблюдение за серверами',
  fallbackSubscription: 'Ищу доступный сервер подписки',
  checkSubscriptionCandidate: 'Проверяю сервер подписки',
  refreshSubscription: 'Обновляю подписку',
  refreshAllSubscriptions: 'Обновляю подписки',
  saveSubscriptionSchedule: 'Сохраняю расписание подписок',
  deleteSubscription: 'Удаляю подписку',
  scanSni: 'Ищу SNI',
  saveProfile: 'Сохраняю профиль',
  saveProfileEditor: 'Сохраняю профиль',
  backup: 'Создаю резервную копию',
  restoreLatestBackup: 'Возвращаю последнюю резервную копию'
};

const passiveActionPattern = /^(open|close|toggle|copy|download|clearSetupSnapshot|selectAll|clearRoutePresets|filterRoutes|appVersionClick|logout|setupStepBack|setupStepNext)$/i;
const instantDraftActions = new Set([
  'addRoute',
  'saveRouteEdit',
  'applyRoutePresets',
  'previewRouteDsl',
  'appendRouteDsl',
  'appendRouteDslFromDialog',
  'replaceRouteDsl',
  'applyRouteTargetReplacement',
  'saveRouteBalancer',
  'previewRoutePresetEdit',
  'applyRoutePresetEdit',
  'prepareTransparent',
  'prepareDnsInbound',
  'prepareAdguardAfterXray',
  'prepareAdguardBeforeXray',
  'disableAdguardCompat',
  'saveLocalProxyDraft',
  'applyDnsBootstrapHosts',
  'saveDnsHost',
  'saveDnsPolicy',
  'addDevice',
  'enableTcpFastOpenDraft',
  'disableTcpFastOpenDraft',
  'disableVisibleRoutes',
  'restoreAllDisabledRoutes',
  'removeSelectedRouteRules',
  'disableSelectedRouteRules',
  'clearRouteRuleSelection'
]);
const activeActionPattern = /^(add|apply|append|backup|change|check|cleanup|disable|enable|finish|import|install|preview|refresh|replace|reset|restore|rollback|run|save|scan|setup|start|stop|test|update)/i;

function buttonText(button) {
  return (button.textContent || '').replace(/\s+/g, ' ').trim();
}

function busyLabelFor(button, action) {
  return button.dataset.busyLabel || busyLabels[action] || buttonText(button);
}

function shouldShowBusy(button, action) {
  if (!action || button.dataset.busy === '0' || button.classList.contains('modal-backdrop')) return false;
  if (button.dataset.busy === '1') return true;
  if (instantDraftActions.has(action)) return false;
  if (busyLabels[action]) return true;
  if (passiveActionPattern.test(action)) return false;
  return activeActionPattern.test(action);
}

function beginBusy(state, render, button, action) {
  if (!shouldShowBusy(button, action)) return false;
  if (state.busyAction) return null;
  state.busyAction = action;
  state.busyLabel = busyLabelFor(button, action) || 'Выполняю действие';
  render();
  return true;
}

function endBusy(state, render, action, started) {
  if (!started || state.busyAction !== action) return;
  state.busyAction = '';
  state.busyLabel = '';
  render();
}

function userFacingError(error, label) {
  const message = String(error?.message || error || 'Неизвестная ошибка');
  if (/^exit status \d+$/i.test(message)) {
    return `${label || 'Операция'} не выполнена: системная команда вернула ${message}. Подробности обычно есть в логах Xray, procd или firewall.`;
  }
  return message;
}

export function bindActionControls({ state, render, handlers, buttons = document.querySelectorAll('[data-action]') }) {
  buttons.forEach((button) => {
    button.addEventListener('click', async (event) => {
      const action = button.dataset.action;
      let busyStarted = false;
      try {
        if (button.classList.contains('modal-backdrop')) {
          const startedInModal = button.dataset.pointerStartedInModal === '1';
          button.dataset.pointerStartedInModal = '0';
          if (startedInModal || event.target !== button) return;
        }
        const handler = handlers[action];
        if (!handler) return;
        busyStarted = beginBusy(state, render, button, action);
        if (busyStarted === null) return;
        await handler(button, event);
      } catch (error) {
        state.configTesting = false;
        state.configApplying = false;
        state.serverChecking = false;
        state.serverCheckingTags = [];
        const rawMessage = String(error?.message || error || 'Неизвестная ошибка');
        const message = userFacingError(error, state.busyLabel);
        if (state.messageDetails?.forMessage === rawMessage && message !== rawMessage) {
          state.messageDetails = { ...state.messageDetails, forMessage: message };
        }
        state.message = message;
        render();
      } finally {
        endBusy(state, render, action, busyStarted);
      }
    });
  });
}
