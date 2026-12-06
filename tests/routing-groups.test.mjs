import assert from 'node:assert/strict';
import test from 'node:test';

import {
  createRoutePresetIndex,
  routePresetByTitleFor,
  routePresetByTitleIndexed,
  routePresetInstallSummaryFor,
  routePresetInstallSummaryIndexed,
  routePresetSequenceAt,
  routePresetSequenceAtIndexed,
  routeRulePresetMatchesFor,
  routeRulePresetMatchesIndexed
} from '../cmd/ruopenray-ui/web/routing-groups.js';
import { routeRuleConditionKey } from '../cmd/ruopenray-ui/web/routing-rule-helpers.js';
import { bindActionControls } from '../cmd/ruopenray-ui/web/action-bindings.js';

const presets = new Map([
  ['telegram', {
    title: 'Telegram',
    rules: [
      { domain: ['domain:t.me'], outboundTag: 'proxy' },
      { ip: ['149.154.160.0/20'], network: 'udp', outboundTag: 'proxy' }
    ]
  }],
  ['direct-local', {
    title: 'Local direct',
    rules: [
      { ip: ['geoip:private'], outboundTag: 'direct' }
    ]
  }]
]);

const entries = () => [...presets.entries()];
const rulesForKey = (key) => presets.get(key)?.rules || [];
const titleForKey = (key) => presets.get(key)?.title || key;
const normalizeProxy = (rule) => ({
  ...rule,
  outboundTag: rule.outboundTag === 'proxy' ? 'server-de' : rule.outboundTag
});

test('route preset sequence stays grouped after proxy alias resolves to a server tag', () => {
  const currentRules = [
    { domain: ['domain:t.me'], outboundTag: 'server-de' },
    { ip: ['149.154.160.0/20'], network: 'udp', outboundTag: 'server-de' },
    { domain: ['domain:example.com'], outboundTag: 'direct' }
  ];

  const sequence = routePresetSequenceAt(currentRules, 0, entries(), rulesForKey, normalizeProxy, titleForKey);

  assert.equal(sequence?.key, 'telegram');
  assert.equal(sequence?.rules.length, 2);
});

test('route preset sequence does not match partial groups', () => {
  const currentRules = [
    { domain: ['domain:t.me'], outboundTag: 'server-de' }
  ];

  const sequence = routePresetSequenceAt(currentRules, 0, entries(), rulesForKey, normalizeProxy, titleForKey);

  assert.equal(sequence, null);
});

test('single rule preset match uses conditions, not current outbound target', () => {
  const matches = routeRulePresetMatchesFor(
    { domain: ['domain:t.me'], outboundTag: 'server-nl' },
    entries(),
    rulesForKey,
    normalizeProxy,
    titleForKey
  );

  assert.deepEqual(matches, [{ key: 'telegram', title: 'Telegram' }]);
});

test('saved scenario title restores its icon association after rules change', () => {
  const match = routePresetByTitleFor('  TELEGRAM  ', entries(), titleForKey);

  assert.deepEqual(match, { key: 'telegram', title: 'Telegram' });
  assert.equal(routePresetByTitleFor('My unrelated rule', entries(), titleForKey), null);
});

test('install summary counts already installed preset rules by condition', () => {
  const currentRules = [
    { domain: ['domain:t.me'], outboundTag: 'server-de' },
    { ip: ['149.154.160.0/20'], network: 'udp', outboundTag: 'server-de' }
  ];

  const summary = routePresetInstallSummaryFor('telegram', currentRules, rulesForKey, normalizeProxy);

  assert.equal(summary.total, 2);
  assert.equal(summary.matched, 2);
  assert.equal(summary.installed, true);
});

test('indexed preset helpers match unindexed semantics and stay fast at scale (30 presets x 300 rules + 100 active rules)', () => {
  const index = createRoutePresetIndex(entries(), rulesForKey, titleForKey);
  const currentRules = [
    { domain: ['domain:t.me'], outboundTag: 'server-de' },
    { ip: ['149.154.160.0/20'], network: 'udp', outboundTag: 'server-de' },
    { domain: ['domain:example.com'], outboundTag: 'direct' }
  ];
  const keys = currentRules.map(routeRuleConditionKey);
  const keySet = new Set(keys);

  assert.equal(routePresetSequenceAtIndexed(index, currentRules.length, keys, 0)?.key, 'telegram');
  assert.equal(routePresetSequenceAtIndexed(index, 1, keys.slice(0, 1), 0), null);
  assert.deepEqual(routeRulePresetMatchesIndexed(index, keys[0]), [{ key: 'telegram', title: 'Telegram' }]);
  assert.deepEqual(routePresetByTitleIndexed(index, '  TELEGRAM  '), { key: 'telegram', title: 'Telegram' });
  assert.equal(routePresetByTitleIndexed(index, 'Unknown'), null);
  assert.deepEqual(routePresetInstallSummaryIndexed(index, 'telegram', keySet), {
    matched: 2,
    total: 2,
    installed: true,
    partial: false
  });

  // Scale benchmark: 30 presets x 10 rules x 20 domains = 300 preset rules, 100 active rules
  const largePresets = new Map();
  for (let p = 0; p < 30; p += 1) {
    const pRules = [];
    for (let r = 0; r < 10; r += 1) {
      const domains = Array.from({ length: 20 }, (_, d) => `domain:p${p}-r${r}-d${d}.example.com`);
      pRules.push({ domain: domains, outboundTag: 'proxy' });
    }
    largePresets.set(`preset-${p}`, { title: `Preset ${p}`, rules: pRules });
  }
  const activeRules = Array.from({ length: 100 }, (_, i) => ({
    domain: Array.from({ length: 15 }, (_, d) => `domain:custom-${i}-d${d}.example.org`),
    outboundTag: 'proxy'
  }));
  const largeEntries = [...largePresets.entries()];
  const largeRulesForKey = (k) => largePresets.get(k)?.rules || [];
  const largeTitleForKey = (k) => largePresets.get(k)?.title || k;

  const startedAt = performance.now();
  const largeIndex = createRoutePresetIndex(largeEntries, largeRulesForKey, largeTitleForKey);
  const activeKeys = activeRules.map(routeRuleConditionKey);
  const activeKeySet = new Set(activeKeys);
  for (let i = 0; i < activeRules.length; i += 1) {
    routePresetSequenceAtIndexed(largeIndex, activeRules.length, activeKeys, i);
    routeRulePresetMatchesIndexed(largeIndex, activeKeys[i]);
  }
  for (const [key] of largeEntries) {
    routePresetInstallSummaryIndexed(largeIndex, key, activeKeySet);
  }
  const elapsedMs = performance.now() - startedAt;
  assert.ok(elapsedMs < 1000, `Expected indexed preset pass < 1000ms, got ${elapsedMs.toFixed(1)}ms`);
});

test('local draft actions (addRoute, saveRouteEdit, applyRoutePresets) skip busy triple-render while network actions keep busy state', async () => {
  const makeButton = (action) => {
    let onClick = null;
    return {
      dataset: { action },
      classList: { contains: () => false },
      textContent: action,
      addEventListener: (_ev, fn) => { onClick = fn; },
      click: () => onClick({ target: null }),
    };
  };
  const addBtn = makeButton('addRoute');
  const saveBtn = makeButton('saveRouteEdit');
  const applyBtn = makeButton('apply');
  const state = { busyAction: '', busyLabel: '', message: '' };
  let renderCount = 0;
  let applySawBusy = false;

  bindActionControls({
    state,
    render: () => { renderCount += 1; },
    buttons: [addBtn, saveBtn, applyBtn],
    handlers: {
      addRoute: () => {
        assert.equal(state.busyAction, '');
        renderCount += 1;
      },
      saveRouteEdit: () => {
        assert.equal(state.busyAction, '');
        renderCount += 1;
      },
      apply: async () => {
        applySawBusy = state.busyAction === 'apply';
      },
    },
  });

  await addBtn.click();
  assert.equal(renderCount, 1);

  await saveBtn.click();
  assert.equal(renderCount, 2);

  renderCount = 0;
  await applyBtn.click();
  assert.equal(applySawBusy, true);
  assert.equal(state.busyAction, '');
  assert.equal(renderCount, 2); // beginBusy + endBusy
});
