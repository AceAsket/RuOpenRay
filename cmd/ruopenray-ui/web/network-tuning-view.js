export function networkTuningPanelView({ state, escapeHtml }) {
  const tuning = state.networkTuning || {};
  const cfg = state.networkTuningDraft || tuning.config || {};
  const availCC = Array.isArray(tuning.availableCongestionControls) ? tuning.availableCongestionControls : [];
  const ccChoices = ['', ...new Set([...availCC, 'bbr'])];
  const cakeOK = tuning.cakeAvailable === true;
  const tcOK = tuning.tcAvailable === true;
  const sqmMode = cfg.sqmMode || 'off';
  const tfoRaw = cfg.tcpFastOpen ?? -1;
  const tfoVal = Number(tfoRaw);
  const foreignActive = tuning.foreignQdisc === true && !cfg.sqmManaged;
  const detectedIface = tuning.detectedInterface || '';
  const targetIface = tuning.targetInterface || detectedIface || 'auto';
  return `
    <section class="panel settings-section">
      <div class="panel-title">
        <div>
          <div class="panel-heading-line">
            <h2>Сеть: SQM (fq_codel / CAKE), TCP BBR и Fast Open</h2>
            <span class="action-scope-badge is-live">Применяется сразу</span>
          </div>
          <span>Сохранение TCP и SQM разделено: изменение BBR/TFO не затрагивает очереди на WAN.</span>
        </div>
        <div class="split-actions">
          <button type="button" class="btn secondary ${state.networkTuningSaving ? 'is-busy' : ''}" data-network-tuning-save-tcp ${state.networkTuningSaving || tuning.available === false ? 'disabled' : ''}>Применить TCP</button>
          <button type="button" class="btn warning ${state.networkTuningSaving ? 'is-busy' : ''}" data-network-tuning-save-sqm ${state.networkTuningSaving || tuning.available === false ? 'disabled' : ''}>Применить SQM</button>
        </div>
      </div>

      <div class="settings-info-grid">
        <article><span>TCP CC</span><strong>${escapeHtml(tuning.currentCongestionControl || '—')}</strong><small>${escapeHtml(availCC.length ? `доступны: ${availCC.join(', ')}` : 'нет данных')}</small></article>
        <article><span>Default qdisc</span><strong>${escapeHtml(tuning.currentDefaultQdisc || '—')}</strong><small>${escapeHtml(cakeOK ? 'CAKE поддерживается' : 'CAKE не установлен')}</small></article>
        <article><span>TCP Fast Open</span><strong>${escapeHtml(String(tuning.currentTcpFastOpen ?? '—'))}</strong><small>0=выкл · 3=клиент+сервер</small></article>
        <article><span>WAN-интерфейс</span><strong>${escapeHtml(detectedIface || 'auto')}</strong><small>${escapeHtml(cfg.sqmManaged ? `управляет панель: ${cfg.sqmManagedInterface || targetIface}` : foreignActive ? 'сторонний qdisc' : tcOK ? 'tc найден' : 'tc не найден')}</small></article>
      </div>

      <div class="settings-maintenance">
        <div class="settings-field">
          <label>Алгоритм TCP (Congestion Control)</label>
          <select id="tuningCongestionControl">
            ${ccChoices.map((cc) => {
              const missing = cc === 'bbr' && !availCC.includes('bbr');
              const label = !cc ? 'Не менять (системный)' : missing ? 'bbr (нужен kmod-tcp-bbr)' : cc;
              return `<option value="${escapeHtml(cc)}" ${(cfg.congestionControl || '') === cc ? 'selected' : ''} ${missing ? 'disabled' : ''}>${escapeHtml(label)}</option>`;
            }).join('')}
          </select>
        </div>

        <div class="settings-field">
          <label>TCP Fast Open</label>
          <select id="tuningTcpFastOpen">
            ${[
              [-1, 'Не менять (системный)'],
              [0, '0 — выключен'],
              [1, '1 — только клиент'],
              [2, '2 — только сервер'],
              [3, '3 — клиент и сервер']
            ].map(([val, label]) => `<option value="${val}" ${tfoVal === val ? 'selected' : ''}>${escapeHtml(label)}</option>`).join('')}
          </select>
        </div>

        <div class="settings-field">
          <label>SQM на WAN (egress)</label>
          <select id="tuningSqmMode">
            <option value="off" ${sqmMode === 'off' ? 'selected' : ''}>Выключен (снимает только очередь панели)</option>
            <option value="fq_codel" ${sqmMode === 'fq_codel' ? 'selected' : ''} ${tcOK ? '' : 'disabled'}>fq_codel${tcOK ? '' : ' (нужен tc)'}</option>
            <option value="cake" ${sqmMode === 'cake' ? 'selected' : ''} ${tcOK && cakeOK ? '' : 'disabled'}>CAKE${tcOK && cakeOK ? '' : ' (нужен kmod-sched-cake)'}</option>
          </select>
        </div>

        <div class="settings-field">
          <label>Интерфейс SQM (пусто = авто ${escapeHtml(detectedIface || '—')})</label>
          <input id="tuningSqmInterface" value="${escapeHtml(cfg.sqmInterface || '')}" placeholder="${escapeHtml(detectedIface || 'eth1')}" />
        </div>

        <div class="settings-field">
          <label>CAKE лимит отдачи, кбит/с</label>
          <input id="tuningSqmUploadKbps" type="number" min="0" value="${escapeHtml(String(cfg.sqmUploadKbps ?? 0))}" ${sqmMode === 'cake' ? '' : 'disabled'} />
        </div>

        <div class="settings-field">
          <label>Лимит загрузки (ingress)</label>
          <input id="tuningSqmDownloadKbps" type="text" value="Не поддерживается" disabled />
        </div>
      </div>

      ${foreignActive && sqmMode !== 'off' ? `<label class="settings-check compact"><input id="tuningConfirmReplaceForeign" type="checkbox" ${cfg.confirmReplaceForeign ? 'checked' : ''} /><span><strong>Заменить стороннюю очередь на ${escapeHtml(targetIface)}</strong><em>Сейчас действует неуправляемый qdisc — без подтверждения он не будет изменён.</em></span></label>` : ''}
      ${tuning.activeQdisc ? `<small class="muted">${escapeHtml(tuning.activeQdisc)}</small>` : ''}
      <small class="muted">SQM применяется к текущему WAN; при смене/перезапуске интерфейса может потребоваться повторное применение.</small>
      ${state.networkTuningMessage ? `<div class="settings-warning compact ok"><span>${escapeHtml(state.networkTuningMessage)}</span></div>` : ''}
      ${state.networkTuningError ? `<div class="settings-warning danger"><span>${escapeHtml(state.networkTuningError)}</span></div>` : ''}
    </section>
  `;
}
