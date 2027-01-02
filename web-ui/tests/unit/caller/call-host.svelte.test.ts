/**
 * The calls of the caller as the layout shows them: the running one as its
 * bar, a call that rings large, or as a row while the person types, so that
 * nothing covers what they write, and the calls on other devices with Take
 * it here.
 */
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { flushSync } from 'svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import CallHost from '../../../src/lib/caller/CallHost.svelte';
import { callerFax } from '../../../src/lib/caller/fax.svelte.ts';
import { ui } from '../../../src/lib/caller/ui.svelte.ts';
import { viewport } from '../../../src/lib/caller/viewport.svelte.ts';
import type { SoftphoneState } from '../../../src/lib/softphone/softphone.svelte.ts';
import type { CallSnapshot } from '../../../src/lib/softphone/types.ts';
import { caller } from '../../../src/lib/webcaller/caller.svelte.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';

vi.mock('$app/navigation', () => ({ goto: vi.fn() }));
vi.mock('$app/state', () => ({ page: { url: new URL('http://pbx.example/phone/recent') } }));

const call = (over: Partial<CallSnapshot>): CallSnapshot =>
	({
		id: 'c1',
		state: 'active',
		direction: 'incoming',
		remote: { number: '+493023125417', name: 'Nordlicht' },
		answered_at: Date.now() - 5000,
		quality: null,
		microphone_off: false,
		microphone_missing: false,
		camera: false,
		far_video: false,
		...over
	}) as unknown as CallSnapshot;

function phone(calls: CallSnapshot[]) {
	const state = $state({
		snapshot: {
			registration: 'registered',
			device_id: 'd1',
			muted: false,
			calls
		} as unknown as SoftphoneState['snapshot']
	});
	const actions = { answer: vi.fn(async () => undefined), hangup: vi.fn(), videoOf: () => null };
	caller.phone = {
		get snapshot() {
			return state.snapshot;
		},
		get currentCall() {
			return state.snapshot.calls.find((c) => c.state !== 'ringing_in') ?? null;
		},
		phone: actions
	} as unknown as SoftphoneState;
	return { state, actions };
}

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Parameters<typeof setStrings>[2]);
	viewport.layout = 'wide';
	ui.large = ui.quietRing = false;
	ui.takeErrors = {};
});
afterEach(() => {
	cleanup();
	caller.phone = null;
	caller.profile = null;
	caller.own = { calls: [], elsewhere: [], moves: {}, failed: false };
});

test('a running call is a bar; large it has every action and can be made small again', async () => {
	phone([call({})]);
	render(CallHost);
	const bar = screen.getByRole('region', { name: 'Call with Nordlicht' });
	expect(within(bar).queryByRole('button', { name: 'Add person' })).toBeNull();
	await fireEvent.click(within(bar).getByRole('button', { name: 'Show the call large' }));
	expect(screen.getByRole('button', { name: 'Add person' })).toBeVisible();
	await fireEvent.click(screen.getByRole('button', { name: 'Make the call small' }));
	expect(screen.queryByRole('button', { name: 'Add person' })).toBeNull();
});

test('on a phone the call covers the screen from the start', () => {
	viewport.layout = 'phone';
	phone([call({})]);
	render(CallHost);
	flushSync();
	expect(ui.large).toBe(true);
	expect(screen.getByRole('button', { name: 'Add person' })).toBeVisible();
});

test('a call that rings is large with the focus on Answer, and a row while the person types', async () => {
	const rings = call({ state: 'ringing_in', answered_at: null });
	const { actions } = phone([rings]);
	const { unmount } = render(CallHost);
	expect(screen.getByRole('button', { name: 'Answer' })).toHaveFocus();
	unmount();

	const field = document.createElement('textarea');
	document.body.append(field);
	field.focus();
	ui.quietRing = true;
	render(CallHost);
	expect(field).toHaveFocus();
	const row = screen.getByRole('group', { name: 'Incoming call from Nordlicht' });
	await fireEvent.click(within(row).getByRole('button', { name: 'Answer' }));
	expect(actions.answer).toHaveBeenCalledWith('c1');
	field.remove();
});

test('a call that rings during another is a row with Hold and answer', async () => {
	const second = call({ id: 'c2', state: 'ringing_in', remote: { number: '202', name: 'Lea Brandt' } });
	const { actions } = phone([call({}), second]);
	render(CallHost);
	const row = screen.getByRole('group', { name: 'Second call' });
	expect(row).toHaveTextContent('Lea Brandt');
	expect(row).toHaveTextContent('Incoming');
	await fireEvent.click(within(row).getByRole('button', { name: 'Hold and answer' }));
	expect(actions.answer).toHaveBeenCalledWith('c2');
	await fireEvent.click(within(row).getByRole('button', { name: 'Decline' }));
	expect(actions.hangup).toHaveBeenCalledWith('c2');
});

test('an emergency call nobody hears opens large, with the button that turns the microphone on', () => {
	phone([call({ microphone_off: true, microphone_missing: true })]);
	render(CallHost);
	flushSync();
	expect(screen.getByRole('button', { name: 'Turn on microphone' })).toBeVisible();
	expect(screen.getByText(en.caller.call.mic_off)).toBeVisible();
	// Small again, by the button or a click in the menu, it still says so and still offers it
	ui.large = false;
	flushSync();
	const bar = screen.getByRole('region', { name: 'Call with Nordlicht' });
	expect(within(bar).getByText(en.caller.call.mic_off)).toBeVisible();
	expect(within(bar).getByRole('button', { name: 'Turn on microphone' })).toBeVisible();
});

test('the name leads to the page of the other side; an emergency call has no page and no Transfer', async () => {
	phone([call({})]);
	const { unmount } = render(CallHost);
	const bar = screen.getByRole('region', { name: 'Call with Nordlicht' });
	await fireEvent.click(within(bar).getByRole('button', { name: /^Nordlicht/ }));
	expect(ui.selected).toMatchObject({ kind: 'party', party: { number: '+493023125417' } });
	expect(within(bar).getByRole('button', { name: 'Transfer' })).toBeVisible();
	unmount();
	ui.selected = null;
	const { actions } = phone([call({ direction: 'outgoing', remote: { number: '112', name: '' } })]);
	Object.assign(actions, { emergencyNumberOf: (n: string) => (n === '112' ? '112' : null) });
	render(CallHost);
	expect(screen.queryByRole('button', { name: 'Transfer' })).toBeNull();
	await fireEvent.click(screen.getByRole('button', { name: /^112/ }));
	expect(ui.large).toBe(true);
	expect(ui.selected).toBeNull();
	expect(screen.queryByRole('button', { name: 'Transfer' })).toBeNull();
});

test('an emergency call is not offered as a fax', () => {
	const from = (number: string) => {
		caller.own = {
			calls: [{ id: 'o1', device_id: 'd1', state: 'talking', remote: { number, extension: '', name: '' } }],
			elsewhere: []
		} as never;
		const { actions } = phone([call({ direction: 'outgoing', remote: { number, name: '' } })]);
		Object.assign(actions, { emergencyNumberOf: (n: string) => (n === '112' ? '112' : null) });
	};
	ui.large = true;
	const own = vi.spyOn(callerFax, 'hasOwnBox', 'get').mockReturnValue(true);
	from('+493023125417');
	const { unmount } = render(CallHost);
	expect(screen.getByRole('button', { name: 'Take as fax' })).toBeVisible();
	unmount();
	from('112');
	render(CallHost);
	expect(screen.getByRole('button', { name: 'Hang up' })).toBeVisible();
	expect(screen.queryByRole('button', { name: 'Take as fax' })).toBeNull();
	own.mockRestore();
});

test('a call on another device can be taken here, and says why when that failed', async () => {
	phone([]);
	caller.profile = { extension: { id: '1', number: '200' }, features: { move: true } } as never;
	const elsewhere = {
		id: 'e1',
		device_id: 'd2',
		device_name: 'Desk phone',
		remote: { number: '202', name: 'Ben' }
	};
	caller.own = { calls: [], elsewhere: [elsewhere], moves: {}, failed: false } as never;
	const take = vi.spyOn(caller, 'takeHere').mockRejectedValue(new Error('no'));
	render(CallHost);
	const row = screen.getByRole('group', { name: 'In a call on your Desk phone' });
	expect(row).toHaveTextContent('Ben');
	await fireEvent.click(within(row).getByRole('button', { name: 'Take it here' }));
	expect(take).toHaveBeenCalledWith('e1');
	await waitFor(() =>
		expect(within(row).getByRole('status')).toHaveTextContent(
			'The call could not be taken. It stays on Desk phone.'
		)
	);
	take.mockRestore();
});
