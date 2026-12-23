import test from 'node:test';
import assert from 'node:assert/strict';
import { serverEditFields, patchServerEditField } from '../cmd/ruopenray-ui/web/server-edit-model.js';
import { createXrayConfigModel } from '../cmd/ruopenray-ui/web/xray-config-model.js';

for (const protocol of ['vless', 'vmess', 'trojan', 'shadowsocks']) {
  test(`flat ${protocol} editing preserves settings and credentials`, () => {
    const uuid = ['vless', 'vmess'].includes(protocol);
    const credential = uuid ? 'id' : 'password';
    const settings = { address: 'vpn.example.org', port: 443, [credential]: 'old', level: 2, email: 'vpn' };
    if (protocol === 'vless') Object.assign(settings, { encryption: 'none', flow: 'xtls-rprx-vision' });
    const outbound = { protocol, settings, streamSettings: { network: 'tcp', security: 'tls' } };
    const fields = serverEditFields(outbound);
    assert.equal(fields[credential], 'old');
    assert.equal(fields.flow, settings.flow || '');
    assert.equal(createXrayConfigModel({}).outboundAddress(outbound), 'vpn.example.org:443');
    const changed = patchServerEditField(patchServerEditField(outbound, credential, 'new'), 'port', '8443');
    assert.deepEqual(changed.settings, { ...settings, [credential]: 'new', port: 8443 });
    assert.equal(settings[credential], 'old');
    assert.deepEqual(changed.streamSettings, outbound.streamSettings);
  });
}

for (const protocol of ['http', 'socks']) {
  test(`${protocol} editor keeps the correct account and endpoint schema`, () => {
    const account = { user: 'alice', pass: ' secret ' };
    for (const flat of [true, false]) {
      const endpoint = { address: 'vpn.example.org', port: 1080 };
      const settings = flat ? { ...endpoint, ...account } : { servers: [{ ...endpoint, users: [account] }] };
      const input = { protocol, settings };
      assert.equal(serverEditFields(input).pass, account.pass);
      const next = patchServerEditField(patchServerEditField(input, 'address', 'new.example.org'), 'pass', ' changed ');
      assert.equal(serverEditFields(next).user, 'alice');
      assert.equal(serverEditFields(next).pass, ' changed ');
      assert.equal(next.settings.vnext, undefined);
      assert.equal(Boolean(next.settings.servers), !flat);
      assert.equal(createXrayConfigModel({}).outboundAddress(next), 'new.example.org:1080');
    }
  });
}

test('nested VLESS keeps the original schema on older cores', () => {
  const outbound = { protocol: 'vless', settings: { vnext: [{ address: 'vpn.example.org', port: 443, users: [{ id: 'old' }] }] } };
  const changed = patchServerEditField(outbound, 'id', 'new');
  assert.equal(changed.settings.vnext[0].users[0].id, 'new');
  assert.equal(changed.settings.id, undefined);
});
