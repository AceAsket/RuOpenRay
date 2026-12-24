import assert from 'node:assert/strict';
import test from 'node:test';
import { recorderPanelView, sessionsPanelView } from '../cmd/ruopenray-ui/web/diagnostics-sessions-view.js';
import { networkTuningPanelView } from '../cmd/ruopenray-ui/web/network-tuning-view.js';
import { clearSensitiveSessionState } from '../cmd/ruopenray-ui/web/settings-actions.js';

const esc = (value) => String(value ?? '').replace(/[&<>"']/g, (ch) => ({
  '&': '&amp;',
  '<': '&lt;',
  '>': '&gt;',
  '"': '&quot;',
  "'": '&#39;',
}[ch]));

test('sessionsPanelView separates logged tab, hides route filter on active, and guards empty/stale close', () => {
  const html = sessionsPanelView({
    escapeHtml: esc,
    byteSize: (n) => `${n} B`,
    state: {
      privacyMode: true,
      sessionsTab: 'active',
      sessionsStale: false,
      sessionsActionError: 'Ошибка закрытия',
      sessionsReport: {
        ok: true,
        conntrackAvailable: true,
        canClose: true,
        counts: { active: 2, closed: 5, blocked: 1, logged: 4 },
        devices: ['192.168.50.10'],
        routes: ['vpn-fi'],
        items: [{
          proto: 'tcp',
          state: 'ESTABLISHED',
          srcIp: '192.168.50.10',
          srcPort: 50000,
          dstIp: '1.1.1.1',
          dstPort: 443,
          source: 'conntrack',
          bytes: 2048,
        }],
      },
    },
  });
  assert.match(html, /Активные · 2/);
  assert.match(html, /Закрытые · 5/);
  assert.match(html, /Заблокированные · 1/);
  assert.match(html, /Журнал Xray\/DNS · 4/);
  assert.doesNotMatch(html, /id="sessionsRouteFilter"/);
  assert.match(html, /Закрыть показанные \(1\)/);
  assert.match(html, /Ошибка закрытия/);
  assert.match(html, /Скрыто/);

  const staleHtml = sessionsPanelView({
    escapeHtml: esc,
    state: {
      sessionsTab: 'active',
      sessionsStale: true,
      sessionsReport: { ok: true, canClose: true, counts: { active: 1 }, items: [{ source: 'conntrack', srcPort: 1, dstPort: 2 }] },
    },
  });
  assert.match(staleHtml, /data-sessions-close-all disabled/);
});

test('recorderPanelView keeps action errors visible separately from load errors', () => {
  const html = recorderPanelView({
    escapeHtml: esc,
    state: {
      privacyMode: false,
      recorderActionError: 'Панель занята',
      switchHistory: [{ group: 'vpn-de', from: 'node-a', to: 'node-b', reason: 'failover', at: '2026-12-24T01:00:00Z' }],
      flightEvents: [{ kind: 'ram-spike', severity: 'warn', summary: 'RAM 88%', at: '2026-12-24T01:05:00Z' }],
    },
  });
  assert.match(html, /Панель занята/);
  assert.match(html, /data-failover-restore-primary/);
  assert.match(html, /Аварийное переключение/);
  assert.match(html, /RAM 88%/);
});

test('networkTuningPanelView splits TCP/SQM saves, disables ingress input, and clears state on logout', () => {
  const html = networkTuningPanelView({
    escapeHtml: esc,
    state: {
      networkTuning: {
        available: true,
        tcAvailable: true,
        cakeAvailable: false,
        foreignQdisc: true,
        availableCongestionControls: ['reno', 'cubic'],
        currentCongestionControl: 'cubic',
        currentDefaultQdisc: 'fq_codel',
        currentTcpFastOpen: 1,
        detectedInterface: 'eth1',
        config: { congestionControl: '', tcpFastOpen: -1, sqmMode: 'fq_codel', sqmManaged: false },
      },
    },
  });
  assert.match(html, /data-network-tuning-save-tcp/);
  assert.match(html, /data-network-tuning-save-sqm/);
  assert.match(html, /Не поддерживается" disabled/);
  assert.match(html, /id="tuningConfirmReplaceForeign"/);
  assert.match(html, /kmod-tcp-bbr/);
  assert.match(html, /kmod-sched-cake/);

  const s = {
    sessionsReport: { ok: true },
    sessionsQuery: 'secret.example',
    sessionsRequestSeq: 3,
    switchHistory: [{ group: 'g' }],
    flightEvents: [{ kind: 'k' }],
    networkTuningDraft: { sqmMode: 'cake' },
    networkTuningSaving: true,
  };
  clearSensitiveSessionState(s);
  assert.equal(s.sessionsReport, null);
  assert.equal(s.sessionsQuery, '');
  assert.equal(s.sessionsRequestSeq, 4);
  assert.deepEqual(s.switchHistory, []);
  assert.deepEqual(s.flightEvents, []);
  assert.equal(s.networkTuningDraft, null);
  assert.equal(s.networkTuningSaving, false);
});
