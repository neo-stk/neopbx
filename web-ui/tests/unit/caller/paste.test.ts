/**
 * Paste on the dial pad (lib/caller/DialPad.svelte): a click reads the
 * clipboard and puts the number on the pad; it never places the call.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import DialPad from '../../../src/lib/caller/DialPad.svelte';
import TopField from '../../../src/lib/caller/TopField.svelte';
import { ui } from '../../../src/lib/caller/ui.svelte.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';

type Strings = Parameters<typeof setStrings>[2];

let clipboard = '';
beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
	ui.number = '';
	ui.choice = [];
	Object.defineProperty(navigator, 'clipboard', {
		configurable: true,
		value: { readText: vi.fn(async () => clipboard) }
	});
});
afterEach(() => {
	vi.restoreAllMocks();
	ui.number = '';
	ui.choice = [];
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

test('Paste with several numbers shows them to pick from, the fax named, and calls none (#1037)', async () => {
	const dial = vi.spyOn(ui, 'dial');
	clipboard = 'Tel 030 23125 417, Fax 030 23125 418';
	render(DialPad, {});
	await fireEvent.click(await screen.findByRole('button', { name: 'Paste' }));
	const phone = await screen.findByRole('button', { name: '030 23125 417' });
	expect(screen.getByRole('button', { name: '030 23125 418 Fax' })).toBeTruthy();
	expect(ui.number).toBe('');
	await waitFor(() => expect(document.activeElement).toBe(phone));
	await fireEvent.click(phone);
	expect(ui.number).toBe('03023125417');
	expect(screen.queryByRole('button', { name: '030 23125 418 Fax' })).toBeNull();
	expect(dial).not.toHaveBeenCalled();
});

test('the field shows the numbers of a pasted text, and Enter calls only the chosen one (#1037)', async () => {
	const dial = vi.spyOn(ui, 'dial').mockResolvedValue(true);
	render(TopField, {});
	const field = screen.getByRole<HTMLInputElement>('combobox');
	field.focus();
	const paste = new Event('paste', { bubbles: true, cancelable: true });
	Object.assign(paste, { clipboardData: { getData: () => 'Tel 030 23125 417\nFax 030 23125 418' } });
	await fireEvent(field, paste);
	expect(paste.defaultPrevented).toBe(true);
	expect(screen.getAllByRole('row')).toHaveLength(2);
	expect(screen.getByRole('gridcell', { name: /030 23125 418\s*Fax/ })).toBeTruthy();
	await fireEvent.keyDown(field, { key: 'Enter' });
	await fireEvent.keyDown(field, { key: 'Enter', ctrlKey: true });
	expect(dial).not.toHaveBeenCalled();
	await fireEvent.keyDown(field, { key: 'ArrowDown' });
	await fireEvent.keyDown(field, { key: 'Enter' });
	expect(ui.number).toBe('03023125417');
	await fireEvent.keyDown(field, { key: 'Enter' });
	expect(dial).toHaveBeenCalledExactlyOnceWith('03023125417');
});
