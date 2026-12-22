/**
 * /api/users: accounts, their memberships, system role, password links,
 * app invitations, second factor, sessions and panel access. The shapes are those of
 * neopbx-server/openapi/openapi.json (User, UserPage, UserCreated,
 * PasswordLink, SessionPage, PanelAccess); docs/accounts.md describes the
 * model. The server checks every permission and answers 404 for an account
 * the permission does not reach.
 */

import * as v from 'valibot';
import { Ok, api, wrapped } from './client.ts';

/** A time from the API: RFC 3339 UTC with milliseconds */
const Time = v.string();
const TimeOrNull = v.nullable(v.string());

export const Membership = v.object({
	department_id: v.string(),
	department_name: v.string(),
	/** The role's key in the department */
	role: v.string(),
	/** The role's name in the console language */
	role_label: v.string()
});
export type Membership = v.InferOutput<typeof Membership>;

export const User = v.object({
	id: v.string(),
	username: v.string(),
	display_name: v.string(),
	email: v.string(),
	/** The address was proven to be the account's (an admin set it, a mailed link confirmed it, or the source verified it) */
	email_confirmed: v.boolean(),
	first_name: v.string(),
	last_name: v.string(),
	language: v.string(),
	time_zone: v.string(),
	formats: v.string(),
	clock: v.picklist(['', '12h', '24h']),
	status: v.picklist(['active', 'disabled']),
	/** local (a password here), ldap (the directory's password) or oidc (a provider) */
	identity_source: v.picklist(['local', 'ldap', 'oidc']),
	/** The provider of an oidc account; '' otherwise */
	identity_provider_id: v.string(),
	identity_provider_name: v.string(),
	/** A provider the help knows by its issuer (microsoft_entra_id, keycloak, authentik); '' otherwise */
	identity_provider_kind: v.string(),
	/** '' for none */
	system_role: v.string(),
	system_role_label: v.string(),
	second_factor: v.picklist(['', 'totp', 'passkey']),
	has_password: v.boolean(),
	memberships: v.array(Membership),
	last_sign_in_at: TimeOrNull,
	password_changed_at: TimeOrNull,
	disabled_at: TimeOrNull,
	created_at: Time,
	updated_at: Time
});
export type User = v.InferOutput<typeof User>;

/** A list page of the API: the items, all that match, and the window asked for */
export function pageOf<S extends v.GenericSchema>(item: S) {
	return v.object({ items: v.array(item), total: v.number(), limit: v.number(), offset: v.number() });
}

export const UserPage = pageOf(User);
export type UserPage = v.InferOutput<typeof UserPage>;

export const PasswordLink = v.object({
	/** The console's /set-password address with the token after # */
	url: v.string(),
	expires_at: Time,
	/** The link also went to the account's address by mail */
	mail_queued: v.boolean()
});
export type PasswordLink = v.InferOutput<typeof PasswordLink>;

export const UserCreated = v.object({ user: User, password_link: v.nullable(PasswordLink) });
export type UserCreated = v.InferOutput<typeof UserCreated>;

export const Session = v.object({
	id: v.string(),
	created_at: Time,
	last_seen_at: Time,
	/** null: no fixed end */
	expires_at: TimeOrNull,
	remember: v.boolean(),
	ip: v.string(),
	user_agent: v.string(),
	/** The session this request came with */
	current: v.boolean(),
	/** The account an admin views the console as in this session */
	impersonating_id: v.nullable(v.string())
});
export type Session = v.InferOutput<typeof Session>;

export const SessionPage = pageOf(Session);

export const ActiveSession = v.object({
	...Session.entries,
	account_id: v.string(),
	username: v.string(),
	display_name: v.string(),
	can_end: v.boolean()
});
export type ActiveSession = v.InferOutput<typeof ActiveSession>;

export const ActiveSessionPage = pageOf(ActiveSession);
export type ActiveSessionPage = v.InferOutput<typeof ActiveSessionPage>;

export const AppSession = v.object({
	id: v.string(),
	name: v.string(),
	kind: v.picklist(['mobile', 'desktop']),
	created_at: Time,
	last_used_at: Time,
	expires_at: Time,
	device_id: v.optional(v.string())
});
export type AppSession = v.InferOutput<typeof AppSession>;

export const AppSessionPage = pageOf(AppSession);

export const Ended = v.object({ ended: v.number() });

export const LEVELS = ['none', 'read', 'write'] as const;
export type Level = (typeof LEVELS)[number];

/** Panel access rows of a role or an account: section to level; a section without a row is not capped */
export const PanelAccessRows = v.object({ sections: v.record(v.string(), v.picklist(LEVELS)) });
export type PanelAccessRows = v.InferOutput<typeof PanelAccessRows>;

export interface UserQuery {
	q?: string;
	status?: '' | 'active' | 'disabled';
	department_id?: string;
	limit: number;
	offset: number;
}

export function listUsers(query: UserQuery, signal?: AbortSignal): Promise<UserPage> {
	return api(wrapped(UserPage), '/api/users', { query: { ...query }, signal });
}

export function getUser(id: string, signal?: AbortSignal): Promise<User> {
	return api(wrapped(User), `/api/users/${encodeURIComponent(id)}`, { signal });
}

export interface NewUser {
	username: string;
	email?: string;
	first_name?: string;
	last_name?: string;
	language?: string;
	time_zone?: string;
	department_id: string;
	role: string;
	/** Left out: the answer carries a one-time password link */
	password?: string;
	/** Mails the password link to the account's address when the server can send mail; on unless false */
	send_mail?: boolean;
}

export function createUser(body: NewUser): Promise<UserCreated> {
	return api(wrapped(UserCreated), '/api/users', { method: 'POST', body });
}

export interface UserChange {
	email?: string;
	/** An admin vouches that the address is the account's (true) or takes that back */
	email_confirmed?: boolean;
	first_name?: string;
	last_name?: string;
	language?: string;
	time_zone?: string;
	formats?: string;
	clock?: string;
}

/**
 * Changes the fields sent. With `version`, the updated_at of the copy the
 * change was made on, the server refuses it with 412 changed_meanwhile when
 * the account changed since.
 */
export function updateUser(id: string, body: UserChange, version?: string): Promise<User> {
	return api(wrapped(User), `/api/users/${encodeURIComponent(id)}`, {
		method: 'PATCH',
		body,
		...(version ? { headers: { 'If-Match': `"${version}"` } } : {})
	});
}

/** A person's picture after a change: its version (null without one) and where it came from */
export const AvatarState = v.object({
	avatar_version: v.nullable(v.string()),
	avatar_source: v.picklist(['', 'upload', 'admin', 'provider', 'directory'])
});
export type AvatarState = v.InferOutput<typeof AvatarState>;

/** Sets a person's profile picture (account.edit); it counts as their own */
export function setUserAvatar(id: string, file: Blob): Promise<AvatarState> {
	return api(wrapped(AvatarState), `/api/users/${encodeURIComponent(id)}/avatar`, {
		method: 'PUT',
		body: file
	});
}

export function removeUserAvatar(id: string): Promise<AvatarState> {
	return api(wrapped(AvatarState), `/api/users/${encodeURIComponent(id)}/avatar`, { method: 'DELETE' });
}

export function deleteUser(id: string): Promise<unknown> {
	return api(Ok, `/api/users/${encodeURIComponent(id)}`, { method: 'DELETE' });
}

export function disableUser(id: string): Promise<User> {
	return api(wrapped(User), `/api/users/${encodeURIComponent(id)}/disable`, { method: 'POST' });
}

export function enableUser(id: string): Promise<User> {
	return api(wrapped(User), `/api/users/${encodeURIComponent(id)}/enable`, { method: 'POST' });
}

/** Where an account signs in: a password here, the directory's entry (found by the username without a DN), or a person of a provider */
export type SignInSource =
	| { source: 'local' }
	| { source: 'ldap'; dn?: string }
	| { source: 'oidc'; provider_id: string; subject: string };

/** Changes where the account signs in; every way into it from before ends. Needs a step-up and account.edit in every department */
export function setSignInSource(id: string, body: SignInSource): Promise<User> {
	return api(wrapped(User), `/api/users/${encodeURIComponent(id)}/sign-in-source`, { method: 'PUT', body });
}

/** '' takes the system role away */
export function setSystemRole(id: string, role: string): Promise<User> {
	return api(wrapped(User), `/api/users/${encodeURIComponent(id)}/system-role`, {
		method: 'PUT',
		body: { role }
	});
}

const SignInChanges = v.object({
	email: v.string(),
	email_confirmed: v.boolean(),
	email_confirmed_by_holder: v.boolean(),
	source: v.picklist(['local', 'ldap', 'oidc']),
	provider: v.string(),
	/** One row per kind and party, the last time first, with how often */
	changes: v.array(
		v.object({
			at: Time,
			by: v.string(),
			via: v.string(),
			count: v.number(),
			what: v.picklist([
				'password_link',
				'password_set',
				'password_reset',
				'email',
				'email_confirmed',
				'app_invitation',
				'app_invitation_used',
				'app_setup_finished',
				'identity_linked',
				'second_factor_removed',
				'passkey_removed',
				'account_created'
			])
		})
	)
});
export type SignInChanges = v.InferOutput<typeof SignInChanges>;

/** The address, sign-in source and what other parties did to how one signs in as the account, shown before a first system role */
export function signInChanges(id: string): Promise<SignInChanges> {
	return api(wrapped(SignInChanges), `/api/users/${encodeURIComponent(id)}/sign-in-changes`);
}

/** A new one-time password link; with sendMail it also goes to the account's address */
export function createPasswordLink(id: string, sendMail = false): Promise<PasswordLink> {
	return api(wrapped(PasswordLink), `/api/users/${encodeURIComponent(id)}/password-link`, {
		method: 'POST',
		...(sendMail ? { body: { send_mail: true } } : {})
	});
}

/** The hours an app invitation can work, the default first (docs/app-sign-in.md, Invitation) */
export const INVITATION_HOURS = [24, 1, 72, 168] as const;
export type InvitationHours = (typeof INVITATION_HOURS)[number];

export const AppInvitation = v.object({
	id: v.string(),
	state: v.picklist(['open', 'unusable', 'used', 'withdrawn', 'replaced', 'expired']),
	created_at: Time,
	expires_at: Time,
	/** The username of the admin who made it */
	created_by: v.string(),
	mailed: v.boolean(),
	ended_at: TimeOrNull,
	used_via: v.picklist(['', 'app', 'browser']),
	used_ip: v.string(),
	used_install: v.string()
});
export type AppInvitation = v.InferOutput<typeof AppInvitation>;

export const AppInvitationPage = v.object({
	items: v.array(AppInvitation),
	total: v.number(),
	limit: v.number(),
	offset: v.number(),
	/** The account can get an invitation now: never signed in, no password or passkey */
	possible: v.boolean()
});
export type AppInvitationPage = v.InferOutput<typeof AppInvitationPage>;

export const AppInvitationCreated = v.object({
	invitation: AppInvitation,
	/** https://<server>/invite#v=1&secret=...: in this answer only */
	link: v.string(),
	server: v.string(),
	mail_queued: v.boolean()
});
export type AppInvitationCreated = v.InferOutput<typeof AppInvitationCreated>;

/** GET /api/users/{id}/app-invitations: the newest invitations, open ones first */
export function listAppInvitations(id: string, signal?: AbortSignal): Promise<AppInvitationPage> {
	return api(wrapped(AppInvitationPage), `/api/users/${encodeURIComponent(id)}/app-invitations`, { signal });
}

/** POST /api/users/{id}/app-invitations: needs a step-up; ends the account's open invitation */
export function createAppInvitation(
	id: string,
	hours: InvitationHours,
	sendMail = false
): Promise<AppInvitationCreated> {
	return api(wrapped(AppInvitationCreated), `/api/users/${encodeURIComponent(id)}/app-invitations`, {
		method: 'POST',
		body: { hours, ...(sendMail ? { send_mail: true } : {}) }
	});
}

/** DELETE /api/users/{id}/app-invitations/{invitation_id}: the code stops working at once */
export function withdrawAppInvitation(id: string, invitationId: string): Promise<unknown> {
	return api(Ok, `/api/users/${encodeURIComponent(id)}/app-invitations/${encodeURIComponent(invitationId)}`, {
		method: 'DELETE'
	});
}

/** A disabled directory account lets its entry go; needs a step-up */
export function releaseDirectoryEntry(id: string): Promise<User> {
	return api(wrapped(User), `/api/users/${encodeURIComponent(id)}/directory-entry/release`, {
		method: 'POST'
	});
}

/** Needs a step-up (the admin's own password) within five minutes */
export function removeSecondFactor(id: string): Promise<User> {
	return api(wrapped(User), `/api/users/${encodeURIComponent(id)}/second-factor`, { method: 'DELETE' });
}

export function listActiveSessions(
	params: { limit?: number; offset?: number } = {},
	signal?: AbortSignal
): Promise<ActiveSessionPage> {
	const q = new URLSearchParams();
	if (params.limit !== undefined) q.set('limit', String(params.limit));
	if (params.offset !== undefined) q.set('offset', String(params.offset));
	const qs = q.toString();
	return api(wrapped(ActiveSessionPage), `/api/sessions${qs ? `?${qs}` : ''}`, { signal });
}

export function listUserSessions(id: string, signal?: AbortSignal): Promise<Session[]> {
	return api(wrapped(SessionPage), `/api/users/${encodeURIComponent(id)}/sessions`, { signal }).then(
		(p) => p.items
	);
}

export function endUserSessions(id: string): Promise<number> {
	return api(wrapped(Ended), `/api/users/${encodeURIComponent(id)}/sessions`, { method: 'DELETE' }).then(
		(e) => e.ended
	);
}

export function endUserSession(id: string, sessionId: string): Promise<unknown> {
	return api(Ok, `/api/users/${encodeURIComponent(id)}/sessions/${encodeURIComponent(sessionId)}`, {
		method: 'DELETE'
	});
}

export function getUserPanelAccess(id: string, signal?: AbortSignal): Promise<PanelAccessRows> {
	return api(wrapped(PanelAccessRows), `/api/users/${encodeURIComponent(id)}/panel-access`, { signal });
}

/** Replaces the account's rows: a section left out is not capped */
export function setUserPanelAccess(id: string, sections: Record<string, Level>): Promise<PanelAccessRows> {
	return api(wrapped(PanelAccessRows), `/api/users/${encodeURIComponent(id)}/panel-access`, {
		method: 'PUT',
		body: { sections }
	});
}

/** What POST /api/users/email-confirmations did: the accounts marked, and the others with the reason */
export const EmailConfirmations = v.object({
	confirmed_ids: v.array(v.string()),
	skipped: v.array(v.object({ user_id: v.string(), code: v.string() }))
});
export type EmailConfirmations = v.InferOutput<typeof EmailConfirmations>;

/** Marks the addresses of these accounts as confirmed (a step-up first; each account the admin may manage) */
export function confirmEmails(userIds: readonly string[]): Promise<EmailConfirmations> {
	return api(wrapped(EmailConfirmations), '/api/users/email-confirmations', {
		method: 'POST',
		body: { user_ids: userIds }
	});
}
