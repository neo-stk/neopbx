/**
 * The logic of the Lookup providers page (docs/lookup.md): a provider's
 * state in words, the words of the failure codes, the form of the sheet
 * and what a save sends, the mapping as JSON for people, and moving a
 * provider in the order.
 */

import type {
	AuthKind,
	LookupMapping,
	LookupOAuth,
	LookupOAuthInput,
	LookupProvider,
	LookupProviderInput,
	LookupTemplate,
	Revocation
} from '#lib/api/lookup.ts';

export type ProviderState = 'working' | 'failing' | 'unused' | 'off' | 'signed_out' | 'refused';

/**
 * What a provider does now: waits for a sign-in or was refused one (OAuth
 * 2), answers, failed at its last lookup, was not asked yet, or is off.
 */
export function providerState(p: Pick<LookupProvider, 'enabled' | 'status' | 'oauth'>): ProviderState {
	if (!p.enabled) return 'off';
	if (p.oauth?.state === 'refused') return 'refused';
	if (needsSignIn(p.oauth)) return 'signed_out';
	if (p.status.last_error) return 'failing';
	if (!p.status.last_lookup_at) return 'unused';
	return 'working';
}

/** Whether an admin can sign in at the provider in the browser, and has not. */
export function needsSignIn(o: LookupOAuth | null): boolean {
	return o?.grant === 'authorization_code' && o.state !== 'signed_in';
}

/**
 * Whether people find contacts at the provider but cannot call them: its
 * mapping was stored before contacts had numbers, or leaves them out.
 */
export function missesNumbers(p: Pick<LookupProvider, 'mapping'>): boolean {
	return p.mapping.search !== null && p.mapping.contact.numbers.length === 0;
}

/** The key of why a provider refused the sign-in; its {reason} is OAuth 2's error code. */
export function refusedKey(o: Pick<LookupOAuth, 'error'>): string {
	return o.error === 'expired' ? 'lookup.expired_detail' : 'lookup.refused_detail';
}

/** The text of a sign-in's outcome in the address (?lookup_sign_in=), "" for a success. */
export function signInFailureKey(outcome: string): string {
	if (outcome === 'done') return '';
	if (outcome === 'ended') return 'lookup.sign_in_ended';
	if (outcome === 'other_provider') return 'lookup.sign_in_other_provider';
	return lastErrorKey(outcome);
}

/** Whether an ended sign-in may go on at the provider, because it was not told or did not confirm. */
export function mayGoOn(r: Revocation | undefined): boolean {
	return r === 'failed' || r === 'no_address';
}

export const STATE_KEY: Readonly<Record<ProviderState, string>> = {
	working: 'lookup.state_working',
	failing: 'lookup.state_failing',
	unused: 'lookup.state_unused',
	off: 'lookup.state_off',
	signed_out: 'lookup.state_signed_out',
	refused: 'lookup.state_refused'
};

export const STATE_TONE: Readonly<Record<ProviderState, string>> = {
	working: 'good',
	failing: 'danger',
	unused: 'waiting',
	off: 'neutral',
	signed_out: 'waiting',
	refused: 'danger'
};

/** The texts of the failure codes the server answers (lookup.Fail*). */
export const FAILURE_KEY: Readonly<Record<string, string>> = {
	timeout: 'lookup.failure.timeout',
	address_refused: 'lookup.failure.address_refused',
	unreachable: 'lookup.failure.unreachable',
	bad_status: 'lookup.failure.bad_status',
	answer_invalid: 'lookup.failure.answer_invalid',
	answer_too_large: 'lookup.failure.answer_too_large',
	secret_host: 'lookup.failure.secret_host',
	redirect_refused: 'lookup.failure.redirect_refused',
	sign_in_needed: 'lookup.failure.sign_in_needed',
	sign_in_refused: 'lookup.failure.sign_in_refused'
};

/** The key of a failure code, the unreachable one for a code the page does not know. */
export function failureKey(code: string): string {
	return FAILURE_KEY[code] ?? 'lookup.failure.unreachable';
}

/** The key of a failure code where the answer's status is not known, as in a provider's last error. */
export function lastErrorKey(code: string): string {
	return code === 'bad_status' ? 'lookup.failure.bad_status_any' : failureKey(code);
}

export const TEMPLATE_KEY: Readonly<Record<string, string>> = {
	neodesk: 'lookup.template_neodesk',
	rest_json: 'lookup.template_rest_json',
	custom: 'lookup.template_custom'
};

export const AUTH_KEY: Readonly<Record<AuthKind, string>> = {
	none: 'lookup.auth_none',
	api_key: 'lookup.auth_api_key',
	bearer: 'lookup.auth_bearer',
	basic: 'lookup.auth_basic',
	oauth2: 'lookup.auth_oauth2'
};

/** The sheet's fields as text. */
export interface ProviderForm {
	template: string;
	name: string;
	base_url: string;
	auth_kind: AuthKind;
	auth_header: string;
	auth_query: string;
	auth_username: string;
	oauth_grant: LookupOAuth['grant'];
	oauth_client_id: string;
	oauth_authorize_url: string;
	oauth_token_url: string;
	oauth_scopes: string;
	oauth_client_auth: LookupOAuth['client_auth'];
	oauth_issuer: string;
	oauth_revoke_url: string;
	/** The key of a new provider's redirect address */
	oauth_redirect_key: string;
	/** The provider's own redirect address is not registered there yet */
	oauth_old_redirect: boolean;
	/** Empty keeps the stored secret on a change */
	secret: string;
	/** Set to remove the stored secret */
	clear_secret: boolean;
	department_ids: string[];
	networks: string;
	timeout_ms: string;
	cache_seconds: string;
	search_limit: string;
	log_calls: boolean;
	enabled: boolean;
	/** The mapping as JSON */
	mapping: string;
}

/** JSON for people: two spaces. */
export function mappingText(m: LookupMapping): string {
	return JSON.stringify(m, null, 2);
}

/** Allowed networks one per line or separated by commas. */
export function parseNetworks(text: string): string[] {
	return text
		.split(/[\s,]+/)
		.map((s) => s.trim())
		.filter(Boolean);
}

const oauthForm = (o: LookupOAuth | null) => ({
	oauth_grant: o?.grant ?? ('authorization_code' as const),
	oauth_client_id: o?.client_id ?? '',
	oauth_authorize_url: o?.authorize_url ?? '',
	oauth_token_url: o?.token_url ?? '',
	oauth_scopes: o?.scopes ?? '',
	oauth_client_auth: o?.client_auth ?? ('basic' as const),
	oauth_issuer: o?.issuer ?? '',
	oauth_revoke_url: o?.revoke_url ?? '',
	oauth_redirect_key: '',
	oauth_old_redirect: o?.old_redirect ?? false
});

/** The form of a provider, or of a new one from a template. */
export function formOf(p: LookupProvider | null, template?: LookupTemplate): ProviderForm {
	if (p) {
		return {
			template: p.template,
			name: p.name,
			base_url: p.base_url,
			auth_kind: p.auth_kind,
			auth_header: p.auth_header,
			auth_query: p.auth_query,
			auth_username: p.auth_username,
			...oauthForm(p.oauth),
			secret: '',
			clear_secret: false,
			department_ids: [...p.department_ids],
			networks: p.allowed_networks.join('\n'),
			timeout_ms: String(p.timeout_ms),
			cache_seconds: String(p.cache_seconds),
			search_limit: String(p.search_limit),
			log_calls: p.log_calls,
			enabled: p.enabled,
			mapping: mappingText(p.mapping)
		};
	}
	return {
		template: template?.id ?? 'custom',
		name: '',
		base_url: '',
		auth_kind: (template?.auth_kind as AuthKind | undefined) ?? 'none',
		auth_header: template?.auth_header ?? '',
		auth_query: '',
		auth_username: '',
		...oauthForm(null),
		secret: '',
		clear_secret: false,
		department_ids: [],
		networks: '',
		timeout_ms: '2000',
		cache_seconds: '300',
		search_limit: '200',
		log_calls: false,
		enabled: true,
		mapping: template ? mappingText(template.mapping) : ''
	};
}

export type FormProblem =
	| 'name_required'
	| 'url_required'
	| 'timeout_range'
	| 'cache_range'
	| 'search_limit_range'
	| 'revoke_host'
	| 'mapping_json'
	| 'secret_required'
	| 'client_id_required'
	| 'client_secret_required';

/** What is wrong with the form before it goes to the server, by field. */
export function checkForm(
	f: ProviderForm,
	editing: LookupProvider | null
): Partial<Record<keyof ProviderForm, FormProblem>> {
	const out: Partial<Record<keyof ProviderForm, FormProblem>> = {};
	if (!f.name.trim()) out.name = 'name_required';
	if (!isURL(f.base_url)) out.base_url = 'url_required';
	const timeout = Number(f.timeout_ms);
	if (!Number.isInteger(timeout) || timeout < 200 || timeout > 10000) out.timeout_ms = 'timeout_range';
	const cache = Number(f.cache_seconds);
	if (!Number.isInteger(cache) || cache < 0 || cache > 3600) out.cache_seconds = 'cache_range';
	const searches = Number(f.search_limit);
	if (!Number.isInteger(searches) || searches < 10 || searches > 5000)
		out.search_limit = 'search_limit_range';
	if (f.mapping.trim() && parseMapping(f.mapping) === null) out.mapping = 'mapping_json';
	const oauth = f.auth_kind === 'oauth2';
	const browser = f.oauth_grant === 'authorization_code';
	if (oauth) {
		if (!f.oauth_client_id.trim()) out.oauth_client_id = 'client_id_required';
		if (!isURL(f.oauth_token_url)) out.oauth_token_url = 'url_required';
		if (browser && !isURL(f.oauth_authorize_url)) out.oauth_authorize_url = 'url_required';
		if (f.oauth_issuer.trim() && !isURL(f.oauth_issuer)) out.oauth_issuer = 'url_required';
		if (f.oauth_revoke_url.trim() && hostOf(f.oauth_revoke_url) !== hostOf(f.oauth_token_url))
			out.oauth_revoke_url = 'revoke_host';
	}
	// A new address carries no secret over: the server binds it to the host
	// it goes to, and with OAuth 2 to the one its tokens go to as well.
	// Neither does another way to sign in.
	const before = editing?.oauth?.token_url ?? editing?.base_url ?? '';
	const hostChanged =
		editing &&
		editing.secret_set &&
		(hostOf(before) !== hostOf(oauth ? f.oauth_token_url : f.base_url) ||
			hostOf(editing.base_url) !== hostOf(f.base_url) ||
			(editing.auth_kind === 'oauth2') !== oauth);
	// A client that signs a person in may be one without a secret
	const optional = oauth && browser && !(editing?.secret_set && hostChanged);
	if (
		f.auth_kind !== 'none' &&
		!optional &&
		!f.secret &&
		!f.clear_secret &&
		(!editing || !editing.secret_set || hostChanged)
	)
		out.secret = oauth ? 'client_secret_required' : 'secret_required';
	return out;
}

const isURL = (s: string) => /^https?:\/\/\S+$/i.test(s.trim());

/** The host of an address in lower case with its port, "" when it does not read. */
export function hostOf(url: string): string {
	try {
		return new URL(url.trim()).host.toLowerCase();
	} catch {
		return '';
	}
}

/** The mapping of its JSON, null when it is not an object. */
export function parseMapping(text: string): LookupMapping | null {
	try {
		const v: unknown = JSON.parse(text);
		return v && typeof v === 'object' && !Array.isArray(v) ? (v as LookupMapping) : null;
	} catch {
		return null;
	}
}

/**
 * What a save sends: everything for a new provider; for a change only what
 * differs from the provider, and the secret only when one was typed or is
 * to be removed.
 */
export function payloadOf(f: ProviderForm, editing: LookupProvider | null): LookupProviderInput {
	const all: LookupProviderInput = {
		name: f.name.trim(),
		enabled: f.enabled,
		base_url: f.base_url.trim(),
		auth_kind: f.auth_kind,
		auth_header: f.auth_kind === 'api_key' ? f.auth_header.trim() : '',
		auth_query: f.auth_kind === 'api_key' && !f.auth_header.trim() ? f.auth_query.trim() : '',
		auth_username: f.auth_kind === 'basic' ? f.auth_username.trim() : '',
		allowed_networks: parseNetworks(f.networks),
		department_ids: [...f.department_ids],
		timeout_ms: Number(f.timeout_ms),
		cache_seconds: Number(f.cache_seconds),
		search_limit: Number(f.search_limit),
		log_calls: f.log_calls
	};
	if (f.auth_kind === 'oauth2') {
		all.oauth = {
			grant: f.oauth_grant,
			client_id: f.oauth_client_id.trim(),
			authorize_url: f.oauth_grant === 'authorization_code' ? f.oauth_authorize_url.trim() : '',
			token_url: f.oauth_token_url.trim(),
			scopes: f.oauth_scopes.trim().split(/\s+/).join(' '),
			client_auth: f.oauth_client_auth,
			issuer: f.oauth_issuer.trim(),
			revoke_url: f.oauth_revoke_url.trim(),
			...(f.oauth_redirect_key ? { redirect_key: f.oauth_redirect_key } : {}),
			// It only ever ends
			...(editing?.oauth?.old_redirect && !f.oauth_old_redirect ? { old_redirect: false } : {})
		} satisfies LookupOAuthInput;
	}
	const mapping = f.mapping.trim() ? parseMapping(f.mapping) : null;
	if (mapping) all.mapping = mapping;
	if (f.clear_secret) all.secret = '';
	else if (f.secret) all.secret = f.secret;
	if (!editing) return { template: f.template, ...all };
	const out: LookupProviderInput = {};
	const before = formOf(editing);
	const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);
	const old = payloadOf({ ...before, secret: '', clear_secret: false }, null);
	for (const k of Object.keys(all) as (keyof LookupProviderInput)[]) {
		if (k === 'secret') continue;
		if (!same(all[k], old[k])) (out as Record<string, unknown>)[k] = all[k];
	}
	if ('secret' in all) out.secret = all.secret;
	return out;
}

/** The ids in a new order with one provider moved up (-1) or down (1). */
export function moved(ids: readonly string[], id: string, by: -1 | 1): string[] {
	const i = ids.indexOf(id);
	const j = i + by;
	if (i < 0 || j < 0 || j >= ids.length) return [...ids];
	const out = [...ids];
	[out[i], out[j]] = [out[j] as string, out[i] as string];
	return out;
}
