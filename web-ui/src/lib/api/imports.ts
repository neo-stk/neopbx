/**
 * The CSV imports and the changes of several records at once. Every
 * import answers in one shape (ExtensionImport, DIDImport, UserImport in
 * neopbx-server/openapi/openapi.json), and so does every bulk change
 * (BulkChange). The server reads the file; the console only sends it.
 */

import * as v from 'valibot';
import { api, wrapped } from './client.ts';
import type { OutboundCalls, ShowNumber } from './extensions.ts';
import type { ForwardRule, StatusValue } from './forwarding.ts';
import { PasswordLink } from './users.ts';
import { type RecordingTranscripts } from './speech.ts';

export const ImportCell = v.object({
	/** The line of the file the row starts on, the header being 1 */
	row: v.number(),
	/** The column as the file names it */
	column: v.string(),
	code: v.string(),
	error: v.string()
});
export type ImportCell = v.InferOutput<typeof ImportCell>;

const row = { row: v.number(), ok: v.boolean(), id: v.string() };

function importOf<S extends v.GenericSchema>(item: S) {
	return v.object({
		read: v.number(),
		valid: v.number(),
		created: v.number(),
		rows: v.array(item),
		refused: v.array(ImportCell),
		left_out: v.array(ImportCell),
		ignored_columns: v.array(v.string()),
		/** What would refuse the import as a whole, in a check */
		warnings: v.array(v.object({ code: v.string(), error: v.string() })),
		/** The refused rows as a CSV with the reason in a last column, '' for none */
		refused_file: v.string()
	});
}

export const ImportedExtension = v.object({
	...row,
	number: v.string(),
	name: v.string(),
	department: v.string(),
	/** The linked account's name, '' for none */
	person: v.string(),
	dids: v.array(v.string())
});
export type ImportedExtension = v.InferOutput<typeof ImportedExtension>;
export const ExtensionImport = importOf(ImportedExtension);

export const ImportedDID = v.object({
	...row,
	number: v.string(),
	name: v.string(),
	trunk: v.string(),
	department: v.string(),
	destination: v.string()
});
export type ImportedDID = v.InferOutput<typeof ImportedDID>;
export const DIDImport = importOf(ImportedDID);

export const ImportedUser = v.object({
	...row,
	username: v.string(),
	name: v.string(),
	email: v.string(),
	department: v.string(),
	role: v.string(),
	/** Shown this once; null in a check */
	password_link: v.nullable(PasswordLink)
});
export type ImportedUser = v.InferOutput<typeof ImportedUser>;
export const UserImport = importOf(ImportedUser);

export interface ImportRow {
	row: number;
	ok: boolean;
}

export interface ImportAnswer<T extends ImportRow> {
	read: number;
	valid: number;
	created: number;
	rows: T[];
	refused: ImportCell[];
	left_out: ImportCell[];
	ignored_columns: string[];
	warnings: { code: string; error: string }[];
	refused_file: string;
}

/** check only says what would happen; good_rows imports the rows that check out */
export interface ImportMode {
	check?: boolean;
	good_rows?: boolean;
}

function form(file: File): FormData {
	const body = new FormData();
	body.append('file', file);
	return body;
}

export function importExtensions(
	file: File,
	query: ImportMode & { department_id?: string }
): Promise<ImportAnswer<ImportedExtension>> {
	return api(wrapped(ExtensionImport), '/api/extensions/import', {
		method: 'POST',
		query: { ...query },
		body: form(file)
	});
}

export function importDIDs(
	file: File,
	query: ImportMode & { trunk_id?: string; department_id?: string }
): Promise<ImportAnswer<ImportedDID>> {
	return api(wrapped(DIDImport), '/api/dids/import', {
		method: 'POST',
		query: { ...query },
		body: form(file)
	});
}

export function importUsers(
	file: File,
	/** send_mail false: nobody gets their password link by mail */
	query: ImportMode & { department_id?: string; send_mail?: false }
): Promise<ImportAnswer<ImportedUser>> {
	return api(wrapped(UserImport), '/api/users/import', {
		method: 'POST',
		query: { ...query },
		body: form(file)
	});
}

/* ── Several records at once ── */

export const BulkChange = v.object({
	items: v.array(
		v.object({ id: v.string(), name: v.string(), ok: v.boolean(), code: v.string(), error: v.string() })
	),
	valid: v.number(),
	changed: v.number()
});
export type BulkChange = v.InferOutput<typeof BulkChange>;

export interface ExtensionsChange {
	department_id?: string;
	enabled?: boolean;
	outbound_calls?: OutboundCalls;
	show_number?: ShowNumber;
	ring_seconds?: number;
	hide_in_phonebook?: boolean;
	recording_mail?: boolean;
	recording_transcripts?: RecordingTranscripts;
	voicemail_transcripts?: RecordingTranscripts;
	/** What one status does with calls: only what is named changes. Voicemail without an id is each one's own box */
	forwarding?: {
		status: StatusValue;
		no_answer_seconds?: number;
		forward?: Partial<Record<'no_answer' | 'busy' | 'unregistered', ForwardRule>>;
	};
	/** A copy of another extension's greeting; '' the standard one */
	greeting?: { kind: 'unavailable' | 'busy'; from_extension_id: string };
}

/** All or nothing: the error names the extension that cannot take the change */
export function updateExtensions(ids: string[], change: ExtensionsChange): Promise<BulkChange> {
	return api(wrapped(BulkChange), '/api/extensions/bulk/update', {
		method: 'POST',
		body: { ids, ...change }
	});
}

export interface UsersChange {
	enabled?: boolean;
	department_id?: string;
	role?: string;
	/** Out of their other departments */
	move?: boolean;
}

/** All or nothing, as updateExtensions */
export function updateUsers(ids: string[], change: UsersChange): Promise<BulkChange> {
	return api(wrapped(BulkChange), '/api/users/bulk/update', { method: 'POST', body: { ids, ...change } });
}
