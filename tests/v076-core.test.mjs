import test from 'node:test';
import assert from 'node:assert/strict';
import { createConfigActions } from '../cmd/ruopenray-ui/web/config-actions.js';
import { noticeView } from '../cmd/ruopenray-ui/web/notice-view.js';
import { createDnsModel } from '../cmd/ruopenray-ui/web/dns-model.js';
import { isBlockOutbound, serviceOutboundLabel } from '../cmd/ruopenray-ui/web/outbound-tags.js';
import { createXrayConfigModel } from '../cmd/ruopenray-ui/web/xray-config-model.js';
import { routeMenuBounds } from '../cmd/ruopenray-ui/web/routing-bindings.js';

test('route picker fits the screen and opens up near the bottom', () => {
  for (const width of [320, 370, 1400]) {
    for (const top of [12, 300, 584]) {
      const box = routeMenuBounds({ top, bottom: top + 36, right: width - 5, width: 178 }, width, 640);
      assert.equal(box.upward, top === 584);
      assert.ok(box.left >= 8 && box.left + box.width <= width - 8);
      assert.equal(box.maxHeight, 260);
      assert.ok(box.maxHeight + box.offset <= 632);
    }
  }
});

test('native block recognized in labels and transports, conditional rules remain direct', () => {
  const block = { protocol: 'freedom', tag: 'deny', settings: { firewall: [{ action: 'block', delay: 0 }] } };
  const model = createXrayConfigModel({});
  assert.equal(isBlockOutbound(block), true);
  assert.equal(serviceOutboundLabel(block), 'Блокировка');
  assert.equal(model.outboundTransport(block), 'block');
  assert.equal(model.outboundAddress(block), 'блокировка');
  block.settings.firewall[0].port = 443;
  assert.equal(isBlockOutbound(block), false);
  assert.equal(model.outboundTransport(block), 'direct');
});

test('DNS explicit UDP modes retain path and port, validate input and version', () => {
  const state = { status: { core: { version: 'Xray 26.12.22' } } };
  const { normalizeDnsAddressInput: norm } = createDnsModel({state});
  for (const proto of ['udp', 'udp+local']) {
    assert.equal(norm(proto + '://1.1.1.1').config, proto + '://1.1.1.1:53');
    assert.equal(norm(proto + '://[::1]:1053').config, proto + '://[::1]:1053');
    assert.equal(norm(proto + '://[::1]').check, proto + '://[::1]:53');
    for (const host of ['', '::1', 'host:0', 'host:90000', 'user@host', 'host/path']) {
      assert.equal(norm(proto + '://' + host).unsupported, true, host);
    }
  }
  state.status.core.version = 'Xray 26.11.9';
  assert.equal(norm('udp+local://1.1.1.1').unsupported, true);
  assert.equal(norm('udp://1.1.1.1').unsupported, true);
  assert.deepEqual(norm('1.1.1.1').config, { address: '1.1.1.1', port: 53 });
});

test('config test offers a named fix in the draft only and rejects stale results', async () => {
  const state = { token:'a', status: { core: { version: 'Xray 26.12.22' } }, jsonDraft: '{"outbounds":[]}' };
  const actions = createConfigActions({
    state, render() {}, keepOperationVisible() {}, syncConfig(cfg) { state.jsonDraft = JSON.stringify(cfg); },
    request(path, opts) {
      if (path === '/api/config/analyze') return {};
      assert.equal(path, '/api/config/test');
      if (JSON.parse(opts.body).prepareMigration) {
        return {ok:true,config:{outbounds:[{tag:'fixed'}]}};
      }
      return {ok:true, coreChanges:[{tag:'Test user',index:0,message:'Multiplex'}]};
    }
  });
  await actions.testConfig();
  const view = () => noticeView(state, String);
  assert.match(view(), /Test user/);
  assert.match(view(), /fixCoreSettings/);
  state.privacyMode = true;
  assert.doesNotMatch(view(), /Test user/);
  assert.match(view(), /Выход №1/);
  state.jsonDraft = '{"outbounds":[{}]}';
  assert.doesNotMatch(view(), /fixCoreSettings/);
  await assert.rejects(actions.fixCoreSettings(), /Черновик/);
  await actions.testConfig();
  await actions.fixCoreSettings();
  assert.equal(JSON.parse(state.jsonDraft).outbounds[0].tag, 'fixed');
  assert.doesNotMatch(view(), /fixCoreSettings/);
});
