/**
 * The event log and the retention of the logs (docs/reports.md): the
 * server's events (GET /api/event-log), their CSV export
 * (/api/event-log/export), the purge (DELETE /api/event-log, server.config
 * and a step-up), and how long the logs are kept (GET and PUT
 * /api/settings/logs). Reading needs log.view. Shapes as in openapi.json
 * (Event, EventPage, EventsPurged, LogSettings).
 */

import * as v from 'valibot';
import { api, wrapped } from './client.ts';
import { pageOf } from './users.ts';

export const LEVELS = ['error', 'warning', 'info'] as const;
export type Level = (typeof LEVELS)[number];
export const SOURCES = [
	'server',
	'asterisk',
	'trunk',
	'certificate',
	'backup',
	'security',
	'reports',
	'updates',
	'storage',
	'failover',
	'accounts'
] as const;

export const ServerEvent = v.object({
	id: v.string(),
	at: v.string(),
	level: v.picklist(LEVELS),
	source: v.string(),
	code: v.string(),
	details: v.record(v.string(), v.string()),
	/** The event's sentence in the console's language */
	message: v.string()
});
export type ServerEvent = v.InferOutput<typeof ServerEvent>;

export const EventPage = pageOf(ServerEvent);
export type EventPage = v.InferOutput<typeof EventPage>;

export interface EventQuery {
	level?: string;
	source?: string;
	search?: string;
	/** RFC 3339 instants */
	from?: string;
	to?: string;
}

export function listEvents(
	query: EventQuery & { limit: number; offset: number },
	signal?: AbortSignal
): Promise<EventPage> {
	return api(wrapped(EventPage), '/api/event-log', { query: { ...query }, signal });
}

/** The address of the CSV of the events; the browser downloads it */
export function eventsExportHref(query: EventQuery): string {
	const q = new URLSearchParams();
	for (const [k, val] of Object.entries(query)) if (val) q.set(k, val);
	const s = q.toString();
	return `/api/event-log/export${s ? `?${s}` : ''}`;
}

export const EventsPurged = v.object({ deleted: v.number() });

export async function purgeEvents(): Promise<number> {
	const r = await api(wrapped(EventsPurged), '/api/event-log', { method: 'DELETE' });
	return r.deleted;
}

export const LogSettings = v.object({
	event_retention_days: v.number(),
	agent_state_retention_days: v.number(),
	report_run_retention_days: v.number(),
	min_days: v.number(),
	max_days: v.number()
});
export type LogSettings = v.InferOutput<typeof LogSettings>;

export function getLogSettings(signal?: AbortSignal): Promise<LogSettings> {
	return api(wrapped(LogSettings), '/api/settings/logs', { signal });
}

// The call record output (docs/call-records.md): /api/settings/call-records,
// /test and /resend, all of it for server.config.

export const CALL_RECORD_MODES = ['file', 'file_per_call', 'socket'] as const;
export const CALL_RECORD_FORMATS = ['csv', 'json'] as const;
const CallRecordError = v.picklist([
	'',
	'folder_failed',
	'connect_failed',
	'tls_failed',
	'plain_refused',
	'address_refused',
	'write_failed'
]);

export const CallRecordOutput = v.object({
	enabled: v.boolean(),
	mode: v.picklist(CALL_RECORD_MODES),
	format: v.picklist(CALL_RECORD_FORMATS),
	fields: v.array(v.string()),
	department_id: v.string(),
	file_name: v.string(),
	max_file_mb: v.number(),
	max_total_mb: v.number(),
	keep_days: v.number(),
	host: v.string(),
	port: v.number(),
	tls: v.boolean(),
	ca_certificate: v.string(),
	allow_plain: v.boolean(),
	available_fields: v.array(v.string()),
	folder: v.string(),
	status: v.object({
		waiting: v.number(),
		dropped: v.number(),
		last_written_at: v.nullable(v.string()),
		last_error: CallRecordError,
		failing_since: v.nullable(v.string())
	})
});
export type CallRecordOutput = v.InferOutput<typeof CallRecordOutput>;
export type CallRecordSettings = Omit<CallRecordOutput, 'available_fields' | 'folder' | 'status'>;

export const CallRecordTest = v.object({ ok: v.boolean(), error: CallRecordError });
export type CallRecordTest = v.InferOutput<typeof CallRecordTest>;

const CALL_RECORDS = '/api/settings/call-records';

export function getCallRecordOutput(signal?: AbortSignal): Promise<CallRecordOutput> {
	return api(wrapped(CallRecordOutput), CALL_RECORDS, { signal });
}

export function saveCallRecordOutput(body: Partial<CallRecordSettings>): Promise<CallRecordOutput> {
	return api(wrapped(CallRecordOutput), CALL_RECORDS, { method: 'PATCH', body });
}

export function testCallRecordOutput(body: Partial<CallRecordSettings>): Promise<CallRecordTest> {
	return api(wrapped(CallRecordTest), `${CALL_RECORDS}/test`, { method: 'POST', body });
}

export function resendCallRecords(): Promise<CallRecordOutput> {
	return api(wrapped(CallRecordOutput), `${CALL_RECORDS}/resend`, { method: 'POST' });
}

export function saveLogSettings(body: {
	event_retention_days?: number;
	agent_state_retention_days?: number;
	report_run_retention_days?: number;
}): Promise<LogSettings> {
	return api(wrapped(LogSettings), '/api/settings/logs', { method: 'PUT', body });
}
