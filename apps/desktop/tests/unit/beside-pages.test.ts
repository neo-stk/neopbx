import { beforeEach, describe, expect, it, vi } from 'vitest';
import { BesidePages } from '../../src/beside-pages.ts';
import type { BesideQuestion } from '../../src/bridge.ts';

describe('the question on its way to the page with the emergency call', () => {
	let told: [string, BesideQuestion | null][];
	let pages: BesidePages;
	let there: boolean;
	const bringForward = vi.fn();
	const shown = vi.fn();

	beforeEach(() => {
		told = [];
		there = true;
		bringForward.mockClear();
		shown.mockClear();
		pages = new BesidePages({
			tell: (id, question) => {
				told.push([id, question]);
				return there;
			},
			bringForward
		});
	});

	it('brings the page to the front once it has the question, and only once', async () => {
		const yes = pages.ask('office', shown, new AbortController().signal);
		const id = pages.question('office')!.id;
		expect(told).toEqual([['office', { id }]]);
		expect(bringForward).not.toHaveBeenCalled();
		pages.shown('office', id, false);
		pages.shown('office', id, true);
		expect(shown.mock.calls).toEqual([[false], [true]]);
		expect(bringForward.mock.calls).toEqual([['office']]);
		pages.answer('office', id, true);
		expect(await yes).toBe(true);
	});

	it('hears only the page that was asked, and only about the open question', async () => {
		const first = new AbortController();
		const over = pages.ask('office', shown, first.signal);
		const old = pages.question('office')!.id;
		first.abort();
		expect(await over).toBe(false);
		expect(told.at(-1)).toEqual(['office', null]);
		expect(pages.question('office')).toBeNull();

		const said = vi.fn();
		void pages.ask('office', shown, new AbortController().signal).then(said);
		const id = pages.question('office')!.id;
		expect(pages.question('branch')).toBeNull();
		pages.shown('branch', id, true);
		pages.shown('office', old, true);
		pages.answer('branch', id, true);
		pages.answer('office', old, true);
		pages.answer('office', String(id), true);
		await Promise.resolve();
		expect([shown.mock.calls, bringForward.mock.calls, said.mock.calls]).toEqual([[], [], []]);
		// Anything but true is no yes
		pages.answer('office', id, 'yes');
		await vi.waitFor(() => expect(said).toHaveBeenCalledWith(false));
	});

	it('fails at once without a page', async () => {
		there = false;
		await expect(pages.ask('office', shown, new AbortController().signal)).rejects.toThrow('no page');
	});
});
