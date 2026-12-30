import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { waitsForAnother, type DesktopState } from '../../src/bridge.ts';
import {
	EmergencyQuestion,
	IN_SIGHT_WITHIN_MS,
	QUIET_AFTER_NO_MS,
	SHOWN_WITHIN_MS
} from '../../src/emergency-question.ts';

const call = (call_id: string) => ({ call_id, number: '201', name: 'Jonas Weber' });
const state = (s: Partial<DesktopState> = {}): DesktopState => ({
	registration: 'registered',
	in_call: false,
	ringing: [],
	...s
});

describe('a call beside an emergency call on another phone system', () => {
	let states: Map<string, DesktopState | null>;
	let asked: {
		on: string;
		over: AbortSignal;
		shown: (inSight: boolean) => void;
		answer: (yes: boolean) => void;
	}[];
	/** Whether a page shows the question at once, as a working one does */
	let shows: boolean;
	let question: EmergencyQuestion;
	const office = (emergency_call: 'ringing' | 'talking' = 'talking') =>
		state({ in_call: true, emergency_call });
	const last = () => asked.at(-1)!;
	const settle = () => vi.advanceTimersByTimeAsync(0);
	/** Takes the call with a yes to every question; how many there were */
	const questions = async (callId: string, systemId = 'branch') => {
		const before = asked.length;
		const may = question.mayTake(systemId, callId);
		if (asked.length > before) last().answer(true);
		expect(await may).toBe('go');
		return asked.length - before;
	};

	beforeEach(() => {
		vi.useFakeTimers();
		states = new Map([
			['office', office()],
			['branch', state({ ringing: [call('r1')], active_calls: [call('h1')] })],
			['harbour', state({ ringing: [call('r2')] })]
		]);
		asked = [];
		shows = true;
		question = new EmergencyQuestion(
			() => states,
			(on, shown, over) =>
				new Promise((answer) => {
					asked.push({ on, over, shown, answer });
					if (shows) shown(true);
				})
		);
	});
	afterEach(() => vi.useRealTimers());

	it('is taken only after the yes, asked on the page with the emergency call', async () => {
		for (const said of ['stay', 'go']) {
			await vi.advanceTimersByTimeAsync(QUIET_AFTER_NO_MS);
			const may = question.mayTake('branch', 'r1');
			expect(last().on).toBe('office');
			await vi.advanceTimersByTimeAsync(30_000);
			last().answer(said === 'go');
			expect(await may).toBe(said);
			expect(last().over.aborted).toBe(true);
		}
	});

	it('asks nothing without an emergency call, nor for the page that has it', async () => {
		expect(await question.mayTake('office', '')).toBe('go');
		states.set('office', state({ in_call: true }));
		expect(await question.mayTake('branch', 'r1')).toBe('go');
		states.set('office', null);
		expect(await question.mayTake('branch', '')).toBe('go');
		// One that still rings out is in no report
		expect(await question.mayTake('branch', 'out')).toBe('go');
		expect(asked).toEqual([]);
	});

	it('counts as not asked when the page does not show it within a second, or there is none', async () => {
		shows = false;
		const may = question.mayTake('branch', 'r1');
		await vi.advanceTimersByTimeAsync(SHOWN_WITHIN_MS);
		expect(await may).toBe('unasked');
		expect(last().over.aborted).toBe(true);
		// One that shows it late says so to nobody, and its answer counts no more
		last().shown(true);
		last().answer(true);
		await settle();
		shows = true;
		const next = question.mayTake('branch', 'r1');
		expect(asked).toHaveLength(2);
		last().answer(true);
		expect(await next).toBe('go');

		const nowhere = new EmergencyQuestion(
			() => states,
			() => Promise.reject(new Error('no window'))
		);
		expect(await nowhere.mayTake('branch', 'r1')).toBe('unasked');
	});

	it('waits 20 seconds on a page out of sight, and for ever on one the person sees', async () => {
		shows = false;
		const may = question.mayTake('branch', 'r1');
		last().shown(false);
		await vi.advanceTimersByTimeAsync(IN_SIGHT_WITHIN_MS - 1);
		last().shown(true);
		await vi.advanceTimersByTimeAsync(300_000);
		expect(last().over.aborted).toBe(false);
		// Minimised while it is open
		last().shown(false);
		await vi.advanceTimersByTimeAsync(IN_SIGHT_WITHIN_MS / 2);
		last().shown(false);
		await vi.advanceTimersByTimeAsync(IN_SIGHT_WITHIN_MS / 2);
		expect(await may).toBe('unasked');
		expect(last().over.aborted).toBe(true);
	});

	it('closes on a page that lost its own emergency call while another system still has one', async () => {
		states.set('harbour', office());
		const may = question.mayTake('branch', 'r1');
		expect(last().on).toBe('office');
		states.set('office', state());
		question.changed();
		expect(last().over.aborted).toBe(true);
		expect(await may).toBe('unasked');
		void question.mayTake('branch', 'r1');
		expect(last().on).toBe('harbour');
	});

	it('goes on when the page with the emergency call crashes: that call is over with it', async () => {
		const may = question.mayTake('branch', 'r1');
		states.set('office', null);
		question.changed();
		expect(await may).toBe('go');
	});

	it('goes on once the emergency call is over, and drops what is about a call that is gone', async () => {
		for (const [callId, over, said] of [
			['r1', () => states.set('office', state()), 'go'],
			['', () => states.set('office', null), 'go'],
			['r1', () => states.set('branch', state()), 'stay'],
			['h1', () => states.set('branch', state({ ringing: [call('r1')] })), 'stay']
		] as const) {
			const before = new Map(states);
			const may = question.mayTake('branch', callId);
			question.changed();
			expect(last().over.aborted).toBe(false);
			over();
			question.changed();
			expect(last().over.aborted).toBe(true);
			// A yes that comes now counts no more
			last().answer(true);
			expect(await may).toBe(said);
			states = before;
		}
	});

	it('lets a number or a held call wait a minute at most, but answers whenever', async () => {
		for (const [callId, after, said] of [
			['', 59_999, 'go'],
			['', 60_000, 'stay'],
			['h1', 60_000, 'stay'],
			['r1', 300_000, 'go']
		] as const) {
			states.set('office', office());
			const may = question.mayTake('branch', callId);
			await vi.advanceTimersByTimeAsync(after);
			states.set('office', state());
			question.changed();
			expect(await may).toBe(said);
		}
	});

	it('shows one question at a time, about the call the person turned to last', async () => {
		const first = question.mayTake('branch', 'r1');
		const again = question.mayTake('branch', 'r1');
		const later = question.mayTake('harbour', 'r2');
		expect(await Promise.all([first, again])).toEqual(['stay', 'stay']);
		// The page shows it once and comes to the front once, however often others ask
		expect(asked).toHaveLength(1);
		expect(last().over.aborted).toBe(false);
		last().answer(true);
		expect(await later).toBe('go');
	});

	it('asks nothing for the same page for a few seconds after a no', async () => {
		const first = question.mayTake('branch', 'r1');
		last().answer(false);
		expect(await first).toBe('stay');
		await vi.advanceTimersByTimeAsync(QUIET_AFTER_NO_MS - 1);
		expect(await question.mayTake('branch', 'h1')).toBe('unasked');
		expect(asked).toHaveLength(1);
		void question.mayTake('harbour', 'r2');
		expect(asked).toHaveLength(2);
		last().answer(true);
		await vi.advanceTimersByTimeAsync(1);
		void question.mayTake('branch', 'h1');
		expect(asked).toHaveLength(3);
	});

	it('asks once about a call while the same emergency call lasts', async () => {
		expect(await questions('h1')).toBe(1);
		question.changed();
		expect(await questions('h1')).toBe(0);
		// Another call is another question
		expect(await questions('r1')).toBe(1);

		// A dialled one, known by its id once somebody answers; a call that rings meanwhile is not it
		expect(await questions('')).toBe(1);
		states.set('branch', state({ ringing: [call('r9')], active_calls: [call('h1')] }));
		question.changed();
		states.set('branch', state({ active_calls: [call('h1'), call('r9'), call('d1')] }));
		question.changed();
		expect(await questions('d1')).toBe(0);
		expect(await questions('r9')).toBe(1);
		expect(await questions('')).toBe(1);

		// A new emergency call asks again
		states.set('office', state());
		question.changed();
		states.set('office', office());
		question.changed();
		expect(await questions('h1')).toBe(1);
	});

	it('counts a yes on the phone system of its call only, where another one has the same id', async () => {
		states.set('harbour', state({ active_calls: [call('h1')] }));
		expect(await questions('h1')).toBe(1);
		expect(await questions('h1', 'harbour')).toBe(1);
		expect(await questions('h1')).toBe(0);
	});

	it('counts a yes beside the emergency call it was given for only', async () => {
		states.set('office', office('ringing'));
		expect(await questions('h1')).toBe(1);
		// One on another phone system is answered first
		states.set('harbour', office());
		question.changed();
		expect(await questions('h1')).toBe(1);
		expect(last().on).toBe('harbour');
	});

	it('forgets the yes to a dialled number with the emergency call', async () => {
		expect(await questions('')).toBe(1);
		states.set('office', state());
		question.changed();
		states.set('office', office());
		question.changed();
		states.set('branch', state({ active_calls: [call('h1'), call('d1')] }));
		question.changed();
		expect(await questions('d1')).toBe(1);
	});

	it('goes when the person dials an emergency number, and the other call is not taken', async () => {
		const may = question.mayTake('branch', 'r1');
		question.numberDialled('harbour');
		expect(await may).toBe('stay');
		expect(last().over.aborted).toBe(true);
	});

	it('never puts the emergency call on hold', () => {
		expect(waitsForAnother(state({ in_call: true, emergency_call: 'talking' }))).toBe(false);
		expect(waitsForAnother(state({ in_call: true }))).toBe(true);
		expect(waitsForAnother(state())).toBe(false);
		expect(waitsForAnother(null)).toBe(false);
	});
});
