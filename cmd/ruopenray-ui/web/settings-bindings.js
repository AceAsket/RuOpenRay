import { changeReserve } from './failover-groups.js';

export function bindSettingsControls({
  state,
  render,
  setUiTheme,
  installPasswordStorageKey,
  githubInstallCommand,
}) {
  for (const [kind, prefix] of [['socks', 'Socks'], ['http', 'Http']]) {
    for (const [suffix, key] of Object.entries({ Enabled: 'enabled', Listen: 'listen', Port: 'port', Auth: 'auth', User: 'user', Pass: 'pass' })) {
      const checkbox = suffix === 'Enabled' || suffix === 'Auth';
      document.querySelector(`#localProxy${prefix}${suffix}`)?.addEventListener(checkbox ? 'change' : 'input', (event) => {
        state.localProxyForm = state.localProxyForm || {};
        state.localProxyForm[kind] = { ...state.localProxyForm[kind], [key]: checkbox ? event.target.checked : event.target.value };
        if (checkbox) render();
      });
    }
  }
  document.querySelector('#fullBackupPath')?.addEventListener('input', (event) => {
    state.fullBackupPath = event.target.value;
    state.fullBackupResult = null;
  });
  document.querySelector('#fullBackupPath')?.addEventListener('change', () => render());
  document.querySelectorAll('[data-logging-level]').forEach((button) => {
    button.addEventListener('click', () => {
      state.loggingSettingsEdits = (state.loggingSettingsEdits || 0) + 1;
      state.loggingLevel = button.dataset.loggingLevel;
      render();
    });
  });

  document.querySelector('#profileName')?.addEventListener('input', (event) => {
    state.profileName = event.target.value;
  });
  document.querySelector('#coreBackup')?.addEventListener('change', (event) => {
    state.coreBackup = event.target.checked;
  });
  document.querySelector('#appChannel')?.addEventListener('change', (event) => {
    state.appChannel = event.target.value === 'test' ? 'test' : 'stable';
    localStorage.setItem('ruopenray.appChannel', state.appChannel);
    state.appRelease = null;
    render();
  });
  document.querySelector('#appBackup')?.addEventListener('change', (event) => {
    state.appBackup = event.target.checked;
    render();
  });
  document.querySelector('#settingsCurrentPassword')?.addEventListener('input', (event) => {
    state.settingsCurrentPassword = event.target.value;
  });
  document.querySelector('#settingsNewPassword')?.addEventListener('input', (event) => {
    state.settingsNewPassword = event.target.value;
  });
  document.querySelector('#settingsConfirmPassword')?.addEventListener('input', (event) => {
    state.settingsConfirmPassword = event.target.value;
  });
  document.querySelectorAll('[data-ui-theme]').forEach((button) => {
    button.addEventListener('click', () => {
      if (typeof setUiTheme === 'function') {
        setUiTheme(button.dataset.uiTheme);
        return;
      }
      state.uiTheme = button.dataset.uiTheme === 'light' ? 'light' : 'dark';
      render();
    });
  });
  document.querySelector('#installPassword')?.addEventListener('input', (event) => {
    state.installPassword = event.target.value;
    globalThis.sessionStorage?.setItem(installPasswordStorageKey, state.installPassword);
    globalThis.localStorage?.removeItem(installPasswordStorageKey);
    const basic = document.querySelector('#installCommandBasic');
    const withXray = document.querySelector('#installCommandWithXray');
    const masked = !state.installPasswordVisible;
    if (basic) basic.textContent = githubInstallCommand(false, { masked });
    if (withXray) withXray.textContent = githubInstallCommand(true, { masked });
  });
  document.querySelector('#loggingAccessInRam')?.addEventListener('change', (event) => {
    const inRam = Boolean(event.target.checked);
    const ramPath = state.loggingSettings?.ramAccessPath || '/var/run/ruopenray-access.log';
    const defaultPath = state.loggingSettings?.defaultAccessPath || '/etc/ruopenray-ui/logs/access.log';
    state.loggingSettingsEdits = (state.loggingSettingsEdits || 0) + 1;
    state.loggingAccessInRam = inRam;
    if (inRam) {
      state.loggingAccessPath = ramPath;
    } else if (!state.loggingAccessPath || state.loggingAccessPath === ramPath) {
      state.loggingAccessPath = defaultPath;
    }
    render();
  });
  const loggingToggles = ['loggingAccessLog', 'loggingErrorLog', 'loggingDnsLog', 'loggingClearOnRestart', 'loggingRestart'];
  const loggingInputs = ['loggingAccessPath', 'loggingErrorPath', 'loggingMaxSizeMb', 'loggingRotateCopies'];
  for (const field of [...loggingToggles, ...loggingInputs]) {
    const toggle = loggingToggles.includes(field);
    document.querySelector(`#${field}`)?.addEventListener(toggle ? 'change' : 'input', (event) => {
      state.loggingSettingsEdits = (state.loggingSettingsEdits || 0) + 1;
      state[field] = toggle ? event.target.checked : event.target.value;
      if (toggle) render();
    });
  }
  const serviceInputs = ['serviceStartupDelaySec', 'serviceApplyDelaySec', 'serviceGoMemLimit', 'serviceGoGC', 'serviceMirrorPrefix', 'serviceDownloadMirror'];
  for (const field of serviceInputs) {
    const select = field === 'serviceDownloadMirror';
    document.querySelector(`#${field}`)?.addEventListener(select ? 'change' : 'input', (event) => {
      state.serviceSettingsEdits = (state.serviceSettingsEdits || 0) + 1;
      state[field] = event.target.value;
      if (select) render();
    });
  }
  const failoverFields = {
    failoverEnabled: ['enabled', true],
    failoverFastJoint: ['fastJointFailure', true],
    failoverIntervalSec: ['intervalSec', false],
    failoverFailThreshold: ['failThreshold', false],
    failoverCooldownSec: ['cooldownSec', false],
    failoverTargetTag: ['targetTag', false],
    failoverNotifyLowDiskPct: ['notifyLowDiskPct', false]
  };
  for (const [id, [key, checkbox]] of Object.entries(failoverFields)) {
    document.querySelector(`#${id}`)?.addEventListener(checkbox ? 'change' : 'input', (event) => {
      state.failoverDraft = { ...(state.failoverDraft || {}), [key]: checkbox ? event.target.checked : event.target.value };
      if (checkbox) render();
    });
  }
  document.querySelectorAll('[data-vpn-instability]').forEach(input => {
    input.addEventListener('change', () => {
      const groups = state.failoverDraft?.groups ?? state.failoverSettings?.groups ?? [];
      state.failoverDraft = { ...state.failoverDraft, groups: groups.map(group =>
        group.balancerTag === input.dataset.vpnInstability ? { ...group, detectInstability: input.checked } : group
      ) };
      render();
    });
  });
  document.querySelectorAll('[data-vpn-group]').forEach(select => {
    select.addEventListener('change', () => {
      const groups = state.failoverDraft?.groups ?? state.failoverSettings?.groups ?? [];
      state.failoverDraft = { ...state.failoverDraft, groups: changeReserve(groups, select.dataset.vpnGroup, Number(select.dataset.priority), select.value) };
      render();
    });
  });
  const notifyFields = {
    notifyEnabled: ['enabled', true, true],
    notifyProvider: ['provider', false, true],
    notifyTelegramChatId: ['telegramChatId', false, false],
    notifyTelegramBotToken: ['telegramBotToken', false, false],
    notifyNtfyUrl: ['ntfyUrl', false, false],
    notifyNtfyTopic: ['ntfyTopic', false, false],
    notifyWebhookUrl: ['webhookUrl', false, false],
    notifyWebhookToken: ['webhookToken', false, false]
  };
  for (const [id, [key, checkbox, rerender]] of Object.entries(notifyFields)) {
    document.querySelector(`#${id}`)?.addEventListener(checkbox || id === 'notifyProvider' ? 'change' : 'input', (event) => {
      state.notifyDraft = { ...(state.notifyDraft || {}), [key]: checkbox ? event.target.checked : event.target.value };
      if (rerender) render();
    });
  }
  const notifyEventFields = {
    notifyEventFailover: 'failover',
    notifyEventDegraded: 'degraded',
    notifyEventLowDisk: 'lowDisk',
    notifyEventSubscriptionError: 'subscriptionError'
  };
  for (const [id, key] of Object.entries(notifyEventFields)) {
    document.querySelector(`#${id}`)?.addEventListener('change', (event) => {
      const prevEvents = state.notifyDraft?.events || {};
      state.notifyDraft = { ...(state.notifyDraft || {}), events: { ...prevEvents, [key]: event.target.checked } };
      render();
    });
  }
  document.querySelector('#portableIncludeSecrets')?.addEventListener('change', (event) => {
    state.portableIncludeSecrets = event.target.checked;
    render();
  });
  document.querySelector('#portableBundleFile')?.addEventListener('change', async (event) => {
    const file = event.target.files?.[0];
    if (!file) return;
    state.portableBundleFileName = file.name || 'bundle.json';
    state.portablePreview = null;
    state.portableRestoreResult = null;
    try {
      state.portableBundleText = await file.text();
    } catch {
      state.portableBundleText = '';
      state.message = 'Не удалось прочитать выбранный файл';
    }
    render();
  });
  document.querySelectorAll('[data-portable-component]').forEach((checkbox) => {
    checkbox.addEventListener('change', (event) => {
      const key = checkbox.dataset.portableComponent;
      const current = new Set(Array.isArray(state.portableComponents) ? state.portableComponents : []);
      if (event.target.checked) current.add(key);
      else current.delete(key);
      state.portableComponents = [...current];
      render();
    });
  });
}
