import { beforeEach, describe, expect, it } from 'vitest';
import { waitsForAnother, type DesktopState } from '../../src/bridge.ts';
import { EmergencyQuestion } from '../../src/emergency-question.ts';

const call = (call_id: string) => ({ call_id, number: '201', name: 'Jonas Weber' });
const state = (s: Partial<DesktopState> = {}): DesktopState => ({
	registration: 'registered',
	in_call: false,
	ringing: [],
	...s
});

describe('a call beside an emergency call on another phone system', () => {
	let states: Map<string, DesktopState | null>;
	let asked: { on: string; emergency: boolean; over: AbortSignal; answer: (yes: boolean) => void }[];
	let question: EmergencyQuestion;
	const office = (emergency_call: 'ringing' | 'talking' = 'talking') =>
		state({ in_call: true, emergency_call });
	let now = 0;
	const turn = async () => {
		for (let i = 0; i < 10; i++) await Promise.resolve();
	};

	beforeEach(() => {
		states = new Map([
			['office', office()],
			['branch', state({ ringing: [call('r1')], active_calls: [call('h1')] })],
			['harbour', state({ ringing: [call('r2')] })]
		]);
		asked = [];
		question = new EmergencyQuestion(
			() => states,
			(on, emergency, over) => new Promise((answer) => asked.push({ on, emergency, over, answer })),
			() => now
		);
	});

	it('is taken only after the yes, asked on the page with the emergency call', async () => {
		for (const yes of [true, false]) {
			const may = question.mayTake('branch', 'r1');
			expect(asked.at(-1)!.on).toBe('office');
			asked.at(-1)!.answer(yes);
			expect(await may).toBe(yes);
		}
	});

	it('asks nothing without an emergency call, nor for the page that has it', async () => {
		expect(await question.mayTake('office', '')).toBe(true);
		states.set('office', state({ in_call: true }));
		expect(await question.mayTake('branch', 'r1')).toBe(true);
		states.set('office', null);
		expect(await question.mayTake('branch', '')).toBe(true);
		// One that still rings out is in no report
		expect(await question.mayTake('branch', 'out')).toBe(true);
		expect(asked).toEqual([]);
	});

	it('goes on once the emergency call is over, and drops what is about a call that is gone', async () => {
		for (const [callId, over, goes] of [
			['r1', () => states.set('office', state()), true],
			['', () => states.set('office', null), true],
			['r1', () => states.set('branch', state()), false],
			['h1', () => states.set('branch', state({ ringing: [call('r1')] })), false]
		] as const) {
			const before = new Map(states);
			const may = question.mayTake('branch', callId);
			question.changed();
			expect(asked.at(-1)!.over.aborted).toBe(false);
			over();
			question.changed();
			expect(asked.at(-1)!.over.aborted).toBe(true);
			expect(await may).toBe(goes);
			states = before;
		}
	});

	it('lets a number or a held call wait a minute at most, but answers and emergency numbers always go on', async () => {
		for (const [callId, emergency, after, goes] of [
			['', false, 59_999, true],
			['', false, 60_000, false],
			['h1', false, 60_000, false],
			['r1', false, 300_000, true],
			['', true, 300_000, true]
		] as const) {
			states.set('office', office());
			const may = question.mayTake('branch', callId, emergency);
			now += after;
			states.set('office', state());
			question.changed();
			expect(await may).toBe(goes);
		}
	});

	it('takes no yes that comes once it is over', async () => {
		const may = question.mayTake('branch', 'r1');
		states.set('branch', state());
		question.changed();
		asked[0]!.answer(true);
		expect(await may).toBe(false);
	});

	it('is about the call the person turned to last, and asks once for the same', async () => {
		const first = question.mayTake('branch', 'r1');
		const again = question.mayTake('branch', 'r1');
		await turn();
		expect(asked).toHaveLength(1);
		const later = question.mayTake('harbour', 'r2');
		expect(await Promise.all([first, again])).toEqual([false, false]);
		await turn();
		expect(asked).toHaveLength(2);
		asked[1]!.answer(true);
		expect(await later).toBe(true);
	});

	it('never refuses an emergency number without a word', async () => {
		const call = question.mayTake('branch', 'r1');
		const number = question.mayTake('harbour', '', true);
		expect(await call).toBe(false);
		await turn();
		// Turning to yet another call waits behind it
		const third = question.mayTake('branch', 'h1');
		await turn();
		expect(asked.map((q) => q.emergency)).toEqual([false, true]);
		asked[1]!.answer(true);
		expect(await number).toBe(true);
		await turn();
		expect(asked).toHaveLength(3);
		asked[2]!.answer(false);
		expect(await third).toBe(false);

		// The first one still rings: it goes out at once
		states.set('office', office('ringing'));
		expect(await question.mayTake('branch', '', true)).toBe(true);
		expect(asked).toHaveLength(3);
	});

	it('stays when it can not be asked, but an emergency number goes out', async () => {
		const nowhere = new EmergencyQuestion(
			() => states,
			() => Promise.reject(new Error('no window'))
		);
		expect(await nowhere.mayTake('branch', 'r1')).toBe(false);
		expect(await nowhere.mayTake('branch', '', true)).toBe(true);
	});

	it('never puts the emergency call on hold', () => {
		expect(waitsForAnother(state({ in_call: true, emergency_call: 'talking' }))).toBe(false);
		expect(waitsForAnother(state({ in_call: true }))).toBe(true);
		expect(waitsForAnother(state())).toBe(false);
		expect(waitsForAnother(null)).toBe(false);
	});
});
