import { createDiagnosticsDomainView } from './diagnostics-domain-view.js';
import { createDiagnosticsObservatoryView } from './diagnostics-observatory-view.js';
import { createDiagnosticsTrafficView } from './diagnostics-traffic-view.js';
import { tlsStabilityView } from './tls-stability-view.js';
import { doctorPanelView } from './doctor-view.js';
import { recorderPanelView, sessionsPanelView } from './diagnostics-sessions-view.js';

export function createDiagnosticsView(deps) {
  const {
    deviceRules,
    domainDiagnosticRows,
    logsPanel,
    sniPanel,
    stat,
    state
  } = deps;

  const { diagnosticsDomainMonitorView } = createDiagnosticsDomainView(deps);
  const {
    clientTrafficTestView,
    diagnosticsChainView,
    diagnosticsDpiView,
    diagnosticsTrafficView
  } = createDiagnosticsTrafficView(deps);
  const { observatoryPanel } = createDiagnosticsObservatoryView(deps);

  function diagnosticsLiveView() {
    return logsPanel(false);
  }

  function diagnosticsPanel() {
    const checks = Object.values(state.serverChecks);
    const alive = checks.filter((item) => item?.ok).length;
    const views = {
      doctor: () => doctorPanelView({ state, escapeHtml: deps.escapeHtml }),
      live: diagnosticsLiveView,
      chain: diagnosticsChainView,
      dpi: diagnosticsDpiView,
      tls: () => tlsStabilityView(state, deps.escapeHtml, deps.proxyOutbounds(), deps.activeProxyTag()),
      traffic: diagnosticsTrafficView,
      sni: sniPanel,
      domains: diagnosticsDomainMonitorView,
      sessions: () => sessionsPanelView({ state, escapeHtml: deps.escapeHtml, byteSize: deps.byteSize }),
      recorder: () => recorderPanelView({ state, escapeHtml: deps.escapeHtml })
    };
    const activeView = views[state.diagnosticsView] ? state.diagnosticsView : 'chain';
    return `
      <section class="diagnostics-overview diagnostics-strip">
        <div class="diagnostics-overview-copy">
          <h2>Проверка работы RuOpenRay</h2>
          <p>Общая проверка цепочки подключения, DPI, TLS, трафика, доменов и логов.</p>
        </div>
        <div class="diagnostics-overview-actions">
          <div class="diagnostics-server-health ${checks.length && alive === checks.length ? 'ok' : checks.length ? 'warn' : ''}">
            <strong>${checks.length ? `${alive}/${checks.length}` : '—'}</strong>
            <span>${checks.length ? 'серверов доступны' : 'серверы не проверялись'}</span>
          </div>
          <a class="btn secondary compact" href="/api/diagnostics/package" download>Скачать отчёт</a>
        </div>
      </section>

      <div class="settings-subnav-groups diagnostics-nav-groups" role="tablist" aria-label="Режим диагностики">
        ${[
          {
            label: 'Проверки',
            tabs: [
              ['doctor', 'Доктор'],
              ['chain', 'Проверка'],
              ['dpi', 'DPI'],
              ['tls', 'TLS'],
              ['sni', 'SNI']
            ]
          },
          {
            label: 'Мониторинг',
            tabs: [
              ['traffic', 'Трафик'],
              ['domains', 'Домены'],
              ['sessions', 'Сессии'],
              ['recorder', 'Самописец'],
              ['live', 'Журнал Xray']
            ]
          }
        ].map((group) => `
          <div class="settings-subnav-group" role="presentation">
            <span>${group.label}</span>
            <div class="settings-subnav" role="presentation">
              ${group.tabs.map(([value, label]) => `<button type="button" role="tab" aria-selected="${activeView === value ? 'true' : 'false'}" class="${activeView === value ? 'active' : ''}" data-diagnostics-view="${value}">${label}</button>`).join('')}
            </div>
          </div>
        `).join('')}
      </div>

      ${views[activeView]()}
    `;
  }

  return {
    clientTrafficTestView,
    diagnosticsChainView,
    diagnosticsPanel,
    observatoryPanel
  };
}
