/**
 * The options page: pairing with a server, the device that rings, and the
 * sites where numbers become links (sites.ts). Every change applies at
 * once and says so next to where it was made.
 */

import { activeTheme, ApiError, health, NOT_NEOPBX, profile, revoke, serverOrigin, UNREACHABLE } from './api.ts';
import { failureText } from './calling.ts';
import { clientName, pair } from './pairing.ts';
import { ALL_SITES, allowedOrigins, hostOfInput, modeNow, patternOf, type Mode } from './sites.ts';
import { forgetPairing, load, save, type Stored } from './storage.ts';
import { applyTexts } from './strings.ts';
import { LANG, t } from './texts.ts';
import { applyExtensionTheme, deserializeTheme, parseActiveTheme, serializeTheme } from './theme.ts';

const $ = <E extends HTMLElement>(id: string) => document.getElementById(id) as E;

function say(id: string, text: string, tone: 'ok' | 'error' | '' = ''): void {
	const el = $(id);
	el.textContent = text;
	el.className = `status ${tone}`.trim();
}

let running: AbortController | null = null;

function sleep(ms: number, signal?: AbortSignal): Promise<void> {
	return new Promise((resolve) => {
		const timer = setTimeout(resolve, ms);
		signal?.addEventListener('abort', () => {
			clearTimeout(timer);
			resolve();
		});
	});
}

function show(part: 'form' | 'pairing' | 'paired'): void {
	$('pair-form-box').hidden = part !== 'form';
	$('pairing').hidden = part !== 'pairing';
	$('paired-box').hidden = part !== 'paired';
}

async function showPaired(s: Stored): Promise<void> {
	show('paired');
	$('paired-text').textContent = t('extension.options_paired', {
		server: new URL(s.server).host,
		name: s.account_name
	});
	const select = $<HTMLSelectElement>('device');
	select.replaceChildren(new Option(t('extension.options_device_all'), ''));
	select.value = '';
	try {
		const p = await profile(fetch, s.server, s.token);
		for (const d of p.devices.filter((x) => x.enabled)) select.append(new Option(d.name, d.id));
		select.value = p.devices.some((d) => d.id === s.device_id) ? s.device_id : '';
		await save({ account_name: p.account.name, extension: p.extension?.number ?? '', token_ended: false });
	} catch (err) {
		if (err instanceof ApiError && err.status === 401) {
			await save({ token_ended: true });
			say('pair-status', t('extension.token_ended'), 'error');
		}
	}
	select.onchange = async () => {
		await save({ device_id: select.value });
		say('pair-status', t('extension.options_saved'), 'ok');
	};
}

function pairError(err: unknown): string {
	if (err instanceof ApiError && err.code === UNREACHABLE) return t('apps.err_unreachable');
	if (err instanceof ApiError && err.code === NOT_NEOPBX) return t('apps.err_not_neopbx');
	return failureText(err, t);
}

async function startPairing(e: SubmitEvent): Promise<void> {
	e.preventDefault();
	say('pair-status', '');
	const server = serverOrigin($<HTMLInputElement>('server').value);
	if (!server) return say('pair-status', t('apps.err_address'), 'error');
	// The browser asks the person for the server, from this click
	const allowed = await chrome.permissions.request({ origins: [patternOf(server)] });
	if (!allowed) return say('pair-status', t('extension.options_permission_denied'), 'error');
	$<HTMLButtonElement>('pair').disabled = true;
	try {
		await health(fetch, server);
		running = new AbortController();
		const result = await pair(
			server,
			clientName(navigator.userAgent),
			{
				fetch,
				random: (n) => crypto.getRandomValues(new Uint8Array(n)),
				sleep,
				now: Date.now,
				onCode: (code, url) => {
					show('pairing');
					$('code').textContent = code;
					$<HTMLAnchorElement>('approve-link').href = url;
					void chrome.tabs.create({ url });
				}
			},
			running.signal
		);
		if (result.status === 'paired') {
			await save({
				server,
				token: result.token,
				token_id: result.token_id,
				account_name: result.account.name,
				token_ended: false,
				device_id: ''
			});
			const s = await load();
			await showPaired(s);
			await chrome.runtime.sendMessage({ type: 'neopbx-sync' });
		} else {
			show('form');
			if (result.status === 'denied') say('pair-status', t('extension.options_denied'), 'error');
			else if (result.status === 'expired') say('pair-status', t('extension.options_expired'), 'error');
		}
	} catch (err) {
		show('form');
		say('pair-status', pairError(err), 'error');
	} finally {
		running = null;
		$<HTMLButtonElement>('pair').disabled = false;
	}
}

async function unpair(): Promise<void> {
	const s = await load();
	try {
		if (s.server && s.token && s.token_id) await revoke(fetch, s.server, s.token, s.token_id);
	} catch {
		/* the token is forgotten here all the same; the server ends it at its end date or under Click to call */
	}
	await forgetPairing();
	if (s.server) await chrome.permissions.remove({ origins: [patternOf(s.server)] }).catch(() => false);
	await save({ server: '' });
	show('form');
	say('pair-status', t('extension.options_unpaired'), 'ok');
}

function listItem(text: string, removeLabel: string, onRemove: () => void): HTMLLIElement {
	const li = document.createElement('li');
	const who = document.createElement('span');
	who.className = 'who';
	who.textContent = text;
	const btn = document.createElement('button');
	btn.type = 'button';
	btn.textContent = t('extension.options_remove');
	btn.setAttribute('aria-label', removeLabel);
	btn.onclick = onRemove;
	li.append(who, btn);
	return li;
}

async function renderSites(): Promise<void> {
	const s = await load();
	const granted = (await chrome.permissions.getAll()).origins ?? [];
	const mode = modeNow(s, granted);
	for (const r of document.querySelectorAll<HTMLInputElement>('input[name=mode]'))
		r.checked = r.value === mode;
	$('allowed-box').hidden = mode !== 'allow';
	$('blocked-box').hidden = mode !== 'all';
	const allowed = allowedOrigins(granted, s.server || null);
	$('allowed').replaceChildren(
		...allowed.map((o) =>
			listItem(new URL(o).host, t('extension.options_remove_site', { site: new URL(o).host }), async () => {
				await chrome.permissions.remove({ origins: [patternOf(o)] });
				say('sites-status', t('extension.options_saved'), 'ok');
				void renderSites();
			})
		)
	);
	$('allowed-empty').hidden = allowed.length > 0;
	$('blocked').replaceChildren(
		...s.blocked.map((h) =>
			listItem(h, t('extension.options_remove_site', { site: h }), async () => {
				await save({ blocked: s.blocked.filter((x) => x !== h) });
				say('sites-status', t('extension.options_saved'), 'ok');
				void renderSites();
			})
		)
	);
	$('blocked-empty').hidden = s.blocked.length > 0;
}

async function setMode(mode: Mode): Promise<void> {
	if (mode === 'all') {
		// One question for every site, from this click
		const ok = await chrome.permissions.request({ origins: ALL_SITES });
		if (!ok) {
			say('sites-status', t('extension.options_permission_denied'), 'error');
			return renderSites();
		}
	} else {
		const s = await load();
		const keep = s.server ? [patternOf(s.server)] : [];
		await chrome.permissions
			.remove({ origins: ALL_SITES.filter((p) => !keep.includes(p)) })
			.catch(() => false);
	}
	await save({ mode });
	say('sites-status', t('extension.options_saved'), 'ok');
	await renderSites();
}

async function main(): Promise<void> {
	applyTexts(document, t);
	document.documentElement.lang = LANG;
	document.documentElement.dir = ['ar'].includes(LANG) ? 'rtl' : 'ltr';
	document.title = t('extension.options_title');
	$<HTMLFormElement>('pair-form').onsubmit = (e) => void startPairing(e);
	$('stop').onclick = () => running?.abort();
	$('unpair').onclick = () => void unpair();
	for (const r of document.querySelectorAll<HTMLInputElement>('input[name=mode]'))
		r.onchange = () => void setMode(r.value as Mode);
	$<HTMLFormElement>('block-form').onsubmit = async (e) => {
		e.preventDefault();
		const input = $<HTMLInputElement>('block-site');
		const host = hostOfInput(input.value);
		if (!host) return say('sites-status', t('extension.options_site_invalid'), 'error');
		const s = await load();
		await save({ blocked: [...new Set([...s.blocked, host])].sort() });
		input.value = '';
		say('sites-status', t('extension.options_saved'), 'ok');
		void renderSites();
	};
	const s = await load();
	applyExtensionTheme(document, deserializeTheme(s.theme));
	if (s.server && s.token) {
		await showPaired(s);
		void activeTheme(fetch, s.server, s.token)
			.then(async (raw) => {
				const next = parseActiveTheme(raw);
				applyExtensionTheme(document, next);
				await save({ theme: serializeTheme(next) });
			})
			.catch(() => undefined);
	} else {
		show('form');
		if (s.server) $<HTMLInputElement>('server').value = s.server;
	}
	await renderSites();
}

void main();
