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
	caller.profile = null;
	caller.own = { calls: [], elsewhere: [], lost: [], moves: {}, why: {}, failed: false };
	caller.conferences = {};
	mini.dialer = false;
	ui.notice = '';
	ui.micPrompt = false;
	vi.restoreAllMocks();
});

test('as the pop-out phone it shows the dial pad with no call, stays open and dials through the main window', async () => {
	mini.dialer = true;
	const hide = vi.spyOn(mini, 'hide');
	const dial = vi.spyOn(ui, 'dial').mockResolvedValue(true);
	render(MiniHost, { win: window });
	const keys = screen.getByRole('group', { name: 'Keys' });
	for (const k of ['2', '0', '2']) await fireEvent.click(within(keys).getByRole('button', { name: k }));
	await fireEvent.click(screen.getByRole('button', { name: 'Call 202' }));
	expect(dial).toHaveBeenCalledWith('202');
	expect(hide).not.toHaveBeenCalled();
});

test('Enter presses the delete key Tab reached, and calls after a click on it', async () => {
	mini.dialer = true;
	const dial = vi.spyOn(ui, 'dial').mockResolvedValue(true);
	render(MiniHost, { win: window });
	for (const key of ['2', '0', '2', '2']) await fireEvent.keyDown(document.body, { key });
	const erase = screen.getByRole('button', { name: 'Delete the last character' });
	await fireEvent.keyDown(document.body, { key: 'Tab' });
	erase.focus();
	// Not prevented: the browser clicks the button
	expect(await fireEvent.keyDown(erase, { key: 'Enter' })).toBe(true);
	expect(dial).not.toHaveBeenCalled();
	await fireEvent.pointerDown(erase);
	await fireEvent.click(erase);
	expect(await fireEvent.keyDown(erase, { key: 'Enter' })).toBe(false);
	expect(dial).toHaveBeenCalledExactlyOnceWith('202');
});

test('a number typed after the delete key was used from the keyboard is called with Enter', async () => {
	mini.dialer = true;
	const dial = vi.spyOn(ui, 'dial').mockResolvedValue(true);
	render(MiniHost, { win: window });
	await fireEvent.keyDown(document.body, { key: '5' });
	const erase = screen.getByRole('button', { name: 'Delete the last character' });
	await fireEvent.keyDown(document.body, { key: 'Tab' });
	erase.focus();
	expect(await fireEvent.keyDown(erase, { key: 'Enter' })).toBe(true);
	await fireEvent.click(erase);
	for (const key of ['1', '1', '2']) await fireEvent.keyDown(document.body, { key });
	const again = screen.getByRole('button', { name: 'Delete the last character' });
	again.focus();
	expect(await fireEvent.keyDown(again, { key: 'Enter' })).toBe(false);
	expect(dial).toHaveBeenCalledExactlyOnceWith('112');
});

test('Enter on Decline does not answer the ringing call; Enter elsewhere does', async () => {
	caller.phone = {
		snapshot: {
			registration: 'registered',
			muted: false,
			calls: [{ id: 'r1', state: 'ringing_in', remote: { number: '201', name: 'Lea Brandt' } }]
		},
		currentCall: null
	} as unknown as SoftphoneState;
	const answer = vi.spyOn(ui, 'answer').mockResolvedValue(undefined);
	render(MiniHost, { win: window });
	const decline = screen.getByRole('button', { name: 'Decline' });
	expect(await fireEvent.keyDown(decline, { key: 'Enter' })).toBe(true);
	expect(answer).not.toHaveBeenCalled();
	await fireEvent.keyDown(document.body, { key: 'Enter' });
	expect(answer).toHaveBeenCalledOnce();
});

test('with a call only, the mini window closes once no call is left', () => {
	mini.dialer = false;
	const hide = vi.spyOn(mini, 'hide');
	render(MiniHost, { win: window });
	expect(screen.queryByRole('group', { name: 'Keys' })).toBeNull();
	expect(hide).toHaveBeenCalled();
});

test('pop-out dialer shows dial and microphone errors instead of failing silently', async () => {
	mini.dialer = true;
	caller.phone = {
		snapshot: { registration: 'registered', calls: [], muted: false, microphone: 'denied' },
		currentCall: null
	} as unknown as SoftphoneState;
	vi.spyOn(ui, 'dial').mockImplementation(async () => {
		ui.micPrompt = true;
		return false;
	});
	render(MiniHost, { win: window });
	for (const key of ['2', '0', '2']) await fireEvent.keyDown(document.body, { key });
	await fireEvent.click(screen.getByRole('button', { name: 'Call 202' }));
	expect(screen.getByText(en.softphone.error.microphone_denied)).toBeVisible();
});

test('mini window names moved and conference calls by their far parties and disables Hold while ringing out', () => {
	caller.profile = { extension: { id: '1', number: '200' }, features: {} } as never;
	caller.own = {
		calls: [
			{
				id: 'oc1',
				device_id: 'd1',
				state: 'talking',
				remote: { number: '+493023125777', extension: '', name: 'Anna Becker' },
				move: { to_device_id: 'd1', from_device_id: 'd2', state: 'moved' }
			}
		],
		elsewhere: [],
		moves: {},
		failed: false
	} as never;
	caller.phone = {
		snapshot: {
			registration: 'registered',
			device_id: 'd1',
			muted: false,
			calls: [
				{
					id: 'c1',
					state: 'ringing_out',
					direction: 'outgoing',
					remote: { number: '200', name: '200' },
					answered_at: null,
					quality: null
				}
			]
		},
		currentCall: null
	} as unknown as SoftphoneState;
	const { unmount } = render(MiniHost, { win: window });
	expect(screen.getByText('Anna Becker')).toBeVisible();
	expect(screen.getByRole('button', { name: en.caller.call.hold })).toBeDisabled();
	unmount();

	caller.conferences = {
		c2: {
			engineId: 'e2',
			parties: [
				{ number: '201', name: 'Anna Becker' },
				{ number: '202', name: 'Ben Kohl' }
			]
		}
	};
	caller.phone = {
		snapshot: {
			registration: 'registered',
			device_id: 'd1',
			muted: false,
			calls: [
				{
					id: 'c2',
					state: 'active',
					direction: 'outgoing',
					remote: { number: '201', name: 'Anna Becker' },
					answered_at: Date.now() - 1000,
					quality: null
				}
			]
		},
		currentCall: null
	} as unknown as SoftphoneState;
	render(MiniHost, { win: window });
	expect(screen.getByText('Anna Becker and Ben Kohl')).toBeVisible();
});
