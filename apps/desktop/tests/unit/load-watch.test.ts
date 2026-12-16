import { describe, expect, it } from 'vitest';
import { LOAD_RETRIES, LOAD_STUCK_MS, LoadWatch } from '../../src/load-watch.ts';

function watch() {
	const loads: string[] = [];
	const said: string[] = [];
	const timers: Array<{ run: () => void; ms: number; cancelled: boolean }> = [];
	let gaveUp = 0;
	let onItsWay = true;
	const w = new LoadWatch({
		load: (url) => loads.push(url),
		pending: () => onItsWay,
		stuck: (url, attempt) => said.push(`${url} ${attempt}`),
		giveUp: () => gaveUp++,
		later: (run, ms) => {
			const t = { run, ms, cancelled: false };
			timers.push(t);
			return { cancel: () => (t.cancelled = true) };
		}
	});
	const pending = () => timers.filter((t) => !t.cancelled);
	// Lets the newest pending timer run, as the clock would
	const elapse = () => {
		const t = pending().at(-1)!;
		t.cancelled = true;
		t.run();
	};
	return {
		w,
		loads,
		said,
		pending,
		elapse,
		gaveUp: () => gaveUp,
		arrived: () => {
			onItsWay = false;
		}
	};
}

describe('a page the app loads into a system window', () => {
	it('is loaded again when it has not arrived in time, then the system counts as unreachable', () => {
		const s = watch();
		s.w.load('https://pbx.example/phone');
		expect(s.pending()).toHaveLength(1);
		expect(s.pending()[0]!.ms).toBe(LOAD_STUCK_MS);
		for (let i = 0; i < LOAD_RETRIES; i++) s.elapse();
		expect(s.loads).toEqual(Array(LOAD_RETRIES + 1).fill('https://pbx.example/phone'));
		expect(s.gaveUp()).toBe(0);
		s.elapse();
		expect(s.gaveUp()).toBe(1);
		expect(s.said).toEqual([
			'https://pbx.example/phone 1',
			'https://pbx.example/phone 2',
			'https://pbx.example/phone 3'
		]);
		expect(s.pending()).toHaveLength(0);
		expect(s.loads).toHaveLength(LOAD_RETRIES + 1);
	});

	it('that arrives is left alone', () => {
		const s = watch();
		s.w.load('https://pbx.example/phone');
		s.w.settled();
		expect(s.pending()).toHaveLength(0);
		expect(s.w.watching).toBe(false);
		expect(s.loads).toHaveLength(1);
		expect(s.said).toEqual([]);
	});

	it('that arrives on the second try ends the watch', () => {
		const s = watch();
		s.w.load('https://pbx.example/phone');
		s.elapse();
		s.w.settled();
		expect(s.pending()).toHaveLength(0);
		expect(s.loads).toHaveLength(2);
		expect(s.gaveUp()).toBe(0);
	});

	it('replaced by another the app loads: only the newest is watched, with its own tries', () => {
		const s = watch();
		s.w.load('https://pbx.example/phone');
		s.elapse();
		s.w.load('https://pbx.example/faxes');
		expect(s.pending()).toHaveLength(1);
		for (let i = 0; i < LOAD_RETRIES; i++) s.elapse();
		expect(s.gaveUp()).toBe(0);
		expect(s.loads.slice(2)).toEqual(Array(LOAD_RETRIES + 1).fill('https://pbx.example/faxes'));
	});
});

describe('a page the app loaded that ended without arriving', () => {
	it('(replaced by a move inside the page) is not loaded again', () => {
		const s = watch();
		s.w.load('https://pbx.example/phone/fax');
		s.arrived();
		s.elapse();
		expect(s.loads).toEqual(['https://pbx.example/phone/fax']);
		expect(s.said).toEqual([]);
		expect(s.gaveUp()).toBe(0);
		expect(s.pending()).toHaveLength(0);
	});
});
