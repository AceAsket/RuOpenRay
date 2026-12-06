export function routeRuleConditionValue(rule, field) {
  if (field === 'port') {
    const value = String(rule?.port || '').trim();
    return value && value !== '0-65535' ? value : '';
  }
  const values = Array.isArray(rule?.[field])
    ? rule[field].map((item) => String(item || '').trim()).filter(Boolean)
    : (rule?.[field] ? [String(rule[field]).trim()].filter(Boolean) : []);
  return values;
}

export function splitMixedRouteRule(rule) {
  if (!rule) return [];
  const fields = ['domain', 'ip', 'source', 'inboundTag', 'port'];
  const populated = fields
    .map((field) => ({ field, value: routeRuleConditionValue(rule, field) }))
    .filter(({ value }) => Array.isArray(value) ? value.length > 0 : Boolean(value));
  if (populated.length <= 1) return [rule];
  const base = JSON.parse(JSON.stringify(rule));
  fields.forEach((field) => delete base[field]);
  return populated.map(({ field, value }) => ({
    ...JSON.parse(JSON.stringify(base)),
    [field]: Array.isArray(value) ? [...value] : value
  }));
}

export function expandRoutePresetRules(rules, preserveMixed = false) {
  const source = Array.isArray(rules) ? rules : [];
  if (preserveMixed) return source;
  return source.flatMap(splitMixedRouteRule);
}

export function routeRuleConditionSignature(rule) {
  const sorted = (values) => Array.isArray(values) ? [...values].map(String).sort() : [];
  const port = String(rule?.port || '').trim();
  const hasConditions = Boolean(
    sorted(rule?.domain).length ||
    sorted(rule?.ip).length ||
    sorted(rule?.source).length ||
    sorted(rule?.inboundTag).length ||
    rule?.network ||
    (port && port !== '0-65535')
  );
  return {
    network: String(rule?.network || ''),
    domain: sorted(rule?.domain),
    ip: sorted(rule?.ip),
    source: sorted(rule?.source),
    inboundTag: sorted(rule?.inboundTag),
    port: hasConditions ? port : ''
  };
}

const ignoredConditionKeys = new Set(['type', 'ruleTag', 'outboundTag', 'balancerTag']);

function compareCanonicalString(a, b) {
  return a < b ? -1 : a > b ? 1 : 0;
}

function normalizeConditionValue(value) {
  if (Array.isArray(value)) {
    if (value.length <= 1) return value.length ? [normalizeConditionValue(value[0])] : [];
    let allStrings = true;
    for (let i = 0; i < value.length; i += 1) {
      if (typeof value[i] !== 'string') {
        allStrings = false;
        break;
      }
    }
    if (allStrings) return [...value].sort(compareCanonicalString);
    return value
      .map((item) => {
        const norm = normalizeConditionValue(item);
        return { norm, key: typeof norm === 'string' ? norm : JSON.stringify(norm) };
      })
      .sort((a, b) => compareCanonicalString(a.key, b.key))
      .map((item) => item.norm);
  }
  if (value && typeof value === 'object') {
    const out = {};
    const keys = Object.keys(value).sort(compareCanonicalString);
    for (let i = 0; i < keys.length; i += 1) {
      const key = keys[i];
      out[key] = normalizeConditionValue(value[key]);
    }
    return out;
  }
  return value;
}

export function routeRuleConditionKey(rule) {
  const conditions = {};
  if (rule && typeof rule === 'object') {
    const keys = Object.keys(rule).sort(compareCanonicalString);
    for (let i = 0; i < keys.length; i += 1) {
      const key = keys[i];
      if (ignoredConditionKeys.has(key)) continue;
      const value = rule[key];
      if (value === '' || value == null || (Array.isArray(value) && value.length === 0)) continue;
      conditions[key] = normalizeConditionValue(value);
    }
  }
  // The type affects matching too; absent and field are equivalent.
  conditions.type = rule?.type || 'field';
  return JSON.stringify(conditions);
}

export function routePresetRuleMatches(rule, presetRule) {
  return routeRuleConditionKey(rule) === routeRuleConditionKey(presetRule);
}

export function routePresetRuleSetMatches(currentRules, presetRules) {
  if (!Array.isArray(currentRules) || currentRules.length !== presetRules.length) return false;
  const remaining = new Map();
  presetRules.forEach((rule) => {
    const key = routeRuleConditionKey(rule);
    remaining.set(key, (remaining.get(key) || 0) + 1);
  });
  for (const rule of currentRules) {
    const key = routeRuleConditionKey(rule);
    const count = remaining.get(key) || 0;
    if (count <= 0) return false;
    if (count === 1) remaining.delete(key);
    else remaining.set(key, count - 1);
  }
  return remaining.size === 0;
}
