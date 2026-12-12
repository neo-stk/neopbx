/**
 * What the fax window needs from a phone system, through the system's own
 * signed-in session (each system's cookie jar, docs/apps.md): whether the
 * person is signed in, the boxes they may send from, the limits of a fax,
 * the numbers they faxed lately, contacts with a fax number, and the send
 * route itself (docs/fax.md). Every answer is checked before it is used.
 */

export type Fetch = (url: string, init?: RequestInit) => Promise<Response>;

export interface FaxBox {
	id: string;
	name: string;
	fax_number: string;
}

export interface FaxLimits {
	max_upload_bytes: number;
	max_pages: number;
}


export type FaxStatus = 'queued' | 'sending' | 'sent' | 'failed' | 'cancelled' | 'receiving' | 'received';

export interface SentFax {
	id: string;
	box_id: string;
	status: FaxStatus;
	error: string;
	remote_number: string;
	pages: number;
	attempts: number;
	max_attempts: number;
}

/** A refusal of the server: its code and its sentence, in the person's language. */
export class FaxApiError extends Error {
	readonly status: number;
	readonly code: string;
	constructor(status: number, code: string, message: string) {
		super(message);
		this.status = status;
		this.code = code;
	}
}

const ID_RE = /^\d{1,19}$/;
const STATUSES = new Set(['queued', 'sending', 'sent', 'failed', 'cancelled', 'receiving', 'received']);
const str = (v: unknown, max = 400) => (typeof v === 'string' && v.length <= max ? v : '');

export class FaxClient {
	private readonly origin: string;
	private readonly fetch: Fetch;

	constructor(origin: string, fetch: Fetch) {
		this.origin = origin;
		this.fetch = fetch;
	}

	private async json(path: string, init: RequestInit = {}): Promise<unknown> {
		const res = await this.fetch(`${this.origin}${path}`, {
			redirect: 'error',
			signal: AbortSignal.timeout(path === '/api/faxes' && init.method === 'POST' ? 120_000 : 10_000),
			...init
		});
		let body: unknown = null;
		try {
			body = await res.json();
		} catch {
			body = null;
		}
		const b = (body ?? {}) as { success?: unknown; data?: unknown; error?: unknown; code?: unknown };
		if (!res.ok || b.success !== true) {
			const code = typeof b.code === 'string' ? b.code : res.status === 401 ? 'unauthenticated' : `http_${res.status}`;
			throw new FaxApiError(res.status, code, str(b.error, 1000));
		}
		return b.data;
	}

	/** Whether the session is signed in, and the token writes need. */
	async authState(): Promise<{ signedIn: boolean; csrf: string }> {
		const d = (await this.json('/api/auth/state')) as { signed_in?: unknown; csrf_token?: unknown } | null;
		const csrf = str(d?.csrf_token, 256);
		return { signedIn: d?.signed_in === true, csrf: /[\r\n\0]/.test(csrf) ? '' : csrf };
	}

	/** The boxes the person may send from. */
	async boxes(): Promise<FaxBox[]> {
		const d = (await this.json('/api/fax/boxes?sendable=true&limit=500')) as { items?: unknown } | null;
		const items = Array.isArray(d?.items) ? d.items : [];
		return items
			.map((x) => x as Record<string, unknown>)
			.filter((x) => ID_RE.test(str(x.id, 20)) && str(x.name, 80))
			.map((x) => ({ id: x.id as string, name: x.name as string, fax_number: str(x.fax_number, 40) }));
	}

	async limits(): Promise<FaxLimits> {
		const d = (await this.json('/api/fax/limits')) as Record<string, unknown> | null;
		const bytes = Number(d?.max_upload_bytes);
		const pages = Number(d?.max_pages);
		return {
			max_upload_bytes: Number.isFinite(bytes) && bytes > 0 ? bytes : 20 * 1024 * 1024,
			max_pages: Number.isFinite(pages) && pages > 0 ? pages : 50
		};
	}

	async fax(id: string): Promise<SentFax> {
		if (!ID_RE.test(id)) throw new FaxApiError(404, 'fax_not_found', '');
		return readFax(await this.json(`/api/faxes/${id}`));
	}
}

export function readFax(d: unknown): SentFax {
	const x = (d ?? {}) as Record<string, unknown>;
	const id = str(x.id, 20);
	const status = str(x.status, 20);
	if (!ID_RE.test(id) || !STATUSES.has(status)) throw new FaxApiError(500, 'answer_invalid', '');
	return {
		id,
		box_id: str(x.box_id, 20),
		status: status as FaxStatus,
		error: str(x.error, 40),
		remote_number: str(x.remote_number, 40),
		pages: Number(x.pages) || 0,
		attempts: Number(x.attempts) || 0,
		max_attempts: Number(x.max_attempts) || 0
	};
}

/** Whether a fax is done: sent, failed or cancelled; a fax waiting for its next try is not. */
export const faxDone = (f: SentFax) => f.status === 'sent' || f.status === 'cancelled' || f.status === 'failed';

/** The web caller's Fax tab with this fax open in its box */
export function faxLink(boxId: string, faxId: string): string {
	return `/phone/fax?box=${encodeURIComponent(boxId)}&fax=${encodeURIComponent(faxId)}`;
}
