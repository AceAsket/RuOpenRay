import { isBlockOutbound } from './outbound-tags.js';
import { firewallMapHooks, firewallMapScenarios, firewallMapSelection, firewallMapBases, firewallMapRuleEffects, firewallMapRuleText, firewallMapCounter, firewallMapVmapTargetLabels } from './firewall-map-model.js';
import { proxyDisplayName } from './proxy-label.js';

const countLabel = (count, forms) => {
  const tail = count % 100;
  const index = tail >= 11 && tail <= 14 ? 2 : count % 10 === 1 ? 0 : count % 10 >= 2 && count % 10 <= 4 ? 1 : 2;
  return `${count} ${forms[index]}`;
};
const chainCount = (count) => countLabel(count, ['цепочка', 'цепочки', 'цепочек']);
const ruleCount = (count) => countLabel(count, ['правило', 'правила', 'правил']);

export function firewallMapPanel(state, escapeHtml) {
  const e = (value) => escapeHtml(String(value ?? ''));
  const snapshot = state.firewallMap;
  const heading = `<div class="panel-title"><div><h2>Карта firewall <span class="fm-preview-badge">Пробная версия</span></h2><span>Действующие цепочки и переходы nftables</span></div>
    <button type="button" class="btn secondary ${state.firewallMapLoading ? 'is-busy' : ''}" data-firewall-map-refresh ${state.firewallMapLoading ? 'disabled' : ''}>${state.firewallMapLoading ? 'Загружаю…' : 'Обновить карту'}</button></div>`;
  const error = state.firewallMapError ? `<div class="settings-warning compact" role="alert"><strong>Не удалось обновить карту</strong><span>${e(state.firewallMapError)}${snapshot?.ok ? ' Показан предыдущий снимок.' : ''}</span></div>` : '';
  if (!snapshot?.ok) return `<section class="panel firewall-map-panel">${heading}${error}<p class="muted" role="status">${state.firewallMapLoading ? 'Читаю цепочки, правила и счётчики с роутера…' : 'Загрузите снимок действующих правил кнопкой «Обновить карту».'}</p></section>`;
  const { family, hook, chains, bases, selected, scenario } = firewallMapSelection(state);
  const all = family === 'all' || state.firewallMapView === 'chains';
  const captured = new Date(snapshot.capturedAt);
  const time = Number.isNaN(captured.getTime()) ? '—' : captured.toLocaleTimeString('ru-RU');
  const choice = (attr, value, label, active) => `<button type="button" class="${active ? 'active' : ''}" ${attr}="${e(value)}" aria-pressed="${active}">${label}</button>`;
  return `<section class="panel firewall-map-panel">${heading}${error}
    <div class="fm-toolbar">
      <div class="segmented" aria-label="Представление карты">${choice('data-firewall-map-view', 'topology', 'Схема', !all)}${choice('data-firewall-map-view', 'chains', 'Все цепочки', all)}</div>
      <div class="segmented" aria-label="Семейство пакетов">${[['ip','IPv4'],['ip6','IPv6'],['all','Все семейства']].map(([key,label]) => choice('data-firewall-map-family',key,label,family===key)).join('')}</div>
      ${all ? '' : `<label class="fm-scenario"><span>Схема прохождения</span><select id="firewallMapScenario" aria-label="Схема прохождения">${Object.entries(firewallMapScenarios).map(([key,item])=>`<option value="${key}" ${scenario===item?'selected':''}>${item.label}</option>`).join('')}</select></label>`}
      <span class="fm-snapshot-time">Снимок ${e(time)} · ${countLabel(Number(snapshot.tables) || 0, ['таблица', 'таблицы', 'таблиц'])} · ${chainCount(snapshot.chains.length)} · ${ruleCount(Number(snapshot.ruleCount) || 0)}</span>
    </div>
    <p class="fm-explanation">Подсветка показывает схему выбранного сценария, а не трассу конкретного пакета. Условия правил, NAT, метки и policy routing могут изменить или завершить его путь.</p>
    ${snapshot.flowtables ? '<p class="fm-counter-note">В ruleset есть flowtable: ускоренный трафик может проходить мимо счётчиков показанных правил.</p>' : ''}
    ${all ? '' : `${firewallMapSimulator(state, chains, e)}
      ${firewallMapDiagram(state, chains, hook, scenario, e)}
      ${firewallMapStageSpotlight(state, chains, hook, e)}
      ${firewallMapWalkthrough(state, chains, scenario, e)}
      <div class="fm-hook-buttons" role="group" aria-label="Этапы Netfilter">${firewallMapHooks.map(([key,label])=>`<button type="button" class="btn secondary compact ${key===hook?'fm-hook-selected':''}" data-firewall-map-hook="${key}" aria-pressed="${key===hook}">${label} <small>${firewallMapBases(chains,key).length}</small></button>`).join('')}</div>`}
    <div class="fm-inspector-grid" id="firewallMapInspector">
      <section class="fm-chain-browser" aria-label="Цепочки nftables">
        ${firewallMapChainBrowser(state, chains, bases, selected, hook, all, e)}
      </section>
      ${firewallMapChainDetail(state, selected, e)}
    </div>
    <p class="fm-counter-note">Снимок только для чтения. Содержимое именованных наборов не загружается. Счётчики цепочек inet общие для IPv4 и IPv6; отсутствие счётчика обозначено «—».</p>
  </section>`;
}

function firewallMapHookEngines(allChains, hook) {
  const byId = new Map(allChains.map((c) => [c.id, c]));
  const bases = firewallMapBases(allChains, hook);
  const visited = new Set();
  const stack = [...bases];
  const active = { xray: false, b4: false, awg: false };
  while (stack.length) {
    const chain = stack.pop();
    if (!chain || visited.has(chain.id)) continue;
    visited.add(chain.id);
    const tbl = String(chain.table || '');
    const name = String(chain.name || '');
    if (/(?:^|_)b4(?:_|$)|b4_tp/i.test(tbl) || /(?:^|_)b4(?:_|$)/i.test(name)) active.b4 = true;
    if (/awg|amnezia/i.test(tbl) || /awg|amnezia/i.test(name)) active.awg = true;
    for (const rule of Array.isArray(chain.rules) ? chain.rules : []) {
      const exprs = Array.isArray(rule.expr) ? rule.expr : [];
      for (const expr of exprs) {
        if (!expr || typeof expr !== 'object') continue;
        if ('tproxy' in expr && tbl === 'ruopenray') active.xray = true;
        if ('redirect' in expr && tbl === 'ruopenray') {
          const port = Number(expr.redirect?.port);
          if (port !== 53 && port !== 10536) active.xray = true;
        }
        if ('queue' in expr && firewallMapIsB4Owned(chain, rule)) active.b4 = true;
      }
      if (!active.awg && exprs.length) {
        const raw = JSON.stringify(exprs);
        if (raw.includes('1375731712') || /"awg|ruopenray-awg/i.test(raw)) active.awg = true;
      }
      for (const target of Array.isArray(rule.targets) ? rule.targets : []) {
        if (target?.id && byId.has(target.id) && !visited.has(target.id)) stack.push(byId.get(target.id));
      }
    }
  }
  const planned = {
    prerouting: ['xray', 'awg'],
    postrouting: ['b4', 'awg'],
    forward: [],
    input: [],
    output: []
  }[hook] || [];
  const meta = {
    xray: { label: 'Xray', tip: 'Xray: перехват TPROXY / REDIRECT' },
    b4: { label: 'B4', tip: 'B4: DPI-обход через NFQUEUE' },
    awg: { label: 'AWG', tip: 'AmneziaWG: fwmark 0x52000000 / NAT' }
  };
  const order = ['xray', 'b4', 'awg'];
  return order
    .filter((key) => active[key] || planned.includes(key))
    .map((key) => ({ key, ...meta[key], active: active[key] }));
}

function firewallMapForeignInterceptors(allChains) {
  const byId = new Map(allChains.map((c) => [c.id, c]));
  const bases = firewallMapBases(allChains, 'prerouting');
  let ruopenrayPriority = null;
  for (const base of bases) {
    if (String(base?.table || '') === 'ruopenray') {
      const p = typeof base.priority === 'number' ? base.priority : null;
      if (p !== null && (ruopenrayPriority === null || p < ruopenrayPriority)) ruopenrayPriority = p;
    }
  }
  const tables = new Map();
  for (const base of bases) {
    const basePriority = typeof base?.priority === 'number' ? base.priority : null;
    const visited = new Set();
    const stack = [base];
    while (stack.length) {
      const chain = stack.pop();
      if (!chain || visited.has(chain.id)) continue;
      visited.add(chain.id);
      const tbl = String(chain.table || '');
      for (const rule of Array.isArray(chain.rules) ? chain.rules : []) {
        const exprs = Array.isArray(rule.expr) ? rule.expr : [];
        if (tbl && tbl !== 'ruopenray') {
          let intercepts = false;
          for (const expr of exprs) {
            if (!expr || typeof expr !== 'object') continue;
            if ('tproxy' in expr) intercepts = true;
            if ('redirect' in expr) {
              const port = Number(expr.redirect?.port);
              if (port !== 53 && port !== 10536) intercepts = true;
            }
          }
          if (intercepts) {
            const prev = tables.has(tbl) ? tables.get(tbl) : undefined;
            if (prev === undefined || prev === null || (basePriority !== null && basePriority < prev)) {
              tables.set(tbl, basePriority);
            }
          }
        }
        for (const target of Array.isArray(rule.targets) ? rule.targets : []) {
          if (target?.id && byId.has(target.id) && !visited.has(target.id)) stack.push(byId.get(target.id));
        }
      }
    }
  }
  const all = [...tables.keys()];
  const earlierOrEqual = all.filter((tbl) => {
    const p = tables.get(tbl);
    return p === null || ruopenrayPriority === null || p <= ruopenrayPriority;
  });
  return { all, earlierOrEqual };
}

function firewallMapHasRuOpenRayKillSwitch(allChains) {
  const byId = new Map(allChains.map((c) => [c.id, c]));
  const bases = firewallMapBases(allChains, 'prerouting');
  const visited = new Set();
  const stack = [...bases];
  while (stack.length) {
    const chain = stack.pop();
    if (!chain || visited.has(chain.id)) continue;
    visited.add(chain.id);
    const tbl = String(chain.table || '');
    for (const rule of Array.isArray(chain.rules) ? chain.rules : []) {
      if (tbl === 'ruopenray') {
        const comment = String(rule.comment || '');
        const exprs = Array.isArray(rule.expr) ? rule.expr : [];
        const raw = exprs.length ? JSON.stringify(exprs) : '';
        if (/kill\s*switch/i.test(comment) || raw.includes('@killswitch4')) return true;
      }
      for (const target of Array.isArray(rule.targets) ? rule.targets : []) {
        if (target?.id && byId.has(target.id) && !visited.has(target.id)) stack.push(byId.get(target.id));
      }
    }
  }
  return false;
}

function parseIPv4Int(ip) {
  const parts = String(ip || '').trim().split('.');
  if (parts.length !== 4) return null;
  let value = 0;
  for (const part of parts) {
    if (!/^\d{1,3}$/.test(part)) return null;
    const n = Number(part);
    if (n < 0 || n > 255) return null;
    value = ((value << 8) | n) >>> 0;
  }
  return value;
}

function ipv4MatchesCidr(ip, entry) {
  const target = parseIPv4Int(ip);
  if (target === null) return false;
  const [net, prefixRaw] = String(entry || '').trim().split('/');
  const base = parseIPv4Int(net);
  if (base === null) return false;
  const prefix = prefixRaw === undefined ? 32 : Number(prefixRaw);
  if (!Number.isInteger(prefix) || prefix < 0 || prefix > 32) return false;
  if (prefix === 0) return true;
  const mask = (0xffffffff << (32 - prefix)) >>> 0;
  return ((target & mask) >>> 0) === ((base & mask) >>> 0);
}

function domainMatchesEntry(domain, entry) {
  const host = String(domain || '').trim().toLowerCase().replace(/\.$/, '');
  const clean = String(entry || '').trim().toLowerCase().replace(/^(domain:|full:|\.+)/, '').replace(/\.$/, '');
  if (!host || !clean) return false;
  return host === clean || host.endsWith(`.${clean}`);
}

function firewallMapKillSwitchNftEnabled(fwStatus, chains) {
  const ksNftPresent = firewallMapHasRuOpenRayKillSwitch(chains);
  if (ksNftPresent) return true;
  if (!fwStatus?.killSwitch) return false;
  const ksDeviceMode = String(fwStatus.killSwitchDeviceMode || 'all');
  const ksDevices = Array.isArray(fwStatus.killSwitchDevices) ? fwStatus.killSwitchDevices : [];
  if (ksDeviceMode === 'selected' && ksDevices.length === 0) return false;
  const ksIps = Array.isArray(fwStatus.killSwitchIps) ? fwStatus.killSwitchIps : [];
  const ksDomains = Array.isArray(fwStatus.killSwitchDomains) ? fwStatus.killSwitchDomains : [];
  const ksDomainMode = String(fwStatus.killSwitchDomainMode || 'dns-block');
  return ksIps.length > 0 || (ksDomains.length > 0 && ksDomainMode === 'nftset');
}

function firewallMapActiveConfig(state) {
  if (typeof state?.appliedConfigText === 'string' && state.appliedConfigText.trim()) {
    try {
      const parsed = JSON.parse(state.appliedConfigText);
      if (parsed && typeof parsed === 'object') return parsed;
    } catch {}
  }
  return state?.config || {};
}

function firewallMapExitSummary(state, chains) {
  const preEngines = firewallMapHookEngines(chains, 'prerouting');
  const postEngines = firewallMapHookEngines(chains, 'postrouting');
  const xrayNftLive = preEngines.some((eng) => eng.key === 'xray' && eng.active);
  const b4NftLive = postEngines.some((eng) => eng.key === 'b4' && eng.active);
  const awgNftLive = [...preEngines, ...postEngines].some((eng) => eng.key === 'awg' && eng.active);

  const xrayRunning = state?.status?.service?.running === true;
  const fwStatus = state?.firewallStatus || {};
  const fwSelectedEmpty = String(fwStatus.deviceMode || 'all') === 'selected' && (!Array.isArray(fwStatus.devices) || fwStatus.devices.length === 0);
  const ksFirewallActive = Boolean(xrayNftLive || fwStatus.active) && firewallMapKillSwitchNftEnabled(fwStatus, chains);
  const fwActive = Boolean(xrayNftLive || fwStatus.active) && (!fwSelectedEmpty || ksFirewallActive);
  const activeCfg = firewallMapActiveConfig(state);
  const outbounds = Array.isArray(activeCfg?.outbounds) ? activeCfg.outbounds : [];
  const proxies = outbounds.filter((o) => o && !['freedom', 'blackhole', 'dns'].includes(String(o.protocol || '').toLowerCase()) && !/^(direct|block|dns|out-amnezia)/i.test(String(o.tag || '')));
  const balancers = Array.isArray(activeCfg?.routing?.balancers) ? activeCfg.routing.balancers : [];
  const rules = Array.isArray(activeCfg?.routing?.rules) ? activeCfg.routing.rules : [];
  const activeTag = proxies.some((p) => p.tag === state?.activeServerTag) ? state.activeServerTag : (proxies[0]?.tag || '');
  const activeName = state?.privacyMode
    ? (proxies.length ? 'Сервер' : '')
    : (activeTag ? proxyDisplayName(activeTag, state?.serverMeta?.[activeTag]) : '');
  const shortName = activeName.length > 22 ? `${activeName.slice(0, 21)}…` : activeName;
  const xrayTitle = balancers.length
    ? `VPN / Xray · ${proxies.length} прокси · ${balancers.length} гр.`
    : (proxies.length ? `VPN / Xray · ${proxies.length} прокси` : 'VPN / Xray');
  const xraySub = xrayRunning && fwActive
    ? `${shortName || 'туннель'} · ${fwSelectedEmpty && ksFirewallActive ? 'только Kill Switch' : ruleCount(rules.length)}`
    : xrayRunning
      ? `${shortName || 'ядро работает'} · ${fwSelectedEmpty ? 'устройства не выбраны' : 'перехват LAN выкл'}`
      : (proxies.length ? `${shortName} · Xray остановлен` : 'прокси не добавлены');
  const xrayState = xrayRunning && fwActive ? (fwSelectedEmpty && ksFirewallActive ? 'standby' : 'live') : xrayRunning ? 'standby' : 'off';

  const b4Status = state?.compatStatus?.b4 || state?.status?.b4 || {};
  const b4Running = Boolean(b4Status.running || b4Status.service?.running || b4Status.api?.engine?.state === 'running');
  const b4Active = Boolean(b4NftLive || b4Status.active || b4Status.directEnabled || b4Status.api?.queueActive);
  const directTitle = b4Active ? 'Прямой WAN + B4 DPI' : 'Прямой WAN (провайдер)';
  const directSub = b4Active
    ? 'direct + direct-b4 (NFQUEUE активен)'
    : b4Running
      ? 'напрямую · B4 запущен (очередь выкл)'
      : 'напрямую через провайдера без VPN';
  const directState = b4Active ? 'b4' : 'live';

  const awg = state?.amneziaStatus || state?.compatStatus?.amnezia || state?.status?.amnezia || {};
  const awgRunning = Boolean(awgNftLive || awg.active || awg.running || awg.runtime?.interfaceRunning || awg.runtime?.connected);
  const awgProfiles = Array.isArray(awg.clientConfig?.profiles?.items) ? awg.clientConfig.profiles.items.length : (awg.clientConfig?.exists ? 1 : 0);
  const awgIface = awg.runtime?.interface || awg.primaryInterface || '';
  const awgTitle = awgIface ? `AmneziaWG (${awgIface})` : 'AmneziaWG (туннель)';
  const awgSub = awgRunning
    ? 'туннель активен · out-amnezia / fwmark'
    : awgProfiles
      ? `${awgProfiles} профиль готов · туннель остановлен`
      : 'не настроен';
  const awgState = awgRunning ? 'live' : awgProfiles ? 'standby' : 'off';

  return {
    xray: { title: xrayTitle, sub: xraySub, state: xrayState },
    direct: { title: directTitle, sub: directSub, state: directState },
    awg: { title: awgTitle, sub: awgSub, state: awgState },
  };
}

function firewallMapDnsLane(state, e) {
  const lanDns = state?.lanDnsStatus || state?.status?.lanDns || {};
  const agHome = lanDns.adguardHome || {};
  const agStatus = state?.adguardStatus || {};
  const adguardActive = Boolean(lanDns.adguardLanActive || agHome.running || agStatus.running);
  const agPort = Number(agHome.port || agStatus.clientRedirect?.port || 10536);
  const clientRedirect = Boolean(agStatus.clientRedirect?.enabled);
  const dnsPath = String(agHome.dnsPath || '');
  const activeCfg = firewallMapActiveConfig(state);
  const xrayDnsServers = Array.isArray(activeCfg?.dns?.servers) ? activeCfg.dns.servers.length : 0;
  const fwDnsIntercept = Boolean(state?.firewallStatus?.active && state?.firewallStatus?.dnsIntercept);
  const filteringOn = Boolean(agStatus.protectionEnabled && agStatus.filteringEnabled);

  const nodes = [{ label: 'LAN-устройства', sub: 'порт :53', tone: 'is-base' }];
  if (adguardActive) {
    if (clientRedirect) {
      nodes.push({ label: 'DNAT firewall', sub: `:53 → :${agPort}`, tone: 'is-ok' });
    } else {
      nodes.push({ label: 'dnsmasq', sub: '127.0.0.1:53', tone: 'is-base' });
    }
    nodes.push({
      label: 'AdGuard Home',
      sub: `:${agPort} · ${agStatus.configured ? (filteringOn ? 'фильтр вкл' : 'фильтр выкл') : 'активен'}`,
      tone: 'is-ok'
    });
    if (dnsPath === 'doh-vpn') {
      nodes.push({ label: 'DoH → Xray (VPN)', sub: 'маршрут по правилам Xray', tone: 'is-vpn' });
    } else if (dnsPath === 'doh-direct') {
      nodes.push({ label: 'DoH напрямую (WAN)', sub: 'HTTPS, не зависит от VPN', tone: 'is-ok' });
    } else {
      nodes.push({ label: 'Upstream AdGuard', sub: 'настроено в AdGuard', tone: 'is-base' });
    }
  } else if (lanDns.mode === 'xray') {
    nodes.push({ label: 'dnsmasq', sub: '127.0.0.1:53', tone: 'is-base' });
    nodes.push({ label: 'Xray DNS', sub: `${xrayDnsServers} серверов`, tone: 'is-vpn' });
    nodes.push({ label: 'DoH / правила Xray', sub: 'маршрутизация доменов', tone: 'is-vpn' });
  } else if (lanDns.mode === 'upstream') {
    nodes.push({ label: 'dnsmasq', sub: '127.0.0.1:53', tone: 'is-base' });
    nodes.push({ label: 'Внешний DNS', sub: lanDns.upstream || 'upstream', tone: 'is-base' });
  } else {
    nodes.push({ label: 'dnsmasq', sub: 'системный OpenWrt', tone: 'is-base' });
    nodes.push({ label: 'WAN DNS', sub: 'провайдер / ОС', tone: 'is-warn' });
  }

  return `<div class="fm-dns-lane" aria-label="Схема прохождения DNS-трафика">
    <div class="fm-dns-lane-label"><strong>DNS-трафик</strong><span>Как идут запросы имён</span></div>
    <div class="fm-dns-flow">
      ${nodes.map((node, i) => `${i > 0 ? '<span class="fm-dns-arrow" aria-hidden="true">→</span>' : ''}<div class="fm-dns-pill ${node.tone}"><strong>${e(node.label)}</strong><small>${e(node.sub)}</small></div>`).join('')}
    </div>
    <div class="fm-dns-lane-meta">
      <span class="fm-dns-intercept ${fwDnsIntercept ? 'is-on' : ''}">${fwDnsIntercept ? '✓ Перехват чужого :53 вкл' : '○ Перехват чужого :53 выкл'}</span>
      <button type="button" class="btn secondary compact" data-tab-jump="dns">Настроить DNS</button>
    </div>
  </div>`;
}

function computeFirewallMapSim(state, chains) {
  const res = state?.firewallMapSimResult;
  if (!res?.ok) return null;
  const leases = Array.isArray(state?.leases) ? state.leases.filter((item) => item?.ip) : [];
  const selectedSource = String(state?.firewallMapSimResultSource ?? state?.firewallMapSimSource ?? '');
  const preEngines = firewallMapHookEngines(chains, 'prerouting');
  const postEngines = firewallMapHookEngines(chains, 'postrouting');
  const xrayNftLive = preEngines.some((eng) => eng.key === 'xray' && eng.active);
  const b4NftLive = postEngines.some((eng) => eng.key === 'b4' && eng.active);
  const awgNftLive = [...preEngines, ...postEngines].some((eng) => eng.key === 'awg' && eng.active);
  const fwStatus = state?.firewallStatus || {};
  const xrayInterceptActive = xrayNftLive || Boolean(fwStatus.active);
  const fwMode = String(fwStatus.routerMode || 'tproxy').toUpperCase();
  const isRedirectMode = fwMode === 'REDIRECT';
  const deviceMode = String(fwStatus.deviceMode || 'all');
  const deviceList = Array.isArray(fwStatus.devices) ? fwStatus.devices : [];
  const selectedModeEmpty = deviceMode === 'selected' && deviceList.length === 0;
  const sourceNotSelected = Boolean(selectedSource && deviceMode === 'selected' && deviceList.length > 0 && !deviceList.includes(selectedSource));
  const sourceInExclude = Boolean(selectedSource && deviceMode === 'exclude' && deviceList.includes(selectedSource));
  const foreignInfo = firewallMapForeignInterceptors(chains);
  const foreignInterceptors = foreignInfo.all;
  const foreignEarlier = foreignInfo.earlierOrEqual;
  const foreignLabel = foreignInterceptors.join(', ');
  const foreignEarlierLabel = foreignEarlier.join(', ');

  // Kill Switch runs BEFORE `selectedModeEmpty` and BEFORE regular `deviceMode === 'selected'`
  // Regular device exclusions also run after the Kill Switch.
  // Only static CIDR/IP entries in `killSwitchIps` are statically populated in `@killswitch4`;
  // domain entries (`nftset`) depend on dnsmasq having resolved and populated `@killswitch4`.
  const ksNftPresent = firewallMapHasRuOpenRayKillSwitch(chains);
  const ksDeviceMode = String(fwStatus.killSwitchDeviceMode || 'all');
  const ksDevices = Array.isArray(fwStatus.killSwitchDevices) ? fwStatus.killSwitchDevices : [];
  const ksSelectedEmpty = ksDeviceMode === 'selected' && ksDevices.length === 0;
  const ksSourceExcluded = ksSelectedEmpty
    || Boolean(selectedSource && ksDeviceMode === 'selected' && !ksDevices.includes(selectedSource))
    || Boolean(selectedSource && ksDeviceMode === 'exclude' && ksDevices.includes(selectedSource));
  const ksIps = Array.isArray(fwStatus.killSwitchIps) ? fwStatus.killSwitchIps : [];
  const ksDomains = Array.isArray(fwStatus.killSwitchDomains) ? fwStatus.killSwitchDomains : [];
  const ksDomainMode = String(fwStatus.killSwitchDomainMode || 'dns-block');
  const ksCanIntercept = xrayInterceptActive && !ksSourceExcluded && firewallMapKillSwitchNftEnabled(fwStatus, chains);
  const targetIp = String(res.ip || (parseIPv4Int(res.target) !== null ? res.target : ''));
  const ksMatchesIp = Boolean(targetIp && ksIps.some((entry) => ipv4MatchesCidr(targetIp, entry)));
  const ksMatchesDomain = Boolean(res.domain && ksDomainMode === 'nftset' && ksDomains.some((entry) => domainMatchesEntry(res.domain, entry)));
  const interceptByKillSwitch = Boolean(ksCanIntercept && (selectedModeEmpty || sourceNotSelected || sourceInExclude) && ksMatchesIp);
  const killSwitchMayIntercept = Boolean(
    ksCanIntercept
    && (selectedModeEmpty || sourceNotSelected || sourceInExclude)
    && !interceptByKillSwitch
    && (
      ksMatchesDomain
      || (ksNftPresent && ksIps.length === 0 && ksDomains.length === 0)
      || (res.domain && !targetIp && ksIps.length > 0)
      || (targetIp && !res.domain && ksDomainMode === 'nftset' && ksDomains.length > 0)
    )
  );
  const sourceExcluded = (selectedModeEmpty || sourceNotSelected || sourceInExclude) && !interceptByKillSwitch;
  const ruOpenRayWouldIntercept = (xrayInterceptActive && !sourceExcluded) || interceptByKillSwitch;
  const foreignShadowsRuOpenRay = ruOpenRayWouldIntercept && foreignEarlier.length > 0;
  const hasLaterForeignTproxy = ruOpenRayWouldIntercept && !foreignShadowsRuOpenRay && foreignInterceptors.length > 0;
  const hasForeignTproxy = !ruOpenRayWouldIntercept && !killSwitchMayIntercept && foreignInterceptors.length > 0;
  const sourceLease = leases.find((item) => item.ip === selectedSource);
  const sourceLabel = selectedSource
    ? (state?.privacyMode
      ? 'Устройство LAN'
      : (sourceLease ? (() => {
        const label = String(sourceLease.customName || sourceLease.name || sourceLease.hostname || '').trim();
        return label && label !== '*' && label !== sourceLease.ip ? `${label} · ${sourceLease.ip}` : sourceLease.ip;
      })() : selectedSource))
    : 'Любое устройство LAN';

  const lanDns = state?.lanDnsStatus || state?.status?.lanDns || {};
  const agPath = lanDns.adguardHome?.dnsPath || '';
  const adguardRunning = Boolean(lanDns.adguardLanActive || state?.status?.adguard?.running || state?.adguardStatus?.running);
  const dnsTitle = res.ip && !res.domain
    ? 'IP напрямую'
    : (adguardRunning
      ? (agPath === 'doh-direct' ? 'AdGuard → DoH напрямую' : agPath === 'doh-vpn' ? 'AdGuard → Xray DNS' : 'AdGuard Home')
      : (lanDns.mode === 'xray' ? 'Xray DNS' : (lanDns.mode === 'upstream' ? 'Внешний DNS' : 'Системный dnsmasq')));
  const dnsSub = res.ip && !res.domain
    ? 'DNS-запрос не требуется'
    : (agPath === 'doh-direct'
      ? 'Фильтрация AdGuard, DoH напрямую'
      : (lanDns.active || adguardRunning ? 'Домен виден маршрутизации' : 'Стандартное разрешение DNS'));

  const interceptOk = ruOpenRayWouldIntercept && !foreignShadowsRuOpenRay;
  const interceptTitle = foreignShadowsRuOpenRay
    ? `Конфликт перехвата (${foreignEarlierLabel})`
    : interceptByKillSwitch
      ? (isRedirectMode ? 'Перехват Kill Switch (REDIRECT: TCP · UDP drop)' : `Перехват Kill Switch (${fwMode})`)
      : killSwitchMayIntercept
        ? (ksMatchesDomain
          ? 'Домен в Kill Switch (nftset · @killswitch4)'
          : (selectedModeEmpty ? 'Список устройств пуст · есть Kill Switch' : 'Вне списка · есть Kill Switch'))
        : !xrayInterceptActive
          ? 'Перехват LAN выключен'
          : (selectedModeEmpty
            ? 'Список выбранных устройств пуст'
            : sourceInExclude ? 'Устройство в исключениях' : sourceNotSelected ? 'Устройство не в списке перехвата' : (isRedirectMode ? 'Перехват активен (REDIRECT · только TCP)' : `Перехват активен (${fwMode})`));
  const interceptSub = foreignShadowsRuOpenRay
    ? `В PREROUTING есть сторонний перехват (${foreignEarlierLabel}) раньше/наравне с RuOpenRay`
    : interceptByKillSwitch
      ? (isRedirectMode
        ? 'Kill Switch в REDIRECT отправляет TCP в Xray, а UDP отбрасывает (UDP guard)'
        : `Kill Switch срабатывает раньше списка устройств и передаёт трафик в Xray${hasLaterForeignTproxy ? ` · ниже есть таблица ${foreignLabel}` : ''}`)
      : killSwitchMayIntercept
        ? (ksMatchesDomain
          ? `Перехват сработает, если dnsmasq добавил IP домена в @killswitch4${isRedirectMode ? ' (в REDIRECT: TCP → Xray, UDP → drop)' : ''}${foreignInterceptors.length ? ` · сторонний перехват: ${foreignLabel}` : ''}`
          : `Цель может попасть в @killswitch4 и уйти в Xray${isRedirectMode ? ' (UDP → drop)' : ''} — прямой выход не гарантирован${foreignInterceptors.length ? ` · сторонний перехват: ${foreignLabel}` : ''}`)
        : hasForeignTproxy
          ? `В PREROUTING найден сторонний перехват (${foreignLabel}) — прямой WAN не гарантирован`
          : !xrayInterceptActive
            ? 'Пакет идёт напрямую в WAN мимо Xray'
            : (selectedModeEmpty
              ? 'Ни одно устройство не выбрано — пакет пойдёт в WAN мимо Xray'
              : sourceExcluded
                ? 'Пакет пойдёт в WAN мимо Xray'
                : isRedirectMode
                  ? `В режиме REDIRECT в Xray идёт только TCP (UDP не перехватывается)${hasLaterForeignTproxy ? ` · ниже есть таблица ${foreignLabel}` : ''}`
                  : `PREROUTING передаёт трафик в Xray${hasLaterForeignTproxy ? ` · ниже в PREROUTING есть ${foreignLabel}` : ''}`);

  const matched = res.matched;
  const rawMatchedBy = Array.isArray(matched?.matchedBy) ? matched.matchedBy : [];
  const prettyCondition = (item) => {
    const s = String(item || '').trim();
    if (/^default\s*\/\s*catch-all$/i.test(s)) return 'Остальной трафик (по умолчанию)';
    if (/^source:/i.test(s)) return state?.privacyMode ? 'Устройство: скрыто' : `Устройство: ${s.slice(7)}`;
    if (/^network:/i.test(s)) return `Протокол: ${s.slice(8).toUpperCase()}`;
    if (/^port:/i.test(s)) return `Порт: ${s.slice(5)}`;
    return s;
  };
  const isCatchAll = rawMatchedBy.some((item) => /^default\s*\/\s*catch-all$/i.test(String(item || '')));
  const ruleName = matched
    ? (isCatchAll ? `Остальной трафик (#${matched.ruleNumber})` : `Правило #${matched.ruleNumber}`)
    : 'Правило по умолчанию';
  const ruleDetail = matched
    ? (rawMatchedBy.length ? rawMatchedBy.slice(0, 2).map(prettyCondition).join(', ') : `Совпадение из ${res.rulesScanned || 0} правил`)
    : `Из ${res.rulesScanned || 0} правил совпадений нет`;

  const dest = String(res.destination || '');
  const rawTag = matched?.balancerTag
    ? matched.balancerTag
    : (matched?.outboundTag || res.fallback || dest.replace(/^(outbound|balancer):/, ''));
  const isBalancer = dest.startsWith('balancer:') || Boolean(matched?.balancerTag);
  const isSystemTag = /^(direct|direct-b4|block|blackhole|out-amnezia)$/i.test(rawTag);
  const tag = rawTag
    ? (state?.privacyMode && !isSystemTag ? (isBalancer ? 'Группа серверов' : 'Сервер') : proxyDisplayName(rawTag, state?.serverMeta?.[rawTag]))
    : '';
  const activeCfg = firewallMapActiveConfig(state);
  const outbounds = Array.isArray(activeCfg?.outbounds) ? activeCfg.outbounds : [];
  const ob = outbounds.find((item) => item?.tag === rawTag);
  const proto = String(ob?.protocol || '').toLowerCase();
  const sockoptMark = Number(ob?.streamSettings?.sockopt?.mark || 0);
  const isAmnezia = /^out-amnezia$/i.test(rawTag)
    || /amnezia|awg/i.test(rawTag)
    || sockoptMark === 0x52000000
    || (awgNftLive && /wg/i.test(rawTag));

  const plannedDestLabel = (isBlockOutbound(ob) || /^(block|blackhole)$/i.test(rawTag))
    ? `блокировку (${tag || 'block'})`
    : isAmnezia
      ? `AmneziaWG (${tag || 'out-amnezia'})`
      : (proto === 'freedom' || /^direct/i.test(rawTag))
        ? ((/b4/i.test(rawTag) || b4NftLive) ? `прямой выход + B4 (${tag})` : `прямой выход (${tag || 'direct'})`)
        : isBalancer
          ? `балансировщик «${tag}»`
          : `VPN «${tag || 'proxy'}»`;

  let exitKind = 'xray';
  let exitTitle = `VPN: ${tag || '—'}`;
  let exitTone = 'is-vpn';
  let exitSub = proto ? `Туннель ${proto.toUpperCase()} через Xray` : 'Через туннель Xray';
  if (!interceptOk) {
    if (foreignShadowsRuOpenRay) {
      exitKind = 'external';
      exitTitle = `Конфликт с ${foreignEarlierLabel}`;
      exitTone = 'is-warn';
      exitSub = `Сторонняя таблица (${foreignEarlierLabel}) может перехватить пакет до RuOpenRay; иначе — ${plannedDestLabel}`;
    } else if (killSwitchMayIntercept) {
      exitKind = 'uncertain';
      exitTitle = 'Зависит от Kill Switch (@killswitch4)';
      exitTone = 'is-warn';
      exitSub = ksMatchesDomain
        ? `Если IP домена есть в @killswitch4: ${isRedirectMode ? `TCP → ${plannedDestLabel}, UDP → блокировка` : `уйдёт в Xray (${plannedDestLabel})`}; иначе — мимо Xray`
        : `Если IP совпадёт с @killswitch4: ${isRedirectMode ? `TCP → ${plannedDestLabel}, UDP → блокировка` : `уйдёт в Xray (${plannedDestLabel})`}; иначе — мимо Xray`;
    } else if (hasForeignTproxy) {
      exitKind = 'external';
      exitTitle = `Внешний перехват (${foreignLabel})`;
      exitTone = 'is-warn';
      exitSub = `Мимо Xray RuOpenRay; в PREROUTING активна сторонняя таблица (${foreignLabel}) — прямой WAN не гарантирован`;
    } else {
      exitKind = b4NftLive ? 'b4' : 'direct';
      exitTitle = b4NftLive ? 'Напрямую (WAN + B4)' : 'Напрямую через провайдера';
      exitTone = 'is-warn';
      exitSub = `Мимо Xray. С перехватом пойдёт в ${plannedDestLabel}`;
    }
  } else if (isBlockOutbound(ob) || /^(block|blackhole)$/i.test(rawTag)) {
    exitKind = 'block';
    exitTitle = `Блокировка (${tag || 'block'})`;
    exitTone = 'is-block';
    exitSub = 'Соединение будет отклонено Xray';
  } else if (isAmnezia) {
    exitKind = 'awg';
    exitTitle = `AmneziaWG (${tag || 'out-amnezia'})`;
    exitTone = 'is-awg';
    exitSub = 'Через туннель AmneziaWG (fwmark)';
  } else if (proto === 'freedom' || /^direct/i.test(rawTag)) {
    const viaB4 = /b4/i.test(rawTag) || b4NftLive;
    exitKind = viaB4 ? 'b4' : 'direct';
    exitTitle = viaB4 ? `Напрямую + B4 (${tag})` : `Напрямую (${tag || 'direct'})`;
    exitTone = viaB4 ? 'is-b4' : 'is-direct';
    exitSub = viaB4 ? 'Прямой выход с DPI-обходом B4' : 'Через провайдера без VPN';
  } else if (isBalancer) {
    exitKind = 'xray';
    exitTitle = `Балансировщик: ${tag}`;
    exitTone = 'is-vpn';
    exitSub = 'Автовыбор рабочего сервера';
  }
  if (interceptOk && isRedirectMode && exitKind !== 'block') {
    if (interceptByKillSwitch) {
      exitTitle = `TCP: ${exitTitle} · UDP: блок`;
      exitSub = `${exitSub} · UDP отбрасывается (Kill Switch UDP guard)`;
    } else {
      exitTitle = `TCP: ${exitTitle}`;
      exitSub = `${exitSub} · в режиме REDIRECT перехватывается только TCP (UDP идёт мимо Xray)`;
    }
  }

  const verdictTone = !interceptOk ? 'is-warn' : (exitTone === 'is-block' ? 'is-block' : 'is-ok');
  const verdictHeadline = foreignShadowsRuOpenRay
    ? `${res.target}: в PREROUTING найден сторонний перехват (${foreignEarlierLabel}), который может сработать раньше Xray`
    : killSwitchMayIntercept
      ? (ksMatchesDomain
        ? `${res.target}: домен указан в Kill Switch (nftset), перехват зависит от @killswitch4`
        : `${res.target}: обычный перехват не сработает, но активен Kill Switch (@killswitch4)`)
      : hasForeignTproxy
        ? `${res.target} идёт мимо Xray, но в PREROUTING найден сторонний перехват (${foreignLabel})`
        : interceptByKillSwitch && isRedirectMode
          ? `${res.target}: TCP пойдёт через ${plannedDestLabel}, а UDP блокируется (Kill Switch REDIRECT)`
          : !xrayInterceptActive
            ? `${res.target} сейчас пойдёт напрямую через провайдера (мимо Xray)`
            : sourceExcluded
              ? `${res.target} с устройства ${sourceLabel} пойдёт мимо Xray`
              : isRedirectMode
                ? `${res.target} (TCP) пойдёт через ${plannedDestLabel}`
                : `${res.target} пойдёт через ${plannedDestLabel}`;
  const verdictDetail = foreignShadowsRuOpenRay
    ? `В PREROUTING одновременно активны RuOpenRay (${fwMode}) и сторонняя таблица (${foreignEarlierLabel}) с более ранним или равным приоритетом — стороннее правило может перехватить пакет до Xray. Если пакет дойдёт до RuOpenRay, сработает «${ruleName}» → ${plannedDestLabel}.`
    : killSwitchMayIntercept
      ? (ksMatchesDomain
        ? `Обычный перехват не сработает (${selectedModeEmpty ? 'список выбранных устройств пуст' : 'устройство не в списке'}). Домен есть в списке Kill Switch (nftset), но набор @killswitch4 наполняется динамически через dnsmasq и не читается в снимке — перехват в Xray («${ruleName}» → ${plannedDestLabel}${isRedirectMode ? ', а UDP → drop' : ''}) сработает только при наличии его IP в @killswitch4.${foreignInterceptors.length ? ` В PREROUTING также есть сторонний перехват (${foreignLabel}).` : ''}`
        : `Обычный перехват не сработает (${selectedModeEmpty ? 'список выбранных устройств пуст' : 'устройство не в списке'}), но правило Kill Switch стоит выше в PREROUTING. Если резолвнутый IP попадёт в @killswitch4, пакет уйдёт в Xray («${ruleName}» → ${plannedDestLabel}${isRedirectMode ? ', а UDP → drop' : ''}).${foreignInterceptors.length ? ` В PREROUTING также есть сторонний перехват (${foreignLabel}).` : ''}`)
      : hasForeignTproxy
        ? `Перехват RuOpenRay не применяется, однако сторонняя таблица nftables (${foreignLabel}) содержит TPROXY/REDIRECT в PREROUTING — пакет может быть перехвачен ею, а не пойти напрямую через провайдера. При включении перехвата RuOpenRay сработает «${ruleName}» → ${plannedDestLabel}.`
        : interceptByKillSwitch
          ? (isRedirectMode
            ? `В режиме REDIRECT Kill Switch перенаправляет в Xray только TCP («${ruleName}» — ${ruleDetail}), а весь UDP к целям Kill Switch отбрасывается правилом UDP guard.${hasLaterForeignTproxy ? ` Ниже в PREROUTING также обнаружена сторонняя таблица (${foreignLabel}).` : ''}`
            : `Обычный список устройств не перехватывает этот клиент, но выше в PREROUTING срабатывает Kill Switch (${fwMode}) и передаёт соединение в Xray, где применяется «${ruleName}» (${ruleDetail}).${hasLaterForeignTproxy ? ` Ниже в PREROUTING также обнаружена сторонняя таблица (${foreignLabel}).` : ''}`)
          : !xrayInterceptActive
            ? `На роутере выключен перехват LAN-трафика, поэтому правила Xray к устройствам сети сейчас не применяются. Если включить перехват, сработает «${ruleName}» и трафик пойдёт в ${plannedDestLabel}.`
            : selectedModeEmpty
              ? `В разделе «Перехват» выбран режим «только выбранные», но список устройств пуст — поэтому трафик идёт напрямую в WAN мимо Xray.`
              : sourceInExclude
                ? `Это устройство добавлено в исключения в разделе «Перехват», поэтому его трафик идёт напрямую в WAN мимо Xray.`
                : sourceNotSelected
                  ? `Это устройство не входит в список перехватываемых в разделе «Перехват», поэтому его трафик идёт напрямую в WAN.`
                  : isRedirectMode
                    ? `Перехват REDIRECT передаёт в Xray только TCP-соединения («${ruleName}» — ${ruleDetail}); UDP в режиме REDIRECT не перехватывается.${hasLaterForeignTproxy ? ` Ниже в PREROUTING также обнаружена сторонняя таблица (${foreignLabel}).` : ''}`
                    : `Перехват ${fwMode} передаёт соединение в Xray, где срабатывает «${ruleName}» (${ruleDetail}).${hasLaterForeignTproxy ? ` Ниже в PREROUTING также обнаружена сторонняя таблица (${foreignLabel}).` : ''}`;

  // Exact Netfilter SVG trace for this packet:
  const blockedInRouter = interceptOk && exitKind === 'block';
  const stopsAtPrerouting = !interceptOk && (killSwitchMayIntercept || hasForeignTproxy || foreignShadowsRuOpenRay);
  const mapTone = !interceptOk ? 'warn' : (exitKind === 'b4' ? 'b4' : exitKind === 'awg' ? 'awg' : exitKind === 'block' ? 'block' : 'xray');
  const mapRoutes = interceptOk
    ? {
      lanToPre: true,
      preToChoice: true,
      choiceToIn: true,
      inToRouter: true,
      choiceToFwd: false,
      fwdToPost: false,
      routerToOut: !blockedInRouter,
      outToPost: !blockedInRouter,
      postToXray: !blockedInRouter && exitKind === 'xray',
      postToDirect: !blockedInRouter && (exitKind === 'direct' || exitKind === 'b4'),
      postToAwg: !blockedInRouter && exitKind === 'awg',
    }
    : stopsAtPrerouting
      ? {
        lanToPre: true,
        preToChoice: false,
        choiceToIn: false,
        inToRouter: false,
        choiceToFwd: false,
        fwdToPost: false,
        routerToOut: false,
        outToPost: false,
        postToXray: false,
        postToDirect: false,
        postToAwg: false,
      }
      : {
        lanToPre: true,
        preToChoice: true,
        choiceToIn: false,
        inToRouter: false,
        choiceToFwd: true,
        fwdToPost: true,
        routerToOut: false,
        outToPost: false,
        postToXray: false,
        postToDirect: true,
        postToAwg: false,
      };
  const mapStages = new Set(
    interceptOk
      ? (blockedInRouter ? ['prerouting', 'input'] : ['prerouting', 'input', 'output', 'postrouting'])
      : stopsAtPrerouting
        ? ['prerouting']
        : ['prerouting', 'forward', 'postrouting']
  );

  return {
    res, sourceLabel, dnsTitle, dnsSub, interceptOk, interceptByKillSwitch, killSwitchMayIntercept, ksMatchesDomain,
    hasForeignTproxy, foreignShadowsRuOpenRay, hasLaterForeignTproxy, foreignLabel, foreignEarlierLabel,
    xrayInterceptActive, sourceExcluded, selectedModeEmpty, sourceInExclude, sourceNotSelected, fwMode, isRedirectMode,
    interceptTitle, interceptSub, ruleName, ruleDetail, tag, plannedDestLabel,
    exitKind, exitTitle, exitTone, exitSub,
    verdictTone, verdictHeadline, verdictDetail,
    blockedInRouter, mapTone, mapRoutes, mapStages,
  };
}

function firewallMapChainStationKind(chain) {
  const tbl = String(chain?.table || '').toLowerCase();
  const name = String(chain?.name || '').toLowerCase();
  const type = String(chain?.type || '').toLowerCase();
  const prio = typeof chain?.priority === 'number' ? chain.priority : null;
  if (tbl === 'ruopenray') return { code: 'X', kind: 'xray', label: 'Xray' };
  if (/(?:^|_)b4(?:_|$)|b4_tp/.test(tbl) || /(?:^|_)b4(?:_|$)/.test(name)) return { code: 'B4', kind: 'b4', label: 'B4' };
  if (/awg|amnezia/.test(tbl) || /awg|amnezia/.test(name)) return { code: 'WG', kind: 'awg', label: 'AWG' };
  if (name.includes('raw') || (prio !== null && prio <= -250)) return { code: 'R', kind: 'raw', label: 'raw' };
  if (type === 'nat' || name.includes('nat')) return { code: 'N', kind: 'nat', label: 'nat' };
  if (name.includes('mangle') || (prio !== null && prio <= -100 && prio > -250)) return { code: 'M', kind: 'mangle', label: 'mangle' };
  return { code: 'F', kind: 'filter', label: 'filter' };
}

function firewallMapDiagram(state, chains, hook, scenario, e) {
  const sim = computeFirewallMapSim(state, chains);
  const simTone = sim?.mapTone || '';
  const route = (d, active, cls = '', simHit = false) => {
    if (sim) {
      if (simHit) {
        const marker = simTone === 'warn' || simTone === 'b4' ? 'b4' : simTone === 'awg' ? 'awg' : simTone === 'block' ? 'block' : 'active';
        return `<path class="fm-route is-sim is-sim-${simTone}" d="${d}" marker-end="url(#fm-arrow-${marker})"/>`;
      }
      return `<path class="fm-route is-sim-dim" d="${d}" marker-end="url(#fm-arrow-muted)"/>`;
    }
    return `<path class="fm-route ${active?'is-active':''} ${cls}" d="${d}" marker-end="url(#fm-arrow-${cls === 'is-b4' ? 'b4' : cls === 'is-awg' ? 'awg' : active?'active':'muted'})"/>`;
  };
  const endpoint = (x, y, w, label, sub, tip, active, simHit = false, simBlock = false) => {
    const simCls = sim ? (simBlock ? 'is-sim-block' : simHit ? `is-sim-hit is-sim-${simTone}` : 'is-sim-dim') : '';
    return `<g class="fm-endpoint ${active?'is-active':''} ${simCls}">
      <title>${e(tip)}</title>
      <rect x="${x}" y="${y-23}" width="${w}" height="46" rx="14"/>
      <text x="${x+w/2}" y="${y-3}" class="fm-endpoint-title">${label}</text>
      <text x="${x+w/2}" y="${y+13}" class="fm-endpoint-sub">${sub}</text></g>`;
  };
  const exitCard = (x, y, w, kind, item, tip, simHit = false) => {
    const simCls = sim ? (simHit ? `is-sim-hit is-sim-${simTone}` : 'is-sim-dim') : '';
    return `<g class="fm-exit-card is-${kind} is-${item.state} ${simCls}">
      <title>${e(tip)}</title>
      <rect x="${x}" y="${y-24}" width="${w}" height="48" rx="11"/>
      <circle class="fm-exit-dot" cx="${x+16}" cy="${y}" r="4.5"/>
      <text x="${x+28}" y="${y-3}" class="fm-exit-title">${e(item.title)}</text>
      <text x="${x+28}" y="${y+13}" class="fm-exit-sub">${e(item.sub)}</text></g>`;
  };
  const lan = scenario !== firewallMapScenarios.output;
  const isInput = scenario === firewallMapScenarios.input;
  const isForward = scenario === firewallMapScenarios.forward;
  const isOutput = scenario === firewallMapScenarios.output;
  const exits = firewallMapExitSummary(state, chains);
  const selectedChainId = state?.firewallMapChain || '';
  const stage = (key, x, y) => {
    const rows = firewallMapBases(chains, key);
    const rulesTotal = rows.reduce((sum, c) => sum + c.rules.length, 0);
    const selected = hook === key;
    const active = sim ? sim.mapStages.has(key) : scenario.hooks.includes(key);
    const simCls = sim ? (sim.mapStages.has(key) ? `is-sim-hit is-sim-${simTone}` : 'is-sim-dim') : '';
    const label = firewallMapHooks.find(([name]) => name === key)?.[1] || key;
    const shown = rows.slice(0, 4);
    const more = rows.length - shown.length;
    const stationCount = shown.length + (more > 0 ? 1 : 0);
    const railY = y + 23;
    const spanW = Math.min(156, Math.max(0, (stationCount - 1) * 44));
    const startX = x - spanW / 2;
    const stepX = stationCount > 1 ? spanW / (stationCount - 1) : 0;
    const railLine = stationCount > 1
      ? `<line class="fm-station-rail" x1="${startX}" y1="${railY}" x2="${startX + spanW}" y2="${railY}"/>`
      : '';
    const stations = shown.map((chain, idx) => {
      const sx = startX + idx * stepX;
      const st = firewallMapChainStationKind(chain);
      const cnt = Array.isArray(chain.rules) ? chain.rules.length : 0;
      const isChainSelected = chain.id === selectedChainId;
      const prioText = chain.priority === null || chain.priority === undefined ? '' : ` · приоритет ${chain.priority}`;
      return `<g class="fm-station is-${st.kind} ${cnt > 0 ? 'has-rules' : 'is-empty'} ${isChainSelected ? 'is-selected' : ''}" data-firewall-map-chain="${e(chain.id)}" data-firewall-map-stage-hook="${key}" data-firewall-map-scroll-inspector="1">
        <title>${e(`${chain.table}/${chain.name} (${st.label}${prioText}) — ${ruleCount(cnt)}. Нажмите, чтобы открыть правила.`)}</title>
        <circle class="fm-station-dot" cx="${sx}" cy="${railY}" r="9.5"/>
        <text class="fm-station-code" x="${sx}" y="${railY + 3.5}">${st.code}</text>
        <text class="fm-station-cnt" x="${sx}" y="${railY + 20}">${cnt}</text>
      </g>`;
    }).join('');
    const moreNode = more > 0
      ? `<g class="fm-station is-more"><title>Ещё ${chainCount(more)} в списке ниже</title><circle class="fm-station-dot" cx="${startX + shown.length * stepX}" cy="${railY}" r="9.5"/><text class="fm-station-code" x="${startX + shown.length * stepX}" y="${railY + 3.5}">+${more}</text></g>`
      : '';
    return `<g class="fm-stage ${selected?'is-selected':''} ${active?'is-active':''} ${simCls}" role="button" tabindex="0" data-firewall-map-hook="${key}" aria-pressed="${selected}" aria-label="${label}: ${chainCount(rows.length)}">
      <title>${e(label)}: открыть описание этапа и действующие цепочки</title>
      <rect class="fm-stage-box" x="${x-101}" y="${y-49}" width="202" height="98" rx="12"/>
      ${selected || active ? `<rect class="fm-stage-bar" x="${x-84}" y="${y-49}" width="168" height="3" rx="1.5"/>` : ''}
      <text x="${x}" y="${y-28}" class="fm-stage-code">${key.toUpperCase()}</text>
      <text x="${x}" y="${y-12}" class="fm-stage-title">${label}</text>
      <text x="${x}" y="${y+3}" class="fm-stage-count">${chainCount(rows.length)} · ${ruleCount(rulesTotal)}</text>
      ${railLine}${stations}${moreNode}
    </g>`;
  };
  const showExits = !isInput;
  const r = sim?.mapRoutes;
  const simBanner = sim
    ? `<div class="fm-diagram-sim-strip is-${simTone}">
        <span><strong>На карте подсвечен реальный путь ${e(sim.res.target)}</strong> · ${e(sim.interceptOk ? (sim.blockedInRouter ? 'Перехват Xray → блокировка внутри роутера' : `Перехват ${sim.interceptByKillSwitch ? 'Kill Switch' : sim.fwMode} → Xray (${sim.ruleName}) → ${sim.exitTitle}`) : (sim.killSwitchMayIntercept || sim.hasForeignTproxy || sim.foreignShadowsRuOpenRay) ? `Зависит от PREROUTING → ${sim.exitTitle}` : `Мимо Xray → ${sim.exitTitle}`)}</span>
        <button type="button" class="btn secondary compact" data-firewall-map-sim-clear>Сбросить трассу</button>
      </div>`
    : '';
  return `<div class="fm-diagram-scroll ${sim ? 'has-sim' : ''}" tabindex="0" role="region" aria-label="Схема Netfilter, прокручивается по горизонтали">${simBanner}<svg class="fm-diagram" viewBox="0 0 1280 420" role="group" aria-label="Основные этапы обработки IP-пакета">
    <defs>
      <marker id="fm-arrow-active" viewBox="0 0 8 8" markerWidth="7" markerHeight="7" refX="6.2" refY="4" orient="auto"><path class="fm-arrow-active" d="M0.8 1.2 L6.8 4 L0.8 6.8 L2.1 4 Z"/></marker>
      <marker id="fm-arrow-muted" viewBox="0 0 8 8" markerWidth="7" markerHeight="7" refX="6.2" refY="4" orient="auto"><path class="fm-arrow-muted" d="M0.8 1.2 L6.8 4 L0.8 6.8 L2.1 4 Z"/></marker>
      <marker id="fm-arrow-b4" viewBox="0 0 8 8" markerWidth="7" markerHeight="7" refX="6.2" refY="4" orient="auto"><path class="fm-arrow-b4" d="M0.8 1.2 L6.8 4 L0.8 6.8 L2.1 4 Z"/></marker>
      <marker id="fm-arrow-awg" viewBox="0 0 8 8" markerWidth="7" markerHeight="7" refX="6.2" refY="4" orient="auto"><path class="fm-arrow-awg" d="M0.8 1.2 L6.8 4 L0.8 6.8 L2.1 4 Z"/></marker>
      <marker id="fm-arrow-block" viewBox="0 0 8 8" markerWidth="7" markerHeight="7" refX="6.2" refY="4" orient="auto"><path class="fm-arrow-block" d="M0.8 1.2 L6.8 4 L0.8 6.8 L2.1 4 Z"/></marker>
    </defs>
    ${route('M146 86 H180', lan, '', Boolean(r?.lanToPre))}
    ${route('M387 86 H421', lan, '', Boolean(r?.preToChoice))}
    ${route('M570 86 H610', isInput, '', Boolean(r?.choiceToIn))}
    ${route('M817 86 H950', isInput, '', Boolean(r?.inToRouter))}
    ${route('M498 109 V168', isForward, '', Boolean(r?.choiceToFwd))}
    ${route('M599 222 H680', isForward, '', Boolean(r?.fwdToPost))}
    ${route('M887 222 H918 Q926 222 926 214 V162 Q926 154 934 154 H950', showExits && exits.xray.state === 'live', '', Boolean(r?.postToXray))}
    ${route('M887 222 H950', showExits, showExits && exits.direct.state === 'b4' ? 'is-b4' : '', Boolean(r?.postToDirect))}
    ${route('M887 222 H918 Q926 222 926 230 V282 Q926 290 934 290 H950', showExits && exits.awg.state === 'live', showExits && exits.awg.state === 'live' ? 'is-awg' : '', Boolean(r?.postToAwg))}
    ${route('M146 354 H180', isOutput, '', Boolean(r?.routerToOut))}
    ${route('M387 354 H774 Q786 354 786 342 V276', isOutput, '', Boolean(r?.outToPost))}
    <g class="fm-routing-node ${sim ? (r?.preToChoice ? `is-sim-hit is-sim-${simTone}` : '') : (lan?'is-active':'')}">
      <rect class="fm-routing-choice" x="426" y="63" width="144" height="46" rx="23"/>
      <text x="498" y="82" class="fm-routing-label">Выбор маршрута</text>
      <text x="498" y="98" class="fm-routing-sub">ip rule · Xray / AWG</text>
    </g>
    ${endpoint(18, 86, 128, 'LAN', sim ? e(sim.res.target.slice(0, 18)) : 'устройства', 'Клиенты локальной сети (телефоны, ПК, ТВ)', lan, true)}
    ${endpoint(956, 86, 304, sim?.blockedInRouter ? 'Службы роутера · ✕ БЛОК' : 'Службы роутера', sim?.blockedInRouter ? `Xray отклонил ${e(sim.res.target)}` : 'Xray (TPROXY) · AdGuard / DNS · UI', 'Трафик в локальные процессы роутера: перехват Xray, AdGuard/dnsmasq, SSH, веб-панель', isInput, Boolean(r?.inToRouter), Boolean(sim?.blockedInRouter))}
    ${exitCard(956, 154, 304, 'xray', exits.xray, 'Выход через Xray VPN / прокси и балансировщики', Boolean(r?.postToXray))}
    ${exitCard(956, 222, 304, 'direct', exits.direct, 'Прямой выход через провайдера (и B4 DPI-обход, если активен)', Boolean(r?.postToDirect))}
    ${exitCard(956, 290, 304, 'awg', exits.awg, 'Выход через отдельный туннель AmneziaWG (out-amnezia / policy routing)', Boolean(r?.postToAwg))}
    ${endpoint(18, 354, 128, 'Процессы роутера', sim?.interceptOk && !sim.blockedInRouter ? 'Xray → выход' : 'Xray · DNS · ОС', 'Исходящие соединения самого роутера: туннель Xray к серверу, запросы DNS, обновления', isOutput, Boolean(r?.routerToOut))}
    ${stage('prerouting', 286, 86)}
    ${stage('input', 716, 86)}
    ${stage('forward', 498, 222)}
    ${stage('postrouting', 786, 222)}
    ${stage('output', 286, 354)}
  </svg>
  ${firewallMapDnsLane(state, e)}
  <div class="fm-diagram-legend" aria-label="Обозначения цепочек и компонентов на схеме">
    <span class="fm-legend-item"><i class="fm-dot is-raw"></i><strong>R</strong> raw</span>
    <span class="fm-legend-item"><i class="fm-dot is-mangle"></i><strong>M</strong> mangle</span>
    <span class="fm-legend-item"><i class="fm-dot is-filter"></i><strong>F</strong> filter</span>
    <span class="fm-legend-item"><i class="fm-dot is-nat"></i><strong>N</strong> nat</span>
    <span class="fm-legend-item"><i class="fm-dot is-xray"></i><strong>X</strong> Xray</span>
    <span class="fm-legend-item"><i class="fm-dot is-b4"></i><strong>B4</strong> NFQUEUE</span>
    <span class="fm-legend-item"><i class="fm-dot is-awg"></i><strong>WG</strong> AmneziaWG</span>
    <span class="fm-legend-state">Клик по кружку цепочки открывает её правила</span>
  </div></div>`;
}

function firewallMapTableOwner(table) {
  const t = String(table || '').toLowerCase();
  if (t === 'ruopenray') return { tone: 'managed', label: 'RuOpenRay', hint: 'правила нашей панели' };
  if (t === 'ruopenray_b4_direct' || t.startsWith('ruopenray_')) {
    return { tone: 'managed', label: t === 'ruopenray_b4_direct' ? 'RuOpenRay · B4' : 'RuOpenRay', hint: 'управляемая интеграция RuOpenRay' };
  }
  if (t === 'fw4') return { tone: 'system', label: 'OpenWrt fw4', hint: 'штатный фаервол' };
  return { tone: 'foreign', label: 'Сторонняя таблица', hint: 'внешняя подсистема' };
}

function firewallMapIsB4Owned(chain) {
  const tbl = String(chain?.table || '');
  const name = String(chain?.name || '');
  return /(?:^|_)b4(?:_|$)|b4_tp/i.test(tbl) || /(?:^|_)b4(?:_|$)/i.test(name);
}

function firewallMapActionBadge(rule, chain) {
  const fx = firewallMapRuleEffects(rule);
  if (fx.hasTproxy || fx.hasRedirect) return { tone: 'xray', label: 'Перехват' };
  if (fx.hasQueue) {
    return firewallMapIsB4Owned(chain, rule)
      ? { tone: 'b4', label: 'B4 DPI' }
      : { tone: 'nat', label: 'NFQUEUE' };
  }
  if (fx.hasDrop || fx.hasReject) return { tone: 'drop', label: 'Сброс' };
  if (fx.hasNat) return { tone: 'nat', label: 'NAT' };
  if (fx.hasVmap) {
    if (fx.vmapOutcome === 'jump') return { tone: 'jump', label: 'Переход' };
    if (fx.vmapOutcome === 'drop') return { tone: 'drop', label: 'Сброс' };
    if (fx.vmapOutcome === 'accept') return { tone: 'allow', label: 'Пропуск' };
    if (fx.vmapOutcome === 'return') return { tone: 'bypass', label: 'Обход' };
    return { tone: 'mark', label: 'По карте решений' };
  }
  if (fx.hasJump) return { tone: 'jump', label: 'Переход' };
  if (fx.hasReturn) return { tone: 'bypass', label: 'Обход' };
  if (fx.hasAccept) return { tone: 'allow', label: 'Пропуск' };
  if (fx.hasMangle) return { tone: 'mark', label: 'Метка' };
  if (fx.hasLog) return { tone: 'muted', label: 'Журнал' };
  return { tone: 'muted', label: 'Проверка' };
}

function firewallMapHumanRuleDesc(rule, parsed, chain) {
  const comment = String(rule?.comment || '');
  const fx = firewallMapRuleEffects(rule);
  const conds = (parsed?.conditions || []).join(' · ');
  const targets = Array.isArray(rule?.targets) ? rule.targets : [];
  if (/RuOpenRay DNAT reply bypass/i.test(comment)) return 'Пропуск ответных пакетов пробросов портов (DNAT) мимо перехвата';
  if (/DHCP no offload/i.test(comment)) return 'Отключение аппаратного ускорения для DHCP-пакетов';
  if (/Handle lan IPv4\/IPv6 dstnat/i.test(comment)) return 'Пробросы портов (DNAT) для устройств локальной сети LAN';
  if (/Handle wan IPv4\/IPv6 dstnat/i.test(comment)) return 'Пробросы портов (DNAT) со стороны интернета WAN';
  if (/Handle forwarded flows/i.test(comment)) return 'Ускорение установленных транзитных соединений (flowtable)';
  if (/Handle lan IPv4\/IPv6 forward/i.test(comment)) return 'Применение правил зоны LAN для транзитного трафика (forward_lan)';
  if (/Handle wan IPv4\/IPv6 forward/i.test(comment)) return 'Применение правил зоны WAN для транзитного трафика (forward_wan)';
  if (/Handle lan IPv4\/IPv6 input/i.test(comment)) return 'Разрешение и фильтрация обращений из LAN к самому роутеру (input_lan)';
  if (/Handle wan IPv4\/IPv6 input/i.test(comment)) return 'Защита служб роутера от входящих подключений из WAN (input_wan)';
  if (/Handle lan IPv4\/IPv6 output/i.test(comment)) return 'Исходящий трафик роутера в локальную сеть (output_lan)';
  if (/Handle wan IPv4\/IPv6 output/i.test(comment)) return 'Исходящий трафик роутера в интернет / WAN (output_wan)';
  if (/helper assignment/i.test(comment)) return 'Привязка сетевых хелперов (conntrack) для протоколов LAN';
  if (/Allow loopback/i.test(comment)) return 'Разрешён внутренний локальный трафик самого роутера (lo)';
  if (/Allow established|related/i.test(comment)) return 'Пропуск уже установленных и связанных соединений';
  if (/Drop invalid/i.test(comment)) return 'Отбрасывание повреждённых пакетов (invalid)';
  if (fx.hasMasquerade) return 'NAT (Masquerade): подмена локальных адресов на внешний IP роутера';
  if (fx.hasTproxy || fx.hasRedirect) return 'Прозрачный перехват трафика в Xray';
  if (fx.hasQueue) {
    return firewallMapIsB4Owned(chain, rule)
      ? 'Передача пакета в очередь B4 NFQUEUE для обхода DPI'
      : 'Передача пакета в очередь NFQUEUE';
  }
  if (targets.some((t) => /^handle_reject$/i.test(String(t?.name || '')))) return 'Отклонение остального неразрешённого трафика (reject)';
  if (/Семейство == IPv6/i.test(conds) && fx.hasDrop) return 'Отбрасывание IPv6-пакетов в этой цепочке';
  if (/Входящий интерфейс != br-lan/i.test(conds) && fx.hasReturn) return 'Пропуск пакетов не с интерфейса br-lan (мимо перехвата)';
  if (/Порт назначения == 53\b/i.test(conds) && fx.hasJump) return 'Передача DNS-запросов (порт 53) на обработку';
  if (comment) return comment.replace(/^!fw4:\s*/i, '');
  return conds || 'Любой подходящий пакет';
}

function firewallMapStageSpotlight(state, chains, hook, e) {
  const label = firewallMapHooks.find(([name]) => name === hook)?.[1] || hook;
  const bases = firewallMapBases(chains, hook);
  const nonEmpty = bases.filter((c) => Array.isArray(c.rules) && c.rules.length > 0);
  const totalRules = nonEmpty.reduce((sum, c) => sum + c.rules.length, 0);
  const engines = firewallMapHookEngines(chains, hook);
  const fwStatus = state?.firewallStatus || {};
  const fwSelectedEmpty = String(fwStatus.deviceMode || 'all') === 'selected' && (!Array.isArray(fwStatus.devices) || fwStatus.devices.length === 0);
  const ksFirewallActive = Boolean(engines.some((eng) => eng.key === 'xray' && eng.active) || fwStatus.active) && firewallMapKillSwitchNftEnabled(fwStatus, chains);
  const xrayActive = (engines.some((eng) => eng.key === 'xray' && eng.active) || Boolean(hook === 'prerouting' && fwStatus.active)) && (!fwSelectedEmpty || ksFirewallActive);
  const b4Active = engines.some((eng) => eng.key === 'b4' && eng.active);
  const awgActive = engines.some((eng) => eng.key === 'awg' && eng.active);
  const hasFlowtables = Boolean(state?.firewallMap?.flowtables);
  const agRedirect = Boolean(state?.adguardStatus?.clientRedirect?.enabled);
  const xrayRunning = state?.status?.service?.running === true;
  const b4Running = Boolean(state?.compatStatus?.b4?.running || state?.status?.b4?.running);
  const fwAnyActive = Boolean(fwStatus.active || firewallMapHookEngines(chains, 'prerouting').some((eng) => eng.key === 'xray' && eng.active)) && (!fwSelectedEmpty || ksFirewallActive);

  const stageInfo = {
    prerouting: {
      summary: 'Первый этап сразу после прихода пакета из LAN или WAN — до того, как ядро решит, идёт пакет на сам роутер или дальше в интернет.',
      facts: [
        {
          tone: xrayActive && !(fwSelectedEmpty && ksFirewallActive) ? 'ok' : 'warn',
          label: 'Перехват Xray',
          value: xrayActive
            ? (fwSelectedEmpty && ksFirewallActive
              ? 'Режим «только выбранные» с пустым списком устройств, но активен Kill Switch — его цели перехватываются в Xray.'
              : `Активен (${String(fwStatus.routerMode || 'TPROXY').toUpperCase()}): нужные пакеты LAN заворачиваются в Xray.`)
            : fwSelectedEmpty
              ? 'Включён режим «только выбранные», но список устройств пуст — пакеты LAN идут мимо Xray.'
              : 'Выключен в firewall — пакеты LAN не попадают в Xray и идут дальше в FORWARD напрямую в WAN.'
        },
        {
          tone: agRedirect ? 'ok' : 'muted',
          label: 'DNS DNAT (:53)',
          value: agRedirect
            ? 'Активен: DNS-запросы устройств перенаправляются прямо в AdGuard Home.'
            : 'Не используется: DNS идёт обычным путём через dnsmasq (этап INPUT).'
        },
        {
          tone: awgActive ? 'ok' : 'muted',
          label: 'AmneziaWG (fwmark)',
          value: awgActive
            ? 'Активен: трафик с нужными целями помечается для таблицы маршрутизации AWG.'
            : 'Правил пометки для AmneziaWG сейчас нет.'
        }
      ]
    },
    input: {
      summary: 'Сюда приходят пакеты, адресованные самому роутеру: веб-панель (:9090), SSH (:22), DNS (dnsmasq / AdGuard) и перехваченные TPROXY-соединения Xray.',
      facts: [
        {
          tone: 'ok',
          label: 'Службы роутера',
          value: `Работают локально: ${[xrayRunning ? 'Xray' : null, state?.lanDnsStatus?.adguardLanActive ? 'AdGuard Home' : null, 'dnsmasq', 'RuOpenRay UI'].filter(Boolean).join(', ')}.`
        },
        {
          tone: totalRules > 0 ? 'ok' : 'muted',
          label: 'Фильтр OpenWrt (fw4)',
          value: totalRules > 0
            ? `Активно ${ruleCount(totalRules)} — разрешают доступ из LAN и защищают службы роутера со стороны WAN.`
            : 'Специальных правил нет, действует policy по умолчанию.'
        }
      ]
    },
    forward: {
      summary: 'Транзитный трафик, который проходит сквозь роутер из локальной сети (LAN) в интернет (WAN) или между интерфейсами без захода в программы на самом роутере.',
      facts: [
        {
          tone: fwAnyActive ? 'ok' : 'warn',
          label: 'Поток LAN → WAN',
          value: fwAnyActive
            ? 'Через FORWARD проходит только трафик, который не был перехвачен Xray (исключения, прямой выход, неперехватываемые порты).'
            : 'Перехват Xray сейчас выключен — весь трафик домашних устройств проходит здесь напрямую в WAN.'
        },
        {
          tone: hasFlowtables ? 'ok' : 'muted',
          label: 'Ускорение (flowtable)',
          value: hasFlowtables
            ? 'Включено в OpenWrt: уже установленные соединения ускоряются в ядре и могут не отражаться в счётчиках правил.'
            : 'Flowtable не обнаружен — каждый транзитный пакет проходит полную проверку правил.'
        }
      ]
    },
    output: {
      summary: 'Исходящие подключения самих программ на роутере: зашифрованные туннели Xray до VPN-серверов, DoH-запросы AdGuard Home, проверки серверов и обновления.',
      facts: [
        {
          tone: xrayRunning ? 'ok' : 'muted',
          label: 'Трафик ядра Xray',
          value: xrayRunning
            ? 'Исходящие соединения Xray к VPN-серверам и прямые запросы идут отсюда напрямую в WAN без повторного перехвата.'
            : 'Сервис Xray сейчас остановлен.'
        },
        {
          tone: state?.lanDnsStatus?.adguardLanActive ? 'ok' : 'muted',
          label: 'Запросы DNS роутера',
          value: state?.lanDnsStatus?.adguardLanActive
            ? 'AdGuard Home отправляет зашифрованные DoH-запросы от имени роутера.'
            : 'Системные DNS-запросы уходят от dnsmasq / ОС роутера.'
        }
      ]
    },
    postrouting: {
      summary: 'Последний этап прямо перед отправкой пакета в сеть (WAN или VPN-туннель). Здесь выполняется NAT (Masquerade) и подключаются B4 NFQUEUE / AmneziaWG.',
      facts: [
        {
          tone: b4Active ? 'warn' : 'muted',
          label: 'B4 DPI (NFQUEUE)',
          value: b4Active
            ? 'Очередь NFQUEUE активна: выбранный direct-b4 трафик проходит DPI-обход перед выходом в WAN.'
            : (b4Running ? 'Сервис B4 запущен, но перехват NFQUEUE в этом хуке сейчас не активен.' : 'B4 не активен в этом хуке.')
        },
        {
          tone: awgActive ? 'ok' : 'muted',
          label: 'AmneziaWG NAT',
          value: awgActive
            ? 'Правила NAT / маскарадинга для туннеля AmneziaWG активны.'
            : 'Правил AmneziaWG на этом этапе нет.'
        },
        {
          tone: 'ok',
          label: 'Выход в WAN (NAT)',
          value: totalRules > 0
            ? `Активно ${ruleCount(totalRules)} (подмена локальных адресов LAN на внешний IP роутера).`
            : 'Базовые цепочки пусты или NAT выполняется в дочерней таблице — действует policy по умолчанию.'
        }
      ]
    }
  }[hook] || { summary: 'Этап обработки пакета в Netfilter.', facts: [] };

  const chainGroups = nonEmpty.map((chain, groupIdx) => {
    const owner = firewallMapTableOwner(chain.table);
    const visibleRules = chain.rules.slice(0, 4);
    const hiddenCount = Math.max(0, chain.rules.length - visibleRules.length);
    const items = visibleRules.map((rule) => {
      const parsed = firewallMapRuleText(rule);
      const human = firewallMapHumanRuleDesc(rule, parsed, chain);
      const badge = firewallMapActionBadge(rule, chain);
      const vmapLabels = firewallMapVmapTargetLabels(rule);
      const jumpTargets = (rule.targets || []).filter((t) => t.kind === 'jump' || t.kind === 'goto');
      const actText = parsed.actions.length ? parsed.actions.join(', ') : 'продолжить';
      const pktNum = Number(rule.packets || 0);
      const pktBadge = Number.isFinite(pktNum) && pktNum > 0
        ? `<span class="fm-spot-pkts" title="Сработало пакетов">${e(firewallMapCounter(rule.packets))} пак.</span>`
        : '';
      const targetButtons = jumpTargets.map((target) => {
        const prefixes = vmapLabels.get(target.name) || [];
        const prefixText = prefixes.length ? `${prefixes.join('/')} ` : '';
        return `<button type="button" class="fm-spot-jump-btn" data-firewall-map-chain="${e(target.id)}" data-firewall-map-from="${e(chain.id)}" data-firewall-map-scroll-inspector="1" ${target.exists ? '' : 'disabled'} title="Открыть целевую цепочку">${e(prefixText)}→ ${e(target.name)}${target.exists ? '' : ' · нет в снимке'}</button>`;
      }).join('');
      return `<li class="fm-spot-rule">
        <span class="fm-spot-verdict is-${badge.tone}">${e(badge.label)}</span>
        <span class="fm-spot-rule-text">${e(human)}</span>
        <span class="fm-spot-rule-meta">
          ${targetButtons || `<strong class="fm-walk-act">→ ${e(actText)}</strong>`}
          ${pktBadge}
        </span>
      </li>`;
    }).join('');
    return `<article class="fm-spot-group is-${owner.tone}">
      <header class="fm-spot-group-head">
        <div class="fm-spot-group-id">
          <span class="fm-spot-step">#${groupIdx + 1}</span>
          <span class="fm-spot-owner is-${owner.tone}" title="${e(owner.hint)}">${e(owner.label)}</span>
          <button type="button" class="fm-walk-chain-link" data-firewall-map-chain="${e(chain.id)}" data-firewall-map-scroll-inspector="1">${e(chain.table)}/${e(chain.name)}</button>
        </div>
        <span class="fm-spot-group-meta">${chain.priority !== null && chain.priority !== undefined ? `prio ${e(chain.priority)} · ` : ''}${ruleCount(chain.rules.length)}</span>
      </header>
      <ul class="fm-spot-rules">${items}</ul>
      ${hiddenCount > 0 ? `<button type="button" class="fm-spot-group-more" data-firewall-map-chain="${e(chain.id)}" data-firewall-map-scroll-inspector="1">Показать все ${ruleCount(chain.rules.length)} этой цепочки (ещё ${hiddenCount}) ↓</button>` : ''}
    </article>`;
  });

  return `<section class="fm-stage-spotlight" aria-label="Что происходит на этапе ${e(hook.toUpperCase())}">
    <div class="fm-spot-head">
      <div class="fm-spot-title">
        <span class="fm-spot-badge">${e(hook.toUpperCase())}</span>
        <div>
          <h3>${e(label)} — что здесь происходит</h3>
          <p>${e(stageInfo.summary)}</p>
        </div>
      </div>
      <div class="split-actions">
        <button type="button" class="btn secondary compact" data-firewall-map-scroll-inspector="1">Правила nftables (${totalRules}) ↓</button>
      </div>
    </div>
    <div class="fm-spot-facts">
      ${stageInfo.facts.map((fact) => `<article class="fm-spot-fact is-${fact.tone}">
        <strong>${e(fact.label)}</strong>
        <span>${e(fact.value)}</span>
      </article>`).join('')}
    </div>
    ${bases.length ? `<div class="fm-spot-chains-row" aria-label="Цепочки этапа по порядку приоритета">
      <span class="fm-spot-rules-title">Порядок цепочек в ${e(hook.toUpperCase())}:</span>
      <div class="fm-spot-chains">${bases.map((chain, idx) => {
        const st = firewallMapChainStationKind(chain);
        const cnt = Array.isArray(chain.rules) ? chain.rules.length : 0;
        return `${idx > 0 ? '<span class="fm-dns-arrow" aria-hidden="true">→</span>' : ''}<button type="button" class="fm-spot-chain-chip is-${st.kind} ${cnt === 0 ? 'is-empty' : ''}" data-firewall-map-chain="${e(chain.id)}" data-firewall-map-scroll-inspector="1"><i>${st.code}</i><b>${e(chain.table)}/${e(chain.name)}</b><span>${chain.priority !== null && chain.priority !== undefined ? `prio ${e(chain.priority)} · ` : ''}${ruleCount(cnt)}</span></button>`;
      }).join('')}</div>
    </div>` : ''}
    ${chainGroups.length
      ? `<div class="fm-spot-rules-box">
          <div class="fm-spot-rules-head">
            <span class="fm-spot-rules-title">Что срабатывает сейчас на этом этапе (${ruleCount(totalRules)} в ${chainCount(nonEmpty.length)})</span>
            <span class="fm-spot-rules-hint">Ядро проходит цепочки сверху вниз по приоритету (prio). Клик по цепочке откроет полный разбор ниже.</span>
          </div>
          <div class="fm-spot-groups">${chainGroups.join('')}</div>
        </div>`
      : `<p class="fm-spot-empty">В этом хуке сейчас нет активных правил nftables (${chainCount(bases.length)} с policy по умолчанию).</p>`}
  </section>`;
}

function firewallMapWalkthrough(state, chains, scenario, e) {
  const activeCfg = firewallMapActiveConfig(state);
  const xrayRuleCount = Array.isArray(activeCfg?.routing?.rules)
    ? activeCfg.routing.rules.length
    : Number(state?.status?.config?.routingRules || 0);
  const steps = scenario.hooks.map((hookKey, idx) => {
    const label = firewallMapHooks.find(([name]) => name === hookKey)?.[1] || hookKey;
    const bases = firewallMapBases(chains, hookKey);
    const nonEmpty = bases.filter((c) => Array.isArray(c.rules) && c.rules.length > 0);
    const engines = firewallMapHookEngines(chains, hookKey);
    const engineNotes = engines.map((eng) => {
      if (eng.key === 'xray') {
        return `<div class="fm-step-engine is-xray ${eng.active ? 'is-live' : 'is-planned'}">
          <strong>Xray</strong>
          <span>${eng.active
            ? `перехват активен — трафик уходит в маршрутизацию Xray (${ruleCount(xrayRuleCount)})`
            : `перехват сейчас выключен в firewall — пакет идёт мимо Xray (${ruleCount(xrayRuleCount)} в конфиге Xray)`}</span>
        </div>`;
      }
      if (eng.key === 'b4') {
        return `<div class="fm-step-engine is-b4 ${eng.active ? 'is-live' : 'is-planned'}">
          <strong>B4</strong>
          <span>${eng.active ? 'очередь NFQUEUE активна — исходящие пакеты проходят DPI-обход' : 'NFQUEUE сейчас не активен в этом хуке'}</span>
        </div>`;
      }
      return `<div class="fm-step-engine is-awg ${eng.active ? 'is-live' : 'is-planned'}">
        <strong>AWG</strong>
        <span>${eng.active ? 'правила AmneziaWG активны в этом хуке' : 'правила AmneziaWG сейчас не активны'}</span>
      </div>`;
    }).join('');
    const ruleItems = nonEmpty.flatMap((chain) => chain.rules.slice(0, 4).map((rule) => {
      const parsed = firewallMapRuleText(rule);
      const cond = parsed.conditions.length ? parsed.conditions.join(' · ') : 'любой пакет';
      const act = parsed.actions.length ? parsed.actions.join(', ') : 'продолжить';
      return `<li class="fm-walk-rule">
        <button type="button" class="fm-walk-chain-link" data-firewall-map-chain="${e(chain.id)}" title="Открыть цепочку ${e(chain.name)} ниже">${e(chain.table)}/${e(chain.name)}</button>
        <span class="fm-walk-cond">${e(rule.comment || cond)}</span>
        <strong class="fm-walk-act">→ ${e(act)}</strong>
      </li>`;
    }));
    const hiddenTotal = nonEmpty.reduce((sum, c) => sum + Math.max(0, c.rules.length - 4), 0);
    return `<article class="fm-walk-step">
      <div class="fm-walk-step-head">
        <span class="fm-walk-num">${idx + 1}</span>
        <div>
          <strong>${hookKey.toUpperCase()}</strong>
          <span>${e(label)}</span>
        </div>
        <button type="button" class="btn secondary compact" data-firewall-map-hook="${hookKey}">${ruleCount(nonEmpty.reduce((s, c) => s + c.rules.length, 0))}</button>
      </div>
      ${engineNotes}
      ${ruleItems.length
        ? `<ul class="fm-walk-rules">${ruleItems.join('')}${hiddenTotal ? `<li class="fm-walk-more">+ ещё ${ruleCount(hiddenTotal)} в инспекторе ниже</li>` : ''}</ul>`
        : '<p class="fm-walk-empty">Активных правил nftables на этом этапе нет (действует policy по умолчанию).</p>'}
    </article>`;
  }).join('');
  return `<section class="fm-walkthrough" aria-label="Порядок срабатывания правил по сценарию">
    <div class="fm-walkthrough-head">
      <div>
        <h3>Как сработает пакет: ${e(scenario.label)}</h3>
        <span>Все непустые правила nftables по шагам сценария и точки перехвата Xray / B4 / AWG. Клик по цепочке откроет её правила ниже.</span>
      </div>
      <div class="split-actions">
        <button type="button" class="btn secondary compact" data-routing-view="rules">Правила Xray (${xrayRuleCount})</button>
        <button type="button" class="btn secondary compact" data-routing-view="intercept">Настроить перехват</button>
      </div>
    </div>
    <div class="fm-walk-grid">${steps}</div>
  </section>`;
}

function firewallMapChainBrowser(state, chains, bases, selected, hook, all, e) {
  const isSpecial = (chain) =>
    chain.table === 'ruopenray'
    || /(?:^|_)b4(?:_|$)|awg|amnezia/i.test(`${chain.table || ''} ${chain.name || ''}`);
  const emptySystemCount = all
    ? 0
    : bases.filter((chain) => (!Array.isArray(chain.rules) || chain.rules.length === 0) && !isSpecial(chain) && chain.id !== selected?.id).length;
  const visibleRows = all
    ? chains
    : (state.firewallMapShowEmpty
      ? bases
      : bases.filter((chain) => (Array.isArray(chain.rules) && chain.rules.length > 0) || isSpecial(chain) || chain.id === selected?.id));
  const toggleButton = !all && emptySystemCount > 0
    ? `<button type="button" class="btn secondary compact fm-toggle-empty" data-firewall-map-toggle-empty>${state.firewallMapShowEmpty ? `Скрыть пустые системные (${emptySystemCount})` : `Показать пустые системные (+${emptySystemCount})`}</button>`
    : '';
  return `<div class="fm-section-head"><h3>${all ? 'Все цепочки' : `Цепочки ${e(hook.toUpperCase())}`}</h3><span>${all ? chains.length : (emptySystemCount > 0 && !state.firewallMapShowEmpty ? `${visibleRows.length} из ${bases.length}` : bases.length)}</span></div>
    ${all ? `<input id="firewallMapSearch" type="search" aria-label="Поиск цепочек" placeholder="Таблица или цепочка" value="${e(state.firewallMapQuery || '')}">` : '<p class="muted">Меньший приоритет выполняется раньше. При одинаковом приоритете порядок между цепочками не гарантирован.</p>'}
    <div class="fm-chain-list">${visibleRows.map((chain) => {
      const search = `${chain.family} ${chain.table} ${chain.name}`.toLowerCase();
      const hidden = all && state.firewallMapQuery && !search.includes(state.firewallMapQuery.trim().toLowerCase());
      const empty = !Array.isArray(chain.rules) || chain.rules.length === 0;
      const owner = firewallMapTableOwner(chain.table);
      return `<button type="button" class="fm-chain-choice ${chain.id === selected?.id ? 'is-selected' : ''} ${owner.tone === 'managed' ? 'is-managed' : ''} ${empty ? 'is-empty' : ''}" data-firewall-map-chain="${e(chain.id)}" data-firewall-map-search-text="${e(search)}" aria-pressed="${chain.id === selected?.id}" ${hidden ? 'hidden' : ''}>
        <span class="fm-chain-title"><strong>${e(chain.name)}</strong>${owner.tone === 'managed' ? `<small class="fm-managed-badge">${e(owner.label)}</small>` : ''}</span>
        <span>${e(chain.family)} · ${e(chain.table)}${chain.hook ? ` · ${e(chain.hook)}` : ''}</span>
        <small>${chain.priority === null || chain.priority === undefined ? '' : `Приоритет ${e(chain.priority)} · `}${ruleCount(chain.rules.length)}${chain.policy ? ` · policy ${e(chain.policy)}` : ''}</small></button>`;
    }).join('') || '<p class="muted">На этом этапе нет базовых цепочек выбранного семейства.</p>'}${toggleButton}</div>`;
}

function firewallMapSimulator(state, chains, e) {
  const leaseMap = new Map();
  for (const item of Array.isArray(state?.leases) ? state.leases : []) {
    const ip = String(item?.ip || '').trim();
    if (!ip) continue;
    const offline = Boolean(item.offline);
    const existing = leaseMap.get(ip);
    if (existing && (!existing.offline || offline)) continue;
    leaseMap.set(ip, { ...item, ip, offline });
  }
  const leases = [...leaseMap.values()].sort((a, b) => {
    const aNamed = Boolean(String(a.customName || a.name || a.hostname || '').replace('*', '').trim() && String(a.customName || a.name || a.hostname || '').trim() !== a.ip);
    const bNamed = Boolean(String(b.customName || b.name || b.hostname || '').replace('*', '').trim() && String(b.customName || b.name || b.hostname || '').trim() !== b.ip);
    if (aNamed !== bNamed) return aNamed ? -1 : 1;
    return a.ip.localeCompare(b.ip, undefined, { numeric: true });
  });
  const selectedSource = String(state?.firewallMapSimSource || '').trim();
  const formatLeaseLabel = (item, idx) => {
    const rawName = String(item.customName || item.name || item.hostname || '').trim();
    if (state?.privacyMode) return `Устройство LAN #${idx + 1}`;
    return rawName && rawName !== '*' && rawName !== item.ip ? `${rawName} (${item.ip})` : item.ip;
  };
  const selectedIndex = leases.findIndex((item) => item.ip === selectedSource);
  const confirmedDisplay = selectedSource
    ? (selectedIndex >= 0
      ? formatLeaseLabel(leases[selectedIndex], selectedIndex)
      : (state?.privacyMode ? 'Выбранное устройство LAN' : selectedSource))
    : '';
  const hasUnconfirmedQuery = typeof state?.firewallMapSimSourceQuery === 'string' && state.firewallMapSimSourceQuery.length > 0 && !selectedSource;
  const sourceDisplayValue = hasUnconfirmedQuery ? state.firewallMapSimSourceQuery : confirmedDisplay;
  const sourceHint = String(state?.firewallMapSimSourceHint || '');
  const leaseOptions = leases.map((item, idx) => {
    const rawName = String(item.customName || item.name || item.hostname || '').trim();
    const label = formatLeaseLabel(item, idx);
    const mac = String(item.mac || '').trim();
    const sub = state?.privacyMode ? 'скрыто' : [item.ip, mac, item.note].filter(Boolean).join(' · ');
    const searchTokens = state?.privacyMode
      ? `устройство lan #${idx + 1}`
      : [item.ip, rawName, mac, item.note].filter(Boolean).join(' ').toLowerCase();
    return `<button type="button" id="fmSourceOpt${idx}" class="fm-sim-source-opt ${selectedSource === item.ip ? 'is-selected' : ''}" data-firewall-map-source-pick="${e(item.ip)}" data-firewall-map-source-label="${e(label)}" data-search="${e(searchTokens)}" role="option" aria-selected="${selectedSource === item.ip ? 'true' : 'false'}"><strong>${e(state?.privacyMode ? label : (rawName && rawName !== '*' ? rawName : item.ip))}</strong><small>${e(sub)}</small></button>`;
  }).join('');
  const loading = Boolean(state?.firewallMapSimLoading);
  const res = state?.firewallMapSimResult;
  const sim = computeFirewallMapSim(state, chains);
  const presets = ['youtube.com', 'gosuslugi.ru', '1.1.1.1'];
  let traceMarkup = '';
  if (res && !res.ok) {
    traceMarkup = `<div class="fm-sim-error" role="alert">${e(res.error || 'Не удалось проследить путь пакета')}</div>`;
  } else if (sim) {
    const extraNote = sim.res.uncertain && Array.isArray(sim.res.uncertainEarlier) && sim.res.uncertainEarlier.length
      ? `<p class="fm-sim-note">Выше есть ${ruleCount(sim.res.uncertainEarlier.length)}, зависящих от IP после DNS или порта — итоговый выбор может зависеть от контекста соединения.</p>`
      : '';
    const fixAction = !sim.xrayInterceptActive
      ? `<button type="button" class="btn warning compact" data-routing-view="intercept">Настроить перехват LAN</button>`
      : (sim.sourceExcluded || sim.killSwitchMayIntercept)
        ? `<button type="button" class="btn secondary compact" data-routing-view="intercept">Изменить список устройств</button>`
        : '';

    const xrayConditional = sim.killSwitchMayIntercept || sim.foreignShadowsRuOpenRay;
    const xrayStepHeader = sim.interceptOk
      ? '4. Правило Xray'
      : sim.killSwitchMayIntercept
        ? '4. Правило Xray · условно'
        : sim.foreignShadowsRuOpenRay
          ? '4. Правило Xray · под вопросом'
          : '4. Xray · пропущено';
    const xrayStepTitle = (sim.interceptOk || xrayConditional) ? sim.ruleName : 'Не применяется';
    const xrayStepSub = sim.interceptOk
      ? sim.ruleDetail
      : sim.killSwitchMayIntercept
        ? `Сработает, если IP окажется в @killswitch4 (${sim.ruleDetail})`
        : sim.foreignShadowsRuOpenRay
          ? `Сработает, только если сторонний перехват (${sim.foreignEarlierLabel}) пропустит пакет`
          : !sim.xrayInterceptActive
            ? `Перехват выключен · при включении сработает «${sim.ruleName}»`
            : sim.selectedModeEmpty
              ? `Список выбранных устройств пуст · иначе сработает «${sim.ruleName}»`
              : sim.sourceInExclude
                ? `Устройство в исключениях · иначе сработает «${sim.ruleName}»`
                : `Устройство не в списке перехвата · иначе сработает «${sim.ruleName}»`;
    const xrayArrowSymbol = sim.interceptOk ? '→' : (xrayConditional ? '?' : '⊘');
    const xrayArrowTitle = sim.interceptOk ? 'Передача в Xray' : (xrayConditional ? 'Зависит от PREROUTING' : 'Идёт мимо Xray');
    const xrayStepClass = sim.interceptOk ? '' : (xrayConditional ? 'is-warn' : 'is-skipped');

    traceMarkup = `<div class="fm-sim-result">
      <div class="fm-sim-verdict ${sim.verdictTone}" role="status">
        <div>
          <strong>${e(sim.verdictHeadline)}</strong>
          <span>${e(sim.verdictDetail)}</span>
        </div>
        <div class="split-actions">
          ${fixAction}
          <button type="button" class="btn secondary compact" data-firewall-map-sim-clear>Сбросить</button>
        </div>
      </div>
      <div class="fm-sim-trace" role="list" aria-label="Симуляция пути пакета для ${e(sim.res.target)}">
        <div class="fm-sim-node" role="listitem"><small>1. Источник</small><strong>${e(sim.sourceLabel)}</strong><span>Цель: ${e(sim.res.target)}</span></div>
        <span class="fm-sim-arrow" aria-hidden="true">→</span>
        <div class="fm-sim-node" role="listitem"><small>2. DNS</small><strong>${e(sim.dnsTitle)}</strong><span>${e(sim.dnsSub)}</span></div>
        <span class="fm-sim-arrow" aria-hidden="true">→</span>
        <div class="fm-sim-node ${sim.interceptOk ? 'is-ok' : 'is-warn'}" role="listitem"><small>3. Перехват LAN</small><strong>${e(sim.interceptTitle)}</strong><span>${e(sim.interceptSub)}</span></div>
        <span class="fm-sim-arrow ${sim.interceptOk ? '' : 'is-skip'}" aria-hidden="true" title="${xrayArrowTitle}">${xrayArrowSymbol}</span>
        <div class="fm-sim-node ${xrayStepClass}" role="listitem"><small>${e(xrayStepHeader)}</small><strong>${e(xrayStepTitle)}</strong><span>${e(xrayStepSub)}</span></div>
        <span class="fm-sim-arrow" aria-hidden="true">→</span>
        <div class="fm-sim-node ${sim.exitTone}" role="listitem"><small>5. Реальный выход</small><strong>${e(sim.exitTitle)}</strong><span>${e(sim.exitSub)}</span></div>
      </div>
      ${extraNote ? `<div class="fm-sim-foot">${extraNote}</div>` : ''}
    </div>`;
  }
  return `<section class="fm-simulator" aria-label="Проверка пути конкретного пакета">
    <div class="fm-sim-head">
      <div>
        <h3>Проверить путь пакета на карте</h3>
        <span>Введите сайт или IP — подсветим реальный маршрут прямо на схеме ниже: через DNS, перехват Netfilter и правила Xray.</span>
      </div>
      <div class="fm-sim-presets" aria-label="Примеры проверки">
        ${presets.map((sample) => `<button type="button" class="fm-sim-chip ${state?.firewallMapSimTarget === sample ? 'is-active' : ''}" data-firewall-map-sim-preset="${e(sample)}">${e(sample)}</button>`).join('')}
      </div>
    </div>
    <form id="firewallMapSimForm" class="fm-sim-form">
      <input id="firewallMapSimTarget" type="text" autocomplete="off" spellcheck="false" placeholder="Например: youtube.com, gosuslugi.ru или 1.1.1.1" value="${e(state?.firewallMapSimTarget || '')}" aria-label="Домен или IP-адрес для проверки пути">
      <div class="fm-sim-source-wrap" data-firewall-map-source-wrap>
        <input id="firewallMapSimSource" type="text" autocomplete="off" spellcheck="false" placeholder="Любое устройство LAN (поиск по IP или имени)" value="${e(sourceDisplayValue)}" data-selected-ip="${e(selectedSource)}" aria-label="Устройство локальной сети (поиск по IP или имени)" role="combobox" aria-expanded="false" aria-autocomplete="list" aria-controls="firewallMapSimSourceList">
        ${(selectedSource || hasUnconfirmedQuery) ? `<button type="button" class="fm-sim-source-clear" data-firewall-map-source-clear title="Сбросить устройство" aria-label="Сбросить устройство">×</button>` : ''}
        <div id="firewallMapSimSourceList" class="fm-sim-source-list" role="listbox" hidden>
          <button type="button" id="fmSourceOptAll" class="fm-sim-source-opt ${!selectedSource ? 'is-selected' : ''}" data-firewall-map-source-pick="" data-firewall-map-source-label="" data-search="любое устройство lan all" role="option" aria-selected="${!selectedSource ? 'true' : 'false'}"><strong>Любое устройство LAN</strong><small>Общие правила для всей сети</small></button>
          ${leaseOptions}
          <div class="fm-sim-source-empty" data-firewall-map-source-empty hidden>Устройство не найдено — введите IPv4 вручную или очистите поле</div>
        </div>
        <div class="fm-sim-source-hint" data-firewall-map-source-hint role="status" ${sourceHint ? '' : 'hidden'}>${e(sourceHint)}</div>
      </div>
      <button type="submit" class="btn primary compact ${loading ? 'is-busy' : ''}" ${loading ? 'disabled' : ''}>${loading ? 'Проверяю…' : 'Показать на карте'}</button>
    </form>
    ${traceMarkup}
  </section>`;
}

function firewallMapChainDetail(state, chain, e) {
  if (!chain) return '<section class="fm-chain-detail"><p class="muted">Выберите цепочку для просмотра правил.</p></section>';
  const limit = Number.isSafeInteger(state.firewallMapRuleLimit) && state.firewallMapRuleLimit>0 ? state.firewallMapRuleLimit : 200;
  const visible = chain.rules.slice(0,limit);
  return `<section class="fm-chain-detail" aria-label="Правила выбранной цепочки">
    <div class="fm-section-head"><div><h3>${e(chain.name)}</h3><span>${e(chain.family)} · ${e(chain.table)}${chain.hook?` · ${e(chain.hook)}`:''}${chain.policy?` · policy ${e(chain.policy)}`:''}</span></div>
      ${state.firewallMapTrail?.length?'<button type="button" class="btn secondary compact" data-firewall-map-back>Назад к цепочке</button>':''}</div>
    <p class="muted">Правила в порядке ядра · показано ${visible.length} из ${chain.rules.length}</p>
    <div class="fm-rules">${visible.map((rule,index)=>{
      const text = firewallMapRuleText(rule);
      return `<article class="fm-rule"><div class="fm-rule-heading"><span class="fm-rule-number">${index+1}</span><strong>${e(rule.comment || text.actions[0] || 'Правило')}</strong><small>handle ${e(rule.handle || '—')}</small></div>
        <div class="fm-rule-conditions">${text.conditions.length?text.conditions.map(item=>`<span>${e(item)}</span>`).join(''):'<span>Без дополнительных условий</span>'}</div>
        <div class="fm-rule-actions">${text.actions.map(item=>`<span>${e(item)}</span>`).join('') || '<span>Продолжить обработку</span>'}</div>
        <div class="fm-rule-footer"><span title="Счётчики этого правила">${e(firewallMapCounter(rule.packets))} пакетов · ${e(firewallMapCounter(rule.bytes))} байт</span>
          ${(rule.targets||[]).map(target=>`<button type="button" class="btn secondary compact" data-firewall-map-chain="${e(target.id)}" data-firewall-map-from="${e(chain.id)}" ${target.exists?'':'disabled'} title="${target.kind==='goto'?'Переход без возврата в текущую цепочку':'Вызов дочерней цепочки'}">${e(target.kind)} → ${e(target.name)}${target.exists?'':' · нет в снимке'}</button>`).join('')}</div>
        <details><summary>Выражения nftables</summary><pre>${e(JSON.stringify(rule.expr,null,2))}</pre></details></article>`;
    }).join('') || '<p class="muted">Цепочка пуста. Для базовой цепочки действует её policy; дочерняя возвращает управление вызывающей цепочке.</p>'}</div>
    ${visible.length<chain.rules.length?'<button type="button" class="btn secondary" data-firewall-map-more>Показать ещё правила</button>':''}
  </section>`;
}
