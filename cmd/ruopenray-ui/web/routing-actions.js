import { routePresetExportIcon, routePresetIconView } from './route-visuals.js';
import { routingListTargetOptions } from './routing-dsl.js';
import { assignRouteGroup, migrateNamedRouteGroups, routeGroupId } from './routing-group-identity.js';
import { analyzeRuleImport } from './routing-insights.js';
import { isDefaultRoute, orderRoutingRules, saveRouteDefaultLast } from './routing-order.js';
import { projectRoutingItems, routeDisplayLeaves, routeDisplayRestricted } from './routing-display.js';
import { proxyDisplayName } from './proxy-label.js';
import { interfaceIcon } from './navigation-view.js';
import {
  expandRoutePresetRules,
  routeRuleConditionKey
} from './routing-rule-helpers.js';
import {
  displayRouteDomainValues,
  normalizeRouteDomainValues
} from './routing-values.js';
import {
  createRoutePresetIndex,
  routePresetByTitleIndexed,
  routePresetInstallSummaryIndexed,
  routePresetSequenceAtIndexed,
  routeRulePresetMatchesIndexed
} from './routing-groups.js';

const amneziaDirectOutboundTag = 'ruopenray-amnezia-direct';
const bitTorrentPolicyTag = 'ruopenray-rule:bittorrent-policy';

export function createRoutingActions({
  state,
  render,
  request = async () => { throw new Error('API request is not configured'); },
  escapeHtml,
  routeKinds,
  routePresets,
  routeBundles,
  hiddenBuiltinRoutePresetKeys,
  parseRoutingDsl,
  isDslDefaultRule,
  dslPreviewStats,
  dslPreviewView,
  routeRules,
  setRoutingDraft,
  activeProxyTag,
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
  describeRouteRule,
  routeTargetFlagMarkup,
  routeTargetStatus,
  routeSectionDefinitions,
  routeCategoryForRule,
  routeRuleSource,
  routeTargetOptions,
  saveRouteNames,
  saveDisabledRouteRules
}) {
  function parseRoutingList(mode = 'append') {
    const parsed = parseRoutingDsl(state.routeDsl, state.routeDslTarget || '');
    parsed.mode = mode;
    parsed.fingerprint = JSON.stringify([mode, state.routeDsl, state.routeDslTarget, state.routeDslName, state.routeDefaultLast !== false, routeRules()]);
    if (state.routeDslPreview?.fingerprint !== parsed.fingerprint) state.routeDslExcluded = [];
    parsed.excluded = state.routeDslExcluded || [];
    parsed.analysis = analyzeRuleImport(mode === 'append' ? routeRules() : [], parsed.rules, parsed.excluded,
      { isPinnedLast: (rule) => state.routeDefaultLast !== false && isDefaultRoute(rule) && !isRuOpenRayManagedRoute?.(rule) });
    const options = routeTargetOptions();
    parsed.targetLabels = Object.fromEntries(options.map((option) => [option.value, option.label]));
    if (state.routeDslTarget && !routingListTargetOptions(routeTargetOptions()).some((option) => option.value === state.routeDslTarget)) {
      const message = 'Назначение списка больше недоступно. Выберите другое.';
      parsed.errors = [...(parsed.errors || []), message];
      parsed.warnings.push(message);
    }
    return parsed;
  }

  function previewRoutingDsl() {
    state.routeDslPreview = parseRoutingList();
    const parsed = state.routeDslPreview;
    state.message = `Распознано правил: ${parsed.rules.length}${parsed.warnings.length ? `, предупреждений: ${parsed.warnings.length}` : ''}`;
    render();
  }

  function setRouteDefaultLast(enabled) {
    state.routeDefaultLast = Boolean(enabled);
    saveRouteDefaultLast(state.routeDefaultLast);
    state.routeDslPreview = null;
    state.routeDslExcluded = [];
    const current = routeRules();
    const ordered = orderRoutingRules(current, state.routeDefaultLast, isRuOpenRayManagedRoute);
    if (ordered !== current) {
      state.selectedRouteRuleIndexes = [];
      setRoutingDraft(ordered);
      state.message = '«Остальной трафик» перенесён в конец черновика. Проверьте и примените изменения.';
    } else {
      state.message = state.routeDefaultLast
        ? '«Остальной трафик» закреплён внизу при изменении черновика.'
        : 'Порядок правил задаётся вручную. Новые строки списка добавляются в конец.';
    }
    render();
  }

  function configAnalysisView() {
    const analysis = state.configAnalysis;
    if (!analysis) return '';
    const counts = analysis.counts || {};
    const lines = [
      ...(analysis.errors || []).map((text) => ['error', text]),
      ...(analysis.warnings || []).map((text) => ['warn', text]),
      ...(analysis.info || []).map((text) => ['info', text])
    ];
    return `
      <div class="config-analysis ${analysis.ok ? 'ok' : 'bad'}">
        <div class="analysis-head">
          <strong>${analysis.ok ? 'Правила выглядят согласованно' : 'Есть ошибки в правилах'}</strong>
          <span>${counts.total || 0} правил · proxy ${counts.proxy || 0} · direct ${counts.direct || 0} · block ${counts.block || 0} · другое ${counts.other || 0}</span>
        </div>
        ${lines.length ? `<ul>${lines.slice(0, 8).map(([kind, text]) => `<li class="${kind}">${escapeHtml(text)}</li>`).join('')}${lines.length > 8 ? `<li class="info">Еще ${lines.length - 8} сообщений...</li>` : ''}</ul>` : '<p class="muted">Отсутствующие geo-файлы и несуществующие outboundTag не найдены.</p>'}
      </div>
    `;
  }

  function applyRoutingDsl(mode, closeDialog = false) {
    const previous = state.routeDslPreview;
    const parsed = parseRoutingList(mode);
    state.routeDslPreview = parsed;
    if (parsed.errors?.length) {
      state.message = `Список не добавлен. ${parsed.errors[0]}`;
      render();
      return;
    }
    if (!parsed.rules.length) {
      state.message = 'Не нашёл правил для импорта';
      render();
      return;
    }
    if (previous?.fingerprint !== parsed.fingerprint) {
      state.message = 'Проверьте предпросмотр и отметьте строки для исключения. Затем нажмите добавление ещё раз.';
      render();
      return;
    }
    const kept = parsed.rules.filter((_, index) => !parsed.excluded.includes(index));
    if (!kept.length) { state.message = 'Все правила исключены; черновик не изменён.'; render(); return; }
    const listName = state.routeDslName.trim();
    if (listName) {
      const members = kept.filter((rule) => !isDslDefaultRule(rule, parsed));
      state.routeNames ||= {};
      assignRouteGroup(members, state.routeNames, routeRuleKey, listName);
      saveRouteNames();
    }
    const nextRules = mode === 'append' ? [...routeRules(), ...kept] : kept;
    setRoutingDraft(nextRules);
    state.message = mode === 'append'
      ? `Добавлено правил: ${kept.length}${listName ? ` · список «${listName}»` : ''}. Проверьте конфигурацию и примените изменения.`
      : `Черновик маршрутизации заменен: ${kept.length}${listName ? ` · список «${listName}»` : ''}. Проверьте конфигурацию и примените изменения.`;
    state.routeDslPreview = null;
    state.routeDslExcluded = [];
    if (closeDialog) {
      state.routeRuleDialog = false;
      state.routeRuleMode = 'single';
    }
    render();
  }

  function amneziaPolicyRules() {
    return Array.isArray(state.amneziaPolicyRules) ? state.amneziaPolicyRules : [];
  }

  function isAmneziaDirectTarget(targetValue) {
    const [kind, ...rest] = String(targetValue || '').split(':');
    const tag = rest.join(':');
    return kind === 'outbound' && isAmneziaDirectOutboundTag(tag);
  }

  function isAmneziaDirectOutboundTag(tag) {
    return String(tag || '') === amneziaDirectOutboundTag || String(tag || '').startsWith(`${amneziaDirectOutboundTag}:`);
  }

  function amneziaDirectProfileIdFromTag(tag) {
    const clean = String(tag || '');
    if (!isAmneziaDirectOutboundTag(clean)) return '';
    return clean.split(':').slice(1).join(':');
  }

  function amneziaProfileById(id) {
    const items = Array.isArray(state.amneziaStatus?.clientConfig?.profiles?.items) ? state.amneziaStatus.clientConfig.profiles.items : [];
    return items.find((item) => item.id === id) || items.find((item) => item.selected || item.active) || null;
  }

  function directTagFromTargetValue(targetValue) {
    const [kind, ...rest] = String(targetValue || '').split(':');
    return kind === 'outbound' ? rest.join(':') : '';
  }

  function routeRuleToAmneziaPolicy(rule, name = '', targetValue = '') {
    const cleanName = String(name || '').trim();
    const profileId = amneziaDirectProfileIdFromTag(directTagFromTargetValue(targetValue) || rule.outboundTag || '');
    const profile = amneziaProfileById(profileId);
    const seed = [
      cleanName,
      ...(Array.isArray(rule.domain) ? rule.domain : []),
      ...(Array.isArray(rule.ip) ? rule.ip : []),
      ...(Array.isArray(rule.source) ? rule.source : []),
      ...(Array.isArray(rule.inboundTag) ? rule.inboundTag : []),
      rule.port || '',
      rule.network || ''
    ].join('-').toLowerCase().replace(/[^a-z0-9._-]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 56);
    return {
      id: `awg-${seed || Date.now().toString(36)}-${Date.now().toString(36)}`,
      name: cleanName,
      type: rule.type || 'field',
      domain: Array.isArray(rule.domain) ? [...rule.domain] : undefined,
      ip: Array.isArray(rule.ip) ? [...rule.ip] : undefined,
      source: Array.isArray(rule.source) ? [...rule.source] : undefined,
      inboundTag: Array.isArray(rule.inboundTag) ? [...rule.inboundTag] : undefined,
      port: rule.port || undefined,
      network: rule.network || undefined,
      target: 'bypass-xray',
      profileId: profile?.id || profileId || undefined,
      profile: profile?.name || profile?.summary || profileId || undefined,
      createdAt: new Date().toISOString(),
      updatedAt: new Date().toISOString()
    };
  }

  async function saveAmneziaPolicyRules(rules) {
    const result = await request('/api/amnezia/policy', {
      method: 'POST',
      body: JSON.stringify({ rules })
    });
    if (!result?.ok) throw new Error(result?.error || 'Не удалось сохранить правила AmneziaWG');
    const profiles = result.status?.clientConfig?.profiles || {};
    state.amneziaPolicyRules = Array.isArray(profiles.policyRules) ? profiles.policyRules : rules;
    if (result.status) {
      state.amneziaStatus = result.status;
      if (state.status) state.status.amnezia = result.status;
    }
    return result;
  }

  async function addAmneziaPolicyFromRoute(rule, name = '', targetValue = '') {
    const startedBusy = !state.busyAction;
    if (startedBusy) {
      state.busyAction = 'addRoute';
      state.busyLabel = 'Добавляю правило';
      render();
    }
    try {
      await saveAmneziaPolicyRules([routeRuleToAmneziaPolicy(rule, name, targetValue), ...amneziaPolicyRules()]);
    } finally {
      if (startedBusy && state.busyAction === 'addRoute') {
        state.busyAction = '';
        state.busyLabel = '';
      }
    }
  }

  async function addRoutingRule() {
    const values = splitRouteValues(state.routeValue);
    if (state.routeKind !== 'default' && !values.length) {
      state.message = 'Укажите сайт, IP, устройство или порт для правила';
      render();
      return;
    }
    const rule = { type: 'field' };
    if (state.routeTargetType === 'balancer') {
      if (!state.routeBalancer) {
        state.message = 'Выберите балансировщик или создайте его в маршрутизации';
        render();
        return;
      }
      rule.balancerTag = state.routeBalancer;
    } else {
      rule.outboundTag = state.routeOutbound;
    }
    if (state.routeKind === 'default') {
      rule.network = 'tcp,udp';
      if (isAmneziaDirectOutboundTag(rule.outboundTag)) {
        await addAmneziaPolicyFromRoute(rule, state.routeName);
        delete rule.outboundTag;
        state.routeName = '';
        state.routeValue = '';
        state.routeRuleDialog = false;
        state.message = 'Default-правило сохранено как прямое назначение AmneziaWG. Применение к nft/policy routing будет отдельным шагом AmneziaWG.';
        render();
        return;
      }
      setRouteRuleName(rule, state.routeName);
      setRoutingDraft([...routeRules(), rule]);
      state.routeName = '';
      state.routeValue = '';
      state.routeRuleDialog = false;
      state.message = 'Default-правило добавлено в конец черновика. Оно сработает только если правила выше не совпали.';
      render();
      return;
    }
    if (state.routeKind === 'port') {
      rule.port = values.join(',');
      const routeNetwork = String(state.routeNetwork || 'tcp,udp').replace(/\s+/g, '').toLowerCase();
      rule.network = ['tcp', 'udp'].includes(routeNetwork) ? routeNetwork : 'tcp,udp';
    } else if (state.routeKind === 'domain') {
      rule.domain = normalizeRouteDomainValues(values);
    } else {
      rule[state.routeKind] = values;
    }
    if (isAmneziaDirectOutboundTag(rule.outboundTag)) {
      await addAmneziaPolicyFromRoute(rule, state.routeName);
      delete rule.outboundTag;
      state.routeName = '';
      state.routeValue = '';
      state.routeRuleDialog = false;
      state.message = 'Правило сохранено как прямое назначение AmneziaWG мимо Xray.';
      render();
      return;
    }
    setRouteRuleName(rule, state.routeName);
    setRoutingDraft([rule, ...routeRules()]);
    state.routeName = '';
    state.routeValue = '';
    state.routeRuleDialog = false;
    state.message = 'Правило добавлено в черновик маршрутизации. Проверьте конфигурацию и примените изменения.';
    render();
  }

  function resetRouteRuleForm() {
    state.routeName = '';
    state.routeKind = 'domain';
    state.routeValue = '';
    state.routeOutbound = activeProxyTag() || 'proxy';
    state.routeTargetType = 'outbound';
    state.routeNetwork = 'tcp,udp';
    state.routeBalancer = balancerOptions()[0] || '';
    state.routeRuleMode = 'single';
    state.routeRuleEditingIndex = -1;
    state.routeRuleTestResult = null;
    state.routeValueMultiline = false;
  }

  function routeProbeHostsFromForm() {
    const values = splitRouteValues(state.routeValue);
    if (!values.length || state.routeKind === 'default' || state.routeKind === 'port' || state.routeKind === 'source' || state.routeKind === 'inboundTag') return [];
    const hosts = [];
    const push = (value) => {
      if (!value) return;
      if (state.routeKind === 'domain') {
        const clean = value
          .replace(/^(domain|full):/i, '')
          .replace(/^\*\./, '')
          .trim();
        if (!clean || /^(regexp|keyword|geosite):/i.test(value) || /[*()[\]\\]/.test(clean)) return;
        hosts.push(clean);
        return;
      }
      if (state.routeKind === 'ip' && !value.includes('/') && !value.includes(',')) hosts.push(value.trim());
    };
    values.forEach(push);
    return [...new Set(hosts)].slice(0, 8);
  }

  function latencyText(value) {
    const latency = Number(value);
    return Number.isFinite(latency) && latency > 0 ? `${Math.round(latency)} ms` : '';
  }

  function routeRuleTestDetail(tag, result) {
    const proxy = result?.proxy || {};
    const tcpProxy = result?.checks?.tcpProxy || {};
    const name = proxyDisplayName(tag, state.serverMeta?.[tag]);
    if (proxy.ok) return `Через ${name}: HTTP ${latencyText(proxy.latencyMs) || 'ok'}`;
    if (tcpProxy.ok) return `Через ${name}: TCP ${latencyText(tcpProxy.latencyMs) || 'ok'}, HTTP не ответил`;
    return `Через ${name}: ${proxy.error || tcpProxy.error || result?.stderr || 'нет ответа'}`;
  }

  async function testRouteRuleTarget() {
    state.routeRuleTestResult = null;
    const tag = state.routeTargetType === 'balancer' ? '' : String(state.routeOutbound || '').trim();
    const name = proxyDisplayName(tag, state.serverMeta?.[tag]);
    if (isAmneziaDirectOutboundTag(tag)) {
      state.routeRuleTestResult = {
        ok: false,
        tone: 'pending',
        title: readableRouteTag(tag),
        detail: 'Это правило обходит Xray, поэтому проверка outbound недоступна до применения AWG policy routing.'
      };
      state.message = state.routeRuleTestResult.detail;
      render();
      return;
    }
    if (!tag) {
      state.routeRuleTestResult = {
        ok: false,
        tone: 'pending',
        title: 'Выберите конкретный сервер',
        detail: 'Тест работает для outbound-сервера. Для балансировщика сначала выберите один сервер.'
      };
      render();
      return;
    }
    const hosts = routeProbeHostsFromForm();
    const host = hosts[0] || '';
    state.message = hosts.length
      ? `Проверяю ${hosts.length === 1 ? host : `${hosts.length} знач.`} через ${name}...`
      : `Проверяю доступность ${name}...`;
    render();
    try {
      if (hosts.length) {
        const results = [];
        for (const probeHost of hosts) {
          const result = await request('/api/diagnostics/domain-probe', {
            method: 'POST',
            body: JSON.stringify({
              host: probeHost,
              tag,
              timeoutMs: Math.max(1500, Number(state.serverCheckTimeout || 5000))
            })
          });
          if (result.ok === false) throw new Error(result.stderr || result.error || 'Не удалось проверить домен');
          results.push({ host: probeHost, ...result });
        }
        const passed = results.filter((result) => result.proxy?.ok);
        const proxyOk = passed.length === results.length;
        const firstFailed = results.find((result) => !result.proxy?.ok);
        state.routeRuleTestResult = {
          ok: proxyOk,
          tone: proxyOk ? 'both-ok' : 'bad',
          title: hosts.length === 1
            ? `${host}: ${proxyOk ? 'HTTP через прокси работает' : 'HTTP через прокси не подтверждён'}`
            : `Список: ${passed.length}/${results.length} работает через ${name}`,
          detail: hosts.length === 1
            ? routeRuleTestDetail(tag, results[0])
            : (firstFailed ? `${firstFailed.host || 'значение'}: ${routeRuleTestDetail(tag, firstFailed)}` : `Проверено значений: ${results.length}`)
        };
        state.message = state.routeRuleTestResult.title;
      } else {
        const result = await request('/api/outbounds/check', {
          method: 'POST',
          body: JSON.stringify({
            tags: [tag],
            timeoutMs: Number(state.serverCheckTimeout) || 5000,
            attempts: Number(state.serverCheckAttempts) || 1,
            mode: state.serverCheckMode || 'http',
            url: state.serverCheckUrl || 'https://www.gstatic.com/generate_204'
          })
        });
        const item = (result.results || [])[0] || {};
        if (result.ok === false && !item.tag) throw new Error(result.error || 'Не удалось проверить прокси');
        const ok = Boolean(item.ok);
        const tcpOnly = (item.method || result.mode) === 'endpoint';
        state.routeRuleTestResult = {
          ok,
          tone: ok ? 'both-ok' : 'bad',
          title: `${name}: ${tcpOnly ? (ok ? 'TCP открыт' : 'TCP не подтверждён') : (ok ? 'туннель доступен' : 'туннель не подтверждён')}`,
          detail: ok
            ? `Проверка ${item.method || result.mode || 'http'} ${latencyText(item.latencyMs || item.endpointLatencyMs) || 'ok'}`
            : ([item.endpointOk ? 'TCP открыт.' : '', item.error].filter(Boolean).join(' ') || 'У этого типа правила нет одного домена для HTTP-теста')
        };
        state.message = state.routeRuleTestResult.title;
      }
    } catch (error) {
      state.routeRuleTestResult = {
        ok: false,
        tone: 'bad',
        title: 'Тест не завершился',
        detail: error.message || String(error)
      };
      state.message = state.routeRuleTestResult.detail;
    } finally {
      render();
    }
  }

  function routeRuleFromForm(baseRule = {}) {
    const values = splitRouteValues(state.routeValue);
    if (state.routeKind !== 'default' && !values.length) return null;
    const rule = { ...baseRule, type: baseRule.type || 'field' };
    const routeNetwork = String(state.routeNetwork || 'tcp,udp').replace(/\s+/g, '').toLowerCase();
    delete rule.domain;
    delete rule.ip;
    delete rule.source;
    delete rule.port;
    delete rule.inboundTag;
    delete rule.network;
    delete rule.outboundTag;
    delete rule.balancerTag;
    if (state.routeTargetType === 'balancer') {
      if (!state.routeBalancer) return null;
      rule.balancerTag = state.routeBalancer;
    } else {
      rule.outboundTag = state.routeOutbound || 'proxy';
    }
    if (state.routeKind === 'default') {
      rule.network = 'tcp,udp';
      return rule;
    }
    if (state.routeKind === 'port') {
      rule.port = values.join(',');
      rule.network = ['tcp', 'udp'].includes(routeNetwork) ? routeNetwork : 'tcp,udp';
    }
    else if (state.routeKind === 'domain') rule.domain = normalizeRouteDomainValues(values);
    else rule[state.routeKind] = values;
    return rule;
  }

  function openRoutingRuleEditor(index) {
    const rule = routeRules()[index];
    if (!rule) return;
    if (isRuOpenRayManagedRoute(rule)) {
      state.message = 'Это служебное правило RuOpenRay. Меняйте его через раздел DNS, Перехват, Защита от утечек или Статистика Xray, чтобы не сломать системную часть конфигурации.';
      render();
      return;
    }
    const target = routeTarget(rule);
    if (!routeKinds[target.kind]) {
      state.message = 'Это особое правило пока нельзя редактировать в форме. Его можно изменить в активной конфигурации.';
      render();
      return;
    }
    const info = describeRouteRule(rule);
    state.routeRuleEditingIndex = index;
    state.routeRuleDialog = true;
    state.routeRuleMode = 'single';
    state.routeName = routeRuleName(rule, info);
    state.routeKind = target.kind;
    state.routeValue = (target.kind === 'domain' ? displayRouteDomainValues(target.values) : target.values).join(', ');
    state.routeValueMultiline = target.values.length > 1;
    const cleanRouteNetwork = String(rule.network || 'tcp,udp').replace(/\s+/g, '').toLowerCase();
    state.routeNetwork = target.kind === 'port' && ['tcp', 'udp'].includes(cleanRouteNetwork) ? cleanRouteNetwork : 'tcp,udp';
    state.routeTargetType = !rule.outboundTag && rule.balancerTag ? 'balancer' : 'outbound';
    state.routeBalancer = rule.balancerTag || balancerOptions()[0] || '';
    state.routeOutbound = rule.outboundTag || 'proxy';
    state.message = '';
    state.routeRuleTestResult = null;
    render();
  }

  async function saveRoutingRuleEdit() {
    const index = state.routeRuleEditingIndex;
    const current = routeRules();
    const oldRule = current[index];
    if (!oldRule) {
      resetRouteRuleForm();
      state.routeRuleDialog = false;
      render();
      return;
    }
    const nextRule = routeRuleFromForm(oldRule);
    if (!nextRule) {
      state.message = state.routeKind === 'default'
        ? 'Выберите, куда отправлять остальной трафик'
        : state.routeTargetType === 'balancer' && !state.routeBalancer
        ? 'Выберите балансировщик или переключите цель на сервер'
        : 'Укажите значение правила';
      render();
      return;
    }
    if (migrateLegacyRouteGroups(current)) saveRouteNames();
    if (oldRule.ruleTag) nextRule.ruleTag = oldRule.ruleTag;
    if (isAmneziaDirectOutboundTag(nextRule.outboundTag)) {
      await addAmneziaPolicyFromRoute(nextRule, state.routeName);
      delete nextRule.outboundTag;
      const nextRules = current.filter((_, ruleIndex) => ruleIndex !== index);
      delete state.routeNames[routeRuleKey(oldRule)];
      setRoutingDraft(nextRules);
      resetRouteRuleForm();
      state.routeRuleDialog = false;
      state.message = 'Правило перенесено в прямые правила AmneziaWG и убрано из Xray routing.rules.';
      render();
      return;
    }
    const nextRules = current.map((rule, ruleIndex) => (ruleIndex === index ? nextRule : rule));
    delete state.routeNames[routeRuleKey(oldRule)];
    setRouteRuleName(nextRule, state.routeName);
    setRoutingDraft(nextRules);
    resetRouteRuleForm();
    state.routeRuleDialog = false;
    state.message = 'Правило обновлено в черновике маршрутизации. Проверьте конфигурацию и примените изменения.';
    render();
  }

  function addRoutingPreset(name) {
    const rules = routePresetRules(name).map(normalizePresetRule);
    if (!rules.length) return;
    groupPresetRules(name, rules);
    setRoutingDraft([...rules, ...routeRules()]);
    state.message = `Подборка добавлена: ${routePresetTitle(name)}`;
    render();
  }

  function groupPresetRules(key, rules, title = routePresetTitle(key)) {
    if (!rules.length) return;
    state.routeNames ||= {};
    const id = assignRouteGroup(rules, state.routeNames, routeRuleKey, title);
    if (key && key !== 'custom:new') state.routeNames[`@group-source:${id}`] = key;
    saveRouteNames();
  }

  function normalizePresetRule(rule) {
    const next = JSON.parse(JSON.stringify(rule));
    if (String(next.ruleTag || '').startsWith('ruopenray-rule:')) delete next.ruleTag;
    if (next.outboundTag === 'proxy') next.outboundTag = activeProxyTag() || 'proxy';
    return next;
  }

  function allRoutePresetEntries() {
    return [
      ...customRoutePresetEntries(),
      ...builtinRoutePresetEntries({ includeHidden: true })
    ];
  }

  let cachedPresetIndex = null;
  let cachedPresetCustomRef = null;
  let cachedPresetExternalRef = null;
  let cachedPresetCustomCount = -1;
  let cachedPresetExternalCount = -1;

  function getRoutePresetIndex() {
    const customRef = state.customRoutePresets || null;
    const externalRef = state.externalRoutePresets || null;
    const customCount = customRef ? Object.keys(customRef).length : 0;
    const externalCount = externalRef ? Object.keys(externalRef).length : 0;
    if (
      cachedPresetIndex &&
      cachedPresetCustomRef === customRef &&
      cachedPresetExternalRef === externalRef &&
      cachedPresetCustomCount === customCount &&
      cachedPresetExternalCount === externalCount
    ) {
      return cachedPresetIndex;
    }
    cachedPresetIndex = createRoutePresetIndex(allRoutePresetEntries(), routePresetRules, routePresetTitle);
    cachedPresetCustomRef = customRef;
    cachedPresetExternalRef = externalRef;
    cachedPresetCustomCount = customCount;
    cachedPresetExternalCount = externalCount;
    return cachedPresetIndex;
  }

  let cachedCurrentRulesRef = null;
  let cachedCurrentRulesLength = -1;
  let cachedCurrentRuleKeySet = null;

  function currentRuleConditionKeySet(rules) {
    if (cachedCurrentRuleKeySet && cachedCurrentRulesRef === rules && cachedCurrentRulesLength === rules.length) {
      return cachedCurrentRuleKeySet;
    }
    cachedCurrentRulesRef = rules;
    cachedCurrentRulesLength = rules.length;
    cachedCurrentRuleKeySet = new Set(rules.map(routeRuleConditionKey));
    return cachedCurrentRuleKeySet;
  }

  function routeRulePresetMatches(rule, condKey) {
    const key = condKey ?? routeRuleConditionKey(rule);
    return routeRulePresetMatchesIndexed(getRoutePresetIndex(), key);
  }

  function routePresetBySavedTitle(title) {
    return routePresetByTitleIndexed(getRoutePresetIndex(), title);
  }

  function routePresetSequenceAt(rules, startIndex, ruleKeys) {
    const keys = ruleKeys || rules.map(routeRuleConditionKey);
    const sequence = routePresetSequenceAtIndexed(getRoutePresetIndex(), rules.length, keys, startIndex);
    if (sequence && rules.slice(startIndex, startIndex + sequence.rules.length).some((rule) => routeGroupId(rule, state.routeNames))) return null;
    return sequence;
  }

  function legacyNamedPresetGroupAt(rules, start, ruleKeys) {
    if (rules[start]?.ruleTag || isRuOpenRayManagedRoute(rules[start])) return null;
    const startKey = ruleKeys ? ruleKeys[start] : routeRuleConditionKey(rules[start]);
    const candidates = getRoutePresetIndex().sequenceCandidatesByKey.get(startKey);
    if (!candidates?.length) return null;
    let best = null;
    for (let i = 0; i < candidates.length; i += 1) {
      const candidate = candidates[i];
      let end = start, anchored = false;
      while (end < rules.length && !rules[end].ruleTag && !isRuOpenRayManagedRoute(rules[end])) {
        const name = state.routeNames?.[routeRuleKey(rules[end])] || '';
        if (name && name !== candidate.title) break;
        if (!name && !candidate.keySet.has(ruleKeys ? ruleKeys[end] : routeRuleConditionKey(rules[end]))) break;
        if (name === candidate.title) anchored = true;
        end++;
      }
      // Recover legacy membership only with an existing, explicitly named anchor.
      // Rendering the range preserves routing order and does not rewrite the config.
      if (anchored && end - start > 1 && (!best || end > best.end)) best = { ...candidate, end };
    }
    return best;
  }

  function migrateLegacyRouteGroups(rules) {
    const ruleKeys = rules.map(routeRuleConditionKey);
    let changed = false;
    for (let start = 0; start < rules.length;) {
      const legacy = legacyNamedPresetGroupAt(rules, start, ruleKeys);
      if (!legacy) { start++; continue; }
      const id = assignRouteGroup(rules.slice(start, legacy.end), state.routeNames, routeRuleKey, legacy.title);
      state.routeNames[`@group-source:${id}`] = legacy.key;
      changed = true;
      start = legacy.end;
    }
    return migrateNamedRouteGroups(rules, state.routeNames, routeRuleKey, isRuOpenRayManagedRoute) || changed;
  }

  function routeRuleSourceWithPresets(rule, precomputedMatches = null) {
    if (isRuOpenRayManagedRoute(rule)) return routeRuleSource(rule);
    const groupId = routeGroupId(rule, state.routeNames);
    if (groupId) return `Группа: ${state.routeNames?.[routeRuleKey(rule)] || 'Пользовательская группа'}`;
    const matches = precomputedMatches || routeRulePresetMatches(rule);
    if (matches.length) {
      const titles = matches.map((item) => item.title);
      return `Совпадает с подборкой: ${titles.slice(0, 2).join(', ')}${titles.length > 2 ? ` +${titles.length - 2}` : ''}`;
    }
    return routeRuleSource(rule);
  }

  function routePresetInstallSummary(key) {
    const rules = routeRules();
    return routePresetInstallSummaryIndexed(getRoutePresetIndex(), key, currentRuleConditionKeySet(rules));
  }

  function routePresetInstallLabel(key, precomputedSummary = null) {
    const summary = precomputedSummary || routePresetInstallSummary(key);
    if (!summary.total) return '';
    if (summary.installed) return 'установлено';
    if (summary.partial) return `добавлено ${summary.matched}/${summary.total}`;
    return '';
  }

  function applySelectedRoutingPresets() {
    const selectedPresets = state.selectedRoutePresets.filter((key) => externalRoutePreset(key) || routePresets[key] || routeBundles[key]);
    const selectedCustom = state.selectedRoutePresets.filter((key) => customRoutePreset(key));
    const selected = [...selectedPresets, ...selectedCustom];
    if (!selected.length) {
      state.message = 'Отметьте хотя бы одну подборку';
      render();
      return;
    }
    const requestedRules = selected.map((key) => ({ key, rules: routePresetRules(key).map(normalizePresetRule) }));
    const currentRules = routeRules();
    const seen = new Set(currentRules.map(routeRuleConditionKey));
    const rules = [];
    for (const entry of requestedRules) {
      const members = [];
      for (const rule of entry.rules) {
        const key = routeRuleConditionKey(rule);
        if (seen.has(key)) continue;
        seen.add(key);
        members.push(rule);
      }
      groupPresetRules(entry.key, members);
      rules.push(...members);
    }
    if (!rules.length) {
      state.routePresetDialog = false;
      state.routeRuleDialog = false;
      state.routeRuleMode = 'single';
      state.selectedRoutePresets = [];
      state.message = 'Выбранные подборки уже есть в правилах';
      render();
      return;
    }
    setRoutingDraft([...rules, ...currentRules]);
    state.routePresetDialog = false;
    state.routeRuleDialog = false;
    state.routeRuleMode = 'single';
    state.selectedRoutePresets = [];
    const skipped = requestedRules.reduce((sum, entry) => sum + entry.rules.length, 0) - rules.length;
    state.message = `Добавлено подборок: ${selected.length}, новых правил: ${rules.length}${skipped ? `, уже были: ${skipped}` : ''}`;
    render();
  }

  function routePresetRules(key) {
    const custom = customRoutePreset(key);
    if (custom) return expandRoutePresetRules(custom.rules || [], Boolean(custom.preserveMixed));
    const external = externalRoutePreset(key);
    if (external) return expandRoutePresetRules(external.rules || [], Boolean(external.preserveMixed));
    if (routeBundles[key]) return expandRoutePresetRules(routeBundles[key].rules || [], Boolean(routeBundles[key].preserveMixed));
    if (routePresets[key]) return expandRoutePresetRules([routePresets[key].rule], Boolean(routePresets[key].preserveMixed));
    return [];
  }

  function routePresetTitle(key) {
    const custom = customRoutePreset(key);
    if (custom) return custom.title || key;
    const external = externalRoutePreset(key);
    if (external) return external.title || key;
    return routeBundles[key]?.title || routePresets[key]?.title || key;
  }

  function routePresetDetail(key) {
    const custom = customRoutePreset(key);
    if (custom) return custom.detail || ruleCountLabel((custom.rules || []).reduce((sum, rule) => sum + routeRuleConditionCount(rule), 0));
    const external = externalRoutePreset(key);
    if (external) return external.detail || ruleCountLabel((external.rules || []).reduce((sum, rule) => sum + routeRuleConditionCount(rule), 0));
    const preset = routeBundles[key] || routePresets[key];
    if (!preset) return '';
    if (preset.detail) return preset.detail;
    if (preset.rule) return describeRouteRule(preset.rule).fullValue;
    return '';
  }

  function routeRuleConditionCount(rule) {
    if (!rule) return 0;
    let count = 0;
    for (const key of ['domain', 'ip', 'source', 'inboundTag']) {
      if (Array.isArray(rule[key])) count += rule[key].length;
      else if (rule[key]) count += 1;
    }
    if (rule.port) count += 1;
    if (!count && rule.network) count += 1;
    return Math.max(1, count);
  }

  function routePresetConditionCount(key) {
    return routePresetRules(key).reduce((sum, rule) => sum + routeRuleConditionCount(rule), 0);
  }

  function builtinRoutePresetEntries({ includeHidden = false } = {}) {
    const externalKeys = new Set(Object.keys(state.externalRoutePresets || {}));
    const externalEntries = Object.entries(state.externalRoutePresets || {})
      .map(([key, preset]) => [key, { ...preset, source: preset.source || 'github' }]);
    return [
      ...externalEntries,
      ...Object.entries(routeBundles)
        .filter(([key]) => !externalKeys.has(key))
        .map(([key, preset]) => [key, { ...preset, source: 'builtin' }]),
      ...Object.entries(routePresets)
        .filter(([key]) => !externalKeys.has(key))
        .map(([key, preset]) => [key, { ...preset, source: 'builtin' }])
    ].filter(([key]) => includeHidden || !hiddenBuiltinRoutePresetKeys.has(key));
  }

  function ruleCountLabel(count) {
    const n = Math.abs(Number(count || 0));
    const mod10 = n % 10;
    const mod100 = n % 100;
    const word = mod10 === 1 && mod100 !== 11
      ? 'правило'
      : mod10 >= 2 && mod10 <= 4 && (mod100 < 12 || mod100 > 14)
        ? 'правила'
        : 'правил';
    return `${count || 0} ${word}`;
  }

  function customRoutePreset(key) {
    const id = String(key || '').startsWith('custom:') ? String(key).slice(7) : '';
    return id ? state.customRoutePresets[id] : null;
  }

  function externalRoutePreset(key) {
    const id = String(key || '').replace(/^external:/, '');
    return id ? state.externalRoutePresets?.[id] : null;
  }

  function routePresetData(key) {
    const custom = customRoutePreset(key);
    if (custom) return custom;
    const external = externalRoutePreset(key);
    if (external) return external;
    return routeBundles[key] || routePresets[key] || null;
  }

  function routePresetExportKey(key) {
    return String(key || '').replace(/^(custom|external):/, '');
  }

  function routePresetIconFieldValue(key, preset = {}) {
    if (typeof preset.icon === 'string') return preset.icon;
    const exportedIcon = routePresetExportIcon(routePresetExportKey(key), preset);
    return typeof exportedIcon === 'string' ? exportedIcon : '';
  }

  function routePresetIconForSave(key) {
    const typedIcon = state.routePresetEditIcon.trim();
    if (typedIcon) return typedIcon;
    return routePresetExportIcon(routePresetExportKey(key), routePresetData(key) || {});
  }

  function customRoutePresetEntries() {
    return Object.entries(state.customRoutePresets)
      .sort(([, left], [, right]) => String(right.updatedAt || '').localeCompare(String(left.updatedAt || '')))
      .map(([id, preset]) => [`custom:${id}`, preset]);
  }

  function applyRoutePresetSourceResult(result) {
    if (!result) return;
    if (result.externalPresets && typeof result.externalPresets === 'object' && !Array.isArray(result.externalPresets)) {
      state.externalRoutePresets = result.externalPresets;
    }
    if (Array.isArray(result.sources)) state.routePresetSources = result.sources;
  }

  async function checkRoutePresetSource() {
    const url = String(state.routePresetSourceUrl || '').trim();
    if (!url) {
      state.message = 'Укажите URL JSON-каталога сценариев';
      render();
      return;
    }
    state.busyAction = 'checkRoutePresetSource';
    state.message = 'Проверяю источник сценариев...';
    render();
    try {
      const result = await request('/api/routing/preset-sources/check', {
        method: 'POST',
        body: JSON.stringify({ url })
      });
      state.routePresetSourceCheck = result;
      if (result.ok) {
        state.routePresetSourceUrl = result.url || url;
        state.routePresetSourceName = state.routePresetSourceName || result.name || '';
        state.message = `Источник проверен: ${result.count || 0} сценариев, ${result.rules || 0} правил`;
      } else {
        state.message = result.error || 'Источник сценариев не прошел проверку';
      }
    } catch (error) {
      state.routePresetSourceCheck = { ok: false, error: error.message || String(error) };
      state.message = error.message || 'Не удалось проверить источник сценариев';
    } finally {
      state.busyAction = '';
      render();
    }
  }

  async function saveRoutePresetSource() {
    const url = String(state.routePresetSourceUrl || '').trim();
    if (!url) {
      state.message = 'Укажите URL JSON-каталога сценариев';
      render();
      return;
    }
    state.busyAction = 'saveRoutePresetSource';
    state.message = 'Сохраняю источник сценариев...';
    render();
    try {
      const result = await request('/api/routing/preset-sources', {
        method: 'POST',
        body: JSON.stringify({
          url,
          name: state.routePresetSourceName,
          enabled: true,
          autoUpdate: Boolean(state.routePresetSourceAutoUpdate)
        })
      });
      applyRoutePresetSourceResult(result);
      state.routePresetSourceCheck = result.ok ? { ...result, ok: true } : result;
      state.message = result.ok ? 'Источник сценариев сохранен и подключен' : (result.error || 'Не удалось сохранить источник');
    } catch (error) {
      state.message = error.message || 'Не удалось сохранить источник сценариев';
    } finally {
      state.busyAction = '';
      render();
    }
  }

  async function updateRoutePresetSources(id = '') {
    state.routePresetSourcesUpdating = true;
    state.busyAction = id ? `updateRoutePresetSource:${id}` : 'updateRoutePresetSources';
    state.message = id ? 'Обновляю источник сценариев...' : 'Обновляю все источники сценариев...';
    render();
    try {
      const result = await request('/api/routing/preset-sources/update', {
        method: 'POST',
        body: JSON.stringify({ id })
      });
      applyRoutePresetSourceResult(result);
      state.message = result.ok ? 'Источники сценариев обновлены' : (result.error || 'Не удалось обновить источники');
    } catch (error) {
      state.message = error.message || 'Не удалось обновить источники сценариев';
    } finally {
      state.routePresetSourcesUpdating = false;
      state.busyAction = '';
      render();
    }
  }

  async function deleteRoutePresetSource(id) {
    if (!id) return;
    state.busyAction = `deleteRoutePresetSource:${id}`;
    render();
    try {
      const result = await request('/api/routing/preset-sources/delete', {
        method: 'POST',
        body: JSON.stringify({ id })
      });
      applyRoutePresetSourceResult(result);
      state.message = result.ok ? 'Источник сценариев удален' : (result.error || 'Не удалось удалить источник');
    } catch (error) {
      state.message = error.message || 'Не удалось удалить источник сценариев';
    } finally {
      state.busyAction = '';
      render();
    }
  }

  async function toggleRoutePresetSource(id, enabled) {
    if (!id) return;
    try {
      const result = await request('/api/routing/preset-sources/toggle', {
        method: 'POST',
        body: JSON.stringify({ id, enabled })
      });
      applyRoutePresetSourceResult(result);
      state.message = result.ok
        ? (enabled ? 'Источник сценариев включен' : 'Источник сценариев выключен')
        : result.error || 'Не удалось изменить источник сценариев';
    } catch (error) {
      state.message = error.message || 'Не удалось изменить источник сценариев';
    } finally {
      render();
    }
  }

  async function saveCustomRoutePresets(presets = state.customRoutePresets) {
    if (!state.token) return true;
    try {
      const result = await request('/api/routing/presets', {
        method: 'POST',
        body: JSON.stringify({ presets })
      });
      if (!result.ok) throw new Error(result.error || 'Не удалось сохранить подборки правил на роутере');
      return true;
    } catch (error) {
      state.message = error.message || 'Не удалось сохранить подборки правил на роутере';
      render();
      return false;
    }
  }

  function scenarioIdFromTitle(title) {
    const base = String(title || 'scenario')
      .trim()
      .toLowerCase()
      .replace(/[^a-z0-9а-яё]+/gi, '-')
      .replace(/^-+|-+$/g, '')
      .slice(0, 42) || 'scenario';
    let id = base;
    let counter = 2;
    while (state.customRoutePresets[id]) {
      id = `${base}-${counter}`;
      counter += 1;
    }
    return id;
  }

  function routeRuleToDslLines(rule) {
    const outbound = !rule.outboundTag && rule.balancerTag ? `balancer:${rule.balancerTag}` : (rule.outboundTag || 'proxy');
    const parts = rule.network ? [`network(${rule.network})`] : [];
    for (const field of ['domain', 'ip', 'source', 'inboundTag']) {
      const values = Array.isArray(rule[field]) ? rule[field] : rule[field] ? [rule[field]] : [];
      if (values.length) parts.push(`${field}(${values.length === 1 ? values[0] : JSON.stringify(values)})`);
    }
    if (rule.port) parts.push(`port(${rule.port})`);
    return [parts.length ? `${parts.join(' && ')} -> ${outbound}` : `default: ${outbound}`];
  }

  function parseRoutePresetEditor() {
    if (String(state.routePresetEditDsl || '').trim().startsWith('[')) {
      try {
        const rules = JSON.parse(state.routePresetEditDsl);
        if (!Array.isArray(rules) || rules.some((rule) => !rule || typeof rule !== 'object' || Array.isArray(rule))) throw new Error();
        return { rules, warnings: [], errors: [], name: state.routePresetEditTitle || 'Новая подборка', defaultOutbound: '', proxyAlias: activeProxyTag() || 'proxy', listTarget: state.routePresetEditTarget || 'outbound:proxy' };
      } catch { return { rules: [], warnings: ['Некорректный JSON-массив правил'], errors: ['Некорректный JSON-массив правил'] }; }
    }
    const parsed = parseRoutingDsl(state.routePresetEditDsl, state.routePresetEditTarget || 'outbound:proxy');
    parsed.name = state.routePresetEditTitle || 'Новая подборка';
    return parsed;
  }

  function clearRoutePresetEditor() {
    state.routePresetEditor = '';
    state.routePresetEditTitle = '';
    state.routePresetEditDetail = '';
    state.routePresetEditIcon = '';
    state.routePresetEditDsl = '';
    state.routePresetEditTarget = 'outbound:proxy';
    state.routePresetEditPreview = null;
    state.routePresetEditChecked = false;
  }

  function newRoutingPreset() {
    state.routeRuleDialog = false;
    state.routePresetDialog = true;
    state.routePresetEditor = 'custom:new';
    state.routePresetEditTitle = '';
    state.routePresetEditDetail = '';
    state.routePresetEditIcon = '';
    state.routePresetEditDsl = '';
    state.routePresetEditTarget = 'outbound:proxy';
    state.routePresetEditPreview = null;
    state.routePresetEditChecked = false;
    state.message = '';
    render();
  }

  function editRoutingPreset(key) {
    const rules = routePresetRules(key);
    if (!rules.length) return;
    const title = routePresetTitle(key);
    state.routeRuleDialog = false;
    state.routePresetDialog = true;
    state.routePresetEditor = key;
    state.routePresetEditTitle = title;
    state.routePresetEditDetail = routePresetDetail(key);
    state.routePresetEditIcon = routePresetIconFieldValue(key, routePresetData(key) || {});
    state.routePresetEditDsl = [`# ${title}`, ...rules.flatMap(routeRuleToDslLines)].join('\n');
    const targets = [...new Set(rules.map((rule) => !rule.outboundTag && rule.balancerTag ? `balancer:${rule.balancerTag}` : `outbound:${rule.outboundTag || 'proxy'}`))];
    state.routePresetEditTarget = targets.length === 1 ? targets[0] : 'outbound:proxy';
    // Keep explicit arrows only for rules whose destination differs from the picker.
    if (targets.length === 1) state.routePresetEditDsl = state.routePresetEditDsl.replace(/ -> [^\n]+/g, '');
    const editableFields = new Set(['type', 'outboundTag', 'balancerTag', 'ruleTag', 'domain', 'ip', 'source', 'inboundTag', 'network', 'port']);
    if (rules.some((rule) => Object.keys(rule).some((key) => !editableFields.has(key)))) {
      // Advanced conditions cannot be flattened into simple lines without data loss.
      state.routePresetEditDsl = JSON.stringify(rules.map((rule) => {
        const copy = { ...rule };
        if (String(copy.ruleTag || '').startsWith('ruopenray-rule:')) delete copy.ruleTag;
        return copy;
      }), null, 2);
    }
    state.routePresetEditPreview = parseRoutePresetEditor();
    state.routePresetEditChecked = false;
    state.message = '';
    render();
  }

  function previewRoutePresetEdit() {
    state.routePresetEditPreview = parseRoutePresetEditor();
    state.routePresetEditChecked = true;
    state.message = '';
    render();
  }

  function routePresetCheckResultView(preview) {
    const stats = dslPreviewStats(preview);
    const tone = stats.total && !preview.errors?.length ? 'ok' : 'bad';
    const text = stats.total
      ? `Распознано правил: ${stats.total}. Через proxy: ${stats.proxy}, напрямую: ${stats.direct}, блокировка: ${stats.block}, другое: ${stats.other}.`
      : 'Правила пока не распознаны. Вставьте строки маршрутизации и нажмите “Проверить” еще раз.';
    return `
      <div class="preset-check-result ${tone}">
        <strong>Результат проверки</strong>
        <span>${escapeHtml(text)}</span>
        ${(preview.warnings || []).length ? `<ul>${preview.warnings.slice(0, 6).map((warning) => `<li>${escapeHtml(warning)}</li>`).join('')}</ul>` : ''}
      </div>
      ${dslPreviewView(preview)}
    `;
  }

  function applyRoutePresetEdit() {
    const parsed = parseRoutePresetEditor();
    state.routePresetEditPreview = parsed;
    state.routePresetEditChecked = true;
    if (parsed.errors?.length || !parsed.rules.length) {
      state.message = parsed.errors?.[0] || 'Не нашёл правил в изменённом сценарии';
      render();
      return;
    }
    const currentRules = routeRules();
    const seen = new Set(currentRules.map(routeRuleConditionKey));
    const rules = [];
    for (const rule of parsed.rules.map(normalizePresetRule)) {
      const key = routeRuleConditionKey(rule);
      if (seen.has(key)) continue;
      seen.add(key);
      rules.push(rule);
    }
    if (!rules.length) {
      state.message = 'Все правила этой подборки уже есть в маршрутизации';
      render();
      return;
    }
    const title = state.routePresetEditTitle.trim() || routePresetTitle(state.routePresetEditor);
    groupPresetRules(state.routePresetEditor, rules, title);
    setRoutingDraft([...rules, ...currentRules]);
    clearRoutePresetEditor();
    state.routePresetDialog = false;
    state.selectedRoutePresets = [];
    state.message = `Добавлена подборка после правки: ${title}. Новых правил: ${rules.length}`;
    render();
  }

  async function saveRoutePresetEdit() {
    const parsed = parseRoutePresetEditor();
    state.routePresetEditPreview = parsed;
    state.routePresetEditChecked = true;
    if (parsed.errors?.length || !parsed.rules.length) {
      state.message = parsed.errors?.[0] || 'Не нашёл правил в сценарии';
      render();
      return;
    }
    const title = state.routePresetEditTitle.trim() || 'Новая подборка';
    const key = state.routePresetEditor || 'custom:new';
    const existingId = key.startsWith('custom:') && key !== 'custom:new' ? key.slice(7) : '';
    const id = existingId || scenarioIdFromTitle(title);
    const icon = routePresetIconForSave(key);
    const preset = {
      title,
      detail: state.routePresetEditDetail.trim(),
      rules: parsed.rules.map((rule) => JSON.parse(JSON.stringify(rule))),
      preserveMixed: true,
      updatedAt: new Date().toISOString()
    };
    if (icon) preset.icon = icon;
    const next = { ...state.customRoutePresets, [id]: preset };
    if (state.token && !(await saveCustomRoutePresets(next))) return;
    state.customRoutePresets = next;
    state.routePresetEditor = '';
    state.routePresetDialog = false;
    state.selectedRoutePresets = [`custom:${id}`];
    state.message = `Подборка сохранена: ${title}`;
    render();
  }

  async function deleteCustomRoutePreset(key) {
    const id = String(key || '').startsWith('custom:') ? String(key).slice(7) : '';
    if (!id || !state.customRoutePresets[id]) return;
    const title = state.customRoutePresets[id].title || id;
    const next = { ...state.customRoutePresets };
    delete next[id];
    if (state.token && !(await saveCustomRoutePresets(next))) return;
    state.customRoutePresets = next;
    state.selectedRoutePresets = state.selectedRoutePresets.filter((item) => item !== key);
    state.message = `Подборка удалена: ${title}`;
    render();
  }

  function removeRoutingRule(index) {
    const current = routeRules();
    if (current[index]) {
      delete state.routeNames[routeRuleKey(current[index])];
      saveRouteNames();
    }
    const rules = current.filter((_, ruleIndex) => ruleIndex !== index);
    setRoutingDraft(rules);
    state.message = 'Правило удалено из черновика';
    render();
  }

  function removeRoutingRuleRange(fromStart, fromEnd, title = '') {
    const current = routeRules();
    const length = fromEnd - fromStart;
    if (fromStart < 0 || fromEnd > current.length || length <= 0) return;
    current.slice(fromStart, fromEnd).forEach((rule) => {
      delete state.routeNames[routeRuleKey(rule)];
    });
    saveRouteNames();
    setRoutingDraft(current.filter((_, ruleIndex) => ruleIndex < fromStart || ruleIndex >= fromEnd));
    state.message = title
      ? `Подборка удалена из черновика: ${title}`
      : `Удалено правил из черновика: ${length}`;
    render();
  }

  function disableRoutingRule(index) {
    const current = routeRules();
    const rule = current[index];
    if (!rule) return;
    const info = describeRouteRule(rule);
    const name = routeRuleName(rule, info);
    state.disabledRouteRules = [
      { id: `disabled-${Date.now()}-${index}`, rule: JSON.parse(JSON.stringify(rule)), name, disabledAt: new Date().toISOString() },
      ...state.disabledRouteRules
    ].slice(0, 120);
    saveDisabledRouteRules();
    setRoutingDraft(current.filter((_, ruleIndex) => ruleIndex !== index));
    state.message = `Правило отключено без удаления: ${name}`;
    render();
  }

  function disableRoutingRuleRange(fromStart, fromEnd, title = '') {
    const current = routeRules();
    const length = fromEnd - fromStart;
    if (fromStart < 0 || fromEnd > current.length || length <= 0) return;
    const disabled = current.slice(fromStart, fromEnd).map((rule, offset) => {
      const info = describeRouteRule(rule);
      return {
        id: `disabled-${Date.now()}-${fromStart + offset}`,
        rule: JSON.parse(JSON.stringify(rule)),
        name: routeRuleName(rule, info),
        disabledAt: new Date().toISOString()
      };
    });
    state.disabledRouteRules = [...disabled, ...state.disabledRouteRules].slice(0, 160);
    saveDisabledRouteRules();
    setRoutingDraft(current.filter((_, ruleIndex) => ruleIndex < fromStart || ruleIndex >= fromEnd));
    state.message = title
      ? `Подборка отключена без удаления: ${title}`
      : `Отключено правил без удаления: ${length}`;
    render();
  }

  function removeSelectedRoutingRules() {
    const indexes = selectedRouteRuleIndexes();
    if (!indexes.length) {
      state.message = 'Отметьте хотя бы одно правило для удаления';
      render();
      return;
    }
    const selected = new Set(indexes);
    const current = routeRules();
    indexes.forEach((index) => {
      if (current[index]) delete state.routeNames[routeRuleKey(current[index])];
    });
    saveRouteNames();
    setRoutingDraft(current.filter((_, ruleIndex) => !selected.has(ruleIndex)));
    state.selectedRouteRuleIndexes = [];
    state.routeGroupDialog = false;
    state.message = `Удалено выбранных правил из черновика: ${indexes.length}`;
    render();
  }

  async function disableSelectedRoutingRules() {
    const indexes = selectedRouteRuleIndexes();
    if (!indexes.length) {
      state.message = 'Отметьте хотя бы одно правило для отключения';
      render();
      return;
    }
    const selected = new Set(indexes);
    const current = routeRules();
    const disabled = indexes.map((index) => {
      const rule = current[index];
      if (!rule) return null;
      const info = describeRouteRule(rule);
      return {
        id: `disabled-${Date.now()}-${index}`,
        rule: JSON.parse(JSON.stringify(rule)),
        name: routeRuleName(rule, info),
        disabledAt: new Date().toISOString()
      };
    }).filter(Boolean);
    if (!disabled.length) return;
    const archived = [...disabled, ...state.disabledRouteRules];
    if (archived.length > 200) {
      state.message = 'В списке отключённых правил не хватает места (лимит 200). Удалите ненужные сохранённые записи; выбранные правила пока не изменены.';
      render();
      return;
    }
    const fingerprint = JSON.stringify(current);
    if (state.token) {
      try {
        const result = await request('/api/routing/disabled', { method: 'POST', body: JSON.stringify({ rules: archived }) });
        if (result?.ok !== true || !Array.isArray(result.rules) || result.rules.length !== archived.length) throw new Error('Не удалось сохранить все отключённые правила');
      } catch (error) {
        state.message = error.message || 'Не удалось сохранить отключённые правила; черновик не изменён';
        render();
        return;
      }
      if (JSON.stringify(routeRules()) !== fingerprint) {
        state.message = 'За время сохранения список правил изменился. Выбранные правила сохранены в отключённых, но из нового черновика не удалены.';
        state.disabledRouteRules = archived;
        render();
        return;
      }
    }
    state.disabledRouteRules = archived;
    setRoutingDraft(current.filter((_, ruleIndex) => !selected.has(ruleIndex)));
    state.selectedRouteRuleIndexes = [];
    state.routeGroupDialog = false;
    state.message = `Отключено выбранных правил без удаления: ${disabled.length}`;
    render();
  }

  function restoreDisabledRouteRule(id) {
    const item = state.disabledRouteRules.find((entry) => entry.id === id);
    if (!item?.rule) return;
    state.disabledRouteRules = state.disabledRouteRules.filter((entry) => entry.id !== id);
    saveDisabledRouteRules();
    setRoutingDraft([item.rule, ...routeRules()]);
    if (item.name) setRouteRuleName(item.rule, item.name);
    state.message = `Правило возвращено наверх списка: ${item.name || 'без названия'}`;
    render();
  }

  function deleteDisabledRouteRule(id) {
    state.disabledRouteRules = state.disabledRouteRules.filter((entry) => entry.id !== id);
    saveDisabledRouteRules();
    state.message = 'Отключенное правило удалено из панели';
    render();
  }

  function routeRuleListItem(rule, index, condKey) {
    const info = describeRouteRule(rule);
    const presets = routeRulePresetMatches(rule, condKey);
    return { kind: 'rule', rule, index, info, name: routeRuleName(rule, info), source: routeRuleSourceWithPresets(rule, presets), presets, category: routeCategoryForRule?.(rule) };
  }

  function visibleRoutingRuleItems(limit = 80) {
    const rules = routeRules();
    const ruleKeys = rules.map(routeRuleConditionKey);
    const items = [];
    for (let index = 0; index < rules.length;) {
      const legacy = legacyNamedPresetGroupAt(rules, index, ruleKeys);
      if (legacy) {
        const group = { kind: 'customGroup', origin: 'presetGroup', key: `legacy:${legacy.key}:${index}`, preset: legacy.preset, title: legacy.title, index,
          items: rules.slice(index, legacy.end).map((rule, offset) => routeRuleListItem(rule, index + offset, ruleKeys[index + offset])) };
        items.push(group);
        index = legacy.end;
        continue;
      }
      const savedName = state.routeNames?.[routeRuleKey(rules[index])] || '';
      const hasNamedNeighbours = savedName && !rules[index].ruleTag && rules[index + 1] && !rules[index + 1].ruleTag &&
        state.routeNames?.[routeRuleKey(rules[index + 1])] === savedName;
      const sequence = routeGroupId(rules[index], state.routeNames) || hasNamedNeighbours ? null : routePresetSequenceAt(rules, index, ruleKeys);
      if (sequence) {
        if (sequence.rules.every((rule) => isRuOpenRayManagedRoute(rule))) {
          index += sequence.rules.length;
          continue;
        }
        const group = {
          kind: 'presetGroup',
          key: sequence.key,
          preset: sequence.preset,
          title: sequence.title,
          index,
          items: sequence.rules.map((_, offset) => routeRuleListItem(rules[index + offset], index + offset, ruleKeys[index + offset]))
        };
        items.push(group);
        index += sequence.rules.length;
        continue;
      }
      if (isRuOpenRayManagedRoute(rules[index])) {
        index += 1;
        continue;
      }
      const customName = state.routeNames?.[routeRuleKey(rules[index])] || '';
      const groupId = routeGroupId(rules[index], state.routeNames);
      if (customName) {
        let end = index + 1;
        while (
          end < rules.length &&
          !isRuOpenRayManagedRoute(rules[end]) &&
          (groupId ? routeGroupId(rules[end], state.routeNames) === groupId :
            !rules[end].ruleTag && !rules[index].ruleTag && state.routeNames?.[routeRuleKey(rules[end])] === customName)
        ) {
          end += 1;
        }
        if (groupId || end - index > 1) {
          const sourceKey = groupId && state.routeNames?.[`@group-source:${groupId}`];
          const sourcePreset = sourceKey ? routePresetData(sourceKey) : state.customRoutePresets?.[groupId];
          const group = {
            kind: 'customGroup',
            origin: sourceKey ? 'presetGroup' : 'customGroup',
            key: `custom:${groupId || customName}`,
            preset: { ...sourcePreset, title: customName, detail: sourcePreset?.detail || 'Пользовательская группа правил' },
            title: customName,
            index,
            items: rules.slice(index, end).map((rule, offset) => routeRuleListItem(rule, index + offset, ruleKeys[index + offset]))
          };
          items.push(group);
          index = end;
          continue;
        }
      }
      const item = routeRuleListItem(rules[index], index, ruleKeys[index]);
      items.push(item);
      index += 1;
    }
    return projectRoutingItems(items, state, limit);
  }

  function managedRoutingRuleItems() {
    return routeRules()
      .map((rule, index) => ({ rule, index }))
      .filter(({ rule }) => isRuOpenRayManagedRoute(rule))
      .map(({ rule, index }) => routeRuleListItem(rule, index));
  }

  function managedRouteSettingsJump(rule) {
    if (rule?.outboundTag === 'ruopenray-api') return { tab: 'diagnostics', label: 'Открыть диагностику' };
    if (rule?.outboundTag === 'dns-out') return { tab: 'dns', label: 'Открыть DNS' };
    if (Array.isArray(rule?.inboundTag) && rule.inboundTag.includes('transparent_ipv4')) {
      return { tab: 'routing', routingView: 'intercept', label: 'Открыть перехват' };
    }
    return { tab: 'routing', routingView: 'rules', label: 'Настроить' };
  }

  function managedRoutesPanel(items) {
    if (!items.length) return '';
    return `<details class="route-system-panel">
      <summary>
        <span>Служебные правила RuOpenRay</span>
        <small>${ruleCountLabel(items.length)} · управляются через DNS, Перехват и Диагностику</small>
      </summary>
      <div class="route-system-explainer">
        <strong>Как работает перехват LAN-трафика</strong>
        <p>Firewall OpenWrt через nftables выбирает пакеты LAN-клиентов и отправляет их во входящий поток Xray <code>transparent_ipv4</code>. После этого обычные правила Xray сверху вниз решают, куда пойдет трафик: через proxy, напрямую или в блокировку.</p>
        <p>Служебное правило для <code>transparent_ipv4</code> оставляет локальные и приватные адреса напрямую. Это защита от ситуации, когда перехват случайно ломает доступ к роутеру, DHCP, DNS или устройствам в домашней сети.</p>
      </div>
      <div class="route-system-list">
        ${items.map((item) => {
          const jump = managedRouteSettingsJump(item.rule);
          return `<article class="route-system-row">
            <div>
              <strong>${escapeHtml(item.name)}</strong>
              <span>${escapeHtml(item.info.detail || item.info.value)}</span>
              <small>${escapeHtml(item.info.value)} → ${escapeHtml(item.info.outbound)}</small>
            </div>
            <button class="btn secondary" type="button" data-tab-jump="${escapeHtml(jump.tab)}" ${jump.routingView ? `data-routing-view-jump="${escapeHtml(jump.routingView)}"` : ''}>${escapeHtml(jump.label)}</button>
          </article>`;
        }).join('')}
      </div>
    </details>`;
  }

  function routePreviewValue(value) {
    return String(value || '')
      .replace(/^domain:/, '')
      .replace(/^regexp:/, '')
      .replace(/^full:/, '')
      .replace(/\\/g, '')
      .trim();
  }

  function routeConditionGroups(rule) {
    const groups = [];
    const add = (kind, values) => {
      const list = Array.isArray(values) ? values.filter(Boolean) : (values ? [values] : []);
      if (!list.length) return;
      const label = routeKinds[kind] || kind;
      const readableValues = kind === 'inboundTag'
        ? list.map((value) => readableRouteTag(value))
        : kind === 'domain'
        ? displayRouteDomainValues(list)
        : list;
      groups.push({ kind, label, values: readableValues, rawValues: list });
    };
    add('domain', rule?.domain);
    add('ip', rule?.ip);
    add('source', rule?.source);
    add('inboundTag', rule?.inboundTag);
    add('port', rule?.port);
    if (!groups.length) {
      const target = routeTarget(rule || {});
      add(target.kind, target.values);
    }
    return groups;
  }

  function routeConditionMeta(groups, network) {
    const parts = [];
    for (const group of groups) {
      parts.push(`${group.label} · ${group.values.length} знач.`);
    }
    if (network) parts.push(network);
    return parts;
  }

  function routeValuesPreviewHtml(rule, info, index) {
    const groups = routeConditionGroups(rule || {});
    const network = rule?.network || '';
    const meta = routeConditionMeta(groups, network);
    const total = groups.reduce((sum, group) => sum + group.values.length, 0);
    const chips = groups
      .flatMap((group) => group.values.map((value) => ({ group, value: routePreviewValue(value) })))
      .filter(({ value }) => Boolean(value))
      .slice(0, 3);
    const title = groups
      .map((group) => `${group.label}: ${group.rawValues.join(', ')}`)
      .join('\n');
    return `<div class="route-main route-main-preview">
      <div class="route-meta-line">${meta.map((item) => `<span>${escapeHtml(item)}</span>`).join('')}</div>
      <div class="route-value-chips" title="${escapeHtml(title || info.fullValue)}">
        ${chips.length ? chips.map(({ value }) => `<code>${escapeHtml(value)}</code>`).join('') : `<code>${escapeHtml(info.value)}</code>`}
        ${total > chips.length ? `<button type="button" data-route-values-panel="${index}">+${total - chips.length}</button>` : ''}
      </div>
    </div>`;
  }

  function routeValuesDrawer() {
    if (state.routeValuesDrawerIndex === null || state.routeValuesDrawerIndex === undefined || state.routeValuesDrawerIndex === '') return '';
    const index = Number(state.routeValuesDrawerIndex);
    if (!Number.isInteger(index) || index < 0) return '';
    const rule = routeRules()[index];
    if (!rule) return '';
    const info = describeRouteRule(rule);
    const groups = routeConditionGroups(rule || {});
    const values = groups.flatMap((group) => group.values.map((value) => ({ group, value })));
    const anchor = state.routeValuesDrawerAnchor && typeof state.routeValuesDrawerAnchor === 'object' ? state.routeValuesDrawerAnchor : null;
    const anchorStyle = anchor && Number.isFinite(Number(anchor.top)) && Number.isFinite(Number(anchor.left))
      ? ` style="--route-values-drawer-top:${Math.max(12, Number(anchor.top))}px;--route-values-drawer-left:${Math.max(12, Number(anchor.left))}px;--route-values-drawer-right:auto;--route-values-drawer-max-height:${Math.max(220, Number(anchor.maxHeight) || 420)}px"`
      : '';
    return `<aside class="route-values-drawer" aria-label="Значения правила"${anchorStyle}>
      <header>
        <div>
          <strong>${escapeHtml(routeRuleName(rule, info))}</strong>
          <span>${escapeHtml(routeConditionMeta(groups, rule.network).join(' · '))}</span>
        </div>
        <button class="icon-btn" type="button" data-route-values-panel-close aria-label="Закрыть">×</button>
      </header>
      <div class="route-values-list">
        ${values.map(({ group, value }) => `<code><span>${escapeHtml(group.label)}</span>${escapeHtml(value)}</code>`).join('')}
      </div>
    </aside>`;
  }

  function routeRowHtml(item, options, rulesLength) {
    const { index, info, name, source, presets = [] } = item;
    const nested = Boolean(item.nested);
    const nestedEditable = nested && Boolean(item.nestedEditable);
    const displayOrder = Number.isFinite(Number(item.displayOrderStart)) ? Number(item.displayOrderStart) : index + 1;
    const groupStart = Number.isFinite(Number(item.groupStart)) ? Number(item.groupStart) : -1;
    const groupEnd = Number.isFinite(Number(item.groupEnd)) ? Number(item.groupEnd) : -1;
    const canMoveNestedUp = nested && groupStart >= 0 && index > groupStart;
    const canMoveNestedDown = nested && groupEnd > groupStart && index < groupEnd - 1;
    const selectedTarget = encodedRouteTarget(item.rule);
    const category = routeCategoryForRule(item.rule);
    const managed = isRuOpenRayManagedRoute(item.rule);
    const pinned = state.routeDefaultLast !== false && isDefaultRoute(item.rule) && !managed;
    const displayLocked = routeDisplayRestricted(state);
    const dragLocked = managed || pinned || displayLocked;
    const targetLocked = managed || (nested && !nestedEditable);
    const editLocked = managed;
    const actionLocked = managed || (nested && !nestedEditable);
    const selectableForGroup = !managed;
    const selectedForGroup = selectableForGroup && (state.selectedRouteRuleIndexes || []).includes(index);
    const moveUpAttrs = nested
      ? `data-route-group-child-move="${index}" data-route-group-child-start="${groupStart}" data-route-group-child-end="${groupEnd}" data-direction="-1"`
      : `data-route-move="${index}" data-direction="-1"`;
    const moveDownAttrs = nested
      ? `data-route-group-child-move="${index}" data-route-group-child-start="${groupStart}" data-route-group-child-end="${groupEnd}" data-direction="1"`
      : `data-route-move="${index}" data-direction="1"`;
    const moveUpDisabled = displayLocked || managed || pinned || (nested ? !canMoveNestedUp : index === 0);
    const moveDownDisabled = displayLocked || managed || (nested ? !canMoveNestedDown : index === rulesLength - 1);
    const targetOptions = options.some((option) => option.value === selectedTarget)
      ? options
      : [{ value: selectedTarget, label: !item.rule.outboundTag && item.rule.balancerTag ? `Балансировщик · ${proxyDisplayName(item.rule.balancerTag)}` : proxyDisplayName(readableRouteTag(item.rule.outboundTag || 'не задано'), state.serverMeta?.[item.rule.outboundTag]) }, ...options];
    const section = routeSectionDefinitions().find((entry) => entry.id === category) || routeSectionDefinitions().find((entry) => entry.id === 'other');
    const dragAttrs = dragLocked
      ? ''
      : nested
        ? `data-route-group-child-index="${index}" data-route-group-child-start="${groupStart}" data-route-group-child-end="${groupEnd}"`
        : `data-route-index="${index}" data-route-range-start="${index}" data-route-range-end="${index + 1}"`;
    const matchedPreset = !nested ? (presets[0] || routePresetBySavedTitle(name)) : null;
    const matchedPresetData = matchedPreset
      ? (externalRoutePreset(matchedPreset.key) || routeBundles[matchedPreset.key] || routePresets[matchedPreset.key] || customRoutePreset(matchedPreset.key) || { title: matchedPreset.title })
      : null;
    const presetIcon = matchedPreset
      ? routePresetIconView(escapeHtml, matchedPreset.key, matchedPresetData, 'compact route-row-preset-icon')
      : '<span class="route-preset-icon compact route-row-preset-icon route-row-preset-icon-empty" aria-hidden="true"></span>';
    return `<article class="route-row route-row-${escapeHtml(category)} ${managed ? 'route-row-managed' : ''} ${nested ? 'route-row-nested' : ''} ${selectedForGroup ? 'route-row-selected' : ''}" draggable="${dragLocked ? 'false' : 'true'}" ${dragAttrs}>
      <div class="route-order">
        <label class="route-select-check" title="${selectableForGroup ? 'Выбрать правило для массового действия' : 'Служебное правило управляется настройками RuOpenRay'}" aria-label="Выбрать правило">
          <input type="checkbox" data-route-select="${index}" ${selectedForGroup ? 'checked' : ''} ${selectableForGroup ? '' : 'disabled'} />
          <span></span>
        </label>
        <button class="route-drag-handle" type="button" ${dragLocked ? 'disabled' : ''} title="${managed ? 'Служебное правило управляется настройками RuOpenRay' : nested ? 'Перетащить внутри подборки' : 'Перетащить правило'}" aria-label="${managed ? 'Служебное правило управляется настройками RuOpenRay' : nested ? 'Перетащить правило внутри подборки' : 'Перетащить правило'}">${managed ? '•' : interfaceIcon('grip')}</button>
        <span>${displayOrder}</span>
      </div>
      <div class="route-kind-stack">
        <span class="route-category route-category-${escapeHtml(category)}">${escapeHtml(section?.title || 'Другое')}</span>
        <span class="route-kind">${escapeHtml(info.kind)}</span>
      </div>
      ${presetIcon}
      <div class="route-title">
        <strong title="${escapeHtml(name)}">${escapeHtml(name)}</strong>
        <span>${escapeHtml(source)} · выше = раньше</span>
        ${presets.length ? `<div class="route-preset-tags">${presets.slice(0, 3).map((preset) => `<em>${escapeHtml(preset.title)}</em>`).join('')}${presets.length > 3 ? `<em>+${presets.length - 3}</em>` : ''}</div>` : ''}
      </div>
      ${routeValuesPreviewHtml(item.rule, info, index)}
      <select class="route-outbound" data-route-target="${index}" ${targetLocked ? 'disabled' : ''} title="${managed ? 'Служебное правило меняется через профильный раздел' : nested && !nestedEditable ? 'Назначение меняется для всей подборки в верхней строке' : nestedEditable ? 'Назначение этого правила внутри пользовательской группы' : ''}">
        ${targetOptions.map((option) => `<option value="${escapeHtml(option.value)}" ${selectedTarget === option.value ? 'selected' : ''}>${escapeHtml(option.label)}</option>`).join('')}
      </select>
      <div class="route-actions">
        <button class="icon-btn route-action-btn edit" type="button" data-route-edit="${index}" ${editLocked ? 'disabled' : ''} title="${managed ? 'Служебное правило меняется через DNS, Перехват, Защиту от утечек или Статистику Xray' : nestedEditable ? 'Править правило внутри пользовательской группы' : nested ? 'Править правило и сохранить как измененную копию подборки' : 'Править'}" aria-label="Править правило">✎</button>
        <details class="row-more-menu">
          <summary class="icon-btn route-action-btn row-more-trigger" title="Ещё действия" aria-label="Ещё действия с правилом">⋯</summary>
          <div class="row-more-popover" role="menu">
            <button class="row-more-item move-up" type="button" role="menuitem" ${moveUpAttrs} ${moveUpDisabled ? 'disabled' : ''} title="${nested ? 'Поднять внутри подборки' : 'Поднять выше'}" aria-label="${nested ? 'Поднять правило внутри подборки' : 'Поднять правило выше'}"><span aria-hidden="true">↑</span><span>Поднять выше</span></button>
            <button class="row-more-item move-down" type="button" role="menuitem" ${moveDownAttrs} ${moveDownDisabled ? 'disabled' : ''} title="${nested ? 'Опустить внутри подборки' : 'Опустить ниже'}" aria-label="${nested ? 'Опустить правило внутри подборки' : 'Опустить правило ниже'}"><span aria-hidden="true">↓</span><span>Опустить ниже</span></button>
            <button class="row-more-item copy" type="button" role="menuitem" data-route-duplicate="${index}" ${actionLocked ? 'disabled' : ''} title="${managed ? 'Служебное правило не дублируется' : nested && !nestedEditable ? 'Раскройте или сохраните подборку как свою, чтобы дублировать правило' : 'Дублировать правило'}" aria-label="Дублировать правило"><span aria-hidden="true">⧉</span><span>Дублировать</span></button>
            <button class="row-more-item disable" type="button" role="menuitem" data-route-disable="${index}" ${actionLocked ? 'disabled' : ''} title="${managed ? 'Служебное правило нельзя поставить на паузу из общего списка' : nestedEditable ? 'Отключить это правило из группы без удаления' : nested ? 'Отключайте подборку целиком или раскройте ее в редакторе' : 'Отключить без удаления'}" aria-label="Отключить правило без удаления"><span aria-hidden="true">⏸</span><span>Отключить</span></button>
            <button class="row-more-item danger" type="button" role="menuitem" data-route-delete="${index}" ${actionLocked ? 'disabled' : ''} title="${managed ? 'Служебное правило удаляется отключением соответствующей функции' : nestedEditable ? 'Удалить это правило из группы' : nested ? 'Удаляйте подборку целиком или раскройте ее в редакторе' : 'Удалить'}" aria-label="Удалить правило"><span aria-hidden="true">×</span><span>Удалить</span></button>
          </div>
        </details>
      </div>
    </article>`;
  }

  function compactRouteTargetLabel(label) {
    return String(label || '')
      .replace(/[\u{1F1E6}-\u{1F1FF}]{2}\s*/gu, '')
      .replace(/^[A-Z]{2}\s+(?=\S)/, '')
      .trim();
  }

  function routePresetGroupRowHtml(item, options, rulesLength) {
    const customGroup = item.kind === 'customGroup';
    if (item.partial) {
      return `<details class="route-display-group route-filtered-group" open data-details-key="routing:filtered:${escapeHtml(item.key)}:${item.index}">
        <summary><strong>${escapeHtml(item.title)}</strong><span>Совпало ${item.items.length} из ${item.totalItems} правил</span></summary>
        <div class="route-preset-group-children">${item.items.map((child) => routeRowHtml({ ...child, nested: true, nestedEditable: customGroup,
          groupStart: item.index, groupEnd: item.rangeEnd, displayOrderStart: child.index + 1 }, options, rulesLength)).join('')}</div>
      </details>`;
    }
    const displayLocked = routeDisplayRestricted(state);
    const start = item.index + 1;
    const end = item.index + item.items.length;
    const displayStart = Number.isFinite(Number(item.displayOrderStart)) ? Number(item.displayOrderStart) : start;
    const displayEnd = Number.isFinite(Number(item.displayOrderEnd)) ? Number(item.displayOrderEnd) : end;
    const icon = routePresetIconView(escapeHtml, item.key, item.preset || {}, 'compact route-row-preset-icon');
    const detail = customGroup ? (item.preset?.detail || 'Пользовательская группа правил') : routePresetDetail(item.key);
    const encodedTargets = [...new Set(item.items.map(({ rule }) => encodedRouteTarget(rule)).filter(Boolean))];
    const selectedTarget = encodedTargets.length === 1 ? encodedTargets[0] : '__mixed__';
    const category = selectedTarget === '__mixed__' ? 'other' : routeCategoryForRule(item.items[0].rule);
    const categoryTitle = selectedTarget === '__mixed__' ? 'Разные назначения'
      : routeSectionDefinitions().find(entry => entry.id === category)?.title || 'Другое';
    const targetOptions = selectedTarget === '__mixed__'
      ? [{ value: '__mixed__', label: 'Разные назначения', disabled: true }, ...options]
      : options.some((option) => option.value === selectedTarget)
        ? options
        : [{ value: selectedTarget, label: proxyDisplayName(readableRouteTag(selectedTarget.replace(/^(outbound|balancer):/, '') || 'не задано'), state.serverMeta?.[selectedTarget.replace(/^(outbound|balancer):/, '')]) }, ...options];
    const startIndex = item.index;
    const endIndex = item.index + item.items.length;
    const detailsKey = `routing:preset-group:${item.key}:${startIndex}:${endIndex}`;
    const selectionIndexes = item.items.map((child) => child.index).filter((index) => !isRuOpenRayManagedRoute(routeRules()[index]));
    const selectionCount = selectionIndexes.filter((index) => (state.selectedRouteRuleIndexes || []).includes(index)).length;
    return `<details class="route-preset-group-row" draggable="${!displayLocked}" data-details-key="${escapeHtml(detailsKey)}" ${displayLocked ? '' : `data-route-index="${item.index}" data-route-range-start="${item.index}" data-route-range-end="${item.index + item.items.length}"`} data-route-preset-group="${escapeHtml(item.key)}">
      <summary class="route-row route-preset-summary">
        <div class="route-order">
          <label class="route-select-check" title="Выбрать все правила группы">
            <input class="route-group-select" type="checkbox" data-route-select-group="${selectionIndexes.join(',')}" ${selectionCount === selectionIndexes.length && selectionCount ? 'checked' : ''} ${selectionCount && selectionCount < selectionIndexes.length ? 'data-indeterminate' : ''} aria-label="Выбрать правила группы ${escapeHtml(item.title)}" ${selectionIndexes.length ? '' : 'disabled'} />
            <span></span>
          </label>
          <button class="route-drag-handle" type="button" ${displayLocked ? 'disabled' : ''} title="Перетащить подборку" aria-label="Перетащить подборку">${interfaceIcon('grip')}</button>
          <span>${displayStart === displayEnd ? displayStart : `${displayStart}–${displayEnd}`}</span>
        </div>
        <div class="route-kind-stack">
          <span class="route-category route-category-${escapeHtml(category)}">${escapeHtml(categoryTitle)}</span>
          <span class="route-kind route-group-kind">${customGroup ? 'Группа' : 'Подборка'}</span>
        </div>
        ${icon}
        <div class="route-title">
          <strong title="${escapeHtml(item.title)}">${escapeHtml(item.title)}</strong>
          <span>${ruleCountLabel(item.items.length)}</span>
        </div>
        <div class="route-main route-group-description" title="${escapeHtml(detail || '')}">${escapeHtml(detail || '')}</div>
        <select class="route-outbound route-group-outbound" data-route-group-target data-route-group-target-start="${startIndex}" data-route-group-target-end="${endIndex}" title="Куда отправлять всю подборку">
          ${targetOptions.map((option) => `<option value="${escapeHtml(option.value)}" ${option.disabled ? 'disabled' : ''} ${selectedTarget === option.value ? 'selected' : ''}>${escapeHtml(compactRouteTargetLabel(option.label))}</option>`).join('')}
        </select>
        <div class="route-actions route-preset-group-actions">
          ${customGroup
            ? `<button class="icon-btn route-action-btn edit" type="button" data-route-custom-group-edit-key="${escapeHtml(detailsKey)}" data-route-group-title="${escapeHtml(item.title)}" title="Раскрыть и править правила группы" aria-label="Править группу">✎</button>`
            : `<button class="icon-btn route-action-btn edit" type="button" data-route-preset-edit="${escapeHtml(item.key)}" title="Править подборку" aria-label="Править подборку">✎</button>`}
          <details class="row-more-menu">
            <summary class="icon-btn route-action-btn row-more-trigger" title="Ещё действия" aria-label="Ещё действия с группой">⋯</summary>
            <div class="row-more-popover" role="menu">
              <button role="menuitem" class="row-more-item move-up" type="button" data-route-group-move-start="${startIndex}" data-route-group-move-end="${endIndex}" data-direction="-1" ${displayLocked || startIndex === 0 ? 'disabled' : ''} title="Поднять подборку выше" aria-label="Поднять подборку выше"><span aria-hidden="true">↑</span><span>Поднять выше</span></button>
              <button role="menuitem" class="row-more-item move-down" type="button" data-route-group-move-start="${startIndex}" data-route-group-move-end="${endIndex}" data-direction="1" ${displayLocked || endIndex >= rulesLength ? 'disabled' : ''} title="Опустить подборку ниже" aria-label="Опустить подборку ниже"><span aria-hidden="true">↓</span><span>Опустить ниже</span></button>
              <button role="menuitem" class="row-more-item disable" type="button" data-route-group-disable-start="${startIndex}" data-route-group-disable-end="${endIndex}" data-route-group-title="${escapeHtml(item.title)}" title="Отключить подборку без удаления" aria-label="Отключить подборку без удаления"><span aria-hidden="true">⏸</span><span>Отключить без удаления</span></button>
              <button role="menuitem" class="row-more-item danger" type="button" data-route-group-delete-start="${startIndex}" data-route-group-delete-end="${endIndex}" data-route-group-title="${escapeHtml(item.title)}" title="Удалить подборку" aria-label="Удалить подборку"><span aria-hidden="true">×</span><span>Удалить подборку</span></button>
            </div>
          </details>
        </div>
      </summary>
      <div class="route-preset-group-children">
        ${item.items.map((child, childOffset) => routeRowHtml({ ...child, nested: true, nestedEditable: customGroup, groupStart: startIndex, groupEnd: endIndex, displayOrderStart: displayStart + childOffset }, options, rulesLength)).join('')}
      </div>
    </details>`;
  }

  function routeDisplayGroupHtml(item, options, rulesLength) {
    const byTarget = state.routeGrouping === 'target';
    const title = byTarget ? compactRouteTargetLabel(options.find((option) => option.value === item.key)?.label || item.title) : item.title;
    const flag = byTarget ? routeTargetFlagMarkup?.(item.key) || '' : '';
    return `<details class="route-display-group" open data-details-key="routing:display:${escapeHtml(state.routeGrouping)}:${escapeHtml(item.key)}">
      <summary><strong class="route-display-heading">${flag}<span>${escapeHtml(title)}</span></strong><span>${ruleCountLabel(item.items.length)}</span></summary>
      <div class="route-section-list">${item.items.map((child) => routeRowHtml({ ...child, displayOrderStart: child.index + 1 }, options, rulesLength)).join('')}</div>
    </details>`;
  }

  function orderedRouteList(items, options, rulesLength, managedItems = managedRoutingRuleItems()) {
    const numberedItems = items.map((item) => {
      return { ...item, displayOrderStart: item.index + 1, displayOrderEnd: item.index + (item.items?.length || 1) };
    });
    const displayLocked = routeDisplayRestricted(state);
    const userList = items.length ? `<section class="route-ordered-list">
      <header class="route-order-head">
        <strong>${state.routeGrouping && state.routeGrouping !== 'order' ? 'Группировка для просмотра' : 'Порядок выполнения Xray'}</strong>
        <span>${displayLocked ? 'Фильтры и группировка не меняют маршруты. Для перестановки сбросьте фильтры и выберите порядок Xray.' : 'Перетаскивание меняет реальный порядок в конфигурации.'} Номер — позиция в конфигурации Xray, включая служебные правила.</span>
      </header>
      <div class="route-section-list">
        ${numberedItems.map((item) => item.kind === 'displayGroup'
          ? routeDisplayGroupHtml(item, options, rulesLength)
          : (item.kind === 'presetGroup' || item.kind === 'customGroup') ? routePresetGroupRowHtml(item, options, rulesLength) : routeRowHtml(item, options, rulesLength)).join('')}
      </div>
    </section>` : `<p class="muted route-empty-state">${displayLocked ? 'Включённых правил по этим фильтрам нет.' : 'Пользовательских правил пока нет. Добавьте правило или выберите подборку.'}</p>`;
    return `${userList}${managedRoutesPanel(managedItems)}${routeValuesDrawer()}`;
  }

  function disableVisibleRoutingRules() {
    const visible = visibleRoutingRuleItems(state.routeVisibleLimit || 80);
    if (!visible.length) return;
    const current = routeRules();
    const visibleRules = routeDisplayLeaves(visible);
    const disabledIndexes = new Set(visibleRules.map((item) => item.index));
    const disabled = visibleRules.map(({ rule, name, index }) => ({
      id: `disabled-${Date.now()}-${index}`,
      rule: JSON.parse(JSON.stringify(rule)),
      name,
      disabledAt: new Date().toISOString()
    }));
    state.disabledRouteRules = [...disabled, ...state.disabledRouteRules].slice(0, 160);
    saveDisabledRouteRules();
    setRoutingDraft(current.filter((_, index) => !disabledIndexes.has(index)));
    state.message = `Отключено правил: ${disabled.length}. Их можно вернуть из списка ниже.`;
    render();
  }

  function restoreAllDisabledRouteRules() {
    if (!state.disabledRouteRules.length) return;
    const restored = state.disabledRouteRules.map((item) => item.rule).filter(Boolean);
    for (const item of state.disabledRouteRules) {
      if (item.rule && item.name) setRouteRuleName(item.rule, item.name);
    }
    state.disabledRouteRules = [];
    saveDisabledRouteRules();
    setRoutingDraft([...restored, ...routeRules()]);
    state.message = `Возвращено правил: ${restored.length}. Они добавлены в начало списка.`;
    render();
  }

  function routeRuleTargetValue(rule) {
    if (!rule?.outboundTag && rule?.balancerTag) return `balancer:${rule.balancerTag}`;
    return `outbound:${rule?.outboundTag || 'proxy'}`;
  }

  function routeTargetOptionMap() {
    return new Map(routeTargetOptions().map((option) => [option.value, option]));
  }

  function routeTargetLabel(value) {
    const option = routeTargetOptionMap().get(value);
    if (option?.label) return option.label;
    if (String(value || '').startsWith('balancer:')) return `Балансировщик · ${proxyDisplayName(String(value).slice('balancer:'.length))}`;
    if (String(value || '').startsWith('outbound:')) {
      const tag = String(value).slice('outbound:'.length);
      return proxyDisplayName(readableRouteTag(tag), state.serverMeta?.[tag]);
    }
    return value ? proxyDisplayName(value) : 'не задано';
  }

  function routeTargetReplacementSourceOptions() {
    const counts = new Map();
    routeRules().forEach((rule) => {
      if (!rule || isRuOpenRayManagedRoute(rule)) return;
      const value = routeRuleTargetValue(rule);
      if (['outbound:direct', 'outbound:block', 'outbound:dns-out', 'outbound:ruopenray-api'].includes(value)) return;
      counts.set(value, (counts.get(value) || 0) + 1);
    });
    const options = [...counts.entries()]
      .map(([value, count]) => ({ value, count, label: routeTargetLabel(value) }))
      .sort((left, right) => right.count - left.count || left.label.localeCompare(right.label));
    if (state.routeReplaceScope === 'selected') options.unshift({ value: '__selected_all__', count: selectedRouteRuleIndexes().length, label: 'Любое назначение выбранных правил' });
    return options;
  }

  function routeTargetReplacementTargetOptions() {
    return routeTargetOptions()
      .filter((option) => !option.disabled)
      .filter((option) => option.value !== 'outbound:dns-out' && option.value !== 'outbound:ruopenray-api')
      .map((option) => ({ value: option.value, label: option.label }));
  }

  function routeTargetReplacementIndexes() {
    const rules = routeRules();
    const selected = new Set(selectedRouteRuleIndexes());
    const useSelected = state.routeReplaceScope === 'selected';
    return rules
      .map((rule, index) => ({ rule, index }))
      .filter(({ rule, index }) => rule && !isRuOpenRayManagedRoute(rule) && (!useSelected || selected.has(index)))
      .filter(({ rule }) => (useSelected && state.routeReplaceFrom === '__selected_all__') || routeRuleTargetValue(rule) === state.routeReplaceFrom)
      .map(({ index }) => index);
  }

  function ensureRouteTargetReplacementDefaults() {
    const sources = routeTargetReplacementSourceOptions();
    const targets = routeTargetReplacementTargetOptions();
    if (!sources.some((option) => option.value === state.routeReplaceFrom)) {
      state.routeReplaceFrom = sources[0]?.value || '';
    }
    if (!targets.some((option) => option.value === state.routeReplaceTo) || state.routeReplaceTo === state.routeReplaceFrom) {
      state.routeReplaceTo = targets.find((option) => option.value !== state.routeReplaceFrom)?.value || '';
    }
  }

  function routeTargetReplacementSummary() {
    ensureRouteTargetReplacementDefaults();
    const sources = routeTargetReplacementSourceOptions();
    const targets = routeTargetReplacementTargetOptions();
    const indexes = routeTargetReplacementIndexes();
    const selectedCount = selectedRouteRuleIndexes().length;
    const sample = indexes.slice(0, 6).map((index) => {
      const rule = routeRules()[index];
      const info = describeRouteRule(rule);
      return {
        index,
        name: routeRuleName(rule, info),
        detail: `${info.kind}: ${info.value}`,
        target: info.outbound
      };
    });
    return {
      sources,
      targets,
      selectedCount,
      affectedCount: indexes.length,
      sample,
      fromLabel: sources.find((option) => option.value === state.routeReplaceFrom)?.label || routeTargetLabel(state.routeReplaceFrom),
      toLabel: routeTargetLabel(state.routeReplaceTo)
    };
  }

  function openRouteTargetReplaceDialog() {
    ensureRouteTargetReplacementDefaults();
    state.routeTargetReplaceDialog = true;
    state.message = '';
    render();
  }

  function openSelectedRouteTargetReplaceDialog() {
    if (!selectedRouteRuleIndexes().length) return;
    state.routeReplaceScope = 'selected';
    state.routeReplaceFrom = '__selected_all__';
    openRouteTargetReplaceDialog();
  }

  function closeRouteTargetReplaceDialog() {
    state.routeTargetReplaceDialog = false;
    state.message = '';
    render();
  }

  async function applyRouteTargetReplacement() {
    ensureRouteTargetReplacementDefaults();
    if (!state.routeReplaceFrom || !state.routeReplaceTo) {
      state.message = 'Выберите, какой сервер заменить и на что заменить.';
      render();
      return;
    }
    if (state.routeReplaceFrom === state.routeReplaceTo) {
      state.message = 'Новый сервер совпадает со старым. Выберите другую цель.';
      render();
      return;
    }
    const indexes = new Set(routeTargetReplacementIndexes());
    if (!indexes.size) {
      state.message = 'Подходящих правил для замены не найдено.';
      render();
      return;
    }
    if (isAmneziaDirectTarget(state.routeReplaceTo)) {
      const moved = [];
      const kept = [];
      routeRules().forEach((rule, index) => {
        if (indexes.has(index)) moved.push(routeRuleToAmneziaPolicy(rule, routeRuleName(rule, describeRouteRule(rule)), state.routeReplaceTo));
        else kept.push(rule);
      });
      await saveAmneziaPolicyRules([...moved, ...amneziaPolicyRules()]);
      setRoutingDraft(kept);
      state.routeTargetReplaceDialog = false;
      state.selectedRouteRuleIndexes = [];
      state.message = `В AWG policy routing перенесено правил: ${moved.length}. Они больше не входят в Xray routing.rules.`;
      render();
      return;
    }
    const rules = routeRules().map((rule, index) => indexes.has(index) ? routeRuleWithTarget(rule, state.routeReplaceTo) : rule);
    setRoutingDraft(rules);
    state.routeTargetReplaceDialog = false;
    state.selectedRouteRuleIndexes = [];
    state.message = `Заменено целей в правилах: ${indexes.size}. Проверьте черновик и примените изменения.`;
    render();
  }

  function routeRuleWithTarget(rule, targetValue) {
    const [kind, ...rest] = String(targetValue || '').split(':');
    const tag = rest.join(':') || 'proxy';
    const next = { ...rule };
    delete next.outboundTag;
    delete next.balancerTag;
    if (isAmneziaDirectOutboundTag(tag)) return next;
    if (kind === 'balancer') next.balancerTag = tag;
    else next.outboundTag = tag;
    copyRouteRuleName(rule, next);
    return next;
  }

  async function updateRoutingTarget(index, targetValue) {
    if (targetValue === '__mixed__') return;
    if (isAmneziaDirectTarget(targetValue)) {
      const current = routeRules();
      const rule = current[index];
      if (!rule) return;
      await addAmneziaPolicyFromRoute(rule, routeRuleName(rule, describeRouteRule(rule)), targetValue);
      setRoutingDraft(current.filter((_, ruleIndex) => ruleIndex !== index));
      state.message = 'Правило перенесено в AWG policy routing и убрано из Xray routing.rules.';
      render();
      return;
    }
    const rules = routeRules().map((rule, ruleIndex) => ruleIndex === index ? routeRuleWithTarget(rule, targetValue) : rule);
    setRoutingDraft(rules);
    state.message = 'Цель правила изменена в черновике';
    render();
  }

  async function updateRoutingTargetRange(fromStart, fromEnd, targetValue) {
    if (targetValue === '__mixed__') return;
    if (isAmneziaDirectTarget(targetValue)) {
      const moved = [];
      const kept = [];
      routeRules().forEach((rule, ruleIndex) => {
        if (ruleIndex >= fromStart && ruleIndex < fromEnd) moved.push(routeRuleToAmneziaPolicy(rule, routeRuleName(rule, describeRouteRule(rule)), targetValue));
        else kept.push(rule);
      });
      if (!moved.length) return;
      await saveAmneziaPolicyRules([...moved, ...amneziaPolicyRules()]);
      setRoutingDraft(kept);
      state.message = `Подборка перенесена в AWG policy routing: ${moved.length} правил.`;
      render();
      return;
    }
    const rules = routeRules().map((rule, ruleIndex) => (
      ruleIndex >= fromStart && ruleIndex < fromEnd ? routeRuleWithTarget(rule, targetValue) : rule
    ));
    setRoutingDraft(rules);
    state.message = `Цель подборки изменена для правил ${fromStart + 1}–${fromEnd}`;
    render();
  }

  function routeOrderBlocks(rules = routeRules()) {
    const blocks = [];
    for (let index = 0; index < rules.length;) {
      const groupId = routeGroupId(rules[index], state.routeNames);
      const name = state.routeNames?.[routeRuleKey(rules[index])];
      const namedNeighbours = name && !rules[index].ruleTag && rules[index + 1] && !rules[index + 1].ruleTag && state.routeNames?.[routeRuleKey(rules[index + 1])] === name;
      const legacy = legacyNamedPresetGroupAt(rules, index);
      const sequence = groupId || namedNeighbours || legacy ? null : routePresetSequenceAt(rules, index);
      let length = legacy ? legacy.end - index : sequence?.rules?.length || 1;
      if (groupId) {
        while (index + length < rules.length && routeGroupId(rules[index + length], state.routeNames) === groupId) length++;
      } else if (!sequence && !rules[index].ruleTag) {
        const name = state.routeNames?.[routeRuleKey(rules[index])];
        while (name && index + length < rules.length && !rules[index + length].ruleTag &&
          !isRuOpenRayManagedRoute(rules[index + length]) && state.routeNames?.[routeRuleKey(rules[index + length])] === name) length++;
      }
      const blockRules = rules.slice(index, index + length);
      blocks.push({
        start: index,
        end: index + length,
        managed: blockRules.length > 0 && blockRules.every((rule) => isRuOpenRayManagedRoute(rule))
      });
      index += length;
    }
    return blocks;
  }

  function moveRoutingRule(index, direction) {
    const block = routeOrderBlocks().find((item) => item.start <= index && index < item.end);
    if (!block) return;
    moveRoutingRuleRange(block.start, block.end, direction);
  }

  function reorderRoutingRule(fromIndex, toIndex) {
    reorderRoutingRuleRange(fromIndex, fromIndex + 1, toIndex);
  }

  function moveRoutingRuleRange(fromStart, fromEnd, direction) {
    const blocks = routeOrderBlocks();
    const blockIndex = blocks.findIndex((block) => block.start <= fromStart && fromEnd <= block.end);
    if (blockIndex < 0) return;
    const block = blocks[blockIndex];
    fromStart = block.start;
    fromEnd = block.end;
    if (direction < 0) {
      const previous = [...blocks.slice(0, blockIndex)].reverse().find((item) => !item.managed);
      if (previous) reorderRoutingRuleRange(fromStart, fromEnd, previous.start);
      return;
    }
    const next = blocks.slice(blockIndex + 1).find((item) => !item.managed);
    if (next) reorderRoutingRuleRange(fromStart, fromEnd, next.end);
  }

  function moveRoutingRuleInsideGroup(index, groupStart, groupEnd, direction) {
    index = Number(index);
    groupStart = Number(groupStart);
    groupEnd = Number(groupEnd);
    direction = Number(direction);
    if (![index, groupStart, groupEnd, direction].every(Number.isInteger)) return;
    if (Math.abs(direction) !== 1) return;
    const rules = [...routeRules()];
    const target = index + direction;
    if (groupStart < 0 || groupEnd > rules.length || groupStart >= groupEnd) return;
    if (index < groupStart || index >= groupEnd || target < groupStart || target >= groupEnd) return;
    [rules[index], rules[target]] = [rules[target], rules[index]];
    setRoutingDraft(rules);
    state.message = 'Порядок правил внутри подборки изменен.';
    render();
  }

  function reorderRoutingRuleInsideGroup(fromIndex, groupStart, groupEnd, toIndex) {
    fromIndex = Number(fromIndex);
    groupStart = Number(groupStart);
    groupEnd = Number(groupEnd);
    toIndex = Number(toIndex);
    if (![fromIndex, groupStart, groupEnd, toIndex].every(Number.isInteger)) return;
    const rules = [...routeRules()];
    if (groupStart < 0 || groupEnd > rules.length || groupStart >= groupEnd) return;
    if (fromIndex < groupStart || fromIndex >= groupEnd || toIndex < groupStart || toIndex > groupEnd) return;
    if (toIndex === fromIndex || toIndex === fromIndex + 1) return;
    const [moved] = rules.splice(fromIndex, 1);
    if (fromIndex < toIndex) toIndex -= 1;
    rules.splice(toIndex, 0, moved);
    setRoutingDraft(rules);
    state.message = 'Порядок правил внутри подборки изменен.';
    render();
  }

  function reorderRoutingRuleRange(fromStart, fromEnd, toIndex) {
    const rules = [...routeRules()];
    const length = fromEnd - fromStart;
    if (fromStart < 0 || fromEnd > rules.length || length <= 0 || toIndex < 0 || toIndex > rules.length) return;
    if (toIndex >= fromStart && toIndex <= fromEnd) return;
    const moved = rules.splice(fromStart, length);
    if (fromStart < toIndex) toIndex -= length;
    if (toIndex === fromStart) return;
    rules.splice(toIndex, 0, ...moved);
    const ordered = orderRoutingRules(rules, state.routeDefaultLast !== false, isRuOpenRayManagedRoute);
    if (ordered.every((rule, index) => rule === routeRules()[index])) {
      state.message = '«Остальной трафик» закреплён внизу. Для ручного порядка отключите переключатель.';
      render();
      return;
    }
    setRoutingDraft(rules);
    state.message = length > 1
      ? 'Порядок подборки изменен. Все правила внутри нее остались рядом.'
      : 'Порядок правил изменен. Xray читает правила сверху вниз.';
    render();
  }

  function renameRoutingRule(index) {
    const rule = routeRules()[index];
    if (!rule) return;
    const info = describeRouteRule(rule);
    const nextName = prompt('Название правила', routeRuleName(rule, info));
    if (nextName === null) return;
    setRouteRuleName(rule, nextName);
    state.message = nextName.trim() ? 'Название правила сохранено' : 'Название сброшено, будет показано автоматически';
    render();
  }

  function selectableRouteRuleIndexes() {
    const rules = routeRules();
    return new Set(rules
      .map((rule, index) => ({ rule, index }))
      .filter(({ rule }) => rule && !isRuOpenRayManagedRoute(rule))
      .map(({ index }) => index));
  }

  function selectedRouteRuleIndexes() {
    const selectable = selectableRouteRuleIndexes();
    const seen = new Set();
    return (state.selectedRouteRuleIndexes || [])
      .map((index) => Number(index))
      .filter((index) => Number.isInteger(index) && selectable.has(index) && !seen.has(index) && seen.add(index))
      .sort((left, right) => left - right);
  }

  function toggleRouteRuleSelection(index, selected) {
    toggleRouteRuleSelectionIndexes([index], selected);
  }

  function toggleRouteRuleSelectionIndexes(indexes, selected) {
    const selectable = selectableRouteRuleIndexes();
    const next = new Set(selectedRouteRuleIndexes());
    for (const value of indexes) {
      const index = Number(value);
      if (!Number.isInteger(index) || !selectable.has(index)) continue;
      if (selected) next.add(index);
      else next.delete(index);
    }
    state.selectedRouteRuleIndexes = [...next].sort((left, right) => left - right);
    render();
  }

  function clearRouteRuleSelection() {
    state.selectedRouteRuleIndexes = [];
    state.routeGroupDialog = false;
    state.routeGroupTitle = '';
    state.routeGroupDetail = '';
    state.routeGroupIcon = '';
    render();
  }

  function selectVisibleRouteRules() {
    toggleRouteRuleSelectionIndexes(routeDisplayLeaves(visibleRoutingRuleItems(state.routeVisibleLimit || 80)).map((item) => item.index), true);
  }

  function openSelectedRouteGroupDialog() {
    const indexes = selectedRouteRuleIndexes();
    state.selectedRouteRuleIndexes = indexes;
    if (indexes.length < 2) {
      state.message = 'Отметьте хотя бы два правила, чтобы собрать группу';
      render();
      return;
    }
    const rules = routeRules();
    const names = indexes
      .map((index) => state.routeNames?.[routeRuleKey(rules[index])] || '')
      .filter(Boolean);
    state.routeGroupTitle = state.routeGroupTitle || names[0] || 'Моя группа правил';
    state.routeGroupDetail = state.routeGroupDetail || 'Пользовательская группа правил';
    state.routeGroupIcon = state.routeGroupIcon || '';
    state.routeGroupDialog = true;
    state.message = '';
    render();
  }

  function closeSelectedRouteGroupDialog() {
    state.routeGroupDialog = false;
    state.message = '';
    render();
  }

  function createSelectedRouteGroup() {
    const indexes = selectedRouteRuleIndexes();
    if (indexes.length < 2) {
      state.message = 'Отметьте хотя бы два правила, чтобы собрать группу';
      render();
      return;
    }
    const title = String(state.routeGroupTitle || '').trim();
    if (!title) {
      state.message = 'Укажите название группы правил';
      render();
      return;
    }
    const selected = new Set(indexes);
    const rules = routeRules();
    const groupRules = indexes.map((index) => JSON.parse(JSON.stringify(rules[index]))).filter(Boolean);
    const insertAt = rules.slice(0, indexes[0]).filter((_, index) => !selected.has(index)).length;
    const remaining = rules.filter((_, index) => !selected.has(index));
    remaining.splice(insertAt, 0, ...groupRules);
    const id = assignRouteGroup(groupRules, state.routeNames, routeRuleKey, title);
    state.customRoutePresets[id] = {
      title,
      detail: String(state.routeGroupDetail || '').trim(),
      icon: String(state.routeGroupIcon || '').trim(),
      rules: groupRules,
      preserveMixed: true,
      source: 'local',
      updatedAt: new Date().toISOString()
    };
    saveRouteNames();
    saveCustomRoutePresets();
    setRoutingDraft(remaining);
    state.selectedRouteRuleIndexes = [];
    state.routeGroupDialog = false;
    state.routeGroupTitle = '';
    state.routeGroupDetail = '';
    state.routeGroupIcon = '';
    state.message = `Группа «${title}» собрана: ${groupRules.length} правил. Проверьте порядок и примените изменения.`;
    render();
  }

  function groupRoutingRuleWithNext(index) {
    const rules = routeRules();
    const rule = rules[index];
    if (!rule || isRuOpenRayManagedRoute(rule)) return;
    const existingName = state.routeNames?.[routeRuleKey(rule)] || '';
    const groupId = routeGroupId(rule, state.routeNames);
    const sameGroup = (other) => groupId ? routeGroupId(other, state.routeNames) === groupId :
      !other.ruleTag && !rule.ruleTag && state.routeNames?.[routeRuleKey(other)] === existingName;
    let start = index;
    let end = index + 1;
    if (existingName) {
      while (start > 0 && !isRuOpenRayManagedRoute(rules[start - 1]) && sameGroup(rules[start - 1])) start -= 1;
      while (end < rules.length && !isRuOpenRayManagedRoute(rules[end]) && sameGroup(rules[end])) end += 1;
    }
    if (end >= rules.length || isRuOpenRayManagedRoute(rules[end])) {
      state.message = 'Ниже нет пользовательского правила, которое можно добавить в группу';
      render();
      return;
    }
    const fallbackName = existingName || routeRuleName(rule, describeRouteRule(rule)) || 'Моя группа правил';
    const nextName = prompt('Название группы правил', fallbackName);
    if (nextName === null) return;
    const cleanName = String(nextName || '').trim();
    if (!cleanName) {
      state.message = 'Укажите название группы';
      render();
      return;
    }
    assignRouteGroup(rules.slice(start, end + 1), state.routeNames, routeRuleKey, cleanName, groupId || undefined);
    saveRouteNames();
    setRoutingDraft(rules);
    state.message = `Группа «${cleanName}» собрана: ${end - start + 1} правил. Перетащите группу, чтобы менять порядок целиком.`;
    render();
  }

  function renameRoutingRuleGroup(start, end) {
    const rules = routeRules();
    const groupRules = rules.slice(start, end).filter((rule) => rule && !isRuOpenRayManagedRoute(rule));
    if (!groupRules.length) return;
    const currentName = state.routeNames?.[routeRuleKey(groupRules[0])] || 'Моя группа правил';
    const nextName = prompt('Название группы правил', currentName);
    if (nextName === null) return;
    const cleanName = String(nextName || '').trim();
    if (!cleanName) {
      state.message = 'Укажите название группы';
      render();
      return;
    }
    groupRules.forEach((groupRule) => {
      state.routeNames[routeRuleKey(groupRule)] = cleanName;
    });
    saveRouteNames();
    state.message = `Группа переименована: ${cleanName}`;
    render();
  }

  function bitTorrentPolicy() {
    const rule = routeRules().find((item) => item?.ruleTag === bitTorrentPolicyTag);
    if (!rule) return 'off';
    if (rule.outboundTag === 'block') return 'block';
    if (rule.outboundTag === 'direct') return 'direct';
    return 'custom';
  }

  function setBitTorrentPolicy(mode) {
    const normalized = ['off', 'direct', 'block'].includes(mode) ? mode : 'off';
    const current = routeRules();
    const existing = current.findIndex((rule) => rule?.ruleTag === bitTorrentPolicyTag);
    if (normalized === 'off') {
      if (existing < 0) {
        state.message = 'Отдельное правило BitTorrent уже выключено.';
        render();
        return;
      }
      setRoutingDraft(current.filter((_, index) => index !== existing));
      state.message = 'Отдельное правило BitTorrent удалено из черновика. Проверьте и примените изменения.';
      render();
      return;
    }
    const next = [...current];
    if (existing >= 0) {
      next[existing] = { ...current[existing], outboundTag: normalized };
      delete next[existing].balancerTag;
    } else {
      let insertAt = 0;
      while (insertAt < current.length && isRuOpenRayManagedRoute(current[insertAt])) insertAt += 1;
      // Keep explicitly scoped BitTorrent exceptions ahead of the quick policy.
      current.forEach((rule, index) => {
        if (!Array.isArray(rule?.protocol) || !rule.protocol.includes('bittorrent')) return;
        const scoped = Object.keys(rule).some((key) => !['type', 'ruleTag', 'protocol', 'outboundTag', 'balancerTag'].includes(key));
        if (scoped) insertAt = Math.max(insertAt, index + 1);
      });
      next.splice(insertAt, 0, { type: 'field', ruleTag: bitTorrentPolicyTag, protocol: ['bittorrent'], outboundTag: normalized });
    }
    setRoutingDraft(next);
    state.message = normalized === 'direct'
      ? 'BitTorrent направлен напрямую (direct) в черновике. Для распознавания протокола нужен включённый сниффер Xray.'
      : 'BitTorrent направлен в блокировку (block) в черновике. Для распознавания протокола нужен включённый сниффер Xray.';
    render();
  }

  function duplicateRoutingRule(index) {
    const current = routeRules();
    if (!Number.isInteger(index) || index < 0 || index >= current.length) return;
    const source = current[index];
    if (!source || isRuOpenRayManagedRoute(source)) {
      state.message = 'Служебное правило не дублируется.';
      render();
      return;
    }
    const clone = JSON.parse(JSON.stringify(source));
    delete clone.ruleTag;
    const baseName = routeRuleName(source, describeRouteRule(source));
    const next = [...current];
    next.splice(index + 1, 0, clone);
    if (baseName) {
      setRouteRuleName(clone, baseName.endsWith('(копия)') ? baseName : `${baseName} (копия)`);
    }
    setRoutingDraft(next);
    state.message = `Правило «${baseName || `#${index + 1}`}» продублировано на позицию #${index + 2}. Проверьте черновик и примените изменения.`;
    render();
  }

  function openRoutingRuleGroupEditor(detailsKey, title = '') {
    if (!detailsKey) return;
    state.openDetails = { ...(state.openDetails || {}), [detailsKey]: true };
    state.message = `Группа${title ? ` «${title}»` : ''} раскрыта: теперь можно менять назначение и редактировать отдельные правила внутри.`;
    render();
  }


  return {
    setRouteDefaultLast,
    migrateLegacyRouteGroups,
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
    reorderRoutingRuleInsideGroup,
    reorderRoutingRule,
    reorderRoutingRuleRange,
    moveRoutingRuleRange,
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
  };
}
