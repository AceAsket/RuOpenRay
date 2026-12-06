import {
  routePresetRuleMatches,
  routePresetRuleSetMatches,
  routeRuleConditionKey
} from './routing-rule-helpers.js';

function presetEntriesWithRules(entries, rulesForKey, normalizeRule, titleForKey) {
  return entries
    .map(([key, preset]) => ({
      key,
      preset,
      title: titleForKey(key),
      rules: rulesForKey(key).map(normalizeRule)
    }))
    .filter((entry) => entry.rules.length > 0)
    .sort((left, right) => right.rules.length - left.rules.length);
}

export function routeRulePresetMatchesFor(rule, entries, rulesForKey, normalizeRule, titleForKey) {
  return entries
    .filter(([key]) => rulesForKey(key).some((presetRule) => routePresetRuleMatches(rule, normalizeRule(presetRule))))
    .map(([key]) => ({ key, title: titleForKey(key) }));
}

export function routePresetByTitleFor(title, entries, titleForKey) {
  const normalized = normalizePresetTitle(title);
  if (!normalized) return null;
  for (const [key] of entries) {
    const candidate = String(titleForKey(key) || '').trim();
    if (normalizePresetTitle(candidate) === normalized) return { key, title: candidate };
  }
  return null;
}

function normalizePresetTitle(value) {
  return String(value || '')
    .normalize('NFKC')
    .trim()
    .replace(/\s+/g, ' ')
    .toLocaleLowerCase('ru-RU');
}

export function createRoutePresetIndex(entries, rulesForKey, titleForKey) {
  const byKey = new Map();
  const byNormalizedTitle = new Map();
  const matchesByConditionKey = new Map();
  const sequenceCandidatesByKey = new Map();

  for (const [key, preset] of entries) {
    const title = String(titleForKey(key) || '').trim();
    const rules = rulesForKey(key) || [];
    const conditionKeys = rules.map(routeRuleConditionKey);
    const keyCounts = new Map();
    const uniqueConditionKeys = [];
    for (let i = 0; i < conditionKeys.length; i += 1) {
      const ck = conditionKeys[i];
      const prev = keyCounts.get(ck) || 0;
      if (prev === 0) uniqueConditionKeys.push(ck);
      keyCounts.set(ck, prev + 1);
    }
    const entry = {
      key,
      preset,
      title,
      rules,
      conditionKeys,
      uniqueConditionKeys,
      keySet: new Set(uniqueConditionKeys),
      keyCounts
    };
    byKey.set(key, entry);

    const normalizedTitle = normalizePresetTitle(title);
    if (normalizedTitle && !byNormalizedTitle.has(normalizedTitle)) {
      byNormalizedTitle.set(normalizedTitle, { key, title });
    }

    for (let i = 0; i < uniqueConditionKeys.length; i += 1) {
      const ck = uniqueConditionKeys[i];
      let list = matchesByConditionKey.get(ck);
      if (!list) {
        list = [];
        matchesByConditionKey.set(ck, list);
      }
      list.push({ key, title });
    }
  }

  const sequenceEntries = [...byKey.values()]
    .filter((entry) => entry.rules.length > 0)
    .sort((left, right) => right.rules.length - left.rules.length);

  for (let i = 0; i < sequenceEntries.length; i += 1) {
    const entry = sequenceEntries[i];
    for (let j = 0; j < entry.uniqueConditionKeys.length; j += 1) {
      const ck = entry.uniqueConditionKeys[j];
      let list = sequenceCandidatesByKey.get(ck);
      if (!list) {
        list = [];
        sequenceCandidatesByKey.set(ck, list);
      }
      list.push(entry);
    }
  }

  return {
    byKey,
    byNormalizedTitle,
    matchesByConditionKey,
    sequenceCandidatesByKey
  };
}

export function routeRulePresetMatchesIndexed(index, condKey) {
  return index?.matchesByConditionKey?.get(condKey) || [];
}

export function routePresetByTitleIndexed(index, title) {
  const normalized = normalizePresetTitle(title);
  if (!normalized) return null;
  return index?.byNormalizedTitle?.get(normalized) || null;
}

export function routePresetSequenceAtIndexed(index, rulesLength, ruleKeys, startIndex) {
  const firstKey = ruleKeys[startIndex];
  const candidates = index?.sequenceCandidatesByKey?.get(firstKey);
  if (!candidates) return null;
  for (let i = 0; i < candidates.length; i += 1) {
    const entry = candidates[i];
    const len = entry.rules.length;
    if (startIndex + len > rulesLength) continue;
    if (len === 1) {
      if (entry.keyCounts.get(firstKey) === 1) return entry;
      continue;
    }
    const seen = new Map();
    let ok = true;
    for (let offset = 0; offset < len; offset += 1) {
      const ck = ruleKeys[startIndex + offset];
      const expected = entry.keyCounts.get(ck) || 0;
      if (expected === 0) {
        ok = false;
        break;
      }
      const nextCount = (seen.get(ck) || 0) + 1;
      if (nextCount > expected) {
        ok = false;
        break;
      }
      seen.set(ck, nextCount);
    }
    if (ok) return entry;
  }
  return null;
}

export function routePresetInstallSummaryIndexed(index, key, currentKeys) {
  const entry = index?.byKey?.get(key);
  if (!entry) return { matched: 0, total: 0, installed: false, partial: false };
  const total = entry.uniqueConditionKeys.length;
  let matched = 0;
  for (let i = 0; i < total; i += 1) {
    if (currentKeys.has(entry.uniqueConditionKeys[i])) matched += 1;
  }
  return {
    matched,
    total,
    installed: Boolean(total && matched === total),
    partial: Boolean(matched && matched < total)
  };
}

export function routePresetSequenceAt(rules, startIndex, entries, rulesForKey, normalizeRule, titleForKey) {
  const candidates = presetEntriesWithRules(entries, rulesForKey, normalizeRule, titleForKey);
  for (const entry of candidates) {
    if (startIndex + entry.rules.length > rules.length) continue;
    const currentSlice = rules.slice(startIndex, startIndex + entry.rules.length);
    if (routePresetRuleSetMatches(currentSlice, entry.rules)) return entry;
  }
  return null;
}

export function routePresetInstallSummaryFor(key, currentRules, rulesForKey, normalizeRule) {
  const presetRules = rulesForKey(key).map(normalizeRule);
  const currentKeys = new Set(currentRules.map(routeRuleConditionKey));
  const presetKeys = [...new Set(presetRules.map(routeRuleConditionKey))];
  const matched = presetKeys.filter((presetKey) => currentKeys.has(presetKey)).length;
  return {
    matched,
    total: presetKeys.length,
    installed: Boolean(presetKeys.length && matched === presetKeys.length),
    partial: Boolean(matched && matched < presetKeys.length)
  };
}
