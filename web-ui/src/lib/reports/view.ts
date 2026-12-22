/**
 * The reports page's logic without a DOM: the view in the address (the
 * report, the period, its filters, the page), the period presets, the
 * query a run sends, which filters a report shows, and how a cell of each
 * column type reads.
 */

import type {
	ColumnType,
	ReportDefinition,
	ReportFilters,
	ReportQuery,
	ReportRow
} from '#lib/api/reports.ts';
import {
	dayKey,
	formatDate,
	formatDateTime,
	formatDuration,
	formatMonth,
	formatNumber,
	formatPercent,
	formatTime,
	formatWeekday,
	shiftDay
} from '#lib/i18n/format.ts';

/** The filters a report may take besides the period, as the query names them */
export const PARAM_NAMES = [
	'department_id',
	'extension_id',
	'queue_id',
	'trunk_id',
	'inbound_rule_id',
	'ring_group_id',
	'ivr_menu_id',
	'direction',
	'outcome',
	'tag',
	'group_by',
	'sla_seconds',
	'short_abandon_seconds',
	'action'
] as const;
export type ParamName = (typeof PARAM_NAMES)[number];

/** Filters whose choices come from GET /api/reports/filters, with the list they read */
export const RECORD_PARAMS: Readonly<Partial<Record<ParamName, Exclude<keyof ReportFilters, 'tags'>>>> = {
	department_id: 'departments',
	extension_id: 'extensions',
	queue_id: 'queues',
	trunk_id: 'trunks',
	inbound_rule_id: 'inbound_rules',
	ring_group_id: 'ring_groups',
	ivr_menu_id: 'ivr_menus'
};

/** Filters a person types: whole seconds, or an audit action */
export const NUMBER_PARAMS: readonly ParamName[] = ['sla_seconds', 'short_abandon_seconds'];

export interface ReportView {
	report: string;
	/** Days as YYYY-MM-DD in the reader's zone, '' for the default */
	from: string;
	to: string;
	params: Partial<Record<ParamName, string>>;
	page: number;
}

const DAY = /^\d{4}-\d{2}-\d{2}$/;
const ID = /^[a-z0-9_]{1,64}$/;

/** The view an address names; what does not read is left out */
export function reportViewFromParams(p: Pick<URLSearchParams, 'get'>): ReportView {
	const day = (name: string) => {
		const v = p.get(name) ?? '';
		return DAY.test(v) ? v : '';
	};
	const report = p.get('report') ?? '';
	const params: Partial<Record<ParamName, string>> = {};
	for (const name of PARAM_NAMES) {
		const v = (p.get(name) ?? '').trim();
		if (v && v.length <= (name === 'tag' ? 200 : 64)) params[name] = v;
	}
	const page = Number.parseInt(p.get('page') ?? '1', 10);
	return {
		report: ID.test(report) ? report : '',
		from: day('from'),
		to: day('to'),
		params,
		page: Number.isFinite(page) && page > 0 ? page : 1
	};
}

/** The address of a view, with only what is set */
export function reportViewSearch(v: ReportView): string {
	const q = new URLSearchParams();
	if (v.report) q.set('report', v.report);
	if (v.from) q.set('from', v.from);
	if (v.to) q.set('to', v.to);
	for (const name of PARAM_NAMES) {
		const value = v.params[name];
		if (value) q.set(name, value);
	}
	if (v.page > 1) q.set('page', String(v.page));
	const s = q.toString();
	return s ? `?${s}` : '';
}

/** The filters a report shows, in the catalogue's order */
export function shownParams(def: ReportDefinition | undefined): ParamName[] {
	if (!def) return [];
	return def.params
		.map((p) => p.name)
		.filter((n): n is ParamName => (PARAM_NAMES as readonly string[]).includes(n));
}

/** The query a run sends: the period in the reader's zone and the filters the report takes */
export function reportQuery(v: ReportView, def: ReportDefinition | undefined, timeZone: string): ReportQuery {
	const q: ReportQuery = {};
	const period = v.from || v.to ? { from: v.from, to: v.to } : periodOf('last_7_days', todayIn(timeZone));
	if (period.from) q.from = period.from;
	if (period.to) q.to = period.to;
	if (timeZone) q.time_zone = timeZone;
	for (const name of shownParams(def)) {
		const value = v.params[name];
		if (value) q[name] = value;
	}
	return q;
}

/** The period presets */
export const PERIODS = [
	'today',
	'yesterday',
	'last_7_days',
	'last_30_days',
	'this_month',
	'last_month'
] as const;
export type Period = (typeof PERIODS)[number];

/** The language keys of the period presets */
export const PERIOD_KEY: Readonly<Record<Period | 'custom', string>> = {
	today: 'reports.period_today',
	yesterday: 'reports.period_yesterday',
	last_7_days: 'reports.period_last_7_days',
	last_30_days: 'reports.period_last_30_days',
	this_month: 'reports.period_this_month',
	last_month: 'reports.period_last_month',
	custom: 'reports.period_custom'
};

/** Today as YYYY-MM-DD in a zone */
export function todayIn(timeZone: string, now: Date = new Date()): string {
	return dayKey(now, timeZone ? { timeZone } : {});
}

/** The days of a preset seen from today */
export function periodOf(preset: Period, today: string): { from: string; to: string } {
	const month = today.slice(0, 7);
	switch (preset) {
		case 'today':
			return { from: today, to: today };
		case 'yesterday': {
			const y = shiftDay(today, -1);
			return { from: y, to: y };
		}
		case 'last_30_days':
			return { from: shiftDay(today, -29), to: today };
		case 'this_month':
			return { from: `${month}-01`, to: today };
		case 'last_month': {
			const first = shiftDay(`${month}-01`, -1).slice(0, 7);
			return { from: `${first}-01`, to: shiftDay(`${month}-01`, -1) };
		}
		default:
			return { from: shiftDay(today, -6), to: today };
	}
}

/** The preset a period is, or 'custom' */
export function presetOf(from: string, to: string, today: string): Period | 'custom' {
	if (!from && !to) return 'last_7_days';
	for (const p of PERIODS) {
		const days = periodOf(p, today);
		if (days.from === from && days.to === to) return p;
	}
	return 'custom';
}

const WEEK = /^(\d{4})-W(\d{2})$/;
const HOUR_PERIOD = /^(\d{4}-\d{2}-\d{2}) (\d{2}):00$/;

/** How a period label reads: a day, an ISO week, a month or an hour of a day */
export function periodText(label: string, weekText: (week: number, year: number) => string): string {
	const w = WEEK.exec(label);
	if (w) return weekText(Number(w[2]), Number(w[1]));
	if (/^\d{4}-\d{2}$/.test(label)) return formatMonth(label);
	const h = HOUR_PERIOD.exec(label);
	if (h) return `${formatDate(h[1] ?? '')} ${hourText(Number(h[2]))}`;
	if (DAY.test(label)) return formatDate(label);
	return label;
}

/** An hour of the day as the reader's clock writes it: "09:00", "9 AM" */
export function hourText(hour: number): string {
	return formatTime(new Date(Date.UTC(2024, 0, 1, hour, 0)), { timeZone: 'UTC', label: false });
}

/** A cell for people, by its column's type; words come translated from the server */
export function cellText(
	type: ColumnType,
	value: string | number | null | undefined,
	words: Readonly<Record<string, string>>,
	weekText: (week: number, year: number) => string
): string {
	if (value === null || value === undefined || value === '') return '';
	switch (type) {
		case 'count':
		case 'seconds':
		case 'minutes':
			return formatNumber(value);
		case 'duration_ms':
			return formatDuration(Number(value) / 1000);
		case 'percent':
			return formatPercent(value, { digits: 1 });
		case 'score':
			return formatNumber(value, { minimumFractionDigits: 1, maximumFractionDigits: 1 });
		case 'time':
			return formatDateTime(value);
		case 'hour':
			return hourText(Number(value));
		case 'weekday':
			// The report counts Monday as 1 and Sunday as 7
			return formatWeekday(Number(value) % 7, { words: true });
		case 'period':
			return periodText(String(value), weekText);
		case 'phone_number':
		case 'word':
			// A call to a help line has a word in place of its number
			return words[String(value)] ?? String(value);
		default:
			return String(value);
	}
}

/** Whether a column's values are numbers, set at the end of the cell */
export function numeric(type: ColumnType): boolean {
	return ['count', 'duration_ms', 'percent', 'seconds', 'minutes', 'score'].includes(type);
}

/** The columns a person reads: every column but the ids */
export function peopleColumns<T extends { key: string }>(columns: readonly T[]): T[] {
	return columns.filter((c) => c.key !== 'call_id' && !c.key.endsWith('_id'));
}

/** A row of the totals for the table: the label goes into the first column without a total */
export function totalsRow(
	totals: ReportRow | null,
	columns: readonly { key: string }[],
	label: string
): ReportRow | null {
	if (!totals) return null;
	const row: ReportRow = { ...totals };
	const first = columns.find((c) => totals[c.key] === null || totals[c.key] === undefined);
	if (first) row[first.key] = label;
	return row;
}

/** Choices of a filter that names records: "201 Clara Fernhill", or the name alone; the tags in use for the tag filter */
export function recordChoices(
	filters: ReportFilters | null,
	name: ParamName
): { value: string; label: string }[] {
	if (name === 'tag') return (filters?.tags ?? []).map((tag) => ({ value: tag, label: tag }));
	const list = RECORD_PARAMS[name];
	if (!filters || !list) return [];
	return filters[list].map((r) => ({ value: r.id, label: r.number ? `${r.number} ${r.name}` : r.name }));
}

/** Groups the catalogue by its groups, in its order */
export function groupedReports(
	defs: readonly ReportDefinition[]
): { group: string; name: string; reports: ReportDefinition[] }[] {
	const out: { group: string; name: string; reports: ReportDefinition[] }[] = [];
	for (const d of defs) {
		let g = out.find((x) => x.group === d.group);
		if (!g) {
			g = { group: d.group, name: d.group_name, reports: [] };
			out.push(g);
		}
		g.reports.push(d);
	}
	return out;
}
