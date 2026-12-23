'use strict';
'require view';
'require uci';
'require ui';

function field(label, node, hint) {
	return E('div', { class: 'cbi-value' }, [
		E('label', { class: 'cbi-value-title' }, label),
		E('div', { class: 'cbi-value-field' }, hint ? [ node, E('div', { class: 'cbi-value-description' }, hint) ] : node)
	]);
}

function normalizeHost(host) {
	host = String(host || '').trim();
	return host || '0.0.0.0';
}

function isValidHost(host) {
	host = normalizeHost(host);
	if (host.startsWith('[') && host.endsWith(']')) host = host.slice(1, -1);
	return host.length > 0 && host.length <= 253 && /^[A-Za-z0-9.:-]+$/.test(host) && !host.includes('..');
}

function normalizePort(port) {
	port = Number(port);
	return Number.isInteger(port) && port >= 1 && port <= 65535 ? String(port) : '';
}

function urlHost(host) {
	host = normalizeHost(host);
	if (host === '0.0.0.0' || host === '::' || host === '[::]') {
		host = String(window.location.hostname || '127.0.0.1');
	}
	return host.includes(':') && !host.startsWith('[') ? `[${host}]` : host;
}

function panelUrl(host, port, tlsEnabled) {
	const scheme = tlsEnabled === true || tlsEnabled === '1' || tlsEnabled === 1 ? 'https' : 'http';
	return `${scheme}://${urlHost(host)}:${normalizePort(port) || '9090'}/`;
}

return view.extend({
	handleSaveApply: null,
	handleSave: null,
	handleReset: null,

	load() {
		return uci.load('ruopenray-ui');
	},

	render() {
		const host = normalizeHost(uci.get('ruopenray-ui', 'main', 'host'));
		const port = normalizePort(uci.get('ruopenray-ui', 'main', 'port')) || '9090';
		const tlsEnabled = uci.get('ruopenray-ui', 'main', 'tls_enabled') === '1'
			|| Boolean(uci.get('ruopenray-ui', 'main', 'tls_cert') && uci.get('ruopenray-ui', 'main', 'tls_key'));
		const url = panelUrl(host, port, tlsEnabled);

		const hostInput = E('input', {
			id: 'ruopenray-host',
			class: 'cbi-input-text',
			value: host,
			placeholder: '0.0.0.0'
		});
		const portInput = E('input', {
			id: 'ruopenray-port',
			class: 'cbi-input-text',
			value: port,
			inputmode: 'numeric',
			placeholder: '9090'
		});
		const link = E('a', {
			id: 'ruopenray-link',
			href: url,
			target: '_blank',
			rel: 'noopener'
		}, url);
		const openButton = E('a', {
			id: 'ruopenray-open',
			class: 'cbi-button cbi-button-apply',
			href: url,
			target: '_blank',
			rel: 'noopener'
		}, _('Открыть RuOpenRay UI'));

		const updatePreview = () => {
			if (!isValidHost(hostInput.value)) return;
			const nextUrl = panelUrl(hostInput.value, portInput.value, tlsEnabled);
			link.href = nextUrl;
			link.textContent = nextUrl;
			openButton.href = nextUrl;
		};

		hostInput.addEventListener('input', updatePreview);
		portInput.addEventListener('input', updatePreview);

		return E('div', { class: 'cbi-map' }, [
			E('h2', {}, _('RuOpenRay UI')),
			E('div', { class: 'cbi-map-descr' }, _('Отдельная панель управления Xray: серверы, маршруты, DNS, логи и обновление ядра.')),
			E('div', { class: 'cbi-section' }, [
				E('p', {}, _('RuOpenRay работает на роутере как отдельный веб-сервис.')),
				E('p', {}, [ E('strong', {}, _('Панель: ')), link ]),
				E('p', {}, openButton)
			]),
			E('div', { class: 'cbi-section' }, [
				E('h3', {}, _('Доступ к сервису')),
				field(_('Bind address'), hostInput, _('Рекомендуется указать LAN-адрес роутера, например 192.168.1.1 или 192.168.50.1. 0.0.0.0 слушает все интерфейсы, 127.0.0.1 доступен только локально на роутере.')),
				field(_('Порт'), portInput, _('После сохранения сервис будет перезапущен. Если меняете порт, откройте панель по новой ссылке.')),
				E('div', { class: 'cbi-page-actions' }, [
					E('button', {
						class: 'cbi-button cbi-button-save',
						click: ui.createHandlerFn(this, 'saveSettings', hostInput, portInput)
					}, _('Сохранить и перезапустить'))
				])
			])
		]);
	},

	saveSettings(hostInput, portInput) {
		const host = normalizeHost(hostInput.value);
		const port = normalizePort(portInput.value);
		if (!isValidHost(host)) {
			ui.addNotification(null, E('p', {}, _('Некорректный адрес привязки. Укажите IPv4, IPv6 или имя хоста.')), 'danger');
			return Promise.resolve();
		}
		if (!port) {
			ui.addNotification(null, E('p', {}, _('Порт должен быть числом от 1 до 65535.')), 'danger');
			return Promise.resolve();
		}

		if (!uci.get('ruopenray-ui', 'main')) {
			uci.add('ruopenray-ui', 'ruopenray-ui', 'main');
		}
		uci.set('ruopenray-ui', 'main', 'host', host);
		uci.set('ruopenray-ui', 'main', 'port', port);

		return uci.save()
			.then(() => uci.apply())
			.then(() => {
				ui.addNotification(null, E('p', {}, _('Настройки сохранены, RuOpenRay UI перезапускается.')), 'info');
				window.setTimeout(() => {
					const url = panelUrl(host, port, tlsEnabled);
					const link = document.getElementById('ruopenray-link');
					const button = document.getElementById('ruopenray-open');
					if (link) {
						link.href = url;
						link.textContent = url;
					}
					if (button) button.href = url;
				}, 1200);
			})
			.catch((error) => {
				ui.addNotification(null, E('p', {}, error.message || String(error)), 'danger');
			});
	}
});
