import { inferredCountryForOutbound } from './server-location.js';
import { proxyDisplayName } from './proxy-label.js';

export function createImportActions({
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
}) {
  async function importLink() {
    const result = await request('/api/import', {
      method: 'POST',
      body: JSON.stringify({ link: state.importLink, profileName: state.profileName, outboundTag: state.importOutboundTag })
    });
    if (result?.ok === false || !result?.outbound) {
      throw new Error(result?.error || 'Не удалось импортировать ссылку');
    }
    await persistInferredServerMeta([result.outbound], { forcedCountry: state.importCountry });
    state.message = `Импортирован ${result.outbound.protocol} в профиль ${result.profile}`;
    state.importLink = '';
    state.importOutboundTag = '';
    state.importCountry = '';
    state.importCountrySearch = '';
    state.importPreview = null;
    state.importDialog = '';
    await refresh();
  }

  function serverImportOutbound() {
    if (!state.importPreview?.outbound) return null;
    const outbound = JSON.parse(JSON.stringify(state.importPreview.outbound));
    const tag = String(state.importOutboundTag || '').trim();
    if (tag) outbound.tag = tag;
    return outbound;
  }

  function serverImportPreviewItem() {
    if (!state.importPreview?.items?.length) return null;
    const item = { ...state.importPreview.items[0] };
    const tag = String(state.importOutboundTag || '').trim();
    if (tag) item.tag = tag;
    return item;
  }

  function activeProfileName() {
    return (Array.isArray(state.profiles) ? state.profiles : []).find((profile) => profile.active)?.name || 'default';
  }

  function mergeOutboundsIntoConfig(config, outbounds) {
    const next = JSON.parse(JSON.stringify(config || {}));
    const imported = outbounds.filter(Boolean).map((outbound) => JSON.parse(JSON.stringify(outbound)));
    const tags = new Set(imported.map((outbound) => outbound?.tag).filter(Boolean));
    const existing = Array.isArray(next.outbounds) ? next.outbounds.filter((outbound) => !tags.has(outbound?.tag)) : [];
    const regular = existing.filter((outbound) => !isSystemOutbound(outbound));
    const system = existing.filter((outbound) => isSystemOutbound(outbound));
    next.outbounds = [...imported, ...regular, ...system];
    return next;
  }

  function slugTag(value, fallback = 'subscription-auto') {
    const clean = String(value || '')
      .toLowerCase()
      .replace(/^https?:\/\//, '')
      .replace(/[^a-z0-9_-]+/g, '-')
      .replace(/^-+|-+$/g, '')
      .slice(0, 48);
    return clean || fallback;
  }

  function suggestedSubscriptionBalancerTag() {
    if (state.subscriptionBalancerTag?.trim()) return slugTag(state.subscriptionBalancerTag);
    // The path, user info and query often contain a subscription token.
    let host = '';
    try { host = new URL(state.subscriptionUrl).hostname; } catch { /* URL still being entered */ }
    const base = slugTag(state.profileName || state.subscriptionPreview?.items?.[0]?.tag, slugTag(host));
    const taken = new Set([...(state.subscriptionPools || []), ...(state.config?.outbounds || [])].map(item => item?.tag));
    let tag = base;
    for (let n = 2; taken.has(tag); n++) tag = base.slice(0, 47 - String(n).length) + '-' + n;
    return tag;
  }

  function subscriptionUrlWithAuth() {
    const raw = String(state.subscriptionUrl || '').trim();
    if (!raw || !state.subscriptionAuthEnabled) return raw;
    const user = String(state.subscriptionAuthUser || '');
    const password = String(state.subscriptionAuthPassword || '');
    if (!user && !password) return raw;
    try {
      const parsed = new URL(raw);
      if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') return raw;
      parsed.username = user;
      parsed.password = password;
      return parsed.toString();
    } catch {
      return raw;
    }
  }

  function isCatchAllRoute(rule) {
    if (!rule) return false;
    const hasTarget = Boolean(rule.outboundTag || rule.balancerTag);
    if (!hasTarget) return false;
    const metadata = new Set(['type', 'ruleTag', 'domainMatcher', 'outboundTag', 'balancerTag', 'network', 'port']);
    const conditions = new Set(['domain', 'ip', 'source', 'inboundTag', 'protocol', 'user', 'attrs', 'sourcePort']);
    const hasValue = (value) => Array.isArray(value) ? value.length > 0
      : value && typeof value === 'object' ? Object.keys(value).length > 0
      : value !== undefined && value !== null && String(value).trim() !== '';
    for (const [key, value] of Object.entries(rule)) {
      if (conditions.has(key)) {
        if (hasValue(value)) return false;
      } else if (!metadata.has(key)) {
        // An unfamiliar matching field must not become an unrestricted route.
        return false;
      }
    }
    const network = typeof rule.network === 'string' ? rule.network.trim().toLowerCase().replaceAll(' ', '') : rule.network;
    if (network !== undefined && network !== null && network !== '' && network !== 'tcp,udp' && network !== 'udp,tcp') return false;
    const port = String(rule.port ?? '').trim();
    return port === '' || port === '0-65535';
  }

  function isTransparentMainProxyRoute(rule) {
    if (!rule || !rule.outboundTag || rule.balancerTag) return false;
    const inbound = Array.isArray(rule.inboundTag) ? rule.inboundTag : (rule.inboundTag ? [rule.inboundTag] : []);
    if (!inbound.length || !inbound.every((tag) => tag === 'transparent_ipv4')) return false;
    const withoutInbound = { ...rule };
    delete withoutInbound.inboundTag;
    return isCatchAllRoute(withoutInbound);
  }

  function setActiveProxyDraft(tag) {
    const defaultRule = { type: 'field', network: 'tcp,udp', outboundTag: tag };
    const rules = routeRules();
    let changedExisting = 0;
    let addedCatchAll = 0;
    if (!rules.length) {
      setRoutingDraft([defaultRule]);
      addedCatchAll = 1;
    } else {
      let matched = 0;
      const nextRules = rules.map((rule) => {
        if (isCatchAllRoute(rule) || isTransparentMainProxyRoute(rule) || rule?.outboundTag === 'proxy') {
          matched += 1;
          if (rule.outboundTag !== tag || rule.balancerTag) changedExisting += 1;
          const next = { ...rule, outboundTag: tag };
          delete next.balancerTag;
          return next;
        }
        return rule;
      });
      addedCatchAll = matched ? 0 : 1;
      setRoutingDraft(matched ? nextRules : [...rules, defaultRule]);
    }
    setActiveServerTag(tag);
    return { changedExisting, addedCatchAll };
  }

  function setActiveProxyBalancerDraft(tag) {
    const defaultRule = { type: 'field', balancerTag: tag };
    const rules = routeRules();
    const currentTag = activeProxyTag();
    const switchable = new Set(['proxy', currentTag].filter(Boolean));
    if (!rules.length) {
      setRoutingDraft([defaultRule]);
    } else {
      let changed = 0;
      const nextRules = rules.map((rule) => {
        if (isCatchAllRoute(rule)) {
          changed += 1;
          const next = { ...rule, balancerTag: tag };
          delete next.outboundTag;
          return next;
        }
        if (rule?.balancerTag === tag) return rule;
        if (rule?.outboundTag && switchable.has(rule.outboundTag)) {
          changed += 1;
          const next = { ...rule, balancerTag: tag };
          delete next.outboundTag;
          return next;
        }
        return rule;
      });
      setRoutingDraft(changed ? nextRules : [...rules, defaultRule]);
    }
    setActiveServerTag('');
  }

  async function saveCurrentProfileConfig() {
    const name = activeProfileName();
    await request('/api/profiles', {
      method: 'POST',
      body: JSON.stringify({ name, config: state.config })
    });
    const activated = await request('/api/profiles/activate', { method: 'POST', body: JSON.stringify({ name }) });
    if (activated && typeof activated.activeRevision === 'string') {
      state.activeConfigRevision = activated.activeRevision;
    }
  }

  async function persistInferredServerMeta(outbounds = [], { tagMap = {}, forcedCountry = '' } = {}) {
    if (typeof persistServerMeta !== 'function') return 0;
    const nextMeta = { ...(state.serverMeta || {}) };
    let changed = 0;
    for (const outbound of outbounds || []) {
      if (!outbound?.tag) continue;
      const targetTag = tagMap[outbound.tag] || outbound.tag;
      const current = nextMeta[targetTag] || {};
      if (current.country && !forcedCountry) continue;
      const country = forcedCountry || inferredCountryForOutbound(outbound, current);
      if (!country) continue;
      nextMeta[targetTag] = { ...current, country };
      changed += 1;
    }
    if (!changed) return 0;
    state.serverMeta = nextMeta;
    await persistServerMeta(nextMeta);
    return changed;
  }

  async function importToCurrent(makeActive = false) {
    if (!state.importPreview?.outbound) await previewImport();
    const outbound = serverImportOutbound();
    if (!outbound) return;
    syncConfig(mergeOutboundsIntoConfig(state.config, [outbound]));
    await persistInferredServerMeta([outbound], { forcedCountry: state.importCountry });
    if (makeActive) setActiveProxyDraft(outbound.tag);
    await saveCurrentProfileConfig();
    state.importLink = '';
    state.importOutboundTag = '';
    state.importCountry = '';
    state.importCountrySearch = '';
    state.importPreview = null;
    state.importDialog = '';
    state.message = makeActive
      ? `Сервер ${proxyDisplayName(outbound.tag, state.serverMeta?.[outbound.tag])} добавлен в текущий профиль и выбран активным`
      : `Сервер ${proxyDisplayName(outbound.tag, state.serverMeta?.[outbound.tag])} добавлен в текущий профиль`;
    if (makeActive) await applyConfig();
    else await refresh();
  }

  async function importSubscriptionToCurrent(makeActive = false) {
    if (!state.subscriptionPreview?.outbounds?.length) await previewSubscription();
    const outbounds = state.subscriptionPreview?.outbounds || [];
    const skipped = state.subscriptionPreview?.report?.skipped || 0;
    if (!outbounds.length) return;
    const subscriptionUrl = subscriptionUrlWithAuth();
    let stableTag = '';
    if (state.subscriptionAutoBalancer) {
      stableTag = suggestedSubscriptionBalancerTag();
      const active = state.subscriptionInitialServer ?? 0;
      if (!Number.isInteger(active) || !outbounds[active]) throw new Error('Проверьте подписку и выберите сервер из списка.');
      const stableOutbound = cloneOutboundWithTag(outbounds[active], stableTag);
      await request('/api/subscriptions/pool', {
        method: 'POST',
        body: JSON.stringify({
          tag: stableTag,
          url: subscriptionUrl,
          userAgent: state.subscriptionUserAgent || '',
          sendHwid: state.subscriptionSendHwid === true,
          format: state.subscriptionPreview?.format || '',
          profileTitle: state.subscriptionPreview?.profileTitle || '',
          userInfo: state.subscriptionPreview?.userInfo || null,
          warnings: state.subscriptionPreview?.warnings || [],
          outbounds,
          active
        })
      });
      syncConfig(mergeOutboundsIntoConfig(state.config, [stableOutbound]));
      await persistInferredServerMeta([stableOutbound]);
    } else {
      const merged = mergeOutboundsIntoConfig(state.config, outbounds);
      if (Array.isArray(state.subscriptionPreview?.balancers) && state.subscriptionPreview.balancers.length) {
        merged.routing = merged.routing && typeof merged.routing === 'object' ? merged.routing : {};
        const incoming = state.subscriptionPreview.balancers;
        const incomingTags = new Set(incoming.map((b) => b?.tag).filter(Boolean));
        const existing = Array.isArray(merged.routing.balancers) ? merged.routing.balancers.filter((b) => !incomingTags.has(b?.tag)) : [];
        merged.routing.balancers = [...existing, ...JSON.parse(JSON.stringify(incoming))];
      }
      if (state.subscriptionPreview?.observatory && !merged.observatory) {
        merged.observatory = JSON.parse(JSON.stringify(state.subscriptionPreview.observatory));
      }
      if (state.subscriptionPreview?.burstObservatory && !merged.burstObservatory) {
        merged.burstObservatory = JSON.parse(JSON.stringify(state.subscriptionPreview.burstObservatory));
      }
      syncConfig(merged);
      await persistInferredServerMeta(outbounds);
    }
    if (makeActive && stableTag) setActiveProxyDraft(stableTag);
    else if (makeActive && outbounds[0]?.tag) setActiveProxyDraft(outbounds[0].tag);
    await saveCurrentProfileConfig();
    state.subscriptionUrl = '';
    state.subscriptionSendHwid = false;
    state.subscriptionAuthPassword = '';
    state.subscriptionPreview = null;
    state.subscriptionInitialServer = 0;
    state.subscriptionBalancerTag = '';
    state.importDialog = '';
    state.message = makeActive
      ? `Подписка добавлена в текущий профиль, активная цель ${proxyDisplayName(stableTag || outbounds[0].tag, state.serverMeta?.[stableTag || outbounds[0].tag])}`
      : `Подписка добавлена в текущий профиль: ${outbounds.length} серверов${stableTag ? `, стабильная цель ${proxyDisplayName(stableTag, state.serverMeta?.[stableTag])}` : ''}`;
    if (skipped) state.message += `; пропущено: ${skipped}`;
    if (makeActive) await applyConfig();
    else await refresh();
  }

  async function previewImport() {
    const result = await request('/api/import/preview', {
      method: 'POST',
      body: JSON.stringify({ link: state.importLink, outboundTag: state.importOutboundTag })
    });
    if (result?.ok === false) throw new Error(result.error || 'Не удалось разобрать ссылку');
    state.importPreview = result;
    const first = Array.isArray(result?.items) ? result.items[0] : null;
    state.message = `Распознано: ${first?.protocol || 'сервер'} ${first?.address || ''}`;
    render();
  }

  function subscriptionRequest() {
    return {
      url: subscriptionUrlWithAuth(),
      userAgent: state.subscriptionUserAgent || '',
      sendHwid: state.subscriptionSendHwid === true,
    };
  }

  async function previewSubscription() {
    const body = JSON.stringify(subscriptionRequest());
    const previous = state.subscriptionPreview?.items?.[state.subscriptionInitialServer ?? 0]?.tag;
    state.subscriptionPreview = null;
    const result = await request('/api/import/preview', { method: 'POST', body });
    if (body !== JSON.stringify(subscriptionRequest())) return;
    if (result?.ok === false) throw new Error(result.error || 'Не удалось загрузить подписку');
    const matching = previous ? result.items?.findIndex(item => item.tag === previous) : -1;
    state.subscriptionInitialServer = matching >= 0 ? matching : 0;
    state.subscriptionPreview = result;
    state.message = `Серверов распознано ${result.report?.accepted ?? result.items?.length ?? 0} · пропущено ${result.report?.skipped || 0}`;
    render();
  }

  async function importSubscription() {
    if (!state.subscriptionPreview?.outbounds?.length) await previewSubscription();
    if (!state.subscriptionPreview?.outbounds?.length) return;
    const result = await request('/api/import/subscription', {
      method: 'POST',
      body: JSON.stringify({
        ...subscriptionRequest(),
        profileName: state.profileName
      })
    });
    if (result?.ok === false) throw new Error(result.error || 'Не удалось импортировать подписку');
    state.subscriptionUrl = '';
    state.subscriptionSendHwid = false;
    state.subscriptionAuthPassword = '';
    state.subscriptionPreview = null;
    state.importDialog = '';
    const count = Array.isArray(result.imported) ? result.imported.length : 0;
    state.message = `Импортировано серверов: ${count}. Профиль: ${result.profile}; пропущено: ${result.report?.skipped || 0}`;
    await refresh();
  }

  return {
    importLink,
    serverImportOutbound,
    serverImportPreviewItem,
    activeProfileName,
    mergeOutboundsIntoConfig,
    slugTag,
    suggestedSubscriptionBalancerTag,
    subscriptionUrlWithAuth,
    setActiveProxyDraft,
    setActiveProxyBalancerDraft,
    saveCurrentProfileConfig,
    importToCurrent,
    importSubscriptionToCurrent,
    previewImport,
    previewSubscription,
    importSubscription
  };
}
