/**
 * The pop-out phone (#402): opened as a dialer the mini window shows a
 * small dial pad while no call is up and stays open; it dials through the
 * main window's softphone. Opened with a call it closes when the call is
 * over, as before.
 */
import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import MiniHost from '../../../src/lib/caller/MiniHost.svelte';
import { mini } from '../../../src/lib/caller/mini.svelte.ts';
import { ui } from '../../../src/lib/caller/ui.svelte.ts';
import { caller } from '../../../src/lib/webcaller/caller.svelte.ts';
import type { SoftphoneState } from '../../../src/lib/softphone/softphone.svelte.ts';

type Strings = Parameters<typeof setStrings>[2];

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
	caller.phone = {
		snapshot: { registration: 'registered', calls: [], muted: false },
		currentCall: null
	} as unknown as SoftphoneState;
});

afterEach(() => {
	caller.phone = null;
	mini.dialer = false;
	vi.restoreAllMocks();
});

test('as the pop-out phone it shows the dial pad with no call, stays open and dials through the main window', async () => {
	mini.dialer = true;
	const hide = vi.spyOn(mini, 'hide');
	const dial = vi.spyOn(ui, 'dial').mockResolvedValue(true);
	render(MiniHost, { win: window });
	const keys = screen.getByRole('group', { name: 'Keys' });
	for (const k of ['2', '0', '2'])
		await fireEvent.click(within(keys).getByRole('button', { name: k }));
	await fireEvent.click(screen.getByRole('button', { name: 'Call 202' }));
	expect(dial).toHaveBeenCalledWith('202');
	expect(hide).not.toHaveBeenCalled();
});

test('with a call only, the mini window closes once no call is left', () => {
	mini.dialer = false;
	const hide = vi.spyOn(mini, 'hide');
	render(MiniHost, { win: window });
	expect(screen.queryByRole('group', { name: 'Keys' })).toBeNull();
	expect(hide).toHaveBeenCalled();
});
