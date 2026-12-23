import { countryPickerView } from './server-location-view.js';
import { proxyDisplayName } from './proxy-label.js';
import { modalNoticeView } from './notice-view.js';
import { byteSize } from './formatters.js';

export function createImportDialogView({
  state,
  escapeHtml,
  checkForTag,
  checkLabel,
  outboundTransport,
  outboundAddress,
  serverCheckButton,
  suggestedSubscriptionBalancerTag,
  serverImportPreviewItem,
}) {
function importButton(title, detail, kind) {
  return `
    <button class="quick-action" data-import-dialog="${kind}">
      <strong>${escapeHtml(title)}</strong>
      <span>${escapeHtml(detail)}</span>
    </button>
  `;
}

function serverMini(outbound) {
  const tag = outbound?.tag || 'proxy';
  const check = checkForTag(tag);
  return `
    <div class="server-mini">
      <div class="server-mini-head">
        <span class="active-badge">активный</span>
        <span class="check-badge ${check?.ok ? 'ok' : check ? 'bad' : ''}">${escapeHtml(checkLabel(check))}</span>
      </div>
      <strong>${escapeHtml(state.privacyMode ? 'Сервер' : proxyDisplayName(tag, state.serverMeta?.[tag]))}</strong>
      <span>${escapeHtml(outbound?.protocol || 'protocol')} · ${escapeHtml(outboundTransport(outbound))}</span>
      <code>${escapeHtml(state.privacyMode ? '••••' : outboundAddress(outbound))}</code>
      <div class="server-mini-actions">
        <button class="btn secondary" data-tab-jump="servers">Серверы</button>
        ${serverCheckButton(tag)}
      </div>
    </div>
  `;
}

function emptyMini(title, detail, tab) {
  return `
    <div class="empty-mini">
      <strong>${escapeHtml(title)}</strong>
      <span>${escapeHtml(detail)}</span>
      <button class="btn secondary" data-tab-jump="${tab}">Перейти</button>
    </div>
  `;
}

function importDialog(kind) {
  if (!kind) return '';
  if (kind === 'choose') {
    return `
      <div class="modal-backdrop" data-action="closeImport">
        <section class="modal import-dialog" role="dialog" aria-modal="true" aria-labelledby="importDialogTitle" data-modal>
          <div class="modal-head">
            <div>
              <h2 id="importDialogTitle">Добавить сервер</h2>
              <span>Выберите источник: одиночную ссылку VLESS/VMess/Trojan или subscription URL.</span>
            </div>
            <button class="icon-btn" type="button" data-action="closeImport" aria-label="Закрыть">×</button>
          </div>
          ${modalNoticeView(state, escapeHtml, 'import')}
          <div class="import-choice import-choice-dialog">
            ${importButton('Сервер', 'Вставить одну ссылку, увидеть имя, протокол и адрес, затем подтвердить добавление.', 'server')}
            ${importButton('Подписка', 'Скачать subscription URL, проверить найденные серверы и добавить их в профиль.', 'subscription')}
          </div>
        </section>
      </div>
    `;
  }
  const isSubscription = kind === 'subscription';
  return `
    <div class="modal-backdrop" data-action="closeImport">
      <section class="modal import-dialog" role="dialog" aria-modal="true" aria-labelledby="importFormTitle" data-modal>
      <div class="modal-head">
        <div>
          <h2 id="importFormTitle">${isSubscription ? 'Добавить подписку' : 'Добавить сервер'}</h2>
          <span>${isSubscription ? 'Сначала покажем найденные серверы, затем импортируем их в профиль.' : 'Сначала распознаем ссылку, затем подтвердим добавление.'}</span>
        </div>
        <div class="modal-head-actions">
          <button class="btn secondary compact" type="button" data-import-dialog="choose">← Источник</button>
          <button class="icon-btn" type="button" data-action="closeImport" aria-label="Закрыть">×</button>
        </div>
      </div>
      ${modalNoticeView(state, escapeHtml, 'import')}
      <div class="form-row">
        <label>Имя профиля</label>
        <input id="profileName" placeholder="Пусто = имя клиента" value="${escapeHtml(state.profileName)}" />
        <small class="muted">Если не задано, используем имя сервера или первого клиента из подписки.</small>
      </div>
      ${
        isSubscription
          ? `
            <div class="form-row">
              <label for="subscriptionUrl">URL подписки (Base64, ссылки, Xray JSON или Clash YAML)</label>
              <input id="subscriptionUrl" autocomplete="off" spellcheck="false" placeholder="https://..." value="${escapeHtml(state.subscriptionUrl)}" />
            </div>
            <div class="route-form subscription-headers-fields">
              <div class="form-row">
                <label for="subscriptionUserAgent">Клиент подписки (User-Agent)</label>
                <input id="subscriptionUserAgent" list="subscriptionClients" autocomplete="off" placeholder="RuOpenRay по умолчанию" value="${escapeHtml(state.subscriptionUserAgent || '')}" />
                <datalist id="subscriptionClients"><option value="Happ/3.2.0"></option><option value="Throne/1.4.6"></option></datalist>
                <small class="muted">Оставьте поле пустым или укажите клиент, который поддерживает провайдер.</small>
              </div>
              <label class="settings-check compact ${state.subscriptionSendHwid === true ? 'active' : ''}">
                <input id="subscriptionSendHwid" type="checkbox" ${state.subscriptionSendHwid === true ? 'checked' : ''} />
                <span><strong>Передавать HWID роутера</strong><em>При проверке и обновлении провайдер получит постоянный ID устройства. Роутер может занять одно место в подписке.</em></span>
              </label>
            </div>
            <label class="settings-check compact ${state.subscriptionAuthEnabled ? 'active' : ''}">
              <input id="subscriptionAuthEnabled" type="checkbox" ${state.subscriptionAuthEnabled ? 'checked' : ''} />
              <span><strong>Basic Auth</strong><em>Добавит Authorization при загрузке подписки. Пароль будет скрыт в списке подписок.</em></span>
            </label>
            ${state.subscriptionAuthEnabled ? `
              <div class="route-form subscription-auth-fields">
                <div class="form-row">
                  <label>Логин</label>
                  <input id="subscriptionAuthUser" autocomplete="username" value="${escapeHtml(state.subscriptionAuthUser)}" />
                </div>
                <div class="form-row">
                  <label>Пароль</label>
                  <input id="subscriptionAuthPassword" type="password" autocomplete="current-password" value="${escapeHtml(state.subscriptionAuthPassword)}" />
                </div>
              </div>
            ` : ''}
            <label class="settings-check compact ${state.subscriptionAutoBalancer ? 'active' : ''}">
              <input id="subscriptionAutoBalancer" type="checkbox" ${state.subscriptionAutoBalancer ? 'checked' : ''} />
              <span><strong>Объединить серверы в одно направление</strong><em>Правила будут ссылаться на подписку. Сервер можно будет сменить без правки правил.</em></span>
            </label>
            ${state.subscriptionAutoBalancer ? `
              <div class="route-form subscription-balancer-options">
                <div class="form-row${state.subscriptionPreview?.items?.length ? '' : ' route-value'}">
                  <label for="subscriptionBalancerTag">Тег направления</label>
                  <input id="subscriptionBalancerTag" placeholder="${escapeHtml(suggestedSubscriptionBalancerTag())}" value="${escapeHtml(state.subscriptionBalancerTag)}" />
                  <small class="muted">Уникальное имя для правил маршрутизации.</small>
                </div>
                ${state.subscriptionPreview?.items?.length ? `
                  <div class="form-row">
                    <label for="subscriptionInitialServer">Начальный сервер</label>
                    <select id="subscriptionInitialServer">
                      ${state.subscriptionPreview.items.map((item, index) => `<option value="${index}" ${index === (state.subscriptionInitialServer ?? 0) ? 'selected' : ''}>${index + 1}. ${escapeHtml(state.privacyMode ? 'Сервер' : item.tag || item.address || 'Сервер')} · ${escapeHtml(item.network || 'tcp')}</option>`).join('')}
                    </select>
                    <small class="muted">Остальные серверы останутся в подписке.</small>
                  </div>` : ''}
              </div>
            ` : ''}
            <div class="import-action-bar">
              <button class="btn secondary" data-action="previewSubscription">Проверить подписку</button>
              <button class="btn" data-action="importSubscriptionToCurrent">В текущий профиль</button>
              <button class="btn warning" data-action="importSubscriptionActive">Добавить и выбрать</button>
              <button class="btn secondary" data-action="importSubscription">Отдельным профилем</button>
            </div>
            ${state.subscriptionPreview?.report ? `<div class="preview-list" role="status">
              <strong>Записей: ${state.subscriptionPreview.report.total}; распознано: ${state.subscriptionPreview.report.accepted}; пропущено: ${state.subscriptionPreview.report.skipped}${state.subscriptionPreview.format ? ` · формат ${escapeHtml(state.subscriptionPreview.format)}` : ''}</strong>
              ${state.subscriptionPreview.profileTitle ? `<p>Профиль: <b>${escapeHtml(state.privacyMode ? 'Профиль' : state.subscriptionPreview.profileTitle)}</b></p>` : ''}
              ${state.subscriptionPreview.userInfo ? `<p>Трафик: ${escapeHtml(byteSize(state.subscriptionPreview.userInfo.used || 0))}${state.subscriptionPreview.userInfo.total ? ` / ${escapeHtml(byteSize(state.subscriptionPreview.userInfo.total))} (${state.subscriptionPreview.userInfo.usedPercent || 0}%)` : ''}${state.subscriptionPreview.userInfo.expire ? ` · до ${escapeHtml(new Date(state.subscriptionPreview.userInfo.expire * 1000).toLocaleDateString('ru-RU'))}` : ''}</p>` : ''}
              ${state.subscriptionPreview.balancers?.length ? `<p>Найдено балансировщиков Xray: ${state.subscriptionPreview.balancers.length}${state.subscriptionPreview.observatory || state.subscriptionPreview.burstObservatory ? ' (+ observatory)' : ''}</p>` : ''}
              ${(state.subscriptionPreview.warnings || []).map((warn) => `<p class="warn">${escapeHtml(state.privacyMode ? 'Предупреждение' : warn)}</p>`).join('')}
              ${state.subscriptionPreview.report.skipped > state.subscriptionPreview.report.issues.length ? '<p>Показаны первые 100 ошибок.</p>' : ''}
              ${state.subscriptionPreview.report.issues.map((issue) => `<p>Запись ${issue.entry}: ${escapeHtml(state.privacyMode ? 'Ошибка импорта' : issue.message)}</p>`).join('')}
            </div>` : ''}
            ${state.subscriptionPreview?.items?.length ? `<div class="preview-list">${state.subscriptionPreview.items.slice(0, 8).map(previewBox).join('')}</div>` : ''}
          `
          : `
            <div class="form-row">
              <label>Ссылка</label>
              <input id="importLink" placeholder="vless://..." value="${escapeHtml(state.importLink)}" />
            </div>
            <div class="form-row">
              <label>outboundTag</label>
              <input id="importOutboundTag" placeholder="Пусто = имя из ссылки" value="${escapeHtml(state.importOutboundTag)}" />
              <small class="muted">Тег используется в правилах, балансировщиках и статистике Xray.</small>
            </div>
            ${countryPickerView({
              escapeHtml,
              selected: state.importCountry,
              search: state.importCountrySearch,
              target: 'import',
              inputId: 'importCountrySearch',
              title: 'Флаг и страна'
            })}
            <div class="import-action-bar">
              <button class="btn secondary" data-action="previewImport">Распознать</button>
              <button class="btn" data-action="importToCurrent">В текущий профиль</button>
              <button class="btn warning" data-action="importActive">Добавить и выбрать</button>
              <button class="btn secondary" data-action="import">Отдельным профилем</button>
            </div>
            ${serverImportPreviewItem() ? previewBox(serverImportPreviewItem()) : ''}
          `
      }
      </section>
    </div>
  `;
}

function previewBox(item) {
  return `<article class="preview-box">
    <strong>${escapeHtml(state.privacyMode ? 'Сервер' : proxyDisplayName(item.tag || 'server', state.serverMeta?.[item.tag]))}</strong>
    <span>${escapeHtml(item.protocol || '')} · ${escapeHtml(state.privacyMode ? '••••' : [item.address, item.port].filter(Boolean).join(':'))}</span>
    <small>${escapeHtml(item.network || 'tcp')} / ${escapeHtml(item.security || 'none')}</small>
  </article>`;
}


  return {
    importButton,
    serverMini,
    emptyMini,
    importDialog,
    previewBox,
  };
}
