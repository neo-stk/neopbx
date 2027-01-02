/**
 * Switching a caller Sheet's kind or anchor while it stays open (such as
 * opening the account/status sheet from More, or switching between two
 * popover anchors) must re-measure its position for the new anchor and move
 * focus into the new body instead of losing focus to document.body.
 */
import { cleanup, render, waitFor } from '@testing-library/svelte';
import { flushSync } from 'svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import SheetHost from '../../../src/lib/caller/SheetHost.svelte';
import { ui } from '../../../src/lib/caller/ui.svelte.ts';
import { viewport } from '../../../src/lib/caller/viewport.svelte.ts';

vi.mock('$app/navigation', () => ({ goto: vi.fn() }));
vi.mock('#lib/state/session.svelte.ts', () => ({
	can: () => false,
	session: {
		raw: { user: { display_name: 'Alex Example', username: 'alex' } },
		nav: [],
		appName: 'NeoPBX',
		impersonation: null
	}
}));

type Strings = Parameters<typeof setStrings>[2];

function fakeAnchor(left: number, top: number): HTMLElement {
	const btn = document.createElement('button');
	btn.getBoundingClientRect = () =>
		({
			left,
			top,
			right: left + 40,
			bottom: top + 40,
			width: 40,
			height: 40,
			x: left,
			y: top,
			toJSON: () => ({})
		}) as DOMRect;
	document.body.appendChild(btn);
	return btn;
}

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
	Object.defineProperty(window, 'innerWidth', { value: 1200, configurable: true });
	Object.defineProperty(window, 'innerHeight', { value: 800, configurable: true });
	viewport.layout = 'wide';
	viewport.panes = true;
	ui.closeSheet();
});

afterEach(() => {
	ui.closeSheet();
	cleanup();
	document.body.innerHTML = '';
});

test('switching kind and anchor in SheetHost while open re-measures the popover and focuses the new body', async () => {
	const anchorA = fakeAnchor(100, 80);
	const anchorB = fakeAnchor(600, 200);

	render(SheetHost, { onhelp: vi.fn() });

	flushSync(() => ui.openSheet('more', anchorA));
	const dialog = document.querySelector<HTMLElement>('.np-sheet');
	expect(dialog).not.toBeNull();
	expect(dialog?.style.top).toBe('128px');
	expect(dialog?.contains(document.activeElement)).toBe(true);

	flushSync(() => ui.openSheet('me', anchorB));

	await waitFor(() => {
		expect(dialog?.getAttribute('data-sheet')).toBe('me');
		expect(dialog?.style.top).toBe('248px');
		expect(dialog?.contains(document.activeElement)).toBe(true);
		expect(document.activeElement?.closest('.np-sheet-body')).not.toBeNull();
	});
});
