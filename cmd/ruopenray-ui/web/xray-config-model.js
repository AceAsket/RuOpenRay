import { isBlockOutbound, fragmentOutboundDetail, isFragmentOutboundTag } from './outbound-tags.js';

export function createXrayConfigModel(state) {
  function ensureConfigObject() {
    if (!state.config || typeof state.config !== 'object') state.config = {};
    return state.config;
  }

  function configInbounds() {
    const cfg = ensureConfigObject();
    if (!Array.isArray(cfg.inbounds)) cfg.inbounds = [];
    return cfg.inbounds;
  }
  
  function configOutbounds() {
    const cfg = ensureConfigObject();
    if (!Array.isArray(cfg.outbounds)) cfg.outbounds = [];
    return cfg.outbounds;
  }
  
  function advancedInbounds() {
    const inbounds = configInbounds();
    const transparent = inbounds.filter((item) => {
      const tag = String(item?.tag || '').toLowerCase();
      return tag.includes('transparent') || item?.streamSettings?.sockopt?.tproxy || item?.protocol === 'dokodemo-door';
    });
    return transparent.length ? transparent : inbounds;
  }
  
  function currentSnifferSettings() {
    const inbound = advancedInbounds().find((item) => item?.sniffing?.enabled) || advancedInbounds()[0] || {};
    const sniffing = inbound?.sniffing || {};
    const overrides = Array.isArray(sniffing.destOverride) ? sniffing.destOverride : [];
    const mode = !sniffing.enabled
      ? 'off'
      : overrides.includes('quic')
        ? 'http-tls-quic'
        : 'http-tls';
    return {
      mode,
      routeOnly: sniffing.routeOnly !== false,
      excluded: Array.isArray(sniffing.domainsExcluded) ? sniffing.domainsExcluded.join('\n') : '',
      targets: advancedInbounds().length
    };
  }
  
  function tcpFastOpenDraftEnabled() {
    return [...configOutbounds(), ...advancedInbounds()].some((item) => item?.streamSettings?.sockopt?.tcpFastOpen === true);
  }
  
  function currentDnsMode() {
    const dns = state.config?.dns || {};
    const pool = state.config?.fakedns ?? dns.fakeDNS;
    const fakeDNS = (Array.isArray(pool) ? pool.length : pool?.ipPool)
      || (Array.isArray(dns.servers) && dns.servers.some((s) => s === 'fakedns' || s?.address === 'fakedns'));
    return fakeDNS ? 'fakedns' : 'normal';
  }
  
  function outboundAddress(outbound) {
    if (isFragmentOutboundTag(outbound?.tag)) return fragmentOutboundDetail(outbound?.tag) || 'фрагментация TLS';
    const protocol = outbound?.protocol;
    if (protocol === 'vless' || protocol === 'vmess') {
      const vnext = outbound?.settings?.vnext?.[0] || outbound?.settings;
      return [vnext?.address, vnext?.port].filter(Boolean).join(':') || 'адрес не задан';
    }
    if (['trojan', 'shadowsocks', 'http', 'socks'].includes(protocol)) {
      const server = outbound?.settings?.servers?.[0] || outbound?.settings;
      return [server?.address, server?.port].filter(Boolean).join(':') || 'адрес не задан';
    }
    if (protocol === 'dns') {
      return [outbound?.settings?.address, outbound?.settings?.port].filter(Boolean).join(':') || 'DNS';
    }
    if (isBlockOutbound(outbound)) return 'блокировка';
    if (protocol === 'freedom') return 'напрямую';
    return outbound?.sendThrough || 'служебное направление';
  }
  
  function outboundTransport(outbound) {
    const stream = outbound?.streamSettings || {};
    const network = stream.network || 'tcp';
    const security = stream.security || 'none';
    if (isFragmentOutboundTag(outbound?.tag)) return 'fragment';
    if (isBlockOutbound(outbound)) return 'block';
    if (outbound?.protocol === 'freedom') return 'direct';
    if (outbound?.protocol === 'dns') return 'dns';
    return `${network} / ${security}`;
  }

  return {
    configInbounds,
    configOutbounds,
    advancedInbounds,
    currentSnifferSettings,
    tcpFastOpenDraftEnabled,
    currentDnsMode,
    outboundAddress,
    outboundTransport
  };
}
