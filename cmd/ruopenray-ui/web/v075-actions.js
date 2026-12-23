import { saveUiMode } from './storage.js';
import { escapeHtml } from './formatters.js';
import { ruleLogicPreviewMarkup } from './topbar-tools-view.js';

export function createV075Actions({
  state,
  request,
  render,
  syncConfig,
  refresh,
  handleTabLoaded,
  addDnsServerAddress,
  routeKinds = {},
  routeTargetOptions = () => [],
}) {
  function toggleUiMode() {
    state.uiMode = saveUiMode(state.uiMode === 'simple' ? 'advanced' : 'simple');
    if (typeof document !== 'undefined' && document.body) {
      document.body.dataset.uiMode = state.uiMode;
    }
    state.message = state.uiMode === 'simple'
      ? 'Включён обычный режим: технические разделы скрыты.'
      : 'Включён расширенный режим: доступны все инженерные настройки.';
    render();
  }

  function toggleQuickAddMenu() {
    state.quickAddMenuOpen = !state.quickAddMenuOpen;
    render();
  }

  function handleQuickAdd(choice) {
    state.quickAddMenuOpen = false;
    if (choice === 'server') {
      state.tab = 'servers';
      state.serversView = 'list';
      state.importDialog = 'server';
      render();
      return;
    }
    if (choice === 'subscription') {
      state.tab = 'servers';
      state.serversView = 'subscriptions';
      state.importDialog = 'subscription';
      render();
      return;
    }
    if (choice === 'warp') {
      state.tab = 'servers';
      state.serversView = 'warp';
      render();
      void refreshWarpStatus();
      return;
    }
    if (choice === 'amnezia') {
      state.tab = 'amnezia';
      render();
      if (typeof handleTabLoaded === 'function') handleTabLoaded('amnezia');
      return;
    }
    if (choice === 'serverMode') {
      state.tab = 'serverMode';
      render();
      if (typeof handleTabLoaded === 'function') handleTabLoaded('serverMode');
      return;
    }
    if (choice === 'device') {
      openDeviceEditor({});
    }
  }

  async function refreshConfigHistory() {
    const session = state.token;
    state.configHistoryLoading = true;
    state.configHistoryError = '';
    render();
    try {
      const res = await request('/api/backup/history');
      if (session !== state.token) return;
      if (!res?.ok) throw new Error(res?.error || 'Не удалось загрузить историю конфигураций');
      state.configHistoryItems = Array.isArray(res.items) ? res.items : [];
    } catch (error) {
      if (session !== state.token) return;
      state.configHistoryError = error.message || 'Не удалось загрузить историю конфигураций';
    } finally {
      if (session === state.token) {
        state.configHistoryLoading = false;
        render();
      }
    }
  }

  function openConfigHistory() {
    state.quickAddMenuOpen = false;
    state.configHistoryOpen = true;
    render();
    void refreshConfigHistory();
  }

  function closeConfigHistory() {
    state.configHistoryOpen = false;
    render();
  }

  async function restoreConfigHistory(path) {
    const session = state.token;
    if (!path || state.configHistoryRestoring) return;
    state.configHistoryRestoring = path;
    state.configHistoryError = '';
    render();
    try {
      const res = await request('/api/backup/restore', {
        method: 'POST',
        body: JSON.stringify({ path }),
      });
      if (session !== state.token) return;
      if (!res?.ok) throw new Error(res?.stderr || res?.error || 'Не удалось откатить конфигурацию');
      state.configHistoryOpen = false;
      state.message = 'Конфигурация откачена к выбранному снимку и проверена через xray -test.';
      await refresh();
    } catch (error) {
      if (session !== state.token) return;
      state.configHistoryError = error.message || 'Не удалось откатить конфигурацию';
    } finally {
      if (session === state.token) {
        state.configHistoryRestoring = '';
        render();
      }
    }
  }

  function openDeviceEditor(device = {}) {
    state.quickAddMenuOpen = false;
    state.deviceEditorOpen = true;
    state.deviceEditOriginalId = String(device.registryId || device.id || '');
    state.deviceEditIp = String(device.ip || '');
    state.deviceEditMac = String(device.mac || '');
    state.deviceEditName = String(device.customName || device.name || '');
    state.deviceEditIcon = String(device.icon || 'device');
    state.deviceEditNote = String(device.note || '');
    render();
  }

  function closeDeviceEditor() {
    state.deviceEditorOpen = false;
    render();
  }

  async function saveDeviceRegistryEntry() {
    const session = state.token;
    if (state.deviceSaving) return;
    state.deviceSaving = true;
    render();
    try {
      const res = await request('/api/devices/registry', {
        method: 'POST',
        body: JSON.stringify({
          originalId: String(state.deviceEditOriginalId || '').trim(),
          mac: String(state.deviceEditMac || '').trim(),
          ip: String(state.deviceEditIp || '').trim(),
          customName: String(state.deviceEditName || '').trim(),
          icon: String(state.deviceEditIcon || 'device').trim(),
          note: String(state.deviceEditNote || '').trim(),
        }),
      });
      if (session !== state.token) return;
      if (!res?.ok) throw new Error(res?.error || 'Не удалось сохранить устройство');
      if (Array.isArray(res.devices)) state.deviceRegistry = res.devices;
      if (Array.isArray(res.leases)) state.leases = res.leases;
      state.deviceEditorOpen = false;
      state.message = `Устройство «${res.device?.customName || state.deviceEditIp}» сохранено в реестре.`;
    } catch (error) {
      if (session !== state.token) return;
      state.message = error.message || 'Не удалось сохранить устройство';
    } finally {
      if (session === state.token) {
        state.deviceSaving = false;
        render();
      }
    }
  }

  async function deleteDeviceRegistryEntry() {
    const session = state.token;
    const key = state.deviceEditOriginalId || state.deviceEditMac || state.deviceEditIp;
    if (!key || state.deviceSaving) return;
    state.deviceSaving = true;
    render();
    try {
      const res = await request('/api/devices/registry', {
        method: 'DELETE',
        body: JSON.stringify({ id: key }),
      });
      if (session !== state.token) return;
      if (!res?.ok) throw new Error(res?.error || 'Не удалось удалить устройство');
      if (Array.isArray(res.devices)) state.deviceRegistry = res.devices;
      if (Array.isArray(res.leases)) state.leases = res.leases;
      state.deviceEditorOpen = false;
      state.message = 'Пользовательское имя устройства удалено.';
    } catch (error) {
      if (session !== state.token) return;
      state.message = error.message || 'Не удалось удалить устройство';
    } finally {
      if (session === state.token) {
        state.deviceSaving = false;
        render();
      }
    }
  }

  async function runDnsSpeedTest() {
    const session = state.token;
    if (state.dnsSpeedTestRunning) return;
    state.dnsSpeedTestRunning = true;
    state.dnsSpeedTestError = '';
    render();
    try {
      const res = await request('/api/dns/speedtest', {
        method: 'POST',
        body: JSON.stringify({ domain: String(state.dnsCheckHost || 'cloudflare.com').trim() || 'cloudflare.com' }),
      });
      if (session !== state.token) return;
      if (!res?.ok) throw new Error(res?.error || 'Не удалось выполнить замер скорости DNS');
      state.dnsSpeedTestResult = res;
    } catch (error) {
      if (session !== state.token) return;
      state.dnsSpeedTestError = error.message || 'Не удалось выполнить замер скорости DNS';
    } finally {
      if (session === state.token) {
        state.dnsSpeedTestRunning = false;
        render();
      }
    }
  }

  function applyDnsSpeedResult(address) {
    const clean = String(address || '').trim();
    if (!clean) return;
    if (/^tls:\/\//i.test(clean)) {
      state.message = 'Xray не поддерживает DoT (tls://) — выберите DoH (https://) или используйте AdGuard Home.';
      render();
      return;
    }
    if (typeof addDnsServerAddress === 'function') {
      addDnsServerAddress(clean);
      return;
    }
    state.dnsAddress = clean;
    state.message = `DNS ${clean} подставлен в форму — нажмите «Добавить в черновик».`;
    render();
  }

  function syncWarpFormFromStatus(status) {
    if (!status || typeof status !== 'object') return;
    state.warpStatus = status;
    state.warpDialerProxy = String(status.dialerProxy || '');
    state.warpEndpoint = String(status.endpoint || status.defaultEndpoint || 'engage.cloudflareclient.com:2408');
    state.warpMtu = String(status.mtu || status.defaultMtu || 1280);
    state.warpPeerPublicKey = String(status.peerPublicKey || '');
    state.warpAddressV4 = String(status.addressV4 || '');
    state.warpAddressV6 = String(status.addressV6 || '');
    state.warpReserved = Array.isArray(status.reserved) && status.reserved.length === 3
      ? status.reserved.join(', ')
      : '';
    state.warpSyncedSnapshot = {
      dialerProxy: state.warpDialerProxy,
      endpoint: state.warpEndpoint,
      mtu: state.warpMtu,
      peerPublicKey: state.warpPeerPublicKey,
      addressV4: state.warpAddressV4,
      addressV6: state.warpAddressV6,
      reserved: state.warpReserved,
    };
    state.warpDirtyFields = {};
    state.warpFormSynced = true;
    state.warpError = '';
  }

  async function refreshWarpStatus() {
    const session = state.token;
    try {
      const res = await request('/api/warp');
      if (session !== state.token) return;
      if (!res?.ok) throw new Error(res?.error || 'Не удалось загрузить профиль Cloudflare WARP');
      syncWarpFormFromStatus(res);
    } catch (error) {
      if (session !== state.token) return;
      state.warpFormSynced = false;
      state.warpError = error?.message || 'Не удалось загрузить профиль Cloudflare WARP';
    } finally {
      if (session === state.token) {
        render();
      }
    }
  }

  function upsertWarpOutboundIntoDraft(outbound) {
    if (!outbound || typeof syncConfig !== 'function') return false;
    const next = JSON.parse(JSON.stringify(state.config || {}));
    next.outbounds = Array.isArray(next.outbounds) ? next.outbounds : [];
    const idx = next.outbounds.findIndex((item) => item?.tag === 'out-warp');
    if (idx >= 0) next.outbounds[idx] = outbound;
    else next.outbounds.push(outbound);
    syncConfig(next);
    return true;
  }

  async function registerWarp() {
    const session = state.token;
    if (state.warpLoading) return;
    state.warpLoading = true;
    state.warpError = '';
    render();
    try {
      const res = await request('/api/warp/register', {
        method: 'POST',
        body: JSON.stringify({
          dialerProxy: String(state.warpDialerProxy || '').trim(),
          endpoint: String(state.warpEndpoint || '').trim(),
        }),
      });
      if (session !== state.token) return;
      if (!res?.ok) throw new Error(res?.error || 'Не удалось зарегистрировать профиль WARP');
      syncWarpFormFromStatus(res);
      if (res.outbound) upsertWarpOutboundIntoDraft(res.outbound);
      state.message = 'Ключи Cloudflare WARP получены, выход out-warp добавлен в черновик Xray.';
    } catch (error) {
      if (session !== state.token) return;
      state.warpError = error.message || 'Не удалось зарегистрировать профиль WARP';
    } finally {
      if (session === state.token) {
        state.warpLoading = false;
        render();
      }
    }
  }

  async function saveWarpConfig() {
    const session = state.token;
    if (state.warpLoading) return;
    state.warpLoading = true;
    state.warpError = '';
    render();
    try {
      const status = state.warpStatus || {};
      const synced = Boolean(state.warpFormSynced);
      let payload;
      if (synced) {
        payload = {
          endpoint: String(state.warpEndpoint || '').trim(),
          mtu: Number(state.warpMtu || status.mtu || 1280) || 1280,
          dialerProxy: String(state.warpDialerProxy || '').trim(),
          privateKey: String(state.warpPrivateKey || '').trim(),
          peerPublicKey: String(state.warpPeerPublicKey || '').trim(),
          addressV4: String(state.warpAddressV4 || '').trim(),
          addressV6: String(state.warpAddressV6 || '').trim(),
          reserved: String(state.warpReserved || '').trim(),
        };
      } else {
        const base = state.warpSyncedSnapshot || {};
        const dirty = state.warpDirtyFields || {};
        const isChanged = (key, cur) => Boolean(dirty[key]) || cur !== String(base[key] ?? '').trim();
        payload = {};
        const endpoint = String(state.warpEndpoint || '').trim();
        if (endpoint && isChanged('endpoint', endpoint)) payload.endpoint = endpoint;
        const mtuRaw = String(state.warpMtu ?? '').trim();
        if (mtuRaw && isChanged('mtu', mtuRaw)) {
          const mtuNum = Number(mtuRaw);
          if (Number.isFinite(mtuNum) && mtuNum >= 1000 && mtuNum <= 1500) {
            payload.mtu = mtuNum;
          }
        }
        const dialerProxy = String(state.warpDialerProxy || '').trim();
        if (isChanged('dialerProxy', dialerProxy) && (dialerProxy || Object.hasOwn(base, 'dialerProxy'))) {
          payload.dialerProxy = dialerProxy;
        }
        const privateKey = String(state.warpPrivateKey || '').trim();
        if (privateKey) payload.privateKey = privateKey;
        const peerPublicKey = String(state.warpPeerPublicKey || '').trim();
        if (peerPublicKey && isChanged('peerPublicKey', peerPublicKey)) payload.peerPublicKey = peerPublicKey;
        const addressV4 = String(state.warpAddressV4 || '').trim();
        if (addressV4 && isChanged('addressV4', addressV4)) payload.addressV4 = addressV4;
        const addressV6 = String(state.warpAddressV6 || '').trim();
        if (isChanged('addressV6', addressV6) && (addressV6 || Object.hasOwn(base, 'addressV6'))) {
          payload.addressV6 = addressV6;
        }
        const reserved = String(state.warpReserved || '').trim();
        if (isChanged('reserved', reserved) && (reserved || Object.hasOwn(base, 'reserved'))) {
          payload.reserved = reserved;
        }
        if (Object.keys(payload).length === 0) {
          throw new Error('Профиль WARP не загружен — повторите загрузку или укажите изменяемые параметры.');
        }
      }
      const res = await request('/api/warp/config', {
        method: 'POST',
        body: JSON.stringify(payload),
      });
      if (session !== state.token) return;
      if (!res?.ok) throw new Error(res?.error || 'Не удалось сохранить параметры WARP');
      syncWarpFormFromStatus(res);
      state.warpPrivateKey = '';
      if (res.outbound) upsertWarpOutboundIntoDraft(res.outbound);
      state.message = 'Параметры Cloudflare WARP сохранены и обновлены в черновике Xray.';
    } catch (error) {
      if (session !== state.token) return;
      state.warpError = error.message || 'Не удалось сохранить параметры WARP';
    } finally {
      if (session === state.token) {
        state.warpLoading = false;
        render();
      }
    }
  }

  async function applyWarpOutboundDraft() {
    const session = state.token;
    if (state.warpLoading) return;
    state.warpLoading = true;
    state.warpError = '';
    render();
    try {
      const res = await request('/api/warp/outbound-draft', {
        method: 'POST',
        body: JSON.stringify({
          dialerProxy: String(state.warpDialerProxy || '').trim(),
        }),
      });
      if (session !== state.token) return;
      if (!res?.ok || !res.outbound) throw new Error(res?.error || 'Не удалось подготовить выход out-warp');
      if (res.status) syncWarpFormFromStatus(res.status);
      upsertWarpOutboundIntoDraft(res.outbound);
      state.message = state.warpDialerProxy
        ? `Выход out-warp обновлён в черновике Xray (цепочка через ${state.warpDialerProxy}).`
        : 'Выход out-warp обновлён в черновике Xray (прямой WARP).';
    } catch (error) {
      if (session !== state.token) return;
      state.warpError = error.message || 'Не удалось подготовить выход out-warp';
    } finally {
      if (session === state.token) {
        state.warpLoading = false;
        render();
      }
    }
  }

  async function deleteWarp() {
    const session = state.token;
    if (state.warpLoading) return;
    state.warpLoading = true;
    state.warpError = '';
    render();
    try {
      const res = await request('/api/warp', { method: 'DELETE' });
      if (session !== state.token) return;
      if (res?.ok) syncWarpFormFromStatus(res);
      state.warpDialerProxy = '';
      state.warpPrivateKey = '';
      state.message = 'Профиль Cloudflare WARP удалён с роутера.';
    } catch (error) {
      if (session !== state.token) return;
      state.warpError = error.message || 'Не удалось удалить профиль WARP';
    } finally {
      if (session === state.token) {
        state.warpLoading = false;
        render();
      }
    }
  }

  async function runDoctor() {
    const session = state.token;
    if (state.doctorLoading) return;
    state.doctorLoading = true;
    state.doctorError = '';
    render();
    try {
      const res = await request('/api/diagnostics/doctor');
      if (session !== state.token) return;
      if (!res?.ok) throw new Error(res?.error || 'Не удалось выполнить проверки Доктора');
      state.doctorReport = res;
    } catch (error) {
      if (session !== state.token) return;
      state.doctorError = error.message || 'Не удалось выполнить проверки Доктора';
    } finally {
      if (session === state.token) {
        state.doctorLoading = false;
        render();
      }
    }
  }

  async function executeDoctorFix(action) {
    const session = state.token;
    const clean = String(action || '').trim();
    if (!clean) return;
    if (clean.startsWith('jump:')) {
      const [tab, subview] = clean.slice(5).split('/');
      if (tab) state.tab = tab;
      if (tab === 'routing' && subview) state.routingView = subview;
      if (tab === 'servers' && subview) state.serversView = subview;
      if (tab === 'dns' && subview) state.dnsView = subview;
      if (tab === 'settings' && subview) state.settingsView = subview;
      if (tab === 'diagnostics' && subview) state.diagnosticsView = subview;
      state.mobileNavOpen = false;
      state.message = '';
      render();
      if (typeof window !== 'undefined' && typeof window.scrollTo === 'function') {
        window.scrollTo({ top: 0, behavior: 'instant' });
      }
      if (typeof handleTabLoaded === 'function') handleTabLoaded(state.tab);
      return;
    }
    if (state.doctorFixing) return;
    state.doctorFixing = clean;
    state.doctorError = '';
    render();
    try {
      const res = await request('/api/diagnostics/doctor/fix', {
        method: 'POST',
        body: JSON.stringify({ action: clean }),
      });
      if (session !== state.token) return;
      if (res?.doctor?.ok) state.doctorReport = res.doctor;
      if (!res?.ok) throw new Error(res?.message || res?.error || 'Не удалось применить исправление');
      state.message = res.message || 'Исправление выполнено.';
      if (typeof refresh === 'function') void refresh();
    } catch (error) {
      if (session !== state.token) return;
      state.doctorError = error.message || 'Не удалось применить исправление';
    } finally {
      if (session === state.token) {
        state.doctorFixing = '';
        render();
      }
    }
  }

  async function copySupportSummary() {
    const session = state.token;
    if (state.supportSummaryLoading) return;
    state.supportSummaryLoading = true;
    state.supportSummaryCopied = false;
    render();
    try {
      const res = await request('/api/diagnostics/support-summary');
      if (session !== state.token) return;
      if (!res?.ok) throw new Error(res?.error || 'Не удалось собрать обезличенную сводку');
      const text = JSON.stringify(res, null, 2);
      state.supportSummaryText = text;
      if (typeof navigator !== 'undefined' && navigator.clipboard?.writeText) {
        try {
          await navigator.clipboard.writeText(text);
          state.supportSummaryCopied = true;
        } catch {}
      }
      state.message = state.supportSummaryCopied
        ? 'Обезличенная JSON-сводка скопирована в буфер обмена.'
        : 'Обезличенная JSON-сводка сформирована ниже — её можно скопировать вручную.';
    } catch (error) {
      if (session !== state.token) return;
      state.message = error.message || 'Не удалось собрать обезличенную сводку';
    } finally {
      if (session === state.token) {
        state.supportSummaryLoading = false;
        render();
      }
    }
  }

  function bindControls() {
    document.querySelectorAll('[data-quick-add]').forEach((btn) => {
      btn.addEventListener('click', (event) => {
        event.stopPropagation();
        handleQuickAdd(btn.dataset.quickAdd || '');
      });
    });
    document.querySelectorAll('[data-history-restore]').forEach((btn) => {
      btn.addEventListener('click', () => void restoreConfigHistory(btn.dataset.historyRestore || ''));
    });
    document.querySelectorAll('[data-device-edit]').forEach((btn) => {
      btn.addEventListener('click', (event) => {
        event.preventDefault();
        event.stopPropagation();
        const ip = btn.dataset.deviceEdit || '';
        const mac = btn.dataset.deviceMac || '';
        const found = (state.leases || []).find((d) => (mac && d.mac === mac) || (ip && d.ip === ip)) || { ip, mac };
        openDeviceEditor(found);
      });
    });
    document.querySelectorAll('[data-device-icon]').forEach((btn) => {
      btn.addEventListener('click', () => {
        state.deviceEditIcon = btn.dataset.deviceIcon || 'device';
        render();
      });
    });
    document.querySelector('#deviceEditName')?.addEventListener('input', (e) => { state.deviceEditName = e.target.value; });
    document.querySelector('#deviceEditIp')?.addEventListener('input', (e) => { state.deviceEditIp = e.target.value; });
    document.querySelector('#deviceEditMac')?.addEventListener('input', (e) => { state.deviceEditMac = e.target.value; });
    document.querySelector('#deviceEditNote')?.addEventListener('input', (e) => { state.deviceEditNote = e.target.value; });
    document.querySelectorAll('[data-dns-speed-apply]').forEach((btn) => {
      btn.addEventListener('click', () => applyDnsSpeedResult(btn.dataset.dnsSpeedApply || ''));
    });
    const markWarpDirty = (key) => {
      if (!state.warpDirtyFields || typeof state.warpDirtyFields !== 'object') state.warpDirtyFields = {};
      state.warpDirtyFields[key] = true;
    };
    document.querySelector('#warpDialerProxy')?.addEventListener('change', (e) => {
      state.warpDialerProxy = e.target.value;
      markWarpDirty('dialerProxy');
      render();
    });
    document.querySelector('#warpEndpoint')?.addEventListener('input', (e) => { state.warpEndpoint = e.target.value; markWarpDirty('endpoint'); });
    document.querySelector('#warpMtu')?.addEventListener('input', (e) => { state.warpMtu = e.target.value; markWarpDirty('mtu'); });
    document.querySelector('#warpPrivateKey')?.addEventListener('input', (e) => { state.warpPrivateKey = e.target.value; markWarpDirty('privateKey'); });
    document.querySelector('#warpPeerPublicKey')?.addEventListener('input', (e) => { state.warpPeerPublicKey = e.target.value; markWarpDirty('peerPublicKey'); });
    document.querySelector('#warpAddressV4')?.addEventListener('input', (e) => { state.warpAddressV4 = e.target.value; markWarpDirty('addressV4'); });
    document.querySelector('#warpAddressV6')?.addEventListener('input', (e) => { state.warpAddressV6 = e.target.value; markWarpDirty('addressV6'); });
    document.querySelector('#warpReserved')?.addEventListener('input', (e) => { state.warpReserved = e.target.value; markWarpDirty('reserved'); });

    document.querySelectorAll('[data-doctor-fix]').forEach((btn) => {
      btn.addEventListener('click', () => void executeDoctorFix(btn.dataset.doctorFix || ''));
    });

    const refreshRuleLogicPreview = () => {
      const box = document.querySelector('.route-logic-preview');
      if (!box) return;
      const outboundTargetOptions = (routeTargetOptions() || [])
        .filter((option) => String(option.value || '').startsWith('outbound:'))
        .map((option) => ({ tag: String(option.value).replace(/^outbound:/, ''), label: option.label }));
      box.outerHTML = ruleLogicPreviewMarkup({ state, routeKinds, outboundTargetOptions, escapeHtml });
    };
    document.querySelector('#routeValue')?.addEventListener('input', (e) => {
      state.routeValue = e.target.value;
      refreshRuleLogicPreview();
    });
    document.querySelector('#routeOutbound')?.addEventListener('change', (e) => {
      state.routeOutbound = e.target.value;
      refreshRuleLogicPreview();
    });
    document.querySelector('#routeBalancer')?.addEventListener('change', (e) => {
      state.routeBalancer = e.target.value;
      refreshRuleLogicPreview();
    });
  }

  return {
    toggleUiMode,
    toggleQuickAddMenu,
    handleQuickAdd,
    openConfigHistory,
    closeConfigHistory,
    refreshConfigHistory,
    restoreConfigHistory,
    openDeviceEditor,
    closeDeviceEditor,
    saveDeviceRegistryEntry,
    deleteDeviceRegistryEntry,
    runDnsSpeedTest,
    applyDnsSpeedResult,
    refreshWarpStatus,
    registerWarp,
    saveWarpConfig,
    applyWarpOutboundDraft,
    deleteWarp,
    runDoctor,
    executeDoctorFix,
    copySupportSummary,
    bindControls,
  };
}
