/**
 * The calls of the pages without a session: the sign-in page, the
 * first-run setup and the page a one-time password link opens. The shapes
 * are those of neopbx-server/openapi/openapi.json (tag auth, and startTOTP
 * and confirmTOTP of tag me, which the sign-in page uses while the server
 * requires a second factor); docs/accounts.md describes the flow.
 *
 * None of them sends a person to the sign-in page on a 401: they are the
 * sign-in.
 */

import * as v from 'valibot';
import { Ok, api, wrapped } from './client.ts';
import { PasswordPolicy } from './password-policy.ts';
import { PasskeyOptions, browserGet } from './passkeys.ts';
import { User } from './users.ts';

/** GET /api/auth/state */
export const AuthState = v.object({
	setup_needed: v.boolean(),
	setup_public_url: v.optional(v.boolean()),
	signed_in: v.boolean(),
	/** The session must set up a second factor before anything else */
	must_enrol: v.boolean(),
	csrf_token: v.string(),
	/** The server can send mail: the page offers "Forgot password" */
	password_reset: v.boolean(),
	/** The page may offer a sign-in with a passkey */
	passkey_sign_in: v.boolean(),
	/** The setup asks for the code the VM image shows on its console */
	setup_code_required: v.boolean()
});
export type AuthState = v.InferOutput<typeof AuthState>;

/** Whether the setup may run, whether a session is signed in, and the CSRF token for the writes */
export function getAuthState(signal?: AbortSignal): Promise<AuthState> {
	return api(wrapped(AuthState), '/api/auth/state', { allowAnonymous: true, ...(signal ? { signal } : {}) });
}

/** The answer of a sign-in step (LoginResult) */
export const LoginResult = v.object({
	second_factor_required: v.boolean(),
	/** Sent back with the code when a second factor is required; '' otherwise */
	challenge: v.string(),
	/** What the second step takes: "totp", "passkey", "recovery_code" */
	methods: v.array(v.string()),
	/** The server requires a second factor and the account has none: it sets one up first */
	must_enrol: v.boolean(),
	user: v.nullable(v.object({ id: v.string(), username: v.string(), display_name: v.string() }))
});
export type LoginResult = v.InferOutput<typeof LoginResult>;

export interface SignInInput {
	username: string;
	password: string;
	remember: boolean;
}

/** POST /api/auth/login */
export function signIn(input: SignInInput): Promise<LoginResult> {
	return api(wrapped(LoginResult), '/api/auth/login', { method: 'POST', body: input, allowAnonymous: true });
}

/** POST /api/auth/login/second-factor: a TOTP code or a recovery code */
export function answerSecondFactor(challenge: string, code: string): Promise<LoginResult> {
	return api(wrapped(LoginResult), '/api/auth/login/second-factor', {
		method: 'POST',
		body: { challenge, code },
		allowAnonymous: true
	});
}

export interface SetupInput {
	username: string;
	password: string;
	email: string;
	first_name: string;
	last_name: string;
	language: string;
	department_name: string;
	public_url?: string;
	/** The code on the VM's console, when the state asks for one */
	setup_code?: string;
}

/** POST /api/setup answers the owner it made (SetupDone), the whole account; the page reads the name */
export const SetupDone = v.object({ user: User });
export type SetupDone = v.InferOutput<typeof SetupDone>;

/** POST /api/setup: makes the owner, names the default department and signs the owner in */
export function runSetup(input: SetupInput): Promise<SetupDone> {
	return api(wrapped(SetupDone), '/api/setup', { method: 'POST', body: input, allowAnonymous: true });
}

/**
 * POST /api/auth/passkey/options, then the browser's passkey dialog, then
 * POST /api/auth/passkey. With a challenge it is the second step of that
 * sign-in; without one the passkey names the account.
 */
export async function signInWithPasskey(
	input: { challenge?: string; remember?: boolean } = {}
): Promise<LoginResult> {
	const step = input.challenge ? { challenge: input.challenge } : {};
	const { ceremony, options } = await api(wrapped(PasskeyOptions), '/api/auth/passkey/options', {
		method: 'POST',
		body: step,
		allowAnonymous: true
	});
	const credential = await browserGet(options);
	return api(wrapped(LoginResult), '/api/auth/passkey', {
		method: 'POST',
		body: { ...step, ceremony, credential, remember: input.remember ?? false },
		allowAnonymous: true
	});
}

/**
 * POST /api/auth/password-reset: a password link by mail for the account
 * with this username or address. The answer is the same whether one
 * exists or not.
 */
export function requestPasswordReset(login: string): Promise<unknown> {
	return api(Ok, '/api/auth/password-reset', { method: 'POST', body: { login }, allowAnonymous: true });
}

/** GET /api/auth/password-links/{token} */
export const LinkInfo = v.object({
	username: v.string(),
	display_name: v.string(),
	expires_at: v.string(),
	/** The rules the new password must meet */
	password_policy: PasswordPolicy
});
export type LinkInfo = v.InferOutput<typeof LinkInfo>;

/** Whose password a link sets; 404 link_invalid for an unknown, used or expired link */
export function peekPasswordLink(token: string): Promise<LinkInfo> {
	return api(wrapped(LinkInfo), `/api/auth/password-links/${encodeURIComponent(token)}`, {
		allowAnonymous: true
	});
}

/** POST /api/auth/password-links/{token}: sets the password; the link works once */
export function usePasswordLink(token: string, password: string): Promise<unknown> {
	return api(Ok, `/api/auth/password-links/${encodeURIComponent(token)}`, {
		method: 'POST',
		body: { password },
		allowAnonymous: true
	});
}

export const EmailConfirmationInfo = v.object({
	username: v.string(),
	display_name: v.string(),
	email: v.string(),
	expires_at: v.string()
});
export type EmailConfirmationInfo = v.InferOutput<typeof EmailConfirmationInfo>;

/** Which address a confirmation link gives which account; 404 link_invalid when it does not work */
export function peekEmailConfirmation(token: string): Promise<EmailConfirmationInfo> {
	return api(wrapped(EmailConfirmationInfo), `/api/auth/email-confirmations/${encodeURIComponent(token)}`, {
		allowAnonymous: true
	});
}

/** POST /api/auth/email-confirmations/{token}: the address becomes the account's; the link works once */
export function confirmEmail(token: string): Promise<EmailConfirmationInfo> {
	return api(wrapped(EmailConfirmationInfo), `/api/auth/email-confirmations/${encodeURIComponent(token)}`, {
		method: 'POST',
		allowAnonymous: true
	});
}

/** POST /api/auth/invitation: whose password an app invitation sets; 404 invitation_invalid when it does not work */
export function peekInvitation(secret: string): Promise<LinkInfo> {
	return api(wrapped(LinkInfo), '/api/auth/invitation', {
		method: 'POST',
		body: { secret },
		allowAnonymous: true
	});
}

/** POST /api/auth/invitation/password: sets the password; the invitation works once, here or in the app */
export function useInvitation(secret: string, password: string): Promise<unknown> {
	return api(Ok, '/api/auth/invitation/password', {
		method: 'POST',
		body: { secret, password },
		allowAnonymous: true
	});
}

/**
 * POST /api/auth/logout: ends the session a sign-in started while the
 * required second factor is not set up yet, when the person leaves the
 * set-up
 */
export function endSignIn(): Promise<unknown> {
	return api(Ok, '/api/auth/logout', { method: 'POST', allowAnonymous: true });
}

/** POST /api/me/second-factor/totp (TOTPStart) */
export const TotpStart = v.object({ secret: v.string(), otpauth_uri: v.string() });
export type TotpStart = v.InferOutput<typeof TotpStart>;

/** A new TOTP secret and its otpauth address, for the authenticator app */
export function startTotp(): Promise<TotpStart> {
	return api(wrapped(TotpStart), '/api/me/second-factor/totp', { method: 'POST', allowAnonymous: true });
}

/** POST /api/me/second-factor/totp/confirm (RecoveryCodes) */
const RecoveryCodes = v.object({ recovery_codes: v.array(v.string()) });

/** Turns TOTP on with a code of the new secret; answers the recovery codes, shown this once */
export async function confirmTotp(code: string): Promise<string[]> {
	const out = await api(wrapped(RecoveryCodes), '/api/me/second-factor/totp/confirm', {
		method: 'POST',
		body: { code },
		allowAnonymous: true
	});
	return out.recovery_codes;
}

/** GET /api/i18n/languages (Languages) */
export const Languages = v.object({
	languages: v.array(
		v.object({ code: v.string(), name: v.string(), native_name: v.string(), rtl: v.boolean() })
	),
	default: v.string()
});

/** The console's languages in the form of the language menu; the flag is named by the code */
export async function listLanguages(): Promise<
	{ code: string; name: string; native: string; flag: string; rtl: boolean }[]
> {
	const out = await api(wrapped(Languages), '/api/i18n/languages', { allowAnonymous: true });
	return out.languages.map((l) => ({
		code: l.code,
		name: l.name,
		native: l.native_name,
		flag: l.code,
		rtl: l.rtl
	}));
}
