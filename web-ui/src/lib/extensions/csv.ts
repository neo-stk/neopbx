/**
 * Extensions as CSV, in the column layout of 3CX's user export and bulk
 * import (V20), so a list from 3CX reads and a list from here opens in
 * 3CX's tools: Number, FirstName, LastName, EmailAddress, OutboundCallerID,
 * DID (several joined with ":"), Department and Disabled (1 or 0). Four
 * columns of NeoPBX's own follow: OutboundCalls, EmergencyCallerID,
 * RingSeconds and ShowNumber. Other 3CX columns (phones, voicemail, BLF keys) are read
 * past and named in the preview. Pure, unit tested.
 */

import {
	SHOW_NUMBER,
	type DID,
	type Extension,
	type NewExtension,
	type OutboundCalls,
	type ShowNumber
} from '#lib/api/extensions.ts';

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
	'ShowNumber'
] as const;

/** Columns the import reads */
export const READ_COLUMNS: readonly string[] = EXPORT_COLUMNS;

/** The most rows one import takes; the server takes 500 extensions per request */
export const MAX_ROWS = 500;

/**
 * Reads CSV text: fields split by commas (or semicolons, when the first
 * line has them and no comma, as spreadsheets in many languages write),
 * quotes around fields with "" for a quote, line ends \n or \r\n. A byte
 * order mark at the start is dropped; empty lines are skipped.
 */
export function parseCsv(text: string): string[][] {
	const src = text.charCodeAt(0) === 0xfeff ? text.slice(1) : text;
	const firstLine = src.split(/\r?\n/, 1)[0] ?? '';
	const sep = !firstLine.includes(',') && firstLine.includes(';') ? ';' : ',';
	const rows: string[][] = [];
	let row: string[] = [];
	let field = '';
	let quoted = false;
	let i = 0;
	const endRow = () => {
		row.push(field);
		field = '';
		if (row.length > 1 || row[0] !== '') rows.push(row);
		row = [];
	};
	while (i < src.length) {
		const c = src.charAt(i);
		if (quoted) {
			if (c === '"') {
				if (src[i + 1] === '"') {
					field += '"';
					i += 2;
					continue;
				}
				quoted = false;
			} else field += c;
			i++;
			continue;
		}
		if (c === '"' && field === '') quoted = true;
		else if (c === sep) {
			row.push(field);
			field = '';
		} else if (c === '\n') endRow();
		else if (c === '\r' && src[i + 1] === '\n') {
			endRow();
			i++;
		} else field += c;
		i++;
	}
	if (field !== '' || row.length) endRow();
	return rows;
}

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

/** The text a textCell holds: the single quote it put in front comes off */
export function untext(cell: string): string {
	return cell.startsWith("'") && FORMULA.test(cell) ? cell.slice(1) : cell;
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
			x.show_number
		]);
	}
	return toCsv(rows);
}

/** The digits of a number as written in 3CX ("+49 30 23125001" → "493023125001") */
function digits(s: string): string {
	return s.replace(/\D/g, '');
}

/**
 * A phone number as 3CX writes it, in E.164 where it can be read so:
 * spaces, dashes and brackets go, and 00 at the start becomes +. A number
 * without a country code stays as written; the server's check refuses it.
 */
export function e164(s: string): string {
	const t = s.trim().replace(/[\s\-()/.]/g, '');
	if (t.startsWith('00')) return `+${t.slice(2)}`;
	return t;
}

/**
 * The DID a 3CX DID entry means: the exact number in E.164, or, for an
 * entry 3CX keeps as a mask ("*4930…") or without the country code, the
 * one DID whose number ends in its digits. null when none or more than
 * one fit.
 */
export function matchDID(entry: string, dids: readonly DID[]): DID | null {
	const want = digits(entry).replace(/^0+/, '');
	if (want.length < 3) return null;
	const exact = dids.filter((d) => digits(d.number) === want);
	if (exact.length === 1) return exact[0] ?? null;
	const ending = dids.filter((d) => digits(d.number).endsWith(want));
	return ending.length === 1 ? (ending[0] ?? null) : null;
}

export type RowProblem =
	| { code: 'no_number' }
	| { code: 'no_name' }
	| { code: 'department_unknown'; name: string }
	| { code: 'did_unknown'; entry: string }
	| { code: 'outbound_calls_unknown'; value: string }
	| { code: 'show_number_unknown'; value: string };

export interface ImportRow {
	/** The line in the file, counted from 1 with the header */
	line: number;
	item: NewExtension;
	/** The department's name, for the preview */
	department: string;
	/** The linked account's name, '' for none */
	person: string;
	/** DIDs the row names that exist, to point at the new extension */
	dids: DID[];
	/** What keeps the row out (a missing number or name) or what is left out of it (an unknown DID) */
	problems: RowProblem[];
	/** False when a problem keeps the row out */
	usable: boolean;
}

export interface ImportContext {
	/** Departments by id and name; the default one takes rows without a Department */
	departments: readonly { id: string; name: string }[];
	defaultDepartment: string;
	/** Accounts by address, lower case; matched to EmailAddress */
	accounts: ReadonlyMap<string, { id: string; name: string }>;
	dids: readonly DID[];
}

export interface ImportPlan {
	rows: ImportRow[];
	/** Columns of the file the import does not read */
	ignored: string[];
	/** The file has no Number column */
	noNumberColumn: boolean;
	/** More rows than one import takes; the rest is left out */
	cut: boolean;
}

const yes = (s: string) => ['1', 'true', 'yes', 'y'].includes(s.trim().toLowerCase());

/** Reads a parsed file into the extensions it would make */
export function planImport(table: readonly (readonly string[])[], ctx: ImportContext): ImportPlan {
	const [header = [], ...body] = table;
	const col = new Map(header.map((h, i) => [h.trim(), i]));
	const get = (r: readonly string[], name: string) => {
		const i = col.get(name);
		return i === undefined ? '' : (r[i] ?? '').trim();
	};
	/** A column Export CSV writes with textCell */
	const text = (r: readonly string[], name: string) => untext(get(r, name));
	const ignored = header.map((h) => h.trim()).filter((h) => h && !READ_COLUMNS.includes(h));
	const byName = new Map(ctx.departments.map((d) => [d.name.trim().toLowerCase(), d]));
	const defaultName = ctx.departments.find((d) => d.id === ctx.defaultDepartment)?.name ?? '';
	const rows: ImportRow[] = body.slice(0, MAX_ROWS).map((r, i) => {
		const problems: RowProblem[] = [];
		const number = get(r, 'Number');
		if (!number) problems.push({ code: 'no_number' });
		const email = text(r, 'EmailAddress').toLowerCase();
		const account = email ? ctx.accounts.get(email) : undefined;
		const name = `${text(r, 'FirstName')} ${text(r, 'LastName')}`.trim() || account?.name || '';
		if (!name) problems.push({ code: 'no_name' });
		let departmentId = ctx.defaultDepartment;
		let department = defaultName;
		const deptName = text(r, 'Department');
		if (deptName) {
			const d = byName.get(deptName.toLowerCase());
			if (d) {
				departmentId = d.id;
				department = d.name;
			} else problems.push({ code: 'department_unknown', name: deptName });
		}
		const item: NewExtension = { number, name, department_id: departmentId };
		if (account) item.account_id = account.id;
		const callerId = get(r, 'OutboundCallerID');
		if (callerId) item.outbound_caller_id = e164(callerId);
		const emergency = get(r, 'EmergencyCallerID');
		if (emergency) item.emergency_caller_id = e164(emergency);
		const disabled = get(r, 'Disabled');
		if (disabled) item.enabled = !yes(disabled);
		const outbound = get(r, 'OutboundCalls').toLowerCase();
		if (outbound) {
			if (['all', 'national', 'internal'].includes(outbound)) item.outbound_calls = outbound as OutboundCalls;
			else problems.push({ code: 'outbound_calls_unknown', value: outbound });
		}
		const show = get(r, 'ShowNumber').toLowerCase();
		if (show) {
			if ((SHOW_NUMBER as readonly string[]).includes(show)) item.show_number = show as ShowNumber;
			else problems.push({ code: 'show_number_unknown', value: show });
		}
		const ring = Number(get(r, 'RingSeconds'));
		if (get(r, 'RingSeconds') && Number.isInteger(ring)) item.ring_seconds = ring;
		const dids: DID[] = [];
		for (const entry of get(r, 'DID').split(':')) {
			if (!entry.trim()) continue;
			const d = matchDID(entry, ctx.dids);
			if (d) dids.push(d);
			else problems.push({ code: 'did_unknown', entry: entry.trim() });
		}
		const usable = !problems.some((p) => p.code !== 'did_unknown');
		return { line: i + 2, item, department, person: account?.name ?? '', dids, problems, usable };
	});
	return { rows, ignored, noNumberColumn: !col.has('Number'), cut: body.length > MAX_ROWS };
}
