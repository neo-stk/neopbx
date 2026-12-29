/**
 * Talking to a test stack server from a test, without the browser: sign
 * in through the API, make accounts and password links as the owner, and
 * the TOTP codes of a secret. Later specs use the same helpers to set up
 * what they need.
 */
import crypto from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import { request, type APIRequestContext } from '@playwright/test';
import { e2ePassword } from './roles.ts';

export interface ApiSession {
	ctx: APIRequestContext;
	/** The CSRF token of the session, for writes */
	csrf: string;
}

async function data<T>(res: Awaited<ReturnType<APIRequestContext['get']>>): Promise<T> {
	const body = (await res.json()) as { success: boolean; data?: T; error?: string };
	if (!res.ok() || !body.success) throw new Error(`${res.url()}: ${res.status()} ${body.error ?? ''}`);
	return body.data as T;
}

/** The CSRF token the server gives this context now (GET /api/auth/state) */
export async function csrfOf(ctx: APIRequestContext): Promise<string> {
	return (await data<{ csrf_token: string }>(await ctx.get('/api/auth/state'))).csrf_token;
}

/**
 * A request context signed in as the account (password, and the TOTP
 * code when the server asks for one). Throws when the sign-in fails.
 */
export async function signInApi(
	baseURL: string,
	username: string,
	password: string,
	totpSecret = ''
): Promise<ApiSession> {
	const ctx = await request.newContext({ baseURL, extraHTTPHeaders: { Accept: 'application/json' } });
	const login = await data<{ second_factor_required: boolean; challenge: string }>(
		await ctx.post('/api/auth/login', {
			data: { username, password, remember: false },
			headers: { 'X-CSRF-Token': await csrfOf(ctx) }
		})
	);
	if (login.second_factor_required) {
		if (!totpSecret) throw new Error(`${username} needs a second factor`);
		await data(
			await ctx.post('/api/auth/login/second-factor', {
				data: { challenge: login.challenge, code: await freshTotp(totpSecret) },
				headers: { 'X-CSRF-Token': await csrfOf(ctx) }
			})
		);
	}
	return { ctx, csrf: await csrfOf(ctx) };
}

/** A request context with a kept session (e2e/.auth/<role>.json) */
export async function keptSession(baseURL: string, storageState: string): Promise<ApiSession> {
	const ctx = await request.newContext({
		baseURL,
		storageState,
		extraHTTPHeaders: { Accept: 'application/json' }
	});
	const boot = await data<{ csrf_token: string }>(await ctx.get('/api/console/bootstrap'));
	return { ctx, csrf: boot.csrf_token };
}

/** A write of the session; answers the data of the envelope */
export async function write<T>(
	s: ApiSession,
	method: 'POST' | 'PATCH' | 'PUT' | 'DELETE',
	url: string,
	body?: unknown
): Promise<T> {
	return data<T>(
		await s.ctx.fetch(url, {
			method,
			headers: { 'X-CSRF-Token': s.csrf },
			...(body === undefined ? {} : { data: body })
		})
	);
}

/** An API token of the session's account, which takes a step-up first */
export async function makeToken(
	s: ApiSession,
	name: string,
	permissions: string[]
): Promise<{ item: { id: string }; token: string }> {
	await write(s, 'POST', '/api/auth/step-up', { password: e2ePassword() });
	return write(s, 'POST', '/api/tokens', { name, permissions });
}

/** A name nobody has yet, for accounts a test makes */
export function uniqueName(prefix: string): string {
	return `${prefix}_${Date.now().toString(36)}${crypto.randomBytes(2).toString('hex')}`;
}

/** Makes an account in the default department as the session's account; answers its id */
export async function makeAccount(
	owner: ApiSession,
	fields: { username: string; first_name?: string; last_name?: string; password?: string; role?: string }
): Promise<string> {
	const out = await write<{ user: { id: string } }>(owner, 'POST', '/api/users', { role: 'user', ...fields });
	return out.user.id;
}

/** A new one-time password link of the account; answers its token. The session must have stepped up. */
export async function passwordLinkToken(owner: ApiSession, userId: string): Promise<string> {
	const out = await write<{ url: string }>(owner, 'POST', `/api/users/${userId}/password-link`);
	const token = out.url.slice(out.url.indexOf('#') + 1);
	if (!out.url.includes('#') || !/^[A-Za-z0-9_-]{16,}$/.test(token))
		throw new Error('the password link has no token');
	return token;
}

/** Turns TOTP on for the session's account; answers the secret and the recovery codes */
export async function enrolTotp(s: ApiSession): Promise<{ secret: string; codes: string[] }> {
	const start = await write<{ secret: string }>(s, 'POST', '/api/me/second-factor/totp');
	const out = await write<{ recovery_codes: string[] }>(s, 'POST', '/api/me/second-factor/totp/confirm', {
		code: totp(start.secret)
	});
	markUsed(start.secret, Math.floor(Date.now() / 30_000));
	return { secret: start.secret, codes: out.recovery_codes };
}

function base32(secret: string): Buffer {
	const alphabet = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567';
	let bits = '';
	for (const c of secret.replace(/=+$/, '').toUpperCase()) {
		const v = alphabet.indexOf(c);
		if (v < 0) throw new Error('not base32');
		bits += v.toString(2).padStart(5, '0');
	}
	const bytes: number[] = [];
	for (let i = 0; i + 8 <= bits.length; i += 8) bytes.push(parseInt(bits.slice(i, i + 8), 2));
	return Buffer.from(bytes);
}

/** The TOTP code (RFC 6238: SHA-1, 30 seconds, six digits) of a base32 secret at a time */
export function totp(secret: string, at = Date.now()): string {
	const counter = Buffer.alloc(8);
	counter.writeBigUInt64BE(BigInt(Math.floor(at / 30_000)));
	const mac = crypto.createHmac('sha1', base32(secret)).update(counter).digest();
	const offset = mac[mac.length - 1]! & 0x0f;
	const n = (mac.readUInt32BE(offset) & 0x7fffffff) % 1_000_000;
	return n.toString().padStart(6, '0');
}

/**
 * The step each secret's last code was for, kept in a file so that a run
 * right after another does not send a code the server has seen
 */
const STEPS_FILE = 'e2e/.auth/totp-steps.json';

function usedSteps(): Record<string, number> {
	try {
		return JSON.parse(fs.readFileSync(STEPS_FILE, 'utf8')) as Record<string, number>;
	} catch {
		return {};
	}
}

const keyOf = (secret: string) => crypto.createHash('sha256').update(secret).digest('hex').slice(0, 16);

function markUsed(secret: string, step: number): void {
	const all = usedSteps();
	all[keyOf(secret)] = Math.max(step, all[keyOf(secret)] ?? -1);
	fs.mkdirSync(path.dirname(STEPS_FILE), { recursive: true });
	fs.writeFileSync(STEPS_FILE, JSON.stringify(all));
}

/**
 * A code the server has not seen yet: a code works once, so a second code
 * in the same 30 seconds waits for the next step. A code is not given in
 * the last two seconds of its step, so it does not run out on the way.
 */
export async function freshTotp(secret: string): Promise<string> {
	for (;;) {
		const now = Date.now();
		const step = Math.floor(now / 30_000);
		const left = (step + 1) * 30_000 - now;
		if (step > (usedSteps()[keyOf(secret)] ?? -1) && left > 2_000) {
			markUsed(secret, step);
			return totp(secret, now);
		}
		await new Promise((done) => setTimeout(done, left + 50));
	}
}

/** A mail the test stack's server wrote into its folder (NEOPBX_MAIL_SINK_DIR) */
export interface SinkMail {
	kind: string;
	from: string;
	to: string;
	language: string;
	subject: string;
	text: string;
	html: string;
	sent_at: string;
}

/**
 * The folder the test stack's server writes its mails to: E2E_MAIL_DIR,
 * else mail/ next to E2E_SECRETS_DIR (.github/test-stack/up.sh makes both)
 */
export function mailDir(): string {
	if (process.env.E2E_MAIL_DIR) return process.env.E2E_MAIL_DIR;
	const secrets = process.env.E2E_SECRETS_DIR ?? '';
	return secrets ? path.join(path.dirname(secrets), 'mail') : '';
}

/** Every mail the server sent so far, oldest first */
export function readMails(dir = mailDir()): SinkMail[] {
	if (!dir || !fs.existsSync(dir)) return [];
	return fs
		.readdirSync(dir)
		.filter((f) => f.endsWith('.json') && !f.startsWith('.'))
		.sort()
		.map((f) => JSON.parse(fs.readFileSync(path.join(dir, f), 'utf8')) as SinkMail);
}

/** Waits up to timeout for a mail that fits; throws when none comes */
export async function waitForMail(fits: (m: SinkMail) => boolean, timeout = 20_000): Promise<SinkMail> {
	const end = Date.now() + timeout;
	for (;;) {
		const found = readMails().find(fits);
		if (found) return found;
		if (Date.now() > end) throw new Error(`no such mail in ${mailDir()} after ${timeout} ms`);
		await new Promise((r) => setTimeout(r, 250));
	}
}

/** The set-password link in a mail's text */
export function linkIn(m: SinkMail): string {
	const found = /https?:\/\/\S+\/set-password#[0-9a-f]{64}/.exec(m.text);
	if (!found) throw new Error(`no password link in the ${m.kind} mail`);
	return found[0];
}
