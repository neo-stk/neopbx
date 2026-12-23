/**
 * The caller's components with the real English strings: the on-states of
 * the controls, the keys, the typed number's size steps, the one sheet as a
 * bottom sheet and as a popover, the call screen in each state, the
 * incoming call, the mini window, and the parts other parts connect
 * (several devices, call quality).
 */
import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { createRawSnippet } from 'svelte';
import { beforeEach, describe, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import CallPanel from '../../../src/lib/caller/CallPanel.svelte';
import Chips from '../../../src/lib/caller/Chips.svelte';
import Control from '../../../src/lib/caller/Control.svelte';
import DeskCallStrip from '../../../src/lib/caller/DeskCallStrip.svelte';
import IncomingPanel from '../../../src/lib/caller/IncomingPanel.svelte';
import Keypad from '../../../src/lib/caller/Keypad.svelte';
import LineRow from '../../../src/lib/caller/LineRow.svelte';
import MiniCall from '../../../src/lib/caller/MiniCall.svelte';
import MoveCallSheet from '../../../src/lib/caller/MoveCallSheet.svelte';
import QualityBars from '../../../src/lib/caller/QualityBars.svelte';
import RecentList from '../../../src/lib/caller/RecentList.svelte';
import Sheet from '../../../src/lib/caller/Sheet.svelte';
import TeamList from '../../../src/lib/caller/TeamList.svelte';
import TypedNumber from '../../../src/lib/caller/TypedNumber.svelte';
import { recent } from '../../../src/lib/caller/recent.svelte.ts';
import type { CallFeatures, CallView } from '../../../src/lib/caller/types.ts';
import { ui } from '../../../src/lib/caller/ui.svelte.ts';
import { viewport } from '../../../src/lib/caller/viewport.svelte.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import { caller } from '../../../src/lib/webcaller/caller.svelte.ts';

type Strings = Parameters<typeof setStrings>[2];

beforeEach(() => setStrings('en', 'ltr', en as unknown as Strings));

const base: CallView = {
	id: 'c1',
	name: 'Nordlicht Bäckerei',
	meta: '+49 30 23125 417',
	seconds: 97,
	stateWord: '',
	held: false,
	heldSeconds: null,
	muted: false,
	reconnectingSeconds: null,
	quality: 'good',
	weakText: '',
	recordingSeconds: null,
	talking: true,
	movedTo: null
};
const features: CallFeatures = {
	record: true,
	join: true,
	move: false,
	mini: false,
	tips: false,
	keypad: true
};

function handlers() {
	return {
		mute: vi.fn(),
		hold: vi.fn(),
		keypad: vi.fn(),
		audio: vi.fn(),
		transfer: vi.fn(),
		add: vi.fn(),
		record: vi.fn(),
		hangup: vi.fn(),
		swap: vi.fn(),
		join: vi.fn(),
		completeTransfer: vi.fn(),
		answerWaiting: vi.fn(),
		declineWaiting: vi.fn(),
		move: vi.fn(),
		moveBack: vi.fn(),
		mini: vi.fn()
	};
}

const text = (s: string) => createRawSnippet(() => ({ render: () => `<span>${s}</span>` }));

describe('controls and keys', () => {
	test('a toggle says its on-state with aria-pressed; recording shows its own timer', async () => {
		const onclick = vi.fn();
		const { rerender } = render(Control, { label: 'Mute', glyph: 'mic', pressed: false, onclick });
		const mute = screen.getByRole('button', { name: 'Mute' });
		expect(mute).toHaveAttribute('aria-pressed', 'false');
		await fireEvent.click(mute);
		expect(onclick).toHaveBeenCalledOnce();
		await rerender({ label: 'Mute', glyph: 'mic_off', pressed: true, onclick });
		expect(mute).toHaveAttribute('aria-pressed', 'true');
		await rerender({ label: 'Record', glyph: 'record', pressed: true, recording: '00:12', onclick });
		expect(screen.getByRole('button', { name: 'Record' })).toHaveAttribute('aria-pressed', 'true');
		expect(screen.getByRole('timer')).toHaveTextContent('00:12');
	});

	test('a control with a key shows the key cap in its tooltip and names the shortcut', () => {
		render(Control, {
			label: 'Hold',
			glyph: 'pause',
			pressed: false,
			tip: { id: 't-h', key: 'H' },
			onclick: vi.fn()
		});
		const hold = screen.getByRole('button', { name: 'Hold' });
		expect(hold).toHaveAttribute('aria-keyshortcuts', 'H');
		expect(hold).toHaveAccessibleDescription('HoldH');
	});

	test('the keypad has twelve named keys; plus only before the first digit, delete only after it', async () => {
		const onkey = vi.fn();
		const edit = { plus: true, erase: false, onplus: vi.fn(), onerase: vi.fn() };
		const { rerender } = render(Keypad, { label: 'Keys', onkey, edit, pressed: '5' });
		const pad = screen.getByRole('group', { name: 'Keys' });
		for (const name of ['1', '2', '9', '0', 'Star', 'Hash'])
			expect(within(pad).getByRole('button', { name })).toBeVisible();
		await fireEvent.click(within(pad).getByRole('button', { name: 'Hash' }));
		expect(onkey).toHaveBeenCalledWith('#');
		expect(within(pad).getByRole('button', { name: '5' })).toHaveClass('is-pressed');
		expect(screen.getByRole('button', { name: 'Add a plus sign' })).toBeEnabled();
		expect(screen.getByRole('button', { name: 'Delete the last character' })).toBeDisabled();
		await rerender({ label: 'Keys', onkey, edit: { ...edit, plus: false, erase: true }, pressed: null });
		expect(screen.getByRole('button', { name: 'Add a plus sign' })).toBeDisabled();
		expect(screen.getByRole('button', { name: 'Delete the last character' })).toBeEnabled();
	});

	test('the typed number is grouped as people read it and steps down in size as it grows', async () => {
		const { container, rerender } = render(TypedNumber, {
			value: '',
			placeholder: 'Type a name or number',
			emptyLabel: 'Nothing typed'
		});
		expect(screen.getByText('Type a name or number')).toBeVisible();
		expect(container.querySelector('output')).toHaveAttribute('aria-label', 'Nothing typed');
		await rerender({ value: '0302312', placeholder: 'x', emptyLabel: 'y' });
		const line = () => container.querySelector('.line:not(.empty)');
		expect(line()).toHaveAttribute('data-size', '6');
		await rerender({ value: '03023125417', placeholder: 'x', emptyLabel: 'y' });
		expect(container.querySelector('output')).toHaveAttribute('aria-label', '030 23125 417');
		expect(line()).toHaveAttribute('data-size', '5');
		await rerender({ value: '+4930231254170099', placeholder: 'x', emptyLabel: 'y' });
		expect(line()).toHaveAttribute('data-size', '4');
		await rerender({ value: 'Lea', placeholder: 'x', emptyLabel: 'y' });
		expect(container.querySelector('output')).toHaveAttribute('aria-label', 'Lea');
	});

	test('the quality bars say the state in words and draw nothing while unknown', async () => {
		const { container, rerender } = render(QualityBars, { level: 'good' });
		expect(screen.getByRole('img', { name: 'Good connection' })).not.toHaveClass('weak');
		await rerender({ level: 'weak' });
		expect(screen.getByRole('img', { name: 'Weak connection' })).toHaveClass('weak');
		await rerender({ level: 'unknown' });
		expect(container.querySelector('.np-bars')).toBeNull();
	});

	test('a line row is a switch with aria-checked, or opens something with a chevron', async () => {
		const onclick = vi.fn();
		const { rerender } = render(LineRow, {
			label: 'Noise suppression',
			glyph: 'noise',
			checked: true,
			onclick
		});
		const sw = screen.getByRole('switch', { name: 'Noise suppression' });
		expect(sw).toHaveAttribute('aria-checked', 'true');
		await fireEvent.click(sw);
		expect(onclick).toHaveBeenCalledOnce();
		await rerender({ label: 'Move this call', glyph: 'move', checked: undefined, haspopup: true, onclick });
		expect(screen.getByRole('button', { name: 'Move this call' })).toHaveAttribute('aria-haspopup', 'dialog');
	});

	test('the filter chips mark the chosen one', async () => {
		const onchange = vi.fn();
		render(Chips, {
			label: 'Show calls',
			options: [
				{ value: 'all', label: 'All' },
				{ value: 'missed', label: 'Missed' }
			],
			value: 'all',
			onchange
		});
		expect(screen.getByRole('button', { name: 'All' })).toHaveAttribute('aria-pressed', 'true');
		await fireEvent.click(screen.getByRole('button', { name: 'Missed' }));
		expect(onchange).toHaveBeenCalledWith('missed');
	});
});

describe('the sheet', () => {
	test('rises from the bottom over a scrim on the phone, with the grabber; Escape closes it', async () => {
		const onclose = vi.fn();
		render(Sheet, { open: true, title: 'Audio', mode: 'bottom', onclose, children: text('rows') });
		const dialog = screen.getByRole('dialog', { name: 'Audio' });
		expect(dialog).toHaveClass('bottom');
		expect(dialog.querySelector('.grabber')).not.toBeNull();
		expect(dialog.parentElement).toHaveClass('np-sheet-layer', 'bottom');
		await fireEvent.keyDown(document, { key: 'Escape' });
		expect(onclose).toHaveBeenCalledOnce();
	});

	test('is a popover next to its control on the desktop, without a scrim; a click outside closes it', async () => {
		const anchor = document.createElement('button');
		document.body.appendChild(anchor);
		const onclose = vi.fn();
		render(Sheet, {
			props: { open: true, title: 'Your status', mode: 'popover', anchor, onclose, children: text('rows') }
		});
		const dialog = screen.getByRole('dialog', { name: 'Your status' });
		expect(dialog).toHaveClass('popover');
		expect(dialog.querySelector('.grabber')).toBeNull();
		expect(dialog.style.top).not.toBe('');
		await fireEvent.pointerDown(dialog.parentElement!);
		expect(onclose).toHaveBeenCalledOnce();
		anchor.remove();
	});

	test('focus starts on the chosen choice in a list of choices', async () => {
		const body = createRawSnippet(() => ({
			render: () =>
				`<div class="np-sheet-rows"><button role="radio" aria-checked="false">Away</button><button role="radio" aria-checked="true">Available</button></div>`
		}));
		render(Sheet, { open: true, title: 'Your status', mode: 'bottom', onclose: vi.fn(), children: body });
		expect(screen.getByRole('radio', { name: 'Available' })).toHaveFocus();
	});
});

describe('the call screen', () => {
	test('a door opens with one large key, which rests while the code goes out (#1197)', async () => {
		const on = { ...handlers(), openDoor: vi.fn() };
		const door = { call: 'c1', name: 'Front door', canOpen: true, camera: false, state: 'shut' as const };
		const { rerender } = render(CallPanel, { call: base, features, on, door });
		await fireEvent.click(screen.getByRole('button', { name: 'Open the door' }));
		expect(on.openDoor).toHaveBeenCalledTimes(1);
		await rerender({ door: { ...door, state: 'opened' } });
		expect(screen.getByRole('button', { name: 'Door opened' })).toBeDisabled();
		// Neither on hold nor for a call whose door this person may not open
		await rerender({ door, call: { ...base, held: true, heldSeconds: 3 } });
		expect(screen.queryByRole('button', { name: 'Open the door' })).toBeNull();
		await rerender({ door: { ...door, canOpen: false }, call: base });
		expect(screen.queryByRole('button', { name: 'Open the door' })).toBeNull();
	});

	test("the door's camera stands where the caller's picture would, and gives way without one (#1198)", async () => {
		vi.useFakeTimers();
		const answers = [200, 502];
		const fetched = vi.fn(() => Promise.resolve(new Response('x', { status: answers.shift() ?? 404 })));
		vi.stubGlobal('fetch', fetched);
		vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:door');
		vi.spyOn(URL, 'revokeObjectURL').mockReturnValue();
		try {
			render(CallPanel, {
				call: base,
				features,
				on: handlers(),
				door: { call: 'c1', name: 'Front door', canOpen: false, camera: true, state: 'shut' }
			});
			await vi.advanceTimersByTimeAsync(10);
			expect(screen.getByRole('img', { name: 'Camera of Front door' })).toHaveAttribute('src', 'blob:door');
			expect(fetched).toHaveBeenCalledWith('/api/calls/c1/door/picture', expect.anything());
			// A second later the camera does not answer; then the call is over
			await vi.advanceTimersByTimeAsync(1000);
			expect(screen.queryByRole('img', { name: 'Camera of Front door' })).toBeNull();
			await vi.advanceTimersByTimeAsync(5000);
			expect(fetched).toHaveBeenCalledTimes(3);
			await vi.advanceTimersByTimeAsync(20000);
			expect(fetched).toHaveBeenCalledTimes(3);
		} finally {
			vi.restoreAllMocks();
			vi.unstubAllGlobals();
			vi.useRealTimers();
		}
	});

	test('in a call: who, the number, the timer, the controls and Hang up', async () => {
		const on = handlers();
		render(CallPanel, { call: base, features, on });
		expect(screen.getByRole('heading', { name: 'Nordlicht Bäckerei' })).toBeVisible();
		expect(screen.getByText('+49 30 23125 417')).toBeVisible();
		expect(screen.getByRole('timer', { name: 'Call duration' })).toHaveTextContent('01:37');
		const controls = screen.getByRole('group', { name: 'Call controls' });
		for (const name of ['Mute', 'Hold', 'Keypad', 'Audio', 'Transfer', 'Add person', 'Record'])
			expect(within(controls).getByRole('button', { name })).toBeEnabled();
		await fireEvent.click(within(controls).getByRole('button', { name: 'Mute' }));
		expect(on.mute).toHaveBeenCalledOnce();
		await fireEvent.click(within(controls).getByRole('button', { name: 'Transfer' }));
		expect(on.transfer).toHaveBeenCalledWith(expect.any(HTMLElement));
		await fireEvent.click(screen.getByRole('button', { name: 'Hang up' }));
		expect(on.hangup).toHaveBeenCalledOnce();
		expect(screen.queryByRole('button', { name: 'Resume' })).toBeNull();
	});

	test('every action is a round key with its word under it; no avatar repeats the name', () => {
		const { container } = render(CallPanel, { call: base, features, on: handlers() });
		for (const name of ['Mute', 'Hold', 'Keypad', 'Transfer', 'Add person', 'Record', 'Audio']) {
			const b = screen.getByRole('button', { name });
			expect(b).toHaveClass('np-control');
			expect(b.querySelector('.face .np-glyph, .face svg')).not.toBeNull();
			expect(b.querySelector('.label')).toHaveTextContent(name);
		}
		expect(container.querySelectorAll('.controls .np-control')).toHaveLength(7);
		expect(container.querySelector('.np-avatar')).toBeNull();
	});

	test('the quality shows only when the call goes bad', async () => {
		const { container, rerender } = render(CallPanel, { call: base, features, on: handlers() });
		expect(container.querySelector('.np-bars')).toBeNull();
		await rerender({
			call: { ...base, quality: 'weak', weakText: 'Weak connection: your network is losing audio' },
			features,
			on: handlers()
		});
		expect(screen.getByRole('img', { name: 'Weak connection' })).toBeVisible();
		expect(screen.getByText('Weak connection: your network is losing audio')).toHaveClass('weak');
	});

	test('ringing out: the keys stay in their places, dimmed until the answer, Audio works', () => {
		const { container } = render(CallPanel, {
			call: { ...base, seconds: null, stateWord: 'Ringing', talking: false },
			features,
			on: handlers()
		});
		expect(screen.getByText('Ringing')).toBeVisible();
		const controls = screen.getByRole('group', { name: 'Call controls' });
		const keys = within(controls).getAllByRole('button');
		// The same seven keys as in the call, so nothing moves when it is answered
		expect(keys.map((b) => b.getAttribute('aria-label'))).toEqual([
			'Mute',
			'Hold',
			'Keypad',
			'Transfer',
			'Add person',
			'Record',
			'Audio'
		]);
		expect(
			keys.filter((b) => !(b as HTMLButtonElement).disabled).map((b) => b.getAttribute('aria-label'))
		).toEqual(['Audio']);
		expect(container.querySelectorAll('.controls .np-control')).toHaveLength(7);
		expect(screen.getByRole('button', { name: 'Hang up' })).toBeVisible();
	});

	test('by keyboard the call goes from the keys to the words to Hang up, in one order', () => {
		const { container } = render(CallPanel, {
			call: { ...base, recordingSeconds: null },
			features: { ...features, record: true, move: true, mini: true },
			on: handlers()
		});
		const order = [...container.querySelectorAll<HTMLButtonElement>('.np-call button')].map(
			(b) => b.getAttribute('aria-label') ?? b.textContent?.trim()
		);
		expect(order).toEqual([
			'Mute',
			'Hold',
			'Keypad',
			'Transfer',
			'Add person',
			'Record',
			'Audio',
			'Move this call',
			'Mini window',
			'Hang up'
		]);
	});

	test('the desktop has no Keypad control, because its dial pad is on the screen', () => {
		render(CallPanel, { call: base, features: { ...features, keypad: false }, on: handlers() });
		expect(screen.queryByRole('button', { name: 'Keypad' })).toBeNull();
	});

	test('a control the server cannot carry out is not there', () => {
		render(CallPanel, { call: base, features: { ...features, record: false }, on: handlers() });
		expect(screen.queryByRole('button', { name: 'Record' })).toBeNull();
		expect(screen.queryByRole('button', { name: 'Noise suppression' })).toBeNull();
		expect(screen.queryByRole('button', { name: 'Move this call' })).toBeNull();
	});

	test('recording: Record is pressed and shows its own time', async () => {
		const on = handlers();
		render(CallPanel, { call: { ...base, recordingSeconds: 12 }, features, on });
		const rec = screen.getByRole('button', { name: /^Record/ });
		expect(rec).toHaveAttribute('aria-pressed', 'true');
		expect(within(rec).getByRole('timer')).toHaveTextContent('00:12');
		await fireEvent.click(rec);
		expect(on.record).toHaveBeenCalledOnce();
	});

	test('on hold: "On hold 00:42", Hold pressed, Resume is the action', async () => {
		const on = handlers();
		render(CallPanel, { call: { ...base, held: true, heldSeconds: 42 }, features, on });
		expect(screen.getByText('On hold 00:42')).toBeVisible();
		expect(screen.getByRole('button', { name: 'Hold' })).toHaveAttribute('aria-pressed', 'true');
		await fireEvent.click(screen.getByRole('button', { name: 'Resume' }));
		expect(on.hold).toHaveBeenCalledOnce();
	});

	test('reconnecting: the time says so, the controls are dimmed, Hang up still works', async () => {
		const on = handlers();
		render(CallPanel, { call: { ...base, reconnectingSeconds: 4 }, features, on });
		expect(screen.getByText('Reconnecting, 4 s')).toBeVisible();
		expect(screen.getByRole('button', { name: 'Mute' })).toBeDisabled();
		expect(screen.getByRole('button', { name: 'Hold' })).toBeDisabled();
		await fireEvent.click(screen.getByRole('button', { name: 'Hang up' }));
		expect(on.hangup).toHaveBeenCalledOnce();
	});

	test('two calls: the one on hold is a row at the top with Swap and Join; a transfer that asks first adds Transfer', async () => {
		const on = handlers();
		render(CallPanel, {
			call: base,
			features,
			parked: { id: 'p', name: 'Praxis Dr. Albrecht', heldSeconds: 42 },
			transferring: true,
			on
		});
		const row = screen.getByRole('group', { name: 'Call with Praxis Dr. Albrecht' });
		expect(row).toHaveTextContent('On hold 00:42');
		await fireEvent.click(within(row).getByRole('button', { name: 'Swap' }));
		expect(on.swap).toHaveBeenCalledOnce();
		await fireEvent.click(within(row).getByRole('button', { name: 'Join' }));
		expect(on.join).toHaveBeenCalledOnce();
		await fireEvent.click(within(row).getByRole('button', { name: 'Transfer' }));
		expect(on.completeTransfer).toHaveBeenCalledOnce();
		// No second transfer or added person while two calls are up: dimmed in their places
		const controls = screen.getByRole('group', { name: 'Call controls' });
		expect(within(controls).getByRole('button', { name: 'Transfer' })).toBeDisabled();
		expect(within(controls).getByRole('button', { name: 'Add person' })).toBeDisabled();
		// The other call's actions are pills a thumb can hit, not small words
		for (const name of ['Swap', 'Join', 'Transfer'])
			expect(within(row).getByRole('button', { name })).toHaveClass('np-pill');
	});

	test('a second call that rings: a row with Decline and Hold and answer', async () => {
		const on = handlers();
		render(CallPanel, {
			call: base,
			features,
			waiting: { id: 'w', name: 'Praxis Dr. Albrecht', detail: '030 23125 234', line: '' },
			on
		});
		const row = screen.getByRole('group', { name: 'Second call' });
		expect(row).toHaveTextContent('Praxis Dr. Albrecht030 23125 234');
		await fireEvent.click(within(row).getByRole('button', { name: 'Hold and answer' }));
		expect(on.answerWaiting).toHaveBeenCalledOnce();
		await fireEvent.click(within(row).getByRole('button', { name: 'Decline' }));
		expect(on.declineWaiting).toHaveBeenCalledOnce();
		expect(within(row).getByRole('button', { name: 'Decline' })).toHaveClass('np-pill', 'red');
	});

	test('a call that moved to another device says where, with Move back instead of the controls', async () => {
		const on = handlers();
		render(CallPanel, { call: { ...base, movedTo: 'Desktop app' }, features, here: 'phone', on });
		expect(screen.getByText('Now on Desktop app')).toBeVisible();
		expect(screen.queryByRole('group', { name: 'Call controls' })).toBeNull();
		await fireEvent.click(screen.getByRole('button', { name: 'Move back to this phone' }));
		expect(on.moveBack).toHaveBeenCalledOnce();
		expect(screen.getByRole('button', { name: 'Hang up' })).toBeVisible();
	});

	test('the desktop tooltips name the keys of mute, hold and hang up', () => {
		render(CallPanel, { call: base, features: { ...features, tips: true }, on: handlers() });
		expect(screen.getByRole('button', { name: 'Mute' })).toHaveAttribute('aria-keyshortcuts', 'M');
		expect(screen.getByRole('button', { name: 'Hold' })).toHaveAttribute('aria-keyshortcuts', 'H');
		expect(screen.getByRole('button', { name: 'Hang up' })).toHaveAttribute('aria-keyshortcuts', 'Escape');
	});
});

describe('incoming calls and the mini window', () => {
	const ringing = { id: 'r', name: 'Praxis Dr. Albrecht', detail: '030 23125 234', line: 'Incoming call' };

	test('the phone screen: round Decline and Answer; Answer has the focus so Enter answers', async () => {
		const onanswer = vi.fn();
		const { container } = render(IncomingPanel, { call: ringing, onanswer, ondecline: vi.fn() });
		const answer = screen.getByRole('button', { name: 'Answer' });
		expect(answer).toHaveFocus();
		expect(answer).toHaveClass('np-round');
		expect(container.querySelector('.np-incoming')).not.toHaveClass('panel');
		await fireEvent.click(answer);
		expect(onanswer).toHaveBeenCalledOnce();
	});

	test('the desktop panel: pills, and the note that answering holds the current call', () => {
		const { container } = render(IncomingPanel, {
			call: ringing,
			panel: true,
			othersUp: true,
			onanswer: vi.fn(),
			ondecline: vi.fn()
		});
		expect(container.querySelector('.np-incoming')).toHaveClass('panel');
		expect(screen.getByRole('button', { name: 'Decline' })).toHaveClass('np-pill');
		expect(screen.getByText('Answering puts your current call on hold.')).toBeVisible();
	});

	test('the mini window: a call with mute, hold and hang up; a ringing call with decline and answer', async () => {
		const on = { mute: vi.fn(), hold: vi.fn(), hangup: vi.fn(), answer: vi.fn(), decline: vi.fn() };
		const { rerender } = render(MiniCall, {
			call: { ...base, muted: true },
			ringing: null,
			parkedName: 'Lea Brandt',
			on
		});
		expect(screen.getByText('01:37, Lea Brandt on hold')).toBeVisible();
		expect(screen.getByRole('button', { name: 'Mute' })).toHaveAttribute('aria-pressed', 'true');
		await fireEvent.click(screen.getByRole('button', { name: 'Hang up' }));
		expect(on.hangup).toHaveBeenCalledOnce();
		await rerender({ call: null, ringing, parkedName: '', on });
		await fireEvent.click(screen.getByRole('button', { name: 'Answer' }));
		expect(on.answer).toHaveBeenCalledOnce();
		await rerender({ call: { ...base, held: true, heldSeconds: 42 }, ringing: null, parkedName: '', on });
		expect(screen.getByText('On hold 00:42')).toBeVisible();
		// A fax call keeps Hang up only
		const fax = { direction: 'in' as const, box: 'Personal', page: 2, pages: 0 };
		await rerender({ call: { ...base, fax }, ringing: null, parkedName: '', on });
		expect(screen.queryByRole('button', { name: 'Mute' })).toBeNull();
		expect(screen.queryByRole('button', { name: 'Hold' })).toBeNull();
		expect(screen.getByRole('button', { name: 'Hang up' })).toBeVisible();
	});
});

describe('the parts of the several devices part', () => {
	test('Move this call: the device with the call is greyed out, another can be picked', async () => {
		const onpick = vi.fn();
		render(MoveCallSheet, {
			devices: [
				{ id: 'd1', name: 'Desk phone', kind: 'desk', detail: 'Extension 200 on your desk', current: false },
				{ id: 'd2', name: 'Desktop app', kind: 'desktop', detail: '', current: true }
			],
			picked: null,
			onpick
		});
		const here = screen.getByRole('radio', { name: /Desktop app/ });
		expect(here).toHaveAttribute('aria-disabled', 'true');
		expect(here).toHaveTextContent('This call is here now');
		await fireEvent.click(here);
		expect(onpick).not.toHaveBeenCalled();
		await fireEvent.click(screen.getByRole('radio', { name: /Desk phone/ }));
		expect(onpick).toHaveBeenCalledWith('d1');
	});

	test('a call on another device can be taken here, once', async () => {
		const ontake = vi.fn();
		const { rerender } = render(DeskCallStrip, { device: 'desk phone', name: 'Nordlicht Bäckerei', ontake });
		expect(screen.getByRole('group', { name: 'In a call on your desk phone' })).toBeVisible();
		await fireEvent.click(screen.getByRole('button', { name: 'Take it here' }));
		expect(ontake).toHaveBeenCalledOnce();
		await rerender({ device: 'desk phone', name: 'Nordlicht Bäckerei', busy: true, ontake });
		expect(screen.getByRole('button', { name: 'Take it here' })).toBeDisabled();
	});
});

describe('team favourites and recent call details (#739)', () => {
	test('TeamList hides favourites when the wide favourites column is showing, and keeps their order elsewhere', async () => {
		caller.profile = {
			extension: { id: '200', number: '200', name: 'Clara Fernhill', department_id: '1', enabled: true },
			web_device_id: 'd1',
			features: {
				transfer: true,
				merge: true,
				record: true,
				status: true,
				move: true,
				voicemail: true,
				reply: true,
				pickup_code: '*20*'
			},
			push: { enabled: false, public_key: '', show_caller: false }
		};
		caller.colleaguesState = 'ready';
		caller.colleagues = [
			{
				extension_id: '201',
				number: '201',
				name: 'Jonas Weber',
				department_id: '1',
				department_name: '',
				numbers: [],
				status: 'available',
				status_message: '',
				line: 'idle',
				ringing: false,
				devices_online: 1,
				changed_at: '2026-12-07T09:00:00.000Z'
			},
			{
				extension_id: '202',
				number: '202',
				name: 'Lea Brandt',
				department_id: '1',
				department_name: '',
				numbers: [],
				status: 'available',
				status_message: '',
				line: 'idle',
				ringing: false,
				devices_online: 1,
				changed_at: '2026-12-07T09:00:00.000Z'
			},
			{
				extension_id: '203',
				number: '203',
				name: 'Lukas Meyer',
				department_id: '1',
				department_name: '',
				numbers: [],
				status: 'away',
				status_message: '',
				line: 'idle',
				ringing: false,
				devices_online: 0,
				changed_at: '2026-12-07T09:00:00.000Z'
			}
		];
		// Lea (202) comes before Jonas (201) in favourite order, opposite to extension order.
		caller.favs = [
			{ position: 1, label: 'Lea', extension_id: '202', number: '202', name: 'Lea Brandt' },
			{ position: 2, label: 'Jonas', extension_id: '201', number: '201', name: 'Jonas Weber' }
		];
		ui.selected = null;
		ui.micPrompt = false;
		viewport.layout = 'wide';

		const { container, unmount } = render(TeamList);
		expect(screen.queryByRole('heading', { level: 3, name: 'Favourites' })).toBeNull();
		expect(screen.getByRole('heading', { level: 3, name: 'Everyone' })).toBeVisible();
		expect(container.querySelectorAll('.np-row')).toHaveLength(1);
		expect(screen.getByText('Lukas Meyer')).toBeVisible();

		// Searching still finds favourites in their order
		await fireEvent.input(screen.getByRole('searchbox', { name: 'Search the team' }), {
			target: { value: '20' }
		});
		const favGroup = screen.getByRole('heading', { level: 3, name: 'Favourites' }).nextElementSibling!;
		const names = [...favGroup.querySelectorAll('strong')].map((el) => el.textContent);
		expect(names).toEqual(['Lea Brandt', 'Jonas Weber']);
		unmount();

		// On a phone (no side favourites column), favourites appear first in their order
		viewport.layout = 'phone';
		const phoneView = render(TeamList);
		const phoneFavs = screen.getByRole('heading', { level: 3, name: 'Favourites' }).nextElementSibling!;
		expect([...phoneFavs.querySelectorAll('strong')].map((el) => el.textContent)).toEqual([
			'Lea Brandt',
			'Jonas Weber'
		]);
		phoneView.unmount();
	});

	test('RecentList does not repeat an unnamed caller number and shows the line when present', () => {
		caller.profile = {
			extension: { id: '200', number: '200', name: 'Clara Fernhill', department_id: '1', enabled: true },
			web_device_id: 'd1',
			features: {
				transfer: true,
				merge: true,
				record: true,
				status: true,
				move: true,
				voicemail: true,
				reply: true,
				pickup_code: '*20*'
			},
			push: { enabled: false, public_key: '', show_caller: false }
		};
		recent.state = 'ready';
		recent.calls = [
			{
				id: 'c1',
				department_id: '1',
				direction: 'inbound',
				from_number: '+493023125329',
				from_name: '',
				from_extension_id: '',
				from_device_id: '',
				to_number: '200',
				to_name: 'Clara Fernhill',
				to_extension_id: '200',
				answered_extension_id: '200',
				answered_device_id: 'd1',
				trunk_id: '1',
				did: '',
				outbound_rule_id: '',
				inbound_rule_id: '',
				caller_id_received: '',
				caller_id_presented: '',
				anonymous: false,
				emergency: false,
				help_line: false,
				missed_as_fax: false,
				started_at: '2026-12-07T09:42:00.000Z',
				answered_at: '2026-12-07T09:42:03.000Z',
				ended_at: '2026-12-07T09:45:00.000Z',
				ring_ms: 3000,
				talk_ms: 177000,
				outcome: 'answered',
				ended_by: 'caller',
				cause: 16
			},
			{
				id: 'c2',
				department_id: '1',
				direction: 'inbound',
				from_number: '+493023125417',
				from_name: '',
				from_extension_id: '',
				from_device_id: '',
				to_number: '700',
				to_name: 'Support line',
				to_extension_id: '',
				answered_extension_id: '200',
				answered_device_id: 'd1',
				trunk_id: '1',
				did: '',
				outbound_rule_id: '',
				inbound_rule_id: '',
				caller_id_received: '',
				caller_id_presented: '',
				anonymous: false,
				emergency: false,
				help_line: false,
				missed_as_fax: false,
				started_at: '2026-12-07T09:18:00.000Z',
				answered_at: '2026-12-07T09:18:02.000Z',
				ended_at: '2026-12-07T09:20:00.000Z',
				ring_ms: 2000,
				talk_ms: 118000,
				outcome: 'answered',
				ended_by: 'caller',
				cause: 16
			}
		];
		ui.selected = null;
		viewport.layout = 'wide';

		const { container, unmount } = render(RecentList);
		const rows = [...container.querySelectorAll('.np-row')];
		expect(rows).toHaveLength(2);
		expect(rows[0]!.querySelector('strong')).toHaveTextContent('+49 30 23125 329');
		expect(rows[0]!.querySelector('.copy span')).toHaveTextContent('Incoming');
		expect(rows[0]!.querySelector('.copy span')?.textContent).not.toContain('329');
		expect(rows[1]!.querySelector('strong')).toHaveTextContent('+49 30 23125 417');
		expect(rows[1]!.querySelector('.copy span')).toHaveTextContent('Incoming on Support line');
		unmount();
	});

	test('RecentList offers Recorded only while there are recorded calls, and it lists just them (#417)', async () => {
		// The calls of the test before stay in recent
		recent.recorded = [];
		const before = render(RecentList);
		const chips = () => screen.getByRole('group', { name: 'Show calls' });
		expect(within(chips()).queryByRole('button', { name: 'Recorded' })).toBeNull();
		before.unmount();

		recent.recorded = [recent.calls[1]!];
		const { container, unmount } = render(RecentList);
		await fireEvent.click(within(chips()).getByRole('button', { name: 'Recorded' }));
		const rows = [...container.querySelectorAll('.np-row')];
		expect(rows).toHaveLength(1);
		expect(rows[0]!.querySelector('strong')).toHaveTextContent('+49 30 23125 417');
		unmount();
		recent.recorded = [];
	});
});

describe('IncomingPanel voicemail and reply actions (#668)', () => {
	const ringing = {
		id: 'r1',
		line: 'Incoming',
		name: 'Nordlicht Bäckerei',
		detail: '+49 30 23125 417'
	};

	test('shows Send to voicemail and Reply with a message only when handlers are given', async () => {
		const onvoicemail = vi.fn();
		const onreply = vi.fn();
		const { rerender, unmount } = render(IncomingPanel, {
			call: ringing,
			panel: true,
			autofocus: false,
			onanswer: vi.fn(),
			ondecline: vi.fn(),
			onvoicemail,
			onreply
		});
		await fireEvent.click(screen.getByRole('button', { name: 'Send to voicemail' }));
		expect(onvoicemail).toHaveBeenCalledOnce();
		await fireEvent.click(screen.getByRole('button', { name: 'Reply with a message' }));
		expect(onreply).toHaveBeenCalledOnce();

		await rerender({
			call: ringing,
			panel: true,
			autofocus: false,
			onanswer: vi.fn(),
			ondecline: vi.fn(),
			onvoicemail: undefined,
			onreply: undefined
		});
		expect(screen.queryByRole('button', { name: 'Send to voicemail' })).toBeNull();
		expect(screen.queryByRole('button', { name: 'Reply with a message' })).toBeNull();
		unmount();
	});
});
