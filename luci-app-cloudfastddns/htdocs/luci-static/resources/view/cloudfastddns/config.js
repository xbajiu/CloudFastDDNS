'use strict';
// SPDX-License-Identifier: Apache-2.0
'require view';
'require form';
'require rpc';
'require ui';
'require fs';
'require session';

var HELPER = '/usr/libexec/cloudfastddns-call';
var callHelper = rpc.declare({
	object: 'file',
	method: 'exec',
	params: [ 'command', 'params' ],
	nobatch: true
});

var actionInProgress = false;
var refreshInProgress = false;
var refreshGeneration = 0;
var logsBusy = false;
var logsLoaded = false;
var pollTimer = null;
var configActionsEl = null;
var pendingFooterEl = null;

function attachConfigFooter() {
	if (configActionsEl && pendingFooterEl) {
		configActionsEl.appendChild(pendingFooterEl);
		pendingFooterEl = null;
	}
}

var state = {
	loading: true,
	error: null,
	core: 'unknown',
	installed: false,
	running: false,
	enabled: true,
	host: '0.0.0.0',
	port: 9909,
	dataDir: '/etc/cloudfastddns',
	arch: '-',
	version: '-',
	buildDate: '-',
	cfstReady: false,
	initialized: false,
	apiReachable: false,
	taskRunning: false,
	taskStatus: 'idle',
	phase: '',
	autoRun: false,
	timing: '',
	nextRun: '',
	results: [],
	resultsUpdatedAt: ''
};

var ipEditors = {};
var tabNames = [ 'overview', 'rules', 'maintenance' ];

function refreshCachedMenu() {
	if (typeof session === 'undefined' || !session.getLocalData || !session.setLocalData || !ui.menu || !ui.menu.flushCache)
		return false;
	try {
		var cached = session.getLocalData('menu');
		if (!cached || typeof cached !== 'object')
			return false;
		var admin = cached.children && cached.children.admin;
		var services = admin && admin.children && admin.children.services;
		var entry = services && services.children && services.children.cloudfastddns;
		if (entry && entry.title && entry.satisfied !== false) {
			session.setLocalData('cfdMenuRefresh', null);
			return false;
		}
		if (session.getLocalData('cfdMenuRefresh') || !session.setLocalData('cfdMenuRefresh', true))
			return false;
		ui.menu.flushCache();
		if (session.getLocalData('menu') != null)
			return false;
		window.location.reload();
		return true;
	}
	catch (e) {
		return false;
	}
}

function parseJSON(value, source) {
	try {
		return JSON.parse(value);
	}
	catch (e) {
		throw new Error(_('Invalid response from %s.').format(source));
	}
}

function helper(args) {
	return callHelper(HELPER, args).then(function(res) {
		if (!res || typeof res !== 'object')
			throw new Error(rpc.getStatusText(res));
		if (typeof res.code === 'number' && res.code !== 0) {
			var detail = (res.stderr || res.stdout || '').trim() ||
				_('Command failed (exit code %s).').format(res.code);
			throw new Error(detail.substring(0, 400));
		}
		return (res.stdout || '').trim();
	}).catch(function(err) {
		throw new Error('cloudfastddns-call ' + args[0] + ': ' +
			(err && err.message ? err.message : _('The operation failed.')));
	});
}

function notifyError(err) {
	var msg = err && err.message ? err.message : _('The operation failed.');
	ui.addNotification(null, E('p', {}, msg));
}

function hostForURL() {
	var host = window.location.hostname;
	return host.indexOf(':') > -1 && host.charAt(0) !== '[' ? '[' + host + ']' : host;
}

function consoleURL() {
	return 'http://' + hostForURL() + ':' + state.port + '/';
}

function updateText(id, value, css) {
	var node = document.getElementById(id);
	if (!node)
		return;
	node.textContent = value;
	if (css !== undefined)
		node.className = 'cfd-value' + (css ? ' cfd-state-' + css : '');
}

function setDisabled(id, disabled) {
	var node = document.getElementById(id);
	if (node)
		node.disabled = disabled;
}

function textRow(label, id) {
	return E('div', { 'class': 'cfd-stat' }, [
		E('div', { 'class': 'cfd-label' }, label),
		E('div', { 'class': 'cfd-value', 'id': id }, _('Collecting data…'))
	]);
}

function panelTitle(title) {
	return E('div', { 'class': 'cfd-panel-title', 'role': 'heading', 'aria-level': '3' }, title);
}

function copyTextValue(text, message) {
	function fallback() {
		var ta = document.createElement('textarea');
		ta.value = text;
		ta.style.position = 'fixed';
		ta.style.opacity = '0';
		document.body.appendChild(ta);
		ta.select();
		try {
			document.execCommand('copy');
			ui.addNotification(null, E('p', {}, message), 'info');
		}
		catch (e) {
			ui.addNotification(null, E('p', {}, _('Copy failed. Please copy it manually.')), 'warning');
		}
		document.body.removeChild(ta);
	}
	if (typeof navigator !== 'undefined' && navigator.clipboard && navigator.clipboard.writeText) {
		return navigator.clipboard.writeText(text).then(function() {
			ui.addNotification(null, E('p', {}, message), 'info');
		}).catch(fallback);
	}
	fallback();
}

function renderResultsTable() {
	var container = document.getElementById('cfd-results-body');
	var meta = document.getElementById('cfd-results-meta');
	if (!container || !meta)
		return;

	meta.textContent = state.resultsUpdatedAt ?
		_('Last updated: %s').format(state.resultsUpdatedAt) :
		_('Top optimized Cloudflare IPs from the latest speedtest.');

	while (container.firstChild)
		container.removeChild(container.firstChild);

	if (!state.results || !state.results.length) {
		container.appendChild(E('p', { 'class': 'cfd-hint' }, _('No speedtest results yet. Click Run speedtest now or configure your Cloudflare parameters in the Web console.')));
		return;
	}

	var rows = state.results.slice(0, 10).map(function(item, idx) {
		var ip = item.ip || '-';
		return E('tr', {}, [
			E('td', {}, String(item.rank || (idx + 1))),
			E('td', { 'class': 'cfd-results-ip' }, ip),
			E('td', {}, item.loss || '-'),
			E('td', {}, item.latency || '-'),
			E('td', {}, item.speed || '-'),
			E('td', {}, item.colo || '-'),
			E('td', {}, E('button', {
				'type': 'button',
				'class': 'btn cbi-button cfd-copy-btn',
				'click': function() {
					copyTextValue(ip, _('Copied IP: %s').format(ip));
				}
			}, _('Copy')))
		]);
	});

	container.appendChild(E('div', { 'class': 'cfd-results-wrap' }, [
		E('table', { 'class': 'cfd-results-table' }, [
			E('thead', {}, [
				E('tr', {}, [
					E('th', {}, '#'),
					E('th', {}, _('IP address')),
					E('th', {}, _('Loss')),
					E('th', {}, _('Latency (ms)')),
					E('th', {}, _('Speed (MB/s)')),
					E('th', {}, _('Colo')),
					E('th', {}, _('Action'))
				])
			]),
			E('tbody', {}, rows)
		])
	]));
}

function updateDashboard(updateInputs) {
	var refresh = document.getElementById('cfd-refresh');
	if (refresh) {
		refresh.disabled = refreshInProgress || actionInProgress;
		refresh.textContent = refreshInProgress ? _('Refreshing…') : _('Refresh');
	}

	var coreLabels = {
		ready: _('Installed'),
		permissions: _('Execution permission missing'),
		missing: _('Core missing'),
		unknown: state.loading ? _('Collecting data…') : _('Unable to inspect core.')
	};
	var coreCss = state.core === 'ready' ? 'success' : (state.core === 'unknown' && state.loading ? '' : 'error');
	updateText('cfd-install', state.error && state.core === 'unknown' ? state.error : (coreLabels[state.core] || coreLabels.unknown), coreCss);
	updateText('cfd-core-health', coreLabels[state.core] || coreLabels.unknown);
	updateText('cfd-query-error', state.error || '');

	var runBadge = document.getElementById('cfd-running');
	if (runBadge) {
		runBadge.textContent = state.loading && !state.installed ? _('Collecting data…') : (state.running ? _('Running') : _('Stopped'));
		runBadge.className = 'cfd-value' + (state.running ? ' cfd-state-success' : '');
	}

	updateText('cfd-version', state.version || '-');
	updateText('cfd-arch', state.arch || '-');
	updateText('cfd-cfst-status', state.cfstReady ? _('Ready') : (state.running ? _('Will download on first run') : _('Not downloaded yet')), state.cfstReady ? 'success' : 'warning');

	var phaseText = !state.running ? _('Service stopped') : (state.phase || (state.apiReachable ? _('Idle') : _('Starting Web console…')));
	updateText('cfd-phase', phaseText);

	var schedText = state.autoRun ?
		(_('Enabled (%s)').format(state.timing || '-') + (state.nextRun ? ' · ' + _('Next: %s').format(state.nextRun) : '')) :
		(state.apiReachable ? _('Manual mode (cron disabled in config.conf)') : '-');
	updateText('cfd-schedule', schedText);

	updateText('cfd-listen-summary', state.host + ':' + state.port);
	updateText('cfd-datadir-summary', state.dataDir);
	updateText('cfd-cfst-detail', state.cfstReady ?
		_('Downloaded independently into %s/cf_ddns/cfst.').format(state.dataDir) :
		_('Not downloaded yet. CloudFastDDNS downloads cfst automatically on first start or speedtest.'));

	var link = document.getElementById('cfd-admin-link');
	var accessible = state.running && !actionInProgress;
	if (link) {
		link.textContent = accessible ? _('Open Web console') : (state.loading ? _('Collecting data…') : _('Available when the service is running'));
		updateText('cfd-admin-address', accessible ? consoleURL() : '');
		link.style.pointerEvents = accessible ? '' : 'none';
		link.setAttribute('aria-disabled', accessible ? 'false' : 'true');
		if (accessible) {
			link.href = consoleURL();
			link.removeAttribute('tabindex');
		}
		else {
			link.removeAttribute('href');
			link.setAttribute('tabindex', '-1');
		}
	}

	var portInput = document.getElementById('cfd-port');
	var hostInput = document.getElementById('cfd-host');
	if (portInput && updateInputs)
		portInput.value = state.port;
	if (hostInput && updateInputs)
		hostInput.value = state.host;

	var busy = refreshInProgress || actionInProgress;
	setDisabled('cfd-service-start', !state.installed || busy || state.running);
	setDisabled('cfd-service-restart', !state.installed || busy);
	setDisabled('cfd-service-stop', busy || !state.running);
	setDisabled('cfd-task-start', !state.running || busy || state.taskRunning);
	setDisabled('cfd-task-stop', !state.running || busy || !state.taskRunning);
	setDisabled('cfd-save-port', busy);
	setDisabled('cfd-save-host', busy);
	setDisabled('cfd-core-fix', state.core !== 'permissions' || busy);
	setDisabled('cfd-reinit-cfst', !state.installed || busy);
	setDisabled('cfd-download-conf', !state.installed || busy);

	[ 'ipv4', 'ipv6' ].forEach(function(kind) {
		var ed = ipEditors[kind];
		if (!ed)
			return;
		setDisabled('cfd-rules-load-' + kind, busy);
		setDisabled('cfd-rules-save-' + kind, busy || !ed.loaded);
		setDisabled('cfd-rules-text-' + kind, busy || !ed.loaded);
	});

	renderResultsTable();
}

function schedulePoll() {
	if (pollTimer) {
		window.clearTimeout(pollTimer);
		pollTimer = null;
	}
	if (state.running && (state.taskRunning || !state.apiReachable)) {
		pollTimer = window.setTimeout(function() {
			if (!document.getElementById('cfd-page'))
				return;
			if (typeof document.visibilityState === 'string' && document.visibilityState !== 'visible') {
				schedulePoll();
				return;
			}
			loadState(false);
		}, 4000);
	}
}

function loadState(updateInputs) {
	if (refreshInProgress || actionInProgress)
		return Promise.resolve();
	var generation = ++refreshGeneration;
	function current() { return generation === refreshGeneration; }

	refreshInProgress = true;
	state.loading = true;
	state.error = null;
	updateDashboard(false);

	return Promise.all([
		helper([ 'overview' ]).then(function(raw) {
			if (!current())
				return;
			var data = parseJSON(raw, 'overview');
			if (!data || !data.ok)
				throw new Error(_('Unable to load CloudFastDDNS status.'));
			state.core = data.core || 'unknown';
			state.installed = state.core === 'ready';
			state.running = data.running === true;
			state.enabled = data.enabled === true;
			state.host = data.host || '0.0.0.0';
			state.port = Number(data.port) || 9909;
			state.dataDir = data.data_dir || '/etc/cloudfastddns';
			state.arch = data.arch || '-';
			state.version = data.version || '-';
			state.buildDate = data.build_date || '-';
			state.cfstReady = data.cfst_ready === true;
			state.initialized = data.initialized === true;
			state.apiReachable = data.api_reachable === true;
			state.taskRunning = data.task_running === true;
			state.taskStatus = data.task_status || 'idle';
			state.phase = data.phase || '';
			state.autoRun = data.auto_run === true;
			state.timing = data.timing || '';
			state.nextRun = data.next_run || '';
		}).catch(function(err) {
			if (!current())
				return;
			state.error = err && err.message ? err.message : _('Unable to load CloudFastDDNS status.');
		}),
		helper([ 'results' ]).then(function(raw) {
			if (!current())
				return;
			var res = parseJSON(raw, 'results');
			var payload = res && res.data ? res.data : {};
			state.results = Array.isArray(payload.items) ? payload.items : [];
			state.resultsUpdatedAt = payload.updated_at || '';
		}).catch(function() {
			if (!current())
				return;
			state.results = [];
		})
	]).then(function() {
		if (!current())
			return;
		state.loading = false;
		refreshInProgress = false;
		updateDashboard(updateInputs !== false);
		schedulePoll();
	});
}

function runAction(args, successMessage, confirmMessage) {
	if (actionInProgress || refreshInProgress)
		return Promise.resolve();
	if (confirmMessage && !window.confirm(confirmMessage))
		return Promise.resolve();
	actionInProgress = true;
	updateDashboard(false);
	return helper(args).then(function(out) {
		var msg = successMessage;
		if (args[0] === 'task-start' || args[0] === 'task-stop') {
			var res = null;
			try { res = JSON.parse(out); } catch (ignore) {}
			if (res && res.ok === false)
				throw new Error(res.message || _('The operation failed.'));
			if (res && res.message)
				msg = res.message;
		}
		ui.addNotification(null, E('p', {}, msg), 'info');
	}, notifyError).then(function() {
		actionInProgress = false;
		return loadState(true);
	});
}

function ipListAction(kind, save) {
	var ed = ipEditors[kind];
	if (actionInProgress || refreshInProgress)
		return Promise.resolve();
	if (!save && ed.dirty && !window.confirm(_('Discard unsaved IP list changes and reload?')))
		return Promise.resolve();

	actionInProgress = true;
	updateDashboard(false);
	var task;
	if (save) {
		var content = document.getElementById('cfd-rules-text-' + kind).value;
		if (content.length > 65536) {
			actionInProgress = false;
			updateDashboard(false);
			notifyError(new Error(_('IP list exceeds the 64 KiB size limit.')));
			return Promise.resolve();
		}
		task = fs.write('/tmp/cloudfastddns-luci-edit.tmp', content).then(function() {
			return helper([ 'ip-list-save', kind ]);
		}).then(function() {
			ed.dirty = false;
			updateText('cfd-rules-status-' + kind, _('Saved. The updated IP list applies to the next speedtest run.'));
			ui.addNotification(null, E('p', {}, _('IP list saved.')), 'info');
		});
	}
	else {
		task = helper([ 'ip-list-read', kind ]).then(function(raw) {
			var res = parseJSON(raw, 'ip-list-read');
			if (!res || !res.ok)
				throw new Error(_('Unable to read IP list file.'));
			ed.loaded = true;
			ed.dirty = false;
			document.getElementById('cfd-rules-text-' + kind).value = res.content || '';
			updateText('cfd-rules-path-' + kind, res.path || '');
			updateText('cfd-rules-status-' + kind, res.exists ?
				_('Loaded from data directory.') :
				_('File not initialized yet. Start the service once or edit and save below.'));
		});
	}
	return task.catch(notifyError).then(function() {
		actionInProgress = false;
		updateDashboard(false);
	});
}

function ipEditorPanel(kind, title, fileName, description, formatHelp) {
	ipEditors[kind] = { loaded: false, dirty: false };
	return E('section', { 'class': 'cbi-section cfd-panel cfd-rule-panel', 'aria-label': title }, [
		E('div', { 'class': 'cfd-panel-heading' }, [
			panelTitle(title),
			E('code', { 'class': 'cfd-file-name' }, fileName)
		]),
		E('p', { 'class': 'cfd-hint cfd-rule-description' }, description),
		E('div', { 'id': 'cfd-rules-path-' + kind, 'class': 'cfd-value' }),
		E('label', { 'for': 'cfd-rules-text-' + kind }, _('File contents')),
		E('textarea', {
			'id': 'cfd-rules-text-' + kind,
			'class': 'cfd-rules-text',
			'rows': 12,
			'spellcheck': 'false',
			'disabled': true,
			'input': function() { ipEditors[kind].dirty = true; }
		}),
		E('div', { 'class': 'cfd-actions' }, [
			E('button', {
				'type': 'button',
				'id': 'cfd-rules-save-' + kind,
				'class': 'btn cbi-button cbi-button-save',
				'click': function() { return ipListAction(kind, true); }
			}, _('Save file')),
			E('button', {
				'type': 'button',
				'id': 'cfd-rules-load-' + kind,
				'class': 'btn cbi-button',
				'click': function() { return ipListAction(kind, false); }
			}, _('Load / Reload'))
		]),
		E('p', { 'id': 'cfd-rules-status-' + kind, 'class': 'cfd-hint', 'role': 'status', 'aria-live': 'polite' }),
		E('details', { 'class': 'cfd-format-help' }, [
			E('summary', {}, _('Format and behavior')),
			E('p', { 'class': 'cfd-hint' }, formatHelp)
		])
	]);
}

function downloadConfigBackup() {
	if (actionInProgress)
		return Promise.resolve();
	return helper([ 'config-read' ]).then(function(raw) {
		var res = parseJSON(raw, 'config-read');
		if (!res || !res.exists)
			throw new Error(_('config.conf does not exist yet. Start the service once to generate defaults.'));
		var blob = new Blob([ res.content || '' ], { type: 'text/plain;charset=utf-8' });
		var url = URL.createObjectURL(blob);
		var link = E('a', { 'href': url, 'download': 'cloudfastddns-config.conf' });
		document.body.appendChild(link);
		link.click();
		link.parentNode.removeChild(link);
		window.setTimeout(function() { URL.revokeObjectURL(url); }, 60000);
		ui.addNotification(null, E('p', {}, _('Configuration backup downloaded.')), 'info');
	}).catch(notifyError);
}

function readLogs() {
	if (logsBusy)
		return Promise.resolve();
	logsBusy = true;
	setDisabled('cfd-logs-refresh', true);
	setDisabled('cfd-logs-copy', true);
	var status = document.getElementById('cfd-logs-status');
	var output = document.getElementById('cfd-logs-text');
	if (status)
		status.textContent = _('Reading recent logs…');

	return helper([ 'logs' ]).then(function(raw) {
		var data = parseJSON(raw, 'logs');
		if (!data || !data.ok)
			throw new Error(_('Unable to read logs.'));
		var sections = [];
		sections.push('=== ' + _('Task run log') + ' (' + (data.log_path || 'run.log') + ') ===');
		sections.push(data.run_log ? data.run_log : _('(Empty)'));
		sections.push('', '=== ' + _('OpenWrt system log (cloudfastddns)') + ' ===');
		sections.push(data.sys_log ? data.sys_log : _('(No matching syslog entries)'));
		output.value = sections.join('\n');
		status.textContent = _('Last read: %s').format(new Date().toLocaleString());
		logsLoaded = true;
	}).catch(function(err) {
		if (status)
			status.textContent = _('Unable to read logs.') + ' ' + (err && err.message ? err.message : '');
		if (output)
			output.value = '';
		logsLoaded = false;
	}).then(function() {
		logsBusy = false;
		setDisabled('cfd-logs-refresh', false);
		setDisabled('cfd-logs-copy', !output || !output.value);
	});
}

function clearLogs() {
	return runAction([ 'logs-clear' ], _('Run log cleared.')).then(function() {
		if (logsLoaded)
			return readLogs();
	});
}

function selectTab(name) {
	tabNames.forEach(function(key) {
		var button = document.getElementById('cfd-tab-' + key);
		var panel = document.getElementById('cfd-tab-panel-' + key);
		if (!button || !panel)
			return;
		button.setAttribute('aria-selected', key === name ? 'true' : 'false');
		button.setAttribute('tabindex', key === name ? '0' : '-1');
		panel.hidden = key !== name;
	});
	if (name === 'rules') {
		[ 'ipv4', 'ipv6' ].forEach(function(kind) {
			if (ipEditors[kind] && !ipEditors[kind].loaded)
				ipListAction(kind, false);
		});
	}
	else if (name === 'maintenance' && !logsLoaded) {
		readLogs();
	}
}

function serviceButton(label, css, operation) {
	return E('button', {
		'class': 'btn cbi-button ' + css,
		'id': 'cfd-service-' + operation,
		'type': 'button',
		'click': function() {
			runAction([ 'service', operation ], _('CloudFastDDNS service state updated.'),
				_('Are you sure you want to perform this service action?'));
		}
	}, label);
}

function renderPage(formNode) {
	var layout = 'columns';
	try {
		if (window.localStorage.getItem('luci-app-cloudfastddns.layout') === 'stacked')
			layout = 'stacked';
	}
	catch (e) {}

	var dashboard = E('div', { 'class': 'cfd-dashboard' }, [
		E('link', { 'rel': 'stylesheet', 'href': L.resource('view/cloudfastddns/config.css') }),
		E('div', { 'class': 'cfd-toolbar' }, [
			E('div', { 'class': 'cfd-tabs', 'role': 'tablist', 'aria-label': _('CloudFastDDNS sections') }, tabNames.map(function(key, index) {
				return E('button', {
					'type': 'button',
					'id': 'cfd-tab-' + key,
					'role': 'tab',
					'aria-controls': 'cfd-tab-panel-' + key,
					'aria-selected': index === 0 ? 'true' : 'false',
					'tabindex': index === 0 ? '0' : '-1',
					'click': function() { selectTab(key); },
					'keydown': function(event) {
						var next = event.key === 'ArrowRight' ? (index + 1) % 3 :
							event.key === 'ArrowLeft' ? (index + 2) % 3 :
							event.key === 'Home' ? 0 :
							event.key === 'End' ? 2 : -1;
						if (next >= 0) {
							event.preventDefault();
							selectTab(tabNames[next]);
							document.getElementById('cfd-tab-' + tabNames[next]).focus();
						}
					}
				}, [ _('Overview'), _('IP lists'), _('Maintenance & Logs') ][index]);
			})),
			E('div', { 'class': 'cfd-toolbar-actions' }, [
				E('div', { 'class': 'cfd-layout-control' }, [
					E('label', { 'for': 'cfd-layout' }, _('Layout')),
					E('select', {
						'id': 'cfd-layout',
						'change': function(event) {
							var value = event.target.value === 'stacked' ? 'stacked' : 'columns';
							page.setAttribute('data-layout', value);
							try { window.localStorage.setItem('luci-app-cloudfastddns.layout', value); }
							catch (e) {}
						}
					}, [
						E('option', { 'value': 'columns', 'selected': layout === 'columns' ? '' : null }, _('Side by side')),
						E('option', { 'value': 'stacked', 'selected': layout === 'stacked' ? '' : null }, _('Vertical'))
					])
				]),
				E('button', {
					'class': 'btn cbi-button cfd-refresh',
					'id': 'cfd-refresh',
					'type': 'button',
					'click': function() { return loadState(true); }
				}, _('Refresh'))
			])
		]),

		E('div', { 'id': 'cfd-tab-panel-overview', 'role': 'tabpanel', 'aria-labelledby': 'cfd-tab-overview' }, [
			E('div', { 'class': 'cfd-overview-layout' }, [
				E('section', { 'class': 'cbi-section cfd-panel cfd-service-panel', 'aria-label': _('Service overview') }, [
					E('div', { 'class': 'cfd-panel-heading' }, [
						panelTitle(_('Service overview')),
						E('div', { 'role': 'status', 'aria-live': 'polite' }, [
							E('span', { 'class': 'cfd-sr-only' }, _('Running status') + ': '),
							E('span', { 'id': 'cfd-running', 'class': 'cfd-value' }, _('Collecting data…'))
						])
					]),
					E('div', { 'class': 'cfd-stats', 'role': 'status', 'aria-live': 'polite' }, [
						textRow(_('Installation status'), 'cfd-install'),
						textRow(_('Version'), 'cfd-version'),
						textRow(_('Package architecture'), 'cfd-arch'),
						textRow(_('cfst core'), 'cfd-cfst-status'),
						textRow(_('Task phase'), 'cfd-phase'),
						textRow(_('Cron schedule'), 'cfd-schedule')
					]),
					E('p', { 'class': 'cfd-hint cfd-state-warning', 'id': 'cfd-query-error', 'role': 'status' }),
					E('div', { 'class': 'cfd-actions cfd-service-actions' }, [
						serviceButton(_('Start'), 'cbi-button-apply', 'start'),
						serviceButton(_('Restart'), '', 'restart'),
						serviceButton(_('Stop'), 'cbi-button-negative', 'stop'),
						E('button', {
							'class': 'btn cbi-button cbi-button-action',
							'id': 'cfd-task-start',
							'type': 'button',
							'click': function() { return runAction([ 'task-start' ], _('Speedtest task started.')); }
						}, _('Run speedtest now')),
						E('button', {
							'class': 'btn cbi-button',
							'id': 'cfd-task-stop',
							'type': 'button',
							'click': function() { return runAction([ 'task-stop' ], _('Stop signal sent to speedtest task.')); }
						}, _('Stop task'))
					])
				]),

				E('section', { 'class': 'cbi-section cfd-panel cfd-admin-panel', 'aria-label': _('Web console') }, [
					panelTitle(_('Web console')),
					E('p', { 'class': 'cfd-hint cfd-panel-intro' }, _('Open the built-in Web console to configure Cloudflare API credentials, DDNS hostnames, Hosts sync, cfst parameters, and notifications.')),
					E('div', { 'class': 'cfd-stats' }, [
						textRow(_('Listen address'), 'cfd-listen-summary'),
						textRow(_('Data directory'), 'cfd-datadir-summary')
					]),
					E('a', {
						'class': 'btn cbi-button cbi-button-action cfd-admin-link',
						'id': 'cfd-admin-link',
						'target': '_blank',
						'rel': 'noopener noreferrer',
						'aria-disabled': 'true',
						'tabindex': '-1'
					}, _('Available when the service is running')),
					E('div', { 'id': 'cfd-admin-address', 'class': 'cfd-value' }),
					E('details', { 'class': 'cfd-settings' }, [
						E('summary', {}, _('Access settings')),
						E('p', { 'class': 'cfd-hint' }, _('Saving the port or listen address automatically restarts CloudFastDDNS if it is currently running.')),
						E('div', { 'class': 'cfd-inline' }, [
							E('label', { 'for': 'cfd-port' }, _('Web console port')),
							E('input', { 'id': 'cfd-port', 'class': 'cbi-input-text', 'type': 'number', 'min': '1', 'max': '65535' }),
							E('button', {
								'class': 'btn cbi-button cbi-button-save',
								'id': 'cfd-save-port',
								'type': 'button',
								'click': function() {
									var port = document.getElementById('cfd-port').value;
									if (!/^\d+$/.test(port) || Number(port) < 1 || Number(port) > 65535) {
										notifyError(new Error(_('Enter a port from 1 to 65535.')));
										return;
									}
									runAction([ 'set-port', port ], _('Web console port saved.'));
								}
							}, _('Save'))
						]),
						E('div', { 'class': 'cfd-inline' }, [
							E('label', { 'for': 'cfd-host' }, _('Listen address')),
							E('input', { 'id': 'cfd-host', 'class': 'cbi-input-text', 'type': 'text', 'maxlength': '128', 'placeholder': '0.0.0.0' }),
							E('button', {
								'class': 'btn cbi-button cbi-button-save',
								'id': 'cfd-save-host',
								'type': 'button',
								'click': function() {
									var val = (document.getElementById('cfd-host').value || '').trim();
									if (!val || /[\s;|&<>$`'"\\]/.test(val)) {
										notifyError(new Error(_('Enter a valid listen address such as 0.0.0.0 or 127.0.0.1.')));
										return;
									}
									runAction([ 'set-host', val ], _('Listen address saved.'));
								}
							}, _('Save'))
						])
					])
				])
			]),

			E('section', { 'class': 'cbi-section cfd-panel cfd-results-panel', 'aria-label': _('Latest speedtest results') }, [
				E('div', { 'class': 'cfd-panel-heading' }, [
					panelTitle(_('Latest speedtest results')),
					E('span', { 'id': 'cfd-results-meta', 'class': 'cfd-hint' }, _('Collecting data…'))
				]),
				E('div', { 'id': 'cfd-results-body' })
			])
		]),

		E('div', { 'id': 'cfd-tab-panel-rules', 'role': 'tabpanel', 'aria-labelledby': 'cfd-tab-rules', 'hidden': true }, [
			E('p', { 'class': 'cfd-tab-description' }, _('Customize the IPv4 and IPv6 CIDR ranges tested by cfst. Files are stored in the configured data directory (limit 64 KiB).')),
			E('div', { 'class': 'cfd-rules-layout' }, [
				ipEditorPanel('ipv4', _('IPv4 CIDR list'), 'ip.txt',
					_('IPv4 Cloudflare subnets used when IP_ADDR is ipv4 or all.'),
					_('One CIDR range per line, e.g. 173.245.48.0/20 or 104.16.0.0/13. Leave lines clean without comments unless supported by cfst.')),
				ipEditorPanel('ipv6', _('IPv6 CIDR list'), 'ipv6.txt',
					_('IPv6 Cloudflare subnets used when IP_ADDR is ipv6 or all.'),
					_('One IPv6 CIDR range per line, e.g. 2400:cb00::/32 or 2606:4700::/32. Make sure router IPv6 connectivity is available before enabling IPv6 testing.'))
			])
		]),

		E('div', { 'id': 'cfd-tab-panel-maintenance', 'role': 'tabpanel', 'aria-labelledby': 'cfd-tab-maintenance', 'hidden': true }, [
			E('div', { 'class': 'cfd-maintenance-layout' }, [
				E('section', { 'class': 'cbi-section cfd-panel cfd-config', 'aria-label': _('Service & directory settings') }, [
					panelTitle(_('Service & directory settings')),
					E('p', { 'class': 'cfd-hint' }, _('Configure procd startup flags and data storage directory through UCI.')),
					E('div', { 'class': 'cfd-config-form' }, [ formNode, (configActionsEl = E('div', { 'id': 'cfd-config-actions' })) ])
				]),
				E('section', { 'class': 'cbi-section cfd-panel cfd-core-panel', 'aria-label': _('Core & configuration maintenance') }, [
					panelTitle(_('Core & configuration maintenance')),
					textRow(_('Core file status'), 'cfd-core-health'),
					E('div', { 'class': 'cfd-row-action' }, [
						E('div', { 'class': 'cfd-row-copy' }, [
							E('strong', {}, _('Repair execution permissions')),
							E('p', { 'class': 'cfd-hint' }, _('Restores executable permissions on /usr/bin/cloudfastddns if missing.'))
						]),
						E('button', {
							'type': 'button',
							'id': 'cfd-core-fix',
							'class': 'btn cbi-button',
							'click': function() { return runAction([ 'fix-core-perms' ], _('Core execution permissions repaired.')); }
						}, _('Repair execution permissions'))
					]),
					E('div', { 'class': 'cfd-row-action' }, [
						E('div', { 'class': 'cfd-row-copy' }, [
							E('strong', {}, _('cfst speedtest core')),
							E('p', { 'id': 'cfd-cfst-detail', 'class': 'cfd-hint' }, _('Checking status…'))
						]),
						E('button', {
							'type': 'button',
							'id': 'cfd-reinit-cfst',
							'class': 'btn cbi-button cbi-button-negative',
							'click': function() {
								return runAction([ 'reinit-cfst' ],
									_('Cleared cfst cache. The core will re-download cfst cleanly.'),
									_('Remove the cached cfst binary so CloudFastDDNS re-downloads the latest release for this router?'));
							}
						}, _('Re-download cfst'))
					]),
					E('div', { 'class': 'cfd-row-action' }, [
						E('div', { 'class': 'cfd-row-copy' }, [
							E('strong', {}, _('Configuration backup')),
							E('p', { 'class': 'cfd-hint' }, _('Download config.conf (including Cloudflare credentials and custom settings) from the router.'))
						]),
						E('button', {
							'type': 'button',
							'id': 'cfd-download-conf',
							'class': 'btn cbi-button cbi-button-action',
							'click': downloadConfigBackup
						}, _('Download config.conf'))
					])
				])
			]),

			E('section', { 'class': 'cbi-section cfd-panel' }, [
				E('div', { 'class': 'cfd-panel-heading' }, [
					panelTitle(_('Run logs & diagnostics')),
					E('div', { 'class': 'cfd-actions', 'style': 'margin-top:0' }, [
						E('button', {
							'type': 'button',
							'id': 'cfd-logs-refresh',
							'class': 'btn cbi-button',
							'click': readLogs
						}, _('Refresh logs')),
						E('button', {
							'type': 'button',
							'id': 'cfd-logs-copy',
							'class': 'btn cbi-button',
							'disabled': true,
							'click': function() {
								var ta = document.getElementById('cfd-logs-text');
								if (ta && ta.value)
									copyTextValue(ta.value, _('Logs copied.'));
							}
						}, _('Copy logs')),
						E('button', {
							'type': 'button',
							'id': 'cfd-logs-clear',
							'class': 'btn cbi-button cbi-button-negative',
							'click': function() {
								if (window.confirm(_('Clear run.log in the data directory?')))
									clearLogs();
							}
						}, _('Clear run log'))
					])
				]),
				E('p', { 'id': 'cfd-logs-status', 'class': 'cfd-hint', 'role': 'status', 'aria-live': 'polite' }, _('Open this tab or click Refresh logs to load recent entries.')),
				E('textarea', {
					'id': 'cfd-logs-text',
					'class': 'cfd-rules-text cfd-log-text',
					'readonly': true,
					'rows': 16,
					'spellcheck': 'false',
					'aria-label': _('Run logs & diagnostics')
				})
			])
		])
	]);

	var page = E('div', { 'class': 'cbi-map cfd-page', 'id': 'cfd-page', 'data-layout': layout }, [
		E('h2', {}, _('CloudFastDDNS')),
		E('div', { 'class': 'cbi-map-descr' }, _('Cloudflare SpeedTest automatic DDNS service and Web console')),
		dashboard
	]);

	attachConfigFooter();
	window.setTimeout(function() { loadState(true); }, 0);
	return page;
}

return view.extend({
	addFooter: function() {
		var footer = this.super('addFooter', arguments);
		if (footer) {
			pendingFooterEl = footer;
			attachConfigFooter();
		}
		return E([]);
	},
	render: function() {
		if (refreshCachedMenu())
			return E('p', { 'class': 'spinning' }, _('Refreshing…'));

		var map = new form.Map('cloudfastddns');
		if (typeof map.save === 'function') {
			var origSave = map.save;
			map.save = function() {
				return Promise.resolve(origSave.apply(this, arguments)).then(function(result) {
					window.setTimeout(function() { loadState(true); }, 1000);
					return result;
				});
			};
		}
		var section = map.section(form.TypedSection, 'cloudfastddns');
		section.anonymous = true;
		section.addremove = false;

		var enabled = section.option(form.Flag, 'enabled', _('Enable service'));
		enabled.rmempty = false;

		var port = section.option(form.Value, 'port', _('Web console port'));
		port.datatype = 'port';
		port.default = '9909';
		port.rmempty = false;

		var host = section.option(form.Value, 'host', _('Listen address'));
		host.default = '0.0.0.0';
		host.rmempty = false;

		var dataDir = section.option(form.Value, 'data_dir', _('Data directory'));
		dataDir.default = '/etc/cloudfastddns';
		dataDir.rmempty = false;
		dataDir.validate = function(sectionId, value) {
			if (!value || value.charAt(0) !== '/' || value.length > 512 || /[\x00-\x1f\x7f]/.test(value))
				return _('The data directory must be a safe absolute path.');
			if (value === '/' || /^\/\//.test(value) || /^\/(proc|sys|dev|run)(\/|$)/.test(value) || /\/\.\.?($|\/)/.test(value))
				return _('This data directory is not allowed.');
			return true;
		};

		var loggerOpt = section.option(form.Flag, 'logger', _('Forward stdout to system log'));
		loggerOpt.default = '1';
		loggerOpt.rmempty = false;

		return map.render().then(renderPage);
	}
});
