import { proxyDisplayName } from './proxy-label.js';

export function warpPanelView({ state, proxyOutbounds = [], escapeHtml }) {
  const status = state?.warpStatus || {};
  const configured = Boolean(status.configured);
  const outboundPresent = Boolean(status.outboundPresent) || Boolean(
    Array.isArray(state?.config?.outbounds) && state.config.outbounds.some((item) => item?.tag === 'out-warp')
  );
  const loading = Boolean(state?.warpLoading);
  const error = String(state?.warpError || '');
  const privacy = Boolean(state?.privacyMode);
  const dialer = String(state?.warpDialerProxy ?? status.dialerProxy ?? '');
  const endpoint = String(state?.warpEndpoint || status.endpoint || status.defaultEndpoint || 'engage.cloudflareclient.com:2408');
  const mtu = String(state?.warpMtu || status.mtu || status.defaultMtu || 1280);
  const maskKey = (val) => {
    const s = String(val || '');
    if (!s) return '—';
    if (privacy) return 'скрыто';
    return s.length > 16 ? `${s.slice(0, 8)}…${s.slice(-6)}` : s;
  };
  const chainCandidates = (proxyOutbounds || []).filter((item) => item?.tag && item.tag !== 'out-warp');

  return `<section class="panel warp-panel">
    <div class="panel-title">
      <div>
        <h2>Cloudflare WARP <span class="action-scope-badge is-draft">Выход out-warp</span></h2>
        <span>Чистый IP Cloudflare для ChatGPT, банков и сервисов с капчей — напрямую или цепочкой <code>VPN → WARP</code> через ваш прокси.</span>
      </div>
      <div class="split-actions">
        <button type="button" class="btn primary ${loading ? 'is-busy' : ''}" data-action="registerWarp" ${loading ? 'disabled' : ''}>${loading ? 'Регистрирую…' : configured ? 'Перевыпустить ключи WARP' : 'Получить ключи WARP'}</button>
        ${configured ? `<button type="button" class="btn secondary" data-action="applyWarpOutboundDraft" ${loading ? 'disabled' : ''}>${outboundPresent ? 'Обновить out-warp в черновике' : 'Добавить out-warp в черновик'}</button>` : ''}
      </div>
    </div>

    ${error ? `<div class="settings-warning compact danger"><strong>Ошибка WARP</strong><span>${escapeHtml(error)}</span>${!state?.warpFormSynced ? `<button type="button" class="btn secondary compact" data-action="refreshWarpStatus" ${loading ? 'disabled' : ''}>Повторить загрузку</button>` : ''}</div>` : ''}

    <div class="warp-status-grid">
      <article class="warp-kpi ${configured ? 'is-ok' : ''}">
        <span>Профиль WARP</span>
        <strong>${configured ? `Готов (${escapeHtml(status.accountType || 'free')})` : 'Не настроен'}</strong>
        <small>${configured ? `IPv4: ${escapeHtml(privacy ? 'скрыто' : (status.addressV4 || '—'))}` : 'Нажмите «Получить ключи WARP» для авторегистрации X25519'}</small>
      </article>
      <article class="warp-kpi ${outboundPresent ? 'is-ok' : ''}">
        <span>Выход в Xray</span>
        <strong>${outboundPresent ? 'out-warp добавлен' : 'Не добавлен'}</strong>
        <small>${outboundPresent ? 'Можно выбрать в любом правиле маршрутизации' : 'Добавьте в черновик Xray и примените изменения'}</small>
      </article>
      <article class="warp-kpi">
        <span>Режим подключения</span>
        <strong>${dialer ? `Цепочка → ${escapeHtml(privacy ? 'Сервер' : proxyDisplayName(dialer, state?.serverMeta?.[dialer]))}` : 'Прямой WARP'}</strong>
        <small>${dialer ? 'Трафик идёт через ваш VPN, а выходит в интернет через чистый IP WARP' : 'Напрямую к endpoint Cloudflare (если UDP не режется провайдером)'}</small>
      </article>
      <article class="warp-kpi">
        <span>Endpoint / MTU</span>
        <strong>${escapeHtml(privacy ? 'скрыто' : endpoint)}</strong>
        <small>MTU ${escapeHtml(mtu)}${!privacy && Array.isArray(status.reserved) && status.reserved.length === 3 ? ` · reserved [${status.reserved.join(', ')}]` : ''}</small>
      </article>
    </div>

    <div class="warp-chain-card">
      <div class="form-row">
        <label for="warpDialerProxy">Транспортный прокси для цепочки (dialerProxy)</label>
        <select id="warpDialerProxy">
          <option value="" ${!dialer ? 'selected' : ''}>Прямой WARP (без промежуточного VPN)</option>
          ${chainCandidates.map((item, idx) => {
            const tag = item.tag;
            const label = privacy ? `Сервер #${idx + 1}` : proxyDisplayName(tag, state?.serverMeta?.[tag]);
            return `<option value="${escapeHtml(tag)}" ${dialer === tag ? 'selected' : ''}>Через ${escapeHtml(label)} (${escapeHtml(String(item.protocol || '').toUpperCase())})</option>`;
          }).join('')}
        </select>
        <small>Рекомендуется выбрать ваш VLESS/Reality сервер — тогда провайдер не видит WireGuard, а сайты видят чистый IP Cloudflare WARP.</small>
      </div>
      ${configured ? `<div class="warp-chain-actions">
        <button type="button" class="btn primary compact" data-action="applyWarpOutboundDraft" ${loading ? 'disabled' : ''}>Применить режим к out-warp</button>
        <button type="button" class="btn danger secondary compact" data-action="deleteWarp" ${loading ? 'disabled' : ''}>Удалить профиль WARP</button>
      </div>` : ''}
    </div>

    <details class="warp-manual-box" data-details-key="warpManual" ${state?.openDetails?.warpManual ? 'open' : ''}>
      <summary><span><strong>Ручной импорт / настройка параметров WARP</strong><em>Для собственных ключей WARP+, Zero Trust или смены endpoint/MTU</em></span><b>Открыть</b></summary>
      <div class="warp-manual-grid">
        <div class="form-row">
          <label for="warpEndpoint">Endpoint (host:port)</label>
          <input id="warpEndpoint" value="${privacy ? '' : escapeHtml(endpoint)}" ${privacy ? 'disabled' : ''} placeholder="engage.cloudflareclient.com:2408" />
        </div>
        <div class="form-row">
          <label for="warpMtu">MTU</label>
          <input id="warpMtu" type="number" min="1000" max="1500" value="${escapeHtml(mtu)}" />
        </div>
        <div class="form-row">
          <label for="warpPrivateKey">PrivateKey (оставьте пустым, чтобы сохранить текущий)</label>
          <input id="warpPrivateKey" type="password" value="${escapeHtml(state?.warpPrivateKey || '')}" placeholder="${configured ? 'Сохранён на роутере' : 'base64 X25519 private key'}" />
        </div>
        <div class="form-row">
          <label for="warpPeerPublicKey">Peer PublicKey</label>
          <input id="warpPeerPublicKey" value="${escapeHtml(privacy ? '' : (state?.warpFormSynced ? (state.warpPeerPublicKey || '') : (state?.warpPeerPublicKey || status.peerPublicKey || 'bmXOC+F1FxEMF9dyiK2H5/1SUtzH0JuVo51h2wPfgyo=')))}" placeholder="bmXOC+F1FxEMF9dyiK2H5/1SUtzH0JuVo51h2wPfgyo=" />
        </div>
        <div class="form-row">
          <label for="warpAddressV4">Внутренний IPv4</label>
          <input id="warpAddressV4" value="${escapeHtml(privacy ? '' : (state?.warpFormSynced ? (state.warpAddressV4 || '') : (state?.warpAddressV4 || status.addressV4 || '172.16.0.2/32')))}" placeholder="172.16.0.2/32" />
        </div>
        <div class="form-row">
          <label for="warpAddressV6">Внутренний IPv6 (необязательно)</label>
          <input id="warpAddressV6" value="${escapeHtml(privacy ? '' : (state?.warpFormSynced ? (state.warpAddressV6 || '') : (state?.warpAddressV6 || status.addressV6 || '')))}" placeholder="2606:4700:110::2/128" />
        </div>
        <div class="form-row">
          <label for="warpReserved">Reserved bytes (например: 12, 34, 56 или client_id)</label>
          <input id="warpReserved" value="${escapeHtml(privacy ? '' : (state?.warpFormSynced ? (state.warpReserved || '') : (state?.warpReserved || (Array.isArray(status.reserved) ? status.reserved.join(', ') : ''))))}" placeholder="12, 34, 56" />
        </div>
        ${configured ? `<div class="warp-key-summary"><span>PublicKey: <code>${escapeHtml(maskKey(status.publicKey))}</code></span></div>` : ''}
      </div>
      <div class="modal-actions">
        <button type="button" class="btn secondary" data-action="saveWarpConfig" ${loading ? 'disabled' : ''}>Сохранить параметры WARP</button>
      </div>
    </details>
  </section>`;
}
