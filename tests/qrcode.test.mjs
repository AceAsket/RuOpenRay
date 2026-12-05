import test from 'node:test';
import assert from 'node:assert/strict';

import { encodeQRMatrix, renderQRSvg } from '../cmd/ruopenray-ui/web/qrcode.js';

test('encodeQRMatrix produces valid ISO 18004 finder patterns and dark module', () => {
  const qr = encodeQRMatrix('vless://11111111-2222-4333-8444-555555555555@203.0.113.10:18443?encryption=none&flow=xtls-rprx-vision&security=reality&sni=www.microsoft.com&fp=chrome&pbk=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA&sid=a1b2c3d4#RuOpenRay');
  assert.ok(qr, 'VLESS URI encodes cleanly');
  assert.equal(qr.size, qr.version * 4 + 17);
  // Check top-left finder center 3x3 dark block + outer ring
  assert.equal(qr.modules[0][0], 1);
  assert.equal(qr.modules[1][1], 0);
  assert.equal(qr.modules[3][3], 1);
  // Check dark module at (8, size - 8)
  assert.equal(qr.modules[qr.size - 8][8], 1);
});

test('renderQRSvg handles full AmneziaWG 3+ client.conf with S1..S4, H1..H4 ranges, and I1..I5 CPS junk', () => {
  const syntheticKey = 'A'.repeat(43) + '=';
  const syntheticPeer = 'B'.repeat(43) + '=';
  const awgConf = [
    '[Interface]',
    `PrivateKey = ${syntheticKey}`,
    'Address = 10.77.77.2/32',
    'DNS = 10.77.77.1',
    'MTU = 1380',
    'Jc = 4',
    'Jmin = 40',
    'Jmax = 70',
    'S1 = 22',
    'S2 = 34',
    'S3 = 14',
    'S4 = 18',
    'H1 = 110001-110999',
    'H2 = 220001-220999',
    'H3 = 330001-330999',
    'H4 = 440001-440999',
    'I1 = <b 0xc700000001><r 16><c><t>',
    'I2 = <b 0x1603010020><r 32>',
    'I3 = <r 24>',
    'I4 = <c><t><r 12>',
    'I5 = <b 0xdeadbeef><r 8>',
    '',
    '[Peer]',
    `PublicKey = ${syntheticPeer}`,
    'Endpoint = vpn.example.com:51829',
    'AllowedIPs = 0.0.0.0/0',
    'PersistentKeepalive = 25',
  ].join('\n');
  const svg = renderQRSvg(awgConf, { label: 'AmneziaWG QR' });
  assert.match(svg, /^<svg class="qr-svg" viewBox="0 0 \d+ \d+"/);
  assert.match(svg, /aria-label="AmneziaWG QR"/);
  assert.match(svg, /<path fill="#111214" d="M/);
  assert.equal(renderQRSvg(''), '');
});
