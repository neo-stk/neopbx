/**
 * Paste on the dial pad (lib/caller/DialPad.svelte): a click reads the
 * clipboard and puts the number on the pad; it never places the call.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import DialPad from '../../../src/lib/caller/DialPad.svelte';
import { ui } from '../../../src/lib/caller/ui.svelte.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';

type Strings = Parameters<typeof setStrings>[2];

let clipboard = '';
beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
	ui.number = '';
	Object.defineProperty(navigator, 'clipboard', {
		configurable: true,
		value: { readText: vi.fn(async () => clipboard) }
	});
});
afterEach(() => {
	vi.restoreAllMocks();
	ui.number = '';
});

test('Paste puts the number from the clipboard on the pad and does not call it', async () => {
	const dial = vi.spyOn(ui, 'dial');
	clipboard = 'tel:+49 (0)30 231 25-000';
	render(DialPad, {});
	await fireEvent.click(await screen.findByRole('button', { name: 'Paste' }));
	await waitFor(() => expect(ui.number).toBe('+493023125000'));
	expect(dial).not.toHaveBeenCalled();
});

test('Paste with text that is no number leaves the pad empty and says so', async () => {
	const dial = vi.spyOn(ui, 'dial');
	clipboard = 'Meeting at 3 with Lea';
	render(DialPad, {});
	await fireEvent.click(await screen.findByRole('button', { name: 'Paste' }));
	await waitFor(() => expect(ui.notice).toBe(en.mobile.dial.paste_not_a_number));
	expect(ui.number).toBe('');
	expect(dial).not.toHaveBeenCalled();
});
