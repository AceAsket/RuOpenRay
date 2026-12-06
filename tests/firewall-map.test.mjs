import assert from 'node:assert/strict';
import test from 'node:test';
import { escapeHtml } from '../cmd/ruopenray-ui/web/formatters.js';
import { firewallMapBases, firewallMapChains, firewallMapSelection, firewallMapCounter, firewallMapRuleText } from '../cmd/ruopenray-ui/web/firewall-map-model.js';
import { firewallMapPanel } from '../cmd/ruopenray-ui/web/firewall-map-view.js';
import { createFirewallMapController } from '../cmd/ruopenray-ui/web/firewall-map-actions.js';

const chain = (id, family, table, name, hook = '', priority = null, rules = []) => ({ id, family, table, name, hook, priority, rules });
function fixture() {
  const child = chain('child', 'inet', 'fw4', 'child');
  const rules = [{ handle: '42', expr: [{ match: { left: { meta: { key: 'iifname' } }, op: '==', right: 'br-lan' } }, { jump: { target: 'child' } }], packets: '9007199254740993', bytes: '0', targets: [{ id: 'child', name: 'child', kind: 'jump', exists: true }] }];
  return { token: 'fixture', firewallMapFamily: 'ip', firewallMapHook: 'prerouting', firewallMapScenario: 'forward',
    firewallMap: { ok: true, capturedAt: '2026-11-07T10:00:00Z', tables: 3, ruleCount: 1, flowtables: 1, chains: [
      chain('mangle', 'inet', 'fw4', 'mangle', 'prerouting', -150, rules), child,
      chain('proxy', 'inet', 'ruopenray', 'prerouting', 'prerouting', -155),
      chain('raw', 'ip', 'raw', 'entry', 'prerouting', -300),
      chain('v6', 'ip6', 'raw', 'entry', 'prerouting', -300),
      chain('arp', 'arp', 'filter', 'input', 'input', 0),
    ] } };
}

test('firewall map filters families without hiding inet and sorts hooks by actual numeric priority', () => {
  const state = fixture();
  const v4 = firewallMapChains(state.firewallMap, 'ip');
  assert.deepEqual(firewallMapBases(v4, 'prerouting').map(c => c.id), ['raw','proxy','mangle']);
  assert.deepEqual(firewallMapBases(firewallMapChains(state.firewallMap,'ip6'),'prerouting').map(c => c.id), ['v6','proxy','mangle']);
  assert.equal(firewallMapChains(state.firewallMap,'all').length, 6);
  assert.equal(firewallMapSelection(state).selected.id, 'proxy');
  state.firewallMapChain = 'child';
  assert.equal(firewallMapSelection(state).selected.id, 'child');
});

test('firewall map distinguishes snapshot topology from packet tracing and offloaded counters', () => {
  const html = firewallMapPanel(fixture(), escapeHtml);
  assert.match(html,/не трассу конкретного пакета/);
  assert.match(html,/ускоренный трафик/);
  assert.match(html,/порядок между цепочками не гарантирован/);
  assert.match(html,/data-firewall-map-hook="prerouting"/);
  assert.match(html,/Содержимое именованных наборов не загружается/);
  assert.doesNotMatch(html,/data-action="applyFirewall"/);
  assert.equal(firewallMapCounter('9007199254740993').replace(/\s/g,''),'9007199254740993');
  assert.equal(firewallMapCounter(undefined),'—');
});

test('selected chain rules preserve order, links and safe rendering of external names and JSON', () => {
  const state = fixture(); state.firewallMapChain='mangle';
  state.firewallMap.chains[0].name='<script>bad()</script>';
  state.firewallMap.chains[0].rules[0].comment='<img src=x onerror=bad()>';
  state.firewallMap.chains[0].rules.push({handle:'3',expr:[{return:null}],targets:[{id:'missing',name:'<missing>',kind:'goto',exists:false}]});
  const before=structuredClone(state.firewallMap), html=firewallMapPanel(state,escapeHtml);
  assert.ok(html.indexOf('handle 42')<html.indexOf('handle 3'));
  assert.match(html,/data-firewall-map-chain="child" data-firewall-map-from="mangle"/);
  assert.match(html,/нет в снимке/);
  assert.match(html,/&lt;script&gt;/);
  assert.doesNotMatch(html,/<script>|<img src=x/);
  assert.deepEqual(state.firewallMap,before);
});

test('long chains expose more rules rather than silently dropping their tail', () => {
  const state=fixture();state.firewallMapChain='child';
  state.firewallMap.chains[1].rules=Array.from({length:201},(_,i)=>({handle:String(i),expr:[{accept:null}],targets:[]}));
  assert.match(firewallMapPanel(state,escapeHtml),/показано 200 из 201/);
  assert.match(firewallMapPanel(state,escapeHtml),/data-firewall-map-more/);
  state.firewallMapRuleLimit=400;
  assert.match(firewallMapPanel(state,escapeHtml),/показано 201 из 201/);
  assert.doesNotMatch(firewallMapPanel(state,escapeHtml),/data-firewall-map-more/);
});

test('unknown nft expressions remain visible while known conditions and effects are readable', () => {
  const text=firewallMapRuleText({expr:[{match:{left:{payload:{protocol:'tcp',field:'dport'}},op:'==',right:443}},{tproxy:{port:12345}},{future_expr:{flag:true}}]});
  assert.match(text.conditions.join(' '),/Порт назначения == 443/);
  assert.match(text.actions.join(' '),/TPROXY.*12345/);
  assert.match(text.conditions.join(' '),/future_expr/);
});

test('a log prefix is not mistaken for an IP prefix and verdict maps keep their selector readable', () => {
  const text=firewallMapRuleText({expr:[{log:{prefix:'fixture-log',level:'warn'}},{vmap:{key:{ct:{key:'state'}},data:{set:[['established',{accept:null}]]}}}]});
  assert.match(text.actions.join(' '),/Записать в журнал · fixture-log/);
  assert.match(text.actions.join(' '),/VMAP · Состояние соединения/);
  assert.doesNotMatch(text.actions.join(' '),/undefined/);
});

test('map load coalesces reads, never sends a mutation, and preserves a previous snapshot on failure', async () => {
  const state={token:'a'};let resolve;const calls=[];
  const controller=createFirewallMapController({state,render(){},request:(...args)=>{calls.push(args);return new Promise(r=>{resolve=r;});}});
  const first=controller.load();await controller.load({force:true});
  assert.equal(calls.length,1);assert.equal(calls[0][0],'/api/firewall/map');assert.equal(calls[0][1].method,undefined);
  resolve(fixture().firewallMap);await first;assert.equal(state.firewallMapLoading,false);
  const before=state.firewallMap;await controller.load();assert.equal(calls.length,1);
  const failure=controller.load({force:true});resolve({ok:false,error:'nft unavailable'});await failure;
  assert.equal(state.firewallMap,before);assert.match(state.firewallMapError,/nft unavailable/);
  assert.match(firewallMapPanel(state,escapeHtml),/предыдущий снимок/);
});

test('late snapshot from an old session cannot replace current-session data', async () => {
  const state={token:'a'}, reads=[];
  const controller=createFirewallMapController({state,render(){},request:()=>new Promise(resolve=>reads.push(resolve))});
  const old=controller.load();state.token='b';const fresh=controller.load();
  reads[1]({...fixture().firewallMap,capturedAt:'new'});await fresh;
  reads[0]({...fixture().firewallMap,capturedAt:'old'});await old;
  assert.equal(state.firewallMap.capturedAt,'new');assert.equal(state.firewallMapLoading,false);
});

test('unavailable snapshot shows its error without an invented diagram', () => {
  const html=firewallMapPanel({firewallMapError:'nft unavailable'},escapeHtml);
  assert.match(html,/nft unavailable/);assert.doesNotMatch(html,/<svg/);
});

test('selected mode with empty device list, Kill Switch, and foreign TPROXY report accurate routes', () => {
  const foreignTproxy = fixture();
  foreignTproxy.firewallMap.chains.push(
    chain('foreign-tp', 'inet', 'singbox', 'prerouting', 'prerouting', -160, [
      { handle: '99', expr: [{ tproxy: { port: 7893 } }], targets: [] }
    ])
  );
  foreignTproxy.firewallStatus = { active: false, deviceMode: 'all', devices: [] };
  foreignTproxy.firewallMapSimTarget = 'youtube.com';
  foreignTproxy.firewallMapSimResult = { ok: true, target: 'youtube.com', domain: 'youtube.com', matched: { target: 'proxy-de' } };
  foreignTproxy.appliedConfigText = JSON.stringify({
    outbounds: [{ tag: 'proxy-de', protocol: 'vless' }, { tag: 'direct', protocol: 'freedom' }],
    routing: { rules: [{ outboundTag: 'proxy-de' }] }
  });
  foreignTproxy.config = {
    outbounds: [{ tag: 'proxy-de', protocol: 'vless' }, { tag: 'direct', protocol: 'freedom' }],
    routing: { rules: [{ outboundTag: 'proxy-de' }, { outboundTag: 'direct' }, { outboundTag: 'direct' }] }
  };
  const htmlForeign = firewallMapPanel(foreignTproxy, escapeHtml);
  assert.match(htmlForeign, /Перехват LAN выключен/);
  assert.match(htmlForeign, /Внешний перехват \(singbox\)/);
  assert.doesNotMatch(htmlForeign, /сейчас пойдёт напрямую через провайдера/);
  assert.match(htmlForeign, /1 правило в конфиге Xray/);
  assert.doesNotMatch(htmlForeign, /3 правила в конфиге Xray/);

  const emptySelected = fixture();
  emptySelected.firewallStatus = { active: true, deviceMode: 'selected', devices: [] };
  emptySelected.firewallMapSimTarget = 'youtube.com';
  emptySelected.firewallMapSimSource = '192.168.50.10';
  emptySelected.firewallMapSimResult = { ok: true, target: 'youtube.com', domain: 'youtube.com', matched: { target: 'proxy-de' } };
  emptySelected.appliedConfigText = foreignTproxy.appliedConfigText;
  const htmlEmpty = firewallMapPanel(emptySelected, escapeHtml);
  assert.match(htmlEmpty, /Список выбранных устройств пуст/);
  assert.match(htmlEmpty, /Мимо Xray/);

  const emptyWithKillSwitchIp = fixture();
  emptyWithKillSwitchIp.firewallStatus = {
    active: true,
    routerMode: 'tproxy',
    deviceMode: 'selected',
    devices: [],
    killSwitch: true,
    killSwitchDeviceMode: 'all',
    killSwitchDevices: [],
    killSwitchIps: ['162.159.140.0/24']
  };
  emptyWithKillSwitchIp.firewallMapSimTarget = '162.159.140.10';
  emptyWithKillSwitchIp.firewallMapSimSource = '192.168.50.10';
  emptyWithKillSwitchIp.firewallMapSimResult = { ok: true, target: '162.159.140.10', ip: '162.159.140.10', matched: { outboundTag: 'proxy-de', ruleNumber: 1 } };
  emptyWithKillSwitchIp.appliedConfigText = foreignTproxy.appliedConfigText;
  const htmlKsMatch = firewallMapPanel(emptyWithKillSwitchIp, escapeHtml);
  assert.match(htmlKsMatch, /Перехват Kill Switch \(TPROXY\)/);
  assert.doesNotMatch(htmlKsMatch, /пойдёт мимо Xray/);

  const emptyWithKillSwitchDomain = fixture();
  emptyWithKillSwitchDomain.firewallStatus = emptyWithKillSwitchIp.firewallStatus;
  emptyWithKillSwitchDomain.firewallMapSimTarget = 'youtube.com';
  emptyWithKillSwitchDomain.firewallMapSimSource = '192.168.50.10';
  emptyWithKillSwitchDomain.firewallMapSimResult = { ok: true, target: 'youtube.com', domain: 'youtube.com', matched: { outboundTag: 'proxy-de', ruleNumber: 1 } };
  emptyWithKillSwitchDomain.appliedConfigText = foreignTproxy.appliedConfigText;
  const htmlKsUncertain = firewallMapPanel(emptyWithKillSwitchDomain, escapeHtml);
  assert.match(htmlKsUncertain, /Зависит от Kill Switch \(@killswitch4\)/);
  assert.match(htmlKsUncertain, /4\. Правило Xray · условно/);
  assert.doesNotMatch(htmlKsUncertain, /Перехват выключен · при включении/);
  assert.doesNotMatch(htmlKsUncertain, /пойдёт напрямую через провайдера/);

  // P1: REDIRECT mode Kill Switch must call out UDP drop rather than promising VPN for UDP too
  const ksRedirect = fixture();
  ksRedirect.firewallStatus = {
    ...emptyWithKillSwitchIp.firewallStatus,
    routerMode: 'redirect'
  };
  ksRedirect.firewallMapSimTarget = '162.159.140.10';
  ksRedirect.firewallMapSimSource = '192.168.50.10';
  ksRedirect.firewallMapSimResult = { ok: true, target: '162.159.140.10', ip: '162.159.140.10', matched: { outboundTag: 'proxy-de', ruleNumber: 1 } };
  ksRedirect.appliedConfigText = foreignTproxy.appliedConfigText;
  const htmlKsRedirect = firewallMapPanel(ksRedirect, escapeHtml);
  assert.match(htmlKsRedirect, /UDP блокируется \(Kill Switch REDIRECT\)/);
  assert.match(htmlKsRedirect, /UDP: блок/);

  // P1: Domain match in Kill Switch nftset mode is conditional on @killswitch4, never confirmed interception
  const ksNftsetDomain = fixture();
  ksNftsetDomain.firewallStatus = {
    active: true,
    routerMode: 'tproxy',
    deviceMode: 'selected',
    devices: [],
    killSwitch: true,
    killSwitchDeviceMode: 'all',
    killSwitchDevices: [],
    killSwitchIps: [],
    killSwitchDomains: ['telegram.org'],
    killSwitchDomainMode: 'nftset'
  };
  ksNftsetDomain.firewallMapSimTarget = 'web.telegram.org';
  ksNftsetDomain.firewallMapSimSource = '192.168.50.10';
  ksNftsetDomain.firewallMapSimResult = { ok: true, target: 'web.telegram.org', domain: 'web.telegram.org', matched: { outboundTag: 'proxy-de', ruleNumber: 1 } };
  ksNftsetDomain.appliedConfigText = foreignTproxy.appliedConfigText;
  const htmlKsNftset = firewallMapPanel(ksNftsetDomain, escapeHtml);
  assert.match(htmlKsNftset, /зависит от @killswitch4/);
  assert.match(htmlKsNftset, /4\. Правило Xray · условно/);
  assert.doesNotMatch(htmlKsNftset, /Перехват Kill Switch \(TPROXY\)/);

  // P2: When both RuOpenRay and an earlier foreign TPROXY are active, foreign rule is surfaced as a conflict
  const bothActive = fixture();
  bothActive.firewallMap.chains.push(
    chain('foreign-tp', 'inet', 'singbox', 'prerouting', 'prerouting', -160, [
      { handle: '99', expr: [{ tproxy: { port: 7893 } }], targets: [] }
    ])
  );
  bothActive.firewallMap.chains[2].rules = [
    { handle: '50', expr: [{ tproxy: { port: 52345 } }], targets: [] }
  ];
  bothActive.firewallStatus = { active: true, routerMode: 'tproxy', deviceMode: 'all', devices: [] };
  bothActive.firewallMapSimTarget = 'youtube.com';
  bothActive.firewallMapSimResult = { ok: true, target: 'youtube.com', domain: 'youtube.com', matched: { outboundTag: 'proxy-de', ruleNumber: 1 } };
  bothActive.appliedConfigText = foreignTproxy.appliedConfigText;
  const htmlBoth = firewallMapPanel(bothActive, escapeHtml);
  assert.match(htmlBoth, /Конфликт перехвата \(singbox\)/);
  assert.match(htmlBoth, /4\. Правило Xray · под вопросом/);
  assert.doesNotMatch(htmlBoth, /Перехват выключен · при включении/);
});

test('firewall map formats bitwise masks and nfproto cleanly and groups stage spotlight rules by owner', () => {
  const bitRule = {
    handle: '71',
    packets: '1250',
    expr: [
      { match: { left: { payload: { protocol: 'udp', field: 'dport' } }, op: '==', right: { set: [53, 3053] } } },
      { match: { left: { '&': [{ meta: { key: 'mark' } }, 81440] }, op: '==', right: 0 } },
      { jump: { target: 'mark_meta_to_ct' } },
    ],
    targets: [{ id: 'child-mark', name: 'mark_meta_to_ct', kind: 'jump', exists: true }],
  };
  const v6Drop = {
    handle: '72',
    packets: '42',
    expr: [
      { match: { left: { meta: { key: 'nfproto' } }, op: '==', right: 10 } },
      { drop: null },
    ],
    targets: [],
  };
  const parsedBit = firewallMapRuleText(bitRule);
  assert.match(parsedBit.conditions.join(' · '), /Метка пакета & 0x13e20 == 0/);
  assert.doesNotMatch(parsedBit.conditions.join(' · '), /\{"&":/);
  const parsedV6 = firewallMapRuleText(v6Drop);
  assert.match(parsedV6.conditions.join(' · '), /Семейство == IPv6/);

  const state = fixture();
  state.firewallMap.chains[2].rules = [
    { handle: '10', comment: 'RuOpenRay DNAT reply bypass', expr: [{ return: null }], packets: '88', targets: [] },
  ];
  state.firewallMap.chains.push(
    chain('vpn-pre', 'inet', 'vpn_table', 'PREROUTING', 'prerouting', -120, [v6Drop, bitRule]),
    chain('child-mark', 'inet', 'vpn_table', 'mark_meta_to_ct', '', null, [])
  );
  const html = firewallMapPanel(state, escapeHtml);
  assert.match(html, /fm-spot-groups/);
  assert.match(html, /fm-spot-owner is-managed[^>]*>RuOpenRay/);
  assert.match(html, /fm-spot-owner is-system[^>]*>OpenWrt fw4/);
  assert.match(html, /fm-spot-owner is-foreign[^>]*>Сторонняя таблица/);
  assert.match(html, /Отбрасывание IPv6-пакетов в этой цепочке/);
  assert.match(html, /Пропуск ответных пакетов пробросов портов \(DNAT\)/);
  assert.match(html, /data-firewall-map-chain="child-mark"/);
  assert.doesNotMatch(html, /\{"&amp;":/);
});

test('firewall map simulator exposes searchable LAN client combobox for >60 devices and respects privacyMode', () => {
  const leases = Array.from({ length: 70 }, (_, idx) => ({
    ip: `192.168.50.${101 + idx}`,
    name: idx === 65 ? 'HONOR-Magic8-Pro' : `Device-${idx + 1}`,
    mac: `aa:bb:cc:dd:ee:${String(idx).padStart(2, '0')}`,
    offline: false,
  }));
  const state = fixture();
  state.leases = leases;
  state.firewallMapSimSource = '192.168.50.166';
  const html = firewallMapPanel(state, escapeHtml);
  assert.match(html, /id="firewallMapSimSource"[^>]*role="combobox"/);
  assert.match(html, /value="HONOR-Magic8-Pro \(192\.168\.50\.166\)"/);
  assert.match(html, /data-firewall-map-source-pick="192\.168\.50\.170"/);
  assert.match(html, /data-firewall-map-source-clear/);

  // Privacy mode must not leak IPs or device names in combobox search tokens
  state.privacyMode = true;
  const htmlPrivate = firewallMapPanel(state, escapeHtml);
  assert.doesNotMatch(htmlPrivate, /HONOR-Magic8-Pro/);
  assert.doesNotMatch(htmlPrivate, /data-search="[^"]*192\.168\.50\.166/);
});

test('regression fm #1-#3: combobox click has no change race, unconfirmed text holds submit, arrows/Enter and Tab focusout work', async () => {
  const prevDoc = globalThis.document;
  const makeEl = (extra = {}) => ({
    listeners: {},
    attrs: {},
    dataset: {},
    hidden: false,
    value: '',
    classes: new Set(),
    classList: { toggle(name, force) { if (force) this._s.add(name); else this._s.delete(name); } },
    addEventListener(ev, fn) { (this.listeners[ev] ||= []).push(fn); },
    setAttribute(k, v) { this.attrs[k] = String(v); },
    removeAttribute(k) { delete this.attrs[k]; },
    scrollIntoView() {},
    emit(ev, payload = {}) {
      for (const fn of this.listeners[ev] || []) fn({ target: this, preventDefault() {}, stopPropagation() {}, ...payload });
    },
    ...extra,
  });

  const optAll = makeEl({ id: 'fmSourceOptAll', dataset: { firewallMapSourcePick: '', search: 'любое устройство lan all' } });
  const opt4 = makeEl({ id: 'fmSourceOpt0', dataset: { firewallMapSourcePick: '192.168.50.4', search: '192.168.50.4 phone' } });
  const opt42 = makeEl({ id: 'fmSourceOpt1', dataset: { firewallMapSourcePick: '192.168.50.42', search: '192.168.50.42 honor-one' } });
  const opt43 = makeEl({ id: 'fmSourceOpt2', dataset: { firewallMapSourcePick: '192.168.50.43', search: '192.168.50.43 honor-two' } });
  for (const el of [optAll, opt4, opt42, opt43]) el.classList._s = el.classes;
  const options = [optAll, opt4, opt42, opt43];

  const sourceList = makeEl({
    hidden: true,
    querySelectorAll: (sel) => (sel === '[data-firewall-map-source-pick]' ? options : []),
  });
  const sourceEmpty = makeEl({ hidden: true });
  const sourceHintEl = makeEl({ hidden: true, textContent: '' });
  const sourceInput = makeEl({
    id: 'firewallMapSimSource',
    dataset: { selectedIp: '' },
    focused: false,
    focus() { this.focused = true; },
  });
  const sourceWrap = makeEl({
    contains: (node) => node === sourceInput || options.includes(node),
  });
  const presetYoutube = makeEl({ dataset: { firewallMapSimPreset: 'youtube.com' } });
  const form = makeEl();

  globalThis.document = {
    querySelector: (sel) => {
      if (sel === '[data-firewall-map-source-wrap]') return sourceWrap;
      if (sel === '#firewallMapSimSource') return sourceInput;
      if (sel === '#firewallMapSimSourceList') return sourceList;
      if (sel === '[data-firewall-map-source-empty]') return sourceEmpty;
      if (sel === '[data-firewall-map-source-hint]') return sourceHintEl;
      if (sel === '#firewallMapSimForm') return form;
      return null;
    },
    querySelectorAll: (sel) => {
      if (sel === '[data-firewall-map-source-pick]') return options;
      if (sel === '[data-firewall-map-sim-preset]') return [presetYoutube];
      return [];
    },
  };

  try {
    const requests = [];
    let renders = 0;
    const state = { token: 't1', firewallMapSimTarget: 'youtube.com', firewallMapSimSource: '' };
    const ctrl = createFirewallMapController({
      state,
      render() { renders += 1; },
      async request(url, opts) {
        requests.push({ url, body: opts?.body ? JSON.parse(opts.body) : null });
        return { ok: true, target: 'youtube.com' };
      },
    });
    ctrl.bind();

    // #1: Typing 192.168.50.4 then picking 192.168.50.42 must NOT be clobbered by a change re-render
    sourceInput.emit('focus');
    sourceInput.value = '192.168.50.4';
    sourceInput.emit('input');
    const rendersBeforeClick = renders;
    // Simulate Chrome firing change before click (there must be NO change handler re-rendering)
    sourceInput.emit('change');
    assert.equal(renders, rendersBeforeClick);
    opt42.emit('mousedown');
    opt42.emit('click');
    assert.equal(state.firewallMapSimSource, '192.168.50.42');
    sourceInput.value = 'HONOR (192.168.50.42)';
    sourceInput.dataset.selectedIp = '192.168.50.42';
    form.emit('submit');
    await Promise.resolve();
    assert.equal(requests.length, 1);
    assert.equal(requests[0].body.source, '192.168.50.42');

    // #1 (manual IPv4 entry + first submit click): focusout before submit must not swallow click
    sourceInput.value = '192.168.50.99';
    sourceInput.emit('input');
    sourceWrap.emit('focusout', { relatedTarget: {} });
    form.emit('submit');
    await Promise.resolve();
    assert.equal(requests.length, 2);
    assert.equal(requests[1].body.source, '192.168.50.99');

    // #2: Replacing confirmed IP with unmatched text must NOT send stale IP and must hold submit
    sourceInput.value = 'no-such-device';
    sourceInput.emit('input');
    assert.equal(state.firewallMapSimSource, '');
    assert.equal(state.firewallMapSimSourceQuery, 'no-such-device');
    form.emit('submit');
    assert.equal(requests.length, 2);
    assert.match(state.firewallMapSimSourceHint, /Устройство не найдено/);

    // #2 (multiple matches + Enter): must hold submit AND keep focus + open filtered list without full re-render
    sourceInput.value = 'honor';
    sourceInput.emit('input');
    const rendersBeforeAmbiguous = renders;
    sourceInput.focused = false;
    sourceInput.emit('keydown', { key: 'Enter' });
    assert.equal(requests.length, 2);
    assert.equal(renders, rendersBeforeAmbiguous);
    assert.equal(sourceInput.focused, true);
    assert.equal(sourceList.hidden, false);
    assert.equal(opt42.hidden, false);
    assert.equal(opt43.hidden, false);
    assert.equal(opt4.hidden, true);
    assert.equal(sourceHintEl.hidden, false);
    assert.match(sourceHintEl.textContent, /Найдено 2/);
    assert.match(state.firewallMapSimSourceHint, /Найдено 2/);

    // #3: ArrowDown immediately after hint selects suggestion and Enter confirms it; Tab inside wrap keeps list open, outside closes it
    sourceInput.emit('keydown', { key: 'ArrowDown' });
    assert.equal(opt42.classes.has('is-active'), true);
    assert.equal(sourceInput.attrs['aria-activedescendant'], 'fmSourceOpt1');
    sourceWrap.emit('focusout', { relatedTarget: opt42 });
    assert.equal(sourceList.hidden, false);
    sourceWrap.emit('focusout', { relatedTarget: {} });
    assert.equal(sourceList.hidden, true);
    sourceInput.emit('keydown', { key: 'ArrowDown' });
    sourceInput.emit('keydown', { key: 'ArrowDown' });
    sourceInput.emit('keydown', { key: 'Enter' });
    await Promise.resolve();
    assert.equal(state.firewallMapSimSource, '192.168.50.43');
    assert.equal(requests.length, 3);
    assert.equal(requests[2].body.source, '192.168.50.43');

    // Preset button respects typed LAN IPv4 and validates unconfirmed text just like submit
    sourceInput.value = '192.168.50.130';
    sourceInput.emit('input');
    sourceWrap.emit('focusout', { relatedTarget: presetYoutube });
    presetYoutube.emit('click');
    await Promise.resolve();
    assert.equal(requests.length, 4);
    assert.equal(requests[3].body.target, 'youtube.com');
    assert.equal(requests[3].body.source, '192.168.50.130');

    // Preset button with ambiguous text holds submission and reopens list + focuses input
    sourceInput.value = 'honor';
    sourceInput.emit('input');
    sourceWrap.emit('focusout', { relatedTarget: presetYoutube });
    sourceInput.focused = false;
    presetYoutube.emit('click');
    await Promise.resolve();
    assert.equal(requests.length, 4);
    assert.equal(sourceInput.focused, true);
    assert.equal(sourceList.hidden, false);
    assert.equal(sourceHintEl.hidden, false);
  } finally {
    globalThis.document = prevDoc;
  }
});

test('regression fm #4-#7: AST rule badges, multi-target vmap protocols, ruopenray_b4_direct owner, and nested mask parentheses', () => {
  // #7: Nested bitwise expressions preserve parentheses
  const nestedExpr = {
    expr: [
      { match: { left: { '&': [{ '|': [{ meta: { key: 'mark' } }, 16] }, 32] }, op: '==', right: 32 } },
      { accept: null },
    ],
  };
  const nestedParsed = firewallMapRuleText(nestedExpr);
  assert.match(nestedParsed.conditions.join(' '), /\(Метка пакета \| 0x10\) & 0x20 == 32/);

  // #4, #5, #6: log "NFQUEUE audit"+accept != B4 DPI; jump redirect_check != Перехват;
  // vmap shows BOTH TCP and UDP target links; ruopenray_b4_direct is managed (not foreign)
  const state = fixture();
  state.firewallMap.chains = [
    chain('b4-pre', 'inet', 'ruopenray_b4_direct', 'prerouting', 'prerouting', -160, [
      {
        handle: '1',
        expr: [{ log: { prefix: 'NFQUEUE audit ' } }, { accept: null }],
        targets: [],
      },
      {
        handle: '2',
        expr: [{ jump: { target: 'redirect_check' } }],
        targets: [{ id: 'c-redir', name: 'redirect_check', kind: 'jump', exists: true }],
      },
      {
        handle: '3',
        expr: [{
          vmap: {
            key: { meta: { key: 'l4proto' } },
            data: {
              set: [
                ['tcp', { jump: { target: 'vmap_tcp' } }],
                ['udp', { jump: { target: 'vmap_udp' } }],
              ],
            },
          },
        }],
        targets: [
          { id: 'c-tcp', name: 'vmap_tcp', kind: 'jump', exists: true },
          { id: 'c-udp', name: 'vmap_udp', kind: 'jump', exists: true },
        ],
      },
    ]),
    chain('c-redir', 'inet', 'ruopenray_b4_direct', 'redirect_check'),
    chain('c-tcp', 'inet', 'ruopenray_b4_direct', 'vmap_tcp'),
    chain('c-udp', 'inet', 'ruopenray_b4_direct', 'vmap_udp'),
  ];

  const html = firewallMapPanel(state, escapeHtml);
  // #6: ruopenray_b4_direct is managed, never "Сторонняя таблица"
  assert.match(html, /fm-spot-owner is-managed[^>]*>RuOpenRay · B4/);
  assert.doesNotMatch(html, /Сторонняя таблица/);
  // #4: log("NFQUEUE audit") + accept -> Пропуск (NOT B4 DPI); jump("redirect_check") -> Переход (NOT Перехват)
  assert.doesNotMatch(html, /fm-spot-verdict is-b4[^>]*>B4 DPI/);
  assert.doesNotMatch(html, /fm-spot-verdict is-xray[^>]*>Перехват/);
  assert.match(html, /fm-spot-verdict is-allow[^>]*>Пропуск/);
  assert.match(html, /fm-spot-verdict is-jump[^>]*>Переход/);
  // #5: vmap displays BOTH TCP and UDP target buttons with protocol labels
  assert.match(html, /data-firewall-map-chain="c-tcp"[^>]*>TCP → vmap_tcp/);
  assert.match(html, /data-firewall-map-chain="c-udp"[^>]*>UDP → vmap_udp/);
});

test('regression fm: foreign queue shows NFQUEUE (not B4 DPI) and non-jump vmap uses verdict badge', () => {
  const state = fixture();
  state.firewallMap.chains = [
    chain('foreign-pre', 'inet', 'ids_table', 'prerouting', 'prerouting', -120, [
      {
        handle: '10',
        comment: 'b4 audit note',
        expr: [{ queue: { num: 23 } }],
        targets: [],
      },
      {
        handle: '11',
        expr: [{
          vmap: {
            key: { meta: { key: 'l4proto' } },
            data: {
              set: [
                ['tcp', { drop: null }],
                ['udp', { accept: null }],
              ],
            },
          },
        }],
        targets: [],
      },
      {
        handle: '12',
        expr: [{
          vmap: {
            key: { meta: { key: 'l4proto' } },
            data: {
              set: [
                ['tcp', { drop: null }],
                ['udp', { reject: null }],
              ],
            },
          },
        }],
        targets: [],
      },
    ]),
    chain('b4-post', 'inet', 'ruopenray_b4_direct', 'postrouting', 'postrouting', -150, [
      {
        handle: '20',
        expr: [{ queue: { num: 537 } }],
        targets: [],
      },
    ]),
  ];

  // Prerouting spotlight: foreign queue -> NFQUEUE (no B4 DPI), mixed vmap -> По карте решений (no Переход), drop vmap -> Сброс
  state.firewallMapHook = 'prerouting';
  const htmlPre = firewallMapPanel(state, escapeHtml);
  assert.match(htmlPre, /fm-spot-verdict is-nat[^>]*>NFQUEUE</);
  assert.doesNotMatch(htmlPre, /fm-spot-verdict is-b4[^>]*>B4 DPI</);
  assert.match(htmlPre, /Передача пакета в очередь NFQUEUE</);
  assert.doesNotMatch(htmlPre, /очередь B4 NFQUEUE/);
  assert.match(htmlPre, /fm-spot-verdict is-mark[^>]*>По карте решений</);
  assert.match(htmlPre, /fm-spot-verdict is-drop[^>]*>Сброс</);
  assert.doesNotMatch(htmlPre, /fm-spot-verdict is-jump[^>]*>Переход</);

  // Postrouting spotlight: confirmed ruopenray_b4_direct queue -> B4 DPI
  state.firewallMapHook = 'postrouting';
  const htmlPost = firewallMapPanel(state, escapeHtml);
  assert.match(htmlPost, /fm-spot-verdict is-b4[^>]*>B4 DPI</);
  assert.match(htmlPost, /Передача пакета в очередь B4 NFQUEUE для обхода DPI/);
});
