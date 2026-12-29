import { describe, expect, test, vi } from 'vitest';

import { ApiError } from '#lib/api/client.ts';
import { changedFields, clashes, keepEdits, saveOnTop } from '#lib/util/edits.ts';

describe('keepEdits', () => {
	test('takes the fresh values and keeps only the fields the person edited', () => {
		const was = { first_name: 'Ben', email: 'ben@fernhill.example', profile: { ring: 20 } };
		const mine = { first_name: 'Benjamin', email: 'ben@fernhill.example', profile: { ring: 30 } };
		const fresh = { first_name: 'Ben', email: 'b.schulz@fernhill.example', profile: { ring: 20 } };
		expect(keepEdits(fresh, mine, was)).toEqual({
			first_name: 'Benjamin',
			email: 'b.schulz@fernhill.example',
			profile: { ring: 30 }
		});
	});

	test('without edits it is the fresh copy', () => {
		const was = { number: '301' };
		expect(keepEdits({ number: '305' }, { ...was }, was)).toEqual({ number: '305' });
	});
});

test('changedFields and clashes compare by content', () => {
	const was = { name: 'Main', days: ['mon'], zone: '' };
	expect(changedFields({ name: 'Main', days: ['mon', 'tue'], zone: '' }, was)).toEqual({
		days: ['mon', 'tue']
	});
	const mine = { name: 'Front', days: ['tue'], zone: 'Europe/Berlin' };
	expect(clashes({ name: 'Desk', days: ['tue'], zone: '' }, mine, was)).toEqual(['name']);
});

describe('saveOnTop', () => {
	interface Hours {
		week: string;
		holidays: string[];
		version: number;
	}
	/** A server that refuses a save on an older version, as PATCH with If-Match does */
	function server(start: Hours) {
		let now = start;
		const send = vi.fn((mine: Partial<Hours>, version: number) => {
			if (version !== now.version)
				return Promise.reject(new ApiError('changed', 412, { code: 'changed_meanwhile' }));
			now = { ...now, ...mine, version: now.version + 1 };
			return Promise.resolve(now);
		});
		return {
			send,
			get: () => now,
			set: (h: Partial<Hours>) => (now = { ...now, ...h, version: now.version + 1 })
		};
	}
	const valuesOf = ({ week, holidays }: Hours) => ({ week, holidays });
	const start: Hours = { week: '8-17', holidays: [], version: 1 };
	const save = (s: ReturnType<typeof server>, mine: ReturnType<typeof valuesOf>) =>
		saveOnTop({
			record: start,
			mine,
			valuesOf,
			send: (v, r) => s.send(changedFields(v, valuesOf(r)), r.version),
			read: () => Promise.resolve(s.get())
		});

	test('keeps what somebody else saved and puts the change on top', async () => {
		const s = server(start);
		s.set({ holidays: ['2027-01-01'] });
		await expect(save(s, { week: '9-17', holidays: [] })).resolves.toEqual({
			saved: { week: '9-17', holidays: ['2027-01-01'], version: 3 }
		});
	});

	test('asks when both changed the same field, and saves nothing', async () => {
		const s = server(start);
		s.set({ week: '7-16' });
		await expect(save(s, { week: '9-17', holidays: ['2027-01-01'] })).resolves.toEqual({
			fresh: { week: '7-16', holidays: [], version: 2 },
			values: { week: '9-17', holidays: ['2027-01-01'] }
		});
		expect(s.get().week).toBe('7-16');
		expect(s.send).toHaveBeenCalledTimes(1);
	});

	test('passes any other refusal on', async () => {
		const s = server(start);
		s.send.mockRejectedValueOnce(new ApiError('taken', 409, { code: 'number_taken' }));
		await expect(save(s, { week: '9-17', holidays: [] })).rejects.toMatchObject({ code: 'number_taken' });
	});

	test('what moves by itself is nobody’s change', async () => {
		const s = server(start);
		s.set({ week: 'open' });
		const settle = (v: ReturnType<typeof valuesOf>, now: typeof v, was: typeof v) =>
			v.week === was.week ? { ...v, week: now.week } : v;
		const saved = await saveOnTop({
			record: start,
			mine: { week: '8-17', holidays: ['2027-01-01'] },
			valuesOf,
			settle,
			send: (v, r) => s.send(changedFields(v, valuesOf(r)), r.version),
			read: () => Promise.resolve(s.get())
		});
		expect(saved).toEqual({ saved: { week: 'open', holidays: ['2027-01-01'], version: 3 } });
	});
});
