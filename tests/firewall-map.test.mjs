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
