/**
 * The rules of the public pages, apart from their markup: what the sign-in
 * page's address asks for, which sentence a refusal shows, and the
 * password rule the setup and the password link check before they send.
 */

import { ApiError, clientMessages } from '#lib/api/client.ts';
import { t } from '#lib/i18n/i18n.svelte.ts';
import { providerErrorKey } from '#lib/identity/identity.ts';
import { safeReturnPath } from './returnUrl.ts';

export interface LoginQuery {
	/** Where to go after the sign-in, already checked (returnUrl.ts) */
	returnPath: string | null;
	/** The key of the sentence that says why the session ended, or null for none */
	endedKey: string | null;
	/** The key of the sentence why a sign-in through a provider was refused (?error=), or null */
	providerErrorKey: string | null;
}

/**
 * Why a session ended, as the console's session guard and API client put it
 * into ?reason= (the server's code of the 401), with the sign-in page's
 * sentence. session_required (nobody was signed in) says nothing.
 */
export const ENDED_BY: Record<string, string> = {
	session_idle: 'auth.ended_idle',
	session_signed_out: 'auth.ended_signed_out',
	session_expired: 'auth.ended_expired',
	session_provider_sign_in: 'auth.ended_provider_sign_in'
};

export function readLoginQuery(search: string): LoginQuery {
	const q = new URLSearchParams(search);
	const reason = q.get('reason') ?? '';
	const expired = q.get('expired') === '1';
	let endedKey: string | null = null;
	if (Object.hasOwn(ENDED_BY, reason)) endedKey = ENDED_BY[reason] ?? null;
	else if (expired && reason !== 'session_required') endedKey = ENDED_BY.session_expired ?? null;
	return {
		returnPath: safeReturnPath(q.get('return')),
		endedKey,
		providerErrorKey: providerErrorKey(q.get('error'))
	};
}

const NOTICES = ['expired', 'reason', 'error'];

/** Whether the address carries the one-time notices (expired, reason) */
export function hasNotices(href: string): boolean {
	const q = new URL(href).searchParams;
	return NOTICES.some((key) => q.has(key));
}

/** The address without the one-time notices, so that a reload does not show them again */
export function withoutNotices(href: string): string {
	const url = new URL(href);
	for (const key of NOTICES) url.searchParams.delete(key);
	return url.pathname + url.search + url.hash;
}

/**
 * The sentence for a refused request of a public page. The server's own
 * sentence (translated, the lockout's too) where it sent one; the rate
 * limiter's refusal and a lost connection get the page's own.
 */
export function refusalText(err: unknown, fallbackKey: string): string {
	if (!(err instanceof ApiError)) return t(fallbackKey);
	if (err.status === 0) return clientMessages.network;
	if (err.code?.endsWith('_rate_limited')) return t('auth.too_many_attempts');
	if (err.status === 200 || !err.message) return t(fallbackKey);
	return err.message;
}

/** Digits only, six at most (the authenticator code field) */
export function codeDigits(value: string): string {
	return value.replace(/\D/g, '').slice(0, 6);
}
