/**
 * Runs in the pages where the person switched numbers on: turns phone
 * numbers in the text into links (detect.ts) and calls through the
 * extension when one is clicked, as it does for tel: links the page has.
 * It sends only the number it parsed; the background asks the person in the
 * extension's own window before the first call to it from this site (ask.ts).
 * It changes nothing else on the page and sends nothing anywhere but to
 * the extension's background.
 */

import { numberInSelection } from './detect.ts';
import { clickedNumber, Linkifier } from './linkify.ts';
import { homePlan, PLANS } from './plans.ts';
import { t } from './texts.ts';
import { showToast } from './toast.ts';

function call(number: string): void {
	chrome.runtime
		.sendMessage({ type: 'neopbx-call', number })
		// null: the extension's window asks the person first
		.then((r: { ok: boolean; text: string } | null | undefined) => r && showToast(r.text, r.ok))
		.catch(() => showToast(t('extension.call_failed'), false));
}

async function start(): Promise<void> {
	// The server's own pages never get links
	const server: unknown = await chrome.runtime
		.sendMessage({ type: 'neopbx-server-origin' })
		.catch(() => null);
	if (typeof server !== 'string' || server === location.origin) return;
	const country: unknown = await chrome.runtime
		.sendMessage({ type: 'neopbx-server-country' })
		.catch(() => null);
	const plan = homePlan(navigator.languages, typeof country === 'string' ? country : null);
	const links = new Linkifier(document, plan, PLANS, t);
	links.scan(document.body);
	document.addEventListener(
		'click',
		(e) => {
			const number = clickedNumber(e, links, (href) => numberInSelection(href, plan, PLANS));
			if (!number) return;
			e.preventDefault();
			call(number);
		},
		true
	);
	let pending: Node[] = [];
	let timer: ReturnType<typeof setTimeout> | null = null;
	new MutationObserver((records) => {
		for (const r of records)
			for (const n of r.addedNodes) if (n.nodeType === 1 || n.nodeType === 3) pending.push(n);
		if (timer) return;
		timer = setTimeout(() => {
			timer = null;
			const batch = pending;
			pending = [];
			for (const n of batch) if (n.isConnected) n.nodeType === 3 ? links.text(n as Text) : links.scan(n);
		}, 300);
	}).observe(document.body, { childList: true, subtree: true });
}

const w = window as unknown as { __neopbxClickToCall?: boolean };
if (!w.__neopbxClickToCall) {
	w.__neopbxClickToCall = true;
	void start();
}
