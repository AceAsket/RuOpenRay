import test from 'node:test';
import assert from 'node:assert/strict';
import { patchServerEditField as patch, serverEditFields, validateServerEndpoint } from '../cmd/ruopenray-ui/web/server-edit-model.js';
import { bindDiagnosticsControls } from '../cmd/ruopenray-ui/web/diagnostics-bindings.js';
import { bindDnsControls } from '../cmd/ruopenray-ui/web/dns-bindings.js';
import { anonymizeConfig, createConfigActions } from '../cmd/ruopenray-ui/web/config-actions.js';
import { createXrayDraftActions } from '../cmd/ruopenray-ui/web/xray-draft-actions.js';
import { createXrayConfigModel } from '../cmd/ruopenray-ui/web/xray-config-model.js';
import { clearSensitiveSessionState } from '../cmd/ruopenray-ui/web/settings-actions.js';
import { createServerActions } from '../cmd/ruopenray-ui/web/server-actions.js';
import { createApiClient } from '../cmd/ruopenray-ui/web/api-client.js';
import { createAmneziaActions } from '../cmd/ruopenray-ui/web/amnezia-actions.js';

test('protocol changes preserve endpoint and discard unrelated credentials in both schemas', () => {
  const endpoint = { address: 'example.org', port: 443 };
  for (const settings of [{ ...endpoint, id: 'old' }, { vnext: [{ ...endpoint, users: [{ id: 'old' }] }] }]) {
    const input = { protocol: 'vless', settings };
    const trojan = patch(patch(input, 'protocol', 'trojan'), 'password', 'new');
    const back = patch(patch(trojan, 'protocol', 'vless'), 'id', 'new-id');
    for (const outbound of [trojan, back]) {
      const fields = serverEditFields(outbound);
      assert.equal(fields.address, endpoint.address);
      assert.equal(fields.port, endpoint.port);
      assert.equal(validateServerEndpoint(outbound), '');
      assert.equal(Boolean(outbound.settings.address), Boolean(settings.address));
    }
    assert.equal(serverEditFields(trojan).password, 'new');
    assert.equal(serverEditFields(back).id, 'new-id');
    assert.equal(serverEditFields(input).id, 'old');
    assert.ok(!JSON.stringify(trojan).includes('old'));
    assert.equal(serverEditFields(back).password, '');
  }
});

test('server editor validates decimal ports and a single REALITY short ID on save', async () => {
  const out = { tag: 'test', protocol: 'vless', settings: { address: 'example.org', port: 443 }, streamSettings: { security: 'reality' } };
  const id = patch(out, 'shortId', 'aa,bb');
  assert.equal(typeof id.streamSettings.realitySettings.shortId, 'string');
  assert.match(validateServerEndpoint(id), /Short ID/);
  assert.equal(validateServerEndpoint(patch(out, 'shortId', 'aAbB00')), '');
  for (const port of ['', '0', '-1', '65536', '1e2', '1.1', '0x10']) {
    const state = { serverEditIndex: 0, serverEditJson: JSON.stringify(patch(out, 'port', port)) };
    await createServerActions({ state, render() {}, configOutbounds: () => [out] }).saveServerEdit();
    assert.match(state.serverEditError, /Порт/);
  }
  for (const port of ['1', '65535']) assert.equal(validateServerEndpoint(patch(out, 'port', port)), '');
});

test('anonymization removes both DNS host keys and values and credentials without mutating input', () => {
  const cfg = { dns: { hosts: { 'key-MARKER': ['value-MARKER'] } }, peers: [{ secretKey: 'secret-MARKER', endpoint: 'endpoint-MARKER' }] };
  const before = JSON.stringify(cfg);
  assert.doesNotMatch(JSON.stringify(anonymizeConfig(cfg)), /MARKER/);
  assert.equal(JSON.stringify(cfg), before);
});

test('core migration prepares proxy aliases just like draft validation', async () => {
  const original = JSON.stringify({ routing: { rules: [{ outboundTag: 'proxy', domain: ['example.org'] }] } });
  const state = { token: 'test', jsonDraft: original, coreMigration: { original, token: 'test', version: '' } };
  let saved;
  const actions = createConfigActions({ state, render() {}, activeProxyTag: () => 'vpn1',
    syncConfig(c) { saved = c; }, request: async (_, args) => ({ ok: true, config: JSON.parse(args.body).config }) });
  await actions.fixCoreSettings();
  assert.equal(saved.routing.rules[0].outboundTag, 'vpn1');
});

test('FakeDNS preserves root object and array, migrates legacy pool and removes string providers', () => {
  const pool = { ipPool: '198.18.0.0/16', poolSize: 2048 };
  for (const config of [{ fakedns: pool }, { fakedns: [pool] }, { dns: { fakeDNS: [pool] } }]) {
    const state = { config: { ...config, dns: { ...config.dns, servers: ['fakedns', '1.1.1.1'] } } };
    const model = createXrayConfigModel(state);
    const actions = createXrayDraftActions({ state, render() {}, advancedInbounds: () => [],
      currentSnifferSettings: () => ({}), syncConfig(c) { state.config = c; } });
    actions.setDnsModeDraft('fakedns');
    assert.deepEqual(state.config.fakedns, config.fakedns || [pool]);
    assert.equal(state.config.dns.fakeDNS, undefined);
    assert.equal(state.config.dns.servers.length, 2);
    assert.equal(model.currentDnsMode(), 'fakedns');
    actions.setDnsModeDraft('normal');
    assert.equal(state.config.fakedns, undefined);
    assert.deepEqual(state.config.dns.servers, ['1.1.1.1']);
    assert.equal(model.currentDnsMode(), 'normal');
  }
});

test('SNI map and setup DNS controls forward actual values', (t) => {
  const original = globalThis.document;
  t.after(() => { globalThis.document = original; });
  const handlers = {}, state = {};
  const field = (name) => ({ dataset: { sniMap: 'test-result' }, addEventListener(_type, fn) { handlers[name] = fn; } });
  globalThis.document = { querySelectorAll: (s) => s === '[data-sni-map]' ? [field('sni')] : [],
    querySelector: (s) => ['#setupLanDnsUpstream', '#setupRestartDnsmasq'].includes(s) ? field(s) : null };
  bindDiagnosticsControls({ state, focusSniResult(id) { state.focus = id; } });
  bindDnsControls({ state, render() {} });
  handlers.sni();
  handlers['#setupLanDnsUpstream']({ target: { value: '192.0.2.1' } });
  handlers['#setupRestartDnsmasq']({ target: { checked: false } });
  assert.equal(state.focus, 'test-result');
  assert.equal(state.setupLanDnsUpstream, '192.0.2.1');
  assert.equal(state.setupRestartDnsmasq, false);
});

test('session teardown aborts polling, erases editor data and ignores late success', async () => {
  const state = { serverEditJson: 'secret', subscriptionUrl: 'secret', amneziaConfigText: 'secret', warpPrivateKey: 'secret' };
  let finish, signal;
  const actions = createServerActions({ state, render() {}, request: (_, args) => new Promise(resolve => { signal = args.signal; finish = resolve; }) });
  const pending = actions.fallbackSubscriptionPool('example');
  clearSensitiveSessionState(state, actions.resetSubscriptionFallback);
  assert.ok(signal.aborted);
  finish({ ok: true, selected: { tag: 'secret' } });
  await pending;
  assert.equal(state.subscriptionFallbackTag, '');
  assert.doesNotMatch(JSON.stringify(state), /secret/);
});

test('late successful API response cannot populate the next session', async (t) => {
  const savedFetch = globalThis.fetch;
  t.after(() => { globalThis.fetch = savedFetch; });
  let token = 'first';
  globalThis.fetch = async () => new Response('sensitive');
  const pending = createApiClient({ getToken: () => token }).request('/config');
  token = 'second';
  await assert.rejects(pending, { name: 'AbortError' });
});

test('Amnezia policy cannot silently confirm a compatibility warning', async (t) => {
  const saved = globalThis.window;
  t.after(() => { globalThis.window = saved; });
  globalThis.window = { confirm: () => false };
  const calls = [];
  const actions = createAmneziaActions({ state: {}, render() {}, request: async (_, args) => {
    calls.push(args);
    return { needsConfirmation: true, error: 'compatibility' };
  } });
  await assert.rejects(actions.applyAmneziaPolicy(), /отменено/);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].body, undefined);
});
