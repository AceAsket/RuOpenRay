export function bindNavigationControls({ state, render, configureLogTimer, onTabChange, onSetupStepChange, onRoutingViewChange }) {
  function finishNavigation() {
    render();
    if (typeof configureLogTimer === 'function') configureLogTimer();
  }

  function closeDialogsForNavigation() {
    state.coreDialogOpen = false;
    state.installWizardOpen = false;
    state.setupWizardOpen = false;
    state.importDialog = '';
    state.amneziaImportDialog = false;
    state.serverEditDialog = false;
    state.profileEditorOpen = false;
    state.routeRuleDialog = false;
    state.routeBalancerDialog = false;
    state.routePresetDialog = false;
    state.routeGroupDialog = false;
    state.routeTargetReplaceDialog = false;
    state.firewallPreflightPrompt = null;
  }

  function hasOpenModalDialog() {
    return Boolean(
      state.coreDialogOpen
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
    };
    if (!document.__ruopenrayEscapeModalBound) {
      document.__ruopenrayEscapeModalBound = true;
      document.addEventListener('keydown', (event) => {
        if (event.key !== 'Escape') return;
        document.__ruopenrayEscapeCloseModal?.();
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
    });
  });
  document.querySelectorAll('[data-setup-dns-mode]').forEach((button) => {
    button.addEventListener('click', () => {
      state.setupLanDnsMode = button.dataset.setupDnsMode;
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

export function bindModalControls() {
  document.querySelectorAll('.modal-backdrop[data-action]').forEach((backdrop) => {
    backdrop.addEventListener('pointerdown', (event) => {
      backdrop.dataset.pointerStartedInModal = event.target.closest('[data-modal]') ? '1' : '0';
    }, true);
  });
  document.querySelectorAll('[data-modal]').forEach((modal) => {
    modal.addEventListener('click', (event) => event.stopPropagation());
  });
}
