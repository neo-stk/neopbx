import { describe, expect, it } from 'vitest';
import { QuitQuestion, quitWithPrintouts, type Ask } from '../../src/fax/fax-quit.ts';
import type { T } from '../../src/strings.ts';

const tr: T = (key, vars) => (vars ? `${key} ${JSON.stringify(vars)}` : key);

function asker(answer: number) {
	const asked: Parameters<Ask>[0][] = [];
	const ask: Ask = async (o) => {
		asked.push(o);
		return answer;
	};
	return { ask, asked };
}

describe('quitting while printouts wait', () => {
	it('nothing waits: the app quits without asking', async () => {
		const a = asker(0);
		expect(await quitWithPrintouts(0, tr, a.ask)).toBe(true);
		expect(a.asked).toEqual([]);
	});

	it('printouts wait: asked once, with how many, and Go back first', async () => {
		const a = asker(0);
		expect(await quitWithPrintouts(2, tr, a.ask)).toBe(false);
		expect(a.asked).toEqual([
			{
				message: 'desktop.fax_quit_waiting_other {"count":2}',
				buttons: ['desktop.fax_quit_back', 'desktop.fax_quit_discard'],
				defaultId: 0,
				cancelId: 0
			}
		]);
	});

	it('the printer program could not say how many wait: asked, never taken as none', async () => {
		const a = asker(0);
		expect(await quitWithPrintouts(null, tr, a.ask)).toBe(false);
		expect(a.asked[0]!.message).toBe('desktop.fax_quit_unknown');
		expect(await quitWithPrintouts(null, tr, asker(1).ask)).toBe(true);
	});

	it('the person chooses to discard: the app quits', async () => {
		const a = asker(1);
		expect(await quitWithPrintouts(1, tr, a.ask)).toBe(true);
		expect(a.asked[0]!.message).toBe('desktop.fax_quit_waiting_one');
	});
});

describe('the question at quit in the app', () => {
	function app(answer: number) {
		const a = asker(answer);
		let quits = 0;
		const q = new QuitQuestion(
			() => tr,
			a.ask,
			() => quits++
		);
		const printer = { confirmQuit: (ask: (count: number) => Promise<boolean>) => ask(2) };
		return { q, printer, asked: a.asked, quits: () => quits };
	}

	it('holds the quit while asking, one question however often Quit is chosen meanwhile', async () => {
		const a = app(0);
		expect(a.q.allows(a.printer)).toBe(false);
		expect(a.q.allows(a.printer)).toBe(false);
		await Promise.resolve();
		expect(a.asked).toHaveLength(1);
		await new Promise((r) => setTimeout(r));
		// Go back: the app runs on, and the next Quit asks again
		expect(a.quits()).toBe(0);
		expect(a.q.allows(a.printer)).toBe(false);
		await new Promise((r) => setTimeout(r));
		expect(a.asked).toHaveLength(2);
	});

	it('Quit and discard quits, and that quit goes through', async () => {
		const a = app(1);
		expect(a.q.allows(a.printer)).toBe(false);
		await new Promise((r) => setTimeout(r));
		expect(a.quits()).toBe(1);
		expect(a.q.allows(a.printer)).toBe(true);
	});

	it('the session ends: the quit goes through unasked, also one held while asking', async () => {
		const a = app(0);
		expect(a.q.allows(a.printer)).toBe(false);
		a.q.sessionEnds();
		expect(a.q.allows(a.printer)).toBe(true);
		await new Promise((r) => setTimeout(r));
		expect(a.asked).toHaveLength(1);
		const b = app(0);
		b.q.sessionEnds();
		expect(b.q.allows(b.printer)).toBe(true);
		await new Promise((r) => setTimeout(r));
		expect(b.asked).toEqual([]);
	});

	it('a session end that does not come is taken back: after 30 seconds a Quit asks again', async () => {
		const a = asker(0);
		let now = 1_000;
		const q = new QuitQuestion(() => tr, a.ask, () => undefined, () => now);
		const printer = { confirmQuit: (ask: (count: number) => Promise<boolean>) => ask(2) };
		q.sessionEnds();
		now += 29_000;
		expect(q.sessionEnding).toBe(true);
		expect(q.allows(printer)).toBe(true);
		// A logout another program cancelled: the person quits later, and is asked
		now += 2_000;
		expect(q.sessionEnding).toBe(false);
		expect(q.allows(printer)).toBe(false);
		await new Promise((r) => setTimeout(r));
		expect(a.asked).toHaveLength(1);
	});

	it('without a printer the quit goes through unasked', () => {
		const a = app(0);
		expect(a.q.allows(null)).toBe(true);
		expect(a.asked).toEqual([]);
	});
});
