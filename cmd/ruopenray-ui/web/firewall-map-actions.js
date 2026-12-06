export function createFirewallMapController({ state, request, render }) {
  let generation = 0, active = null, ownerToken = null;
  let simGeneration = 0, activeSim = null;

  async function load({ force = false } = {}) {
    const token = state.token;
    if (active?.token === token) return;
    if (!force && ownerToken === token && state.firewallMap?.ok) return;
    active?.controller.abort();
    const id = ++generation, controller = new AbortController();
    active = { token, controller };
    if (ownerToken !== token) state.firewallMap = null;
    state.firewallMapLoading = true;
    state.firewallMapError = '';
    render();
    let timer;
    const current = () => id === generation && state.token === token;
    try {
      const timeout = new Promise((_, reject) => { timer = setTimeout(() => { controller.abort(); reject(new Error('Не удалось дождаться снимка nftables. Повторите обновление.')); }, 10000); });
      const result = await Promise.race([request('/api/firewall/map', { signal: controller.signal }), timeout]);
      if (!current()) return;
      if (!result?.ok || !Array.isArray(result.chains)) throw new Error(result?.error || 'Карта nftables недоступна');
      ownerToken = token;
      state.firewallMap = result;
    } catch (error) {
      if (current()) state.firewallMapError = error.message || 'Не удалось загрузить карту nftables';
    } finally {
      clearTimeout(timer);
      if (id === generation) { active = null; state.firewallMapLoading = false; }
      if (current()) render();
    }
  }

  function selectChain(id, from) {
    if (!state.firewallMap?.chains?.some((chain) => chain.id === id)) return;
    state.firewallMapTrail = from ? [...(state.firewallMapTrail || []), from].slice(-32) : [];
    state.firewallMapChain = id;
    state.firewallMapRuleLimit = 200;
    render();
  }

  async function runSimulation(targetOverride) {
    const target = String(targetOverride ?? state.firewallMapSimTarget ?? '').trim();
    const source = String(state.firewallMapSimSource || '').trim();
    activeSim?.controller.abort();
    activeSim = null;
    const simId = ++simGeneration;
    const token = state.token;
    if (!target) {
      state.firewallMapSimLoading = false;
      state.firewallMapSimResult = { ok: false, error: 'Введите домен или IP-адрес, например youtube.com или 1.1.1.1' };
      state.firewallMapSimResultSource = '';
      render();
      return;
    }
    const controller = new AbortController();
    activeSim = { token, controller };
    state.firewallMapSimTarget = target;
    state.firewallMapSimLoading = true;
    state.firewallMapSimResult = null;
    state.firewallMapSimResultSource = '';
    render();
    const isCurrent = () => simId === simGeneration && state.token === token;
    try {
      const result = await request('/api/routing/explain', {
        method: 'POST',
        signal: controller.signal,
        body: JSON.stringify({
          target,
          source,
        }),
      });
      if (!isCurrent()) return;
      state.firewallMapSimResult = result;
      state.firewallMapSimResultSource = source;
    } catch (error) {
      if (!isCurrent()) return;
      state.firewallMapSimResult = { ok: false, error: error.message || 'Не удалось проследить путь пакета' };
      state.firewallMapSimResultSource = '';
    } finally {
      if (simId === simGeneration) {
        activeSim = null;
        state.firewallMapSimLoading = false;
      }
      if (isCurrent()) render();
    }
  }

  function bind() {
    document.querySelectorAll('[data-firewall-map-refresh]').forEach((button) => button.addEventListener('click', () => void load({ force: true })));
    document.querySelectorAll('[data-firewall-map-toggle-empty]').forEach((button) => button.addEventListener('click', () => {
      state.firewallMapShowEmpty = !state.firewallMapShowEmpty;
      render();
    }));
    document.querySelector('#firewallMapSimTarget')?.addEventListener('input', (event) => {
      state.firewallMapSimTarget = event.target.value;
    });
    const sourceWrap = document.querySelector('[data-firewall-map-source-wrap]');
    const sourceInput = document.querySelector('#firewallMapSimSource');
    const sourceList = document.querySelector('#firewallMapSimSourceList');
    const sourceEmpty = document.querySelector('[data-firewall-map-source-empty]');
    const sourceHintEl = document.querySelector('[data-firewall-map-source-hint]');
    const setSourceHint = (text) => {
      const msg = String(text || '');
      state.firewallMapSimSourceHint = msg;
      if (sourceHintEl) {
        sourceHintEl.textContent = msg;
        sourceHintEl.hidden = !msg;
      }
    };
    const isIpv4 = (val) => /^(?:\d{1,3}\.){3}\d{1,3}$/.test(val) && val.split('.').every((n) => Number(n) >= 0 && Number(n) <= 255);
    let activeOptionIndex = -1;

    const visibleOptions = () => (sourceList
      ? [...sourceList.querySelectorAll('[data-firewall-map-source-pick]')].filter((opt) => !opt.hidden)
      : []);

    const syncActiveHighlight = (opts) => {
      opts.forEach((opt, idx) => {
        opt.classList?.toggle?.('is-active', idx === activeOptionIndex);
      });
      if (sourceInput) {
        const current = activeOptionIndex >= 0 ? opts[activeOptionIndex] : null;
        if (current?.id) sourceInput.setAttribute('aria-activedescendant', current.id);
        else sourceInput.removeAttribute?.('aria-activedescendant');
        current?.scrollIntoView?.({ block: 'nearest' });
      }
    };

    const openList = () => {
      if (!sourceList) return;
      sourceList.hidden = false;
      sourceInput?.setAttribute('aria-expanded', 'true');
    };

    const closeList = () => {
      if (!sourceList) return;
      sourceList.hidden = true;
      activeOptionIndex = -1;
      syncActiveHighlight(visibleOptions());
      sourceInput?.setAttribute('aria-expanded', 'false');
    };

    const applySourceIp = (ip) => {
      const cleanIp = String(ip || '').trim();
      state.firewallMapSimSource = cleanIp;
      state.firewallMapSimSourceQuery = '';
      setSourceHint('');
      const hadActive = Boolean(state.firewallMapSimResult || activeSim);
      activeSim?.controller.abort();
      activeSim = null;
      simGeneration += 1;
      state.firewallMapSimLoading = false;
      state.firewallMapSimResult = null;
      state.firewallMapSimResultSource = '';
      closeList();
      if (hadActive && String(state.firewallMapSimTarget || '').trim()) {
        void runSimulation();
      } else {
        render();
      }
    };

    const filterSourceOptions = (query) => {
      if (!sourceList) return { deviceMatches: 0 };
      const q = String(query || '').trim().toLowerCase();
      let deviceMatches = 0;
      sourceList.querySelectorAll('[data-firewall-map-source-pick]').forEach((opt) => {
        const ip = String(opt.dataset.firewallMapSourcePick || '');
        const hay = String(opt.dataset.search || ip).toLowerCase();
        const show = !q || hay.includes(q);
        opt.hidden = !show;
        if (show && ip) deviceMatches += 1;
      });
      if (sourceEmpty) sourceEmpty.hidden = !q || deviceMatches > 0;
      activeOptionIndex = -1;
      syncActiveHighlight(visibleOptions());
      return { deviceMatches };
    };

    const resolveSourceBeforeSubmit = () => {
      if (!sourceInput) return true;
      const raw = String(sourceInput.value || '').trim();
      const confirmedIp = String(state.firewallMapSimSource || '').trim();
      const unconfirmedQuery = String(state.firewallMapSimSourceQuery || '').trim();
      if (!raw) {
        state.firewallMapSimSource = '';
        state.firewallMapSimSourceQuery = '';
        setSourceHint('');
        return true;
      }
      if (confirmedIp && !unconfirmedQuery) {
        setSourceHint('');
        return true;
      }
      if (isIpv4(raw)) {
        state.firewallMapSimSource = raw;
        state.firewallMapSimSourceQuery = '';
        setSourceHint('');
        return true;
      }
      // Unconfirmed non-IP search text: keep focus in input and keep filtered list open in-place (no DOM re-render!)
      const { deviceMatches } = filterSourceOptions(raw);
      openList();
      state.firewallMapSimSource = '';
      state.firewallMapSimSourceQuery = raw;
      setSourceHint(deviceMatches > 1
        ? `Найдено ${deviceMatches} устройств — выберите нужное из списка (↓/↑ и Enter) или введите полный IPv4.`
        : deviceMatches === 1
          ? 'Выберите найденное устройство из списка (↓ и Enter) или очистите поле.'
          : 'Устройство не найдено — выберите вариант из списка, введите IPv4 или очистите поле.');
      sourceInput.focus?.();
      return false;
    };

    if (sourceInput) {
      sourceInput.addEventListener('focus', () => {
        openList();
        const currentSelectedIp = String(sourceInput.dataset.selectedIp || '');
        const hasPending = Boolean(String(state.firewallMapSimSourceQuery || '').trim());
        filterSourceOptions(currentSelectedIp && !hasPending ? '' : sourceInput.value);
      });
      sourceInput.addEventListener('input', (event) => {
        const val = String(event.target.value || '');
        const trimmed = val.trim();
        openList();
        filterSourceOptions(val);
        setSourceHint('');
        if (!trimmed) {
          state.firewallMapSimSource = '';
          state.firewallMapSimSourceQuery = '';
          sourceInput.dataset.selectedIp = '';
        } else {
          // Separate unconfirmed search text from confirmed IP; clear stale previous IP immediately
          state.firewallMapSimSource = '';
          state.firewallMapSimSourceQuery = val;
          sourceInput.dataset.selectedIp = '';
        }
      });
      sourceInput.addEventListener('keydown', (event) => {
        if (event.key === 'Escape') {
          if (sourceList && !sourceList.hidden) {
            closeList();
            event.stopPropagation();
          }
          return;
        }
        if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
          event.preventDefault();
          if (sourceList?.hidden) {
            openList();
            const currentSelectedIp = String(sourceInput.dataset.selectedIp || '');
            const hasPending = Boolean(String(state.firewallMapSimSourceQuery || '').trim());
            filterSourceOptions(currentSelectedIp && !hasPending ? '' : sourceInput.value);
          }
          const opts = visibleOptions();
          if (!opts.length) return;
          if (event.key === 'ArrowDown') {
            activeOptionIndex = activeOptionIndex < opts.length - 1 ? activeOptionIndex + 1 : 0;
          } else {
            activeOptionIndex = activeOptionIndex > 0 ? activeOptionIndex - 1 : opts.length - 1;
          }
          syncActiveHighlight(opts);
          return;
        }
        if (event.key === 'Enter') {
          const opts = visibleOptions();
          if (sourceList && !sourceList.hidden && activeOptionIndex >= 0 && activeOptionIndex < opts.length) {
            event.preventDefault();
            applySourceIp(opts[activeOptionIndex].dataset.firewallMapSourcePick || '');
            return;
          }
          const raw = String(sourceInput.value || '').trim();
          if (raw && !String(state.firewallMapSimSource || '').trim()) {
            const deviceOpts = opts.filter((opt) => opt.dataset.firewallMapSourcePick);
            if (isIpv4(raw)) {
              event.preventDefault();
              applySourceIp(raw);
            } else if (deviceOpts.length === 1) {
              event.preventDefault();
              applySourceIp(deviceOpts[0].dataset.firewallMapSourcePick || '');
            } else {
              event.preventDefault();
              resolveSourceBeforeSubmit();
            }
          }
        }
      });
    }
    if (sourceWrap) {
      sourceWrap.addEventListener('focusout', (event) => {
        const nextFocus = event?.relatedTarget;
        if (!nextFocus || !sourceWrap.contains?.(nextFocus)) {
          closeList();
        }
      });
    }
    document.querySelectorAll('[data-firewall-map-source-pick]').forEach((option) => {
      option.addEventListener('mousedown', (event) => {
        event.preventDefault();
      });
      option.addEventListener('click', (event) => {
        event.preventDefault();
        applySourceIp(option.dataset.firewallMapSourcePick || '');
      });
    });
    document.querySelectorAll('[data-firewall-map-source-clear]').forEach((button) => {
      button.addEventListener('click', () => applySourceIp(''));
    });
    document.querySelector('#firewallMapSimForm')?.addEventListener('submit', (event) => {
      event.preventDefault();
      if (!resolveSourceBeforeSubmit()) return;
      void runSimulation();
    });
    document.querySelectorAll('[data-firewall-map-sim-preset]').forEach((button) => button.addEventListener('click', () => {
      if (!resolveSourceBeforeSubmit()) return;
      void runSimulation(button.dataset.firewallMapSimPreset || '');
    }));
    document.querySelectorAll('[data-firewall-map-sim-clear]').forEach((button) => button.addEventListener('click', () => {
      activeSim?.controller.abort();
      activeSim = null;
      simGeneration += 1;
      state.firewallMapSimLoading = false;
      state.firewallMapSimResult = null;
      state.firewallMapSimResultSource = '';
      state.firewallMapSimTarget = '';
      render();
    }));
    document.querySelectorAll('[data-firewall-map-family]').forEach((button) => button.addEventListener('click', () => {
      const family = button.dataset.firewallMapFamily;
      if (!['ip', 'ip6', 'all'].includes(family)) return;
      Object.assign(state, { firewallMapFamily: family, firewallMapChain: '', firewallMapTrail: [], firewallMapRuleLimit: 200 });
      render();
    }));
    document.querySelectorAll('[data-firewall-map-view]').forEach((button) => button.addEventListener('click', () => {
      state.firewallMapView = button.dataset.firewallMapView === 'chains' ? 'chains' : 'topology';
      if (state.firewallMapView === 'topology' && state.firewallMapFamily === 'all') state.firewallMapFamily = 'ip';
      render();
    }));
    document.querySelector('#firewallMapScenario')?.addEventListener('change', (event) => {
      const scenario = event.target.value;
      if (!['forward', 'input', 'output'].includes(scenario)) return;
      state.firewallMapScenario = scenario;
      state.firewallMapHook = scenario === 'output' ? 'output' : 'prerouting';
      state.firewallMapChain = ''; state.firewallMapTrail = [];
      render();
    });
    document.querySelectorAll('[data-firewall-map-hook]').forEach((button) => {
      const activate = () => {
        const hook = button.dataset.firewallMapHook;
        if (!['prerouting', 'input', 'forward', 'output', 'postrouting'].includes(hook)) return;
        state.firewallMapHook = hook; state.firewallMapChain = ''; state.firewallMapTrail = []; state.firewallMapRuleLimit = 200;
        render();
        const selector = button.tagName?.toLowerCase() === 'button' ? `button[data-firewall-map-hook="${hook}"]` : `[data-firewall-map-hook="${hook}"][tabindex]`;
        document.querySelector(selector)?.focus({ preventScroll: true });
      };
      button.addEventListener('click', activate);
      if (button.tagName?.toLowerCase() !== 'button') button.addEventListener('keydown', (event) => {
        if (event.key === 'Enter' || event.key === ' ') { event.preventDefault(); activate(); }
      });
    });
    document.querySelectorAll('[data-firewall-map-chain]').forEach((button) => button.addEventListener('click', (event) => {
      event.stopPropagation();
      if (button.dataset.firewallMapStageHook) state.firewallMapHook = button.dataset.firewallMapStageHook;
      selectChain(button.dataset.firewallMapChain, button.dataset.firewallMapFrom);
      if (button.dataset.firewallMapScrollInspector === '1') {
        document.querySelector('#firewallMapInspector')?.scrollIntoView?.({ behavior: 'smooth', block: 'start' });
      }
    }));
    document.querySelectorAll('[data-firewall-map-scroll-inspector]:not([data-firewall-map-chain])').forEach((button) => button.addEventListener('click', () => {
      document.querySelector('#firewallMapInspector')?.scrollIntoView?.({ behavior: 'smooth', block: 'start' });
    }));
    document.querySelector('[data-firewall-map-back]')?.addEventListener('click', () => {
      const trail = [...(state.firewallMapTrail || [])];
      state.firewallMapChain = trail.pop() || ''; state.firewallMapTrail = trail; state.firewallMapRuleLimit = 200; render();
    });
    document.querySelector('[data-firewall-map-more]')?.addEventListener('click', () => { state.firewallMapRuleLimit = (state.firewallMapRuleLimit || 200) + 200; render(); });
    document.querySelector('#firewallMapSearch')?.addEventListener('input', (event) => {
      state.firewallMapQuery = event.target.value;
      const query = event.target.value.trim().toLowerCase();
      document.querySelectorAll('[data-firewall-map-search-text]').forEach((row) => { row.hidden = !row.dataset.firewallMapSearchText.includes(query); });
    });
  }

  return { load, bind };
}
