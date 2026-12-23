export class APIError extends Error {
  constructor(message, { status, payload } = {}) {
    super(message);
    this.name = 'APIError';
    this.status = status;
    this.payload = payload;
  }
}

export function createApiClient({ getToken = () => '', onUnauthorized = () => {} } = {}) {
  function authHeaders(extra = {}, token = getToken()) {
    return {
      ...(token ? { authorization: `Bearer ${token}` } : {}),
      ...extra
    };
  }

  function assertCurrent(token) {
    if (token !== getToken()) throw new DOMException('Сессия авторизации изменилась', 'AbortError');
  }

  async function parseResponse(response) {
    const type = response.headers.get('content-type') || '';
    if (response.status === 204 || response.status === 205) return {};
    const text = await response.text();
    if (!text.trim()) return type.includes('application/json') ? {} : '';
    if (!type.includes('application/json')) return text;
    try {
      return JSON.parse(text);
    } catch (error) {
      return { error: text || error.message };
    }
  }

  async function request(path, options = {}) {
    const token = getToken();
    const response = await fetch(path, {
      ...options,
      headers: {
        'content-type': 'application/json',
        ...authHeaders(options.headers || {}, token)
      }
    });
    const payload = await parseResponse(response);
    assertCurrent(token);
    if (!response.ok) {
      if (response.status === 401 && token === getToken()) onUnauthorized();
      const message = typeof payload === 'string'
        ? payload
        : payload?.error || payload?.message || response.statusText || `HTTP ${response.status}`;
      throw new APIError(message, { status: response.status, payload });
    }
    return payload;
  }

  async function upload(path, formData, options = {}) {
    const token = getToken();
    const response = await fetch(path, {
      ...options,
      method: options.method || 'POST',
      body: formData,
      headers: authHeaders(options.headers || {}, token)
    });
    const payload = await parseResponse(response);
    assertCurrent(token);
    if (!response.ok) {
      if (response.status === 401 && token === getToken()) onUnauthorized();
      const message = typeof payload === 'string'
        ? payload
        : payload?.error || payload?.message || response.statusText || `HTTP ${response.status}`;
      throw new APIError(message, { status: response.status, payload });
    }
    return payload;
  }

  async function text(path, options = {}) {
    const token = getToken();
    const response = await fetch(path, {
      ...options,
      headers: authHeaders(options.headers || {}, token)
    });
    if (response.status === 401) {
      if (token === getToken()) onUnauthorized();
      throw new Error('Требуется авторизация');
    }
    if (!response.ok) {
      throw new Error(response.statusText || `HTTP ${response.status}`);
    }
    const body = await response.text();
    assertCurrent(token);
    return body;
  }

  return { authHeaders, request, text, upload };
}
