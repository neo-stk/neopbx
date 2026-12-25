// @vitest-environment node
import { describe, expect, test } from 'vitest';
import type { ScheduleRange } from '../../../src/lib/api/schedules.ts';
import {
	copyDay,
	groupSets,
	holidayProblem,
	nextSaturday,
	normalHours,
	nextRange,
	overlaps,
	overrideUntil,
	rangeProblem,
	stateTone,
	stretches
} from '../../../src/lib/officehours/hours.ts';

const mon = (start: string, end: string): ScheduleRange => ({ day: 'monday', start, end });

describe('ranges of a week', () => {
	test('a range needs times and a start before its end; 24:00 ends a day', () => {
		expect(rangeProblem(mon('08:00', '17:00'))).toBeNull();
		expect(rangeProblem(mon('13:00', '24:00'))).toBeNull();
		expect(rangeProblem(mon('17:00', '08:00'))).toBe('order');
		expect(rangeProblem(mon('08:00', '08:00'))).toBe('order');
		expect(rangeProblem(mon('8:00', '17:00'))).toBe('format');
		expect(rangeProblem(mon('24:00', '24:00'))).toBe('format');
	});

	test('the later of two overlapping ranges of a day is marked, ranges of other days are not', () => {
		const list = [
			mon('08:00', '12:00'),
			mon('11:00', '13:00'),
			{ day: 'tuesday' as const, start: '11:00', end: '13:00' }
		];
		expect([...overlaps(list)]).toEqual([1]);
		expect(overlaps([mon('08:00', '12:00'), mon('12:00', '13:00')]).size).toBe(0);
	});

	test('copying a day replaces the ranges of the days it goes to and keeps the rest', () => {
		const list = [
			mon('08:00', '12:00'),
			mon('13:00', '17:00'),
			{ day: 'friday' as const, start: '09:00', end: '10:00' },
			{ day: 'sunday' as const, start: '10:00', end: '11:00' }
		];
		const out = copyDay(list, 'monday', ['monday', 'tuesday', 'friday']);
		expect(out.filter((r) => r.day === 'friday')).toEqual([
			{ day: 'friday', start: '08:00', end: '12:00' },
			{ day: 'friday', start: '13:00', end: '17:00' }
		]);
		expect(out.filter((r) => r.day === 'tuesday')).toHaveLength(2);
		expect(out.filter((r) => r.day === 'sunday')).toHaveLength(1);
		expect(out[0]).toEqual(mon('08:00', '12:00'));
	});

	test('a new range follows the last one of its day', () => {
		expect(nextRange([], 'monday', 'hours')).toEqual(mon('08:00', '17:00'));
		expect(nextRange([], 'monday', 'breaks')).toEqual(mon('12:00', '12:30'));
		expect(nextRange([mon('08:00', '12:00')], 'monday', 'hours')).toEqual(mon('13:00', '14:00'));
		expect(nextRange([mon('08:00', '23:30')], 'monday', 'hours')).toEqual(mon('23:00', '24:00'));
	});

	test('the week grid draws open hours and breaks in percent of the day', () => {
		const s = stretches([mon('06:00', '18:00')], [mon('12:00', '12:30')], 'monday');
		expect(s).toEqual([
			{ kind: 'open', left: 25, width: 50 },
			{ kind: 'break', left: 50, width: (30 / 1440) * 100 }
		]);
		expect(stretches([mon('18:00', '06:00')], [], 'monday')).toEqual([]);
	});
});

describe('states and overrides', () => {
	test('each state has its tone', () => {
		expect(stateTone('open')).toBe('good');
		expect(stateTone('closed')).toBe('neutral');
		expect(stateTone('break')).toBe('waiting');
		expect(stateTone('holiday')).toBe('warning');
	});

	test('an override ends after its length, or at the next midnight of the zone', () => {
		const now = new Date('2027-03-03T22:30:00Z'); // 23:30 in Berlin
		expect(overrideUntil('until_changed', now)).toBeNull();
		expect(overrideUntil('hour', now)).toBe('2027-03-03T23:30:00.000Z');
		expect(overrideUntil('hours4', now)).toBe('2027-03-04T02:30:00.000Z');
		expect(overrideUntil('today', now, 'Europe/Berlin')).toBe('2027-03-03T23:00:00.000Z');
		expect(overrideUntil('today', now)).toBe('2027-03-04T00:00:00.000Z');
	});
});

describe('open days', () => {
	const open = (date: string) => ({ name: 'x', date, end_date: '', yearly: false, hours: [] });

	test('a new one is on the next Saturday that has none yet', () => {
		expect(nextSaturday('2026-12-16', [])).toBe('2026-12-19'); // a Wednesday
		expect(nextSaturday('2026-12-19', [])).toBe('2026-12-26'); // a Saturday
		expect(nextSaturday('2026-12-20', [open('2026-12-26'), open('2027-01-02')])).toBe('2027-01-09');
	});

	test('it starts with the hours of the first weekday that has some', () => {
		const tuesday = { day: 'tuesday', start: '09:00', end: '18:00' } as const;
		expect(normalHours([{ day: 'saturday', start: '10:00', end: '12:00' }, tuesday])).toEqual([
			{ start: '09:00', end: '18:00' }
		]);
		expect(normalHours([mon('13:00', '17:00'), mon('08:00', '12:00'), tuesday])).toEqual([
			{ start: '08:00', end: '12:00' },
			{ start: '13:00', end: '17:00' }
		]);
		expect(normalHours([])).toEqual([{ start: '08:00', end: '17:00' }]);
	});
});

describe('holidays', () => {
	test('a holiday needs a name, a date and an end not before it', () => {
		expect(holidayProblem({ name: 'Outing', date: '2027-06-09', end_date: '' })).toBeNull();
		expect(holidayProblem({ name: ' ', date: '2027-06-09', end_date: '' })).toBe('name');
		expect(holidayProblem({ name: 'x', date: '', end_date: '' })).toBe('date');
		expect(holidayProblem({ name: 'x', date: '2027-06-09', end_date: '2027-06-01' })).toBe('end');
	});

	test('public sets are grouped by country, Germany first and its nationwide set before the states', () => {
		const groups = groupSets([
			{ id: 'us', country: 'US', region: '', name: 'United States' },
			{ id: 'de-by', country: 'DE', region: 'BY', name: 'Germany, Bayern' },
			{ id: 'de', country: 'DE', region: '', name: 'Germany, nationwide' },
			{ id: 'at', country: 'AT', region: '', name: 'Austria' }
		]);
		expect(groups.map((g) => g.country)).toEqual(['DE', 'AT', 'US']);
		expect(groups[0]!.sets.map((s) => s.id)).toEqual(['de', 'de-by']);
	});

	test("an Austrian server's sets come first", () => {
		const groups = groupSets(
			[
				{ id: 'de', country: 'DE', region: '', name: 'Germany, nationwide' },
				{ id: 'us', country: 'US', region: '', name: 'United States' },
				{ id: 'at', country: 'AT', region: '', name: 'Austria' },
				{ id: 'ch', country: 'CH', region: '', name: 'Switzerland' }
			],
			'AT'
		);
		expect(groups.map((g) => g.country)).toEqual(['AT', 'CH', 'DE', 'US']);
	});
});
