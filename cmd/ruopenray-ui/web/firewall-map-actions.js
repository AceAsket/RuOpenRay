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
    document.querySelector('#firewallMapSimSource')?.addEventListener('change', (event) => {
      state.firewallMapSimSource = event.target.value;
      const hadActive = Boolean(state.firewallMapSimResult || activeSim);
      activeSim?.controller.abort();
      activeSim = null;
      simGeneration += 1;
      state.firewallMapSimLoading = false;
      state.firewallMapSimResult = null;
      state.firewallMapSimResultSource = '';
      if (hadActive && String(state.firewallMapSimTarget || '').trim()) {
        void runSimulation();
      } else {
        render();
      }
    });
    document.querySelector('#firewallMapSimForm')?.addEventListener('submit', (event) => {
      event.preventDefault();
      void runSimulation();
    });
    document.querySelectorAll('[data-firewall-map-sim-preset]').forEach((button) => button.addEventListener('click', () => {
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
