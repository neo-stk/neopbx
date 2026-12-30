/**
 * Another call beside an emergency call: the question, whose default is to
 * stay. When it is asked is in the softphone's tests.
 */
import { cleanup, fireEvent, render, screen, within } from '@testing-library/svelte';
import { flushSync } from 'svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import CallHost from '../../../src/lib/caller/CallHost.svelte';
import EmergencyOnly from '../../../src/lib/caller/EmergencyOnly.svelte';
import MiniHost from '../../../src/lib/caller/MiniHost.svelte';
import { mini } from '../../../src/lib/caller/mini.svelte.ts';
import { ui } from '../../../src/lib/caller/ui.svelte.ts';
import { viewport } from '../../../src/lib/caller/viewport.svelte.ts';
import type { SoftphoneState } from '../../../src/lib/softphone/softphone.svelte.ts';
import type { Snapshot } from '../../../src/lib/softphone/types.ts';
import { caller } from '../../../src/lib/webcaller/caller.svelte.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';

vi.mock('$app/navigation', () => ({ goto: vi.fn() }));
vi.mock('$app/state', () => ({ page: { url: new URL('http://pbx.example/phone/recent') } }));

const text = en.caller.emergency_other;
const hangup = vi.fn();
const call = (id: string, number: string, state: string) => ({
	id,
	state,
	direction: number === '112' ? 'outgoing' : 'incoming',
	remote: { number, name: '' },
	answered_at: state === 'active' ? Date.now() - 5000 : null,
	muted: false,
	quality: null
});
const calls = (...list: ReturnType<typeof call>[]) =>
	({ calls: list, notice: null, emergency_notice: null }) as unknown as Snapshot;

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Parameters<typeof setStrings>[2]);
	viewport.layout = 'wide';
	hangup.mockClear();
	const both = [call('a', '112', 'active'), call('b', '+493023125417', 'ringing_in')];
	caller.phone = {
		snapshot: { registration: 'registered', device_id: 'd1', muted: false, calls: both },
		currentCall: both[0],
		phone: { hangup, videoOf: () => null, emergencyNumberOf: (n: string) => (n === '112' ? n : null) }
	} as unknown as SoftphoneState;
});
afterEach(() => {
	cleanup();
	mini.dialer = false;
	caller.phone = null;
});

/** Asks beside the emergency call a, and gives the answer once there is one */
function ask(other: string | null = 'b', emergencyNumber = false) {
	const answer = ui.askBeside('a', other, emergencyNumber);
	flushSync();
	return answer;
}
/** The emergency call in the bar, and the other call in this state under it */
function beside(emergency: string, other: string, muted = false) {
	const both = [call('a', '112', emergency), { ...call('b', '+493023125417', other), muted }];
	const toggled = { hold: vi.fn(), resume: vi.fn(), setMuted: vi.fn() };
	caller.phone = {
		snapshot: { registration: 'registered', device_id: 'd1', muted: false, calls: both },
		currentCall: both[0],
		phone: {
			hangup,
			...toggled,
			videoOf: () => null,
			emergencyNumberOf: (n: string) => (n === '112' ? n : null)
		}
	} as unknown as SoftphoneState;
	render(CallHost);
	const row = screen.getByRole('group', { name: /^Call with \+49/ });
	return {
		toggled,
		row,
		names: within(row)
			.getAllByRole('button')
			.map((b) => b.querySelector(':scope > span:last-child')!.textContent)
	};
}
const question = () => screen.queryByRole('alertdialog', { name: 'Emergency call' });

test('focus is on staying, Escape stays, and only the other button takes the call', async () => {
	render(CallHost);
	const stays = ask();
	expect(question()).toHaveAccessibleDescription(text.text);
	expect(document.activeElement).toBe(screen.getByRole('button', { name: text.stay }));
	await fireEvent.click(document.activeElement!);
	expect(await stays).toBe('stay');
	expect(question()).toBeNull();
	const page = vi.fn((e: KeyboardEvent) => e.defaultPrevented);
	window.addEventListener('keydown', page);
	const escaped = ask();
	await fireEvent.keyDown(document.body, { key: 'Escape' });
	window.removeEventListener('keydown', page);
	expect(await escaped).toBe('stay');
	// The page's own Escape would decline the call that rings
	expect(page).toHaveReturnedWith(true);
	const goes = ask();
	await fireEvent.click(screen.getByRole('button', { name: text.take }));
	expect(await goes).toBe('take');
});

test('it covers nothing: the emergency call can be hung up while it is open', async () => {
	render(CallHost);
	const answer = ask();
	const button = screen.getByRole('button', { name: 'Hang up' });
	expect(button.closest('[inert]')).toBeNull();
	expect(document.querySelector('[aria-modal]')).toBeNull();
	await fireEvent.click(button);
	expect(hangup).toHaveBeenCalledWith('a');
	ui.follow(calls(call('b', '+493023125417', 'ringing_in')));
	expect(await answer).toBe('over');
	flushSync();
	expect(question()).toBeNull();
});

test.each([false, true])('in the mini window too, also as the pop-out phone (%s)', async (dialer) => {
	mini.dialer = dialer;
	render(MiniHost, { win: window });
	const answer = ask();
	expect(question()).toBeVisible();
	const group = screen.getByRole('group', { name: 'Call with 112' });
	await fireEvent.click(within(group).getByRole('button', { name: 'Hang up' }));
	expect(hangup).toHaveBeenCalledWith('a');
	expect(question()).toBeVisible();
	await fireEvent.click(screen.getByRole('button', { name: text.take }));
	expect(await answer).toBe('take');
	flushSync();
	expect(within(group).getByRole('button', { name: 'Mute' })).toBeVisible();
});

test('Mute and Hang up rest for a moment when the server puts an emergency call in the place of another one', async () => {
	let now = performance.now() - 60_000;
	const clock = vi.spyOn(performance, 'now').mockImplementation(() => now);
	const { toggled, row } = beside('active', 'active');
	const both = caller.phone!.snapshot.calls;
	const at = (current: string, emergency: boolean) =>
		({
			...calls(),
			calls: [
				{ ...both[0]!, emergency },
				{ ...both[1]!, emergency: false }
			],
			current
		}) as Snapshot;
	ui.follow(at('b', false));
	ui.follow(at('a', true));
	const bar = screen.getByRole('region', { name: 'Call with 112' });
	const press = (where: HTMLElement, name: string) =>
		fireEvent.click(within(where).getByRole('button', { name }));
	await press(bar, 'Hang up');
	await press(bar, 'Mute');
	expect([hangup.mock.calls, toggled.setMuted.mock.calls]).toEqual([[], []]);
	// The other call's own buttons were meant
	await press(row, 'Mute');
	expect(toggled.setMuted).toHaveBeenCalledWith(true, 'b');
	now += 500;
	await press(bar, 'Hang up');
	expect(hangup).toHaveBeenCalledWith('a');
	// Another one that took it once the call before was over does so at once
	hangup.mockClear();
	ui.follow(at('b', false));
	const after = at('a', true);
	after.calls[1]!.state = 'ended';
	ui.follow(after);
	await press(bar, 'Hang up');
	expect(hangup).toHaveBeenCalledWith('a');
	// One the person dials themselves takes the place at once
	hangup.mockClear();
	ui.follow({ ...at('b', false), calls: [both[1]!] } as Snapshot);
	ui.follow(at('a', true));
	await press(bar, 'Hang up');
	expect(hangup).toHaveBeenCalledWith('a');
	clock.mockRestore();
});

test('an open sheet closes for it, and Answer beside an emergency call holds nothing', async () => {
	render(CallHost);
	expect(screen.getByRole('button', { name: 'Answer' })).toBeVisible();
	expect(screen.queryByRole('button', { name: 'Hold and answer' })).toBeNull();
	ui.openSheet('keypad', null);
	const answer = ask();
	expect(ui.sheet).toBeNull();
	ui.question!.answer('stay');
	await answer;
});

test('it goes when the other call is over, and stays while both are up', async () => {
	render(CallHost);
	const asked = ask();
	ui.follow(calls(call('a', '112', 'active'), call('b', '+493023125417', 'ringing_in')));
	flushSync();
	expect(question()).toBeVisible();
	ui.follow(calls(call('a', '112', 'active')));
	expect(await asked).toBe('stay');
});

test('a newer question takes the place, but an emergency number gives way only to another one', async () => {
	render(CallHost);
	const first = ask();
	const number = ask(null, true);
	expect(await first).toBe('stay');
	expect(await ask('b')).toBe('stay');
	expect(question()).toBeVisible();
	await fireEvent.click(screen.getByRole('button', { name: text.take }));
	expect(await number).toBe('take');
});

test('when its screen goes away nobody waits for the answer, and the next one is asked again', async () => {
	const { unmount } = render(CallHost);
	const asked = ask(null, true);
	unmount();
	expect(await asked).toBe('stay');
	render(CallHost);
	const next = ask();
	expect(question()).toBeVisible();
	await fireEvent.click(screen.getByRole('button', { name: text.take }));
	expect(await next).toBe('take');
});

test('after the yes the emergency call stays in the bar, and the other one has its own Mute, Hold and Hang up', async () => {
	const { row, toggled, names } = beside('active', 'active', true);
	expect(names).toEqual(['Mute', 'Hold', 'Hang up']);
	const mute = within(row).getByRole('button', { name: 'Mute' });
	expect(mute).toHaveAttribute('aria-pressed', 'true');
	await fireEvent.click(mute);
	expect(toggled.setMuted).toHaveBeenCalledWith(false, 'b');
	await fireEvent.click(within(row).getByRole('button', { name: 'Hold' }));
	expect(toggled.hold).toHaveBeenCalledWith('b');
	await fireEvent.click(within(row).getByRole('button', { name: 'Hang up' }));
	expect(hangup).toHaveBeenCalledWith('b');
	const bar = screen.getByRole('region', { name: 'Call with 112' });
	const own = within(bar).getByRole('button', { name: 'Mute' });
	expect(own).toHaveAttribute('aria-pressed', 'false');
	await fireEvent.click(own);
	expect(toggled.setMuted).toHaveBeenLastCalledWith(true, 'a');
	await fireEvent.click(within(bar).getByRole('button', { name: 'Hang up' }));
	expect(hangup).toHaveBeenLastCalledWith('a');
});

test('on hold the other call has Resume, one that still rings only Hang up, and Swap comes with the emergency call on hold', async () => {
	const held = beside('active', 'held');
	expect(held.names).toEqual(['Resume', 'Hang up']);
	await fireEvent.click(within(held.row).getByRole('button', { name: 'Resume' }));
	expect(held.toggled.resume).toHaveBeenCalledWith('b');
	cleanup();
	expect(beside('active', 'ringing_out').names).toEqual(['Hang up']);
	cleanup();
	expect(beside('held', 'held').names).toEqual(['Swap']);
});

test.each(['in the call bar', 'on the screen of a signed-out page'])(
	'a question about a call on another phone system shows %s, and says so',
	async (where) => {
		const shown = vi.fn();
		render(where === 'in the call bar' ? CallHost : EmergencyOnly);
		const asked = ui.askBesideElsewhere('a', shown)!;
		expect(shown).not.toHaveBeenCalled();
		flushSync();
		expect(question()).toHaveAccessibleDescription(text.text);
		expect(shown).toHaveBeenCalledOnce();
		expect(screen.getByRole('button', { name: 'Hang up' }).closest('[inert]')).toBeNull();
		await fireEvent.click(screen.getByRole('button', { name: text.take }));
		expect(await asked.answer).toBe('take');

		const again = ui.askBesideElsewhere('a', shown)!;
		again.close();
		expect(await again.answer).toBe('stay');
		flushSync();
		expect(question()).toBeNull();
	}
);

test('without a screen it is shown by nobody, and an open one about an emergency number stays', async () => {
	const shown = vi.fn();
	const asked = ui.askBesideElsewhere('a', shown)!;
	flushSync();
	expect(shown).not.toHaveBeenCalled();
	asked.close();
	const number = ask(null, true);
	expect(ui.askBesideElsewhere('a', shown)).toBeNull();
	ui.question!.answer('take');
	expect(await number).toBe('take');
});
