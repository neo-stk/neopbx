// @vitest-environment node
import { describe, expect, it, vi } from 'vitest';
import {
	connectDesktop,
	desktopBridge,
	desktopState,
	safeCallId,
	type BesideQuestion,
	type CallAction,
	type DesktopBridge,
	type DesktopState,
	type DesktopStateExtras,
	type DialRequest,
	type SystemLifecycleEvent,
	type SystemsSnapshot,
	type UserStatus
} from '#lib/desktop/bridge.ts';
import { avatarDirectory, resetAvatarDirectory, setDirectoryVersion } from '#lib/state/avatars.svelte.ts';
import type { BesideAnswer } from '#lib/softphone/softphone.ts';
import type { CallSnapshot, Snapshot } from '#lib/softphone/types.ts';

function call(id: string, state: CallSnapshot['state'], number = '+493023125000', name = ''): CallSnapshot {
	return {
		id,
		direction: state === 'ringing_in' ? 'incoming' : 'outgoing',
		state,
		remote: { number, name },
		answered_at: null,
		ended_at: null,
		end: null,
		remote_hold: false,
		transferring: false,
		quality: null
	} as CallSnapshot;
}

function snap(calls: CallSnapshot[], registration: Snapshot['registration'] = 'registered'): Snapshot {
	return { registration, calls } as unknown as Snapshot;
}

/** A minimal v1 bridge (only onDial, onCallAction, reportState). */
function fakeMinimalBridge() {
	let dial: ((r: DialRequest) => void) | null = null;
	let action: ((a: CallAction) => void) | null = null;
	const reports: DesktopState[] = [];
	const bridge: DesktopBridge = {
		version: 1,
		onDial: (l) => ((dial = l), () => (dial = null)),
		onCallAction: (l) => ((action = l), () => (action = null)),
		reportState: (s) => reports.push(s)
	};
	return {
		bridge,
		reports,
		dial: (r: DialRequest) => dial?.(r),
		action: (a: CallAction) => action?.(a),
		connected: () => dial !== null && action !== null
	};
}

/** A full extended desktop bridge matching apps/desktop/src/preload.ts. */
function fakeExtendedBridge(opts: { systems?: SystemsSnapshot; quiet?: boolean } = {}) {
	const base = fakeMinimalBridge();
	let systemsFn: ((s: SystemsSnapshot) => void) | null = null;
	let statusFn: ((s: UserStatus) => void) | null = null;
	let eventFn: ((e: SystemLifecycleEvent) => void) | null = null;
	const initialSystems: SystemsSnapshot = opts.systems ?? {
		activeId: 'sys_1',
		systems: [
			{
				id: 'sys_1',
				name: 'Fernhill IT',
				active: true,
				status: 'ready',
				in_call: false,
				ringing_count: 0,
				unread_count: 0
			},
			{
				id: 'sys_2',
				name: 'Nordlicht',
				active: false,
				status: 'unread',
				in_call: false,
				ringing_count: 0,
				unread_count: 2
			}
		]
	};
	const bridge: DesktopBridge = {
		...base.bridge,
		getSystems: vi.fn(() => Promise.resolve(initialSystems)),
		onSystemsChange: (l) => ((systemsFn = l), () => (systemsFn = null)),
		switchSystem: vi.fn(() => Promise.resolve(true)),
		openSystemsManager: vi.fn(),
		onStatusChange: (l) => ((statusFn = l), () => (statusFn = null)),
		onSystemEvent: (l) => ((eventFn = l), () => (eventFn = null)),
		getSystemQuiet: vi.fn(() => Promise.resolve(opts.quiet ?? false))
	};
	return {
		...base,
		bridge,
		emitSystems: (s: SystemsSnapshot) => systemsFn?.(s),
		emitStatus: (s: UserStatus) => statusFn?.(s),
		emitEvent: (e: SystemLifecycleEvent) => eventFn?.(e),
		allDisconnected: () => !base.connected() && !systemsFn && !statusFn && !eventFn
	};
}

function fakeHost(extras?: () => DesktopStateExtras) {
	let listener: ((s: Snapshot) => void) | null = null;
	let extrasListener: (() => void) | null = null;
	return {
		emit: (s: Snapshot) => listener?.(s),
		notifyExtras: () => extrasListener?.(),
		host: {
			subscribe: (l: (s: Snapshot) => void) => ((listener = l), () => (listener = null)),
			subscribeExtras: (l: () => void) => ((extrasListener = l), () => (extrasListener = null)),
			answer: vi.fn(),
			decline: vi.fn(),
			hangup: vi.fn(),
			hold: vi.fn(),
			dial: vi.fn(() => Promise.resolve('c9')),
			prefill: vi.fn(),
			nameOf: (n: string, f: string) => (n === '+493023125000' ? 'Lena Vogt' : f),
			extras,
			onSystems: vi.fn(),
			onStatusChange: vi.fn(),
			onSystemEvent: vi.fn(),
			onQuiet: vi.fn(),
			failed: vi.fn()
		}
	};
}

describe('the desktop bridge', () => {
	it('is found only in the desktop app, with its whole shape', () => {
		expect(desktopBridge({})).toBeNull();
		expect(
			desktopBridge({ neopbxDesktop: { version: 2, onDial() {}, onCallAction() {}, reportState() {} } })
		).toBeNull();
		expect(desktopBridge({ neopbxDesktop: { version: 1, onDial() {} } })).toBeNull();
		expect(desktopBridge({ neopbxDesktop: fakeMinimalBridge().bridge })).not.toBeNull();
	});

	it('reports ringing and active calls with looked-up names', () => {
		const s = desktopState(
			snap([call('a', 'ringing_in'), call('b', 'active', '202', 'Jonas Weber')]),
			(n, f) => (n === '+493023125000' ? 'Lena Vogt' : f)
		);
		expect(s).toEqual({
			registration: 'registered',
			in_call: true,
			ringing: [{ call_id: 'a', number: '+493023125000', name: 'Lena Vogt' }],
			active_calls: [{ call_id: 'b', number: '202', name: 'Jonas Weber' }]
		});
		const ended = desktopState(snap([call('c', 'ended')]), (_n, f) => f);
		expect(ended.in_call).toBe(false);
		expect(ended.active_calls).toEqual([]);

		// Outgoing dialing/ringing_out marks in_call true without prematurely filling active_calls
		const dialing = desktopState(snap([call('d', 'ringing_out', '202', 'Jonas Weber')]), (_n, f) => f);
		expect(dialing.in_call).toBe(true);
		expect(dialing.active_calls).toEqual([]);
	});

	it("reports a ringing colleague's profile picture by its number, and none for others", () => {
		setDirectoryVersion('9', '0a1b2c3d4e5f6a7b', 'ben');
		avatarDirectory.numbers.set('202', '9');
		try {
			const s = desktopState(
				snap([call('a', 'ringing_in', '202', 'Ben Schulz'), call('b', 'ringing_in')]),
				(_n, f) => f
			);
			expect(s.ringing[0]).toEqual({
				call_id: 'a',
				number: '202',
				name: 'Ben Schulz',
				picture: '/api/users/9/avatar?v=0a1b2c3d4e5f6a7b&size=small'
			});
			expect(s.ringing[1]).not.toHaveProperty('picture');
		} finally {
			resetAvatarDirectory();
		}
	});

	it('encodes RFC 3261 SIP Call-IDs with @ into desktop-valid ids and maps actions back', () => {
		const rawId = '9a8b7c6d@192.0.2.10;from-tag=abc+123';
		const encoded = safeCallId(rawId);
		expect(encoded).toMatch(/^[A-Za-z0-9._:-]{1,128}$/);
		const b = fakeMinimalBridge();
		const h = fakeHost();
		connectDesktop(b.bridge, h.host);
		h.emit(snap([call(rawId, 'ringing_in')]));
		expect(b.reports.at(-1)?.ringing[0]?.call_id).toBe(encoded);
		b.action({ action: 'answer', call_id: encoded });
		expect(h.host.answer).toHaveBeenCalledWith(rawId);
	});

	it('sanitizes every field to what apps/desktop readState accepts', () => {
		const ringing = Array.from({ length: 12 }, (_, i) => call(`r${i}`, 'ringing_in'));
		ringing[11] = call('r11', 'ringing_in', `+4930\t${'1'.repeat(70)}`, `Lena\nVogt ${'x'.repeat(90)}`);
		const active = Array.from({ length: 11 }, (_, i) => call(`a${i}`, 'active', '201', `Name ${i}`));
		const s = desktopState(snap([...ringing, ...active]), (_n, f) => f, {
			user_status: 'custom_1',
			status_names: { custom_1: `Lunch\n${'a'.repeat(50)}`, custom_2: 'Remote' },
			missed_calls: -4,
			unread_voicemails: 12345,
			unread_chats: 3.9,
			recent_numbers: [
				{ number: 'not dialable', name: 'Bad' },
				{ number: '+493023125000', name: `First\t${'y'.repeat(90)}` },
				{ number: '+493023125000', name: 'Duplicate' },
				{ number: '202', name: 'Jonas' },
				{ number: '203', name: 'Lea' },
				{ number: '204', name: 'Dropped fourth' }
			]
		});
		expect(s.ringing.map((r) => r.call_id)).toEqual([
			'r2',
			'r3',
			'r4',
			'r5',
			'r6',
			'r7',
			'r8',
			'r9',
			'r10',
			'r11'
		]);
		expect(s.active_calls).toHaveLength(10);
		expect(s.active_calls?.[0]?.call_id).toBe('a1');
		const last = s.ringing[9]!;
		expect(last.number).toBe(`+4930 ${'1'.repeat(58)}`);
		expect([...last.name]).toHaveLength(80);
		expect([...(s.status_names?.custom_1 ?? '')]).toHaveLength(40);
		expect(s.missed_calls).toBe(0);
		expect(s.unread_voicemails).toBe(9999);
		expect(s.unread_chats).toBe(3);
		expect(s.recent_numbers).toHaveLength(3);
		expect(s.recent_numbers?.map((x) => x.number)).toEqual(['+493023125000', '202', '203']);
		expect([...(s.recent_numbers?.[0]?.name ?? '')]).toHaveLength(80);
		// eslint-disable-next-line no-control-regex
		for (const r of s.ringing) expect(`${r.number}${r.name}`).not.toMatch(/[\u0000-\u001f\u007f]/);
	});

	it('reports a state only when it changed, including extras updates', () => {
		const b = fakeMinimalBridge();
		let chats = 0;
		const h = fakeHost(() => ({ unread_chats: chats }));
		connectDesktop(b.bridge, h.host);
		h.emit(snap([]));
		h.emit(snap([]));
		h.notifyExtras();
		chats = 2;
		h.notifyExtras();
		h.emit(snap([call('a', 'ringing_in')]));
		expect(b.reports.map((r) => ({ ring: r.ringing.length, chats: r.unread_chats }))).toEqual([
			{ ring: 0, chats: 0 },
			{ ring: 0, chats: 2 },
			{ ring: 1, chats: 2 }
		]);
	});

	it('dials at once for the shortcut and fills the field for a phone link', () => {
		const b = fakeMinimalBridge();
		const h = fakeHost();
		connectDesktop(b.bridge, h.host);
		b.dial({ number: '+493023125000', call: true });
		b.dial({ number: '030231250', call: false });
		expect(h.host.dial).toHaveBeenCalledWith('+493023125000');
		expect(h.host.prefill).toHaveBeenCalledWith('030231250');
		b.dial({ number: 'javascript:alert(1)', call: true });
		b.dial({ number: '1'.repeat(33), call: false });
		expect(h.host.dial).toHaveBeenCalledTimes(1);
		expect(h.host.prefill).toHaveBeenCalledTimes(1);
	});

	it('shows the app’s question beside its emergency call, and closes it with the app', async () => {
		const b = fakeMinimalBridge();
		let show: (q: BesideQuestion | null) => void = () => undefined;
		const answered = vi.fn();
		const confirmed = vi.fn();
		b.bridge.onBesideQuestion = (l) => ((show = l), () => undefined);
		b.bridge.answerBesideQuestion = answered;
		b.bridge.besideQuestionShown = confirmed;
		// Open already as the page loads
		b.bridge.getBesideQuestion = async () => ({ id: 1 });
		const asked: {
			emergency: string;
			shown: (inSight: boolean) => void;
			answer: (a: BesideAnswer) => void;
			close: () => void;
		}[] = [];
		let place = true;
		const h = fakeHost();
		const askBeside = (emergency: string, shown: (inSight: boolean) => void) => {
			if (!place) return null;
			let answer!: (a: BesideAnswer) => void;
			const done = new Promise<BesideAnswer>((r) => (answer = r));
			const close = vi.fn(() => answer('stay'));
			asked.push({ emergency, shown, answer, close });
			return { answer: done, close };
		};
		connectDesktop(b.bridge, { ...h.host, askBeside });
		const emergency = { ...call('a@b', 'active', '112'), emergency: true, answered_at: 1000 };
		h.emit(snap([call('b', 'held'), emergency]));
		await Promise.resolve();
		expect(asked).toMatchObject([{ emergency: 'a@b' }]);
		show({ id: 1 });
		expect(asked).toHaveLength(1);

		// Said only once a screen shows it
		expect(confirmed).not.toHaveBeenCalled();
		asked[0]!.shown(false);
		asked[0]!.shown(true);
		expect(confirmed.mock.calls).toEqual([
			[1, false],
			[1, true]
		]);
		asked[0]!.answer('take');
		await Promise.resolve();
		expect(answered.mock.calls).toEqual([[1, true]]);

		// Another one takes its place; an answer names its question
		show({ id: 2 });
		show({ id: 3 });
		expect(asked[1]!.close).toHaveBeenCalled();
		await Promise.resolve();
		expect(answered.mock.calls.slice(1)).toEqual([[2, false]]);
		show(null);
		expect(asked[2]!.close).toHaveBeenCalled();
		await Promise.resolve();

		// Without a place for it the app hears nothing, and takes it as not asked
		place = false;
		answered.mockClear();
		confirmed.mockClear();
		show({ id: 4 });
		await Promise.resolve();
		expect([answered.mock.calls, confirmed.mock.calls]).toEqual([[], []]);
		place = true;

		// Over before the answer: the report says so, and the app decides
		show({ id: 5 });
		asked.at(-1)!.answer('over');
		await Promise.resolve();
		expect(answered).not.toHaveBeenCalled();
		const before = asked.length;
		h.emit(snap([call('b', 'held')]));
		show({ id: 6 });
		expect(asked).toHaveLength(before);
	});

	it('refuses the app’s hold for an emergency call and answers that there is one', () => {
		const b = fakeMinimalBridge();
		const h = fakeHost();
		connectDesktop(b.bridge, h.host);
		const emergency = { ...call('a', 'active', '112'), emergency: true, answered_at: 1000 };
		h.emit(snap([{ ...emergency, state: 'ringing_out', answered_at: null }]));
		expect(b.reports.at(-1)?.emergency_call).toBe('ringing');
		h.emit(snap([emergency, call('b', 'active')]));
		expect(b.reports.at(-1)?.emergency_call).toBe('talking');
		for (const id of ['', 'a']) {
			const before = b.reports.length;
			b.action({ action: 'hold', call_id: id });
			expect(h.host.hold).not.toHaveBeenCalled();
			expect(b.reports.slice(before)).toMatchObject([{ emergency_call: 'talking' }]);
		}
		b.action({ action: 'hold', call_id: 'b' });
		expect(h.host.hold).toHaveBeenCalledExactlyOnceWith('b');
		// On the person's own hold it is a call like any other
		h.emit(snap([{ ...emergency, state: 'held' }, call('b', 'active')]));
		expect(b.reports.at(-1)).not.toHaveProperty('emergency_call');
		b.action({ action: 'hold', call_id: '' });
		expect(h.host.hold).toHaveBeenLastCalledWith('');
	});

	it('answers, declines, holds and hangs up only matching calls (or active call on empty id)', () => {
		const b = fakeMinimalBridge();
		const h = fakeHost();
		connectDesktop(b.bridge, h.host);
		h.emit(snap([call('a', 'ringing_in'), call('b', 'active')]));
		b.action({ action: 'answer', call_id: 'b' });
		b.action({ action: 'answer', call_id: 'zz' });
		b.action({ action: 'hold', call_id: 'a' });
		b.action({ action: 'hangup', call_id: 'zz' });
		expect(h.host.answer).not.toHaveBeenCalled();
		expect(h.host.hold).not.toHaveBeenCalled();
		expect(h.host.hangup).not.toHaveBeenCalled();

		b.action({ action: 'answer', call_id: 'a' });
		b.action({ action: 'decline', call_id: 'a' });
		b.action({ action: 'hold', call_id: 'b' });
		b.action({ action: 'hold', call_id: '' });
		b.action({ action: 'hangup', call_id: 'b' });
		b.action({ action: 'hangup', call_id: '' });
		expect(h.host.answer).toHaveBeenCalledWith('a');
		expect(h.host.decline).toHaveBeenCalledWith('a');
		expect(h.host.hold).toHaveBeenNthCalledWith(1, 'b');
		expect(h.host.hold).toHaveBeenNthCalledWith(2, '');
		expect(h.host.hangup).toHaveBeenNthCalledWith(1, 'b');
		expect(h.host.hangup).toHaveBeenNthCalledWith(2, '');

		// Empty-id hold/hangup ignored when not in a call
		h.host.hold.mockClear();
		h.host.hangup.mockClear();
		h.emit(snap([]));
		b.action({ action: 'hold', call_id: '' });
		b.action({ action: 'hangup', call_id: '' });
		expect(h.host.hold).not.toHaveBeenCalled();
		expect(h.host.hangup).not.toHaveBeenCalled();
	});

	it('connects extended systems, status, quiet and lifecycle channels and cleans up', async () => {
		const b = fakeExtendedBridge({ quiet: true });
		const h = fakeHost();
		const stop = connectDesktop(b.bridge, h.host);

		await vi.waitFor(() => {
			expect(h.host.onSystems).toHaveBeenCalledOnce();
			expect(h.host.onQuiet).toHaveBeenCalledWith(true);
		});

		b.emitStatus('dnd');
		b.emitStatus('bogus' as UserStatus);
		expect(h.host.onStatusChange).toHaveBeenCalledTimes(1);
		expect(h.host.onStatusChange).toHaveBeenCalledWith('dnd');

		b.emitEvent({ type: 'dnd', quiet: false });
		b.emitEvent({ type: 'resume' });
		expect(h.host.onQuiet).toHaveBeenLastCalledWith(false);
		expect(h.host.onSystemEvent).toHaveBeenCalledWith({ type: 'resume' });

		stop();
		expect(b.allDisconnected()).toBe(true);
	});

	it('says why a call the app asked for did not start, and lets go when stopped', async () => {
		const b = fakeMinimalBridge();
		const h = fakeHost();
		h.host.dial.mockImplementation(() => Promise.reject(new Error('no microphone')));
		const stop = connectDesktop(b.bridge, h.host);
		b.dial({ number: '202', call: true });
		await vi.waitFor(() => expect(h.host.failed).toHaveBeenCalled());
		stop();
		expect(b.connected()).toBe(false);
	});
});
