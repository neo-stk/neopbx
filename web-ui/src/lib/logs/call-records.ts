/**
 * The call record output's settings without a DOM (docs/call-records.md):
 * the changes a form sends, moving a field, and why a target takes no
 * records, in words.
 */

import type { CallRecordOutput, CallRecordSettings } from '#lib/api/logs.ts';

/** Why the target takes no records, as language keys */
export const CALL_RECORD_ERROR_KEY: Readonly<Record<string, string>> = {
	folder_failed: 'call_records.err_folder_failed',
	connect_failed: 'call_records.err_connect_failed',
	tls_failed: 'call_records.err_tls_failed',
	plain_refused: 'api_errors.call_records_plain_refused',
	address_refused: 'api_errors.call_records_address_refused',
	write_failed: 'call_records.err_write_failed'
};

/** The settings of an output as a form holds them */
export function settingsOf(o: CallRecordOutput): CallRecordSettings {
	return {
		enabled: o.enabled,
		mode: o.mode,
		format: o.format,
		fields: [...o.fields],
		department_id: o.department_id,
		file_name: o.file_name,
		max_file_mb: o.max_file_mb,
		max_total_mb: o.max_total_mb,
		keep_days: o.keep_days,
		host: o.host,
		port: o.port,
		tls: o.tls,
		ca_certificate: o.ca_certificate,
		allow_plain: o.allow_plain
	};
}

/** The fields with one moved by a step (-1 up, 1 down); the same list at an end */
export function moveField(fields: readonly string[], i: number, step: -1 | 1): string[] {
	const out = [...fields];
	const a = out[i];
	const b = out[i + step];
	if (a === undefined || b === undefined) return out;
	out[i] = b;
	out[i + step] = a;
	return out;
}
