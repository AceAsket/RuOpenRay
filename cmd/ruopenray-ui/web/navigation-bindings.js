export function bindNavigationControls({ state, render, configureLogTimer, onTabChange, onSetupStepChange, onRoutingViewChange, onSettingsViewChange }) {
  function finishNavigation() {
    render();
    if (typeof configureLogTimer === 'function') configureLogTimer();
  }

  function closeDialogsForNavigation() {
    state.coreDialogOpen = false;
    state.installWizardOpen = false;
    state.setupWizardOpen = false;
    state.importDialog = '';
    state.subscriptionPreview = null;
    state.subscriptionInitialServer = 0;
    state.subscriptionSendHwid = false;
    state.amneziaImportDialog = false;
    state.serverEditDialog = false;
    state.profileEditorOpen = false;
    state.routeRuleDialog = false;
    state.routeBalancerDialog = false;
    state.routePresetDialog = false;
    state.routeGroupDialog = false;
    state.routeTargetReplaceDialog = false;
    state.firewallPreflightPrompt = null;
    state.commandPaletteOpen = false;
  }

  function hasOpenModalDialog() {
    return Boolean(
      state.commandPaletteOpen
      || state.coreDialogOpen
      || state.installWizardOpen
      || state.setupWizardOpen
      || state.importDialog
      || state.amneziaImportDialog
      || state.serverEditDialog
      || state.profileEditorOpen
      || state.routeRuleDialog
      || state.routeBalancerDialog
      || state.routePresetDialog
      || state.routeGroupDialog
      || state.routeTargetReplaceDialog
      || state.firewallPreflightPrompt
    );
  }

  if (typeof document !== 'undefined' && typeof document.addEventListener === 'function') {
    document.__ruopenrayEscapeCloseModal = () => {
      if (state.setupApplying || state.setupRollbacking || state.coreUpdating || state.configApplying) return;
      if (!hasOpenModalDialog()) return;
      closeDialogsForNavigation();
      render();
      return true;
    };
    if (!document.__ruopenrayEscapeModalBound) {
      document.__ruopenrayEscapeModalBound = true;
      document.addEventListener('keydown', (event) => {
        if (event.key !== 'Escape') return;
        if (document.__ruopenrayEscapeCloseModal?.()) {
          event.preventDefault?.();
          event.stopPropagation?.();
        }
      });
    }
  }

  document.querySelectorAll('[data-dashboard-server-page]').forEach((button) => {
    button.addEventListener('click', () => {
      const page = Number(button.dataset.dashboardServerPage);
      if (button.disabled || !Number.isSafeInteger(page) || page < 1 || page === state.dashboardServerPage) return;
      const direction = button.dataset.dashboardPageDirection === 'previous' ? 'previous' : 'next';
      state.dashboardServerPage = page;
      render();
      const navigation = document.querySelector('.dashboard-server-pagination');
      const nextFocus = navigation?.querySelector(`[data-dashboard-page-direction="${direction}"]:not(:disabled)`)
        || navigation?.querySelector('[data-dashboard-server-page]:not(:disabled)');
      nextFocus?.focus({ preventScroll: true });
    });
  });

  document.querySelectorAll('[data-tab]').forEach((button) => {
    button.addEventListener('click', () => {
      state.tab = button.dataset.tab;
      state.mobileNavOpen = false;
      finishNavigation();
      onTabChange?.(state.tab);
    });
  });
  document.querySelectorAll('[data-tab-jump]').forEach((button) => {
    button.addEventListener('click', () => {
      state.tab = button.dataset.tabJump;
      if (button.dataset.routingViewJump) state.routingView = button.dataset.routingViewJump;
      if (button.dataset.diagnosticsJump) state.diagnosticsView = button.dataset.diagnosticsJump;
      if (button.dataset.dnsViewJump) state.dnsView = button.dataset.dnsViewJump;
      if (button.dataset.settingsViewJump) state.settingsView = button.dataset.settingsViewJump;
      state.mobileNavOpen = false;
      closeDialogsForNavigation();
      finishNavigation();
      onTabChange?.(state.tab);
    });
  });
  document.querySelectorAll('[data-diagnostics-view]').forEach((button) => {
    button.addEventListener('click', () => {
      state.diagnosticsView = button.dataset.diagnosticsView;
      finishNavigation();
      onTabChange?.('diagnostics');
    });
  });
  document.querySelectorAll('[data-amnezia-view]').forEach((button) => {
    button.addEventListener('click', () => {
      state.amneziaView = button.dataset.amneziaView || 'profiles';
      state.message = '';
      render();
    });
  });
  document.querySelectorAll('[data-import-dialog]').forEach((button) => {
    button.addEventListener('click', () => {
      if (button.dataset.importDialog !== 'subscription') {
        state.subscriptionPreview = null;
    state.subscriptionInitialServer = 0;
        state.subscriptionSendHwid = false;
      }
      state.importDialog = button.dataset.importDialog;
      state.message = '';
      render();
    });
  });
  document.querySelectorAll('[data-settings-view]').forEach((button) => {
    button.addEventListener('click', () => {
      state.settingsView = button.dataset.settingsView;
      state.message = '';
      render();
      onSettingsViewChange?.(state.settingsView);
    });
  });
  document.querySelectorAll('[data-compat-view]').forEach((button) => {
    button.addEventListener('click', () => {
      state.compatView = button.dataset.compatView;
      state.message = '';
      finishNavigation();
      onTabChange?.(state.tab);
      if (typeof requestAnimationFrame === 'function') {
        requestAnimationFrame(() => document.querySelector('.compat-tabs')?.scrollIntoView({ block: 'start' }));
      }
    });
  });
  document.querySelectorAll('[data-routing-view]').forEach((button) => {
    button.addEventListener('click', () => {
      state.routingView = button.dataset.routingView;
      state.message = '';
      render();
      onRoutingViewChange?.(state.routingView);
    });
  });
  document.querySelectorAll('[data-dns-view]').forEach((button) => {
    button.addEventListener('click', () => {
      state.dnsView = button.dataset.dnsView;
      state.message = '';
      render();
      onTabChange?.('dns');
    });
  });
  document.querySelectorAll('[data-servers-view]').forEach((button) => {
    button.addEventListener('click', () => {
      state.serversView = button.dataset.serversView;
      state.message = '';
      render();
      onTabChange?.('servers');
    });
  });
  document.querySelectorAll('[data-setup-dns-mode]').forEach((button) => {
    button.addEventListener('click', () => {
      state.setupLanDnsMode = button.dataset.setupDnsMode;
      state.setupLanDnsEdited = true;
      if (state.setupLanDnsMode === 'upstream' && !state.setupLanDnsUpstream) {
        state.setupLanDnsUpstream = state.lanDnsUpstream || state.lanDnsStatus?.servers?.[0] || '';
      }
      render();
    });
  });
  document.querySelectorAll('[data-setup-fallback]').forEach((button) => {
    button.addEventListener('click', () => {
      state.setupFallbackMode = button.dataset.setupFallback === 'proxy' ? 'proxy' : 'direct';
      state.setupStepNotice = null;
      render();
    });
  });
  document.querySelectorAll('[data-setup-step]').forEach((button) => {
    button.addEventListener('click', () => {
      if (state.setupApplying || state.setupRollbacking) return;
      if (typeof onSetupStepChange === 'function') {
        onSetupStepChange(button.dataset.setupStep);
        return;
      }
      state.setupStep = button.dataset.setupStep || state.setupStep || 'environment';
      render();
    });
  });
}

let modalTriggerElement = null;
let modalFocusTrapInstalled = false;

function focusableInside(container) {
  if (!container?.querySelectorAll) return [];
  return [...container.querySelectorAll('a[href], button:not([disabled]), input:not([disabled]):not([type="hidden"]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])')]
    .filter((el) => !el.hidden && el.offsetParent !== null);
}

function installModalFocusTrap() {
  if (modalFocusTrapInstalled || typeof document === 'undefined' || !document.addEventListener) return;
  modalFocusTrapInstalled = true;
  document.addEventListener('keydown', (event) => {
    if (event.key !== 'Tab') return;
    const modal = [...(document.querySelectorAll?.('[data-modal]') || [])].at(-1);
    if (!modal) return;
    const items = focusableInside(modal);
    if (!items.length) return;
    const first = items[0];
    const last = items[items.length - 1];
    if (event.shiftKey) {
      if (document.activeElement === first || !modal.contains?.(document.activeElement)) {
        event.preventDefault();
        last.focus?.();
      }
    } else if (document.activeElement === last || !modal.contains?.(document.activeElement)) {
      event.preventDefault();
      first.focus?.();
    }
  });
}

export function bindModalControls() {
  installModalFocusTrap();
  const modals = [...document.querySelectorAll('[data-modal]')];
  if (!modals.length) {
    if (modalTriggerElement && typeof modalTriggerElement.focus === 'function' && modalTriggerElement.isConnected) {
      const target = modalTriggerElement;
      modalTriggerElement = null;
      requestAnimationFrame(() => target.focus());
    } else {
      modalTriggerElement = null;
    }
    return;
  }
  if (!modalTriggerElement && document.activeElement && document.activeElement !== document.body && !document.activeElement.closest?.('[data-modal]')) {
    modalTriggerElement = document.activeElement;
  }
  document.querySelectorAll('.modal-backdrop[data-action]').forEach((backdrop) => {
    backdrop.addEventListener('pointerdown', (event) => {
      backdrop.dataset.pointerStartedInModal = event.target.closest?.('[data-modal]') ? '1' : '0';
    }, true);
  });
  modals.forEach((modal) => {
    if (!modal.getAttribute?.('role')) modal.setAttribute?.('role', 'dialog');
    if (!modal.getAttribute?.('aria-modal')) modal.setAttribute?.('aria-modal', 'true');
    if (!modal.getAttribute?.('tabindex')) modal.setAttribute?.('tabindex', '-1');
    modal.addEventListener('click', (event) => event.stopPropagation());
  });
  const activeModal = modals[modals.length - 1];
  if (activeModal && !activeModal.contains?.(document.activeElement)) {
    const firstFocusable = focusableInside(activeModal)[0] || activeModal;
    firstFocusable.focus?.();
  }
}
