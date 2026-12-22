/**
 * Words of faxes and boxes without DOM: the text of an error code, who
 * reads a box, mail addresses as typed. The list, the reader and the
 * sender of the console and the web caller share faxes.ts, store.svelte.ts
 * and send.svelte.ts. Unit tested in tests/unit/fax.
 */

/** The text keys of the error codes (fax.Fax.error), named literally */
export const ERROR_KEY: Readonly<Record<string, string>> = {
	busy: 'fax.error.busy',
	no_answer: 'fax.error.no_answer',
	unavailable: 'fax.error.unavailable',
	trunks_failed: 'fax.error.trunks_failed',
	call_limit: 'fax.error.call_limit',
	no_route: 'fax.error.no_route',
	barred: 'fax.error.barred',
	blocked: 'fax.error.blocked',
	refused: 'fax.error.refused',
	unknown_number: 'fax.error.unknown_number',
	fax_failed: 'fax.error.fax_failed',
	hung_up: 'fax.error.hung_up',
	timeout: 'fax.error.timeout',
	incomplete: 'fax.error.incomplete',
	no_pages: 'fax.error.no_pages',
	too_large: 'fax.error.too_large',
	no_extension: 'fax.error.no_extension',
	recipient_invalid: 'fax.error.recipient_invalid',
	sender_left: 'fax.error.sender_left',
	cancelled: 'fax.error.cancelled',
	failed: 'fax.error.failed',
	not_a_fax: 'fax.error.not_a_fax',
	negotiation_failed: 'fax.error.negotiation_failed',
	line_dropped: 'fax.error.line_dropped',
	transmission_failed: 'fax.error.transmission_failed',
	document_error: 'fax.error.document_error',
	interrupted: 'fax.error.interrupted',
	maybe_sent: 'fax.error.maybe_sent',
	// The refusals of a number take the texts of the API's refusals.
	number_not_allowed: 'api_errors.fax_number_not_allowed',
	number_unreachable: 'api_errors.fax_number_unreachable',
	recipient_emergency: 'api_errors.fax_recipient_emergency',
	recipient_internal: 'api_errors.fax_recipient_internal'
};

/** The text keys of a fax's stage (fax.Fax.stage), named literally */
export const STAGE_KEY = {
	queued: 'fax.stage.queued',
	retry_wait: 'fax.stage.retry_wait',
	dialling: 'fax.stage.dialling',
	connected: 'fax.stage.connected',
	sending: 'fax.stage.sending',
	receiving: 'fax.stage.receiving',
	done: 'fax.stage.done',
	failed: 'fax.stage.failed',
	cancelled: 'fax.stage.cancelled'
} as const;

/** The text keys of a running fax's page and of its next try */
export const PROGRESS_KEY = {
	pageOf: 'fax.progress.page_of',
	page: 'fax.progress.page',
	retryAt: 'fax.progress.retry_at'
} as const;

/** The text key of why a fax failed, '' when it went well */
export function errorKey(code: string): string {
	if (!code) return '';
	return ERROR_KEY[code] ?? 'fax.error.failed';
}

/** The text keys of who reads a box */
export const KIND_KEY = {
	user: 'fax.kind_user',
	department: 'fax.kind_department',
	shared: 'fax.kind_shared'
} as const;

export const KIND_HINT_KEY = {
	user: 'fax.kind_user_hint',
	department: 'fax.kind_department_hint',
	shared: 'fax.kind_shared_hint'
} as const;

/** Mail addresses from a text: one per line or separated by commas */
export function mailList(text: string): string[] {
	return text
		.split(/[\n,;]+/)
		.map((s) => s.trim())
		.filter(Boolean);
}

/** A box as the lists order it: its kind and name */
interface Sortable {
	id: string;
	kind: 'user' | 'department' | 'shared';
	name: string;
}

function folded(s: string): string {
	return s.normalize('NFD').replace(/\p{M}/gu, '').toLocaleLowerCase();
}

/**
 * The boxes of a list or a picker in the order people look for them:
 * `first` (the box the server chose, or the one in use) on top, then the
 * department and team boxes, and apart the people's own boxes, which a
 * server has one of for every person. Inside each group the boxes keep
 * the order the server answered them in (GET /api/fax/boxes sorts them by
 * name, the same for the API, the command line and every page, #1556), so
 * nothing here sorts names again. With a query, only the boxes whose name
 * holds it (letters without accents, any case), so a person's name finds
 * their box.
 */
export function boxGroups<B extends Sortable>(
	boxes: readonly B[],
	query = '',
	first = ''
): { shared: B[]; people: B[] } {
	const q = folded(query.trim());
	const hit = (b: B) => !q || folded(b.name).includes(q);
	const rank = (b: B) => (b.id === first ? 0 : b.kind === 'department' ? 1 : b.kind === 'shared' ? 2 : 3);
	const sorted = boxes
		.filter(hit)
		.slice()
		// A stable sort by group only: the server's order holds inside each
		.sort((a, b) => rank(a) - rank(b));
	return {
		shared: sorted.filter((b) => b.kind !== 'user' || b.id === first),
		people: sorted.filter((b) => b.kind === 'user' && b.id !== first)
	};
}
