/**
 * The extension's background (a service worker in Chromium, an event page
 * in Firefox). It
 *
 * - registers the content script for the sites where numbers become links
 *   (sites.ts) whenever the settings or the granted sites change;
 * - adds "Call the selected number" to the context menu of a selection;
 * - places the calls the content script asks for (calling.ts), after the
 *   person confirmed them in the extension's own window where a page
 *   started them (ask.ts).
 */

import { isDialable, numberInSelection } from './detect.ts';
import { homePlan, PLANS } from './plans.ts';
import { scriptMatches } from './sites.ts';
import { load, prepareStorage } from './storage.ts';
import { answer, ask, callFromPage, pendingCall, type AskDeps } from './ask.ts';
import { isEmergencyCallNow, refreshEmergencyList, serverCountry } from './emergency.ts';
import { callNumber } from './calling.ts';
import { t } from './texts.ts';
import { showToast } from './toast.ts';

const SCRIPT_ID = 'neopbx-numbers';
const MENU_ID = 'neopbx-call-selection';

void prepareStorage();

/** Registers the content script anew from the settings and the granted sites. */
export async function syncContentScript(): Promise<void> {
	const [s, perms] = await Promise.all([load(), chrome.permissions.getAll()]);
	const plan = scriptMatches(s, perms.origins ?? [], s.server || null);
	const existing = await chrome.scripting.getRegisteredContentScripts({ ids: [SCRIPT_ID] });
	if (existing.length) await chrome.scripting.unregisterContentScripts({ ids: [SCRIPT_ID] });
	if (!plan) return;
	await chrome.scripting.registerContentScripts([
		{
			id: SCRIPT_ID,
			matches: plan.matches,
			excludeMatches: plan.excludeMatches.length ? plan.excludeMatches : undefined,
			js: ['content.js'],
			css: ['content.css'],
			runAt: 'document_idle',
			allFrames: false,
			persistAcrossSessions: true
		}
	]);
}

function createMenu(): void {
	chrome.contextMenus.removeAll(() => {
		chrome.contextMenus.create({ id: MENU_ID, title: t('extension.menu_call'), contexts: ['selection'] });
	});
}

async function toast(tabId: number | undefined, text: string, ok: boolean): Promise<void> {
	if (tabId === undefined || tabId < 0) return;
	try {
		await chrome.scripting.executeScript({ target: { tabId }, func: showToast, args: [text, ok] });
	} catch {
		/* a page the extension may not touch (the browser's own pages) */
	}
}

chrome.runtime.onInstalled.addListener(() => {
	createMenu();
	void syncContentScript();
	void refreshEmergencyList(fetch);
});
chrome.runtime.onStartup.addListener(() => {
	createMenu();
	void syncContentScript();
	void refreshEmergencyList(fetch);
});
chrome.permissions.onAdded.addListener(() => void syncContentScript());
chrome.permissions.onRemoved.addListener(() => void syncContentScript());
chrome.storage.onChanged.addListener((changes, area) => {
	if (area === 'local' && ('mode' in changes || 'blocked' in changes || 'server' in changes))
		void syncContentScript();
	if (area === 'local' && ('server' in changes || 'token' in changes)) void refreshEmergencyList(fetch);
});

const CONFIRM_PAGE = 'confirm.html';

const asking: AskDeps = {
	session: chrome.storage.session,
	open: async (id) => {
		await chrome.windows.create({
			url: chrome.runtime.getURL(`${CONFIRM_PAGE}#${id}`),
			type: 'popup',
			width: 420,
			height: 320,
			focused: true
		});
	},
	call: (number) => callNumber(number, t),
	newId: () => crypto.randomUUID(),
	now: () => Date.now(),
	emergency: (number) => isEmergencyCallNow(number, fetch)
};

/** The origin of the page a message or a menu click came from, "" when it has none. */
function siteOf(url: string | undefined): string {
	try {
		const o = new URL(url ?? '').origin;
		return o === 'null' ? '' : o;
	} catch {
		return '';
	}
}

chrome.contextMenus.onClicked.addListener((info, tab) => {
	if (info.menuItemId !== MENU_ID) return;
	void serverCountry().then(async (country) => {
		const number = numberInSelection(info.selectionText ?? '', homePlan(navigator.languages, country), PLANS);
		if (!number) return toast(tab?.id, t('extension.no_number'), false);
		// The person chose the selection, but an emergency number always asks
		if (await isEmergencyCallNow(number, fetch)) return ask(number, siteOf(tab?.url), tab?.id ?? -1, asking);
		const r = await callNumber(number, t);
		return toast(tab?.id, r.text, r.ok);
	});
});

chrome.runtime.onMessage.addListener((msg: unknown, sender, reply) => {
	if (sender.id !== chrome.runtime.id || typeof msg !== 'object' || msg === null) return false;
	const m = msg as { type?: unknown; number?: unknown; id?: unknown; approve?: unknown };
	const fromConfirm = (sender.url ?? '').startsWith(chrome.runtime.getURL(CONFIRM_PAGE));
	if (m.type === 'neopbx-server-origin' && sender.tab) {
		void chrome.storage.local.get(['server']).then(
			({ server }) => reply(typeof server === 'string' ? siteOf(server) : ''),
			() => reply(null)
		);
		return true;
	}
	if (m.type === 'neopbx-server-country' && sender.tab) {
		void serverCountry().then(reply, () => reply(null));
		return true;
	}
	if (m.type === 'neopbx-call' && sender.tab) {
		if (typeof m.number !== 'string' || !isDialable(m.number, PLANS)) {
			reply({ ok: false, text: t('extension.no_number') });
			return false;
		}
		void callFromPage(m.number, siteOf(sender.url), sender.tab.id ?? -1, asking).then(reply);
		return true;
	}
	if (m.type === 'neopbx-ask' && fromConfirm && typeof m.id === 'string') {
		void pendingCall(m.id, asking).then((p) =>
			reply(p && { number: p.number, site: p.site, emergency: p.emergency })
		);
		return true;
	}
	if (
		m.type === 'neopbx-answer' &&
		fromConfirm &&
		typeof m.id === 'string' &&
		typeof m.approve === 'boolean'
	) {
		void answer(m.id, m.approve, asking).then((r) => {
			if (r?.outcome) void toast(r.pending.tab, r.outcome.text, r.outcome.ok);
			reply(r?.outcome ?? null);
		});
		return true;
	}
	if (m.type === 'neopbx-sync') {
		void syncContentScript().then(() => reply({ ok: true }));
		return true;
	}
	return false;
});
