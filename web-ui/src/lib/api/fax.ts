/**
 * Fax (docs/fax.md): /api/fax/boxes (FaxBox, FaxBoxPage), /api/faxes (Fax,
 * FaxPage; POST takes a form with the file), /api/faxes/{id}/document (the
 * PDF), /api/fax/limits (FaxLimits), /api/fax/detection (FaxDetection,
 * FaxDetectionPage), /api/fax/detection/lines (FaxLineDetection) and
 * /api/fax/settings (FaxSettings). Shapes as in openapi.json.
 */

import * as v from 'valibot';
import { Ok, api, wrapped } from './client.ts';
import { allItems } from './pages.ts';
import { pageOf } from './users.ts';

/** What the request may do with a box and its faxes (decision P107), from the same checks the routes run */
export const FaxAllowed = v.object({
	read: v.boolean(),
	send: v.boolean(),
	retry: v.boolean(),
	cancel: v.boolean(),
	delete: v.boolean(),
	unread: v.boolean(),
	forward: v.boolean(),
	/** Off while the box has no printer */
	print: v.optional(v.boolean()),
	/** The box may use more than one printer */
	pick_printer: v.optional(v.boolean()),
	edit: v.boolean()
});
export type FaxAllowed = v.InferOutput<typeof FaxAllowed>;

export const FaxBox = v.object({
	id: v.string(),
	department_id: v.string(),
	name: v.string(),
	kind: v.picklist(['user', 'department', 'shared']),
	extension_id: v.nullable(v.string()),
	/** The person a user's box belongs to; it stays theirs without an extension */
	user_id: v.nullable(v.string()),
	number: v.string(),
	fax_number: v.string(),
	station_id: v.string(),
	header: v.string(),
	mail_to: v.array(v.string()),
	mail_members: v.boolean(),
	member_ids: v.array(v.string()),
	/** The printer received faxes are printed on, null for none */
	printer_id: v.optional(v.nullable(v.string())),
	printer_name: v.optional(v.string()),
	/** The box the server made for a person or a department: it goes with them */
	automatic: v.boolean(),
	unread: v.number(),
	created_at: v.string(),
	updated_at: v.string(),
	allowed: v.optional(FaxAllowed)
});
export type FaxBox = v.InferOutput<typeof FaxBox>;
export const FaxBoxPage = pageOf(FaxBox);
export type FaxBoxPage = v.InferOutput<typeof FaxBoxPage>;

export const FAX_STATUSES = [
	'receiving',
	'received',
	'queued',
	'sending',
	'sent',
	'failed',
	'cancelled'
] as const;
export type FaxStatus = (typeof FAX_STATUSES)[number];

/** How far a fax got (docs/fax.md, Progress) */
export const FAX_STAGES = [
	'queued',
	'retry_wait',
	'dialling',
	'connected',
	'sending',
	'receiving',
	'done',
	'failed',
	'cancelled'
] as const;
export type FaxStage = (typeof FAX_STAGES)[number];

/** The newest print of a fax (docs/fax.md, Printing) */
export const PRINT_STATES = [
	'waiting',
	'sending',
	'printing',
	'printed',
	'failed',
	'unsure',
	'cancelled'
] as const;
export const FaxPrint = v.object({
	state: v.picklist(PRINT_STATES),
	/** Why it is held up or failed, and the same as a sentence in the reader's language */
	reason: v.string(),
	reason_text: v.string(),
	printer_name: v.string(),
	created_at: v.string(),
	finished_at: v.nullable(v.string()),
	/** Its computer has been off for long, and who reads this may print it on another printer */
	elsewhere: v.optional(v.boolean())
});
export type FaxPrint = v.InferOutput<typeof FaxPrint>;

export const Fax = v.object({
	id: v.string(),
	box_id: v.string(),
	box_name: v.string(),
	department_id: v.string(),
	direction: v.picklist(['in', 'out']),
	status: v.picklist(FAX_STATUSES),
	remote_number: v.string(),
	remote_name: v.string(),
	remote_station_id: v.string(),
	subject: v.string(),
	pages: v.number(),
	rate_bps: v.number(),
	ecm: v.boolean(),
	t38: v.boolean(),
	error: v.string(),
	detail: v.string(),
	call_id: v.string(),
	file_bytes: v.number(),
	has_document: v.boolean(),
	cover: v.boolean(),
	attempts: v.number(),
	max_attempts: v.number(),
	next_attempt_at: v.nullable(v.string()),
	sent_by: v.nullable(v.string()),
	read_at: v.nullable(v.string()),
	created_at: v.string(),
	started_at: v.nullable(v.string()),
	finished_at: v.nullable(v.string()),
	stage: v.optional(v.picklist(FAX_STAGES)),
	pages_done: v.optional(v.number()),
	page: v.optional(v.number()),
	/** How far the page is as the server answers, of how long it takes; how long a sent fax still takes (0: not known) */
	page_elapsed_ms: v.optional(v.number()),
	page_estimate_ms: v.optional(v.number()),
	left_ms: v.optional(v.number()),
	/** Whether Send again would go through for this person, from the retry route's own checks (#1576) */
	retryable: v.optional(v.boolean()),
	/** The reason in error as a sentence in the reader's language */
	error_text: v.optional(v.string()),
	print: v.optional(v.nullable(FaxPrint))
});
export type Fax = v.InferOutput<typeof Fax>;
export const FaxPage = pageOf(Fax);
export type FaxPage = v.InferOutput<typeof FaxPage>;

export const FaxLimits = v.object({
	max_upload_bytes: v.number(),
	max_pages: v.number(),
	pdf: v.boolean(),
	types: v.array(v.string()),
	cover_placeholders: v.array(v.string()),
	/** Where faxes may be forwarded by mail (P109): any address, listed domains only, or not at all */
	forward: v.picklist(['any', 'domains', 'off']),
	forward_domains: v.array(v.string()),
	/** How many addresses one forward goes to */
	forward_addresses: v.number()
});
export type FaxLimits = v.InferOutput<typeof FaxLimits>;

export const FaxDetection = v.object({
	did_id: v.string(),
	did_number: v.string(),
	department_id: v.string(),
	box_id: v.string(),
	box_name: v.string(),
	updated_at: v.string(),
	/** The line's last inbound calls looked at, and how many were for this (an entered) number or none */
	last_calls: v.number(),
	last_calls_matched: v.number(),
	last_calls_unmatched: v.number()
});
export type FaxDetection = v.InferOutput<typeof FaxDetection>;
export const FaxDetectionPage = pageOf(FaxDetection);

/** A line whose calls for no entered number listen for fax machines */
export const FaxLineDetection = v.object({
	trunk_id: v.string(),
	trunk_name: v.string(),
	department_id: v.string(),
	box_id: v.string(),
	box_name: v.string(),
	updated_at: v.string(),
	/** The line's last inbound calls looked at, and how many were for this (an entered) number or none */
	last_calls: v.number(),
	last_calls_matched: v.number(),
	last_calls_unmatched: v.number()
});
export type FaxLineDetection = v.InferOutput<typeof FaxLineDetection>;
export const FaxLineDetectionPage = pageOf(FaxLineDetection);

export const FaxSettings = v.object({
	ecm: v.boolean(),
	max_rate_bps: v.number(),
	t38: v.boolean(),
	adapter_t38: v.boolean(),
	resolution: v.picklist(['fine', 'normal']),
	retention_days: v.number(),
	max_upload_bytes: v.number(),
	max_pages: v.number(),
	attempts: v.number(),
	retry_minutes: v.number(),
	detect_seconds: v.number(),
	max_faxes_per_10_minutes: v.number(),
	cover_template: v.string(),
	/** Which newly entered numbers listen for fax machines */
	detect_new_numbers: v.picklist(['all', 'direct', 'off']),
	/** Where faxes may be forwarded by mail (P109), and the limits of forwarding */
	forward: v.picklist(['any', 'domains', 'off']),
	forward_domains: v.array(v.string()),
	forward_addresses: v.number(),
	forwards_per_hour: v.number(),
	/** The backup target faxes are copied to, from which age, and how the last run went */
	archive_target_id: v.string(),
	archive_after_days: v.number(),
	archive_keep: v.boolean(),
	archive: v.object({
		last_run_at: v.nullable(v.string()),
		failed: v.boolean(),
		last_error: v.string(),
		waiting: v.number(),
		without_copy: v.number(),
		copies_not_removed: v.number(),
		removal_error: v.string()
	})
});
export type FaxSettings = v.InferOutput<typeof FaxSettings>;

const DeleteCount = v.object({ deleted: v.number() });

export function listBoxes(
	query: { limit: number; offset: number; mine?: boolean; sendable?: boolean },
	signal?: AbortSignal
): Promise<FaxBoxPage> {
	return api(wrapped(FaxBoxPage), '/api/fax/boxes', {
		query: {
			limit: query.limit,
			offset: query.offset,
			mine: query.mine ? 'true' : undefined,
			sendable: query.sendable ? 'true' : undefined
		},
		signal
	});
}

/**
 * Every box of a query, page by page: a server has a box for every person,
 * so the boxes in reach of an admin are many more than one page holds.
 */
export async function everyBox(
	query: { mine?: boolean; sendable?: boolean } = {},
	signal?: AbortSignal
): Promise<FaxBox[]> {
	const out: FaxBox[] = [];
	for (;;) {
		const page = await listBoxes({ ...query, limit: 500, offset: out.length }, signal);
		out.push(...page.items);
		if (!page.items.length || out.length >= page.total) return out;
	}
}

/** Every box one sees, for pickers */
export function allBoxes(signal?: AbortSignal): Promise<FaxBox[]> {
	return everyBox({}, signal);
}

export interface BoxFields {
	name: string;
	kind: FaxBox['kind'];
	department_id: string;
	extension_id: string;
	number: string;
	fax_number: string;
	station_id: string;
	header: string;
	mail_to: string[];
	mail_members: boolean;
	member_ids: string[];
	/** The printer received faxes are printed on, '' for none */
	printer_id: string;
}

export function createBox(body: BoxFields): Promise<FaxBox> {
	return api(wrapped(FaxBox), '/api/fax/boxes', { method: 'POST', body });
}

export function updateBox(id: string, body: Partial<BoxFields>): Promise<FaxBox> {
	return api(wrapped(FaxBox), `/api/fax/boxes/${encodeURIComponent(id)}`, { method: 'PATCH', body });
}

export function deleteBox(id: string): Promise<unknown> {
	return api(Ok, `/api/fax/boxes/${encodeURIComponent(id)}`, { method: 'DELETE' });
}

export interface FaxQuery {
	box_id?: string;
	direction?: 'in' | 'out';
	status?: string;
	unread?: boolean;
	/** Only the boxes one reads oneself, without what fax.view reaches */
	mine?: boolean;
	limit: number;
	offset: number;
}

export function listFaxes(query: FaxQuery, signal?: AbortSignal): Promise<FaxPage> {
	return api(wrapped(FaxPage), '/api/faxes', {
		query: { ...query, unread: query.unread ? 'true' : undefined, mine: query.mine ? 'true' : undefined },
		signal
	});
}

export interface NewFax {
	box_id: string;
	number: string;
	recipient_name: string;
	subject: string;
	note: string;
	cover: boolean;
	file: File | null;
	/** Several documents in order, in place of file: their pages become one fax */
	files?: File[];
}

function faxForm(fax: NewFax): FormData {
	const form = new FormData();
	form.set('box_id', fax.box_id);
	form.set('number', fax.number);
	form.set('recipient_name', fax.recipient_name);
	form.set('subject', fax.subject);
	form.set('note', fax.note);
	form.set('cover', fax.cover ? 'true' : 'false');
	for (const f of fax.files ?? (fax.file ? [fax.file] : [])) form.append('file', f);
	return form;
}

export function sendFax(fax: NewFax): Promise<Fax> {
	return api(wrapped(Fax), '/api/faxes', { method: 'POST', body: faxForm(fax) });
}

export const FaxPreview = v.object({
	pages: v.number(),
	width: v.number(),
	images: v.array(v.string())
});
export type FaxPreview = v.InferOutput<typeof FaxPreview>;

/** The pages of a fax as the recipient gets them, before it is sent; refuses what sending would */
export function previewFax(fax: NewFax, width: number, signal?: AbortSignal): Promise<FaxPreview> {
	const form = faxForm(fax);
	form.set('width', String(width));
	return api(wrapped(FaxPreview), '/api/faxes/preview', { method: 'POST', body: form, signal });
}

/** A page of a fax as a picture, width pixels wide (120 to 1728) */
export function pageURL(id: string, page: number, width: number): string {
	return `/api/faxes/${encodeURIComponent(id)}/pages/${page}?width=${width}`;
}

export function markUnread(id: string): Promise<Fax> {
	return api(wrapped(Fax), `/api/faxes/${encodeURIComponent(id)}/unread`, { method: 'POST' });
}

export function getFax(id: string): Promise<Fax> {
	return api(wrapped(Fax), `/api/faxes/${encodeURIComponent(id)}`);
}

/** The PDF of a fax: the address a link opens in the browser's viewer */
export function documentURL(id: string, download = false): string {
	return `/api/faxes/${encodeURIComponent(id)}/document${download ? '?download=1' : ''}`;
}

export function markRead(id: string): Promise<Fax> {
	return api(wrapped(Fax), `/api/faxes/${encodeURIComponent(id)}/read`, { method: 'POST' });
}

export function retryFax(id: string): Promise<Fax> {
	return api(wrapped(Fax), `/api/faxes/${encodeURIComponent(id)}/retry`, { method: 'POST' });
}

/** Prints a fax on its box's printer or on another one; one that is on its way there is not printed twice */
export function printFax(id: string, printer?: string): Promise<Fax> {
	return api(wrapped(Fax), `/api/faxes/${encodeURIComponent(id)}/print`, {
		method: 'POST',
		...(printer ? { body: { printer_id: printer } } : {})
	});
}

/** A printer a fax can be printed on, by name only: who reads the fax picks it */
export const FaxPrinterChoice = v.object({ id: v.string(), name: v.string() });
export type FaxPrinterChoice = v.InferOutput<typeof FaxPrinterChoice>;

/** The printers that can take a fax now instead of its box's */
export function otherPrinters(id: string): Promise<FaxPrinterChoice[]> {
	return api(
		wrapped(v.object({ items: v.array(FaxPrinterChoice) })),
		`/api/faxes/${encodeURIComponent(id)}/printers`
	).then((p) => p.items);
}

export function cancelFax(id: string): Promise<Fax> {
	return api(wrapped(Fax), `/api/faxes/${encodeURIComponent(id)}/cancel`, { method: 'POST' });
}

export function deleteFax(id: string): Promise<unknown> {
	return api(Ok, `/api/faxes/${encodeURIComponent(id)}`, { method: 'DELETE' });
}

export function deleteFaxes(ids: string[]): Promise<{ deleted: number }> {
	return api(wrapped(DeleteCount), '/api/faxes/delete', { method: 'POST', body: { ids } });
}

export function getLimits(signal?: AbortSignal): Promise<FaxLimits> {
	return api(wrapped(FaxLimits), '/api/fax/limits', { signal });
}

export function listDetection(signal?: AbortSignal): Promise<FaxDetection[]> {
	return allItems((limit, offset) =>
		api(wrapped(FaxDetectionPage), '/api/fax/detection', { query: { limit, offset }, signal })
	);
}

/** Lets a number take faxes; without a box the server picks it (the person's own or the department's) */
export function setDetection(didId: string, boxId?: string): Promise<FaxDetection> {
	return api(wrapped(FaxDetection), `/api/fax/detection/${encodeURIComponent(didId)}`, {
		method: 'PUT',
		body: boxId ? { box_id: boxId } : {}
	});
}

export function removeDetection(didId: string): Promise<unknown> {
	return api(Ok, `/api/fax/detection/${encodeURIComponent(didId)}`, { method: 'DELETE' });
}

export function listLineDetection(signal?: AbortSignal): Promise<FaxLineDetection[]> {
	return allItems((limit, offset) =>
		api(wrapped(FaxLineDetectionPage), '/api/fax/detection/lines', { query: { limit, offset }, signal })
	);
}

export function setLineDetection(trunkId: string, boxId: string): Promise<FaxLineDetection> {
	return api(wrapped(FaxLineDetection), `/api/fax/detection/lines/${encodeURIComponent(trunkId)}`, {
		method: 'PUT',
		body: { box_id: boxId }
	});
}

export function removeLineDetection(trunkId: string): Promise<unknown> {
	return api(Ok, `/api/fax/detection/lines/${encodeURIComponent(trunkId)}`, { method: 'DELETE' });
}

/** The box a number's fax machines go to */
export const DIDFax = v.object({ box_id: v.string(), box_name: v.string() });
export type DIDFax = v.InferOutput<typeof DIDFax>;

/** A person's own numbers (GET/PUT/DELETE /api/users/{id}/fax) and whether each takes faxes */
export const PersonFax = v.object({
	user_id: v.string(),
	extension_id: v.string(),
	box_id: v.string(),
	box_name: v.string(),
	numbers: v.array(
		v.object({
			did_id: v.string(),
			number: v.string(),
			department_id: v.string(),
			fax_detection: v.nullable(DIDFax)
		})
	)
});
export type PersonFax = v.InferOutput<typeof PersonFax>;

/** Every number that leads straight to the person takes faxes into their own box */
export function setPersonFax(userId: string): Promise<PersonFax> {
	return api(wrapped(PersonFax), `/api/users/${encodeURIComponent(userId)}/fax`, { method: 'PUT' });
}

/** The person's numbers stop taking faxes; the box and its faxes stay */
export function removePersonFax(userId: string): Promise<PersonFax> {
	return api(wrapped(PersonFax), `/api/users/${encodeURIComponent(userId)}/fax`, { method: 'DELETE' });
}

export function getFaxSettings(signal?: AbortSignal): Promise<FaxSettings> {
	return api(wrapped(FaxSettings), '/api/fax/settings', { signal });
}

export function saveFaxSettings(body: Partial<FaxSettings>): Promise<FaxSettings> {
	return api(wrapped(FaxSettings), '/api/fax/settings', { method: 'PATCH', body });
}

export const FaxMailSettings = v.object({
	enabled: v.boolean(),
	host: v.string(),
	port: v.number(),
	security: v.picklist(['tls', 'starttls']),
	username: v.string(),
	password_set: v.boolean(),
	folder: v.string(),
	address: v.string(),
	number_in: v.picklist(['address', 'subject']),
	authserv_id: v.string(),
	secrets: v.boolean(),
	cover: v.boolean(),
	max_per_hour: v.number(),
	poll_seconds: v.number(),
	delete: v.boolean(),
	last_poll_at: v.nullable(v.string()),
	last_error: v.string()
});
export type FaxMailSettings = v.InferOutput<typeof FaxMailSettings>;

/** The body of PATCH /api/fax/mail-to-fax: the fields that change */
export type FaxMailChange = Partial<
	Omit<FaxMailSettings, 'password_set' | 'last_poll_at' | 'last_error'> & { password: string }
>;

export const FaxMailMe = v.object({
	enabled: v.boolean(),
	can_send: v.boolean(),
	address: v.string(),
	personal_address: v.string(),
	number_in: v.picklist(['address', 'subject']),
	box_name: v.string(),
	fax_number: v.string()
});
export type FaxMailMe = v.InferOutput<typeof FaxMailMe>;

const MailboxChecked = v.object({ ok: v.literal(true) });

export function getFaxMail(signal?: AbortSignal): Promise<FaxMailSettings> {
	return api(wrapped(FaxMailSettings), '/api/fax/mail-to-fax', { signal });
}

export function saveFaxMail(body: FaxMailChange): Promise<FaxMailSettings> {
	return api(wrapped(FaxMailSettings), '/api/fax/mail-to-fax', { method: 'PATCH', body });
}

/** Signs in to the stored mailbox; a refusal throws with its code */
export function checkFaxMailbox(): Promise<unknown> {
	return api(wrapped(MailboxChecked), '/api/fax/mail-to-fax/check', { method: 'POST' });
}

export function getMyFaxMail(signal?: AbortSignal): Promise<FaxMailMe> {
	return api(wrapped(FaxMailMe), '/api/fax/mail-to-fax/me', { signal });
}

export function renewMyFaxMailSecret(): Promise<FaxMailMe> {
	return api(wrapped(FaxMailMe), '/api/fax/mail-to-fax/me/secret', { method: 'POST' });
}

/** Mails the fax as PDF to up to ten addresses */
export function forwardFax(id: string, to: string[]): Promise<{ to: string[] }> {
	return api(wrapped(v.object({ to: v.array(v.string()) })), `/api/faxes/${encodeURIComponent(id)}/forward`, {
		method: 'POST',
		body: { to }
	});
}

/** A network printer for faxes; address and username are empty for who may only pick one */
export const FaxPrinter = v.object({
	id: v.string(),
	name: v.string(),
	/** The department whose boxes may print on it, null for all (multi-company mode) */
	department_id: v.nullable(v.string()),
	address: v.string(),
	username: v.string(),
	password_set: v.boolean(),
	model: v.string(),
	two_sided: v.boolean(),
	copies: v.number(),
	/** Why it does not print now, '' for nothing, and the same as a sentence */
	problem: v.string(),
	problem_text: v.string(),
	problem_since: v.nullable(v.string()),
	/** The computer whose desktop app prints on it, '' for one the server reaches itself */
	computer: v.string(),
	seen_at: v.nullable(v.string()),
	waiting: v.number(),
	boxes: v.number(),
	created_at: v.string(),
	updated_at: v.string()
});
export type FaxPrinter = v.InferOutput<typeof FaxPrinter>;
export const FaxPrinterPage = pageOf(FaxPrinter);

/** A printer that announces itself in the server's network */
export const FaxPrinterFound = v.object({
	name: v.string(),
	model: v.string(),
	address: v.string(),
	added: v.boolean()
});
export type FaxPrinterFound = v.InferOutput<typeof FaxPrinterFound>;

/** How a test page went; message are the printer's own words */
export const FaxPrinterTest = v.object({
	printed: v.boolean(),
	reason: v.string(),
	reason_text: v.string(),
	message: v.string(),
	model: v.string(),
	paper: v.string()
});
export type FaxPrinterTest = v.InferOutput<typeof FaxPrinterTest>;

export interface PrinterFields {
	address?: string;
	name?: string;
	username?: string;
	password?: string;
	department_id?: string;
	two_sided?: boolean;
	copies?: number;
}

const printerPath = (id: string) => `/api/fax/printers/${encodeURIComponent(id)}`;

export function listPrinters(signal?: AbortSignal): Promise<FaxPrinter[]> {
	return api(wrapped(FaxPrinterPage), '/api/fax/printers', { query: { limit: 200, offset: 0 }, signal }).then(
		(p) => p.items
	);
}

export function findPrinters(signal?: AbortSignal): Promise<FaxPrinterFound[]> {
	return api(wrapped(v.object({ items: v.array(FaxPrinterFound) })), '/api/fax/printers/found', {
		signal
	}).then((x) => x.items);
}

export function createPrinter(body: PrinterFields): Promise<FaxPrinter> {
	return api(wrapped(FaxPrinter), '/api/fax/printers', { method: 'POST', body });
}

export function updatePrinter(id: string, body: PrinterFields): Promise<FaxPrinter> {
	return api(wrapped(FaxPrinter), printerPath(id), { method: 'PATCH', body });
}

export function deletePrinter(id: string): Promise<unknown> {
	return api(Ok, printerPath(id), { method: 'DELETE' });
}

export function testPrinter(id: string): Promise<FaxPrinterTest> {
	return api(wrapped(FaxPrinterTest), `${printerPath(id)}/test`, { method: 'POST' });
}

/** Trusts the certificate the printer shows now */
export function trustPrinter(id: string): Promise<FaxPrinter> {
	return api(wrapped(FaxPrinter), `${printerPath(id)}/trust`, { method: 'POST' });
}
