/**
 * Incoming call alert window: shows the newest ringing call across all
 * configured phone systems, names which system it is on when several exist,
 * and passes Answer or Decline back to the main process.
 */

import { appApi, setUpTexts, type IncomingAlertItem } from './app-api.ts';
import { applyDesktopTheme } from '../theme.ts';

const $ = <E extends HTMLElement>(id: string) => document.getElementById(id) as E;

async function main(): Promise<void> {
	let current: IncomingAlertItem | null = null;
	let queued: IncomingAlertItem[] | null = null;
	let renderCalls: ((calls: IncomingAlertItem[]) => void) | null = null;

	appApi.onRinging((calls) => {
		queued = calls;
		if (renderCalls) renderCalls(calls);
	});

	const tr = await setUpTexts();
	renderCalls = (calls) => {
		current = calls[calls.length - 1] ?? null;
		if (!current) return;
		applyDesktopTheme(document, current.theme ?? null);
		const title = current.multi_system
			? tr('desktop.incoming_on_system', { system: current.system_name })
			: tr('desktop.incoming_title');
		$('what').textContent = title;
		$('who').textContent = current.name || current.number || tr('desktop.incoming_unknown');
		$('number').textContent = current.name ? current.number : '';
		$('second-note').hidden = !current.other_call_active;
		// A colleague's profile picture, fetched by the app with the system's session
		const picture = $<HTMLImageElement>('picture');
		if (current.picture?.startsWith('data:image/')) {
			if (picture.src !== current.picture) picture.src = current.picture;
			picture.hidden = false;
		} else {
			picture.hidden = true;
			picture.removeAttribute('src');
		}
		document.title = title;
		$('answer').focus();
	};
	if (queued) renderCalls(queued);
	$('answer').onclick = () =>
		current &&
		appApi.callAction({ action: 'answer', call_id: current.call_id, system_id: current.system_id });
	$('decline').onclick = () =>
		current &&
		appApi.callAction({ action: 'decline', call_id: current.call_id, system_id: current.system_id });
	document.addEventListener('keydown', (e) => {
		if (e.key === 'Escape' && current) {
			appApi.callAction({ action: 'decline', call_id: current.call_id, system_id: current.system_id });
			return;
		}
		if (e.key === 'Enter' && current) {
			if (e.target instanceof HTMLButtonElement) return;
			appApi.callAction({ action: 'answer', call_id: current.call_id, system_id: current.system_id });
		}
	});
}

void main();
