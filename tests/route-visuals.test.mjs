import assert from 'node:assert/strict';
import test from 'node:test';
import { routeRuleIconView } from '../cmd/ruopenray-ui/web/route-visuals.js';

const esc = (value) => String(value ?? '').replace(/[&<>"']/g, (ch) => ({
  '&': '&amp;',
  '<': '&lt;',
  '>': '&gt;',
  '"': '&quot;',
  "'": '&#39;',
}[ch]));

test('routeRuleIconView resolves brand icons for ungrouped rules', () => {
  const meta = routeRuleIconView(esc, { domain: ['geosite:meta', 'domain:meta.com', 'domain:metacareers.com'] }, 'Meta: Facebook, Instagram, WhatsApp');
  assert.match(meta, /tone-meta/);
  assert.match(meta, /#0081fb/);
  assert.doesNotMatch(meta, /route-row-preset-icon-empty/);

  const intel = routeRuleIconView(esc, { domain: ['geosite:intel', 'domain:intel.com', 'domain:intel.ru'] }, 'Intel: драйверы и поддержка');
  assert.match(intel, /tone-intel/);
  assert.match(intel, /#0068b5/);
  assert.doesNotMatch(intel, /#ce2028/);

  const torrentByTitle = routeRuleIconView(esc, { domain: ['domain:rutracker.org'] }, 'Торрент-трекеры');
  assert.match(torrentByTitle, /tone-torrent/);
  assert.match(torrentByTitle, /#17b26a/);

  const torrentByProto = routeRuleIconView(esc, { protocol: ['bittorrent'] }, 'BitTorrent');
  assert.match(torrentByProto, /tone-torrent/);
  assert.match(torrentByProto, /#17b26a/);

  assert.match(routeRuleIconView(esc, { domain: ['domain:push.apple.com'] }, 'Apple Push (FI)'), /tone-apple/);
  assert.match(routeRuleIconView(esc, { ip: ['8.128.0.0/10'] }, 'Alibaba Cloud: IP-диапазоны'), /tone-alibaba/);
  assert.match(routeRuleIconView(esc, { ip: ['8.8.4.0/24', '8.8.8.0/24'] }, 'Google Cloud / Public DNS (DE)'), /tone-google/);
  assert.match(routeRuleIconView(esc, { domain: ['domain:docker.io'] }, 'Docker'), /tone-docker/);
  assert.match(routeRuleIconView(esc, { domain: ['domain:unraid.net'] }, 'Unraid'), /tone-unraid/);
  assert.match(routeRuleIconView(esc, { domain: ['domain:blizzard.com'] }, 'Blizzard'), /tone-blizzard/);
  assert.match(routeRuleIconView(esc, { domain: ['ext:allow-domains.dat:russia-inside'] }, 'ITDog'), /tone-itdog/);
  assert.match(routeRuleIconView(esc, { domain: ['ext:ru-blocked-site.dat:ru-blocked'] }, 'RUNET Freedom'), /tone-runetfreedom/);
});

test('routeRuleIconView falls back to readable condition-kind icons without false AI/RU matches', () => {
  const plainDomain = routeRuleIconView(esc, { domain: ['domain:example.com', 'domain:mail.directory.org'] }, 'Рабочие сайты');
  assert.match(plainDomain, /route-kind-icon/);
  assert.match(plainDomain, /tone-kind-domain/);

  const geoList = routeRuleIconView(esc, { domain: ['geosite:category-ads-all'] }, 'Реклама');
  assert.match(geoList, /route-kind-icon/);
  assert.match(geoList, /tone-kind-list/);

  const extList = routeRuleIconView(esc, { domain: ['ext:custom.dat:list'] }, 'Внешний список');
  assert.match(extList, /route-kind-icon/);
  assert.match(extList, /tone-kind-list/);

  const ipList = routeRuleIconView(esc, { ip: ['geoip:custom'] }, 'Подсети списка');
  assert.match(ipList, /route-kind-icon/);
  assert.match(ipList, /tone-kind-list/);

  const device = routeRuleIconView(esc, { source: ['192.168.50.231'] }, 'Устройство 192.168.50.231');
  assert.match(device, /route-kind-icon/);
  assert.match(device, /tone-kind-device/);

  const subnet = routeRuleIconView(esc, { ip: ['178.217.100.241'] }, '178.217.100.241');
  assert.match(subnet, /route-kind-icon/);
  assert.match(subnet, /tone-kind-ip/);

  const port = routeRuleIconView(esc, { port: '8080' }, 'Порты 8080');
  assert.match(port, /route-kind-icon/);
  assert.match(port, /tone-kind-port/);

  const inbound = routeRuleIconView(esc, { inboundTag: ['transparent_ipv4'] }, 'Входящий поток');
  assert.match(inbound, /route-kind-icon/);
  assert.match(inbound, /tone-kind-inbound/);

  const proto = routeRuleIconView(esc, { protocol: ['quic'] }, 'QUIC');
  assert.match(proto, /route-kind-icon/);
  assert.match(proto, /tone-kind-protocol/);

  const fallback = routeRuleIconView(esc, { outboundTag: 'direct' }, 'Остальное');
  assert.match(fallback, /route-kind-icon/);
  assert.match(fallback, /tone-kind-default/);
});

test('routeRuleIconView preserves explicit matched preset icons', () => {
  const html = routeRuleIconView(
    esc,
    { domain: ['domain:example.com'] },
    'Мой пресет',
    { key: 'external:dockerRegistries', title: 'Docker' },
    { title: 'Docker', icon: { type: 'svg', svg: '<svg class="brand-icon" viewBox="0 0 24 24"><rect width="24" height="24" fill="#0db7ed"/></svg>' } },
    'compact route-row-preset-icon',
  );
  assert.match(html, /route-preset-inline-svg/);
  assert.match(html, /route-preset-icon-brand/);
  assert.doesNotMatch(html, /route-kind-icon/);
});
