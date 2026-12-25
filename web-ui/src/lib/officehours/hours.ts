/**
 * Office hours without DOM: checking and editing the ranges of a week,
 * the stretches of a day for the week grid, the tone and words of a
 * state, and when an override that lasts a while ends. The pages wire
 * these up; the server checks everything again.
 */

import {
	DAYS,
	type Day,
	type HoursState,
	type ScheduleOpenDay,
	type ScheduleRange
} from '#lib/api/schedules.ts';
import { dayKey, dayStart, shiftDay, wallClockText } from '#lib/i18n/format.ts';
import { joinParts } from '#lib/i18n/parts.ts';

const CLOCK = /^([01][0-9]|2[0-3]):[0-5][0-9]$/;
const END = /^(([01][0-9]|2[0-3]):[0-5][0-9]|24:00)$/;

/** Minutes after midnight of "HH:MM" */
export function minutes(clock: string): number {
	const [h = 0, m = 0] = clock.split(':').map(Number);
	return h * 60 + m;
}

/** What is wrong with one range: 'format' or 'order', or null */
export function rangeProblem(r: Pick<ScheduleRange, 'start' | 'end'>): 'format' | 'order' | null {
	if (!CLOCK.test(r.start) || !END.test(r.end)) return 'format';
	if (minutes(r.start) >= minutes(r.end)) return 'order';
	return null;
}

/** The indexes of ranges that overlap an earlier range of their day */
export function overlaps(list: readonly ScheduleRange[]): Set<number> {
	const out = new Set<number>();
	list.forEach((r, i) => {
		if (rangeProblem(r)) return;
		list.forEach((o, j) => {
			if (j >= i || o.day !== r.day || rangeProblem(o)) return;
			if (minutes(r.start) < minutes(o.end) && minutes(o.start) < minutes(r.end)) out.add(i);
		});
	});
	return out;
}

/** The ranges of one day, in order */
export function dayRanges(list: readonly ScheduleRange[], day: Day): ScheduleRange[] {
	return list.filter((r) => r.day === day).sort((a, b) => a.start.localeCompare(b.start));
}

/** The week in order of days and times */
export function sortWeek(list: readonly ScheduleRange[]): ScheduleRange[] {
	return [...list].sort(
		(a, b) => DAYS.indexOf(a.day) - DAYS.indexOf(b.day) || a.start.localeCompare(b.start)
	);
}

/** Gives the days in to the ranges of from; their own ranges go */
export function copyDay(list: readonly ScheduleRange[], from: Day, to: readonly Day[]): ScheduleRange[] {
	const source = dayRanges(list, from);
	const kept = list.filter((r) => !to.includes(r.day) || r.day === from);
	const copies = to.filter((d) => d !== from).flatMap((d) => source.map((r) => ({ ...r, day: d })));
	return sortWeek([...kept, ...copies]);
}

/** A new range for a day: after the day's last one, else 08:00 to 17:00 (12:00 to 12:30 for a break) */
export function nextRange(list: readonly ScheduleRange[], day: Day, kind: 'hours' | 'breaks'): ScheduleRange {
	const ranges = dayRanges(list, day);
	const last = ranges[ranges.length - 1];
	if (!last)
		return kind === 'breaks' ? { day, start: '12:00', end: '12:30' } : { day, start: '08:00', end: '17:00' };
	const start = Math.min(minutes(last.end) + 60, 23 * 60);
	const end = Math.min(start + 60, 24 * 60);
	const clock = (m: number) =>
		`${String(Math.floor(m / 60)).padStart(2, '0')}:${String(m % 60).padStart(2, '0')}`;
	return { day, start: clock(start), end: clock(end) };
}

/** What a time field shows for an end: 00:00 at midnight, which the server writes 24:00 */
export const shownEnd = (end: string) => (end === '24:00' ? '00:00' : end);
/** The end a time field means, the other way round */
export const takenEnd = (end: string) => (end === '00:00' ? '24:00' : end);

/** The hours a new open day starts with: those of the first weekday that has some, else 08:00 to 17:00 */
export function normalHours(hours: readonly ScheduleRange[]): ScheduleOpenDay['hours'] {
	const day = DAYS.slice(0, 5).find((d) => dayRanges(hours, d).length);
	const ranges = day ? dayRanges(hours, day) : [nextRange([], 'monday', 'hours')];
	return ranges.map(({ start, end }) => ({ start, end }));
}

/** The weekday of a date (YYYY-MM-DD), 0 for Sunday */
function weekdayOf(date: string): number {
	const [y, mo, d] = date.split('-').map(Number) as [number, number, number];
	return new Date(Date.UTC(y, mo - 1, d)).getUTCDay();
}

/** The next Saturday after today (YYYY-MM-DD) on which no open day starts */
export function nextSaturday(today: string, openDays: readonly ScheduleOpenDay[]): string {
	const weekday = weekdayOf(today);
	let day = shiftDay(today, (6 - weekday + 7) % 7 || 7);
	while (openDays.some((o) => o.date === day)) day = shiftDay(day, 7);
	return day;
}

/** A stretch of a day in the week grid, in percent of the day */
export interface Stretch {
	kind: 'open' | 'break';
	left: number;
	width: number;
}

/**
 * The stretches of a day for the week grid: open ranges, with breaks drawn
 * over them. Ranges that do not read are left out.
 */
export function stretches(
	hours: readonly ScheduleRange[],
	breaks: readonly ScheduleRange[],
	day: Day
): Stretch[] {
	const out: Stretch[] = [];
	for (const [kind, list] of [
		['open', hours],
		['break', breaks]
	] as const) {
		for (const r of dayRanges(list, day)) {
			if (rangeProblem(r)) continue;
			const left = (minutes(r.start) / 1440) * 100;
			out.push({ kind, left, width: ((minutes(r.end) - minutes(r.start)) / 1440) * 100 });
		}
	}
	return out;
}

/** The tone of a state's mark: open is good, a break waits, a holiday warns, closed is neutral */
export function stateTone(state: HoursState): 'good' | 'waiting' | 'warning' | 'neutral' {
	switch (state) {
		case 'open':
			return 'good';
		case 'break':
			return 'waiting';
		case 'holiday':
			return 'warning';
	}
	return 'neutral';
}

/** The language keys of the states */
export const STATE_KEY: Record<HoursState, string> = {
	open: 'officehours.state_open',
	closed: 'officehours.state_closed',
	break: 'officehours.state_break',
	holiday: 'officehours.state_holiday'
};

/** The language keys of the weekdays, Monday first */
export const DAY_KEY: Record<Day, string> = {
	monday: 'officehours.day_monday',
	tuesday: 'officehours.day_tuesday',
	wednesday: 'officehours.day_wednesday',
	thursday: 'officehours.day_thursday',
	friday: 'officehours.day_friday',
	saturday: 'officehours.day_saturday',
	sunday: 'officehours.day_sunday'
};

/** How long an override lasts, as the dialog offers it */
export type OverrideLength = 'until_changed' | 'hour' | 'hours4' | 'today';

/**
 * When an override of a length ends, as RFC 3339; null holds until it is
 * taken back. 'today' ends at the next midnight of the zone (an IANA zone,
 * '' for UTC).
 */
export function overrideUntil(length: OverrideLength, now: Date, zone = ''): string | null {
	switch (length) {
		case 'hour':
			return new Date(now.getTime() + 3600_000).toISOString();
		case 'hours4':
			return new Date(now.getTime() + 4 * 3600_000).toISOString();
		case 'today': {
			// The next midnight on the zone's wall clock.
			const tz = zone || 'UTC';
			const next = dayStart(shiftDay(dayKey(now, { timeZone: tz }), 1), { timeZone: tz });
			return next ? next.toISOString() : null;
		}
	}
	return null;
}

/** Holidays and open days of a schedule's own, checked: a name, a date, an end not before it */
export function holidayProblem(h: {
	name: string;
	date: string;
	end_date: string;
}): 'name' | 'date' | 'end' | null {
	if (!h.name.trim()) return 'name';
	if (!/^\d{4}-\d{2}-\d{2}$/.test(h.date)) return 'date';
	if (h.end_date && (!/^\d{4}-\d{2}-\d{2}$/.test(h.end_date) || h.end_date < h.date)) return 'end';
	return null;
}

/**
 * Public holiday sets by country, the server's country (home) first and
 * the rest by code; within a country the region-less set first, then by
 * name.
 */
export function groupSets<T extends { id: string; country: string; region: string; name: string }>(
	sets: readonly T[],
	home = 'DE'
): { country: string; sets: T[] }[] {
	const by = new Map<string, T[]>();
	for (const s of sets) by.set(s.country, [...(by.get(s.country) ?? []), s]);
	return [...by.entries()]
		.sort(([a], [b]) => (a === home ? -1 : b === home ? 1 : a.localeCompare(b)))
		.map(([country, list]) => ({
			country,
			sets: [...list].sort((a, b) => (a.region ? 1 : 0) - (b.region ? 1 : 0) || a.name.localeCompare(b.name))
		}));
}

type Words = (key: string, values?: Record<string, string>) => string;

/** The ranges of a day in one line: "09:00 to 12:00, 13:00 to 17:00" */
export function rangesText(ranges: readonly Pick<ScheduleRange, 'start' | 'end'>[], t: Words): string {
	return joinParts(
		ranges.map((r) => t('officehours.summary_range', { start: r.start, end: shownEnd(r.end) }))
	);
}

/**
 * A week of office hours in one line, days with the same hours together:
 * "Mon to Thu 08:30 to 17:30, Fri 08:30 to 15:00". day names a weekday
 * (Monday first, 0 to 6) as the reader's language writes it short; t
 * gives the words. Empty when the week has no hours.
 */
export function weekSummary(
	hours: readonly ScheduleRange[],
	day: (index: number) => string,
	t: Words
): string {
	const text = DAYS.map((d) => rangesText(dayRanges(hours, d), t));
	const parts: string[] = [];
	for (let i = 0; i < DAYS.length;) {
		let j = i;
		while (j + 1 < DAYS.length && text[j + 1] === text[i]) j++;
		if (text[i]) {
			const days = i === j ? day(i) : t('officehours.summary_days', { from: day(i), to: day(j) });
			parts.push(`${days} ${text[i]}`);
		}
		i = j + 1;
	}
	return joinParts(parts);
}

/** The weekday and the minute after midnight at an instant on the wall clock of zone (the reader's when empty) */
export function zoneNow(zone: string, at: number = Date.now()): { day: Day; minutes: number } {
	const wall = wallClockText(at, zone);
	return {
		day: DAYS[(weekdayOf(wall.slice(0, 10)) + 6) % 7] ?? 'monday',
		minutes: minutes(wall.slice(11, 16))
	};
}
