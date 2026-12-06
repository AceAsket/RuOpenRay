export function doctorPanelView({ state, escapeHtml }) {
  const report = state?.doctorReport;
  const loading = Boolean(state?.doctorLoading);
  const error = String(state?.doctorError || '');
  const fixing = String(state?.doctorFixing || '');
  const checks = Array.isArray(report?.checks) ? report.checks : [];
  const issues = checks.filter((c) => c.status !== 'ok');
  const passed = checks.filter((c) => c.status === 'ok');
  const summary = report?.summary || { ok: passed.length, warn: 0, fail: 0, total: checks.length };
  const score = typeof report?.score === 'number' ? report.score : null;
  const scoreTone = score === null ? '' : score >= 85 && summary.fail === 0 ? 'is-ok' : summary.fail > 0 ? 'is-fail' : 'is-warn';
  const checkedAt = report?.checkedAt ? (() => {
    const d = new Date(report.checkedAt);
    return Number.isNaN(d.getTime()) ? '' : d.toLocaleTimeString('ru-RU');
  })() : '';

  const supportLoading = Boolean(state?.supportSummaryLoading);
  const supportCopied = Boolean(state?.supportSummaryCopied);
  const supportText = String(state?.supportSummaryText || '');

  const renderCheckRow = (item) => {
    const statusLabel = item.status === 'ok' ? 'ОК' : item.status === 'fail' ? 'Ошибка' : 'Внимание';
    const isBusy = fixing && fixing === item.fixAction;
    return `<article class="doctor-check-row is-${escapeHtml(item.status || 'ok')}">
      <span class="doctor-status-pill is-${escapeHtml(item.status || 'ok')}">${statusLabel}</span>
      <div class="doctor-check-copy">
        <strong>${escapeHtml(item.title || '')}</strong>
        <span>${escapeHtml(item.detail || '')}</span>
      </div>
      ${item.fixAction ? `<button type="button" class="btn ${item.status === 'fail' ? 'primary' : 'secondary'} compact ${isBusy ? 'is-busy' : ''}" data-doctor-fix="${escapeHtml(item.fixAction)}" ${fixing ? 'disabled' : ''}>${isBusy ? 'Исправляю…' : escapeHtml(item.fixLabel || 'Исправить')}</button>` : ''}
    </article>`;
  };

  return `<section class="panel doctor-panel">
    <div class="panel-title">
      <div>
        <h2>Доктор роутера <span class="action-scope-badge is-live">Автопроверка</span></h2>
        <span>10 детерминированных проверок Xray, firewall, стороннего TPROXY, DNS, Geo-баз, AmneziaWG, времени NTP, памяти и безопасности с исправлением в 1 клик.</span>
      </div>
      <button type="button" class="btn primary ${loading ? 'is-busy' : ''}" data-action="runDoctor" ${loading ? 'disabled' : ''}>${loading ? 'Проверяю…' : 'Запустить Доктор'}</button>
    </div>

    ${error ? `<div class="settings-warning compact danger"><strong>Ошибка Доктора</strong><span>${escapeHtml(error)}</span></div>` : ''}

    ${report ? `<div class="doctor-summary-strip ${scoreTone}">
      <div class="doctor-score-box ${scoreTone}">
        <strong>${score}</strong>
        <span>из 100</span>
      </div>
      <div class="doctor-summary-copy">
        <strong>${summary.fail > 0 ? `Найдены критические проблемы (${summary.fail})` : summary.warn > 0 ? `Есть рекомендации (${summary.warn})` : 'Все проверки пройдены'}</strong>
        <span>${summary.ok} ОК · ${summary.warn} предупреждений · ${summary.fail} ошибок${checkedAt ? ` · проверено в ${escapeHtml(checkedAt)}` : ''}</span>
      </div>
    </div>` : `<div class="empty-state compact"><div><strong>${loading ? 'Собираю состояние роутера…' : 'Проверка ещё не запускалась'}</strong><span>Нажмите «Запустить Доктор» — это безопасно и занимает меньше секунды.</span></div></div>`}

    ${issues.length ? `<div class="doctor-section">
      <div class="doctor-section-head"><strong>Что требует внимания</strong><span>${issues.length}</span></div>
      <div class="doctor-check-list">${issues.map(renderCheckRow).join('')}</div>
    </div>` : ''}

    ${passed.length ? `<details class="doctor-passed-box" ${issues.length === 0 ? 'open' : ''}>
      <summary><span><strong>Пройденные проверки</strong><em>Все системы в норме</em></span><b>Показать (${passed.length})</b></summary>
      <div class="doctor-check-list">${passed.map(renderCheckRow).join('')}</div>
    </details>` : ''}
  </section>

  <section class="panel support-bundle-panel">
    <div class="panel-title">
      <div>
        <h2>Обезличенный Support Bundle</h2>
        <span>Готовый диагностический отчёт для обращения в поддержку или GitHub Issue — секреты, ключи и адреса вырезаются автоматически на роутере.</span>
      </div>
      <div class="split-actions">
        <button type="button" class="btn secondary ${supportLoading ? 'is-busy' : ''}" data-action="copySupportSummary" ${supportLoading ? 'disabled' : ''}>${supportLoading ? 'Собираю…' : supportCopied ? '✓ Сводка скопирована' : 'Скопировать сводку (JSON)'}</button>
        <a class="btn primary" href="/api/diagnostics/package" download>Скачать Support Bundle (.tar.gz)</a>
      </div>
    </div>
    <div class="support-bundle-pills" aria-label="Что скрывается в отчёте">
      <span>✓ UUID, пароли и токены вырезаны</span>
      <span>✓ Ключи Reality / WARP / AWG скрыты</span>
      <span>✓ Адреса прокси и MAC замаскированы</span>
      <span>✓ Включён отчёт Доктора и статус nftables</span>
    </div>
    ${supportText ? `<details class="support-bundle-preview" open>
      <summary><span><strong>Краткая обезличенная сводка (JSON)</strong><em>Безопасно для отправки в чат или Issue</em></span><b>Свернуть</b></summary>
      <pre><code>${escapeHtml(supportText)}</code></pre>
    </details>` : ''}
  </section>`;
}
