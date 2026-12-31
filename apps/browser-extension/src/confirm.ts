/** The confirmation window's script (ask.ts, ask-page.ts). */

import { renderAsk, type AskView } from './ask-page.ts';
import type { CallOutcome } from './calling.ts';
import { load } from './storage.ts';
import { LANG, t } from './texts.ts';
import { applyExtensionTheme, deserializeTheme } from './theme.ts';

document.documentElement.lang = LANG;
const id = location.hash.slice(1);

async function start(): Promise<void> {
	const s = await load().catch(() => null);
	if (s) applyExtensionTheme(document, deserializeTheme(s.theme));
	const view = (await chrome.runtime
		.sendMessage({ type: 'neopbx-ask', id })
		.catch(() => null)) as AskView | null;
	renderAsk(document, view, t, (approve) => {
		void chrome.runtime
			.sendMessage({ type: 'neopbx-answer', id, approve })
			.catch(() => null)
			.then((r: CallOutcome | null) => {
				if (!approve || !r) return window.close();
				const result = document.getElementById('result')!;
				result.textContent = r.text;
				result.className = `status ${r.ok ? 'ok' : 'error'}`;
				setTimeout(() => window.close(), r.ok ? 1500 : 4000);
			});
	});
}

void start();
