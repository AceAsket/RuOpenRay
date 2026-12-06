import { firewallMapHooks, firewallMapScenarios, firewallMapSelection, firewallMapBases, firewallMapRuleText, firewallMapCounter } from './firewall-map-model.js';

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
    ${all ? '' : `${firewallMapDiagram(chains, hook, scenario, e)}
      <div class="fm-hook-buttons" role="group" aria-label="Этапы Netfilter">${firewallMapHooks.map(([key,label])=>`<button type="button" class="btn secondary compact ${key===hook?'fm-hook-selected':''}" data-firewall-map-hook="${key}" aria-pressed="${key===hook}">${label} <small>${firewallMapBases(chains,key).length}</small></button>`).join('')}</div>`}
    <div class="fm-inspector-grid">
      <section class="fm-chain-browser" aria-label="Цепочки nftables">
        <div class="fm-section-head"><h3>${all ? 'Все цепочки' : `Цепочки ${e(hook.toUpperCase())}`}</h3><span>${all?chains.length:bases.length}</span></div>
        ${all ? `<input id="firewallMapSearch" type="search" aria-label="Поиск цепочек" placeholder="Таблица или цепочка" value="${e(state.firewallMapQuery || '')}">` : '<p class="muted">Меньший приоритет выполняется раньше. При одинаковом приоритете порядок между цепочками не гарантирован.</p>'}
        <div class="fm-chain-list">${(all?chains:bases).map((chain)=>{
          const search = `${chain.family} ${chain.table} ${chain.name}`.toLowerCase();
          const hidden = all && state.firewallMapQuery && !search.includes(state.firewallMapQuery.trim().toLowerCase());
          return `<button type="button" class="fm-chain-choice ${chain.id===selected?.id?'is-selected':''} ${chain.table==='ruopenray'?'is-managed':''}" data-firewall-map-chain="${e(chain.id)}" data-firewall-map-search-text="${e(search)}" aria-pressed="${chain.id===selected?.id}" ${hidden?'hidden':''}>
            <span class="fm-chain-title"><strong>${e(chain.name)}</strong>${chain.table==='ruopenray'?'<small class="fm-managed-badge">RuOpenRay</small>':''}</span>
            <span>${e(chain.family)} · ${e(chain.table)}${chain.hook?` · ${e(chain.hook)}`:''}</span>
            <small>${chain.priority===null||chain.priority===undefined?'':`Приоритет ${e(chain.priority)} · `}${ruleCount(chain.rules.length)}${chain.policy?` · policy ${e(chain.policy)}`:''}</small></button>`;
        }).join('') || '<p class="muted">На этом этапе нет базовых цепочек выбранного семейства.</p>'}</div>
      </section>
      ${firewallMapChainDetail(state, selected, e)}
    </div>
    <p class="fm-counter-note">Снимок только для чтения. Содержимое именованных наборов не загружается. Счётчики цепочек inet общие для IPv4 и IPv6; отсутствие счётчика обозначено «—».</p>
  </section>`;
}

function firewallMapDiagram(chains, hook, scenario, e) {
  const route = (d, active) => `<path class="fm-route ${active?'is-active':''}" d="${d}" marker-end="url(#fm-arrow-${active?'active':'muted'})"/>`;
  const endpoint = (x, y, w, label, active) => `<g class="fm-endpoint ${active?'is-active':''}">
    <rect x="${x}" y="${y-18}" width="${w}" height="36" rx="18"/>
    <text x="${x+w/2}" y="${y+4.5}">${label}</text></g>`;
  const lan = scenario !== firewallMapScenarios.output;
  const isInput = scenario === firewallMapScenarios.input;
  const isForward = scenario === firewallMapScenarios.forward;
  const isOutput = scenario === firewallMapScenarios.output;
  const stage = (key, x, y) => {
    const rows = firewallMapBases(chains, key);
    const rulesTotal = rows.reduce((sum, c) => sum + c.rules.length, 0);
    const hasManaged = rows.some((c) => c.table === 'ruopenray');
    const selected = hook === key;
    const active = scenario.hooks.includes(key);
    const label = firewallMapHooks.find(([name]) => name === key)?.[1] || key;
    return `<g class="fm-stage ${selected?'is-selected':''} ${active?'is-active':''}" role="button" tabindex="0" data-firewall-map-hook="${key}" aria-pressed="${selected}" aria-label="${label}: ${chainCount(rows.length)}">
      <title>${e(label)}: открыть действующие цепочки</title>
      <rect class="fm-stage-box" x="${x-90}" y="${y-37}" width="180" height="74" rx="12"/>
      ${selected || active ? `<rect class="fm-stage-bar" x="${x-74}" y="${y-37}" width="148" height="3" rx="1.5"/>` : ''}
      ${hasManaged ? `<circle class="fm-stage-managed-dot" cx="${x+76}" cy="${y-22}" r="4"><title>Есть цепочка RuOpenRay</title></circle>` : ''}
      <text x="${x}" y="${y-13}" class="fm-stage-code">${key.toUpperCase()}</text>
      <text x="${x}" y="${y+5}" class="fm-stage-title">${label}</text>
      <text x="${x}" y="${y+24}" class="fm-stage-count">${chainCount(rows.length)} · ${ruleCount(rulesTotal)}</text>
    </g>`;
  };
  return `<div class="fm-diagram-scroll" tabindex="0" role="region" aria-label="Схема Netfilter, прокручивается по горизонтали"><svg class="fm-diagram" viewBox="0 0 1040 364" role="group" aria-label="Основные этапы обработки IP-пакета">
    <defs>${['active','muted'].map(kind=>`<marker id="fm-arrow-${kind}" viewBox="0 0 8 8" markerWidth="7" markerHeight="7" refX="6.2" refY="4" orient="auto"><path class="fm-arrow-${kind}" d="M0.8 1.2 L6.8 4 L0.8 6.8 L2.1 4 Z"/></marker>`).join('')}</defs>
    ${route('M108 74 H147', lan)}
    ${route('M332 74 H377', lan)}
    ${route('M526 74 H577', isInput)}
    ${route('M762 74 H913', isInput)}
    ${route('M454 93 V152', isForward)}
    ${route('M544 194 H663', isForward)}
    ${route('M848 194 H913', !isInput)}
    ${route('M116 304 H147', isOutput)}
    ${route('M332 304 H746 Q758 304 758 292 V236', isOutput)}
    <g class="fm-routing-node ${lan?'is-active':''}">
      <rect class="fm-routing-choice" x="382" y="55" width="144" height="38" rx="19"/>
      <text x="454" y="78" class="fm-routing-label">Выбор маршрута</text>
    </g>
    ${endpoint(24, 74, 84, 'LAN', lan)}
    ${endpoint(918, 74, 98, 'Роутер', isInput)}
    ${endpoint(918, 194, 98, 'Сеть', !isInput)}
    ${endpoint(24, 304, 92, 'Роутер', isOutput)}
    ${stage('prerouting', 242, 74)}
    ${stage('input', 672, 74)}
    ${stage('forward', 454, 194)}
    ${stage('postrouting', 758, 194)}
    ${stage('output', 242, 304)}
  </svg></div>`;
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
