/**
 * Extensions as CSV, in the column layout of 3CX's user export and bulk
 * import (V20), so a list from here opens in 3CX's tools and reads back
 * through Import CSV (the server's csvfile package): Number, FirstName,
 * LastName, EmailAddress, OutboundCallerID, DID (several joined with ":"),
 * Department and Disabled (1 or 0). Four columns of NeoPBX's own follow:
 * OutboundCalls, EmergencyCallerID, RingSeconds and ShowNumber, then 3CX's
 * HideInPhonebook (1 or 0). Pure, unit tested.
 */

import type { Extension } from '#lib/api/extensions.ts';

/** The columns the export writes, in this order */
export const EXPORT_COLUMNS = [
	'Number',
	'FirstName',
	'LastName',
	'EmailAddress',
	'OutboundCallerID',
	'DID',
	'Department',
	'Disabled',
	'OutboundCalls',
	'EmergencyCallerID',
	'RingSeconds',
	'ShowNumber',
	'HideInPhonebook'
] as const;

/** One field for CSV: quoted when it holds a separator, a quote or a line end */
function cell(value: string): string {
	return /[",;\r\n]/.test(value) ? `"${value.replace(/"/g, '""')}"` : value;
}

/** Writes rows as CSV with \r\n line ends, as spreadsheets expect */
export function toCsv(rows: readonly (readonly string[])[]): string {
	return rows.map((r) => r.map(cell).join(',')).join('\r\n') + '\r\n';
}

/** Starts with a character a spreadsheet reads as a formula, after any single quotes */
const FORMULA = /^'*[=+\-@\t\r]/;

/**
 * A text cell a spreadsheet opens as text, as the server's exports write
 * it (exportfile.Text): a text that would start a formula gets a single
 * quote in front. Only for names and addresses; numbers in E.164 start
 * with "+" and stay as they are.
 */
export function textCell(value: string): string {
	return FORMULA.test(value) ? `'${value}` : value;
}

/** Splits a name into a first name and the rest, as 3CX keeps them */
export function splitName(name: string): [string, string] {
	const n = name.trim().replace(/\s+/g, ' ');
	const at = n.indexOf(' ');
	return at === -1 ? [n, ''] : [n.slice(0, at), n.slice(at + 1)];
}

export interface ExportContext {
	departmentName: (id: string) => string;
	/** The account's address, '' when not known */
	email: (accountId: string) => string;
	/** The DIDs that lead to the extension */
	dids: (extensionId: string) => string[];
}

/** The export of extensions, with the header row */
export function extensionsCsv(list: readonly Extension[], ctx: ExportContext): string {
	const rows: string[][] = [[...EXPORT_COLUMNS]];
	for (const x of list) {
		const [first, last] = splitName(x.name);
		rows.push([
			x.number,
			textCell(first),
			textCell(last),
			textCell(x.account_id ? ctx.email(x.account_id) : ''),
			x.outbound_caller_id,
			ctx.dids(x.id).join(':'),
			textCell(ctx.departmentName(x.department_id)),
			x.enabled ? '0' : '1',
			x.outbound_calls,
			x.emergency_caller_id,
			String(x.ring_seconds),
			x.show_number,
			x.hide_in_phonebook ? '1' : '0'
		]);
	}
	return toCsv(rows);
}
