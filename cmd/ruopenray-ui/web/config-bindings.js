import { pruneServerValidation } from './server-validation-state.js';

export function bindConfigControls({ state, scheduleServerDraftSave }) {
  const jsonDraftNode = document.querySelector('#jsonDraft');
  let parseTimer = null;
  const syncParsedDraft = (raw) => {
    try {
      state.config = JSON.parse(raw);
      pruneServerValidation(state);
      if (typeof scheduleServerDraftSave === 'function') scheduleServerDraftSave(state.config);
    } catch {
      // Keep the draft text editable until the user fixes JSON.
    }
  };
  jsonDraftNode?.addEventListener('input', (event) => {
    const raw = event.target.value;
    state.jsonDraft = raw;
    state.configScrollTop = event.target.scrollTop;
    clearTimeout(parseTimer);
    parseTimer = setTimeout(() => syncParsedDraft(raw), 250);
  });
  jsonDraftNode?.addEventListener('change', (event) => {
    clearTimeout(parseTimer);
    syncParsedDraft(event.target.value);
  });
  jsonDraftNode?.addEventListener('scroll', (event) => {
    state.configScrollTop = event.target.scrollTop;
  }, { passive: true });
}
