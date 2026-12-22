/**
 * Sign-in through OpenID Connect providers and an LDAP directory
 * (docs/identity.md): what the sign-in page offers
 * (GET /api/auth/sign-in-options), the providers' settings
 * (/api/settings/oidc/providers, integration.view and integration.edit),
 * the discovery test, and the directory's settings and test
 * (/api/settings/ldap). Secrets are write-only: the answers only say
 * whether one is set. Shapes as in openapi.json (SignInOptions, SignedOut,
 * OIDCProvider, OIDCProviderPage, OIDCDiscovery, LDAPSettings, LDAPTest,
 * GroupRule).
 */

import * as v from 'valibot';
import { Ok, api, wrapped } from './client.ts';
import { pageOf } from './users.ts';

export const SignInOptions = v.object({
	providers: v.array(v.object({ id: v.string(), name: v.string(), icon_url: v.string() })),
	directory: v.boolean()
});
export type SignInOptions = v.InferOutput<typeof SignInOptions>;

/** The sign-in page's choices besides the password; no session needed */
export function getSignInOptions(signal?: AbortSignal): Promise<SignInOptions> {
	return api(wrapped(SignInOptions), '/api/auth/sign-in-options', {
		allowAnonymous: true,
		...(signal ? { signal } : {})
	});
}

/** The answer of POST /api/auth/logout */
export const SignedOut = v.object({ provider_sign_out_url: v.string() });
export type SignedOut = v.InferOutput<typeof SignedOut>;

export const GroupRule = v.object({
	group: v.string(),
	role: v.string(),
	/** '' for a system role */
	department_id: v.string()
});
export type GroupRule = v.InferOutput<typeof GroupRule>;

export const OidcProviderIcon = v.object({ icon_set: v.boolean(), icon_url: v.string() });
export type OidcProviderIcon = v.InferOutput<typeof OidcProviderIcon>;

export const OidcProvider = v.object({
	id: v.string(),
	name: v.string(),
	enabled: v.boolean(),
	position: v.number(),
	issuer_url: v.string(),
	client_id: v.string(),
	client_secret_set: v.boolean(),
	...OidcProviderIcon.entries,
	scopes: v.string(),
	use_pkce: v.boolean(),
	authorization_url: v.string(),
	token_url: v.string(),
	userinfo_url: v.string(),
	jwks_url: v.string(),
	end_session_url: v.string(),
	allowed_networks: v.array(v.string()),
	claim_username: v.string(),
	claim_email: v.string(),
	claim_name: v.string(),
	claim_groups: v.string(),
	auto_provision: v.boolean(),
	link_by_email: v.boolean(),
	default_department_id: v.string(),
	default_role: v.string(),
	group_map: v.array(GroupRule),
	sign_out_at_provider: v.boolean(),
	fresh_sign_in_days: v.number(),
	/** How often the server asks the provider about each person, in hours; 0: never */
	refresh_check_hours: v.number(),
	linked_accounts: v.number(),
	/** Only in accountsStopping's answer: how many accounts a value of fresh_sign_in_days would stop */
	accounts_stopping: v.optional(v.number()),
	/** The callback to register at the provider */
	redirect_url: v.string(),
	/** The address to register at the provider for its sign-outs */
	backchannel_logout_url: v.string(),
	created_at: v.string(),
	updated_at: v.string(),
	/** Whether the last sign-in's ID token carried auth_time; confirmations need it */
	auth_time_claim: v.picklist(['sent', 'missing', 'unknown']),
	/** Whether the last sign-in brought a refresh token; refresh_check_hours needs it */
	refresh_token_sent: v.picklist(['sent', 'missing', 'unknown']),
	/** A provider the help knows by its issuer; '' otherwise */
	kind: v.string()
});
export type OidcProvider = v.InferOutput<typeof OidcProvider>;

export const OidcProviderPage = pageOf(OidcProvider);
export type OidcProviderPage = v.InferOutput<typeof OidcProviderPage>;

/** What a create or a change sends; client_secret left out keeps it, '' removes it */
export type OidcProviderInput = Partial<
	Omit<
		OidcProvider,
		| keyof OidcProviderIcon
		| 'id'
		| 'client_secret_set'
		| 'linked_accounts'
		| 'redirect_url'
		| 'backchannel_logout_url'
		| 'refresh_token_sent'
		| 'created_at'
		| 'updated_at'
		| 'auth_time_claim'
		| 'kind'
	>
> & { client_secret?: string };

export function listOidcProviders(
	query: { limit: number; offset: number },
	signal?: AbortSignal
): Promise<OidcProviderPage> {
	return api(wrapped(OidcProviderPage), '/api/settings/oidc/providers', { query: { ...query }, signal });
}

export function createOidcProvider(body: OidcProviderInput): Promise<OidcProvider> {
	return api(wrapped(OidcProvider), '/api/settings/oidc/providers', { method: 'POST', body });
}

export function updateOidcProvider(id: string, body: OidcProviderInput): Promise<OidcProvider> {
	return api(wrapped(OidcProvider), `/api/settings/oidc/providers/${encodeURIComponent(id)}`, {
		method: 'PATCH',
		body
	});
}

/** How many accounts of the provider would stop at once with this fresh_sign_in_days (#1109) */
export async function accountsStopping(id: string, days: number, signal?: AbortSignal): Promise<number> {
	const p = await api(wrapped(OidcProvider), `/api/settings/oidc/providers/${encodeURIComponent(id)}`, {
		query: { if_fresh_sign_in_days: days },
		signal
	});
	return p.accounts_stopping ?? 0;
}

export function deleteOidcProvider(id: string): Promise<unknown> {
	return api(Ok, `/api/settings/oidc/providers/${encodeURIComponent(id)}`, { method: 'DELETE' });
}

export function setOidcProviderIcon(id: string, file: File): Promise<OidcProviderIcon> {
	return api(wrapped(OidcProviderIcon), `/api/settings/oidc/providers/${encodeURIComponent(id)}/icon`, {
		method: 'PUT',
		body: file
	});
}

export function removeOidcProviderIcon(id: string): Promise<unknown> {
	return api(Ok, `/api/settings/oidc/providers/${encodeURIComponent(id)}/icon`, { method: 'DELETE' });
}

export const OidcDiscovery = v.object({
	issuer: v.string(),
	authorization_endpoint: v.string(),
	token_endpoint: v.string(),
	userinfo_endpoint: v.string(),
	jwks_uri: v.string(),
	end_session_endpoint: v.string(),
	signing_keys: v.number(),
	/** A provider the help knows by its issuer; '' otherwise */
	kind: v.string(),
	/** The provider takes the claims parameter: every sign-in asks it for auth_time */
	asks_auth_time: v.boolean()
});
export type OidcDiscovery = v.InferOutput<typeof OidcDiscovery>;

export interface DiscoverInput {
	issuer_url: string;
	allowed_networks: string[];
	authorization_url?: string;
	token_url?: string;
	userinfo_url?: string;
	jwks_url?: string;
	end_session_url?: string;
}

export const OidcRedirectUrl = v.object({ redirect_url: v.string() });

/** The callback address to register at a provider, the one a saved provider shows */
export function getOidcRedirectUrl(signal?: AbortSignal): Promise<string> {
	return api(wrapped(OidcRedirectUrl), '/api/settings/oidc/redirect-url', { signal }).then(
		(r) => r.redirect_url
	);
}

/** Reads the issuer's discovery document and keys; nothing is saved */
export function discoverOidc(body: DiscoverInput): Promise<OidcDiscovery> {
	return api(wrapped(OidcDiscovery), '/api/settings/oidc/discover', { method: 'POST', body });
}

/** What a directory sync did, or with dry_run would do */
export const LdapSync = v.object({
	/** The last sync that got an answer */
	at: v.string(),
	/** The directory did not answer the last try */
	failed: v.boolean(),
	/** Why it changed nothing; '' when it did not hold back */
	held: v.picklist(['', 'empty', 'missing', 'roles']),
	people: v.number(),
	accounts: v.number(),
	missing: v.number(),
	updated: v.number(),
	roles: v.number(),
	created: v.number(),
	/** People without an account the sync could not make one for */
	skipped: v.number()
});
export type LdapSync = v.InferOutput<typeof LdapSync>;

export const LdapSettings = v.object({
	enabled: v.boolean(),
	host: v.string(),
	port: v.number(),
	security: v.picklist(['none', 'starttls', 'ldaps']),
	skip_verify: v.boolean(),
	ca_certificate: v.string(),
	bind_dn: v.string(),
	bind_password_set: v.boolean(),
	base_dn: v.string(),
	user_filter: v.string(),
	direct_bind_dn: v.string(),
	attr_username: v.string(),
	attr_email: v.string(),
	attr_name: v.string(),
	group_base_dn: v.string(),
	group_filter: v.string(),
	attr_group_name: v.string(),
	attr_entry_id: v.string(),
	hold_back_percent: v.number(),
	unchecked_alert_hours: v.number(),
	/** Names, addresses and roles follow the directory this often without a sign-in; 0: never */
	sync_hours: v.number(),
	sync_create: v.boolean(),
	timeout_seconds: v.number(),
	allowed_networks: v.array(v.string()),
	auto_create: v.boolean(),
	default_department_id: v.string(),
	default_role: v.string(),
	group_map: v.array(GroupRule),
	linked_accounts: v.number(),
	/** Accounts whose directory entry the server let go last, and why */
	released_accounts: v.array(
		v.object({
			username: v.string(),
			dn: v.string(),
			reason: v.picklist(['shared_dn', 'admin']),
			at: v.string()
		})
	),
	last_sync: v.nullable(LdapSync)
});
export type LdapSettings = v.InferOutput<typeof LdapSettings>;

/** What a change or a test sends; bind_password left out keeps it, '' removes it */
export type LdapInput = Partial<
	Omit<LdapSettings, 'bind_password_set' | 'linked_accounts' | 'released_accounts' | 'last_sync'>
> & {
	bind_password?: string;
};

export function getLdapSettings(signal?: AbortSignal): Promise<LdapSettings> {
	return api(wrapped(LdapSettings), '/api/settings/ldap', { signal });
}

export function saveLdapSettings(body: LdapInput): Promise<LdapSettings> {
	return api(wrapped(LdapSettings), '/api/settings/ldap', { method: 'PATCH', body });
}

/** Runs a sync with the saved settings now; dry_run only says what it would do. Needs a step-up */
export function syncLdap(body: { dry_run?: boolean; accept_role_changes?: boolean }): Promise<LdapSync> {
	return api(wrapped(LdapSync), '/api/settings/ldap/sync', { method: 'POST', body });
}

export const LdapTest = v.object({
	found: v.boolean(),
	username: v.string(),
	display_name: v.string(),
	email: v.string(),
	dn: v.string(),
	groups: v.array(v.string()),
	/** entryUUID or objectGUID; '' when the entry has no id, so accounts follow its DN */
	entry_id_attribute: v.string()
});
export type LdapTest = v.InferOutput<typeof LdapTest>;

/** Tries the settings sent over the saved ones; nothing is saved */
export function testLdap(body: LdapInput & { username?: string }): Promise<LdapTest> {
	return api(wrapped(LdapTest), '/api/settings/ldap/test', { method: 'POST', body });
}
