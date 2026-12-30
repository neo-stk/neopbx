/**
 * /api/me and /api/auth/*: the signed-in person's own account: profile,
 * language and formats, password, second factor, sessions, sign out
 * everywhere, and the step-up that sensitive changes ask for. Shapes as
 * in openapi.json (Me, PasswordChanged, TOTPStart, RecoveryCodes,
 * SessionPage, Ended, StepUp, PasskeyOptions).
 */

import * as v from 'valibot';
import { Ok, api, wrapped } from './client.ts';
import { PasskeyOptions, browserGet } from './passkeys.ts';
import { AvatarState, Ended, SessionPage, User, type Session, type UserChange, pageOf } from './users.ts';

export const Me = v.object({
	...User.entries,
	/** The account's own theme: '' follows the console's default */
	theme: v.string(),
	/** Recovery codes not used yet */
	recovery_codes_left: v.number(),
	/** The server asks for a second factor and the account has none yet */
	must_enrol: v.boolean(),
	/** The second-factor methods that are on, besides recovery codes */
	second_factor_methods: v.array(v.picklist(['totp', 'passkey'])),
	/** Passkeys work at this address (a host name with HTTPS, or localhost) */
	passkeys_available: v.boolean(),
	/** The domain passkeys are made for here; '' when they do not work */
	passkey_rp_id: v.string(),
	/** A new address that becomes the account's once the link mailed to it is opened; '' when none waits */
	email_pending: v.string(),
	/** When that link ends */
	email_pending_until: v.nullable(v.string()),
	/** Names the profile picture; null without one */
	avatar_version: v.nullable(v.string()),
	/** Where the picture came from; '' without one */
	avatar_source: v.picklist(['', 'upload', 'admin', 'provider', 'directory']),
	/** Visitors of the company's websites may see the picture when the person answers their chat */
	picture_on_websites: v.boolean(),
	/** A password reset does not reach the address until its holder confirms it (a system role, P151e) */
	email_confirm_for_reset: v.boolean()
});
export type Me = v.InferOutput<typeof Me>;

export const TotpStart = v.object({ secret: v.string(), otpauth_uri: v.string() });
export type TotpStart = v.InferOutput<typeof TotpStart>;

export const RecoveryCodes = v.object({ recovery_codes: v.array(v.string()) });

export const PasswordChanged = v.object({ sessions_ended: v.number() });

export const StepUp = v.object({ step_up_until: v.string() });

/** Sets your profile picture: the file is the body, the server checks and encodes it */
export function setMyAvatar(file: Blob): Promise<AvatarState> {
	return api(wrapped(AvatarState), '/api/me/avatar', { method: 'PUT', body: file });
}

export function removeMyAvatar(): Promise<AvatarState> {
	return api(wrapped(AvatarState), '/api/me/avatar', { method: 'DELETE' });
}

export function getMe(signal?: AbortSignal): Promise<Me> {
	return api(wrapped(Me), '/api/me', { signal });
}

/** A change of the own account: the profile, and the theme ('' follows the console) */
export interface MeChange extends UserChange {
	theme?: '' | 'light' | 'dark' | 'system';
	picture_on_websites?: boolean;
}

export function updateMe(body: MeChange): Promise<Me> {
	return api(wrapped(Me), '/api/me', { method: 'PATCH', body });
}

/** Mails the link of the waiting address change again, or one that confirms the unconfirmed address */
export function sendEmailConfirmation(): Promise<Me> {
	return api(wrapped(Me), '/api/me/email-confirmation', { method: 'POST' });
}

/** Cancels the waiting address change; the address stays */
export function cancelEmailChange(): Promise<Me> {
	return api(wrapped(Me), '/api/me/email-confirmation', { method: 'DELETE' });
}

/** Ends the account's other sessions; answers how many */
export function changePassword(current: string, next: string): Promise<number> {
	return api(wrapped(PasswordChanged), '/api/me/password', {
		method: 'PUT',
		body: { current_password: current, new_password: next }
	}).then((r) => r.sessions_ended);
}

export function listMySessions(signal?: AbortSignal): Promise<Session[]> {
	return api(wrapped(SessionPage), '/api/me/sessions', { signal }).then((p) => p.items);
}

export const SecurityEvent = v.object({
	id: v.string(),
	at: v.string(),
	action: v.string(),
	/** The person did it themselves */
	own: v.boolean(),
	/** Who else did it; '' for a refused sign-in */
	by_name: v.string(),
	ip: v.string()
});
export type SecurityEvent = v.InferOutput<typeof SecurityEvent>;
export const OwnSecurityEventPage = pageOf(SecurityEvent);

/** The newest sign-ins and security changes of the own account, newest first */
export function listMySecurityEvents(signal?: AbortSignal): Promise<SecurityEvent[]> {
	return api(wrapped(OwnSecurityEventPage), '/api/me/security-events', { signal }).then((p) => p.items);
}

export function endMySession(id: string): Promise<unknown> {
	return api(Ok, `/api/me/sessions/${encodeURIComponent(id)}`, { method: 'DELETE' });
}

/** Ends every session of the account, this one too; answers how many */
export function signOutEverywhere(): Promise<number> {
	return api(wrapped(Ended), '/api/auth/logout-everywhere', { method: 'POST' }).then((e) => e.ended);
}

/** A new TOTP secret to confirm; replacing a factor needs a step-up first */
export function startTotp(): Promise<TotpStart> {
	return api(wrapped(TotpStart), '/api/me/second-factor/totp', { method: 'POST' });
}

/** Turns the factor on; answers the recovery codes, shown once */
export function confirmTotp(code: string): Promise<string[]> {
	return api(wrapped(RecoveryCodes), '/api/me/second-factor/totp/confirm', {
		method: 'POST',
		body: { code }
	}).then((r) => r.recovery_codes);
}

/** Needs a step-up */
export function removeMySecondFactor(): Promise<unknown> {
	return api(Ok, '/api/me/second-factor', { method: 'DELETE' });
}

/** New recovery codes, the old ones stop working; needs a step-up */
export function newRecoveryCodes(): Promise<string[]> {
	return api(wrapped(RecoveryCodes), '/api/me/second-factor/recovery-codes', { method: 'POST' }).then(
		(r) => r.recovery_codes
	);
}

/** Proves the password (and the second factor, when the account has one) again for five minutes */
export function stepUp(password: string, code?: string): Promise<string> {
	return api(wrapped(StepUp), '/api/auth/step-up', {
		method: 'POST',
		body: code ? { password, code } : { password }
	}).then((r) => r.step_up_until);
}

/**
 * Steps up with one of the account's passkeys: the options, the browser's
 * passkey dialog, the answer. A passkey that verified the person needs no
 * password; one that did not (a security key without a PIN) needs it.
 */
export async function stepUpWithPasskey(password = ''): Promise<string> {
	const { ceremony, options } = await api(wrapped(PasskeyOptions), '/api/auth/step-up/passkey', {
		method: 'POST'
	});
	const credential = await browserGet(options);
	const out = await api(wrapped(StepUp), '/api/auth/step-up', {
		method: 'POST',
		body: { ...(password ? { password } : {}), passkey: { ceremony, credential } }
	});
	return out.step_up_until;
}
