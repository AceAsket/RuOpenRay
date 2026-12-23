import assert from 'node:assert/strict';
import test from 'node:test';
import { recorderPanelView, sessionsPanelView } from '../cmd/ruopenray-ui/web/diagnostics-sessions-view.js';
import { networkTuningPanelView } from '../cmd/ruopenray-ui/web/network-tuning-view.js';

const esc = (value) => String(value ?? '').replace(/[&<>"']/g, (ch) => ({
  '&': '&amp;',
  '<': '&lt;',
  '>': '&gt;',
  '"': '&quot;',
  "'": '&#39;',
}[ch]));

test('sessionsPanelView renders tabs, close actions, and respects privacyMode', () => {
  const html = sessionsPanelView({
    escapeHtml: esc,
    byteSize: (n) => `${n} B`,
    state: {
      privacyMode: true,
      sessionsTab: 'active',
      sessionsReport: {
        ok: true,
        conntrackAvailable: true,
        canClose: true,
        counts: { active: 2, closed: 5, blocked: 1 },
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
  assert.match(html, /data-sessions-close-all/);
  assert.match(html, /data-session-close-one/);
  assert.match(html, /Скрыто/);
});

test('recorderPanelView renders switch history, restore-primary, and flight events', () => {
  const html = recorderPanelView({
    escapeHtml: esc,
    state: {
      privacyMode: false,
      switchHistory: [{ group: 'vpn-de', from: 'node-a', to: 'node-b', reason: 'failover', at: '2026-12-24T01:00:00Z' }],
      flightEvents: [{ kind: 'ram-spike', severity: 'warn', summary: 'RAM 88%', at: '2026-12-24T01:05:00Z' }],
    },
  });
  assert.match(html, /data-failover-restore-primary/);
  assert.match(html, /vpn-de/);
  assert.match(html, /Аварийное переключение/);
  assert.match(html, /RAM 88%/);
});

test('networkTuningPanelView disables missing BBR and CAKE cleanly', () => {
  const html = networkTuningPanelView({
    escapeHtml: esc,
    state: {
      networkTuning: {
        available: true,
        tcAvailable: true,
        cakeAvailable: false,
        availableCongestionControls: ['reno', 'cubic'],
        currentCongestionControl: 'cubic',
        currentDefaultQdisc: 'fq_codel',
        currentTcpFastOpen: 1,
        detectedInterface: 'eth1',
        config: { congestionControl: '', tcpFastOpen: 1, sqmMode: 'off' },
      },
    },
  });
  assert.match(html, /kmod-tcp-bbr/);
  assert.match(html, /kmod-sched-cake/);
  assert.match(html, /fq_codel/);
  assert.match(html, /data-network-tuning-save/);
});
