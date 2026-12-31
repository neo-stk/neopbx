/**
 * The extension's requests to its NeoPBX server (docs/apps.md):
 *
 *   GET    /api/health                              is this a NeoPBX server
 *   POST   /api/clicktocall/pairings                start a pairing (poll secret as bearer)
 *   POST   /api/clicktocall/pairings/{id}/token     its state, and the token once
 *   GET    /api/clicktocall/me                      the account, extension and devices
 *   GET    /api/clicktocall/calls                   the last calls
 *   POST   /api/clicktocall/call                    call a number from the extension
 *   DELETE /api/tokens/{id}                         the token ends itself (unpair)
 *
 * Requests carry no cookies: the extension signs in with its token only.
 * Every answer is checked before it is used.
 */

export class ApiError extends Error {
	constructor(
		message: string,
		readonly status: number,
		readonly code: string
	) {
		super(message);
	}
}

/** The server's error code when it could not be reached at all. */
export const UNREACHABLE = 'unreachable';
/** The code when the address answers but is no NeoPBX server. */
export const NOT_NEOPBX = 'not_neopbx';

import { NO_LIST, readEmergencyAnswer, type EmergencyList } from '../../desktop/src/numbers.ts';

export type Fetch = typeof fetch;

/**
 * The origin of a server address as people type it: "pbx.example.com"
 * gets https://. Plain http only for this computer (localhost, 127.x, ::1).
 * Null for anything else.
 */
export function serverOrigin(input: string): string | null {
	const t = input.trim();
	if (!t) return null;
	let u: URL;
	try {
		u = new URL(/^[a-z][a-z0-9+.-]*:\/\//i.test(t) ? t : `https://${t}`);
	} catch {
		return null;
	}
	if (u.username || u.password) return null;
	const loopback =
		u.hostname === 'localhost' || /^127(?:\.\d{1,3}){3}$/.test(u.hostname) || u.hostname === '[::1]';
	if (u.protocol === 'https:' || (u.protocol === 'http:' && loopback)) return u.origin;
	return null;
}

const isObject = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null;
const str = (v: unknown): v is string => typeof v === 'string';

async function request(
	f: Fetch,
	server: string,
	method: string,
	path: string,
	opts: { bearer?: string; body?: unknown; signal?: AbortSignal } = {}
): Promise<unknown> {
	const headers: Record<string, string> = { Accept: 'application/json' };
	if (opts.bearer) headers.Authorization = `Bearer ${opts.bearer}`;
	if (opts.body !== undefined) headers['Content-Type'] = 'application/json';
	let res: Response;
	try {
		res = await f(server + path, {
			method,
			headers,
			body: opts.body === undefined ? undefined : JSON.stringify(opts.body),
			credentials: 'omit',
			cache: 'no-store',
			redirect: 'error',
			signal: opts.signal
		});
	} catch {
		throw new ApiError('', 0, UNREACHABLE);
	}
	let json: unknown = null;
	try {
		json = await res.json();
	} catch {
		/* no JSON: handled below */
	}
	if (!isObject(json) || typeof json.success !== 'boolean') throw new ApiError('', res.status, NOT_NEOPBX);
	if (!json.success || !res.ok)
		throw new ApiError(str(json.error) ? json.error : '', res.status, str(json.code) ? json.code : 'error');
	return json.data;
}

/** Checks that an origin is a NeoPBX server; answers its version. */
export async function health(f: Fetch, server: string): Promise<string> {
	const d = await request(f, server, 'GET', '/api/health');
	if (!isObject(d) || d.product !== 'neopbx' || !str(d.version)) throw new ApiError('', 200, NOT_NEOPBX);
	return d.version;
}

export interface Started {
	id: string;
	code: string;
	verification_path: string;
	expires_at: string;
	interval_seconds: number;
}

export async function startPairing(
	f: Fetch,
	server: string,
	secret: string,
	clientName: string
): Promise<Started> {
	const d = await request(f, server, 'POST', '/api/clicktocall/pairings', {
		bearer: secret,
		body: { client_name: clientName }
	});
	if (
		!isObject(d) ||
		!str(d.id) ||
		!str(d.code) ||
		!str(d.verification_path) ||
		!d.verification_path.startsWith('/') ||
		!str(d.expires_at) ||
		typeof d.interval_seconds !== 'number'
	)
		throw new ApiError('', 200, NOT_NEOPBX);
	return d as unknown as Started;
}

export interface Polled {
	status: 'pending' | 'denied' | 'expired' | 'delivered';
	token: string | null;
	token_id: string | null;
	account: { username: string; name: string } | null;
}

export async function pollPairing(f: Fetch, server: string, id: string, secret: string): Promise<Polled> {
	const d = await request(f, server, 'POST', `/api/clicktocall/pairings/${encodeURIComponent(id)}/token`, {
		bearer: secret
	});
	if (!isObject(d) || !['pending', 'denied', 'expired', 'delivered'].includes(d.status as string))
		throw new ApiError('', 200, NOT_NEOPBX);
	if (
		d.status === 'delivered' &&
		(!str(d.token) || !d.token.startsWith('npt_') || !str(d.token_id) || !isObject(d.account))
	)
		throw new ApiError('', 200, NOT_NEOPBX);
	return d as unknown as Polled;
}

export interface Device {
	id: string;
	name: string;
	kind: string;
	enabled: boolean;
	registered: boolean;
}

export interface Profile {
	account: { username: string; name: string };
	extension: { id: string; number: string; name: string } | null;
	devices: Device[];
	calling: boolean;
}

export async function profile(f: Fetch, server: string, token: string): Promise<Profile> {
	const d = await request(f, server, 'GET', '/api/clicktocall/me', { bearer: token });
	if (!isObject(d) || !isObject(d.account) || !Array.isArray(d.devices))
		throw new ApiError('', 200, NOT_NEOPBX);
	return d as unknown as Profile;
}

export interface RecentCall {
	id: string;
	direction: 'incoming' | 'outgoing';
	number: string;
	name: string;
	outcome: string;
	started_at: string;
	talk_ms: number;
}

export async function recentCalls(f: Fetch, server: string, token: string, limit = 5): Promise<RecentCall[]> {
	const d = await request(f, server, 'GET', `/api/clicktocall/calls?limit=${limit}`, { bearer: token });
	if (!isObject(d) || !Array.isArray(d.items)) throw new ApiError('', 200, NOT_NEOPBX);
	return d.items.filter(
		(c): c is RecentCall => isObject(c) && str(c.id) && str(c.number) && str(c.started_at) && str(c.direction)
	);
}

/**
 * The server's emergency numbers and the forms it takes them in (#1258), or
 * NO_LIST when it answers with a list that counts as none (#1444).
 */
export async function emergencyNumbers(
	f: Fetch,
	server: string,
	token: string,
	timeoutMs = 8_000
): Promise<EmergencyList | typeof NO_LIST> {
	const d = readEmergencyAnswer(
		await request(f, server, 'GET', '/api/emergency/numbers', {
			bearer: token,
			signal: AbortSignal.timeout(timeoutMs)
		})
	);
	if (!d) throw new ApiError('', 200, NOT_NEOPBX);
	return d;
}

export async function placeCall(
	f: Fetch,
	server: string,
	token: string,
	number: string,
	deviceId = ''
): Promise<string> {
	const d = await request(f, server, 'POST', '/api/clicktocall/call', {
		bearer: token,
		body: deviceId ? { number, device_id: deviceId } : { number }
	});
	if (!isObject(d) || !str(d.id)) throw new ApiError('', 200, NOT_NEOPBX);
	return d.id;
}

export async function revoke(f: Fetch, server: string, token: string, tokenId: string): Promise<void> {
	await request(f, server, 'DELETE', `/api/tokens/${encodeURIComponent(tokenId)}`, { bearer: token });
}

/** Reads the server's active theme JSON (with optional bearer for department overrides). */
export async function activeTheme(f: Fetch, server: string, bearer?: string): Promise<unknown> {
	return request(f, server, 'GET', '/api/theme/active', bearer ? { bearer } : {});
}
