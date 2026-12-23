/**
 * Lookup providers: the systems the server asks who a number belongs to,
 * NeoDesk first (docs/lookup.md). Shapes as in openapi.json
 * (LookupProvider, LookupProviderPage, LookupTemplatePage, LookupMapping,
 * LookupContact, LookupContactPage, LookupTest, LookupOAuth,
 * LookupSearchProvider).
 *
 *   GET    /api/lookup/templates                the shipped templates
 *   GET    /api/lookup/providers                the providers in their order
 *   POST   /api/lookup/providers                add (step-up for sessions)
 *   PUT    /api/lookup/providers/order          a new order (step-up)
 *   GET    /api/lookup/providers/{id}           one provider
 *   PATCH  /api/lookup/providers/{id}           change (step-up)
 *   DELETE /api/lookup/providers/{id}           remove (step-up)
 *   POST   /api/lookup/providers/{id}/test      ask about a number
 *   POST   /api/lookup/providers/{id}/sign-in   start the OAuth 2 sign-in (step-up)
 *   DELETE /api/lookup/providers/{id}/sign-in   forget it (step-up)
 *   GET    /api/lookup/redirect-url             an address for a new provider
 *   GET    /api/lookup/search/providers         where one can search and add contacts
 *   GET    /api/lookup/search                   contacts by a text
 *   POST   /api/lookup/providers/{id}/contacts  a new contact
 */

import * as v from 'valibot';
import { api, wrapped } from './client.ts';
import { pageOf } from './users.ts';

export const AUTH_KINDS = ['none', 'api_key', 'bearer', 'basic', 'oauth2'] as const;
export type AuthKind = (typeof AUTH_KINDS)[number];

export const NUMBER_FORMATS = ['e164', 'e164_no_plus', 'national', 'international_00'] as const;

export const LookupRequest = v.object({
	method: v.picklist(['GET', 'POST', 'PUT', 'PATCH']),
	path: v.string(),
	headers: v.array(v.object({ name: v.string(), value: v.string() })),
	content_type: v.string(),
	body: v.string(),
	answer: v.picklist(['json', 'xml']),
	items: v.string()
});
export type LookupRequest = v.InferOutput<typeof LookupRequest>;

export const LookupMapping = v.object({
	number_formats: v.array(v.picklist(NUMBER_FORMATS)),
	lookup: LookupRequest,
	/** Who an e-mail address belongs to; null for none */
	lookup_email: v.nullable(LookupRequest),
	contact: v.object({
		id: v.string(),
		name: v.string(),
		first_name: v.string(),
		last_name: v.string(),
		company: v.string(),
		email: v.string(),
		open_url: v.string(),
		open_url_template: v.string(),
		numbers: v.array(v.string()),
		fields: v.array(v.object({ label: v.string(), path: v.string() })),
		devices: v.nullable(
			v.object({
				items: v.string(),
				id: v.string(),
				name: v.string(),
				online: v.string(),
				open_url: v.string()
			})
		)
	}),
	search: v.nullable(LookupRequest),
	create: v.nullable(LookupRequest),
	journal: v.nullable(LookupRequest)
});
export type LookupMapping = v.InferOutput<typeof LookupMapping>;

export const LookupTemplate = v.object({
	id: v.string(),
	auth_kind: v.string(),
	auth_header: v.string(),
	mapping: LookupMapping
});
export type LookupTemplate = v.InferOutput<typeof LookupTemplate>;
export const LookupTemplatePage = pageOf(LookupTemplate);

export const LookupStatus = v.object({
	last_lookup_at: v.nullable(v.string()),
	/** A failure code: timeout, address_refused, ...; "" when it answered */
	last_error: v.string(),
	last_error_at: v.nullable(v.string()),
	last_journal_at: v.nullable(v.string()),
	last_journal_error: v.string(),
	last_journal_error_at: v.nullable(v.string())
});
export type LookupStatus = v.InferOutput<typeof LookupStatus>;

export const LookupOAuth = v.object({
	grant: v.picklist(['authorization_code', 'client_credentials']),
	client_id: v.string(),
	authorize_url: v.string(),
	token_url: v.string(),
	scopes: v.string(),
	client_auth: v.picklist(['basic', 'body']),
	/** How the provider names itself, "" when not set */
	issuer: v.string(),
	/** Where a sign-in is ended, "" when not set */
	revoke_url: v.string(),
	/** The provider's own redirect address */
	redirect_url: v.string(),
	state: v.picklist(['signed_in', 'signed_out', 'refused']),
	signed_in_at: v.nullable(v.string()),
	signed_in_by: v.string(),
	/** OAuth 2's error code, refused or expired; "" while it works */
	error: v.string(),
	error_at: v.nullable(v.string())
});
export type LookupOAuth = v.InferOutput<typeof LookupOAuth>;

/** Whether a provider was told that its sign-in ended */
const Revocation = v.picklist(['none', 'done', 'failed', 'no_address']);
export type Revocation = v.InferOutput<typeof Revocation>;

export const LookupProvider = v.object({
	id: v.string(),
	name: v.string(),
	template: v.string(),
	enabled: v.boolean(),
	position: v.number(),
	base_url: v.string(),
	auth_kind: v.picklist(AUTH_KINDS),
	auth_header: v.string(),
	auth_query: v.string(),
	auth_username: v.string(),
	secret_set: v.boolean(),
	/** null for every other auth_kind */
	oauth: v.nullable(LookupOAuth),
	allowed_networks: v.array(v.string()),
	department_ids: v.array(v.string()),
	timeout_ms: v.number(),
	cache_seconds: v.number(),
	/** Searches of one person in an hour */
	search_limit: v.number(),
	/** Only in the answer of a change and of a sign-out */
	revocation: v.optional(Revocation),
	log_calls: v.boolean(),
	/** The logged call carries the mood score of a recorded call */
	send_sentiment: v.boolean(),
	mapping: LookupMapping,
	status: LookupStatus,
	created_at: v.string(),
	updated_at: v.string()
});
export type LookupProvider = v.InferOutput<typeof LookupProvider>;
export const LookupProviderPage = pageOf(LookupProvider);
export type LookupProviderPage = v.InferOutput<typeof LookupProviderPage>;

export const LookupDevice = v.object({
	id: v.string(),
	name: v.string(),
	/** null when the provider does not say */
	online: v.nullable(v.boolean()),
	/** An http or https link, such as a NeoDesk remote session; "" for none */
	open_url: v.string()
});
export type LookupDevice = v.InferOutput<typeof LookupDevice>;

export const LookupContact = v.object({
	provider_id: v.string(),
	provider_name: v.string(),
	id: v.string(),
	name: v.string(),
	company: v.string(),
	email: v.string(),
	open_url: v.string(),
	/** In E.164 */
	numbers: v.array(v.string()),
	fields: v.array(v.object({ label: v.string(), value: v.string() })),
	devices: v.array(LookupDevice)
});
export type LookupContact = v.InferOutput<typeof LookupContact>;
export const LookupContactPage = v.object({
	...pageOf(LookupContact).entries,
	/** The providers that did not answer */
	failed_provider_ids: v.array(v.string()),
	/** Those left out, because the person searched them too often */
	limited_providers: v.array(v.object({ id: v.string(), retry_after_seconds: v.number() }))
});
export type LookupContactPage = v.InferOutput<typeof LookupContactPage>;

export const LookupSearchProvider = v.object({
	id: v.string(),
	name: v.string(),
	can_search: v.boolean(),
	can_add_contact: v.boolean()
});
export type LookupSearchProvider = v.InferOutput<typeof LookupSearchProvider>;
export const LookupSearchProviderPage = pageOf(LookupSearchProvider);

export const LookupTest = v.object({
	number: v.string(),
	/** The address asked about, "" for a number */
	email: v.string(),
	found: v.boolean(),
	contact: v.nullable(LookupContact),
	requests: v.array(
		v.object({
			method: v.string(),
			url: v.string(),
			status: v.number(),
			duration_ms: v.number(),
			error: v.string()
		})
	),
	duration_ms: v.number(),
	error: v.string()
});
export type LookupTest = v.InferOutput<typeof LookupTest>;

/** The OAuth 2 settings a create or a change sends */
export type LookupOAuthInput = Partial<
	Pick<
		LookupOAuth,
		'grant' | 'client_id' | 'authorize_url' | 'token_url' | 'scopes' | 'client_auth' | 'issuer' | 'revoke_url'
	>
> & {
	/** From lookupRedirect(), for a provider that comes to OAuth 2 */
	redirect_key?: string;
};

/** What a create or a change sends; a change sends only what changed. */
export interface LookupProviderInput {
	name?: string;
	template?: string;
	enabled?: boolean;
	base_url?: string;
	auth_kind?: AuthKind;
	auth_header?: string;
	auth_query?: string;
	auth_username?: string;
	/** Write-only: left out keeps it, "" removes it */
	secret?: string;
	oauth?: LookupOAuthInput;
	allowed_networks?: string[];
	department_ids?: string[];
	timeout_ms?: number;
	cache_seconds?: number;
	search_limit?: number;
	log_calls?: boolean;
	send_sentiment?: boolean;
	mapping?: LookupMapping;
}

const path = (id: string) => `/api/lookup/providers/${encodeURIComponent(id)}`;

export function listLookupTemplates(signal?: AbortSignal): Promise<LookupTemplate[]> {
	return api(wrapped(LookupTemplatePage), '/api/lookup/templates', { signal }).then((p) => p.items);
}

export function listLookupProviders(
	query: { limit: number; offset: number },
	signal?: AbortSignal
): Promise<LookupProviderPage> {
	return api(wrapped(LookupProviderPage), '/api/lookup/providers', { query: { ...query }, signal });
}

export function createLookupProvider(body: LookupProviderInput): Promise<LookupProvider> {
	return api(wrapped(LookupProvider), '/api/lookup/providers', { method: 'POST', body });
}

export function updateLookupProvider(id: string, body: LookupProviderInput): Promise<LookupProvider> {
	return api(wrapped(LookupProvider), path(id), { method: 'PATCH', body });
}

/** Removes a provider and answers whether it was told that its sign-in ended. */
export function deleteLookupProvider(id: string): Promise<Revocation> {
	return api(wrapped(Deleted), path(id), { method: 'DELETE' }).then((x) => x.revocation);
}

export function orderLookupProviders(ids: string[]): Promise<LookupProviderPage> {
	return api(wrapped(LookupProviderPage), '/api/lookup/providers/order', { method: 'PUT', body: { ids } });
}

export function testLookupProvider(
	id: string,
	who: { number: string } | { email: string }
): Promise<LookupTest> {
	return api(wrapped(LookupTest), `${path(id)}/test`, { method: 'POST', body: who });
}

const Deleted = v.object({ deleted: v.literal(true), revocation: Revocation });
const Redirect = v.object({ redirect_url: v.string(), redirect_key: v.string() });
export type LookupRedirect = v.InferOutput<typeof Redirect>;
const AuthorizeURL = v.object({ authorize_url: v.string() });

/** The address to register at a new provider with OAuth 2, another one each time. */
export function lookupRedirect(signal?: AbortSignal): Promise<LookupRedirect> {
	return api(wrapped(Redirect), '/api/lookup/redirect-url', { signal });
}

/** Starts the sign-in at a provider and answers the address the browser goes to. */
export function startLookupSignIn(id: string): Promise<string> {
	return api(wrapped(AuthorizeURL), `${path(id)}/sign-in`, { method: 'POST' }).then((x) => x.authorize_url);
}

export function endLookupSignIn(id: string): Promise<LookupProvider> {
	return api(wrapped(LookupProvider), `${path(id)}/sign-in`, { method: 'DELETE' });
}

export function listLookupSearchProviders(signal?: AbortSignal): Promise<LookupSearchProvider[]> {
	return api(wrapped(LookupSearchProviderPage), '/api/lookup/search/providers', { signal }).then(
		(p) => p.items
	);
}

export function searchLookupContacts(q: string, signal?: AbortSignal): Promise<LookupContactPage> {
	return api(wrapped(LookupContactPage), '/api/lookup/search', { query: { q }, signal });
}

export interface NewLookupContact {
	number: string;
	first_name: string;
	last_name: string;
	company: string;
	email: string;
}

export function createLookupContact(providerId: string, body: NewLookupContact): Promise<LookupContact> {
	return api(wrapped(LookupContact), `${path(providerId)}/contacts`, { method: 'POST', body });
}
