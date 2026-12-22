/**
 * Passkeys and security keys: the calls of a person's page
 * (/api/users/{id}/passkeys) and of Your account
 * (/api/me/passkeys, shapes Passkey, PasskeyPage, PasskeyAdded,
 * PasskeyOptions in openapi.json), and the browser's WebAuthn ceremony
 * between the options the server hands out and the answer it checks. A
 * ceremony is two requests: the options come with a ceremony token that
 * goes back with the answer. docs/accounts.md describes the model.
 */

import * as v from 'valibot';
import { Ok, api, wrapped } from './client.ts';
import { pageOf } from './users.ts';

/** Whether this page can run a passkey ceremony: a browser with WebAuthn, on a secure page */
export function passkeysSupported(): boolean {
	return (
		typeof window !== 'undefined' &&
		window.isSecureContext === true &&
		typeof window.PublicKeyCredential === 'function' &&
		typeof navigator !== 'undefined' &&
		!!navigator.credentials
	);
}

/** The person closed the browser's passkey dialog, or it timed out */
export class PasskeyCancelled extends Error {
	constructor() {
		super('passkey cancelled');
		this.name = 'PasskeyCancelled';
	}
}

export function fromBase64url(text: string): ArrayBuffer {
	const b64 = text.replace(/-/g, '+').replace(/_/g, '/');
	const padded = b64 + '='.repeat((4 - (b64.length % 4)) % 4);
	const bin = atob(padded);
	const out = new Uint8Array(bin.length);
	for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
	return out.buffer;
}

export function toBase64url(buf: ArrayBuffer | ArrayBufferView | null | undefined): string {
	if (!buf) return '';
	// ArrayBuffer.isView, not instanceof: a buffer from another realm fails instanceof
	const bytes = ArrayBuffer.isView(buf)
		? new Uint8Array(buf.buffer, buf.byteOffset, buf.byteLength)
		: new Uint8Array(buf as ArrayBuffer);
	let bin = '';
	for (const b of bytes) bin += String.fromCharCode(b);
	return btoa(bin).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
}

type Json = Record<string, unknown>;

interface Descriptor {
	id: string;
	type: string;
	transports?: string[];
}

function descriptors(list: unknown): PublicKeyCredentialDescriptor[] | undefined {
	if (!Array.isArray(list)) return undefined;
	return (list as Descriptor[]).map((d) => ({
		...d,
		id: fromBase64url(d.id),
		type: 'public-key',
		transports: d.transports as AuthenticatorTransport[] | undefined
	}));
}

/** The server's options for navigator.credentials.create, with the bytes the browser wants as bytes */
export function creationOptions(options: unknown): CredentialCreationOptions {
	const pk = { ...((options as Json).publicKey as Json) };
	const user = { ...(pk.user as Json) };
	return {
		publicKey: {
			...(pk as unknown as PublicKeyCredentialCreationOptions),
			challenge: fromBase64url(pk.challenge as string),
			user: { ...(user as unknown as PublicKeyCredentialUserEntity), id: fromBase64url(user.id as string) },
			excludeCredentials: descriptors(pk.excludeCredentials)
		}
	};
}

/** The server's options for navigator.credentials.get */
export function requestOptions(options: unknown): CredentialRequestOptions {
	const pk = { ...((options as Json).publicKey as Json) };
	return {
		publicKey: {
			...(pk as unknown as PublicKeyCredentialRequestOptions),
			challenge: fromBase64url(pk.challenge as string),
			allowCredentials: descriptors(pk.allowCredentials)
		}
	};
}

/** The browser's answer as the JSON the server reads (what PublicKeyCredential.toJSON gives) */
export function credentialJSON(cred: PublicKeyCredential): Json {
	const r = cred.response as AuthenticatorAttestationResponse & AuthenticatorAssertionResponse;
	const response: Json = { clientDataJSON: toBase64url(r.clientDataJSON) };
	if ('attestationObject' in r && r.attestationObject) {
		response.attestationObject = toBase64url(r.attestationObject);
		if (typeof r.getTransports === 'function') response.transports = r.getTransports();
	}
	if ('authenticatorData' in r && r.authenticatorData) {
		response.authenticatorData = toBase64url(r.authenticatorData);
		response.signature = toBase64url(r.signature);
		if (r.userHandle) response.userHandle = toBase64url(r.userHandle);
	}
	return {
		id: cred.id,
		rawId: toBase64url(cred.rawId),
		type: cred.type,
		authenticatorAttachment: cred.authenticatorAttachment ?? undefined,
		response,
		clientExtensionResults: cred.getClientExtensionResults()
	};
}

function cancelled(err: unknown): boolean {
	return err instanceof DOMException && (err.name === 'NotAllowedError' || err.name === 'AbortError');
}

/** Runs navigator.credentials.create with the server's options */
export async function browserCreate(options: unknown): Promise<Json> {
	let cred: Credential | null;
	try {
		cred = await navigator.credentials.create(creationOptions(options));
	} catch (err) {
		if (cancelled(err)) throw new PasskeyCancelled();
		throw err;
	}
	if (!cred) throw new PasskeyCancelled();
	return credentialJSON(cred as PublicKeyCredential);
}

/** Runs navigator.credentials.get with the server's options */
export async function browserGet(options: unknown, signal?: AbortSignal): Promise<Json> {
	let cred: Credential | null;
	try {
		cred = await navigator.credentials.get({ ...requestOptions(options), ...(signal ? { signal } : {}) });
	} catch (err) {
		if (cancelled(err)) throw new PasskeyCancelled();
		throw err;
	}
	if (!cred) throw new PasskeyCancelled();
	return credentialJSON(cred as PublicKeyCredential);
}

/** The options of a ceremony and its token (PasskeyOptions) */
export const PasskeyOptions = v.object({ ceremony: v.string(), options: v.record(v.string(), v.unknown()) });

export const Passkey = v.object({
	id: v.string(),
	name: v.string(),
	/** The domain the passkey was made for; it signs in only there */
	rp_id: v.string(),
	/** Signs in without a password */
	passwordless: v.boolean(),
	/** Backed up by its provider; a security key is not */
	synced: v.boolean(),
	created_at: v.string(),
	last_used_at: v.nullable(v.string())
});
export type Passkey = v.InferOutput<typeof Passkey>;

export const PasskeyPage = pageOf(Passkey);

export const PasskeyAdded = v.object({
	passkey: Passkey,
	/** New recovery codes when it is the account's first second factor, shown once; else empty */
	recovery_codes: v.array(v.string())
});
export type PasskeyAdded = v.InferOutput<typeof PasskeyAdded>;

/** A passkey as an admin sees it on the person's page */
export const UserPasskey = v.object({
	...Passkey.entries,
	/** The account signs in with nothing else */
	only_sign_in: v.boolean()
});
export type UserPasskey = v.InferOutput<typeof UserPasskey>;

export const UserPasskeyPage = pageOf(UserPasskey);

/** GET /api/users/{id}/passkeys (account.edit) */
export function listUserPasskeys(user: string, signal?: AbortSignal): Promise<UserPasskey[]> {
	return api(wrapped(UserPasskeyPage), `/api/users/${encodeURIComponent(user)}/passkeys`, { signal }).then(
		(p) => p.items
	);
}

/** Removes one passkey of an account; needs a step-up. `allowNoSignIn` also when it is the only way to sign in */
export function removeUserPasskey(user: string, id: string, allowNoSignIn: boolean): Promise<unknown> {
	return api(Ok, `/api/users/${encodeURIComponent(user)}/passkeys/${encodeURIComponent(id)}`, {
		method: 'DELETE',
		...(allowNoSignIn ? { query: { allow_no_sign_in: 'true' } } : {})
	});
}

/** GET /api/me/passkeys */
export function listPasskeys(signal?: AbortSignal): Promise<Passkey[]> {
	return api(wrapped(PasskeyPage), '/api/me/passkeys', { signal }).then((p) => p.items);
}

/** The registration options; needs a step-up (step_up_required otherwise) */
export function passkeyRegistrationOptions(): Promise<v.InferOutput<typeof PasskeyOptions>> {
	return api(wrapped(PasskeyOptions), '/api/me/passkeys/options', { method: 'POST' });
}

/** Adds a passkey: the browser makes it with the options, the server stores it under the name */
export async function addPasskey(
	name: string,
	ceremony: v.InferOutput<typeof PasskeyOptions>
): Promise<PasskeyAdded> {
	const credential = await browserCreate(ceremony.options);
	return api(wrapped(PasskeyAdded), '/api/me/passkeys', {
		method: 'POST',
		body: { ceremony: ceremony.ceremony, name, credential }
	});
}

export function renamePasskey(id: string, name: string): Promise<Passkey> {
	return api(wrapped(Passkey), `/api/me/passkeys/${encodeURIComponent(id)}`, {
		method: 'PATCH',
		body: { name }
	});
}

/** Needs a step-up */
export function removePasskey(id: string): Promise<unknown> {
	return api(Ok, `/api/me/passkeys/${encodeURIComponent(id)}`, { method: 'DELETE' });
}
