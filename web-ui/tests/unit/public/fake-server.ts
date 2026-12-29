/**
 * A fetch that answers the public pages' requests from a queue per
 * address, and keeps what they sent: method, address, body and the CSRF
 * header. An address without a queued answer gets a 404 envelope.
 */
import { vi } from 'vitest';

export interface Sent {
	method: string;
	url: string;
	body: Record<string, unknown> | null;
	file?: File;
	csrf: string | undefined;
	/** The If-Match header, when one was sent */
	ifMatch?: string;
}

export interface Reply {
	status?: number;
	body: unknown;
}

export function fakeServer() {
	const replies: Record<string, Reply[]> = {};
	const sent: Sent[] = [];
	const waiting: { method: string; path: string; done: () => void }[] = [];
	vi.stubGlobal(
		'fetch',
		vi.fn(async (input: string, init?: RequestInit) => {
			const url = new URL(input, 'http://localhost');
			const method = init?.method ?? 'GET';
			const headers = (init?.headers ?? {}) as Record<string, string>;
			sent.push({
				method,
				url: url.pathname + url.search,
				body:
					init?.body && !(init.body instanceof File)
						? (JSON.parse(String(init.body)) as Record<string, unknown>)
						: null,
				...(init?.body instanceof File ? { file: init.body } : {}),
				csrf: headers['X-CSRF-Token'],
				...(headers['If-Match'] ? { ifMatch: headers['If-Match'] } : {})
			});
			for (const w of waiting.splice(0)) {
				if (w.method === method && url.pathname.startsWith(w.path)) w.done();
				else waiting.push(w);
			}
			const next = replies[`${method} ${url.pathname}`]?.shift() ?? {
				status: 404,
				body: { success: false, error: 'not found', code: 'not_found' }
			};
			return new Response(JSON.stringify(next.body), {
				status: next.status ?? 200,
				headers: { 'Content-Type': 'application/json' }
			});
		})
	);
	return {
		sent,
		/** Queue answers for "METHOD /path" */
		reply(route: string, ...r: Reply[]) {
			replies[route] = [...(replies[route] ?? []), ...r];
		},
		/** Settles once a request to "METHOD /path" was sent, at once if one was */
		request(route: string): Promise<void> {
			const [method = '', path = ''] = route.split(' ');
			if (sent.some((s) => s.method === method && s.url.startsWith(path))) return Promise.resolve();
			return new Promise((done) => waiting.push({ method, path, done }));
		},
		/** The bodies sent to "METHOD /path" */
		posted(route: string) {
			const [method, path] = route.split(' ');
			return sent.filter((s) => s.method === method && s.url.startsWith(path!)).map((s) => s.body);
		}
	};
}

/** The envelope of a successful answer */
export const ok = (data?: unknown): Reply => ({
	body: data === undefined ? { success: true } : { success: true, data }
});

/** The envelope of a refusal */
export const fail = (status: number, code: string, error = `server says ${code}`): Reply => ({
	status,
	body: { success: false, error, code }
});

/** GET /api/auth/state */
export const authState = (
	over: {
		setup_needed?: boolean;
		setup_public_url?: boolean;
		signed_in?: boolean;
		must_enrol?: boolean;
		csrf_token?: string;
		password_reset?: boolean;
		passkey_sign_in?: boolean;
		setup_code_required?: boolean;
	} = {}
) =>
	ok({
		setup_needed: false,
		setup_code_required: false,
		signed_in: false,
		must_enrol: false,
		csrf_token: 'csrf-before',
		password_reset: false,
		passkey_sign_in: false,
		...over
	});
