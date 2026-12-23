import { explicitUdpSupported } from './dns-model.js';
import { adguardSection } from './adguard-view.js';
import { dnsSpeedTestCardView } from './topbar-tools-view.js';

export function createDnsView(deps) {
  const {
    activeProxyTag,
    configInbounds,
    currentDnsMode,
    describeDnsServer,
    dnsAnswerText,
    dnsConfig,
    dnsStats,
    escapeHtml,
    lanDnsModeLabel,
    routeRules,
    state,
  } = deps;

function dnsModeSection() {
  const dnsMode = currentDnsMode();
  return `
    <section class="panel settings-section">
      <div class="panel-title">
        <div><h2>DNS-режим</h2><span>Обычный DNS подходит большинству. FakeDNS помогает transparent proxy лучше сопоставлять IP с доменами, но требует аккуратной DNS/TProxy схемы.</span></div>
      </div>
      <div class="advanced-grid two">
        <button type="button" class="advanced-card ${dnsMode === 'normal' ? 'active' : ''}" data-dns-mode="normal">
          <strong>Обычный DNS</strong>
          <span>Без FakeDNS. Дефолтный и самый предсказуемый режим.</span>
        </button>
        <button type="button" class="advanced-card ${dnsMode === 'fakedns' ? 'active' : ''}" data-dns-mode="fakedns">
          <strong>FakeDNS для transparent proxy</strong>
          <span>Добавит fakeDNS pool, fakedns DNS-сервер и безопасный sniffing routeOnly.</span>
        </button>
      </div>
    </section>
  `;
}

function dnsLeakChecklist(dns, stats) {
  const servers = dns.servers || [];
  const hasDns = servers.length > 0;
  const encrypted = stats.doh + stats.tcp;
  const hasPlain = servers.some((server) => {
    const address = typeof server === 'string' ? server : server?.address || '';
    const network = typeof server === 'object' ? server?.network : '';
    return address && !String(address).startsWith('https://') && network !== 'tcp';
  });
  const checked = Boolean(state.dnsCheckResult);
  const udpRule = routeRules().some((rule) => String(rule.network || '').includes('udp') && ((!rule.outboundTag && rule.balancerTag) || ['proxy', activeProxyTag(), 'block'].includes(rule.outboundTag)));
  const dnsInbound = configInbounds().some((item) => item?.tag === 'ruopenray_dns_in');
  const dnsRouting = routeRules().some((rule) => {
    const inbound = Array.isArray(rule.inboundTag) && rule.inboundTag.includes('ruopenray_dns_in');
    return inbound || String(rule.port || '') === '53' || rule.outboundTag === 'dns-out';
  });
  const lanDns = state.lanDnsStatus || {};
  const readiness = lanDns.readiness || {};
  const dnsPortConflict = Boolean(lanDns.dnsPortConflict || readiness.udpConflict);
  const dnsConflictOwner = lanDns.dnsPortConflictOwner || readiness.udpOwner || '';
  const xrayDnsTarget = readiness.target || lanDns.xrayTarget || lanDns.suggestedXrayTarget || '127.0.0.1#10535';
  const suggestedDnsTarget = lanDns.suggestedXrayTarget || '127.0.0.1#10535';
  const leakTargets = dnsLeakProtectionTargets();
  const hasDomainProtection = state.firewallKillSwitchEnabled && leakTargets.domainLike > 0;
  const lanUsesXrayDns = lanDns.mode === 'xray' || lanDns.plan?.mode === 'xray';
  const adguardVpn = lanDns.adguardLanActive && lanDns.adguardHome?.dnsPath === 'doh-vpn' && lanDns.adguardHome?.running && lanDns.adguardHome?.relayReady;
  const adguardDirect = lanDns.adguardLanActive && lanDns.adguardHome?.dnsPath === 'doh-direct' && lanDns.adguardHome?.running;
  const dnsGuardReady = Boolean(state.firewallDnsIntercept || lanUsesXrayDns || adguardVpn || adguardDirect);
  const items = [
    {
      ok: hasDns,
      title: 'DNS задан в Xray',
      detail: hasDns ? `${servers.length} серверов в dns.servers` : 'Добавьте DoH/TCP DNS, чтобы не полагаться на системный resolver.'
    },
    {
      ok: encrypted > 0,
      warn: encrypted === 0 && hasDns,
      title: 'Есть защищенный канал',
      detail: encrypted ? `${encrypted} DoH/TCP серверов` : 'UDP DNS может уходить наружу без шифрования.'
    },
    {
      ok: !hasPlain,
      warn: hasPlain,
      title: 'Обычный DNS без шифрования',
      detail: hasPlain ? 'Найден DNS по UDP/53. Такие запросы может видеть провайдер: оставляйте его только для локального DNS, Pi-hole или аварийного резерва.' : 'Обычный UDP DNS не найден: запросы идут через защищенный DNS или специальные маршруты.'
    },
    {
      ok: checked,
      warn: !checked,
      title: 'Резолв проверен',
      detail: checked ? `Последняя проверка: ${dnsAnswerText(state.dnsCheckResult)}` : 'Запустите проверку домена после изменения DNS.'
    },
    {
      ok: dnsInbound && dnsRouting,
      warn: dnsInbound || dnsRouting,
      title: 'DNS устройств перехватывается',
      detail: dnsInbound && dnsRouting
        ? `Есть DNS inbound и правило на dns-out. Осталось направить dnsmasq на ${xrayDnsTarget}.`
        : 'Для LAN-устройств нужен DNS inbound и маршрут на dns-out, иначе часть клиентов может обходить Xray DNS.',
      action: dnsInbound && dnsRouting ? '' : 'prepareDnsInbound',
      actionLabel: 'Подготовить inbound'
    },
    {
      ok: udpRule,
      warn: !udpRule,
      title: udpRule ? 'UDP/QUIC направлен правилами' : 'UDP/QUIC не закрыт',
      detail: udpRule ? 'В маршрутизации есть UDP-правило в proxy или block.' : 'Добавьте правило для UDP/443 или нужных UDP-диапазонов, чтобы трафик не обходил DNS-настройки через QUIC.',
      action: udpRule ? '' : 'dnsWizardStrict',
      actionLabel: 'Добавить UDP/443'
    },
    {
      ok: !hasDomainProtection || dnsGuardReady,
      warn: hasDomainProtection && !dnsGuardReady,
      title: hasDomainProtection ? 'Доменная защита зависит от DNS' : 'Защита доменов не включена',
      detail: hasDomainProtection
        ? dnsGuardReady
          ? `В защите от утечек есть ${leakTargets.domainLike} доменных/geo целей, DNS клиентов направляется через контролируемый путь.`
          : `В защите от утечек есть ${leakTargets.domainLike} доменных/geo целей, но DNS клиентов может идти мимо роутера. Тогда домены не будут надежно блокироваться.`
        : 'Когда включите защиту доменов в маршрутизации, здесь появится проверка DNS-пути.',
      action: hasDomainProtection && !dnsGuardReady ? 'previewLanDnsUpstream' : '',
      actionLabel: 'Настроить LAN DNS'
    }
  ];
  if (items[2]) {
    items[2].title = hasPlain ? 'Обычный UDP DNS как запасной вариант' : 'Обычный UDP DNS не используется';
    items[2].detail = hasPlain
      ? 'В списке есть DNS без шифрования. Оставляйте его для локального DNS, Pi-hole или аварийного резерва; основным лучше держать DoH/TCP.'
      : 'В основном DNS-пути нет обычного UDP/53, который легко увидеть провайдеру.';
  }
  if (items[4] && dnsPortConflict) {
    items[4].ok = false;
    items[4].warn = true;
    items[4].title = 'Порт DNS inbound занят';
    items[4].detail = `Xray не сможет принять DNS на ${xrayDnsTarget}: порт уже держит ${dnsConflictOwner || 'другой процесс'}. Подготовьте DNS inbound заново, RuOpenRay выберет ${suggestedDnsTarget}.`;
    items[4].action = 'prepareDnsInbound';
    items[4].actionLabel = 'Перевыбрать порт';
  }
  if (items[4] && dnsInbound && dnsRouting && !dnsPortConflict) {
    items[4].detail = `Xray готов принимать DNS на ${xrayDnsTarget.replace('#', ':')}. Если хотите вести LAN через него, откройте вкладку LAN DNS и примените режим DNS через Xray.`;
  }
  if (adguardVpn) {
    items[0] = { ok: true, title: 'DNS устройств через AdGuard', detail: 'AdGuard принимает DNS и передаёт все типы записей через DoH в Xray.' };
    items[1] = { ok: true, title: 'DoH через Xray', detail: 'Сертификаты проверяет AdGuard Home. Направление DoH выбирают правила Xray.' };
    items[4] = { ok: true, title: 'DNS устройств настроен', detail: 'Сохранён путь dnsmasq → AdGuard → TLS-транспорт → SOCKS Xray.' };
  }
  if (adguardDirect) {
    items[0] = { ok: true, title: 'DNS устройств через AdGuard', detail: 'AdGuard принимает DNS и фильтрует рекламу.' };
    items[1] = { ok: true, title: 'DoH напрямую', detail: 'Запросы идут по HTTPS к IP-адресам DNS-серверов, независимо от Xray и VPN.' };
    items[2] = { ok: true, title: 'Upstream без открытого DNS', detail: 'Основные и резервные upstream AdGuard используют HTTPS.' };
    items[4] = { ok: true, title: 'DNS устройств настроен', detail: 'Сохранён путь dnsmasq → AdGuard → DoH. DNS-вход Xray не требуется.' };
  }
  const diagnosticWarnings = Array.isArray(state.dnsDiagnostics?.warnings) ? state.dnsDiagnostics.warnings : [];
  const attentionItems = items.filter((item) => !item.ok);
  if (diagnosticWarnings.length) {
    attentionItems.push({
      ok: false,
      warn: true,
      title: 'DNS роутера требует внимания',
      detail: diagnosticWarnings.join(' '),
    });
  }
  const badCount = attentionItems.filter((item) => !item.warn).length;
  const attentionCount = attentionItems.length;
  const okCount = items.filter((item) => item.ok).length;
  const guardTone = badCount ? 'bad' : attentionCount ? 'warn' : 'ok';
  const issueTitle = (count) => {
    const tail = count % 100;
    const digit = count % 10;
    if (digit === 1 && tail !== 11) return `${count} пункт требует проверки`;
    if (digit >= 2 && digit <= 4 && (tail < 12 || tail > 14)) return `${count} пункта требуют проверки`;
    return `${count} пунктов требуют проверки`;
  };
  const overviewTitle = attentionCount ? issueTitle(attentionCount) : 'Основной DNS-путь защищён';
  const overviewDetail = badCount
    ? 'Есть настройки, без которых часть DNS-запросов может обойти контролируемый путь.'
    : attentionCount
      ? 'Критических ошибок нет. Проверьте отмеченные ниже рекомендации.'
      : 'Xray, DNS устройств и маршрутизация согласованы между собой.';
  const renderGuardItems = (list) => list.map((item) => `<article class="guard-item ${item.ok ? 'ok' : item.warn ? 'warn' : 'bad'}">
    <span>${item.ok ? '✓' : item.warn ? '!' : '×'}</span>
    <div>
      <strong>${escapeHtml(item.title)}</strong>
      <small>${escapeHtml(item.detail)}</small>
      ${item.action ? `<button class="guard-action" type="button" data-action="${escapeHtml(item.action)}">${escapeHtml(item.actionLabel)}</button>` : ''}
    </div>
  </article>`).join('');
  return `
    <section class="panel dns-guard-panel">
      <div class="panel-title dns-guard-title">
        <div><h2>Проверка и защита DNS</h2><span>Показываем только то, что может повлиять на приватность и работу устройств.</span></div>
      </div>
      <div class="dns-guard-overview ${guardTone}">
        <span class="dns-guard-overview-icon" aria-hidden="true">${guardTone === 'ok' ? '✓' : guardTone === 'warn' ? '!' : '×'}</span>
        <div class="dns-guard-overview-copy">
          <span>Состояние защиты</span>
          <h3>${escapeHtml(overviewTitle)}</h3>
          <p>${escapeHtml(overviewDetail)}</p>
        </div>
        <div class="dns-guard-overview-counts" aria-label="Результат проверки">
          <span><strong>${okCount}/${items.length}</strong> пройдено</span>
          <span class="${attentionCount ? guardTone : 'ok'}"><strong>${attentionCount}</strong> проверить</span>
        </div>
        <div class="dns-guard-primary-actions">
          <button class="btn primary ${state.busyAction === 'checkDns' ? 'is-busy' : ''}" data-action="checkDns" ${state.busyAction === 'checkDns' ? 'disabled' : ''}>${state.busyAction === 'checkDns' ? 'Проверяю...' : 'Проверить DNS'}</button>
          <button class="btn secondary ${state.busyAction === 'checkDnsDiagnostics' ? 'is-busy' : ''}" data-action="checkDnsDiagnostics" ${state.busyAction === 'checkDnsDiagnostics' ? 'disabled' : ''}>${state.busyAction === 'checkDnsDiagnostics' ? 'Проверяю роутер...' : 'Проверить роутер'}</button>
        </div>
      </div>
      ${attentionItems.length ? `<div class="dns-guard-attention">
        <div class="dns-guard-section-head">
          <div><h3>Что проверить</h3><span>Остальные проверки уже пройдены и не занимают место на экране.</span></div>
          <strong>${attentionCount}</strong>
        </div>
        <div class="guard-list dns-guard-attention-list">${renderGuardItems(attentionItems)}</div>
      </div>` : ''}
      <details class="dns-guard-details" data-details-key="dns-guard-quick-setup">
        <summary><span><strong>Быстрая настройка</strong><em>Готовые варианты защищённого DNS и защиты от QUIC.</em></span><b>3 варианта</b></summary>
        <div class="dns-guard-details-body">
          <div class="dns-wizard">
            <button class="wizard-card" data-action="dnsWizardSecure">
              <strong>Защищённый DNS</strong>
              <span>Добавить DoH Google и AdGuard без изменения маршрутов.</span>
            </button>
            <button class="wizard-card" data-action="dnsWizardRu">
              <strong>DNS для российских сервисов</strong>
              <span>Добавить Yandex DoH и AdGuard для российских сценариев.</span>
            </button>
            <button class="wizard-card" data-action="dnsWizardStrict">
              <strong>DoH и защита от QUIC</strong>
              <span>Добавить DoH и правило UDP/443 через активное подключение.</span>
            </button>
          </div>
        </div>
      </details>
      <details class="dns-guard-details" data-details-key="dns-guard-full-checklist">
        <summary><span><strong>Все проверки</strong><em>Полный технический список состояния DNS и маршрутизации.</em></span><b>${okCount}/${items.length} пройдено</b></summary>
        <div class="dns-guard-details-body">
          <div class="guard-list dns-guard-full-list">${renderGuardItems(items)}</div>
        </div>
      </details>
      ${dnsDiagnosticsSection()}
    </section>
  `;
}

function dnsDiagnosticsSection() {
  const diagnostics = state.dnsDiagnostics;
  if (!diagnostics) return '';
  const probeText = (probe) => {
    if (!probe) return 'не проверялся';
    if (probe.skipped) return 'не требуется';
    if (probe.ok) {
      const addresses = Array.isArray(probe.addresses) ? probe.addresses.length : 0;
      return `отвечает за ${probe.durationMs || 0} мс · ${addresses} адресов`;
    }
    return probe.error || 'не отвечает';
  };
  const autoProbes = Array.isArray(diagnostics?.autoProbes) ? diagnostics.autoProbes : [];
  return `
    <details class="dns-guard-details dns-diagnostics-details" data-details-key="dns-guard-diagnostics">
      <summary>
        <span><strong>Результаты проверки роутера</strong><em>${escapeHtml(diagnostics.summary || 'Проверка выполнена')}</em></span>
        <b>${(diagnostics.warnings || []).length ? 'Есть замечания' : 'Проверено'}</b>
      </summary>
      <div class="dns-guard-details-body">
        <div class="dns-diagnostics-grid">
          <article class="${diagnostics.system?.ok ? 'ok' : 'warn'}"><span>Системный DNS</span><strong>${escapeHtml(probeText(diagnostics.system))}</strong></article>
          <article class="${autoProbes.some((item) => item.ok) ? 'ok' : 'warn'}"><span>WAN DNS OpenWrt</span><strong>${escapeHtml(autoProbes.length ? autoProbes.map((item) => `${item.server}: ${probeText(item)}`).join(' · ') : 'не найден')}</strong></article>
          <article class="${diagnostics.xrayDns?.ok || diagnostics.xrayDns?.skipped ? 'ok' : 'warn'}"><span>Xray DNS</span><strong>${escapeHtml(probeText(diagnostics.xrayDns))}</strong></article>
        </div>
        ${(diagnostics?.warnings || []).length ? `<div class="settings-warning"><strong>Что важно</strong><span>${escapeHtml(diagnostics.warnings.join(' '))}</span></div>` : ''}
      </div>
    </details>
  `;
}

function dnsLeakProtectionTargets() {
  const raw = String(state.firewallKillSwitchTargets || '');
  const values = raw.split(/[\n,]+/).map((item) => item.trim()).filter(Boolean);
  let domains = 0;
  let geo = 0;
  for (const value of values) {
    const clean = value.replace(/^\*\./, '');
    if (/^(geosite:|ext:)/i.test(value)) {
      geo += 1;
    } else if (/^[a-z0-9_.-]+(\.[a-z0-9_-]+)+$/i.test(clean)) {
      domains += 1;
    }
  }
  return { domains, geo, domainLike: domains + geo };
}

function dnsServersSection(dns) {
  const isDohServer = (server) => String(describeDnsServer(server).address || '').toLowerCase().startsWith('https://');
  const dohCount = (dns.servers || []).filter((server) => isDohServer(server)).length;
  const bootstrap = state.dnsBootstrapResult;
  const popularPresets = [
    ['Cloudflare', 'https://cloudflare-dns.com/dns-query', 'Быстрый универсальный DoH'],
    ['Google', 'https://dns.google:443/dns-query', 'Стабильный публичный DoH'],
    ['Quad9', 'https://dns.quad9.net/dns-query', 'Блокировка вредоносных доменов'],
    ['AdGuard', 'https://dns.adguard-dns.com/dns-query', 'Фильтрация рекламы и трекеров'],
    ['Yandex', 'https://common.dot.dns.yandex.net/dns-query', 'Для российских сервисов']
  ];
  const otherPresets = [
    ['OpenDNS DoH', 'https://doh.opendns.com/dns-query'],
    ['Cloudflare TCP', 'tcp://1.1.1.1:53'],
    ['Quad9 TCP', 'tcp://9.9.9.9:53'],
    ...(explicitUdpSupported(state.status?.core?.version) ? [
      ['Cloudflare UDP по правилам', 'udp://1.1.1.1:53'],
      ['Cloudflare UDP напрямую', 'udp+local://1.1.1.1:53']
    ] : []),
    ['Cloudflare UDP', '1.1.1.1'],
    ['Google UDP', '8.8.8.8']
  ];
  const configuredAddresses = new Set((dns.servers || []).map((server) => String(describeDnsServer(server).address || '').replace(/\/$/, '')));
  return `
    <div class="dns-servers-layout">
    <section class="panel dns-add-panel">
      <div class="panel-title">
        <div><h2>Добавить DNS <span class="action-scope-badge is-draft">Черновик Xray</span></h2><span>Выберите готовый защищённый сервис или раскройте форму для своего адреса.</span></div>
      </div>
      <div class="dns-quick-presets">
        ${popularPresets.map(([name, address, detail]) => {
          const configured = configuredAddresses.has(address.replace(/\/$/, ''));
          return `<button class="dns-provider-card ${configured ? 'is-added' : ''}" type="button" data-dns-preset="${escapeHtml(address)}">
            <span class="dns-provider-mark">${escapeHtml(name.slice(0, 1))}</span>
            <span class="dns-provider-copy"><strong>${escapeHtml(name)}</strong><small>${escapeHtml(detail)}</small></span>
            <em>${configured ? 'Добавлен' : 'Выбрать'}</em>
          </button>`;
        }).join('')}
      </div>
      <details class="dns-custom-add" data-dns-custom-add ${state.dnsCustomAddOpen || state.dnsAuthEnabled || bootstrap ? 'open' : ''}>
        <summary>
          <span><strong>Свой DNS-сервер</strong><em>DoH URL, TCP/UDP, Basic Auth и ограничения по доменам</em></span>
          <b>Настроить</b>
        </summary>
        <div class="dns-custom-add-body">
      <div class="dns-form">
        <div class="form-row dns-address-field">
          <label for="dnsAddress">Адрес DNS-сервера</label>
          ${explicitUdpSupported(state.status?.core?.version) ? '<small>udp:// следует правилам Xray. udp+local:// отправляет запрос с роутера в обход правил Xray. Оба режима без шифрования.</small>' : ''}
          <input id="dnsAddress" value="${escapeHtml(state.dnsAddress)}" placeholder="https://dns.google:443/dns-query" />
        </div>
        <label class="check-row dns-auth-toggle">
          <input id="dnsAuthEnabled" type="checkbox" ${state.dnsAuthEnabled ? 'checked' : ''} />
          <span>Basic Auth для DoH</span>
        </label>
        ${state.dnsAuthEnabled ? `<div class="dns-auth-fields">
          <div class="form-row">
            <label>Логин</label>
            <input id="dnsAuthUser" value="${escapeHtml(state.dnsAuthUser)}" autocomplete="username" placeholder="user" />
          </div>
          <div class="form-row">
            <label>Пароль</label>
            <input id="dnsAuthPassword" type="password" value="${escapeHtml(state.dnsAuthPassword)}" autocomplete="current-password" placeholder="password" />
          </div>
        </div>
        <p class="muted dns-auth-note">Панель соберет DoH URL вида https://user:pass@host/dns-query. В списке DNS пароль будет скрыт.</p>` : ''}
        <div class="form-row dns-domains-field">
          <label>Только для доменов</label>
          <input id="dnsDomains" value="${escapeHtml(state.dnsDomains)}" placeholder="dns.google, dns.opendns.com" />
        </div>
        <button class="btn dns-add-button" data-action="addDns">Добавить в черновик</button>
      </div>
      ${bootstrap ? `<div class="settings-warning compact ${bootstrap.ok ? 'ok' : ''}">
        <strong>Bootstrap DoH</strong>
        <span>${escapeHtml(bootstrap.ok
          ? `${bootstrap.host}: ${bootstrap.ips.join(', ')} (${bootstrap.source === 'existing' ? 'уже был в hosts' : bootstrap.source === 'builtin' ? 'встроенная запись' : 'проверено и добавлено в hosts'})`
          : `${bootstrap.host}: ${bootstrap.error || 'не удалось получить IP'}. DNS не добавлен, задайте host-запись вручную или проверьте URL.`)}</span>
      </div>` : ''}
      <div class="dns-other-presets">
        <span>Другие варианты</span>
        <div class="preset-grid dns-presets compact">
          ${otherPresets.map(([name, address]) => `<button class="preset" type="button" data-dns-preset="${escapeHtml(address)}"><strong>${escapeHtml(name)}</strong><span>${escapeHtml(address)}</span></button>`).join('')}
        </div>
      </div>
        </div>
      </details>
      <div class="dns-inline-check">
        <div>
          <strong>Проверить перед добавлением</strong>
          <span>Проверяется адрес из формы и выбранный домен.</span>
        </div>
        <div class="dns-check">
          <input id="dnsCheckHost" value="${escapeHtml(state.dnsCheckHost)}" placeholder="ya.ru" />
          <button class="btn secondary ${state.busyAction === 'checkDns' ? 'is-busy' : ''}" data-action="checkDns" ${state.busyAction === 'checkDns' ? 'disabled' : ''}>${state.busyAction === 'checkDns' ? 'Проверяю...' : 'Проверить DNS'}</button>
        </div>
        ${state.dnsCheckResult ? `<div class="notice dns-check-result">
          Ответ: ${escapeHtml(dnsAnswerText(state.dnsCheckResult))}
          ${state.dnsCheckResult.error ? `<br />Ошибка: ${escapeHtml(state.dnsCheckResult.error)}` : ''}
          ${(state.dnsCheckResult.warnings || []).length ? `<br />Предупреждение: ${escapeHtml(state.dnsCheckResult.warnings.join('; '))}` : ''}
        </div>` : ''}
      </div>
      ${dnsSpeedTestCardView({ state, escapeHtml })}
    </section>

    <section class="panel dns-servers-panel">
      <div class="panel-title">
        <div><h2>DNS-серверы Xray</h2><span>Xray проверяет список сверху вниз. Защищённые DoH-серверы лучше держать выше обычного UDP.</span></div>
        <div class="split-actions">
          <button class="btn secondary" data-dns-prioritize-doh ${dohCount ? '' : 'disabled'}>DoH выше</button>
          <button class="btn secondary ${state.configTesting ? 'is-busy' : ''}" data-action="test" ${state.configTesting || state.configApplying ? 'disabled' : ''}>${state.configTesting ? 'Проверяю...' : 'Проверить черновик'}</button>
        </div>
      </div>
      <div class="dns-list">
        ${dns.servers
          .map((server, index) => {
            const info = describeDnsServer(server);
            const doh = isDohServer(server);
            return `<article class="dns-server-row">
              <div class="dns-order-controls">
                <span class="dns-order-number">${index + 1}</span>
                <button class="icon-btn dns-order-btn move-up" type="button" data-dns-move="${index}" data-direction="-1" ${index === 0 ? 'disabled' : ''} title="Поднять выше" aria-label="Поднять DNS выше"><svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true" focusable="false"><path d="m6 14 6-6 6 6" /></svg></button>
                <button class="icon-btn dns-order-btn move-down" type="button" data-dns-move="${index}" data-direction="1" ${index >= dns.servers.length - 1 ? 'disabled' : ''} title="Опустить ниже" aria-label="Опустить DNS ниже"><svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true" focusable="false"><path d="m6 10 6 6 6-6" /></svg></button>
              </div>
              <div class="server-protocol ${doh ? 'doh' : ''}">${doh ? 'DoH' : 'DNS'}</div>
              <div class="server-main">
                <strong>${escapeHtml(info.address)}</strong>
                <span>${escapeHtml(info.domains.length ? info.domains.join(', ') : 'для всех доменов')}</span>
              </div>
              <div class="server-meta">
                <span>${escapeHtml(info.address.trim().toLowerCase().startsWith('udp+local://') ? 'UDP напрямую' : info.address.trim().toLowerCase().startsWith('udp://') ? 'UDP по правилам' : info.network || (info.address.trim().toLowerCase().startsWith('https://') ? 'https' : 'udp/tcp'))}</span>
                <span>${escapeHtml(info.port ? `порт ${info.port}` : 'порт из адреса')}</span>
              </div>
              <button class="icon-btn route-action-btn danger" type="button" data-dns-delete="${index}" title="Удалить" aria-label="Удалить DNS">×</button>
            </article>`;
          })
          .join('') || `<div class="empty-state compact dns-empty-state"><strong>DNS-серверы пока не заданы.</strong><span>${state.lanDnsStatus?.adguardLanActive ? 'Сейчас устройства используют AdGuard Home. Серверы Xray нужны только если вы направляете DNS через Xray или FakeDNS.' : 'Выберите готовый DoH-провайдер справа или добавьте свой DNS-сервер.'}</span></div>`}
      </div>
    </section>
    </div>
  `;
}

function dnsPolicyKind(value) {
  const text = String(value || '').trim();
  if (/^geosite:/i.test(text)) return 'geosite';
  if (/^geoip:/i.test(text)) return 'geoip';
  if (/^ext:/i.test(text)) return 'ext';
  if (/^regexp:/i.test(text)) return 'regexp';
  if (/^domain:/i.test(text)) return 'domain';
  return text.includes('.') ? 'domain' : 'match';
}

function dnsPolicyDisplay(value) {
  return String(value || '').replace(/^(domain|geosite|geoip|regexp):/i, '');
}

function dnsPoliciesSection(dns) {
  const servers = dns.servers || [];
  const safeIndex = servers.length
    ? Math.max(0, Math.min(Number(state.dnsPolicyServerIndex) || 0, servers.length - 1))
    : 0;
  const selectedInfo = servers.length ? describeDnsServer(servers[safeIndex]) : { address: '', domains: [] };
  const editorValue = state.dnsPolicyDomains === null || typeof state.dnsPolicyDomains === 'undefined'
    ? (selectedInfo.domains || []).join('\n')
    : state.dnsPolicyDomains;
  const policyServers = servers
    .map((server, index) => ({ index, info: describeDnsServer(server) }))
    .filter(({ info }) => (info.domains || []).length);
  const policyCount = policyServers.reduce((sum, { info }) => sum + (info.domains || []).length, 0);
  const unscopedCount = Math.max(0, servers.length - policyServers.length);
  return `
    <section class="panel dns-policy-panel">
      <div class="panel-title">
        <div>
          <h2>DNS-политики</h2>
          <span>Можно указать, какой DNS использовать для отдельных доменов, geosite/geoip и ext-списков. Маршрутизация трафика после ответа DNS остается в обычных правилах Xray.</span>
        </div>
        <button class="btn secondary ${state.configTesting ? 'is-busy' : ''}" data-action="test" ${state.configTesting || state.configApplying ? 'disabled' : ''}>${state.configTesting ? 'Проверяю...' : 'Проверить черновик'}</button>
      </div>

      <div class="settings-info-grid dns-policy-summary">
        <article><span>Политики</span><strong>${policyCount}</strong><small>${policyServers.length} DNS-серверов с условиями</small></article>
        <article><span>Без условий</span><strong>${unscopedCount}</strong><small>fallback DNS по порядку списка</small></article>
        <article><span>Порядок</span><strong>сверху вниз</strong><small>как во вкладке «Серверы»</small></article>
      </div>

      <div class="settings-warning compact" data-help-fold="1">
        <strong>Как это работает</strong>
        <span>Xray сначала ищет DNS-сервер с совпадением в domains (domain:, geosite:, geoip:, ext:), иначе берёт общий порядок dns.servers.</span>
      </div>

      <div class="ui-bento-grid dns-bento-split">
        <div class="dns-policy-editor">
          <div class="form-row">
            <label>DNS-сервер</label>
            <select id="dnsPolicyServer" ${servers.length ? '' : 'disabled'}>
              ${servers.length ? servers.map((server, index) => {
                const info = describeDnsServer(server);
                return `<option value="${index}" ${index === safeIndex ? 'selected' : ''}>${index + 1}. ${escapeHtml(info.address)}</option>`;
              }).join('') : '<option value="">Сначала добавьте DNS-сервер в Xray</option>'}
            </select>
          </div>
          <div class="form-row dns-policy-domains-row">
            <label>Домены и категории для этого DNS</label>
            <textarea id="dnsPolicyDomains" ${servers.length ? '' : 'disabled'} placeholder="domain:openai.com&#10;geosite:youtube&#10;geoip:ru&#10;ext:&quot;custom.dat:list&quot;">${escapeHtml(editorValue || '')}</textarea>
          </div>
          <div class="dns-policy-actions">
            <button class="btn" data-action="saveDnsPolicy" ${servers.length ? '' : 'disabled'}>Сохранить политику</button>
            <button class="btn secondary" data-action="clearDnsPolicy" ${servers.length ? '' : 'disabled'}>Очистить для DNS</button>
          </div>
        </div>

        <div class="dns-policy-list">
          ${policyServers.map(({ index, info }) => `<article class="dns-policy-row">
            <div class="dns-policy-order">${index + 1}</div>
            <div class="dns-policy-main">
              <strong>${escapeHtml(info.address)}</strong>
              <span>${escapeHtml(info.network || (info.address.trim().toLowerCase().startsWith('https://') ? 'https' : 'dns'))}</span>
            </div>
            <div class="dns-policy-chips">
              ${(info.domains || []).slice(0, 8).map((domain) => `<span class="dns-policy-chip"><small>${escapeHtml(dnsPolicyKind(domain))}</small>${escapeHtml(dnsPolicyDisplay(domain))}</span>`).join('')}
              ${(info.domains || []).length > 8 ? `<span class="dns-policy-chip more">+${info.domains.length - 8}</span>` : ''}
            </div>
            <button class="btn secondary compact" type="button" data-dns-policy-edit="${index}">Править</button>
          </article>`).join('') || '<div class="empty-state compact dns-empty-state"><strong>Пока нет DNS-политик</strong><span>Все DNS-серверы работают как общий список fallback. Добавьте домены или категории слева, чтобы привязать их к конкретному DNS.</span></div>'}
        </div>
      </div>
    </section>
  `;
}

function dnsHostsSection(dns) {
  const hosts = Object.entries(dns.hosts || {});
  return `
    <section class="panel dns-host-panel">
      <div class="panel-title">
        <div><h2>Hosts</h2><span>Локальные подмены доменов из dns.hosts. Удобно для роутера, NAS, Pi-hole и домашних сервисов.</span></div>
        <div class="split-actions">
          <button class="btn secondary ${state.configTesting ? 'is-busy' : ''}" data-action="test" ${state.configTesting || state.configApplying ? 'disabled' : ''}>${state.configTesting ? 'Проверяю...' : 'Проверить черновик'}</button>
        </div>
      </div>
      <div class="ui-bento-grid dns-bento-split">
        <div class="dns-hosts-controls">
          <div class="dns-host-form">
            <div class="form-row">
              <label>Домен</label>
              <input id="dnsHostName" value="${escapeHtml(state.dnsHostName)}" placeholder="example.lan" />
            </div>
            <div class="form-row">
              <label>Значение</label>
              <input id="dnsHostValue" value="${escapeHtml(state.dnsHostValue)}" placeholder="192.168.50.1 или domain:router.lan" />
            </div>
            <button class="btn secondary" data-action="saveDnsHost">${state.dnsHostName ? 'Сохранить host' : 'Добавить host'}</button>
          </div>
          <div class="dns-bootstrap-card">
            <div>
              <strong>Bootstrap для DoH</strong>
              <span>Фиксированные hosts-записи, чтобы Xray не резолвил DoH-пресеты через них же.</span>
            </div>
            <button class="btn secondary compact" data-action="applyDnsBootstrapHosts">Добавить bootstrap</button>
          </div>
        </div>
        <div class="dns-hosts">
          ${hosts
            .map(([host, value]) => `<article class="dns-row dns-host-row">
              <div class="dns-host-main">
                <strong>${escapeHtml(host)}</strong>
                <span>${escapeHtml(Array.isArray(value) ? value.join(', ') : value)}</span>
              </div>
              <span class="dns-host-actions">
                <button class="btn secondary compact" data-dns-host-edit="${escapeHtml(host)}">Править</button>
                <button class="btn secondary compact" data-dns-host-delete="${escapeHtml(host)}">Удалить</button>
              </span>
            </article>`)
            .join('') || '<p class="muted">Локальных host-подмен нет.</p>'}
        </div>
      </div>
    </section>
  `;
}

function dnsCheckSection() {
  return `
    <section class="panel dns-check-panel">
      <div class="panel-title">
        <div><h2>Проверка DNS</h2><span>Проверьте, отвечает ли выбранный DNS-сервер на конкретный домен.</span></div>
      </div>
      <div class="dns-form dns-check-form">
        <div class="form-row">
          <label>DNS-сервер</label>
          <input id="dnsAddress" value="${escapeHtml(state.dnsAddress)}" placeholder="https://dns.google:443/dns-query" />
        </div>
        <div class="form-row">
          <label>Домен для проверки</label>
          <input id="dnsCheckHost" value="${escapeHtml(state.dnsCheckHost)}" placeholder="ya.ru" />
        </div>
        <button class="btn secondary ${state.busyAction === 'checkDns' ? 'is-busy' : ''}" data-action="checkDns" ${state.busyAction === 'checkDns' ? 'disabled' : ''}>${state.busyAction === 'checkDns' ? 'Проверяю...' : 'Проверить DNS'}</button>
      </div>
      ${state.dnsCheckResult ? `<div class="notice dns-check-result">
        Ответ: ${escapeHtml(dnsAnswerText(state.dnsCheckResult))}
        ${state.dnsCheckResult.error ? `<br />Ошибка: ${escapeHtml(state.dnsCheckResult.error)}` : ''}
        ${(state.dnsCheckResult.warnings || []).length ? `<br />Предупреждение: ${escapeHtml(state.dnsCheckResult.warnings.join('; '))}` : ''}
      </div>` : '<p class="muted">Результат появится здесь после проверки.</p>'}
    </section>
  `;
}

function dnsAdvancedSection() {
  const target = state.lanDnsStatus?.xrayTarget || state.lanDnsStatus?.suggestedXrayTarget || `127.0.0.1#${state.dnsInboundPort || '10535'}`;
  const targetTcp = String(target).replace('#', ':');
  return `
    <div class="ui-bento-grid">
      ${dnsModeSection()}
      <section class="panel dns-inbound-panel">
        <div class="panel-title">
          <div><h2>DNS inbound</h2><span>Xray принимает DNS на ${escapeHtml(targetTcp)}, а dnsmasq можно направить на этот порт.</span></div>
          <div class="split-actions">
            <button class="btn secondary ${state.busyAction === 'prepareDnsInbound' ? 'is-busy' : ''}" data-action="prepareDnsInbound" ${state.busyAction === 'prepareDnsInbound' ? 'disabled' : ''}>${state.busyAction === 'prepareDnsInbound' ? 'Готовлю...' : 'Подготовить inbound'}</button>
            <button class="btn warning ${state.configTesting ? 'is-busy' : ''}" data-action="test" ${state.configTesting || state.configApplying ? 'disabled' : ''}>${state.configTesting ? 'Проверяю...' : 'Проверить черновик'}</button>
          </div>
        </div>
        <div class="settings-warning">
          <strong>dnsmasq</strong>
          <span>После применения черновика выберите схему в блоке DNS для LAN: направить dnsmasq на Xray, внешний Pi-hole или вернуть стандартный OpenWrt resolver.</span>
        </div>
      </section>
    </div>
  `;
}

function lanDnsSection() {
  const status = state.lanDnsStatus || {};
  const servers = Array.isArray(status.servers) ? status.servers : [];
  const readiness = status.readiness || {};
  const plan = state.lanDnsPreview || status.plan || null;
  const commands = Array.isArray(plan?.commands) ? plan.commands : [];
  const warnings = Array.isArray(plan?.warnings) ? plan.warnings : [];
  const xrayNeedsReadiness = state.lanDnsMode === 'xray';
  const xrayReady = !xrayNeedsReadiness || readiness.ready;
  const applyDisabled = state.lanDnsSaving || status.available === false || !plan || !xrayReady;
  const current = status.available === false
    ? 'UCI недоступен'
    : status.mode === 'adguard-redirect' ? `${status.routerLan}:${status.adguardHome?.port || 53} · AdGuard Home`
    : servers.length
      ? servers.join(', ')
      : (status.noresolv ? 'серверы не заданы' : 'системный resolv.conf');
  const routerLan = status.routerLan || '192.168.1.1';
  const xrayTarget = status.xrayTarget || status.suggestedXrayTarget || '127.0.0.1#10535';
  const xrayPort = String(xrayTarget).split('#').pop() || '10535';
  const dnsPortConflict = status.dnsPortConflict || readiness.udpConflict;
  const conflictOwner = status.dnsPortConflictOwner || readiness.udpOwner || '';
  const suggestedTarget = status.suggestedXrayTarget || '127.0.0.1#10535';
  const adguard = status.adguardHome || {};
  const adguardFound = Boolean(adguard.available || adguard.configPath);
  const adguardRunning = Boolean(adguard.running);
  const adguardUsesXray = Boolean(adguard.usesXray);
  const adguardLocalTarget = adguard.recommendedLocal || `127.0.0.1:${xrayPort}`;
  const adguardLanTarget = adguard.recommendedLan || `${routerLan}:${xrayPort}`;
  const adguardPort = Number(adguard.port || 53) || 53;
  const adguardHost = !adguard.bindHost || ['0.0.0.0', '::', '[::]'].includes(String(adguard.bindHost)) ? '127.0.0.1' : String(adguard.bindHost);
  const dns = dnsConfig();
  const adguardAfterActive = Boolean((dns.servers || []).some((server) => {
    if (typeof server === 'string') return server === `${adguardHost}:${adguardPort}` || server === adguardHost;
    return String(server?.address || '') === adguardHost && Number(server?.port || 53) === adguardPort;
  }));
  const adguardBeforeActive = adguardUsesXray && !adguardAfterActive;
  const adguardDisabledActive = !adguardAfterActive && !adguardBeforeActive;
  const adguardSummary = adguardFound
    ? adguard.dnsPath === 'doh-direct' ? 'DoH напрямую' : adguard.dnsPath === 'doh-vpn' ? 'DoH через Xray' : adguardUsesXray
      ? 'смотрит в Xray'
      : adguardRunning
        ? 'запущен'
        : 'найден, остановлен'
    : 'не найден';
  const draftMode = state.lanDnsMode || 'xray';
  const draftTarget = draftMode === 'xray'
    ? xrayTarget
    : draftMode === 'upstream'
      ? (state.lanDnsUpstream || 'адрес Pi-hole/AdGuard/DNS не задан')
      : 'системные настройки OpenWrt';
  const draftUpstream = String(state.lanDnsUpstream || '').trim();
  const currentMatchesDraft = status.mode === draftMode && (
    draftMode !== 'upstream' ||
    (draftUpstream && (
      servers.includes(draftUpstream) ||
      servers.includes(draftUpstream.includes('#') ? draftUpstream : `${draftUpstream}#53`)
    ))
  );
  return `
    <section class="panel settings-section lan-dns-panel">
      <div class="panel-title">
        <div>
          <h2>DNS домашних устройств</h2>
          <span>Выберите, куда роутер будет отправлять DNS-запросы телефонов, компьютеров, телевизоров и других LAN-клиентов.</span>
        </div>
      </div>
      <div class="lan-dns-current ${currentMatchesDraft ? 'ok' : 'warn'}">
        <span class="lan-dns-current-icon">${currentMatchesDraft ? '✓' : '!'}</span>
        <div class="lan-dns-current-main">
          <span>Сейчас используется</span>
          <strong>${escapeHtml(lanDnsModeLabel(status.mode))}</strong>
          <small>${escapeHtml(current)}</small>
        </div>
        <div class="lan-dns-current-state">
          <strong>${currentMatchesDraft ? 'Настройки применены' : 'Есть неприменённые изменения'}</strong>
          <span>${currentMatchesDraft ? 'Устройства уже используют выбранную схему.' : `Выбрано: ${escapeHtml(lanDnsModeLabel(draftMode))} · ${escapeHtml(draftTarget)}`}</span>
        </div>
      </div>
      <div class="advanced-grid three lan-dns-modes">
        <button type="button" class="advanced-card ${state.lanDnsMode === 'xray' ? 'active' : ''}" data-lan-dns-mode="xray">
          <small>Рекомендуется</small>
          <strong>DNS через Xray</strong>
          <span>Все устройства используют DNS-серверы и правила, настроенные в RuOpenRay.</span>
        </button>
        <button type="button" class="advanced-card ${state.lanDnsMode === 'upstream' ? 'active' : ''}" data-lan-dns-mode="upstream">
          <small>Отдельный фильтр</small>
          <strong>Pi-hole, AdGuard или свой DNS</strong>
          <span>Роутер передаёт запросы на указанный DNS-сервер в локальной сети.</span>
        </button>
        <button type="button" class="advanced-card ${state.lanDnsMode === 'system' ? 'active' : ''}" data-lan-dns-mode="system">
          <small>Без RuOpenRay</small>
          <strong>Обычный DNS OpenWrt</strong>
          <span>Вернуть стандартные DNS-настройки интернет-подключения роутера.</span>
        </button>
      </div>
      ${state.lanDnsMode === 'upstream' ? `<div class="lan-dns-upstream-form">
        <div class="form-row">
          <label>Адрес Pi-hole, AdGuard или другого DNS</label>
          <input id="lanDnsUpstream" value="${escapeHtml(state.lanDnsUpstream)}" placeholder="192.168.50.10 или 192.168.50.10#53" />
          <small>Если порт не указан, RuOpenRay использует 53.</small>
        </div>
      </div>` : ''}
      <div class="lan-dns-action-bar ${currentMatchesDraft ? 'ok' : 'warn'}">
        <div>
          <span>Выбранная схема</span>
          <strong>${escapeHtml(lanDnsModeLabel(draftMode))}</strong>
          <small>${escapeHtml(draftTarget)}</small>
        </div>
        <div class="split-actions">
          <button class="btn secondary ${state.lanDnsSaving && state.busyAction === 'previewLanDnsUpstream' ? 'is-busy' : ''}" data-action="previewLanDnsUpstream" ${state.lanDnsSaving || status.available === false ? 'disabled' : ''}>${state.lanDnsSaving && state.busyAction === 'previewLanDnsUpstream' ? 'Проверяю...' : 'Проверить изменения'}</button>
          <button class="btn warning ${state.lanDnsSaving && state.busyAction === 'applyLanDnsUpstream' ? 'is-busy' : ''}" data-action="applyLanDnsUpstream" ${applyDisabled ? 'disabled' : ''}>${state.lanDnsSaving && state.busyAction === 'applyLanDnsUpstream' ? 'Применяю...' : 'Применить'}</button>
        </div>
      </div>
      ${state.lanDnsMode === 'upstream' && !draftUpstream ? `<div class="settings-warning"><strong>Нужен адрес DNS</strong><span>Укажите IP-адрес Pi-hole, AdGuard или другого сервера, затем проверьте изменения.</span></div>` : ''}
      ${xrayNeedsReadiness && !readiness.ready ? `<div class="settings-warning"><strong>DNS через Xray пока не готов</strong><span>Сначала подготовьте DNS inbound, примените конфигурацию Xray и убедитесь, что порт ${escapeHtml(readiness.targetTCP || xrayTarget.replace('#', ':'))} слушает. Кнопка применения заблокирована, чтобы не оставить LAN без DNS.</span></div>` : ''}

      <details class="lan-dns-details" data-details-key="lan-dns-technical" ${dnsPortConflict || (xrayNeedsReadiness && !readiness.ready) ? 'open' : ''}>
        <summary>
          <span><strong>Технические параметры</strong><em>Порт Xray DNS, состояние компонентов и команды OpenWrt</em></span>
          <b>${readiness.ready && !dnsPortConflict ? 'Всё готово' : 'Нужна проверка'}</b>
        </summary>
        <div class="lan-dns-details-body">
          <div class="settings-info-grid">
            <article><span>Upstream dnsmasq</span><strong>${escapeHtml(current)}</strong></article>
            <article><span>Адрес роутера</span><strong>${escapeHtml(routerLan)}</strong></article>
            <article><span>Xray DNS inbound</span><strong>${escapeHtml(xrayTarget)}</strong></article>
            <article><span>Черновик</span><strong>${escapeHtml(lanDnsModeLabel(draftMode))}</strong><small>${escapeHtml(draftTarget)}</small></article>
          </div>
          <div class="lan-dns-technical-form">
            <div class="form-row">
              <label>Порт DNS inbound Xray</label>
              <input id="dnsInboundPort" type="number" min="1024" max="65535" value="${escapeHtml(state.dnsInboundPort || xrayPort || '10535')}" placeholder="10535" />
              <small>По умолчанию 10535. Порт 5353 на OpenWrt часто занят mDNS.</small>
            </div>
            <label class="settings-check compact ${state.lanDnsRestart ? 'active' : ''}">
              <input id="lanDnsRestart" type="checkbox" ${state.lanDnsRestart ? 'checked' : ''} />
              <span><strong>Перезапустить dnsmasq</strong><em>Новые настройки начнут работать сразу после применения.</em></span>
            </label>
          </div>
          <div class="lan-dns-readiness">
            <article class="${readiness.inbound ? 'ok' : 'warn'}"><span>DNS inbound</span><strong>${readiness.inbound ? 'готов' : 'не найден'}</strong></article>
            <article class="${readiness.outbound ? 'ok' : 'warn'}"><span>dns-out</span><strong>${readiness.outbound ? 'готов' : 'не найден'}</strong></article>
            <article class="${readiness.rule ? 'ok' : 'warn'}"><span>Маршрут DNS</span><strong>${readiness.rule ? 'готов' : 'не найден'}</strong></article>
            <article class="${dnsPortConflict ? 'warn' : (readiness.port ? 'ok' : 'warn')}"><span>Порт ${escapeHtml(xrayPort)}</span><strong>${dnsPortConflict ? 'занят' : (readiness.port ? 'слушает' : 'закрыт')}</strong></article>
          </div>
          ${commands.length ? `<div class="lan-dns-preview"><strong>Будет выполнено</strong><pre>${escapeHtml(commands.join('\n'))}</pre></div>` : '<p class="muted">Нажмите «Проверить изменения», чтобы увидеть точные команды до применения.</p>'}
          ${warnings.length ? `<div class="settings-warning"><strong>Важно</strong><span>${escapeHtml(warnings.join(' '))}</span></div>` : ''}
          ${dnsPortConflict ? `<div class="settings-warning"><strong>Порт DNS занят</strong><span>UDP ${escapeHtml(xrayTarget)} уже держит ${escapeHtml(conflictOwner || 'другой процесс')}. RuOpenRay предложит запасной порт ${escapeHtml(suggestedTarget)}.</span></div>` : ''}
          <div class="toolbar">
            <button class="btn secondary ${state.busyAction === 'prepareDnsInbound' ? 'is-busy' : ''}" data-action="prepareDnsInbound" ${state.busyAction === 'prepareDnsInbound' ? 'disabled' : ''}>${state.busyAction === 'prepareDnsInbound' ? 'Готовлю...' : 'Подготовить DNS inbound'}</button>
          </div>
        </div>
      </details>

      <details class="lan-dns-details" data-details-key="lan-dns-adguard">
        <summary>
          <span><strong>AdGuard Home</strong><em>Необязательная совместимость и порядок обработки запросов</em></span>
          <b>${escapeHtml(adguardSummary)}</b>
        </summary>
        <div class="lan-dns-details-body">
          ${['doh-vpn', 'doh-direct'].includes(adguard.dnsPath) ? `<div class="settings-warning ok"><strong>${adguard.dnsPath === 'doh-direct' ? 'DoH напрямую' : 'DoH через Xray'}</strong><span>${escapeHtml(adguard.hint)}</span></div>` : `<div class="settings-warning">
            <strong>Как избежать DNS-петли</strong>
            <span>Если AdGuard находится на роутере, укажите в нём upstream ${escapeHtml(adguardLocalTarget)}. Для отдельного устройства используйте ${escapeHtml(adguardLanTarget)}.</span>
          </div>`}
          ${adguardFound && !['doh-vpn', 'doh-direct'].includes(adguard.dnsPath) ? `<div class="settings-warning ${adguardUsesXray ? 'ok' : ''}"><strong>${adguardUsesXray ? 'AdGuard Home уже совместим' : 'AdGuard Home найден'}</strong><span>${escapeHtml(adguard.hint || `В AdGuard Home upstream DNS укажите ${adguardLocalTarget}.`)}</span></div>` : ''}
          ${['doh-vpn', 'doh-direct'].includes(adguard.dnsPath) ? '<p class="muted">Управление фильтрацией доступно на вкладке «Рекламорезка».</p>' : `<div class="advanced-grid three adguard-compat-modes">
            <article class="advanced-card ${adguardAfterActive ? 'active' : ''}">
              <strong>AdGuard после Xray</strong>
              <span>Xray видит домены первым, затем AdGuard фильтрует ответы.</span>
              <button class="btn secondary ${state.busyAction === 'prepareAdguardAfterXray' ? 'is-busy' : ''}" data-action="prepareAdguardAfterXray" ${state.busyAction === 'prepareAdguardAfterXray' || !adguardRunning ? 'disabled' : ''}>${state.busyAction === 'prepareAdguardAfterXray' ? 'Готовлю...' : 'Подготовить Xray → AdGuard'}</button>
            </article>
            <article class="advanced-card ${adguardBeforeActive ? 'active' : ''}">
              <strong>AdGuard перед Xray</strong>
              <span>AdGuard сохраняет статистику клиентов и передаёт запросы в Xray.</span>
              <button class="btn secondary ${state.busyAction === 'prepareAdguardBeforeXray' ? 'is-busy' : ''}" data-action="prepareAdguardBeforeXray" ${state.busyAction === 'prepareAdguardBeforeXray' ? 'disabled' : ''}>${state.busyAction === 'prepareAdguardBeforeXray' ? 'Готовлю...' : 'Подготовить AdGuard → Xray'}</button>
            </article>
            <article class="advanced-card ${adguardDisabledActive ? 'active' : ''}">
              <strong>Не использовать AdGuard</strong>
              <span>Оставить DNS-серверы Xray без локальной фильтрации AdGuard.</span>
              <button class="btn secondary ${state.busyAction === 'disableAdguardCompat' ? 'is-busy' : ''}" data-action="disableAdguardCompat" ${state.busyAction === 'disableAdguardCompat' ? 'disabled' : ''}>${state.busyAction === 'disableAdguardCompat' ? 'Отключаю...' : 'Не использовать AdGuard'}</button>
            </article>
          </div>`}
        </div>
      </details>
    </section>
  `;
}

function dnsPanel() {
  const dns = dnsConfig();
  const stats = dnsStats();
  const protectedCount = stats.doh + stats.tcp;
  const hasDns = stats.servers > 0;
  const dnsMode = currentDnsMode();
  const adguardVpn = state.lanDnsStatus?.adguardLanActive && state.lanDnsStatus?.adguardHome?.dnsPath === 'doh-vpn';
  const adguardDirect = state.lanDnsStatus?.adguardLanActive && state.lanDnsStatus?.adguardHome?.dnsPath === 'doh-direct';
  const lanMode = lanDnsModeLabel(state.lanDnsStatus?.mode || state.lanDnsMode);
  const serverCountForm = stats.servers % 100 >= 11 && stats.servers % 100 <= 14
    ? 'серверов'
    : stats.servers % 10 === 1
      ? 'сервер'
      : stats.servers % 10 >= 2 && stats.servers % 10 <= 4
        ? 'сервера'
        : 'серверов';
  const dnsGroups = [
    {
      label: 'Основное',
      tabs: [
        ['servers', 'DNS-серверы'],
        ['lan', 'DNS устройств'],
        ['adguard', 'Рекламорезка'],
        ['guard', 'Проверка и защита']
      ]
    },
    {
      label: 'Дополнительно',
      tabs: [
        ['policies', 'Для доменов'],
        ['hosts', 'Локальные имена'],
        ['advanced', 'Дополнительно']
      ]
    }
  ];
  const dnsTabs = dnsGroups.flatMap((group) => group.tabs);
  const view = dnsTabs.some(([value]) => value === state.dnsView) ? state.dnsView : 'servers';
  const views = {
    servers: () => dnsServersSection(dns),
    policies: () => dnsPoliciesSection(dns),
    hosts: () => dnsHostsSection(dns),
    lan: lanDnsSection,
    adguard: () => adguardSection(state, escapeHtml),
    guard: () => dnsLeakChecklist(dns, stats),
    advanced: dnsAdvancedSection
  };
  return `
    <section class="route-hero dns-hero">
      <div class="dns-hero-copy">
        <span class="dns-hero-kicker">Состояние DNS</span>
        <h2>${adguardDirect ? 'DNS устройств через AdGuard и DoH' : adguardVpn ? 'DNS устройств через AdGuard и Xray' : hasDns ? (protectedCount ? 'Защищённый DNS настроен' : 'DNS настроен без шифрования') : 'DNS ещё не настроен'}</h2>
        <p>${adguardDirect ? 'AdGuard фильтрует рекламу и отправляет DNS напрямую по HTTPS. DNS продолжает работать при остановке VPN; DNS-серверам не нужен bootstrap через Xray.' : adguardVpn ? 'AdGuard фильтрует рекламу, DoH передаёт DNS в Xray. Маршрут через VPN выбирают активные правила Xray. Имена VPN-серверов используют отдельный защищённый bootstrap.' : hasDns
          ? `Xray использует ${stats.servers} ${serverCountForm}. ${protectedCount ? `${protectedCount} из них работают через DoH или TCP.` : 'Добавьте DoH, чтобы DNS-запросы не уходили открытым UDP/53.'}`
          : 'Выберите готовый защищённый DNS или добавьте свой сервер. Изменения сначала сохраняются в черновике Xray.'}</p>
      </div>
      <div class="dns-overview">
        <article class="${hasDns ? 'is-ok' : 'is-warn'}"><span>Серверы Xray</span><strong>${stats.servers || 'Нет'}</strong></article>
        <article class="${protectedCount ? 'is-ok' : 'is-warn'}"><span>Защищённые</span><strong>${protectedCount}</strong></article>
        <article><span>DNS устройств</span><strong>${escapeHtml(lanMode)}</strong></article>
        <article><span>Режим Xray</span><strong>${escapeHtml(dnsMode === 'fakedns' ? 'FakeDNS' : 'Обычный')}</strong></article>
      </div>
    </section>

    <section class="routing-nav-panel dns-nav-panel">
      <div class="settings-subnav-groups" role="tablist" aria-label="Подменю DNS">
        ${dnsGroups.map((group) => `
          <div class="settings-subnav-group" role="presentation">
            <span>${escapeHtml(group.label)}</span>
            <div class="settings-subnav" role="presentation">
              ${group.tabs.map(([value, label]) => `<button type="button" role="tab" aria-selected="${view === value ? 'true' : 'false'}" class="${view === value ? 'active' : ''}" data-dns-view="${value}">${label}</button>`).join('')}
            </div>
          </div>
        `).join('')}
      </div>
    </section>

    ${views[view]()}
  `;
}

  return {
    dnsPanel,
  };
}
