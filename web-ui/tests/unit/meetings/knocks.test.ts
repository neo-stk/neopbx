import { describe, expect, test, vi } from 'vitest';
import type { Knock } from '../../../src/lib/api/meetings.ts';
import { Knocks } from '../../../src/lib/meetings/knocks.svelte.ts';

const knock = (id: string, ...names: string[]): Knock => ({
	meeting_id: id,
	kind: 'personal',
	title: '',
	link: 'l' + id,
	waiting: names.map((name) => ({ id: `${id}-${name}`, name, via: 'browser' as const })),
	count: names.length
});
const event = (k: Knock) => ({ type: 'meeting.knock', knock: k });
const names = (k: Knocks) => k.waiting.map((w) => w.name);

describe('who waits for the meetings of a person', () => {
	test('follows the events of each meeting', () => {
		const k = new Knocks({ list: async () => [], answer: vi.fn() });
		k.event(event(knock('1', 'Mira')));
		k.event(event(knock('2', 'Ben')));
		k.event(event(knock('1', 'Mira', 'Lea')));
		expect(names(k)).toEqual(['Ben', 'Mira', 'Lea']);
		k.event(event(knock('1')));
		expect(names(k)).toEqual(['Ben']);
	});

	test('counts those the server does not name', () => {
		const k = new Knocks({ list: async () => [], answer: vi.fn() });
		k.event(event({ ...knock('1', 'Mira', 'Lea'), count: 40 }));
		k.event(event(knock('2', 'Ben')));
		expect(k.count).toBe(41);
	});

	test('stays closed for who waits already, and shows whoever comes after', () => {
		const k = new Knocks({ list: async () => [], answer: vi.fn() });
		k.event(event(knock('1', 'Mira')));
		k.close();
		expect(names(k)).toEqual([]);
		k.event(event(knock('1', 'Mira', 'Lea')));
		expect(names(k)).toEqual(['Lea']);
	});

	test('reads the list again after an answer, also a refused one', async () => {
		let list = [knock('1', 'Mira', 'Lea')];
		const answer = vi.fn(async (_m: string, p: string) => {
			list = [knock('1', 'Lea')];
			if (p === '1-Lea') {
				list = [];
				throw new Error('gone');
			}
		});
		const k = new Knocks({ list: async () => list, answer });
		await k.load();
		await k.answer(k.waiting[0]!, 'admit');
		expect(answer).toHaveBeenCalledWith('1', '1-Mira', 'admit');
		expect(names(k)).toEqual(['Lea']);
		await expect(k.answer(k.waiting[0]!, 'deny')).rejects.toThrow('gone');
		expect(names(k)).toEqual([]);
	});
});
