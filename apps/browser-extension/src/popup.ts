/**
 * The popup of the toolbar button: who the extension calls as, a field to
 * call a number, the switch for the current site, "Find numbers on this
 * page once" (activeTab), and the last calls with Call back.
 */

import { activeTheme, ApiError, profile, recentCalls, UNREACHABLE } from './api.ts';
import { callNumber, failureText } from './calling.ts';
import { numberInSelection } from './detect.ts';
import { serverCountry } from './emergency.ts';
import { homePlan, PLANS } from './plans.ts';
import { modeNow, originOf, patternOf, siteEnabled } from './sites.ts';
import { load, save, type Stored } from './storage.ts';
import { applyTexts } from './strings.ts';
import { LANG, t } from './texts.ts';
import { applyExtensionTheme, deserializeTheme, parseActiveTheme, serializeTheme } from './theme.ts';

const $ = <E extends HTMLElement>(id: string) => document.getElementById(id) as E;

function say(el: HTMLElement, text: string, tone: 'ok' | 'error' | '' = ''): void {
	el.textContent = text;
	el.className = `status ${tone}`.trim();
}

async function call(number: string): Promise<void> {
	const status = $('call-status');
	const n = numberInSelection(number, homePlan(navigator.languages, await serverCountry()), PLANS);
	if (!n) return say(status, t('extension.no_number'), 'error');
	say(status, '');
	const r = await callNumber(n, t);
	say(status, r.text, r.ok ? 'ok' : 'error');
	if (r.ok) void loadRecent();
}

async function activeTab(): Promise<chrome.tabs.Tab | undefined> {
	const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
	return tab;
}

async function injectNow(tabId: number): Promise<void> {
	await chrome.scripting.insertCSS({ target: { tabId }, files: ['content.css'] });
	await chrome.scripting.executeScript({ target: { tabId }, files: ['content.js'] });
}

async function siteSwitch(s: Stored): Promise<void> {
	const tab = await activeTab();
	const origin = originOf(tab?.url);
	if (!tab?.id || !origin || origin === s.server) return;
	const host = new URL(origin).host;
	const box = $('site');
	const input = $<HTMLInputElement>('site-switch');
	const note = $('site-note');
	box.hidden = false;
	$('site-label').textContent = t('extension.popup_site', { site: host });
	const granted = (await chrome.permissions.getAll()).origins ?? [];
	input.checked = siteEnabled(origin, s, granted, s.server);
	input.onchange = async () => {
		note.hidden = true;
		const on = input.checked;
		if (modeNow(s, granted) === 'all') {
			s.blocked = on ? s.blocked.filter((h) => h !== host) : [...new Set([...s.blocked, host])];
			await save({ blocked: s.blocked });
		} else if (on) {
			// The browser asks the person for this one site
			const ok = await chrome.permissions.request({ origins: [patternOf(origin)] });
			if (!ok) {
				input.checked = false;
				return;
			}
		} else {
			await chrome.permissions.remove({ origins: [patternOf(origin)] });
		}
		await chrome.runtime.sendMessage({ type: 'neopbx-sync' });
		if (on) await injectNow(tab.id!).catch(() => undefined);
		else {
			note.textContent = t('extension.popup_site_off');
			note.hidden = false;
		}
	};
}

function directionText(c: { direction: string; outcome: string }): string {
	if (c.direction === 'incoming' && c.outcome !== 'answered') return t('extension.popup_missed');
	return t(c.direction === 'incoming' ? 'extension.popup_incoming' : 'extension.popup_outgoing');
}

async function loadRecent(): Promise<void> {
	const s = await load();
	const list = $('recent');
	const state = $('recent-state');
	if (!list.childElementCount) state.textContent = t('extension.popup_loading');
	try {
		const calls = await recentCalls(fetch, s.server, s.token, 5);
		list.replaceChildren();
		state.textContent = calls.length ? '' : t('extension.popup_recent_empty');
		const when = new Intl.DateTimeFormat(LANG, { dateStyle: 'short', timeStyle: 'short' });
		for (const c of calls) {
			const li = document.createElement('li');
			const who = document.createElement('span');
			who.className = 'who';
			who.textContent = c.name || c.number;
			const sub = document.createElement('span');
			sub.className = 'sub';
			sub.textContent = `${directionText(c)}, ${when.format(new Date(c.started_at))}`;
			who.append(sub);
			const btn = document.createElement('button');
			btn.type = 'button';
			btn.textContent = t('extension.popup_call_back');
			btn.setAttribute('aria-label', t('extension.popup_call_back_to', { name: c.name || c.number }));
			btn.disabled = !c.number;
			btn.onclick = () => void call(c.number);
			li.append(who, btn);
			list.append(li);
		}
	} catch {
		state.textContent = t('extension.popup_recent_error');
	}
}

async function main(): Promise<void> {
	applyTexts(document, t);
	document.documentElement.lang = LANG;
	document.documentElement.dir = ['ar'].includes(LANG) ? 'rtl' : 'ltr';
	const s = await load();
	applyExtensionTheme(document, deserializeTheme(s.theme));
	$('open-options').onclick = () => void chrome.runtime.openOptionsPage();
	$('settings').onclick = () => void chrome.runtime.openOptionsPage();
	if (!s.server || !s.token) {
		$('unpaired').hidden = false;
		return;
	}
	void activeTheme(fetch, s.server, s.token)
		.then(async (raw) => {
			const next = parseActiveTheme(raw);
			applyExtensionTheme(document, next);
			await save({ theme: serializeTheme(next) });
		})
		.catch(() => undefined);
	$('paired').hidden = false;
	$('who').textContent = s.extension
		? t('extension.popup_paired_as', { name: s.account_name, number: s.extension })
		: s.account_name;
	const problem = $('problem');
	if (s.token_ended) {
		problem.textContent = t('extension.token_ended');
		problem.hidden = false;
	}
	$<HTMLFormElement>('call-form').onsubmit = (e) => {
		e.preventDefault();
		void call($<HTMLInputElement>('number').value);
	};
	$('scan').onclick = async () => {
		const tab = await activeTab();
		if (tab?.id)
			await injectNow(tab.id).catch(() => say($('call-status'), t('extension.popup_scan_refused'), 'error'));
	};
	void siteSwitch(s);
	void loadRecent();
	// The account and extension may have changed on the server
	try {
		const p = await profile(fetch, s.server, s.token);
		await save({ account_name: p.account.name, extension: p.extension?.number ?? '', token_ended: false });
		$('who').textContent = p.extension
			? t('extension.popup_paired_as', { name: p.account.name, number: p.extension.number })
			: p.account.name;
		problem.hidden = true;
	} catch (err) {
		if (err instanceof ApiError && err.status === 401) {
			await save({ token_ended: true });
			problem.textContent = t('extension.token_ended');
		} else
			problem.textContent =
				err instanceof ApiError && err.code === UNREACHABLE ? t('apps.err_unreachable') : failureText(err, t);
		problem.hidden = false;
	}
}

void main();
