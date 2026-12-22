/**
 * The rules of the sign-in through providers and the directory, apart
 * from the markup (unit tested): the address of a provider's sign-in
 * button, the sentence of a refusal the callback sends back, the forms of
 * the provider sheet and the directory tab and what they send, the checks
 * the server makes again, and how an account says where it signs in.
 */

import type {
	GroupRule,
	LdapInput,
	LdapSettings,
	LdapSync,
	OidcProvider,
	OidcProviderInput
} from '#lib/api/identity.ts';
import type { User } from '#lib/api/users.ts';
import { DOCS_URL } from '#lib/util/links.ts';

/** The provider's sign-in start, with where to go afterwards and whether to remember the session */
export function startHref(id: string, returnPath: string | null, remember: boolean): string {
	const q = new URLSearchParams();
	if (returnPath) q.set('return_to', returnPath);
	if (remember) q.set('remember', '1');
	const s = q.toString();
	return `/api/auth/oidc/${encodeURIComponent(id)}/start${s ? `?${s}` : ''}`;
}

/** The section of the provider check page (docs) for a provider's kind */
const PROVIDER_CHECK_SECTION: Readonly<Record<string, string>> = {
	microsoft_entra_id: 'microsoft-entra-id',
	keycloak: 'keycloak',
	authentik: 'authentik'
};

/** Where the docs say how to check a provider of this kind ('' for any other) */
export function providerCheckHref(kind: string): string {
	return `${DOCS_URL}/administration/provider-check#${PROVIDER_CHECK_SECTION[kind] ?? 'what-neopbx-asks-for'}`;
}

/**
 * What a provider's settings say of auth_time, which confirmations of
 * protected changes need: the last sign-in's ID token had none (missing),
 * or the provider is Microsoft Entra ID, which sends it only after an
 * administrator adds the optional claim (before a sign-in showed it).
 * null when there is nothing to say.
 */
export function authTimeNote(
	p: Pick<OidcProvider, 'auth_time_claim'> | null,
	kind: string,
	name: string
): { key: string; name: string; kind: string; missing: boolean } | null {
	const entra = kind === 'microsoft_entra_id';
	if (p?.auth_time_claim === 'missing')
		return {
			key: entra ? 'identity.auth_time_missing_entra' : 'identity.auth_time_missing',
			name,
			kind,
			missing: true
		};
	if (entra && p?.auth_time_claim !== 'sent')
		return { key: 'identity.auth_time_entra', name, kind, missing: false };
	return null;
}

/** The provider step-up's start, coming back to the page */
export function stepUpHref(returnPath: string): string {
	return `/api/auth/oidc/step-up?${new URLSearchParams({ return_to: returnPath }).toString()}`;
}

/** The sentences of the codes the callback puts into /login?error= */
export const PROVIDER_ERROR: Readonly<Record<string, string>> = {
	sign_in_ended: 'identity.error_sign_in_ended',
	provider_unavailable: 'identity.error_provider_unavailable',
	provider_refused: 'identity.error_provider_refused',
	no_account: 'identity.error_no_account',
	account_disabled: 'identity.error_account_disabled',
	account_signs_in_otherwise: 'identity.error_signs_in_otherwise',
	external_name_invalid: 'identity.error_name_invalid'
};

/** The key of a refusal's sentence, or null for no or an unknown code */
export function providerErrorKey(code: string | null | undefined): string | null {
	if (!code || !Object.hasOwn(PROVIDER_ERROR, code)) return null;
	return PROVIDER_ERROR[code] ?? null;
}

/** How an account signs in, as the key of the sentence and its values */
export function signInMethod(u: Pick<User, 'identity_source' | 'identity_provider_name'>): {
	key: string;
	values: Record<string, string>;
} {
	if (u.identity_source === 'oidc')
		return { key: 'identity.source_oidc', values: { name: u.identity_provider_name || '?' } };
	if (u.identity_source === 'ldap') return { key: 'identity.source_ldap', values: {} };
	return { key: 'identity.source_local', values: {} };
}

/** An address or a network in CIDR form, IPv4 or IPv6: '' when it reads, else the key of why not */
export function networkProblem(entry: string): string {
	const s = entry.trim();
	if (!s) return '';
	const [addr, bits, ...rest] = s.split('/');
	if (rest.length || !addr) return 'identity.network_invalid';
	const v4 = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/.exec(addr);
	if (v4) {
		if (v4.slice(1).some((o) => Number(o) > 255)) return 'identity.network_invalid';
		if (bits !== undefined && !(/^\d{1,2}$/.test(bits) && Number(bits) <= 32))
			return 'identity.network_invalid';
		return '';
	}
	if (/^[0-9a-f:]+$/i.test(addr) && addr.includes(':')) {
		if (bits !== undefined && !(/^\d{1,3}$/.test(bits) && Number(bits) <= 128))
			return 'identity.network_invalid';
		return '';
	}
	return 'identity.network_invalid';
}

/** The key of what is wrong with an address the server is to fetch, or '' */
export function urlProblem(raw: string, required: boolean, allowHttp: boolean): string {
	const s = raw.trim();
	if (!s) return required ? 'identity.url_required' : '';
	let u: URL;
	try {
		u = new URL(s);
	} catch {
		return 'identity.url_invalid';
	}
	if (u.username || u.password || u.hash || !u.hostname) return 'identity.url_invalid';
	if (u.protocol === 'https:') return '';
	if (u.protocol === 'http:') return allowHttp ? '' : 'identity.url_https';
	return 'identity.url_invalid';
}

/** A group map rule as the editor holds it */
export type RuleRow = GroupRule;

/**
 * The key of what is wrong with each rule, by its place: a group is
 * needed, and a department role a department. systemRoles are the keys of
 * the system roles (they take no department).
 */
export function ruleProblems(
	rows: readonly RuleRow[],
	systemRoles: readonly string[]
): Record<number, string> {
	const out: Record<number, string> = {};
	rows.forEach((r, i) => {
		if (!r.group.trim()) out[i] = 'identity.rule_group_required';
		else if (!r.role) out[i] = 'identity.rule_role_required';
		else if (!systemRoles.includes(r.role) && !r.department_id) out[i] = 'identity.rule_department_required';
	});
	return out;
}

/** The rules as the server takes them: trimmed, a system role without a department */
export function cleanRules(rows: readonly RuleRow[], systemRoles: readonly string[]): GroupRule[] {
	return rows.map((r) => ({
		group: r.group.trim(),
		role: r.role,
		department_id: systemRoles.includes(r.role) ? '' : r.department_id
	}));
}

/** The provider sheet's values: the provider's fields, with the secret to send ('' keeps it) */
export interface ProviderValues {
	[field: string]: unknown;
	name: string;
	enabled: boolean;
	issuer_url: string;
	client_id: string;
	/** Typed here: sent only when set or when removing is asked for */
	client_secret: string;
	remove_secret: boolean;
	scopes: string;
	use_pkce: boolean;
	authorization_url: string;
	token_url: string;
	userinfo_url: string;
	jwks_url: string;
	end_session_url: string;
	allowed_networks: string[];
	claim_username: string;
	claim_email: string;
	claim_name: string;
	claim_groups: string;
	auto_provision: boolean;
	link_by_email: boolean;
	default_department_id: string;
	default_role: string;
	group_map: RuleRow[];
	sign_out_at_provider: boolean;
	fresh_sign_in_days: number;
	refresh_check_hours: number;
}

const URL_FIELDS = ['authorization_url', 'token_url', 'userinfo_url', 'jwks_url', 'end_session_url'] as const;

/** The sheet's values for a provider, or for a new one in the default department */
export function providerValues(p: OidcProvider | null, defaultDepartment: string): ProviderValues {
	return {
		name: p?.name ?? '',
		enabled: p?.enabled ?? true,
		issuer_url: p?.issuer_url ?? '',
		client_id: p?.client_id ?? '',
		client_secret: '',
		remove_secret: false,
		scopes: p?.scopes ?? 'openid profile email',
		use_pkce: p?.use_pkce ?? true,
		authorization_url: p?.authorization_url ?? '',
		token_url: p?.token_url ?? '',
		userinfo_url: p?.userinfo_url ?? '',
		jwks_url: p?.jwks_url ?? '',
		end_session_url: p?.end_session_url ?? '',
		allowed_networks: [...(p?.allowed_networks ?? [])],
		claim_username: p?.claim_username ?? 'preferred_username',
		claim_email: p?.claim_email ?? 'email',
		claim_name: p?.claim_name ?? 'name',
		claim_groups: p?.claim_groups ?? 'groups',
		auto_provision: p?.auto_provision ?? false,
		link_by_email: p?.link_by_email ?? false,
		default_department_id: p?.default_department_id ?? defaultDepartment,
		default_role: p?.default_role ?? 'user',
		group_map: (p?.group_map ?? []).map((r) => ({ ...r })),
		sign_out_at_provider: p?.sign_out_at_provider ?? false,
		fresh_sign_in_days: p?.fresh_sign_in_days ?? 0,
		refresh_check_hours: p?.refresh_check_hours ?? 0
	};
}

/** The key of what is wrong with each field of the sheet, by field */
export function providerProblems(v: ProviderValues): Partial<Record<string, string>> {
	const out: Partial<Record<string, string>> = {};
	const allowHttp = v.allowed_networks.some((n) => n.trim());
	if (!v.name.trim()) out.name = 'identity.name_required';
	else if (v.name.trim().length > 80) out.name = 'identity.name_too_long';
	const issuer = urlProblem(v.issuer_url, true, allowHttp);
	if (issuer) out.issuer_url = issuer;
	if (!v.client_id.trim()) out.client_id = 'identity.client_id_required';
	for (const f of URL_FIELDS) {
		const p = urlProblem(v[f], false, allowHttp);
		if (p) out[f] = p;
	}
	const badNet = v.allowed_networks.find((n) => networkProblem(n));
	if (badNet !== undefined) out.allowed_networks = 'identity.network_invalid';
	for (const f of ['claim_username', 'claim_email', 'claim_name', 'claim_groups'] as const)
		if (!/^[A-Za-z0-9_.:/-]{1,100}$/.test(v[f].trim())) out[f] = 'identity.claim_invalid';
	const days = Number(v.fresh_sign_in_days);
	if (!Number.isInteger(days) || days < 0 || days > 3650)
		out.fresh_sign_in_days = 'identity.fresh_sign_in_days_invalid';
	const hours = Number(v.refresh_check_hours);
	if (!Number.isInteger(hours) || hours < 0 || hours > 168)
		out.refresh_check_hours = 'api_errors.refresh_check_invalid';
	return out;
}

/**
 * What the sheet sends: for a new provider every field, for a change only
 * the fields that differ from the loaded ones. The secret goes only when
 * one was typed, or as '' when removing it was asked for.
 */
export function providerBody(
	v: ProviderValues,
	loaded: ProviderValues | null,
	systemRoles: readonly string[]
): OidcProviderInput {
	const next: OidcProviderInput = {
		name: v.name.trim(),
		enabled: v.enabled,
		issuer_url: v.issuer_url.trim(),
		client_id: v.client_id.trim(),
		scopes: v.scopes.trim().split(/\s+/).filter(Boolean).join(' '),
		use_pkce: v.use_pkce,
		authorization_url: v.authorization_url.trim(),
		token_url: v.token_url.trim(),
		userinfo_url: v.userinfo_url.trim(),
		jwks_url: v.jwks_url.trim(),
		end_session_url: v.end_session_url.trim(),
		allowed_networks: v.allowed_networks.map((n) => n.trim()).filter(Boolean),
		claim_username: v.claim_username.trim(),
		claim_email: v.claim_email.trim(),
		claim_name: v.claim_name.trim(),
		claim_groups: v.claim_groups.trim(),
		auto_provision: v.auto_provision,
		link_by_email: v.link_by_email,
		default_department_id: v.default_department_id,
		default_role: v.default_role,
		group_map: cleanRules(v.group_map, systemRoles),
		sign_out_at_provider: v.sign_out_at_provider,
		fresh_sign_in_days: Math.round(Number(v.fresh_sign_in_days)),
		refresh_check_hours: Math.round(Number(v.refresh_check_hours))
	};
	const out: OidcProviderInput = {};
	if (!loaded) Object.assign(out, next);
	else {
		const before = providerBody(loaded, null, systemRoles);
		for (const key of Object.keys(next) as (keyof OidcProviderInput)[]) {
			if (JSON.stringify(next[key]) !== JSON.stringify(before[key])) Object.assign(out, { [key]: next[key] });
		}
	}
	if (v.client_secret) out.client_secret = v.client_secret;
	else if (v.remove_secret) out.client_secret = '';
	return out;
}

/** The directory tab's values: the settings with the bind password to send ('' keeps it) */
export interface DirectoryValues {
	[field: string]: unknown;
	enabled: boolean;
	host: string;
	port: number;
	security: 'none' | 'starttls' | 'ldaps';
	skip_verify: boolean;
	ca_certificate: string;
	bind_dn: string;
	bind_password: string;
	base_dn: string;
	user_filter: string;
	direct_bind_dn: string;
	attr_username: string;
	attr_email: string;
	attr_name: string;
	group_base_dn: string;
	group_filter: string;
	attr_group_name: string;
	attr_entry_id: string;
	hold_back_percent: number;
	unchecked_alert_hours: number;
	sync_hours: number;
	sync_create: boolean;
	timeout_seconds: number;
	allowed_networks: string[];
	auto_create: boolean;
	default_department_id: string;
	default_role: string;
	group_map: RuleRow[];
}

/** The tab's values from the server's answer; the server's defaults while there is none */
export function directoryValues(s: LdapSettings | null): DirectoryValues {
	return {
		enabled: s?.enabled ?? false,
		host: s?.host ?? '',
		port: s?.port ?? 389,
		security: s?.security ?? 'starttls',
		skip_verify: s?.skip_verify ?? false,
		ca_certificate: s?.ca_certificate ?? '',
		bind_dn: s?.bind_dn ?? '',
		bind_password: '',
		base_dn: s?.base_dn ?? '',
		user_filter: s?.user_filter ?? '(sAMAccountName={username})',
		direct_bind_dn: s?.direct_bind_dn ?? '',
		attr_username: s?.attr_username ?? 'sAMAccountName',
		attr_email: s?.attr_email ?? 'mail',
		attr_name: s?.attr_name ?? 'displayName',
		group_base_dn: s?.group_base_dn ?? '',
		group_filter: s?.group_filter ?? '(member={dn})',
		attr_group_name: s?.attr_group_name ?? 'cn',
		attr_entry_id: s?.attr_entry_id ?? '',
		hold_back_percent: s?.hold_back_percent ?? 50,
		unchecked_alert_hours: s?.unchecked_alert_hours ?? 24,
		sync_hours: s?.sync_hours ?? 0,
		sync_create: s?.sync_create ?? false,
		timeout_seconds: s?.timeout_seconds ?? 10,
		allowed_networks: [...(s?.allowed_networks ?? [])],
		auto_create: s?.auto_create ?? false,
		default_department_id: s?.default_department_id ?? '',
		default_role: s?.default_role ?? 'user',
		group_map: (s?.group_map ?? []).map((r) => ({ ...r }))
	};
}

/** The port that goes with a way of securing the connection */
export function defaultPort(security: DirectoryValues['security']): number {
	return security === 'ldaps' ? 636 : 389;
}

/** The key of what is wrong with each field of the tab, by field */
export function directoryProblems(v: DirectoryValues): Partial<Record<string, string>> {
	const out: Partial<Record<string, string>> = {};
	if (v.enabled && !v.host.trim()) out.host = 'identity.host_required';
	else if (/[\s/@?#]/.test(v.host.trim())) out.host = 'identity.host_invalid';
	if (!Number.isInteger(v.port) || v.port < 1 || v.port > 65535) out.port = 'identity.port_invalid';
	if (v.enabled && !v.base_dn.trim() && !v.direct_bind_dn.trim()) out.base_dn = 'identity.base_dn_required';
	if (v.user_filter.trim() && !v.user_filter.includes('{username}'))
		out.user_filter = 'identity.needs_username';
	if (v.direct_bind_dn.trim() && !v.direct_bind_dn.includes('{username}'))
		out.direct_bind_dn = 'identity.needs_username';
	if (!Number.isInteger(v.timeout_seconds) || v.timeout_seconds < 1 || v.timeout_seconds > 60)
		out.timeout_seconds = 'identity.timeout_invalid';
	if (v.attr_entry_id.trim() && !/^([A-Za-z][A-Za-z0-9-]*|[0-9]+(\.[0-9]+)+)$/.test(v.attr_entry_id.trim()))
		out.attr_entry_id = 'identity.attr_entry_id_invalid';
	if (!Number.isInteger(v.hold_back_percent) || v.hold_back_percent < 1 || v.hold_back_percent > 100)
		out.hold_back_percent = 'identity.hold_back_invalid';
	if (
		!Number.isInteger(v.unchecked_alert_hours) ||
		v.unchecked_alert_hours < 1 ||
		v.unchecked_alert_hours > 720
	)
		out.unchecked_alert_hours = 'identity.unchecked_alert_invalid';
	if (!Number.isInteger(v.sync_hours) || v.sync_hours < 0 || v.sync_hours > 168)
		out.sync_hours = 'api_errors.refresh_check_invalid';
	else if (v.sync_hours > 0 && (!v.base_dn.trim() || v.direct_bind_dn.trim()))
		out.sync_hours = 'api_errors.directory_sync_needs_search';
	if (v.allowed_networks.some((n) => networkProblem(n))) out.allowed_networks = 'identity.network_invalid';
	return out;
}

/** What a sync counted, as the values of its sentence */
export function syncCounts(s: LdapSync): Record<'people' | 'updated' | 'roles' | 'created', number> {
	return { people: s.people, updated: s.updated, roles: s.roles, created: s.created };
}

/** Whether a sync changes nothing */
export function syncIsEmpty(s: LdapSync): boolean {
	return s.updated + s.roles + s.created === 0;
}

/** Why a sync changed nothing, as the key of the sentence and its values; null when it did not hold back */
export function syncHeld(s: LdapSync): { key: string; values: Record<string, number> } | null {
	if (s.held === 'empty') return { key: 'identity.sync_held_empty', values: {} };
	if (s.held === 'missing')
		return { key: 'identity.sync_held_missing', values: { missing: s.missing, accounts: s.accounts } };
	if (s.held === 'roles')
		return { key: 'identity.sync_held_roles', values: { roles: s.roles, accounts: s.accounts } };
	return null;
}

/** What the tab sends: the changed fields, and the bind password only when one was typed */
export function directoryBody(
	v: DirectoryValues,
	changed: readonly string[],
	systemRoles: readonly string[]
): LdapInput {
	const out: LdapInput = {};
	const set = <K extends keyof LdapInput>(key: K, value: LdapInput[K]) => {
		out[key] = value;
	};
	for (const field of changed) {
		switch (field) {
			case 'bind_password':
				if (v.bind_password) set('bind_password', v.bind_password);
				break;
			case 'allowed_networks':
				set('allowed_networks', v.allowed_networks.map((n) => n.trim()).filter(Boolean));
				break;
			case 'group_map':
				set('group_map', cleanRules(v.group_map, systemRoles));
				break;
			case 'port':
			case 'timeout_seconds':
			case 'hold_back_percent':
			case 'unchecked_alert_hours':
			case 'sync_hours':
				set(field, Math.round(Number(v[field])));
				break;
			case 'enabled':
			case 'skip_verify':
			case 'auto_create':
			case 'sync_create':
				set(field, Boolean(v[field]));
				break;
			case 'security':
				set('security', v.security);
				break;
			default:
				if (typeof v[field] === 'string') Object.assign(out, { [field]: (v[field] as string).trim() });
		}
	}
	return out;
}

/** The field a refusal of the server is about, by its code; null for the whole form */
export const FIELD_OF_CODE: Readonly<Record<string, string>> = {
	provider_name_invalid: 'name',
	provider_name_taken: 'name',
	issuer_invalid: 'issuer_url',
	client_id_required: 'client_id',
	networks_invalid: 'allowed_networks',
	scopes_invalid: 'scopes',
	default_role_invalid: 'default_role',
	group_map_invalid: 'group_map',
	refresh_check_invalid: 'refresh_check_hours',
	only_owner_assigns: 'group_map',
	ca_certificate_invalid: 'ca_certificate'
};

export function fieldOfCode(code: string | undefined): string | null {
	return code && Object.hasOwn(FIELD_OF_CODE, code) ? (FIELD_OF_CODE[code] ?? null) : null;
}
