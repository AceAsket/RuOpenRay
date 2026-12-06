export const firewallMapHooks = [
  ['prerouting', 'Входящий пакет'], ['input', 'На роутер'], ['forward', 'Через роутер'],
  ['output', 'От роутера'], ['postrouting', 'Перед выходом']
];
export const firewallMapScenarios = {
  forward: { label: 'LAN → Интернет', hooks: ['prerouting', 'forward', 'postrouting'] },
  input: { label: 'LAN → роутер', hooks: ['prerouting', 'input'] },
  output: { label: 'Роутер → Интернет', hooks: ['output', 'postrouting'] }
};

export function firewallMapChains(snapshot, family = 'ip') {
  const chains = Array.isArray(snapshot?.chains) ? snapshot.chains : [];
  return chains.filter((chain) => family === 'all' || chain.family === 'inet' || chain.family === family);
}

export function firewallMapBases(chains, hook) {
  return chains.filter((chain) => chain.hook === hook).sort((a, b) => {
    const priority = (c) => typeof c.priority === 'number' && Number.isFinite(c.priority) ? c.priority : Infinity;
    return priority(a) - priority(b) || `${a.family}/${a.table}/${a.name}`.localeCompare(`${b.family}/${b.table}/${b.name}`);
  });
}

export function firewallMapSelection(state) {
  const family = ['ip', 'ip6', 'all'].includes(state.firewallMapFamily) ? state.firewallMapFamily : 'ip';
  const hook = firewallMapHooks.some(([key]) => key === state.firewallMapHook) ? state.firewallMapHook : 'prerouting';
  const chains = firewallMapChains(state.firewallMap, family);
  const bases = firewallMapBases(chains, hook);
  const selected = chains.find((chain) => chain.id === state.firewallMapChain)
    || bases.find((chain) => chain.table === 'ruopenray')
    || bases.find((chain) => Array.isArray(chain.rules) && chain.rules.length > 0)
    || bases[0]
    || chains[0];
  const scenario = firewallMapScenarios[state.firewallMapScenario] || firewallMapScenarios.forward;
  return { family, hook, chains, bases, selected, scenario };
}

const fieldLabels = {
  iifname: 'Входящий интерфейс', oifname: 'Исходящий интерфейс', l4proto: 'Протокол', nfproto: 'Семейство',
  mark: 'Метка пакета', skuid: 'UID процесса', iif: 'Входящий интерфейс', oif: 'Исходящий интерфейс'
};
const payloadLabels = { saddr: 'Адрес источника', daddr: 'Адрес назначения', sport: 'Порт источника', dport: 'Порт назначения' };
const short = (text, max = 320) => text.length > max ? `${text.slice(0, max)}…` : text;

const nfprotoLabels = { 2: 'IPv4', 10: 'IPv6', 7: 'Bridge', 3: 'ARP' };
const l4protoLabels = { 1: 'ICMP', 6: 'TCP', 17: 'UDP', 58: 'ICMPv6', tcp: 'TCP', udp: 'UDP', icmp: 'ICMP', icmpv6: 'ICMPv6' };
const bitwiseOps = ['&', '|', '^', '<<', '>>'];

function isBitwiseExpr(node) {
  return Boolean(
    node && typeof node === 'object' && !Array.isArray(node) &&
    bitwiseOps.some((op) => Array.isArray(node[op]) && node[op].length === 2)
  );
}

function formatMaskOperand(val, depth) {
  if (typeof val === 'number' && Number.isInteger(val) && val >= 16) {
    return `0x${val.toString(16)}`;
  }
  const text = firewallMapValue(val, depth);
  return isBitwiseExpr(val) ? `(${text})` : text;
}

export function firewallMapValue(value, depth = 0) {
  if (depth > 8) return '…';
  if (value === null || value === undefined) return '—';
  if (typeof value !== 'object') return String(value);
  const nested = (item) => firewallMapValue(item, depth + 1);
  if (Array.isArray(value)) return short(value.slice(0, 6).map(nested).join(', ') + (value.length > 6 ? ` · ещё ${value.length - 6}` : ''));
  if (value.meta && typeof value.meta === 'object' && value.meta.key) return fieldLabels[value.meta.key] || `meta ${value.meta.key}`;
  if (value.payload && typeof value.payload === 'object' && value.payload.field) return payloadLabels[value.payload.field] || `${value.payload.protocol}.${value.payload.field}`;
  if (value.ct && typeof value.ct === 'object' && value.ct.key) return value.ct.key === 'state' ? 'Состояние соединения' : value.ct.key === 'mark' ? 'Метка соединения' : `ct ${value.ct.key}`;
  if (value.prefix && typeof value.prefix === 'object' && value.prefix.addr !== undefined) return `${value.prefix.addr}/${value.prefix.len}`;
  if (Array.isArray(value.range)) return value.range.map(nested).join('–');
  if (value.set) return `{ ${nested(value.set)} }`;
  if (Array.isArray(value.concat)) return value.concat.map(nested).join(' · ');
  for (const op of bitwiseOps) {
    if (Array.isArray(value[op]) && value[op].length === 2) {
      const lhsRaw = value[op][0];
      const rhsRaw = value[op][1];
      const lhsText = isBitwiseExpr(lhsRaw) ? `(${nested(lhsRaw)})` : nested(lhsRaw);
      const rhsText = formatMaskOperand(rhsRaw, depth + 1);
      return `${lhsText} ${op} ${rhsText}`;
    }
  }
  return short(JSON.stringify(value));
}

function formatMatchRight(left, right) {
  const metaKey = left && typeof left === 'object' ? left.meta?.key : '';
  const payloadField = left && typeof left === 'object' ? left.payload?.field : '';
  if (metaKey === 'nfproto' && typeof right === 'number' && nfprotoLabels[right]) {
    return nfprotoLabels[right];
  }
  if ((metaKey === 'l4proto' || payloadField === 'protocol') && (typeof right === 'number' || typeof right === 'string')) {
    const key = typeof right === 'string' ? right.toLowerCase() : right;
    if (l4protoLabels[key]) return l4protoLabels[key];
  }
  return firewallMapValue(right);
}

export function firewallMapRuleEffects(rule) {
  const effects = {
    hasTproxy: false,
    hasRedirect: false,
    hasQueue: false,
    hasDrop: false,
    hasReject: false,
    hasNat: false,
    hasMasquerade: false,
    hasJump: false,
    hasReturn: false,
    hasAccept: false,
    hasMangle: false,
    hasLog: false,
    hasVmap: false,
    vmapOutcome: '', // 'jump' | 'drop' | 'accept' | 'return' | 'mixed' | ''
  };
  const vmapKinds = new Set();
  for (const expr of Array.isArray(rule?.expr) ? rule.expr : []) {
    if (!expr || typeof expr !== 'object') continue;
    if (Object.hasOwn(expr, 'tproxy')) effects.hasTproxy = true;
    if (Object.hasOwn(expr, 'redirect')) effects.hasRedirect = true;
    if (Object.hasOwn(expr, 'queue')) effects.hasQueue = true;
    if (Object.hasOwn(expr, 'drop')) effects.hasDrop = true;
    if (Object.hasOwn(expr, 'reject')) effects.hasReject = true;
    if (Object.hasOwn(expr, 'masquerade')) { effects.hasNat = true; effects.hasMasquerade = true; }
    if (Object.hasOwn(expr, 'dnat') || Object.hasOwn(expr, 'snat')) effects.hasNat = true;
    if (Object.hasOwn(expr, 'jump') || Object.hasOwn(expr, 'goto')) effects.hasJump = true;
    if (Object.hasOwn(expr, 'return')) effects.hasReturn = true;
    if (Object.hasOwn(expr, 'accept')) effects.hasAccept = true;
    if (Object.hasOwn(expr, 'mangle')) effects.hasMangle = true;
    if (Object.hasOwn(expr, 'log')) effects.hasLog = true;
    if (Object.hasOwn(expr, 'vmap')) {
      effects.hasVmap = true;
      const entries = Array.isArray(expr.vmap?.data?.set) ? expr.vmap.data.set : [];
      for (const pair of entries) {
        if (!Array.isArray(pair) || pair.length < 2) continue;
        const verdict = pair[1];
        if (!verdict || typeof verdict !== 'object') continue;
        if (Object.hasOwn(verdict, 'jump') || Object.hasOwn(verdict, 'goto')) {
          vmapKinds.add('jump');
        } else if (Object.hasOwn(verdict, 'drop') || Object.hasOwn(verdict, 'reject')) {
          vmapKinds.add('drop');
        } else if (Object.hasOwn(verdict, 'accept')) {
          vmapKinds.add('accept');
        } else if (Object.hasOwn(verdict, 'return')) {
          vmapKinds.add('return');
        } else {
          vmapKinds.add('other');
        }
      }
    }
  }
  if (effects.hasVmap) {
    if (vmapKinds.size === 1) {
      const [only] = [...vmapKinds];
      effects.vmapOutcome = only === 'other' ? 'mixed' : only;
      if (only === 'jump') effects.hasJump = true;
    } else {
      effects.vmapOutcome = 'mixed';
    }
  }
  return effects;
}

export function firewallMapVmapTargetLabels(rule) {
  const labels = new Map();
  for (const expr of Array.isArray(rule?.expr) ? rule.expr : []) {
    const vmap = expr && typeof expr === 'object' ? expr.vmap : null;
    const entries = Array.isArray(vmap?.data?.set) ? vmap.data.set : [];
    for (const pair of entries) {
      if (!Array.isArray(pair) || pair.length < 2) continue;
      const [matchKey, verdict] = pair;
      if (!verdict || typeof verdict !== 'object') continue;
      const targetName = String(verdict.jump?.target || verdict.goto?.target || '').trim();
      if (!targetName) continue;
      const keyLabel = formatMatchRight(vmap.key, matchKey);
      const prev = labels.get(targetName) || [];
      if (keyLabel && !prev.includes(keyLabel)) {
        prev.push(keyLabel);
        labels.set(targetName, prev);
      }
    }
  }
  return labels;
}

export function firewallMapRuleText(rule) {
  const conditions = [], actions = [];
  for (const expression of Array.isArray(rule.expr) ? rule.expr : []) {
    if (!expression || typeof expression !== 'object') continue;
    for (const [kind, value] of Object.entries(expression)) {
      if (kind === 'counter') continue;
      if (kind === 'match') {
        conditions.push(`${firewallMapValue(value?.left)} ${value?.op || '='} ${formatMatchRight(value?.left, value?.right)}`);
      } else if (kind === 'accept') actions.push('Разрешить');
      else if (kind === 'drop') actions.push('Отбросить');
      else if (kind === 'reject') actions.push('Отклонить');
      else if (kind === 'return') actions.push('Вернуться');
      else if (kind === 'jump' || kind === 'goto') actions.push(`${kind} → ${value?.target || '—'}`);
      else if (kind === 'tproxy') actions.push(`TPROXY → ${value?.addr || 'локально'}${value?.port !== undefined ? `:${value.port}` : ''}`);
      else if (kind === 'redirect') actions.push(`REDIRECT${value?.port !== undefined ? ` → :${value.port}` : ''}`);
      else if (kind === 'mangle') actions.push(`${firewallMapValue(value?.key)} ← ${firewallMapValue(value?.value)}`);
      else if (kind === 'log') actions.push(`Записать в журнал${value?.prefix ? ` · ${value.prefix}` : ''}`);
      else if (kind === 'vmap') actions.push(`VMAP · ${firewallMapValue(value?.key)}`);
      else if (['dnat', 'snat', 'masquerade', 'queue', 'notrack', 'flow'].includes(kind)) actions.push(`${kind.toUpperCase()}${value === null ? '' : ` · ${firewallMapValue(value)}`}`);
      else conditions.push(`${kind}: ${firewallMapValue(value)}`);
    }
  }
  return { conditions, actions };
}

export function firewallMapCounter(value) {
  if (value === undefined || value === null || value === '') return '—';
  try { return BigInt(value).toLocaleString('ru-RU'); } catch { return String(value); }
}
