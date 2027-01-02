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
import { SoftphoneError, type CallSnapshot } from '../../../src/lib/softphone/types.ts';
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
	caller.names = {};
	caller.own = { calls: [], elsewhere: [], lost: [], moves: {}, why: {}, failed: false };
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

test('an unanswered second call behind the active call shows its real state instead of On hold', () => {
	const first = call({ id: 'c1', state: 'active', remote: { number: '202', name: 'Lea Brandt' } });
	const second = call({
		id: 'c2',
		state: 'ringing_out',
		direction: 'outgoing',
		answered_at: null,
		remote: { number: '203', name: 'Mira Novak' }
	});
	phone([first, second]);
	render(CallHost);
	const row = screen.getByRole('group', { name: 'Call with Mira Novak' });
	expect(row).toHaveTextContent(en.softphone.call.ringing_out);
	expect(row).not.toHaveTextContent('On hold');
});

test('Transfer survives swapping back, a 3rd call stays visible, and only calls that are up can be joined', () => {
	caller.profile = { extension: { id: '1', number: '200' }, features: { merge: true } } as never;
	const a = call({ id: 'c1', state: 'active', remote: { number: '202', name: 'Lea Brandt' } });
	const b = call({ id: 'c2', state: 'held', remote: { number: '203', name: 'Mira Novak' } });
	const c = call({ id: 'c3', state: 'held', remote: { number: '204', name: 'Jonas Weber' } });
	ui.consult = { original: 'c1', consult: 'c2' };
	phone([a, b, c]);
	const { unmount } = render(CallHost);
	// Swapped back to original (c1 active, c2 held): Transfer still shows on c2, and c3 is not hidden
	const rowB = screen.getByRole('group', { name: 'Call with Mira Novak' });
	expect(within(rowB).getByRole('button', { name: 'Transfer' })).toBeVisible();
	expect(within(rowB).getByRole('button', { name: 'Join' })).toBeVisible();
	expect(screen.getByRole('group', { name: 'Call with Jonas Weber' })).toBeVisible();
	unmount();
	ui.consult = null;

	// The person joins their own emergency call with another one (docs/transfers.md), as the server does
	const emg = call({ id: 'ce', state: 'active', direction: 'outgoing', remote: { number: '112', name: '' } });
	const ringingOut = call({
		id: 'cr',
		state: 'ringing_out',
		direction: 'outgoing',
		answered_at: null,
		remote: { number: '205', name: 'Ben Kohl' }
	});
	const { actions } = phone([emg, b]);
	Object.assign(actions, { emergencyNumberOf: (n: string) => (n === '112' ? '112' : null) });
	const u2 = render(CallHost);
	expect(
		within(screen.getByRole('group', { name: 'Call with Mira Novak' })).getByRole('button', { name: 'Join' })
	).toBeVisible();
	u2.unmount();

	phone([a, ringingOut]);
	render(CallHost);
	expect(
		within(screen.getByRole('group', { name: 'Call with Ben Kohl' })).queryByRole('button', { name: 'Join' })
	).toBeNull();
});

test('Add to contacts on a moved call uses the far party number instead of own extension', async () => {
	caller.profile = { extension: { id: '1', number: '200' }, features: {} } as never;
	caller.names = {
		'+493023125888': {
			number: '+493023125888',
			source: '',
			name: '',
			company: '',
			kind: '',
			entry_id: null,
			extension_id: null,
			contact: null
		}
	};
	caller.own = {
		calls: [
			{
				id: 'oc1',
				device_id: 'd1',
				state: 'talking',
				remote: { number: '+493023125888', extension: '', name: '+493023125888' },
				move: { to_device_id: 'd1', from_device_id: 'd2', state: 'moved' }
			}
		],
		elsewhere: [],
		moves: {},
		failed: false
	} as never;
	phone([call({ id: 'c1', state: 'active', remote: { number: '200', name: '200' } })]);
	ui.large = true;
	render(CallHost);
	await fireEvent.click(screen.getByRole('button', { name: en.caller.recent.add_contact }));
	expect(ui.selected).toMatchObject({
		kind: 'party',
		editing: true,
		party: { number: '+493023125888', name: '' }
	});
});

test('a call of the page before this one is first, with one button back to it', async () => {
	phone([call({})]);
	const backTo = vi.spyOn(caller, 'backTo').mockRejectedValueOnce(new Error('no'));
	caller.own = {
		calls: [],
		elsewhere: [],
		lost: [{ id: 'e1', emergency: true, remote: { extension: '', number: '112', name: '' } }],
		moves: {},
		why: {},
		failed: false
	} as unknown as typeof caller.own;
	const { container } = render(CallHost);
	const row = screen.getByRole('group', { name: en.caller.lost.label });
	expect(container.querySelector('.np-calls')?.firstElementChild).toBe(row);
	expect(within(row).getByText(en.caller.lost.emergency)).toBeVisible();
	await fireEvent.click(within(row).getByRole('button', { name: en.caller.lost.back }));
	expect(backTo).toHaveBeenCalledWith('e1');
	expect(await within(row).findByText(en.caller.lost.failed)).toBeVisible();
	backTo.mockRestore();
});

test('a call that did not come back says why', async () => {
	phone([]);
	caller.own = {
		calls: [],
		elsewhere: [],
		lost: ['c1', 'c2'].map((id) => ({
			id,
			emergency: false,
			remote: { extension: '202', number: '202', name: 'Ben' }
		})),
		moves: { c1: { state: 'failed' }, c2: { state: 'failed' } },
		why: { c1: new SoftphoneError('microphone_denied') },
		failed: false
	} as unknown as typeof caller.own;
	render(CallHost);
	const rows = screen.getAllByRole('group', { name: en.caller.lost.label });
	expect(within(rows[0]!).getByText(en.softphone.error.microphone_denied)).toBeVisible();
	expect(within(rows[1]!).getByText(en.caller.lost.failed)).toBeVisible();
});
