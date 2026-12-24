/**
 * Copied steps: kept for this browser (so they paste into another flow
 * and survive a reload) and written to the system clipboard as JSON (so
 * they paste into a flow of another server too). Pasting with Ctrl+V reads
 * the paste event's text first, then this copy.
 */

import { copyText } from '#lib/ui/clipboard.svelte.ts';
import { parseFragment, type Fragment } from './edits.ts';

const KEY = 'neopbx.callflows.steps';

function read(): Fragment | null {
	try {
		const raw = localStorage.getItem(KEY);
		return raw ? parseFragment(raw) : null;
	} catch {
		return null;
	}
}

class StepClipboard {
	fragment = $state.raw<Fragment | null>(read());

	async put(f: Fragment): Promise<void> {
		this.fragment = f;
		const text = JSON.stringify(f);
		try {
			localStorage.setItem(KEY, text);
		} catch {
			// The copy stays in memory for this page
		}
		// Without HTTPS the browser copies from a field of its own, which takes the keyboard
		const at = document.activeElement;
		await copyText(text);
		if (at instanceof HTMLElement && document.activeElement !== at) at.focus({ preventScroll: true });
	}

	/** The steps in a paste event's text, or the kept copy */
	take(text: string | undefined): Fragment | null {
		return (text ? parseFragment(text) : null) ?? this.fragment;
	}
}

export const stepClipboard = new StepClipboard();
