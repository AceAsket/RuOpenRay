import test from 'node:test';
import assert from 'node:assert/strict';
import { createConfigActions } from '../cmd/ruopenray-ui/web/config-actions.js';
import { createConfigStateHelpers } from '../cmd/ruopenray-ui/web/config-state.js';
import { routePresetIconView } from '../cmd/ruopenray-ui/web/route-visuals.js';

test('catalog SVG images get a standalone XML namespace without changing their paths', () => {
  for (const xmlns of ['', ' xmlns="http://www.w3.org/2000/svg"']) {
    const svg = `<svg${xmlns} viewBox="0 0 24 24"><path fill="currentColor" d="M0 0h4v4z"/></svg>`;
    const markup = routePresetIconView(String, 'custom:catalog', { icon: { type: 'svg', svg, foreground: '#ffffff' } });
    const encoded = markup.match(/src="data:image\/svg\+xml;charset=utf-8,([^"]+)"/)[1];
    const image = decodeURIComponent(encoded);
    assert.equal((image.match(/xmlns=/g) || []).length, 1);
    assert.match(image, /xmlns="http:\/\/www.w3.org\/2000\/svg"/);
    assert.match(image, /d="M0 0h4v4z"/);
    assert.match(image, /fill="#ffffff"/);
  }
});

const noop = () => {};
test('imported SVG renders in an isolated image rather than active document markup',()=>{
 const svg='<svg><a href="java&#x73;cript:void(0)"><text>link</text></a></svg>';
 const markup=routePresetIconView(String,'custom:a',{icon:{type:'svg',svg}});
 assert.match(markup,/<img src="data:image\/svg\+xml/);assert.ok(!markup.includes('<a '));assert.ok(!markup.includes('<svg>'));
});
test('failed apply preserves draft and reports activation/rollback failure', async () => {
 const draft=JSON.stringify({outbounds:[{tag:'direct',protocol:'freedom'}]});
 const state={jsonDraft:draft,appliedConfigText:'old',serverDraftExists:true};
 let refreshed=false;
 const actions=createConfigActions({state,request:async()=>({ok:false,restart:{ok:false,stderr:'restart failed',rollback:{ok:false}}}),render:noop,refresh:async()=>{refreshed=true},keepOperationVisible:async()=>{},activeProxyTag:()=>''});
 await assert.rejects(()=>actions.applyConfig(),/restart failed/);
 assert.equal(state.jsonDraft,draft);assert.equal(state.appliedConfigText,'old');assert.equal(state.serverDraftExists,true);
 assert.equal(state.configApplying,false);assert.match(state.message,/restart failed/);assert.equal(refreshed,false);
});

test('applying a prepared draft identifies the saved revision it is replacing without authorizing a newer draft deletion', async () => {
  const config = { outbounds: [{ tag: 'selected-proxy', protocol: 'vless' }] };
  const state = { jsonDraft: JSON.stringify(config), serverDraftRevision: 'known-draft-B', activeConfigRevision: 'active-A' };
  let payload;
  const actions = createConfigActions({
    state,
    render: () => { state.serverDraftRevision = 'newer-draft-C'; },
    request: async (_path, options) => { payload = JSON.parse(options.body); return { ok: true, draft: { exists: true, revision: 'newer-draft-C', preserved: true } }; },
    refresh: async () => {}, keepOperationVisible: async () => {}, activeProxyTag: () => 'selected-proxy',
  });
  await actions.applyConfig();
  assert.deepEqual(payload.config, config);
  assert.equal(payload.expectedConfigRevision, 'active-A');
  assert.equal(payload.expectedDraftRevision, 'known-draft-B');
  assert.equal(state.serverDraftExists, true);
  assert.equal(state.serverDraftRevision, 'newer-draft-C');
});
test('API or JSON errors during config test release busy state without losing edits',async()=>{
 for (const jsonDraft of ['{', '{}']) {
  const state={jsonDraft};
  const actions=createConfigActions({state,request:async()=>{throw new Error('API offline')},render:noop,keepOperationVisible:async()=>{},activeProxyTag:()=>''});
  await actions.testConfig();
  assert.equal(state.configTesting,false);assert.equal(state.jsonDraft,jsonDraft);assert.match(state.message,/не завершена/);
 }
});
test('background snapshot preserves local config and flags a changed server draft',()=>{
 const local={remark:'local edit'},state={config:local,jsonDraft:JSON.stringify(local),appliedConfigText:'old',serverDraftRevision:'old-revision',activeConfigRevision:'old-active'};
 const {syncConfig}=createConfigStateHelpers(state);
 syncConfig({remark:'another client'},{fromServer:true,activeConfig:{remark:'active'},serverDraft:{exists:true,revision:'new-revision',activeRevision:'active-revision'}});
 assert.equal(state.config,local);assert.equal(state.serverDraftRevision,'old-revision');assert.equal(state.serverDraftConflict,true);
 assert.equal(state.activeConfigRevision,'old-active');assert.equal(state.activeConfigConflict,true);
});

test('successful apply updates activeConfigRevision immediately and omits empty expectedConfigRevision', async () => {
  const config = { outbounds: [{ tag: 'direct', protocol: 'freedom' }] };
  const state = { jsonDraft: JSON.stringify(config), serverDraftRevision: '', activeConfigRevision: '', activeConfigConflict: true };
  const bodies = [];
  const actions = createConfigActions({
    state,
    render: noop,
    request: async (_path, options) => {
      bodies.push(JSON.parse(options.body));
      return { ok: true, draft: { exists: false, revision: '', activeRevision: 'rev-after-apply' } };
    },
    refresh: async () => {},
    keepOperationVisible: async () => {},
    activeProxyTag: () => '',
  });
  await actions.applyConfig({ refreshAfter: false });
  assert.equal('expectedConfigRevision' in bodies[0], false);
  assert.equal(state.activeConfigRevision, 'rev-after-apply');
  assert.equal(state.activeConfigConflict, false);

  await actions.applyConfig({ refreshAfter: false });
  assert.equal(bodies[1].expectedConfigRevision, 'rev-after-apply');
});

test('409 version conflict sets clear conflict title and activeConfigConflict flag', async () => {
  const config = { outbounds: [{ tag: 'direct', protocol: 'freedom' }] };
  const state = { jsonDraft: JSON.stringify(config), activeConfigRevision: 'stale-rev' };
  const actions = createConfigActions({
    state,
    render: noop,
    request: async () => {
      const err = new Error('HTTP 409');
      err.status = 409;
      err.payload = { ok: false, conflict: true, error: 'Активная конфигурация изменилась. Загрузите изменения перед применением; ваш черновик сохранён.' };
      throw err;
    },
    refresh: async () => {},
    keepOperationVisible: async () => {},
    activeProxyTag: () => '',
  });
  await assert.rejects(() => actions.applyConfig({ refreshAfter: false }));
  assert.equal(state.activeConfigConflict, true);
  assert.equal(state.messageDetails?.title, 'Конфликт версий конфигурации');
});
