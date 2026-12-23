import { normalizeIconifyIcon, routePresetIconView } from './route-visuals.js';
import { routingDestinationPicker, routingListTargetPicker } from './routing-dsl.js';
import { isFailoverBalancer } from './balancer-policy.js';
import { proxyDisplayName } from './proxy-label.js';
import { countryFlagMarkup, serverLocation } from './server-location.js';
import { modalNoticeView } from './notice-view.js';
import { ruleLogicPreviewMarkup } from './topbar-tools-view.js';

export function createRoutingDialogsView({
  state,
  escapeHtml,
  routeKinds,
  routePlaceholders,
  customRoutePresetEntries,
  builtinRoutePresetEntries,
  ruleCountLabel,
  routePresetConditionCount,
  routePresetInstallSummary = () => ({ installed: false, partial: false }),
  routePresetInstallLabel = () => '',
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
  routeTargetReplacementSummary = () => ({ sources: [], targets: [], selectedCount: 0, affectedCount: 0, sample: [], fromLabel: '', toLabel: '' }),
}) {
function routeRuleTestResultView(result) {
  if (!result) return '';
  const tone = result.tone || (result.ok ? 'both-ok' : 'bad');
  return `
    <div class="domain-probe compact route-rule-test-result ${escapeHtml(tone)}">
      <span>${escapeHtml(result.title || 'Тест выполнен')}</span>
      <small>${escapeHtml(result.detail || '')}</small>
    </div>
  `;
}

function routeRuleDialog() {
  if (!state.routeRuleDialog) return '';
  const outboundTargetOptions = routeTargetOptions()
    .filter((option) => String(option.value || '').startsWith('outbound:'))
    .map((option) => ({ tag: String(option.value).replace(/^outbound:/, ''), label: option.label }));
  const balancers = balancerOptions();
  const editing = state.routeRuleEditingIndex >= 0;
  const listMode = !editing && state.routeRuleMode === 'list';
  const presetsMode = !editing && state.routeRuleMode === 'presets';
  const defaultMode = state.routeKind === 'default';
  const selected = new Set(state.selectedRoutePresets);
  const customEntries = customRoutePresetEntries();
  const sourceBadge = (source) => {
    const clean = source === 'github' ? 'github' : source === 'local' ? 'local' : 'builtin';
    return `<em class="scenario-source-badge source-${escapeHtml(clean)}">${escapeHtml(clean)}</em>`;
  };
  const routeValueItems = splitRouteValues(state.routeValue);
  const useRouteValueTextarea = !defaultMode && (state.routeValueMultiline || routeValueItems.length > 1 || String(state.routeValue || '').length > 90 || String(state.routeValue || '').includes('\n'));
  const routeValueEditorText = useRouteValueTextarea && !String(state.routeValue || '').includes('\n')
    ? routeValueItems.join('\n')
    : state.routeValue;
  const portMode = state.routeKind === 'port';
  const cleanRouteNetwork = String(state.routeNetwork || 'tcp,udp').replace(/\s+/g, '').toLowerCase();
  const routeNetwork = ['tcp', 'udp'].includes(cleanRouteNetwork) ? cleanRouteNetwork : 'tcp,udp';
  const networkOptions = [
    ['tcp,udp', 'TCP и UDP'],
    ['tcp', 'Только TCP'],
    ['udp', 'Только UDP']
  ];
  return `
    <div class="modal-backdrop" data-action="closeRouteRuleDialog">
      <section class="modal route-rule-dialog" role="dialog" aria-modal="true" aria-labelledby="routeRuleTitle" data-modal>
        <div class="modal-head">
          <div>
            <h2 id="routeRuleTitle">${editing ? 'Редактирование правила' : presetsMode ? 'Добавить подборки' : 'Новое правило'}</h2>
            <span>${editing ? 'Измените условие, цель или название правила. Порядок в списке останется прежним.' : presetsMode ? 'Выберите одну или несколько подборок правил и добавьте их в черновик маршрутизации.' : listMode ? 'Вставьте несколько правил списком и добавьте их в черновик маршрутизации.' : 'Добавьте один сайт, IP, LAN-устройство, порт или входящий поток в черновик маршрутизации.'}</span>
          </div>
          <button class="icon-btn" type="button" data-action="closeRouteRuleDialog" aria-label="Закрыть">×</button>
        </div>
        ${modalNoticeView(state, escapeHtml, 'routeRule')}
        ${editing ? '' : `
        <div class="segmented route-dialog-mode" aria-label="Режим добавления правил">
          <button type="button" class="${!listMode && !presetsMode ? 'active' : ''}" data-route-rule-mode="single">Одно правило</button>
          <button type="button" class="${listMode ? 'active' : ''}" data-route-rule-mode="list">Список правил</button>
          <button type="button" class="${presetsMode ? 'active' : ''}" data-route-rule-mode="presets">Подборки</button>
        </div>
        `}
        ${presetsMode ? `
        <div class="preset-check-list route-dialog-presets">
          <button class="preset-create" type="button" data-action="newRoutePreset">Добавить свою подборку</button>
          ${customEntries.length ? `
            <div class="preset-group-title">Мои подборки</div>
            ${customEntries.map(([key, preset]) => {
              const install = routePresetInstallSummary(key);
              const label = routePresetInstallLabel(key, install);
              return `
              <label class="preset-check custom ${selected.has(key) ? 'active' : ''} ${install.installed ? 'installed' : install.partial ? 'partial' : ''}">
                <input type="checkbox" data-route-preset-check="${escapeHtml(key)}" ${selected.has(key) ? 'checked' : ''} ${install.installed ? 'disabled' : ''} />
                <span class="checkmark"></span>
                ${routePresetIconView(escapeHtml, key, preset)}
                <span class="preset-check-copy">
                  <strong>${escapeHtml(preset.title)}</strong>
                  <small>${sourceBadge('local')} ${escapeHtml(preset.detail ? `${preset.detail} · ${ruleCountLabel(routePresetConditionCount(key))}` : ruleCountLabel(routePresetConditionCount(key)))}</small>
                  ${label ? `<em class="preset-install-badge">${escapeHtml(label)}</em>` : ''}
                </span>
                <span class="preset-check-actions">
                  <button class="preset-edit" type="button" data-route-preset-edit="${escapeHtml(key)}">Править</button>
                  <button class="preset-delete" type="button" data-route-preset-delete="${escapeHtml(key)}">Удалить</button>
                </span>
              </label>
            `;
            }).join('')}
          ` : ''}
          <div class="preset-group-title">Подборки</div>
          ${builtinRoutePresetEntries().map(([key, preset]) => {
            const install = routePresetInstallSummary(key);
            const label = routePresetInstallLabel(key, install);
            return `
            <label class="preset-check ${selected.has(key) ? 'active' : ''} ${install.installed ? 'installed' : install.partial ? 'partial' : ''}">
              <input type="checkbox" data-route-preset-check="${escapeHtml(key)}" ${selected.has(key) ? 'checked' : ''} ${install.installed ? 'disabled' : ''} />
              <span class="checkmark"></span>
              ${routePresetIconView(escapeHtml, key, preset)}
              <span class="preset-check-copy">
                <strong>${escapeHtml(preset.title)}</strong>
                <small>${sourceBadge(preset.source)} ${escapeHtml(`${preset.detail || describeRouteRule(preset.rule || routePresetRules(key)[0]).fullValue} · ${ruleCountLabel(routePresetConditionCount(key))}`)}</small>
                ${label ? `<em class="preset-install-badge">${escapeHtml(label)}</em>` : ''}
              </span>
              <button class="preset-edit" type="button" data-route-preset-edit="${escapeHtml(key)}">Править</button>
            </label>
          `;
          }).join('')}
        </div>
        ` : listMode ? `
        <div class="route-form route-form-dialog route-list-form">
          <div class="form-row wide">
            <label>Название списка</label>
            <input id="routeDslName" value="${escapeHtml(state.routeDslName)}" placeholder="Например: Discord, YouTube, Игровые сервисы" />
          </div>
          ${routingListTargetPicker(state, routeTargetOptions(), escapeHtml)}
          <div class="form-row wide">
            <label for="routeDsl">Домены, IP-адреса и правила</label>
            <textarea id="routeDsl" class="dsl-editor route-dialog-dsl" spellcheck="false" placeholder="discord.com&#10;youtube.com&#10;104.16.0.1&#10;104.16.0.0/12&#10;2001:db8::/32&#10;geosite:youtube">${escapeHtml(state.routeDsl)}</textarea>
            <small>По одному значению на строку: домены, IPv4/IPv6, подсети, <code>geosite:...</code>, <code>geoip:...</code>. Также можно вставить условия <code>domain(...)</code>, <code>ip(...)</code>, <code>source(...)</code> или готовые правила с <code>-></code>.</small>
          </div>
          ${state.routeDslPreview ? dslPreviewView(state.routeDslPreview) : ''}
        </div>
        ` : `
        <div class="route-form route-form-dialog">
          <div class="form-row route-value">
            <label>Название</label>
            <input id="routeName" value="${escapeHtml(state.routeName)}" placeholder="Например: Discord, ТВ напрямую, ChatGPT" />
          </div>
          <div class="form-row">
            <label>Что направляем</label>
            <select id="routeKind">
              ${Object.entries(routeKinds)
                .map(([key, title]) => `<option value="${key}" ${state.routeKind === key ? 'selected' : ''}>${title}</option>`)
                .join('')}
            </select>
          </div>
          ${portMode ? `
          <div class="form-row route-network-row">
            <label>Протокол</label>
            <div class="segmented route-network-switch" aria-label="Протокол портового правила">
              ${networkOptions.map(([value, title]) => `<button type="button" class="${routeNetwork === value ? 'active' : ''}" data-route-network="${escapeHtml(value)}">${escapeHtml(title)}</button>`).join('')}
            </div>
            <small>${routeNetwork === 'tcp,udp' ? 'Правило сработает для TCP и UDP на указанных портах.' : `Правило сработает только для ${routeNetwork.toUpperCase()} на указанных портах.`}</small>
          </div>
          ` : ''}
          ${defaultMode ? `
          <div class="route-default-hint">
            <strong>Остальной трафик</strong>
            <span>Это правило сработает только после всех правил выше. Обычно его ставят последним: например, <code>default: direct</code>.</span>
          </div>
          ` : `
          <div class="form-row route-value">
            <div class="label-actions">
              <label>Значение</label>
              <button class="btn ghost compact" type="button" data-route-value-multiline="${useRouteValueTextarea ? '0' : '1'}">${useRouteValueTextarea ? 'Одной строкой' : 'Списком'}</button>
            </div>
            ${useRouteValueTextarea ? `
              <textarea id="routeValue" class="route-value-editor" spellcheck="false" placeholder="${escapeHtml(routePlaceholders[state.routeKind])}">${escapeHtml(routeValueEditorText)}</textarea>
              <small>${routeValueItems.length ? `${routeValueItems.length} знач.` : 'По одному значению на строку или через запятую.'}</small>
            ` : `
              <input id="routeValue" value="${escapeHtml(state.routeValue)}" placeholder="${escapeHtml(routePlaceholders[state.routeKind])}" />
            `}
          </div>
          ${routeLeasePicker()}
          `}
          <div class="form-row">
            <label>Тип цели</label>
            <div class="segmented route-target-switch" aria-label="Тип цели правила">
              <button type="button" class="${state.routeTargetType !== 'balancer' ? 'active' : ''}" data-route-target-type="outbound">Сервер</button>
              <button type="button" class="${state.routeTargetType === 'balancer' ? 'active' : ''}" data-route-target-type="balancer" ${balancers.length ? '' : 'disabled'}>Балансировщик</button>
            </div>
          </div>
          <div class="form-row route-target-row">
            <label>Куда отправляем</label>
            <div class="route-target-control">
              ${state.routeTargetType === 'balancer' ? `
                <select id="routeBalancer">
                  ${balancers.map((tag) => `<option value="${escapeHtml(tag)}" ${state.routeBalancer === tag ? 'selected' : ''}>${escapeHtml(proxyDisplayName(tag))}</option>`).join('')}
                </select>
              ` : `
                <select id="routeOutbound" class="route-outbound" data-route-outbound-picker>
                  ${outboundTargetOptions.map((option) => `<option value="${escapeHtml(option.tag)}" ${state.routeOutbound === option.tag ? 'selected' : ''}>${escapeHtml(option.label)}</option>`).join('')}
                </select>
              `}
              <button class="btn secondary icon-btn route-target-test-btn ${state.busyAction === 'testRouteRuleTarget' ? 'is-busy' : ''}" type="button" data-action="testRouteRuleTarget" title="Проверить через выбранный сервер" aria-label="Проверить через выбранный сервер" ${state.busyAction === 'testRouteRuleTarget' ? 'disabled' : ''}>${state.busyAction === 'testRouteRuleTarget' ? '…' : '✓'}</button>
            </div>
          </div>
          ${ruleLogicPreviewMarkup({ state, routeKinds, outboundTargetOptions, escapeHtml })}
          ${routeRuleTestResultView(state.routeRuleTestResult)}
        </div>
        `}
        <div class="modal-actions">
          <button class="btn secondary" type="button" data-action="closeRouteRuleDialog">Отмена</button>
          ${presetsMode ? `
            <div class="split-actions">
              <button class="btn secondary" type="button" data-action="selectAllRoutePresets">Отметить все</button>
              <button class="btn secondary" type="button" data-action="clearRoutePresets">Снять выбор</button>
            </div>
            <button class="btn warning ${state.busyAction === 'applyRoutePresets' ? 'is-busy' : ''}" type="button" data-action="applyRoutePresets" ${state.selectedRoutePresets.length && state.busyAction !== 'applyRoutePresets' ? '' : 'disabled'}>${state.busyAction === 'applyRoutePresets' ? 'Добавляю...' : 'Добавить подборки'}</button>
          ` : listMode ? `
            <button class="btn secondary ${state.busyAction === 'previewRouteDsl' ? 'is-busy' : ''}" type="button" data-action="previewRouteDsl" ${state.busyAction === 'previewRouteDsl' ? 'disabled' : ''}>${state.busyAction === 'previewRouteDsl' ? 'Проверяю...' : 'Проверить список'}</button>
            <button class="btn warning ${state.busyAction === 'appendRouteDslFromDialog' ? 'is-busy' : ''}" type="button" data-action="appendRouteDslFromDialog" ${state.busyAction === 'appendRouteDslFromDialog' ? 'disabled' : ''}>${state.busyAction === 'appendRouteDslFromDialog' ? 'Добавляю...' : 'Добавить список'}</button>
          ` : `
            <button class="btn warning ${state.busyAction === (editing ? 'saveRouteEdit' : 'addRoute') ? 'is-busy' : ''}" type="button" data-action="${editing ? 'saveRouteEdit' : 'addRoute'}" ${state.busyAction === (editing ? 'saveRouteEdit' : 'addRoute') ? 'disabled' : ''}>${state.busyAction === (editing ? 'saveRouteEdit' : 'addRoute') ? 'Сохраняю...' : editing ? 'Сохранить правило' : 'Добавить правило'}</button>
          `}
        </div>
      </section>
    </div>
  `;
}

function routeBalancerDialog() {
  if (!state.routeBalancerDialog) return '';
  const balancers = routeBalancers();
  const targets = balancerTargetOptions();
  const failover = state.routeBalancerMode === 'failover';
  const monitored = failover || ['leastPing', 'leastLoad'].includes(state.routeBalancerStrategy) || state.routeBalancerHealthCheck !== false;
  const burst = state.routeBalancerMonitorType === 'burstObservatory';
  const targetOptions = (selected) => targets.map((target) => `<option value="${escapeHtml(target.tag)}" ${selected === target.tag ? 'selected' : ''}>${escapeHtml(state.privacyMode ? 'Сервер' : proxyDisplayName(target.title))}</option>`).join('');
  const withTargetFlag = (tag, select) => {
    const outbound = state.config?.outbounds?.find((item) => item.tag === tag) ||
      state.subscriptionPools?.find((pool) => pool.tag === tag)?.activeCandidate || { tag };
    const location = !state.privacyMode && tag ? serverLocation(outbound, state.serverMeta?.[tag] || {}) : {};
    return `<span class="diagnostic-proxy-select ${location.code ? 'has-flag' : ''}">${location.code ? countryFlagMarkup(location.code) : ''}${select}</span>`;
  };
  const selectedSelectors = new Set(splitRouteValues(state.routeBalancerSelectors));
  const selectorOrder = splitRouteValues(state.routeBalancerSelectors);
  const knownTargetTags = new Set(targets.map((target) => target.tag));
  const legacySelectors = [...selectedSelectors].filter((selector) => !knownTargetTags.has(selector));
  const orderedTargets = [...targets].sort((a, b) => {
    const aIndex = selectorOrder.indexOf(a.tag);
    const bIndex = selectorOrder.indexOf(b.tag);
    if (aIndex >= 0 && bIndex >= 0) return aIndex - bIndex;
    if (aIndex >= 0) return -1;
    if (bIndex >= 0) return 1;
    return 0;
  });
  const fallbackTargets = [...targets];
  if (state.routeBalancerFallback && !fallbackTargets.some((target) => target.tag === state.routeBalancerFallback)) {
    fallbackTargets.push({ tag: state.routeBalancerFallback, kind: 'custom', title: state.routeBalancerFallback, detail: 'текущий резерв из конфигурации' });
  }
  const matches = balancerSelectorMatches(state.routeBalancerSelectors);
  const strategies = [
    ['random', 'Случайно'],
    ['roundRobin', 'По очереди'],
    ['leastPing', 'Меньший ping'],
    ['leastLoad', 'Стабильные серверы (leastLoad)']
  ];
  const advancedObserver = strategyObserverType(state.routeBalancerStrategy);
  const advancedStrategy = Boolean(advancedObserver);
  const advancedHelp = advancedObserver === 'burstObservatory'
    ? 'Xray выбирает лучшие серверы по задержке, а при проверке сериями — по разбросу задержки. Это не измерение загрузки CPU или пропускной способности VPN.'
    : 'Для этой стратегии Xray включает наблюдение за серверами: проверяет их HTTP-запросом и выбирает участника с меньшей задержкой. Ручная проверка RuOpenRay только показывает результат в интерфейсе.';
  return `
    <div class="modal-backdrop" data-action="closeRouteBalancerDialog">
      <section class="modal route-balancer-dialog" role="dialog" aria-modal="true" aria-labelledby="routeBalancerTitle" data-modal>
        <div class="modal-head">
          <div>
            <h2 id="routeBalancerTitle">Группа серверов</h2>
            <span>Настройте резервирование или распределение новых соединений. Затем выберите группу в правилах маршрутизации.</span>
          </div>
          <button class="icon-btn" type="button" data-action="closeRouteBalancerDialog" aria-label="Закрыть">×</button>
        </div>
        ${modalNoticeView(state, escapeHtml, 'routeBalancer')}

        <div class="balancer-layout ${balancers.length ? '' : 'is-empty'}">
          <section class="balancer-form">
            <div class="form-row">
              <label for="routeBalancerTag">Имя группы</label>
              <input id="routeBalancerTag" value="${escapeHtml(state.routeBalancerTag)}" placeholder="auto-proxy" />
            </div>
            <div class="form-row">
              <label for="routeBalancerMode">Режим работы</label>
              <select id="routeBalancerMode">
                <option value="failover" ${failover ? 'selected' : ''}>Основной → резервный VPN</option>
                <option value="balance" ${!failover ? 'selected' : ''}>Балансировка соединений</option>
              </select>
            </div>
            ${failover ? `<div class="form-row">
              <label for="routeBalancerPrimary">Основной VPN-сервер</label>
              ${withTargetFlag(state.routeBalancerPrimary, `<select id="routeBalancerPrimary"><option value="">Выберите основной сервер</option>${targetOptions(state.routeBalancerPrimary)}</select>`)}
            </div>` : `<div class="form-row">
              <label for="routeBalancerStrategy">Стратегия балансировки</label>
              <select id="routeBalancerStrategy">
                ${strategies.map(([value, label]) => `<option value="${value}" ${state.routeBalancerStrategy === value ? 'selected' : ''}>${label}</option>`).join('')}
              </select>
            </div>
            <div class="form-row wide">
              <label>Участники</label>
              <div class="balancer-target-list">
                ${orderedTargets.length ? orderedTargets.map((target) => {
                  const selected = selectedSelectors.has(target.tag);
                  return `
                  <label class="balancer-target ${selected ? 'active' : ''}">
                    <input type="checkbox" data-balancer-selector="${escapeHtml(target.tag)}" ${selectedSelectors.has(target.tag) ? 'checked' : ''} />
                    <span class="balancer-kind">${target.kind === 'subscription' ? 'pool' : 'server'}</span>
                    <span>
                      <strong>${escapeHtml(state.privacyMode ? 'Сервер' : proxyDisplayName(target.title))}</strong>
                      <em>${escapeHtml(state.privacyMode ? '••••' : target.detail)}</em>
                    </span>
                  </label>
                `; }).join('') : '<p class="muted">Сначала добавьте хотя бы один сервер или подписку.</p>'}
                ${legacySelectors.map((selector) => {
                  return `
                  <label class="balancer-target active legacy">
                    <input type="checkbox" data-balancer-selector="${escapeHtml(selector)}" checked />
                    <span class="balancer-kind">selector</span>
                    <span>
                      <strong>${escapeHtml(state.privacyMode ? 'Сервер' : proxyDisplayName(selector, state.serverMeta?.[selector]))}</strong>
                      <em>Сохраненный префикс: Xray выбирает все выходы, чьи имена начинаются с него.</em>
                    </span>
                  </label>
                `; }).join('')}
              </div>
              <span class="inline-help">Xray сопоставляет имена по префиксу. Ниже показаны все совпадения, включая неотмеченные выходы с таким же началом имени.</span>
            </div>`}
            ${!failover && state.routeBalancerStrategy === 'roundRobin' ? '<p class="inline-help">Xray чередует доступных участников в порядке сортировки их тегов. Порядок выбора флажков его не меняет.</p>' : ''}
            ${!failover && ['random', 'roundRobin'].includes(state.routeBalancerStrategy) ? `<label class="balancer-health-toggle"><input id="routeBalancerHealthCheck" type="checkbox" ${monitored ? 'checked' : ''} /> Исключать недоступные серверы</label>` : ''}
            ${!failover && state.routeBalancerStrategy === 'leastLoad' ? `<div class="form-row">
              <label for="routeBalancerExpected">Сколько лучших серверов использовать</label>
              <input id="routeBalancerExpected" type="number" min="0" max="100" value="${escapeHtml(state.routeBalancerExpected || '1')}" />
              <span class="inline-help">Соединения случайно распределяются между лучшими доступными участниками. Дополнительные веса и пороги из JSON сохраняются.</span>
            </div>` : ''}
            <div class="form-row">
              <label for="routeBalancerFallback">${failover ? 'Резервный VPN-сервер' : 'Если все участники недоступны'}</label>
              ${withTargetFlag(state.routeBalancerFallback, `<select id="routeBalancerFallback" ${!monitored ? 'disabled' : ''}>
                <option value="">${failover ? 'Выберите резервный сервер' : monitored ? 'Блокировать соединение' : 'Без проверки доступности'}</option>
                ${fallbackTargets.map((target) => `<option value="${escapeHtml(target.tag)}" ${state.routeBalancerFallback === target.tag ? 'selected' : ''}>${escapeHtml(state.privacyMode ? 'Сервер' : proxyDisplayName(target.title))}${target.kind === 'subscription' ? ' · подписка' : ''}</option>`).join('')}
              </select>`)}
            </div>
            ${monitored ? `<details class="balancer-monitor-settings" data-details-key="balancer-monitor-settings">
              <summary>Автопроверка Xray · ${escapeHtml(state.routeBalancerProbeInterval || '10s')} · ${burst ? 'сериями' : 'регулярно'}</summary>
              <div class="balancer-monitor-fields">
              <p class="inline-help">Эти параметры используются всеми группами профиля. Проверка идёт через каждый VPN. Ручные тесты в панели не управляют переключением.</p>
              <div class="form-row"><label for="routeBalancerMonitorType">Способ проверки</label>
                <select id="routeBalancerMonitorType">
                  <option value="observatory" ${!burst ? 'selected' : ''}>Регулярно — быстрое переключение</option>
                  <option value="burstObservatory" ${burst ? 'selected' : ''}>Сериями — оценка стабильности</option>
                </select>
              </div>
              <div class="form-row"><label for="routeBalancerProbeUrl">URL автопроверки</label>
                <input id="routeBalancerProbeUrl" type="url" value="${escapeHtml(state.routeBalancerProbeUrl)}" />
              </div>
              <div class="form-row"><label for="routeBalancerProbeInterval">Интервал проверки</label>
                <input id="routeBalancerProbeInterval" value="${escapeHtml(state.routeBalancerProbeInterval)}" placeholder="10s" />
              </div>
              ${burst ? `<div class="form-row"><label for="routeBalancerProbeTimeout">Таймаут пробы</label><input id="routeBalancerProbeTimeout" value="${escapeHtml(state.routeBalancerProbeTimeout)}" /></div>
                <div class="form-row"><label for="routeBalancerProbeSampling">Проб в серии</label><input id="routeBalancerProbeSampling" type="number" min="1" max="20" value="${escapeHtml(state.routeBalancerProbeSampling)}" /></div>
                <p class="inline-help">URL должен возвращать HTTP 204. Обнаружение отказа занимает примерно 1–2 серии (интервал × число проб); восстановление — до одной серии.</p>` : `<p class="inline-help">После неудачной проверки Xray исключает сервер, после успешной возвращает его. Таймаут пробы — 5 с; обнаружение отказа занимает интервал плюс время проверки. Проверки идут параллельно.</p>`}
              <p class="inline-help">Недоступность самого проверочного сайта тоже влияет на выбор сервера. Это не гарантия доступности всех сайтов.</p>
              </div>
            </details>` : '<p class="inline-help">Без автопроверки Xray продолжит выбирать недоступные серверы.</p>'}
            ${failover ? `<div class="balancer-preview"><strong>Автоматический возврат на основной VPN</strong><span>Резерв используется после обнаружения отказа основного. Когда основной снова проходит проверку, новые соединения возвращаются на него. Если не работает и резерв, соединение завершится ошибкой. Уже открытые соединения не переносятся.</span></div>` : `<div class="balancer-preview ${matches.length ? '' : 'empty'}">
              <strong>${matches.length ? `Подходит серверов: ${matches.length}` : 'Пока нет совпадений'}</strong>
              <span>${matches.length ? escapeHtml(matches.map((tag) => proxyDisplayName(tag, state.serverMeta?.[tag])).join(', ')) : 'Выберите серверы или подписки, которые уже есть в профиле.'}</span>
            </div>`}
            ${!failover && advancedStrategy ? `<p class="settings-warning compact"><strong>${escapeHtml(observerLabel(advancedObserver))}</strong><span>${escapeHtml(advancedHelp)}</span></p>` : ''}
            <p class="inline-help">Балансировка распределяет соединения, а не суммирует скорость каналов для одной загрузки. Выходной IP может меняться между соединениями.</p>
          </section>

          ${balancers.length ? `<section class="balancer-list">
            ${balancers.length ? balancers.map((balancer, index) => {
              const selectors = Array.isArray(balancer.selector) ? balancer.selector.join(', ') : '';
              const strategy = balancer.strategy?.type || 'random';
              const used = routeRules().filter((rule) => rule.balancerTag === balancer.tag).length;
              const archived = (state.disabledRouteRules || []).filter((item) => item?.rule?.balancerTag === balancer.tag).length;
              return `<article class="balancer-row">
                <div>
                  <strong>${escapeHtml(proxyDisplayName(balancer.tag || 'без имени'))}</strong>
                  <span>${isFailoverBalancer(balancer, state.config) ? 'Основной → резервный' : escapeHtml(balancerStrategyLabel(strategy))} · выбор: ${escapeHtml(selectors ? balancer.selector.map((tag) => proxyDisplayName(tag, state.serverMeta?.[tag])).join(', ') : 'не задан')} · правил: ${used}${archived ? ` · отключено: ${archived}` : ''}</span>
                </div>
                <button class="btn secondary" type="button" data-route-balancer-edit="${index}">Править</button>
                <button class="btn danger" type="button" data-route-balancer-delete="${index}" ${used || archived ? 'disabled' : ''}>Удалить</button>
              </article>`;
            }).join('') : `<p class="muted">Групп пока нет. Создайте группу и затем выберите ее в правиле маршрутизации.</p>`}
          </section>` : ''}
        </div>

        <div class="modal-actions">
          <button class="btn secondary" type="button" data-action="closeRouteBalancerDialog">Отмена</button>
          <button class="btn warning ${state.busyAction === 'saveRouteBalancer' ? 'is-busy' : ''}" type="button" data-action="saveRouteBalancer" ${state.busyAction === 'saveRouteBalancer' ? 'disabled' : ''}>${state.busyAction === 'saveRouteBalancer' ? 'Сохраняю...' : 'Сохранить'}</button>
        </div>
      </section>
    </div>
  `;
}

function selectedRouteGroupDialog() {
  if (!state.routeGroupDialog) return '';
  const selectedCount = (state.selectedRouteRuleIndexes || []).length;
  const iconPreview = routePresetIconView(escapeHtml, `custom:${state.routeGroupTitle || 'group'}`, {
    title: state.routeGroupTitle || 'Моя группа правил',
    detail: state.routeGroupDetail,
    icon: state.routeGroupIcon
  }, 'preset-editor-icon-preview');
  const normalizedIcon = normalizeIconifyIcon(state.routeGroupIcon);
  return `
    <div class="modal-backdrop" data-action="closeSelectedRouteGroupDialog">
      <section class="modal route-group-dialog" role="dialog" aria-modal="true" aria-labelledby="routeGroupTitle" data-modal>
        <div class="modal-head">
          <div>
            <h2 id="routeGroupTitle">Новая группа правил</h2>
            <span>Отмеченные правила будут собраны рядом и сохранены как локальная подборка. Иконку можно оставить пустой или указать Iconify ID.</span>
          </div>
          <button class="icon-btn" type="button" data-action="closeSelectedRouteGroupDialog" aria-label="Закрыть">×</button>
        </div>
        ${modalNoticeView(state, escapeHtml, 'routeGroup')}
        <div class="preset-editor route-group-editor">
          <div class="preset-editor-grid">
            <label>
              <span>Название</span>
              <input id="routeGroupTitleInput" value="${escapeHtml(state.routeGroupTitle)}" placeholder="Например, Мои медиа через proxy" />
            </label>
            <label>
              <span>Описание</span>
              <input id="routeGroupDetailInput" value="${escapeHtml(state.routeGroupDetail)}" placeholder="Коротко, что входит в группу" />
            </label>
            <label class="preset-icon-field">
              <span>Иконка Iconify</span>
              <input id="routeGroupIconInput" value="${escapeHtml(state.routeGroupIcon)}" placeholder="simple-icons:youtube или https://icon-sets.iconify.design/..." />
              <small>${normalizedIcon ? `Будет использована ${escapeHtml(normalizedIcon)}` : 'Необязательно: если поле пустое, RuOpenRay подберет нейтральную иконку.'}</small>
            </label>
            <div class="preset-icon-preview">
              ${iconPreview}
              <em>${selectedCount} правил выбрано</em>
            </div>
          </div>
          <div class="preset-editor-hint">После создания группа появится в списке правил как единый блок. Порядок выбранных правил сохранится, а остальные правила останутся вокруг него.</div>
        </div>
        <div class="modal-actions">
          <button class="btn secondary" type="button" data-action="closeSelectedRouteGroupDialog">Отмена</button>
          <button class="btn warning" type="button" data-action="createSelectedRouteGroup" ${selectedCount >= 2 ? '' : 'disabled'}>Создать группу</button>
        </div>
      </section>
    </div>
  `;
}

function routeTargetReplaceDialog() {
  if (!state.routeTargetReplaceDialog) return '';
  const summary = routeTargetReplacementSummary();
  const selectedAvailable = summary.selectedCount > 0;
  return `
    <div class="modal-backdrop" data-action="closeRouteTargetReplaceDialog">
      <section class="modal route-replace-dialog" role="dialog" aria-modal="true" aria-labelledby="routeReplaceTitle" data-modal>
        <div class="modal-head route-replace-head">
          <div>
            <h2 id="routeReplaceTitle">Заменить серверы в правилах</h2>
            <span>Массово меняет цель правил в черновике маршрутизации. Служебные правила RuOpenRay не затрагиваются.</span>
          </div>
          <button class="icon-btn" type="button" data-action="closeRouteTargetReplaceDialog" aria-label="Закрыть">×</button>
        </div>
        ${modalNoticeView(state, escapeHtml, 'routeTargetReplace')}
        <div class="route-replace-grid">
          <label>
            <span>Что заменить</span>
            <select id="routeReplaceFrom" ${summary.sources.length ? '' : 'disabled'}>
              ${summary.sources.length
                ? summary.sources.map((option) => `<option value="${escapeHtml(option.value)}" ${state.routeReplaceFrom === option.value ? 'selected' : ''}>${escapeHtml(option.label)} · ${option.count}</option>`).join('')
                : '<option value="">Нет целей в пользовательских правилах</option>'}
            </select>
          </label>
          <label>
            <span>На что заменить</span>
            <select id="routeReplaceTo" data-route-visual-picker ${summary.targets.length ? '' : 'disabled'}>
              ${summary.targets.length
                ? summary.targets.map((option) => `<option value="${escapeHtml(option.value)}" ${state.routeReplaceTo === option.value ? 'selected' : ''}>${escapeHtml(option.label)}</option>`).join('')
                : '<option value="">Нет доступных целей</option>'}
            </select>
          </label>
        </div>
        <div class="route-replace-scope" role="radiogroup" aria-label="Область замены">
          <label class="${state.routeReplaceScope !== 'selected' ? 'active' : ''}">
            <input type="radio" name="routeReplaceScope" value="all" ${state.routeReplaceScope !== 'selected' ? 'checked' : ''} />
            <span>Все пользовательские правила</span>
          </label>
          <label class="${state.routeReplaceScope === 'selected' ? 'active' : ''} ${selectedAvailable ? '' : 'disabled'}">
            <input type="radio" name="routeReplaceScope" value="selected" ${state.routeReplaceScope === 'selected' ? 'checked' : ''} ${selectedAvailable ? '' : 'disabled'} />
            <span>Только отмеченные${selectedAvailable ? ` · ${summary.selectedCount}` : ''}</span>
          </label>
        </div>
        <div class="route-replace-preview">
          <div>
            <strong>${escapeHtml(summary.fromLabel || 'не выбрано')} → ${escapeHtml(summary.toLabel || 'не выбрано')}</strong>
            <span>Будет изменено правил: ${summary.affectedCount}</span>
          </div>
          ${summary.sample.length ? `
            <ul>
              ${summary.sample.map((item) => `<li><span>#${item.index + 1}</span><strong>${escapeHtml(item.name)}</strong><em>${escapeHtml(item.detail)}</em></li>`).join('')}
              ${summary.affectedCount > summary.sample.length ? `<li><span>+${summary.affectedCount - summary.sample.length}</span><strong>еще правила</strong><em>они тоже попадут в замену</em></li>` : ''}
            </ul>
          ` : '<p class="muted">Нет правил, подходящих под выбранную замену.</p>'}
        </div>
        <div class="modal-actions">
          <button class="btn secondary" type="button" data-action="closeRouteTargetReplaceDialog">Отмена</button>
          <button class="btn warning" type="button" data-action="applyRouteTargetReplacement" ${summary.affectedCount && state.routeReplaceFrom && state.routeReplaceTo && state.routeReplaceFrom !== state.routeReplaceTo ? '' : 'disabled'}>Заменить в черновике</button>
        </div>
      </section>
    </div>
  `;
}

function routePresetDialog() {
  if (!state.routePresetDialog) return '';
  const editorOpen = Boolean(state.routePresetEditor);
  if (!editorOpen) return '';
  const editorPreview = state.routePresetEditPreview;
  const showCheckResult = state.routePresetEditChecked && editorPreview;
  const iconPreview = routePresetIconView(escapeHtml, state.routePresetEditor, {
    title: state.routePresetEditTitle,
    detail: state.routePresetEditDetail,
    icon: state.routePresetEditIcon
  }, 'preset-editor-icon-preview');
  const normalizedIcon = normalizeIconifyIcon(state.routePresetEditIcon);
  return `
    <div class="modal-backdrop" data-action="closeRoutePresetDialog">
      <section class="modal preset-dialog" role="dialog" aria-modal="true" aria-labelledby="routePresetTitle" data-modal>
        <div class="modal-head">
          <div>
            <h2 id="routePresetTitle">Редактор подборки</h2>
            <span>Поправьте название, описание и строки правил перед добавлением в маршрутизацию.</span>
          </div>
          <button class="icon-btn" type="button" data-action="closeRoutePresetDialog" aria-label="Закрыть">×</button>
        </div>
        ${modalNoticeView(state, escapeHtml, 'routePreset')}
          <div class="preset-editor">
            <div class="preset-editor-grid">
              <label>
                <span>Название</span>
                <input id="routePresetEditTitle" value="${escapeHtml(state.routePresetEditTitle)}" placeholder="Например, YouTube через прокси" />
              </label>
              <label>
                <span>Описание</span>
                <input id="routePresetEditDetail" value="${escapeHtml(state.routePresetEditDetail)}" placeholder="Коротко, что делает подборка" />
              </label>
              <label class="preset-icon-field">
                <span>Иконка Iconify</span>
                <input id="routePresetEditIcon" value="${escapeHtml(state.routePresetEditIcon)}" placeholder="simple-icons:telegram или ссылка icon-sets.iconify.design" />
                <small>${normalizedIcon ? `Будет использована ${escapeHtml(normalizedIcon)}` : 'Можно вставить ID iconify или URL страницы иконки.'}</small>
              </label>
              <div class="preset-icon-preview">
                ${iconPreview}
                <em>Предпросмотр</em>
              </div>
            </div>
            <label>
              <span>Правила</span>
              <textarea id="routePresetEditDsl" class="dsl-editor preset-editor-dsl" spellcheck="false" placeholder="example.com&#10;youtube.com&#10;192.0.2.0/24&#10;2001:db8::/32&#10;geosite:youtube">${escapeHtml(state.routePresetEditDsl)}</textarea>
              <small>Домены, IP и подсети — по одному на строку. Назначение выбирается ниже; → в каждой строке не требуется. Сложные правила можно сохранить JSON-массивом.</small>
            </label>
            ${routingDestinationPicker(state.routePresetEditTarget || 'outbound:proxy', [{ value: 'outbound:proxy', label: 'Через активный proxy' }, ...routeTargetOptions().filter((item) => item.value !== 'outbound:proxy')], escapeHtml, 'data-route-preset-target', 'Назначение подборки')}
            ${showCheckResult ? routePresetCheckResultView(editorPreview) : '<div class="preset-editor-hint">Проверка покажет, сколько правил распознано, куда они направлены и какие строки требуют внимания.</div>'}
          </div>
          <div class="modal-actions">
            <button class="btn secondary" type="button" data-action="closeRoutePresetDialog">Отмена</button>
            <div class="split-actions">
              <button class="btn secondary ${state.busyAction === 'previewRoutePresetEdit' ? 'is-busy' : ''}" type="button" data-action="previewRoutePresetEdit" ${state.busyAction === 'previewRoutePresetEdit' ? 'disabled' : ''}>${state.busyAction === 'previewRoutePresetEdit' ? 'Проверяю...' : 'Проверить'}</button>
              <button class="btn secondary ${state.busyAction === 'saveRoutePresetEdit' ? 'is-busy' : ''}" type="button" data-action="saveRoutePresetEdit" ${state.busyAction === 'saveRoutePresetEdit' ? 'disabled' : ''}>${state.busyAction === 'saveRoutePresetEdit' ? 'Сохраняю...' : 'Сохранить подборку'}</button>
              <button class="btn warning ${state.busyAction === 'applyRoutePresetEdit' ? 'is-busy' : ''}" type="button" data-action="applyRoutePresetEdit" ${state.busyAction === 'applyRoutePresetEdit' ? 'disabled' : ''}>${state.busyAction === 'applyRoutePresetEdit' ? 'Добавляю...' : 'Добавить в правила'}</button>
            </div>
          </div>
      </section>
    </div>
  `;
}


  return {
    routeRuleDialog,
    routeBalancerDialog,
    selectedRouteGroupDialog,
    routeTargetReplaceDialog,
    routePresetDialog,
  };
}
