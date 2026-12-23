import test from 'node:test';
import assert from 'node:assert/strict';
import { createImportActions } from '../cmd/ruopenray-ui/web/import-actions.js';
import { bindImportControls } from '../cmd/ruopenray-ui/web/import-bindings.js';
import { createImportDialogView } from '../cmd/ruopenray-ui/web/import-dialog-view.js';

function setup() {
  const state = {
    importDialog: 'subscription', subscriptionAutoBalancer: true, subscriptionBalancerTag: '',
    subscriptionUrl: 'https://feed.example/private-token', subscriptionUserAgent: 'Happ/3.2.0',
    subscriptionSendHwid: true, serverMeta: {}, profiles: [], config: {outbounds: [], routing: {rules: []}}
  };
  const outbounds = ['Финляндия','Эстония','Швеция'].map((tag, i) => ({
    tag, protocol: 'vless', country: ['FI','EE','SE'][i], settings: { address: 'shared.example', port: 443, id: String(i) }
  }));
  const items = outbounds.map(({tag, protocol}) => ({tag, protocol, network: 'xhttp'}));
  const calls = [];
  const deps = {
    state, render() {}, refresh() {}, syncConfig(cfg) { state.config = cfg; },
    persistServerMeta() {}, isSystemOutbound: () => false,
    cloneOutboundWithTag: (node, tag) => ({...node, tag}),
    request: async (path, opts) => {
      calls.push([path, JSON.parse(opts.body)]);
      return path === '/api/import/preview' ? {outbounds, items} : {ok: true};
    }
  };
  const actions = createImportActions(deps);
  return {state, actions, calls, deps, items, outbounds};
}

test('Subscription selects a server from preview and keeps its index and device settings in the pool', async () => {
  const {actions, state, calls} = setup();
  assert.equal(actions.suggestedSubscriptionBalancerTag(), 'feed-example');
  state.subscriptionPools = [{tag: 'feed-example'}];
  await actions.previewSubscription();
  assert.equal(actions.suggestedSubscriptionBalancerTag(), 'feed-example-2');
  state.subscriptionInitialServer = 2;
  const dialog = createImportDialogView({state, escapeHtml: String, ...actions}).importDialog('subscription');
  assert.match(dialog, /id="subscriptionInitialServer"/);
  assert.match(dialog, /value="2" selected>3\. Швеция/);
  assert.match(dialog, /HWID роутера/);
  await actions.importSubscriptionToCurrent(false);
  const pool = calls.find(([path]) => path === '/api/subscriptions/pool')[1];
  assert.equal(pool.active, 2);
  assert.equal(pool.tag, 'feed-example-2');
  assert.equal(pool.sendHwid, true);
  assert.equal(pool.userAgent, 'Happ/3.2.0');
  assert.equal(state.config.outbounds[0].settings.id,'2');
  assert.deepEqual(state.config.routing.rules, []);
  assert.equal(state.subscriptionSendHwid, false);
});

test('URL changes revoke consent and a stale response cannot populate the next subscription', async () => {
  const {state, actions} = setup();
  const events = new Map();
  const original = globalThis.document;
  globalThis.document = {
    querySelectorAll: () => [], querySelector: id => ({addEventListener: (key, fn) => events.set(id, fn)})
  };
  try {
    bindImportControls({state, render() {}});
    const pending = actions.previewSubscription();
    events.get('#subscriptionUrl')({target: {value:'https://other.example/new'}});
    await pending;
    assert.equal(state.subscriptionSendHwid, false);
    assert.equal(state.subscriptionPreview, null);
  } finally { globalThis.document = original; }
});

test('Failed subscription checks cannot leave old outbounds ready for import', async () => {
  const {state, deps, actions} = setup();
  await actions.previewSubscription();
  const failing = createImportActions({...deps, request: async () => {throw new Error('HWID');}});
  await assert.rejects(failing.previewSubscription(), /HWID/);
  assert.equal(state.subscriptionPreview, null);
});
