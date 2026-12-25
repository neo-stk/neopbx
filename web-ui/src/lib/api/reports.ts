/**
 * Reports (docs/reports.md): the catalogue (GET /api/reports), what the
 * filters offer (/api/reports/filters), a report's rows
 * (GET /api/reports/{id}) and its CSV and PDF export
 * (/api/reports/{id}/export); the scheduled reports
 * (/api/report-schedules, /{id}, /{id}/send, /{id}/runs). Reports need
 * report.view, schedules report.schedule. Shapes as in openapi.json
 * (ReportDefinition, ReportResult, ReportFilters, ReportSchedule,
 * ReportRun).
 */

import * as v from 'valibot';
import { Ok, api, wrapped } from './client.ts';
import { pageOf } from './users.ts';

export const COLUMN_TYPES = [
	'text',
	'count',
	'duration_ms',
	'percent',
	'time',
	'phone_number',
	'hour',
	'weekday',
	'period',
	'seconds',
	'minutes',
	'word',
	'score'
] as const;
export type ColumnType = (typeof COLUMN_TYPES)[number];

export const ReportColumn = v.object({
	key: v.string(),
	label: v.string(),
	type: v.picklist(COLUMN_TYPES)
});
export type ReportColumn = v.InferOutput<typeof ReportColumn>;

export const ReportChoice = v.object({ value: v.string(), label: v.string() });
export type ReportChoice = v.InferOutput<typeof ReportChoice>;

export const ReportParam = v.object({
	name: v.string(),
	label: v.string(),
	choices: v.array(ReportChoice)
});
export type ReportParam = v.InferOutput<typeof ReportParam>;

export const ReportDefinition = v.object({
	id: v.string(),
	group: v.string(),
	group_name: v.string(),
	name: v.string(),
	list: v.boolean(),
	params: v.array(ReportParam),
	columns: v.array(ReportColumn)
});
export type ReportDefinition = v.InferOutput<typeof ReportDefinition>;

export const ReportDefinitionPage = pageOf(ReportDefinition);

/** A cell: text, a number, or null for no value */
export const Cell = v.union([v.string(), v.number(), v.null()]);
export const ReportRow = v.record(v.string(), Cell);
export type ReportRow = v.InferOutput<typeof ReportRow>;

export const ReportResult = v.object({
	report: v.string(),
	name: v.string(),
	from: v.string(),
	to: v.string(),
	time_zone: v.string(),
	note: v.string(),
	columns: v.array(ReportColumn),
	items: v.array(ReportRow),
	totals: v.nullable(ReportRow),
	/** The words of the word columns on this page, by value */
	words: v.record(v.string(), v.string()),
	total: v.number(),
	limit: v.number(),
	offset: v.number()
});
export type ReportResult = v.InferOutput<typeof ReportResult>;

export const ReportNamed = v.object({ id: v.string(), name: v.string(), number: v.string() });
export type ReportNamed = v.InferOutput<typeof ReportNamed>;

export const ReportFilters = v.object({
	departments: v.array(ReportNamed),
	extensions: v.array(ReportNamed),
	queues: v.array(ReportNamed),
	trunks: v.array(ReportNamed),
	ring_groups: v.array(ReportNamed),
	ivr_menus: v.array(ReportNamed),
	/** By name, else by caller pattern, with the number they belong to */
	inbound_rules: v.array(ReportNamed),
	/** The tags call flows gave calls */
	tags: v.array(v.string())
});
export type ReportFilters = v.InferOutput<typeof ReportFilters>;

export const FREQUENCIES = ['hourly', 'daily', 'weekly', 'monthly'] as const;
export type Frequency = (typeof FREQUENCIES)[number];
export const FORMATS = ['csv', 'pdf'] as const;
export type ReportFormat = (typeof FORMATS)[number];

export const ReportRecipient = v.object({ account_id: v.string(), name: v.string(), email: v.string() });
export type ReportRecipient = v.InferOutput<typeof ReportRecipient>;

const TimeOrNull = v.nullable(v.string());

export const ReportSchedule = v.object({
	id: v.string(),
	department_id: v.string(),
	owner_id: v.string(),
	owner_name: v.string(),
	name: v.string(),
	report_id: v.string(),
	params: v.record(v.string(), v.string()),
	format: v.picklist(FORMATS),
	frequency: v.picklist(FREQUENCIES),
	hour: v.number(),
	weekday: v.number(),
	month_day: v.number(),
	time_zone: v.string(),
	enabled: v.boolean(),
	recipients: v.array(ReportRecipient),
	next_run_at: TimeOrNull,
	last_run_at: TimeOrNull,
	last_status: v.string(),
	created_at: v.string(),
	updated_at: v.string()
});
export type ReportSchedule = v.InferOutput<typeof ReportSchedule>;

export const ReportSchedulePage = pageOf(ReportSchedule);
export type ReportSchedulePage = v.InferOutput<typeof ReportSchedulePage>;

export const ReportRun = v.object({
	id: v.string(),
	schedule_id: v.string(),
	kind: v.picklist(['schedule', 'manual']),
	status: v.picklist(['sent', 'failed', 'skipped', 'empty']),
	period_from: v.string(),
	period_to: v.string(),
	row_count: v.number(),
	recipient_count: v.number(),
	error: v.string(),
	/** The names of those who did not get what the others got */
	failed_recipients: v.array(v.string()),
	started_at: v.string(),
	finished_at: TimeOrNull
});
export type ReportRun = v.InferOutput<typeof ReportRun>;

export const ReportRunPage = pageOf(ReportRun);
export type ReportRunPage = v.InferOutput<typeof ReportRunPage>;

/** The parameters of a run as the query names them */
export type ReportQuery = Record<string, string>;

export async function listReports(signal?: AbortSignal): Promise<ReportDefinition[]> {
	const page = await api(wrapped(ReportDefinitionPage), '/api/reports', { query: { limit: 100 }, signal });
	return page.items;
}

export function reportFilters(signal?: AbortSignal): Promise<ReportFilters> {
	return api(wrapped(ReportFilters), '/api/reports/filters', { signal });
}

export function runReport(
	id: string,
	query: ReportQuery,
	page: { limit: number; offset: number },
	signal?: AbortSignal
): Promise<ReportResult> {
	return api(wrapped(ReportResult), `/api/reports/${encodeURIComponent(id)}`, {
		query: { ...query, ...page },
		signal
	});
}

/** The address of a report's file; the browser downloads it */
export function reportExportHref(id: string, query: ReportQuery, format: ReportFormat): string {
	const q = new URLSearchParams({ ...query, format });
	return `/api/reports/${encodeURIComponent(id)}/export?${q.toString()}`;
}

export function listSchedules(signal?: AbortSignal): Promise<ReportSchedulePage> {
	return api(wrapped(ReportSchedulePage), '/api/report-schedules', { query: { limit: 500 }, signal });
}

export interface ScheduleBody {
	name?: string;
	report_id?: string;
	params?: Record<string, string>;
	format?: ReportFormat;
	frequency?: Frequency;
	hour?: number;
	weekday?: number;
	month_day?: number;
	time_zone?: string;
	enabled?: boolean;
	department_id?: string;
	recipient_ids?: string[];
}

export function createSchedule(body: ScheduleBody): Promise<ReportSchedule> {
	return api(wrapped(ReportSchedule), '/api/report-schedules', { method: 'POST', body });
}

export function updateSchedule(id: string, body: ScheduleBody): Promise<ReportSchedule> {
	return api(wrapped(ReportSchedule), `/api/report-schedules/${encodeURIComponent(id)}`, {
		method: 'PATCH',
		body
	});
}

export async function deleteSchedule(id: string): Promise<void> {
	await api(Ok, `/api/report-schedules/${encodeURIComponent(id)}`, { method: 'DELETE' });
}

export function sendSchedule(id: string): Promise<ReportRun> {
	return api(wrapped(ReportRun), `/api/report-schedules/${encodeURIComponent(id)}/send`, { method: 'POST' });
}

export function listRuns(id: string, signal?: AbortSignal): Promise<ReportRunPage> {
	return api(wrapped(ReportRunPage), `/api/report-schedules/${encodeURIComponent(id)}/runs`, {
		query: { limit: 20 },
		signal
	});
}
