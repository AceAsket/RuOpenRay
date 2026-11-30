export function buildAWGClientConfig(server, peer, privateKey) {
  const host = String(server?.publicHost || '').trim();
  if (!host) throw new Error('Укажите публичный домен или WAN IP AWG-сервера.');
  if (!server?.publicKey) throw new Error('Сначала создайте ключи AWG-сервера.');
  if (!privateKey) throw new Error('Приватный ключ клиента не хранится на сервере. Нажмите «Создать ключ клиента» ещё раз.');
  const address = String(peer?.allowedIps || '').split(',')[0].trim();
  if (!address) throw new Error('Укажите адрес клиента в поле «Адреса клиента».');
  const endpointHost = host.includes(':') && !host.startsWith('[') ? `[${host}]` : host;
  const lines = [
    '[Interface]',
    `PrivateKey = ${privateKey}`,
    `Address = ${address}`,
    `MTU = ${Number(server.mtu || 1420)}`
  ];
  if (String(peer.clientDns || '').trim()) lines.push(`DNS = ${String(peer.clientDns).trim()}`);
  const advancedOrder = ['Jc', 'Jmin', 'Jmax', 'S1', 'S2', 'S3', 'S4', 'H1', 'H2', 'H3', 'H4', 'I1', 'I2', 'I3', 'I4', 'I5'];
  advancedOrder.forEach((key) => {
    const value = server.advanced?.[key];
    if (value !== undefined && value !== null && String(value).trim() !== '') lines.push(`${key} = ${String(value).trim()}`);
  });
  lines.push('', '[Peer]', `PublicKey = ${String(server.publicKey).trim()}`);
  if (String(peer.presharedKey || '').trim()) lines.push(`PresharedKey = ${String(peer.presharedKey).trim()}`);
  lines.push(
    `AllowedIPs = ${String(peer.clientAllowedIps || '0.0.0.0/0').trim()}`,
    `Endpoint = ${endpointHost}:${Number(server.listenPort || 51820)}`,
    `PersistentKeepalive = ${Number(peer.persistentKeepalive || 25)}`,
    ''
  );
  return lines.join('\n');
}

export function applyServerModeAccessPreset(target, preset) {
  if (!target || typeof target !== 'object') return target;
  const mode = ['internet', 'limited', 'full'].includes(preset) ? preset : 'internet';
  target.allowLan = mode === 'full';
  if (mode === 'internet') {
    target.lanAllowedIps = '';
    target.lanAllowedPorts = '';
    target.lanProtocol = 'any';
    target.allowRouter = false;
    target.allowDns = false;
  }
  if (mode === 'full') {
    target.lanAllowedIps = '';
    target.lanAllowedPorts = '';
    target.lanProtocol = 'any';
    target.allowRouter = false;
  }
  return target;
}

export function createServerModeActions({ state, request, render }) {
  let initialLoad = null;

  function ensureServerModeLoaded() {
    if (state.serverMode) return Promise.resolve(state.serverMode);
    if (!initialLoad) {
      initialLoad = refreshServerMode({ silent: true }).finally(() => {
        initialLoad = null;
        if (state.tab === 'serverMode') render();
      });
    }
    return initialLoad;
  }
  function syncServerMode(result) {
    if (!result || typeof result !== 'object') return;
    state.serverMode = result;
    if (result.config) {
      state.serverModeDraft = JSON.parse(JSON.stringify(result.config));
      state.serverModeAccessModes = {};
    }
    if (result.preflight) state.serverModePreflight = result.preflight;
  }

  async function refreshServerMode({ silent = false } = {}) {
    state.serverModeLoadError = '';
    if (!silent) {
      state.busyAction = 'refreshServerMode';
      render();
    }
    try {
      const result = await request('/api/server-mode');
      syncServerMode(result);
      if (!silent) state.message = 'Серверный режим обновлен';
      return result;
    } catch (error) {
      state.serverModeLoadError = error.message;
      throw error;
    } finally {
      if (!silent && state.busyAction === 'refreshServerMode') {
        state.busyAction = '';
        render();
      }
    }
  }

  function ensureDraft() {
    if (!state.serverModeDraft) {
      state.serverModeDraft = JSON.parse(JSON.stringify(state.serverMode?.config || { version: 1, enabled: false, monitorClients: true, xray: [], awg: [] }));
    }
    if (typeof state.serverModeDraft.monitorClients !== 'boolean') state.serverModeDraft.monitorClients = true;
    state.serverModeDraft.xray = Array.isArray(state.serverModeDraft.xray) ? state.serverModeDraft.xray : [];
    state.serverModeDraft.awg = Array.isArray(state.serverModeDraft.awg) ? state.serverModeDraft.awg : [];
    state.serverModeDraft.awg.forEach((server) => {
      server.advanced = server.advanced && typeof server.advanced === 'object' ? server.advanced : {};
      server.peers = Array.isArray(server.peers) ? server.peers : [];
    });
    return state.serverModeDraft;
  }

  function resetServerModePreviews() {
    state.serverModePreview = null;
    state.serverModePreflight = { dirty: true };
    state.serverModeFirewallPreview = null;
    state.serverModeClientExport = null;
  }

  function setServerModeEnabled(enabled) {
    ensureDraft().enabled = Boolean(enabled);
    resetServerModePreviews();
    render();
  }

  async function addServerModeXrayInbound() {
    const draft = ensureDraft();
    const id = `public-${Date.now().toString(36)}`;
    const client = await request('/api/server-mode/client', {
      method: 'POST',
      body: JSON.stringify({ inboundId: id, name: 'Личный клиент', egressTag: 'direct' })
    });
    if (!client?.ok || !client.client) {
      throw new Error(client?.error || 'Не удалось создать клиента для Xray-входа');
    }
    draft.enabled = true;
    draft.xray.push({
      id,
      name: 'Вход Reality',
      enabled: true,
      listen: '0.0.0.0',
      publicHost: '',
      port: 443,
      protocol: 'vless',
      network: 'tcp',
      security: 'reality',
      reality: {
        dest: 'www.microsoft.com:443',
        serverNames: ['www.microsoft.com'],
        privateKey: '',
        publicKey: '',
        shortIds: ['']
      },
      clients: [client.client],
      sniffing: true,
      openFirewall: false
    });
    state.serverModeAccessModes = {};
    resetServerModePreviews();
    render();
  }

  async function addServerModeClient(button) {
    const index = Number(button?.dataset?.serverModeInbound || 0);
    const draft = ensureDraft();
    const inbound = draft.xray[index];
    if (!inbound) return;
    const result = await request('/api/server-mode/client', {
      method: 'POST',
      body: JSON.stringify({ inboundId: inbound.id || `xray-${index + 1}`, name: 'Новый клиент', egressTag: 'direct' })
    });
    if (!result?.ok || !result.client) {
      throw new Error(result?.error || 'Не удалось создать клиента');
    }
    inbound.clients = Array.isArray(inbound.clients) ? inbound.clients : [];
    inbound.clients.push(result.client);
    state.serverModeAccessModes = {};
    resetServerModePreviews();
    render();
  }

  function addServerModeAWGServer() {
    const draft = ensureDraft();
    const id = `awg-${Date.now().toString(36)}`;
    draft.enabled = true;
    draft.awg.push({
      id,
      name: 'Вход AmneziaWG',
      enabled: false,
      interface: 'awg-server0',
      listenPort: 51820,
      addressCidr: '10.70.0.1/24',
      publicHost: '',
      privateKey: '',
      publicKey: '',
      mtu: 1420,
      egressTag: 'direct',
      allowLan: false,
      openFirewall: false,
      peers: [],
      advanced: createDefaultAWGAdvanced()
    });
    state.serverModeAccessModes = {};
    resetServerModePreviews();
    render();
  }

  function nextAvailableAWGPeerIP(server) {
    const cidr = String(server?.addressCidr || '10.70.0.1/24').trim();
    const match = cidr.match(/^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})(?:\/(\d{1,2}))?$/);
    const prefix = match ? `${match[1]}.${match[2]}.${match[3]}` : '10.70.0';
    const serverHost = match ? Number(match[4]) : 1;
    const used = new Set([serverHost]);
    for (const peer of Array.isArray(server?.peers) ? server.peers : []) {
      for (const part of String(peer?.allowedIps || '').split(',')) {
        const ipMatch = part.trim().match(/^(\d{1,3}\.\d{1,3}\.\d{1,3})\.(\d{1,3})(?:\/32)?$/);
        if (ipMatch && ipMatch[1] === prefix) used.add(Number(ipMatch[2]));
      }
    }
    for (let host = 2; host <= 254; host += 1) {
      if (!used.has(host)) return `${prefix}.${host}/32`;
    }
    return `${prefix}.${Math.min(254, (server?.peers?.length || 0) + 2)}/32`;
  }

  function addServerModeAWGPeer(button) {
    const index = Number(button?.dataset?.serverModeAwg || 0);
    const draft = ensureDraft();
    const server = draft.awg[index];
    if (!server) return;
    server.peers = Array.isArray(server.peers) ? server.peers : [];
    server.peers.push({
      id: `peer-${Date.now().toString(36)}`,
      name: 'Новый peer',
      publicKey: '',
      allowedIps: nextAvailableAWGPeerIP(server),
      presharedKey: '',
      clientAllowedIps: '0.0.0.0/0',
      clientDns: '1.1.1.1',
      persistentKeepalive: 25,
      allowLan: false,
      allowRouter: false,
      allowDns: false,
      lanAllowedIps: '',
      lanAllowedPorts: '',
      lanProtocol: 'any',
      enabled: true
    });
    state.serverModeAccessModes = {};
    resetServerModePreviews();
    render();
  }

  function createDefaultAWGAdvanced() {
    const randomHeader = () => {
      const values = new Uint32Array(1);
      globalThis.crypto?.getRandomValues?.(values);
      return 100000000 + (Number(values[0] || Date.now()) % 1900000000);
    };
    return {
      Jc: 4,
      Jmin: 40,
      Jmax: 70,
      S1: 1,
      S2: 2,
      H1: randomHeader(),
      H2: randomHeader(),
      H3: randomHeader(),
      H4: randomHeader()
    };
  }

  function awgClientKeyId(server, peer) {
    return `${server?.id || 'server'}:${peer?.id || 'peer'}`;
  }

  async function generateServerModeAWGServerKey(button) {
    const serverIndex = Number(button?.dataset?.serverModeAwg || 0);
    const server = ensureDraft().awg[serverIndex];
    if (!server) return;
    const result = await request('/api/server-mode/awg/keypair', { method: 'POST' });
    if (!result?.ok || !result.privateKey || !result.publicKey) throw new Error(result?.error || 'Не удалось создать ключи AWG-сервера');
    server.privateKey = result.privateKey;
    server.publicKey = result.publicKey;
    state.message = 'Ключи AWG-сервера созданы';
    resetServerModePreviews();
    render();
  }

  async function generateServerModeAWGPeerKey(button) {
    const serverIndex = Number(button?.dataset?.serverModeAwg || 0);
    const peerIndex = Number(button?.dataset?.serverModePeer || 0);
    const server = ensureDraft().awg[serverIndex];
    const peer = server?.peers?.[peerIndex];
    if (!server || !peer) return;
    const result = await request('/api/server-mode/awg/keypair', { method: 'POST' });
    if (!result?.ok || !result.privateKey || !result.publicKey) throw new Error(result?.error || 'Не удалось создать ключи AWG-клиента');
    peer.publicKey = result.publicKey;
    state.serverModeAWGClientKeys = {
      ...(state.serverModeAWGClientKeys || {}),
      [awgClientKeyId(server, peer)]: result.privateKey
    };
    state.serverModeAWGClientExport = null;
    state.message = 'Ключ клиента создан. Скачайте client.conf до обновления страницы.';
    resetServerModePreviews();
    render();
  }

  function buildServerModeAWGClientConfig(server, peer, privateKey) {
    return buildAWGClientConfig(server, peer, privateKey);
  }

  async function exportServerModeAWGPeer(button) {
    const serverIndex = Number(button?.dataset?.serverModeAwg || 0);
    const peerIndex = Number(button?.dataset?.serverModePeer || 0);
    const server = ensureDraft().awg[serverIndex];
    const peer = server?.peers?.[peerIndex];
    if (!server || !peer) return;
    const privateKey = state.serverModeAWGClientKeys?.[awgClientKeyId(server, peer)] || '';
    const text = buildServerModeAWGClientConfig(server, peer, privateKey);
    const safeName = String(peer.name || peer.id || 'awg-client').toLowerCase().replace(/[^a-z0-9_-]+/g, '-').replace(/^-+|-+$/g, '') || 'awg-client';
    state.serverModeAWGClientExport = { text, filename: `${safeName}.conf`, serverName: server.name, peerName: peer.name };
    try {
      await navigator.clipboard.writeText(text);
      state.message = 'client.conf скопирован. Приватный ключ не сохранён на сервере.';
    } catch (_) {
      state.message = 'client.conf готов. Приватный ключ не сохранён на сервере.';
    }
    render();
  }

  function downloadServerModeAWGClientExport() {
    const payload = state.serverModeAWGClientExport;
    if (!payload?.text) return;
    const blob = new Blob([payload.text], { type: 'text/plain;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const link = document.createElement('a');
    link.href = url;
    link.download = payload.filename || 'awg-client.conf';
    document.body.appendChild(link);
    link.click();
    link.remove();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
    state.message = 'client.conf скачан';
    render();
  }

  async function generateServerModeRealityKey(button) {
    const index = Number(button?.dataset?.serverModeInbound || 0);
    const draft = ensureDraft();
    const inbound = draft.xray[index];
    if (!inbound) return;
    const result = await request('/api/server-mode/reality-key', { method: 'POST' });
    if (!result?.ok || !result.privateKey) throw new Error(result?.error || result?.stderr || 'Не удалось сгенерировать ключ Reality');
    inbound.reality = inbound.reality || {};
    inbound.reality.privateKey = result.privateKey;
    inbound.reality.publicKey = result.publicKey || inbound.reality.publicKey || '';
    state.message = result.publicKey ? `Reality publicKey: ${result.publicKey}` : 'Reality privateKey обновлен';
    resetServerModePreviews();
    render();
  }

  async function exportServerModeClient(button) {
    const inboundIndex = Number(button?.dataset?.serverModeInbound || 0);
    const clientIndex = Number(button?.dataset?.serverModeClient || 0);
    const draft = ensureDraft();
    const inbound = draft.xray[inboundIndex];
    const client = inbound?.clients?.[clientIndex];
    if (!inbound || !client) return;
    let host = String(inbound.publicHost || '').trim();
    if (!host) {
      const entered = window.prompt('Публичный домен или WAN IP для клиента', window.location.hostname || '');
      if (entered === null) return;
      host = String(entered || '').trim();
      if (host) inbound.publicHost = host;
    }
    const result = await request('/api/server-mode/client/export', {
      method: 'POST',
      body: JSON.stringify({ config: draft, inboundId: inbound.id, clientId: client.id, host })
    });
    state.serverModeClientExport = result;
    if (result?.uri) {
      try {
        await navigator.clipboard.writeText(result.uri);
        state.message = 'VLESS ссылка клиента скопирована';
      } catch (_) {
        state.message = 'VLESS ссылка клиента готова';
      }
    } else {
      state.message = result?.error || 'Не удалось собрать ссылку клиента';
    }
    render();
  }

  function downloadServerModeClientExport() {
    const payload = state.serverModeClientExport?.outbound;
    if (!payload) return;
    const filename = state.serverModeClientExport?.filename || 'ruopenray-client.json';
    const blob = new Blob([JSON.stringify(payload, null, 2)], { type: 'application/json;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const link = document.createElement('a');
    link.href = url;
    link.download = filename;
    document.body.appendChild(link);
    link.click();
    link.remove();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
    state.message = 'JSON клиента скачан';
    render();
  }

  async function saveServerMode() {
    const result = await request('/api/server-mode', {
      method: 'POST',
      body: JSON.stringify({ config: ensureDraft() })
    });
    syncServerMode(result);
    state.message = result?.ok === false ? (result.error || 'Серверный режим не сохранен') : 'Серверный режим сохранен';
    render();
  }

  async function previewServerMode() {
    const result = await request('/api/server-mode/preview', {
      method: 'POST',
      body: JSON.stringify({ config: ensureDraft() })
    });
    state.serverModePreview = result;
    state.serverModePreflight = result.preflight || null;
    state.message = result.ok ? 'Preview server-mode прошел проверку' : 'Preview server-mode требует внимания';
    render();
  }

  async function previewServerModeFirewall() {
    const result = await request('/api/server-mode/firewall/preview', {
      method: 'POST',
      body: JSON.stringify({ config: ensureDraft() })
    });
    state.serverModeFirewallPreview = result;
    state.message = result.ok ? 'WAN firewall готов к применению' : (result.error || 'WAN firewall требует внимания');
    render();
  }

  async function applyServerModeFirewall() {
    const result = await request('/api/server-mode/firewall/apply', {
      method: 'POST',
      body: JSON.stringify({ config: ensureDraft(), confirm: true })
    });
    state.serverModeFirewallPreview = result;
    if (state.serverMode && result.status) state.serverMode.firewall = result.status;
    state.message = result.ok ? 'WAN-порты server-mode открыты' : (result.error || 'WAN firewall не применен');
    render();
  }

  async function disableServerModeFirewall() {
    const result = await request('/api/server-mode/firewall/disable', { method: 'POST' });
    state.serverModeFirewallPreview = result;
    if (state.serverMode && result.status) state.serverMode.firewall = result.status;
    state.message = result.ok ? 'WAN-порты server-mode закрыты' : (result.error || 'WAN firewall не отключен');
    render();
  }

  async function applyServerModeAWGRuntime() {
    const result = await request('/api/server-mode/awg/apply', {
      method: 'POST',
      body: JSON.stringify({ config: ensureDraft(), confirm: true })
    });
    if (state.serverMode && result.status) state.serverMode.awgRuntime = result.status;
    if (result.plan) {
      if (!state.serverMode) state.serverMode = {};
      state.serverMode.awgPlan = result.plan;
    }
    state.message = result.ok
      ? 'Серверные интерфейсы AmneziaWG запущены'
      : (result.error || 'AmneziaWG runtime не запущен');
    render();
  }

  async function disableServerModeAWGRuntime() {
    const result = await request('/api/server-mode/awg/disable', { method: 'POST' });
    if (state.serverMode && result.status) state.serverMode.awgRuntime = result.status;
    state.message = result.ok
      ? 'AmneziaWG runtime остановлен'
      : (result.error || 'AmneziaWG runtime не остановлен');
    render();
  }

  async function applyServerMode() {
    const result = await request('/api/server-mode/apply', {
      method: 'POST',
      body: JSON.stringify({ config: ensureDraft(), restart: false })
    });
    state.serverModePreview = result;
    if (result.config) state.serverModeDraft = JSON.parse(JSON.stringify(result.config));
    if (result.preflight) state.serverModePreflight = result.preflight;
    state.message = result.ok
      ? 'Server-mode записан в Xray config. Xray не перезапускался.'
      : (result.error || 'Server-mode не применен');
    render();
  }

  function deleteServerModeInbound(button) {
    const index = Number(button?.dataset?.serverModeInbound || 0);
    const draft = ensureDraft();
    draft.xray.splice(index, 1);
    state.serverModeAccessModes = {};
    resetServerModePreviews();
    render();
  }

  function deleteServerModeClient(button) {
    const inboundIndex = Number(button?.dataset?.serverModeInbound || 0);
    const clientIndex = Number(button?.dataset?.serverModeClient || 0);
    const draft = ensureDraft();
    const inbound = draft.xray[inboundIndex];
    if (!inbound || !Array.isArray(inbound.clients)) return;
    inbound.clients.splice(clientIndex, 1);
    state.serverModeAccessModes = {};
    resetServerModePreviews();
    render();
  }

  function deleteServerModeAWGServer(button) {
    const index = Number(button?.dataset?.serverModeAwg || 0);
    const draft = ensureDraft();
    const server = draft.awg[index];
    if (server && state.serverModeAWGClientKeys) {
      (server.peers || []).forEach((peer) => delete state.serverModeAWGClientKeys[awgClientKeyId(server, peer)]);
    }
    draft.awg.splice(index, 1);
    state.serverModeAccessModes = {};
    state.serverModeAWGClientExport = null;
    resetServerModePreviews();
    render();
  }

  function deleteServerModeAWGPeer(button) {
    const serverIndex = Number(button?.dataset?.serverModeAwg || 0);
    const peerIndex = Number(button?.dataset?.serverModePeer || 0);
    const draft = ensureDraft();
    const server = draft.awg[serverIndex];
    if (!server || !Array.isArray(server.peers)) return;
    const peer = server.peers[peerIndex];
    const keyId = awgClientKeyId(server, peer);
    server.peers.splice(peerIndex, 1);
    state.serverModeAccessModes = {};
    if (state.serverModeAWGClientKeys) delete state.serverModeAWGClientKeys[keyId];
    state.serverModeAWGClientExport = null;
    resetServerModePreviews();
    render();
  }

  const forbiddenPathKeys = new Set(['__proto__', 'constructor', 'prototype']);

  function updateServerModeField(input) {
    const draft = ensureDraft();
    const path = String(input?.dataset?.serverModeField || '').split('.').filter(Boolean);
    if (!path.length || path.some((part) => forbiddenPathKeys.has(part))) return;
    let target = draft;
    for (let i = 0; i < path.length - 1; i += 1) {
      const part = path[i];
      target = Array.isArray(target) ? target[Number(part)] : (Object.prototype.hasOwnProperty.call(target, part) ? target[part] : undefined);
      if (!target || typeof target !== 'object') return;
    }
    const key = path[path.length - 1];
    let value = input.type === 'checkbox' ? input.checked : input.value;
    if (input.dataset.serverModeNumber === '1') {
      const parsed = Number(value);
      value = Number.isFinite(parsed) ? parsed : 0;
    }
    if (input.dataset.serverModeList === '1') {
      value = String(value || '').split(',').map((item) => item.trim()).filter(Boolean);
    }
    target[key] = value;
    resetServerModePreviews();
  }

  function setServerModeAccessMode(select) {
    const draft = ensureDraft();
    const base = String(select?.dataset?.serverModeAccessBase || '');
    const path = base.split('.').filter(Boolean);
    if (!path.length || path.some((part) => forbiddenPathKeys.has(part))) return;
    let target = draft;
    for (const part of path) {
      target = Array.isArray(target) ? target[Number(part)] : (Object.prototype.hasOwnProperty.call(target, part) ? target[part] : undefined);
      if (!target || typeof target !== 'object') return;
    }
    const preset = String(select?.value || 'internet');
    applyServerModeAccessPreset(target, preset);
    state.serverModeAccessModes = {
      ...(state.serverModeAccessModes || {}),
      [base]: preset
    };
    resetServerModePreviews();
    render();
  }

  return {
    ensureServerModeLoaded,
    refreshServerMode,
    syncServerMode,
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
  };
}
