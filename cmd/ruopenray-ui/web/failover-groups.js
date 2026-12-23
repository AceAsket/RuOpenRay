export function groupControls(state, settings, runtime, esc) {
  const outs = (state.config?.outbounds || []).filter(o => o?.tag);
  const servers = outs.filter(o => ['vless', 'trojan', 'shadowsocks', 'vmess', 'hysteria', 'hysteria2', 'wireguard', 'socks', 'http'].includes(o.protocol));
  const groups = settings.groups || [];
  const balancers = (state.config?.routing?.balancers || []).filter(b => {
    const tag = b?.selector?.[0];
    return b?.tag && b.selector?.length === 1 && tag && !b.fallbackTag && (!b.strategy?.type || b.strategy.type === 'random')
      && servers.some(o => o.tag === tag) && outs.filter(o => o.tag.startsWith(tag)).length === 1;
  });
  const tags = [...new Set([...groups.map(g => g.balancerTag), ...balancers.map(b => b.tag)])];
  if (!tags.length) return '';
  const label = tag => {
    const index = servers.findIndex(s => s.tag === tag);
    if (state.privacyMode) return index >= 0 ? 'Сервер ' + (index + 1) : 'Сервер';
    const name = state.serverMeta?.[tag]?.label;
    return esc(name ? name + ' · ' + tag : tag);
  };
  return `<div class="vpn-groups"><h3>Независимые группы VPN</h3>
    <p>Выберите резервы в порядке приоритета. После первой успешной проверки фаворита начинается отсчёт 5 минут. Сбой обнуляет таймер. Если резервов нет ни в одной группе, работает режим одной подписки.</p>
    ${tags.map((tag, i) => {
      const fav = balancers.find(b => b.tag === tag)?.selector[0];
      const choices = groups.find(g => g.balancerTag === tag)?.reserves || [];
      const live = Object.hasOwn(runtime.groups || {}, tag) ? runtime.groups[tag] : null;
      const status = live?.active ? 'Сейчас ' + label(live.active) : 'Нет данных проверки';
      return `<section class="vpn-group">
        <h4>${state.privacyMode ? 'Группа ' + (i + 1) : esc(tag)}</h4>
        ${fav ? `<div>Фаворит · ${label(fav)}</div>` : '<div class="error">Проверьте балансировщик в активном профиле</div>'}
        ${choices.length ? `<strong>${status}</strong>
          <small>Ошибок подряд · ${esc(live?.consecutiveFails ?? 0)} · Переключений · ${esc(live?.switchesTotal ?? 0)}</small>
          ${live?.active && live.active !== fav && live.favoriteOk ? `<small>Восстановление фаворита · ${esc(live.stableSec ?? 0)} из 300 сек</small>` : ''}
          ${live?.lastError ? `<small class="error">${esc(state.privacyMode ? 'Ошибка проверки группы' : live.lastError)}</small>` : ''}` : ''}
        ${[...choices, ...(choices.length < 8 ? [''] : [])].map((current, position) => {
          const options = servers.filter(o => o.tag !== fav && (current || !choices.includes(o.tag)));
          if (!current && (!options.length || !fav)) return '';
          return `<label class="vpn-group-choice"><span>${current ? 'Резерв ' + (position + 1) : 'Добавить'}</span>
            <select data-vpn-group="${esc(tag)}" data-priority="${position}">
              <option value="">${current ? 'Убрать из резерва' : 'Выберите сервер'}</option>
              ${current && !options.some(o => o.tag === current) ? `<option value="${esc(current)}" selected>Недоступен · ${label(current)}</option>` : ''}
              ${options.map(o => `<option value="${esc(o.tag)}" ${current === o.tag ? 'selected' : ''}>${label(o.tag)}</option>`).join('')}
            </select></label>`;
        }).join('')}
      </section>`;
    }).join('')}
    <small>При полном перезапуске Xray группы стартуют с фаворитов. Отключение контроля останавливает проверки и оставляет текущий выбор до перезапуска Xray.</small></div>`;
}

export function changeReserve(groups, tag, position, value) {
  const next = groups.map(g => ({ ...g, reserves: [...g.reserves] }));
  let group = next.find(g => g.balancerTag === tag);
  if (!group) {
    group = { balancerTag: tag, reserves: [] };
    next.push(group);
  }
  if (value) {
    const previous = group.reserves.indexOf(value);
    if (previous !== -1) group.reserves[previous] = group.reserves[position];
    group.reserves[position] = value;
  } else group.reserves.splice(position, 1);
  return next.filter(g => g.reserves.length);
}
