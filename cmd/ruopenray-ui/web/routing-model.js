import { countryFlagMarkup, flagForCountry, serverDisplayName, serverLocation } from './server-location.js';
import { isFragmentOutboundTag } from './outbound-tags.js';
import { displayRouteDomainValues } from './routing-values.js';
import { isDefaultRoute } from './routing-order.js';
import { proxyDisplayName } from './proxy-label.js';

const privateBypassValues = new Set([
  'geoip:private',
  '0.0.0.0/8',
  '10.0.0.0/8',
  '100.64.0.0/10',
  '127.0.0.0/8',
  '169.254.0.0/16',
  '172.16.0.0/12',
  '192.168.0.0/16',
  '224.0.0.0/3',
  '::1/128',
  'fc00::/7',
  'fe80::/10'
]);
const amneziaDirectOutboundTag = 'ruopenray-amnezia-direct';

export function createRoutingModel({ state, managedRouteTags, routeBundles, routeKinds, routePresets, proxyOutbounds, checkForTag, checkLabel, outboundAddress, persistRouteNames }) {
  function routeRules() {
    if (!state.config.routing || typeof state.config.routing !== 'object') state.config.routing = {};
    if (!Array.isArray(state.config.routing.rules)) state.config.routing.rules = [];
    return state.config.routing.rules;
  }
  
  function routeBalancers() {
    if (!state.config.routing || typeof state.config.routing !== 'object') state.config.routing = {};
    if (!Array.isArray(state.config.routing.balancers)) state.config.routing.balancers = [];
    return state.config.routing.balancers;
  }
  
  function outboundOptions() {
    const names = new Set(['proxy', 'direct', 'block']);
    for (const outbound of Array.isArray(state.config.outbounds) ? state.config.outbounds : []) {
      if (outbound?.tag && !isFragmentOutboundTag(outbound.tag)) names.add(outbound.tag);
    }
    for (const pool of Array.isArray(state.subscriptionPools) ? state.subscriptionPools : []) {
      if (pool?.tag) names.add(pool.tag);
    }
    names.delete('dns-out');
    names.delete('ruopenray-api');
    return [...names];
  }
  
  function balancerOptions() {
    return routeBalancers().map((item) => item?.tag).filter(Boolean);
  }

  function outboundByTag(tag) {
    return (Array.isArray(state.config.outbounds) ? state.config.outbounds : [])
      .find((outbound) => outbound?.tag === tag) || null;
  }

  function subscriptionPoolByTag(tag) {
    return (Array.isArray(state.subscriptionPools) ? state.subscriptionPools : [])
      .find((pool) => pool?.tag === tag) || null;
  }

  function routeTargetOutbound(tag) {
    return outboundByTag(tag) || subscriptionPoolByTag(tag)?.activeCandidate || null;
  }

  function selectedAmneziaProfiles() {
    const clientConfig = state.amneziaStatus?.clientConfig || {};
    const profiles = clientConfig.profiles || {};
    const items = Array.isArray(profiles.items) ? profiles.items : [];
    const selected = Array.isArray(profiles.selectedIds) && profiles.selectedIds.length
      ? profiles.selectedIds
      : Array.isArray(state.amneziaSelectedProfileIds) ? state.amneziaSelectedProfileIds : [];
    const byId = new Map(items.map((item) => [item.id, item]));
    const ordered = selected.map((id) => byId.get(id)).filter(Boolean);
    const fallback = items.filter((item) => item.selected || item.active);
    const profilesList = ordered.length ? ordered : fallback;
    if (!profilesList.length && clientConfig.exists) {
      const id = profiles.activeId || selected[0] || state.amneziaProfileId || 'active';
      const endpoint = String(clientConfig.peer?.endpoint || '').split(':')[0];
      return [{
        id,
        name: clientConfig.name || endpoint || state.amneziaProfileName || 'AmneziaWG',
        summary: clientConfig.summary || '',
        peer: clientConfig.peer || {},
        interface: clientConfig.interface || {},
        active: true,
        selected: true,
      }];
    }
    const seen = new Set();
    return profilesList.filter((item) => item?.id && !seen.has(item.id) && seen.add(item.id));
  }

  function amneziaProfileById(id) {
    return selectedAmneziaProfiles().find((item) => item.id === id) ||
      (Array.isArray(state.amneziaStatus?.clientConfig?.profiles?.items) ? state.amneziaStatus.clientConfig.profiles.items : [])
        .find((item) => item.id === id) || null;
  }

  function amneziaDirectTag(profileId = '') {
    return `${amneziaDirectOutboundTag}:${profileId || 'active'}`;
  }

  function isAmneziaDirectTag(tag) {
    return String(tag || '') === amneziaDirectOutboundTag || String(tag || '').startsWith(`${amneziaDirectOutboundTag}:`);
  }

  function amneziaProfileTargetLabel(profile) {
    return `AWG - ${profile?.name || profile?.summary || profile?.id || 'AmneziaWG'}`;
  }

  function isProxyTargetTag(tag) {
    if (isAmneziaDirectTag(tag) || ['proxy', 'direct', 'block', 'dns-out'].includes(tag) || isFragmentOutboundTag(tag)) return false;
    const outbound = routeTargetOutbound(tag);
    if (!outbound) return false;
    return !['freedom', 'blackhole', 'dns'].includes(outbound?.protocol);
  }

  function routeTargetOptionLabel(tag) {
    if (isAmneziaDirectTag(tag)) {
      const profileId = String(tag || '').split(':').slice(1).join(':');
      return amneziaProfileTargetLabel(amneziaProfileById(profileId));
    }
    if (tag === 'out-amnezia') {
      return `Xray -> ${amneziaProfileTargetLabel(selectedAmneziaProfiles()[0])}`;
    }
    const systemLabels = {
      proxy: 'Xray - основной',
      direct: 'Напрямую',
      block: 'Блокировать',
      'dns-out': 'DNS Xray',
    };
    if (systemLabels[tag]) return systemLabels[tag];
    if (!isProxyTargetTag(tag)) return proxyDisplayName(readableRouteTag(tag));
    const pool = subscriptionPoolByTag(tag);
    const outbound = routeTargetOutbound(tag);
    const meta = state.serverMeta?.[tag] || {};
    const location = serverLocation(outbound, meta);
    const flag = flagForCountry(location.code);
    const readable = readableRouteTag(tag);
    const name = proxyDisplayName(readable === tag ? serverDisplayName(outbound, meta) : readable);
    const suffix = pool
      ? ` · подписка${pool.activeCandidate?.tag ? `: ${proxyDisplayName(pool.activeCandidate.tag)}` : pool.activeMissing ? ': активный удален' : ''}`
      : '';
    return `Xray - ${flag ? `${flag} ` : ''}${name}${suffix}`;
  }
  
  function routeTargetOptions() {
    return [
      ...selectedAmneziaProfiles().map((profile) => ({ value: `outbound:${amneziaDirectTag(profile.id)}`, label: amneziaProfileTargetLabel(profile) })),
      ...outboundOptions().map((tag) => ({ value: `outbound:${tag}`, label: routeTargetOptionLabel(tag) })),
      ...balancerOptions().map((tag) => ({ value: `balancer:${tag}`, label: `Балансировщик · ${proxyDisplayName(tag)}` }))
    ];
  }
  
  function routeTargetFlagMarkup(encodedTarget) {
    const [type, ...parts] = String(encodedTarget || '').split(':');
    const tag = parts.join(':');
    const icons = {
      proxy: '<path d="M12 3 4 6v6c0 5 8 9 8 9s8-4 8-9V6l-8-3Z"/><path d="m8 12 3 3 5-6"/>',
      direct: '<circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3c5 5 5 13 0 18-5-5-5-13 0-18Z"/>',
      block: '<circle cx="12" cy="12" r="9"/><path d="m6 6 12 12"/>',
      balancer: '<path d="M12 3v6M5 15v-3h14v3"/><rect x="2" y="15" width="6" height="6" rx="1"/><rect x="16" y="15" width="6" height="6" rx="1"/>',
    };
    const iconTag = tag === 'direct-b4' ? 'direct' : tag;
    const icon = type === 'balancer' ? icons.balancer : type === 'outbound' && Object.hasOwn(icons, iconTag) ? icons[iconTag] : '';
    if (icon) return `<svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${icon}</svg>`;
    if (type !== 'outbound') return '';
    if (!isProxyTargetTag(tag)) return '';
    const location = serverLocation(routeTargetOutbound(tag), state.serverMeta?.[tag] || {});
    return countryFlagMarkup(location.code);
  }

  function routeTargetStatus(encodedTarget) {
    const [type, ...parts] = String(encodedTarget || '').split(':');
    if (type !== 'outbound') return null;
    const tag = parts.join(':');
    if (!isProxyTargetTag(tag)) return null;
    const check = checkForTag(tag);
    if (!check) return { tone: 'unknown', label: 'не проверялся' };
    if (check.ok) return { tone: 'ok', label: checkLabel(check) || 'работает' };
    return { tone: 'bad', label: checkLabel(check) || 'нет ответа' };
  }
  
  function encodedRouteTarget(rule) {
    if (!rule?.outboundTag && rule?.balancerTag) return `balancer:${rule.balancerTag}`;
    return `outbound:${rule?.outboundTag || 'proxy'}`;
  }
  
  function splitRouteValues(value) {
    return String(value || '')
      .split(/[\n,]+/)
      .map((item) => item.trim())
      .filter(Boolean);
  }

  function routeTarget(rule) {
    if (isDefaultRoute(rule)) return { kind: 'default', values: ['все, что не совпало выше'] };
    if (Array.isArray(rule.domain) && rule.domain.length) return { kind: 'domain', values: rule.domain };
    if (Array.isArray(rule.ip) && rule.ip.length) return { kind: 'ip', values: rule.ip };
    if (Array.isArray(rule.source) && rule.source.length) return { kind: 'source', values: rule.source };
    if (Array.isArray(rule.inboundTag) && rule.inboundTag.length) return { kind: 'inboundTag', values: rule.inboundTag };
    if (Array.isArray(rule.protocol) && rule.protocol.length) return { kind: 'protocol', values: rule.protocol };
    if (rule.port) return { kind: 'port', values: [rule.port] };
    return { kind: 'other', values: ['особое правило'] };
  }
  
  function legacyRouteRuleKey(rule) {
    const { kind, values } = routeTarget(rule || {});
    return JSON.stringify({ type: rule?.type || 'field', outboundTag: rule?.outboundTag || '',
      balancerTag: rule?.balancerTag || '', network: rule?.network || '', kind, values });
  }

  function routeRuleKey(rule) {
    if (rule?.ruleTag && (rule.ruleTag.startsWith('ruopenray-rule:') || state.routeNames?.[`@group:${rule.ruleTag}`])) return `@rule:${rule.ruleTag}`;
    return JSON.stringify(rule || {}, (_, value) => {
      if (!value || Array.isArray(value) || typeof value !== 'object') return value;
      return Object.fromEntries(Object.keys(value).sort().map((key) => [key, value[key]]));
    });
  }

  function savedRouteRuleName(rule) {
    if (!state.routeNames) return '';
    const key = routeRuleKey(rule);
    if (Object.hasOwn(state.routeNames, key)) return state.routeNames[key];
    const legacy = legacyRouteRuleKey(rule);
    return Object.hasOwn(state.routeNames, legacy) ? state.routeNames[legacy] : '';
  }
  
  function saveRouteNames() {
    if (typeof persistRouteNames === 'function') persistRouteNames(state.routeNames);
  }
  
  function compactRouteValue(value) {
    return String(value || '')
      .replace(/^domain:/, '')
      .replace(/^regexp:/, '')
      .replace(/^full:/, '')
      .replace(/^geosite:/, 'geosite:')
      .replace(/^geoip:/, 'geoip:')
      .replace(/^ext:"?([^":]+).*$/i, '$1')
      .replace(/\\/g, '')
      .trim();
  }
  
  function readableRouteTag(tag) {
    if (isFragmentOutboundTag(tag)) return 'Фрагментация TLS (служебно)';
    if (isAmneziaDirectTag(tag)) return routeTargetOptionLabel(tag);
    return managedRouteTags[String(tag || '')] || String(tag || '');
  }
  
  function routeTagValue(value, kind = '') {
    const raw = String(value || '');
    const readable = readableRouteTag(raw);
    if (readable === raw) return raw;
    return kind === 'full' ? `${readable} (${raw})` : readable;
  }
  
  function routeHasInbound(rule, tag) {
    return Array.isArray(rule?.inboundTag) && rule.inboundTag.includes(tag);
  }

  function isPrivateBypassValue(value) {
    return privateBypassValues.has(String(value || '').trim().toLowerCase());
  }

  function isTransparentLocalBypassRoute(rule) {
    const ips = Array.isArray(rule?.ip) ? rule.ip : [];
    const hasUserTargets = Boolean(
      (Array.isArray(rule?.domain) && rule.domain.length) ||
      (Array.isArray(rule?.source) && rule.source.length) ||
      rule?.port ||
      rule?.balancerTag
    );
    return rule?.outboundTag === 'direct' &&
      routeHasInbound(rule, 'transparent_ipv4') &&
      ips.length > 0 &&
      !hasUserTargets &&
      ips.every(isPrivateBypassValue);
  }

  function isTransparentCatchAllRoute(rule) {
    if (!routeHasInbound(rule, 'transparent_ipv4')) return false;
    return !(
      (Array.isArray(rule?.domain) && rule.domain.length) ||
      (Array.isArray(rule?.ip) && rule.ip.length) ||
      (Array.isArray(rule?.source) && rule.source.length) ||
      rule?.network ||
      rule?.port ||
      rule?.balancerTag
    );
  }
  
  function isRuOpenRayManagedRoute(rule) {
    if (!rule) return false;
    if (rule.outboundTag === 'ruopenray-api' && routeHasInbound(rule, 'ruopenray-api')) return true;
    if (rule.outboundTag === 'dns-out' && routeHasInbound(rule, 'ruopenray_dns_in')) return true;
    if (rule.outboundTag === 'dns-out' && String(rule.port || '') === '53') return true;
    if (isTransparentLocalBypassRoute(rule)) return true;
    if (isTransparentCatchAllRoute(rule)) return true;
    return false;
  }
  
  function managedRouteName(rule) {
    if (rule.outboundTag === 'ruopenray-api' && routeHasInbound(rule, 'ruopenray-api')) return 'Статистика Xray';
    if (rule.outboundTag === 'dns-out' && routeHasInbound(rule, 'ruopenray_dns_in')) return 'DNS через RuOpenRay';
    if (rule.outboundTag === 'dns-out' && String(rule.port || '') === '53') return 'DNS-запросы на Xray';
    if (isTransparentLocalBypassRoute(rule)) return 'Локальная сеть и роутер напрямую';
    if (isTransparentCatchAllRoute(rule)) return 'Лишнее правило перехвата LAN';
    return '';
  }
  
  function managedRouteDetail(rule) {
    if (rule.outboundTag === 'ruopenray-api' && routeHasInbound(rule, 'ruopenray-api')) return 'Служебный маршрут для локального Xray StatsService API';
    if (rule.outboundTag === 'dns-out' && routeHasInbound(rule, 'ruopenray_dns_in')) return 'Служебный маршрут: DNS с 127.0.0.1:10535 отправляется в DNS-выход Xray';
    if (rule.outboundTag === 'dns-out' && String(rule.port || '') === '53') return 'Служебный маршрут для DNS-запросов';
    if (isTransparentLocalBypassRoute(rule)) return 'Когда firewall перехватил LAN-пакет и отправил его в transparent_ipv4, это правило пропускает локальные и приватные адреса напрямую, чтобы не ломать доступ к роутеру и домашней сети.';
    if (isTransparentCatchAllRoute(rule)) return 'Это старое или ручное правило отправляет весь LAN-трафик из transparent inbound сразу в один outbound и мешает обычным правилам Xray. Подготовка черновика перехвата удалит его.';
    return '';
  }
  
  function guessRouteRuleName(rule, info) {
    const target = routeTarget(rule || {});
    const raw = target.values.join(' ').toLowerCase();
    const first = compactRouteValue(target.values[0]);
    const managedName = managedRouteName(rule || {});
    if (managedName) return managedName;
    if (raw.includes('geoip:private') || raw.includes('10.0.0.0/8') || raw.includes('192.168.0.0/16') || raw.includes('172.16.0.0/12')) return 'Локальная сеть';
    if (raw.includes('antifilter')) return 'Antifilter community';
    if (raw.includes('discord')) return rule.network === 'udp' ? 'Discord UDP' : 'Discord';
    if (raw.includes('telegram') || raw.includes('91.108.') || raw.includes('149.154.')) return rule.network === 'udp' ? 'Telegram calls' : 'Telegram';
    if (raw.includes('nintendo')) return 'Nintendo eShop';
    if (raw.includes('openai') || raw.includes('chatgpt')) return 'ChatGPT / OpenAI';
    if (raw.includes('gemini') || raw.includes('ai.google')) return 'Google AI';
    if (raw.includes('youtube') || raw.includes('googlevideo') || raw.includes('ytimg')) return 'YouTube';
    if (raw.includes('cloudflare') || raw.includes('104.16.0.0/12') || raw.includes('188.114.96.0/20')) return 'Cloudflare UDP';
    if (raw.includes('66.22.192.0/18')) return 'Discord voice';
    if (target.kind === 'default') return 'Остальной трафик';
    if (target.kind === 'source') return `Устройство ${first}`;
    if (target.kind === 'port') return `Порты ${first}`;
    if (target.kind === 'protocol') return raw.includes('bittorrent') ? 'BitTorrent' : `Протокол ${first}`;
    if (target.kind === 'inboundTag') return `Входящий поток ${routeTagValue(first)}`;
    if (first) return first.length > 42 ? `${first.slice(0, 42)}…` : first;
    return info?.kind || 'Правило маршрутизации';
  }
  
  function routeRuleName(rule, info) {
    const saved = savedRouteRuleName(rule);
    return saved || guessRouteRuleName(rule, info);
  }
  
  function setRouteRuleName(rule, name) {
    const key = routeRuleKey(rule);
    const cleanName = String(name || '').trim();
    if (cleanName) state.routeNames[key] = cleanName;
    else delete state.routeNames[key];
    saveRouteNames();
  }
  
  function copyRouteRuleName(fromRule, toRule) {
    const oldKey = routeRuleKey(fromRule);
    const name = savedRouteRuleName(fromRule);
    if (!name) return;
    state.routeNames[routeRuleKey(toRule)] = name;
    if (oldKey !== routeRuleKey(toRule)) delete state.routeNames[oldKey];
    saveRouteNames();
  }
  
  function describeRouteRule(rule) {
    const target = routeTarget(rule || {});
    const displayValues = target.kind === 'domain' ? displayRouteDomainValues(target.values) : target.values;
    const values = displayValues.map((value) => target.kind === 'inboundTag' ? routeTagValue(value) : value).join(', ');
    const fullValues = displayValues.map((value) => target.kind === 'inboundTag' ? routeTagValue(value, 'full') : value).join(', ');
    const network = rule.network ? ` · ${rule.network}` : '';
    const outbound = !rule.outboundTag && rule.balancerTag
      ? `Балансировщик · ${proxyDisplayName(rule.balancerTag)}`
      : proxyDisplayName(readableRouteTag(rule.outboundTag || 'не задано'), state.serverMeta?.[rule.outboundTag]);
    const managedDetail = managedRouteDetail(rule || {});
    if (target.kind === 'default') {
      return {
        kind: routeKinds.default || 'Остальной трафик',
        value: 'если правила выше не совпали',
        fullValue: 'catch-all правило Xray',
        outbound,
        detail: managedDetail || 'default / catch-all'
      };
    }
    return {
      kind: routeKinds[target.kind] || 'Другое',
      value: values.length > 96 ? `${values.slice(0, 96)}…` : values,
      fullValue: fullValues,
      outbound,
      detail: managedDetail || `${rule.type || 'field'}${network}`
    };
  }
  
  function routeStats() {
    const stats = { proxy: 0, direct: 0, block: 0, other: 0 };
    for (const rule of routeRules()) {
      const category = routeCategoryForRule(rule);
      stats[category] = (stats[category] || 0) + 1;
    }
    return stats;
  }
  
  function routeSectionDefinitions(stats = routeStats()) {
    return [
      { id: 'proxy', title: 'Через proxy', count: stats.proxy, detail: 'Сайты и устройства через сервер' },
      { id: 'direct', title: 'Напрямую', count: stats.direct, detail: 'Обход прокси и локальная сеть' },
      { id: 'block', title: 'Блокировка', count: stats.block, detail: 'Остановленные направления' },
      { id: 'other', title: 'Другое', count: stats.other, detail: 'DNS, API и особые маршруты' }
    ];
  }
  
  let cachedProxyTagsOutbounds = null;
  let cachedProxyTagsPools = null;
  let cachedProxyTagsSet = null;

  function currentProxyTagsSet() {
    const outbounds = state.config?.outbounds || null;
    const pools = state.subscriptionPools || null;
    if (cachedProxyTagsSet && cachedProxyTagsOutbounds === outbounds && cachedProxyTagsPools === pools) {
      return cachedProxyTagsSet;
    }
    const set = new Set(['proxy']);
    for (const item of proxyOutbounds()) {
      if (item?.tag) set.add(item.tag);
    }
    for (const pool of Array.isArray(pools) ? pools : []) {
      if (pool?.tag) set.add(pool.tag);
    }
    cachedProxyTagsOutbounds = outbounds;
    cachedProxyTagsPools = pools;
    cachedProxyTagsSet = set;
    return set;
  }

  let cachedStaticPresetSources = null;
  function staticPresetSourceByJson() {
    if (cachedStaticPresetSources) return cachedStaticPresetSources;
    const map = new Map();
    for (const preset of Object.values(routePresets || {})) {
      if (preset?.rule) {
        const key = JSON.stringify(preset.rule);
        if (!map.has(key)) map.set(key, `Подборка: ${preset.title}`);
      }
    }
    for (const bundle of Object.values(routeBundles || {})) {
      for (const item of bundle?.rules || []) {
        const key = JSON.stringify(item);
        if (!map.has(key)) map.set(key, `Подборка: ${bundle.title}`);
      }
    }
    cachedStaticPresetSources = map;
    return map;
  }

  function routeCategoryForRule(rule) {
    if (isRuOpenRayManagedRoute(rule)) return 'other';
    if (!rule?.outboundTag && rule?.balancerTag) return 'proxy';
    const outbound = rule?.outboundTag || '';
    if (isAmneziaDirectTag(outbound)) return 'other';
    if (currentProxyTagsSet().has(outbound)) return 'proxy';
    if (outbound === 'direct' || outbound === 'direct-b4') return 'direct';
    if (outbound === 'block') return 'block';
    return 'other';
  }

  function routeRuleSource(rule) {
    if (isRuOpenRayManagedRoute(rule)) return 'Служебное правило RuOpenRay';
    const staticSources = staticPresetSourceByJson();
    if (staticSources.size > 0) {
      const matched = staticSources.get(JSON.stringify(rule || {}));
      if (matched) return matched;
    }
    if (Array.isArray(rule?.source) && rule.source.length) return 'Устройство LAN';
    if (savedRouteRuleName(rule)) return 'Пользовательское правило';
    return 'Из профиля';
  }
  
  function routeStatsFor(rules) {
    const stats = { proxy: 0, direct: 0, block: 0, other: 0 };
    for (const rule of rules || []) {
      const category = routeCategoryForRule(rule);
      stats[category] = (stats[category] || 0) + 1;
    }
    return stats;
  }

  return {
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
    saveRouteNames,
    compactRouteValue,
    readableRouteTag,
    routeTagValue,
    routeHasInbound,
    isDefaultRoute,
    isRuOpenRayManagedRoute,
    managedRouteName,
    managedRouteDetail,
    guessRouteRuleName,
    routeRuleName,
    setRouteRuleName,
    copyRouteRuleName,
    describeRouteRule,
    routeStats,
    routeSectionDefinitions,
    routeCategoryForRule,
    routeRuleSource,
    routeStatsFor
  };
}
