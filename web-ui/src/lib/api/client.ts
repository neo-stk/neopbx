/**
 * The one way the console talks to the server.
 *
 * - Same-origin paths only.
 * - The CSRF token goes on every request that changes something.
 * - Responses are checked against a schema at the boundary (valibot); a
 *   response that doesn't match is an error, not undefined behaviour later.
 * - 401: the session is gone; go to the login page with a return path.
 * - 403 second_factor_enrolment_required: the session must set up a second
 *   factor first; go to the login page, which does it, with a return path.
 * - 403: the server's sentence, or a plain one ("You don't have
 *   permission ...") when it sends none.
 * - Answers come in one envelope: `{ success: true, data }`, or
 *   `{ success: false, error, code? }` with a translated sentence in
 *   `error` (API-NEEDS.md, openapi.json).
 * - Reads (GET) are retried twice on network errors and 502/503/504;
 *   writes never are.
 */

import * as v from 'valibot';
import { parseDate } from '#lib/i18n/format.ts';
import { tf } from '#lib/i18n/i18n.svelte.ts';
import { link } from '#lib/nav.ts';
import { whenPageMayLeave } from '#lib/state/keep-page.ts';

export class ApiError extends Error {
	readonly status: number;
	readonly code: string | null;
	readonly data: unknown;
	constructor(message: string, status: number, opts: { code?: string | null; data?: unknown } = {}) {
		super(message);
		this.name = 'ApiError';
		this.status = status;
		this.code = opts.code ?? null;
		this.data = opts.data;
	}
	get isPermission(): boolean {
		return this.status === 403;
	}
	get isNetwork(): boolean {
		return this.status === 0;
	}
}

export type Method = 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE';

export interface RequestOptions {
	method?: Method;
	/** JSON body (objects), FormData for uploads, or a file (Blob) sent as it is with its own type */
	body?: unknown;
	/** A list repeats its parameter */
	query?: Record<string, string | number | boolean | readonly string[] | null | undefined>;
	signal?: AbortSignal;
	/** Don't redirect to the login page on 401 (the login page itself) */
	allowAnonymous?: boolean;
	headers?: Record<string, string>;
	/** Let the request finish when the page is left (a small write before navigating away) */
	keepalive?: boolean;
	/**
	 * Whether the request counts as the person's activity for the idle
	 * sign-out. Default: writes do, reads (polls, page data) don't; the
	 * session guard reports keys, clicks and touches itself.
	 */
	activity?: boolean;
	/** Called with the headers of a successful answer (a download's file name) */
	onHeaders?: (headers: Headers) => void;
}

/** Messages the client itself writes, in the console language (English until the strings load) */
export const clientMessages = {
	get permission(): string {
		return tf('errors.no_permission', "You don't have permission to do this. Ask an administrator.");
	},
	get network(): string {
		return tf('errors.network', 'Could not reach the server. Check your connection and try again.');
	},
	get invalid(): string {
		return tf('errors.invalid_response', 'The server sent an answer the console did not expect.');
	},
	/** The server refused the page's CSRF token: the session changed since the page loaded */
	get stale(): string {
		return tf('errors.page_out_of_date', 'This page is out of date. Reload it and try again.');
	},
	/** Has {status} for the code */
	get failed(): string {
		return tf('errors.request_failed', 'Request failed (HTTP {status})');
	}
};

/*
 * A read the server did not answer (no connection, or a proxy whose server
 * is away): the live event socket hears of it, so that whoever asked asks
 * again once it is open (shell/live-events.svelte.ts). Called when a read
 * starts; what it returns is called when the read got no answer.
 */
let watchRead: () => () => void = () => () => undefined;
export function setReadWatcher(fn: () => () => void): void {
	watchRead = fn;
}

let csrfToken = '';
export function setCsrfToken(token: string): void {
	csrfToken = token;
}

/** The CSRF token the requests send, for a write whose answer is a file (fetch of a Blob) */
export function getCsrfToken(): string {
	return csrfToken;
}

/*
 * While the console shows another account (Sign in as), every request
 * says so: a request the server no longer takes as that account (the
 * impersonation ended) is answered with impersonation_ended instead of
 * running as the admin, and the console loads again.
 */
let viewingAs = false;
export function setViewingAs(on: boolean): void {
	viewingAs = on;
}
let onViewingEnded: () => void = () => location.assign(link('/'));
export function setViewingEndedHandler(fn: () => void): void {
	onViewingEnded = fn;
}

type UnauthorizedHandler = (code: string | null) => void;
let onUnauthorized: UnauthorizedHandler = (code) => {
	const here = location.pathname + location.search;
	const qs = new URLSearchParams({ expired: '1', return: here });
	if (code) qs.set('reason', code);
	location.assign(link('/login?' + qs.toString()));
};
export function setUnauthorizedHandler(fn: UnauthorizedHandler): void {
	onUnauthorized = fn;
}

/*
 * The server requires a second factor and the session has none yet (it
 * left the sign-in page before the set-up ended): every request but the
 * set-up's is refused, so the sign-in page takes over and comes back here.
 */
let enrolling = false;
function onEnrolmentRequired(): void {
	if (enrolling) return;
	enrolling = true;
	whenPageMayLeave(() =>
		location.assign(
			link('/login?' + new URLSearchParams({ return: location.pathname + location.search }).toString())
		)
	);
}

const RETRY_STATUS = new Set([0, 502, 503, 504]);

function safePath(path: string, query?: RequestOptions['query']): string {
	if (!path.startsWith('/') || path.startsWith('//') || /[\0\\]/.test(path)) {
		throw new ApiError('Invalid API path', 0);
	}
	const url = new URL(path, location.origin);
	if (url.origin !== location.origin) throw new ApiError('Invalid API path', 0);
	if (query) {
		for (const [k, val] of Object.entries(query)) {
			if (typeof val === 'object' && val) for (const one of val) url.searchParams.append(k, one);
			else if (val !== undefined && val !== null && val !== '') url.searchParams.set(k, String(val));
		}
	}
	return url.pathname + url.search;
}

function errorMessage(status: number, data: unknown): { message: string; code: string | null } {
	const obj = data && typeof data === 'object' ? (data as Record<string, unknown>) : null;
	let message = obj && typeof obj.error === 'string' ? obj.error : '';
	const code = obj && typeof obj.code === 'string' ? obj.code : null;
	// The server refused the page's CSRF token: the session changed since the page loaded
	if (code === 'csrf_invalid') message = clientMessages.stale;
	else if (status === 403 && !message) message = clientMessages.permission;
	if (!message) message = clientMessages.failed.replace('{status}', String(status));
	return { message, code };
}

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

/** Raw request: returns parsed JSON (or text) of a 2xx response, throws ApiError otherwise. */
export async function request(path: string, opts: RequestOptions = {}): Promise<unknown> {
	const method = opts.method ?? 'GET';
	const url = safePath(path, opts.query);
	const headers: Record<string, string> = { Accept: 'application/json', ...opts.headers };
	if (viewingAs) headers['X-NeoPBX-Viewing-As'] = '1';
	if (!(opts.activity ?? method !== 'GET')) headers['X-NeoPBX-Background'] = '1';
	let body: BodyInit | undefined;
	if (method !== 'GET') {
		if (csrfToken) headers['X-CSRF-Token'] = csrfToken;
		if (opts.body instanceof FormData) body = opts.body;
		else if (opts.body instanceof Blob) {
			headers['Content-Type'] = opts.body.type || 'application/octet-stream';
			body = opts.body;
		} else if (opts.body !== undefined) {
			headers['Content-Type'] = 'application/json';
			body = JSON.stringify(opts.body);
		}
	}
	const attempts = method === 'GET' ? 3 : 1;
	const unanswered = method === 'GET' ? watchRead() : () => undefined;
	let last: ApiError | null = null;
	for (let i = 0; i < attempts; i++) {
		if (i > 0) await sleep(300 * 2 ** (i - 1));
		let res: Response;
		try {
			res = await fetch(url, {
				method,
				headers,
				body,
				credentials: 'same-origin',
				signal: opts.signal ?? null,
				keepalive: opts.keepalive ?? false
			});
		} catch (err) {
			if (err instanceof DOMException && err.name === 'AbortError') throw err;
			last = new ApiError(clientMessages.network, 0);
			continue;
		}
		const type = res.headers.get('content-type') ?? '';
		// A body cut off on the way (connection lost, page left) is a network
		// failure, not an empty answer; an unparseable one is no data
		let text: string;
		try {
			text = await res.text();
		} catch {
			last = new ApiError(clientMessages.network, 0);
			continue;
		}
		let data: unknown = text;
		if (type.includes('application/json')) {
			try {
				data = text ? JSON.parse(text) : null;
			} catch {
				data = null;
			}
		}
		if (res.ok) {
			opts.onHeaders?.(res.headers);
			return data;
		}
		const { message, code } = errorMessage(res.status, data);
		last = new ApiError(message, res.status, { code, data });
		if (code === 'impersonation_ended') {
			onViewingEnded();
			throw last;
		}
		if (res.status === 401 && !opts.allowAnonymous) {
			onUnauthorized(code);
			throw last;
		}
		if (code === 'second_factor_enrolment_required' && !opts.allowAnonymous) {
			onEnrolmentRequired();
			throw last;
		}
		if (!RETRY_STATUS.has(res.status)) throw last;
	}
	unanswered();
	throw last ?? new ApiError(clientMessages.network, 0);
}

/** Request and check the response against a schema. */
export async function api<S extends v.GenericSchema>(
	schema: S,
	path: string,
	opts: RequestOptions = {}
): Promise<v.InferOutput<S>> {
	const data = await request(path, opts);
	const parsed = v.safeParse(schema, data);
	if (!parsed.success) {
		const where = parsed.issues[0] ? v.getDotPath(parsed.issues[0]) : '';
		console.error('Unexpected response', method(opts), path, where, parsed.issues[0]?.message);
		throw new ApiError(clientMessages.invalid, 200, { code: 'invalid_response', data });
	}
	return parsed.output;
}

function method(opts: RequestOptions): string {
	return opts.method ?? 'GET';
}

/** An answer that carries nothing the UI reads: `{ success: true }`, with or without data */
export const Ok = v.looseObject({ success: v.literal(true) });

/** The envelope `{ success: true, data: X }`: unwrap X and check it */
export function wrapped<S extends v.GenericSchema>(inner: S): v.GenericSchema<unknown, v.InferOutput<S>> {
	return v.pipe(
		v.looseObject({ success: v.literal(true), data: inner }),
		v.transform((o) => o.data as v.InferOutput<S>)
	);
}

/**
 * An API timestamp (RFC 3339 UTC, "2026-12-02T14:03:05.123Z", or null) as
 * milliseconds since 1970, null when unset, for code that does arithmetic
 * with it.
 */
export const TimeMs = v.pipe(
	v.optional(v.nullable(v.string()), null),
	v.transform((s) => parseDate(s)?.getTime() ?? null)
);

/** A time the API always sends (RFC 3339 UTC), as milliseconds since 1970 */
export const TimeMsSet = v.pipe(
	v.string(),
	v.transform((s) => parseDate(s)?.getTime() ?? 0)
);
