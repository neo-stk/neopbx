// @vitest-environment node
/**
 * The rules of the provider sheet, the directory tab and the sign-in
 * page's provider buttons (lib/identity/identity.ts).
 */
import { describe, expect, test } from 'vitest';
import {
	authTimeNote,
	cleanRules,
	defaultPort,
	directoryBody,
	directoryProblems,
	directoryValues,
	fieldOfCode,
	networkProblem,
	providerBody,
	providerCheckHref,
	providerErrorKey,
	providerProblems,
	providerValues,
	ruleProblems,
	signInMethod,
	startHref,
	stepUpHref,
	urlProblem
} from '../../../src/lib/identity/identity.ts';
import type { OidcProvider } from '../../../src/lib/api/identity.ts';

const provider: OidcProvider = {
	id: '1',
	name: 'Fernhill Login',
	icon_set: false,
	icon_url: '',
	enabled: true,
	position: 1,
	issuer_url: 'https://login.fernhill.example/realms/fernhill',
	client_id: 'neopbx',
	client_secret_set: true,
	scopes: 'openid profile email',
	use_pkce: true,
	authorization_url: '',
	token_url: '',
	userinfo_url: '',
	jwks_url: '',
	end_session_url: '',
	allowed_networks: [],
	claim_username: 'preferred_username',
	claim_email: 'email',
	claim_name: 'name',
	claim_groups: 'groups',
	auto_provision: true,
	link_by_email: false,
	default_department_id: '1',
	default_role: 'user',
	group_map: [{ group: 'phone-managers', role: 'manager', department_id: '1' }],
	sign_out_at_provider: false,
	fresh_sign_in_days: 0,
	refresh_check_hours: 0,
	linked_accounts: 2,
	redirect_url: 'https://pbx.fernhill.example/api/auth/oidc/callback',
	backchannel_logout_url: 'https://pbx.fernhill.example/api/auth/oidc/1/backchannel-logout',
	created_at: '2026-12-05T09:00:00.000Z',
	updated_at: '2026-12-05T09:00:00.000Z',
	auth_time_claim: 'sent',
	refresh_token_sent: 'unknown',
	kind: ''
};

describe('the provider buttons', () => {
	test('the start address carries the return path and remember me', () => {
		expect(startHref('3', '/users?page=2', true)).toBe(
			'/api/auth/oidc/3/start?return_to=%2Fusers%3Fpage%3D2&remember=1'
		);
		expect(startHref('3', null, false)).toBe('/api/auth/oidc/3/start');
		expect(stepUpHref('/settings?tab=sso')).toBe('/api/auth/oidc/step-up?return_to=%2Fsettings%3Ftab%3Dsso');
	});

	test('a refusal of the callback has its sentence, anything else none', () => {
		expect(providerErrorKey('no_account')).toBe('identity.error_no_account');
		expect(providerErrorKey('provider_refused')).toBe('identity.error_provider_refused');
		expect(providerErrorKey('toString')).toBeNull();
		expect(providerErrorKey('')).toBeNull();
		expect(providerErrorKey(null)).toBeNull();
	});

	test('an account says how it signs in', () => {
		expect(signInMethod({ identity_source: 'oidc', identity_provider_name: 'Fernhill Login' })).toEqual({
			key: 'identity.source_oidc',
			values: { name: 'Fernhill Login' }
		});
		expect(signInMethod({ identity_source: 'ldap', identity_provider_name: '' }).key).toBe(
			'identity.source_ldap'
		);
		expect(signInMethod({ identity_source: 'local', identity_provider_name: '' }).key).toBe(
			'identity.source_local'
		);
	});
});

describe('the checks the server makes again', () => {
	test('networks', () => {
		for (const ok of ['10.20.0.0/16', '192.168.50.10', 'fd00::/8', '::1', ''])
			expect(networkProblem(ok)).toBe('');
		for (const bad of ['10.20.0.0/33', '300.1.1.1', 'intranet', '10.0.0.0/8/1', 'fd00::/129'])
			expect(networkProblem(bad)).toBe('identity.network_invalid');
	});

	test('addresses the server fetches: https, http only with a private network', () => {
		expect(urlProblem('', true, false)).toBe('identity.url_required');
		expect(urlProblem('', false, false)).toBe('');
		expect(urlProblem('https://login.example/realm', true, false)).toBe('');
		expect(urlProblem('http://10.20.0.5:8080/realm', true, false)).toBe('identity.url_https');
		expect(urlProblem('http://10.20.0.5:8080/realm', true, true)).toBe('');
		expect(urlProblem('https://user:pw@login.example', true, false)).toBe('identity.url_invalid');
		expect(urlProblem('ftp://login.example', true, false)).toBe('identity.url_invalid');
		expect(urlProblem('no url', true, false)).toBe('identity.url_invalid');
	});

	test('a rule needs a group, a role, and a department for a department role', () => {
		const rows = [
			{ group: '', role: 'manager', department_id: '1' },
			{ group: 'it', role: '', department_id: '1' },
			{ group: 'it', role: 'manager', department_id: '' },
			{ group: 'it', role: 'system_admin', department_id: '' },
			{ group: 'it', role: 'user', department_id: '2' }
		];
		expect(ruleProblems(rows, ['owner', 'system_admin'])).toEqual({
			0: 'identity.rule_group_required',
			1: 'identity.rule_role_required',
			2: 'identity.rule_department_required'
		});
		expect(
			cleanRules([{ group: ' it ', role: 'system_admin', department_id: '3' }], ['system_admin'])
		).toEqual([{ group: 'it', role: 'system_admin', department_id: '' }]);
	});

	test('fields of the sheet', () => {
		const v = providerValues(null, '1');
		expect(v.use_pkce).toBe(true);
		expect(v.default_department_id).toBe('1');
		expect(providerProblems(v)).toEqual({
			name: 'identity.name_required',
			issuer_url: 'identity.url_required',
			client_id: 'identity.client_id_required'
		});
		const filled = {
			...v,
			name: 'X',
			issuer_url: 'http://10.0.0.1/realm',
			client_id: 'c',
			claim_groups: 'has space'
		};
		expect(providerProblems(filled)).toEqual({
			issuer_url: 'identity.url_https',
			claim_groups: 'identity.claim_invalid'
		});
		expect(providerProblems({ ...filled, allowed_networks: ['10.0.0.0/8'], claim_groups: 'groups' })).toEqual(
			{}
		);
		for (const days of [-1, 3651, 1.5])
			expect(
				providerProblems({
					...filled,
					allowed_networks: ['10.0.0.0/8'],
					claim_groups: 'groups',
					fresh_sign_in_days: days
				})
			).toEqual({ fresh_sign_in_days: 'identity.fresh_sign_in_days_invalid' });
		for (const hours of [-1, 169, 0.5])
			expect(
				providerProblems({
					...filled,
					allowed_networks: ['10.0.0.0/8'],
					claim_groups: 'groups',
					refresh_check_hours: hours
				})
			).toEqual({ refresh_check_hours: 'api_errors.refresh_check_invalid' });
	});

	test('the field of a refusal', () => {
		expect(fieldOfCode('issuer_invalid')).toBe('issuer_url');
		expect(fieldOfCode('only_owner_assigns')).toBe('group_map');
		expect(fieldOfCode('internal')).toBeNull();
		expect(fieldOfCode(undefined)).toBeNull();
	});
});

describe('what the provider sheet sends', () => {
	test('a new provider sends every field, the secret only when typed', () => {
		const v = {
			...providerValues(null, '1'),
			name: ' Fernhill ',
			issuer_url: 'https://x.example',
			client_id: 'c'
		};
		const body = providerBody(v, null, ['system_admin']);
		expect(body.name).toBe('Fernhill');
		expect(body.use_pkce).toBe(true);
		expect('client_secret' in body).toBe(false);
		expect(providerBody({ ...v, client_secret: 's3cret' }, null, []).client_secret).toBe('s3cret');
	});

	test('a change sends only what changed; the stored secret stays unless removing is asked for', () => {
		const loaded = providerValues(provider, '1');
		expect(providerBody({ ...loaded }, loaded, [])).toEqual({});
		expect(providerBody({ ...loaded, enabled: false }, loaded, [])).toEqual({ enabled: false });
		expect(providerBody({ ...loaded, fresh_sign_in_days: 30 }, loaded, [])).toEqual({
			fresh_sign_in_days: 30
		});
		expect(providerBody({ ...loaded, remove_secret: true }, loaded, [])).toEqual({ client_secret: '' });
		const map = [{ group: 'it', role: 'system_admin', department_id: '1' }];
		expect(providerBody({ ...loaded, group_map: map }, loaded, ['system_admin'])).toEqual({
			group_map: [{ group: 'it', role: 'system_admin', department_id: '' }]
		});
	});
});

describe('the directory tab', () => {
	test('defaults are StartTLS on 389 with the certificate checked', () => {
		const v = directoryValues(null);
		expect(v.security).toBe('starttls');
		expect(v.port).toBe(389);
		expect(v.skip_verify).toBe(false);
		expect(defaultPort('ldaps')).toBe(636);
		expect(defaultPort('none')).toBe(389);
	});

	test('an enabled directory needs a host and a base DN; filters need {username}', () => {
		const v = { ...directoryValues(null), enabled: true };
		expect(directoryProblems(v)).toEqual({
			host: 'identity.host_required',
			base_dn: 'identity.base_dn_required'
		});
		const set = { ...v, host: 'dc1.fernhill.example', base_dn: 'ou=people,dc=fernhill,dc=example' };
		expect(directoryProblems(set)).toEqual({});
		expect(directoryProblems({ ...set, user_filter: '(uid=x)', port: 0, timeout_seconds: 61 })).toEqual({
			user_filter: 'identity.needs_username',
			port: 'identity.port_invalid',
			timeout_seconds: 'identity.timeout_invalid'
		});
		expect(directoryProblems({ ...set, host: 'ldap://dc1' }).host).toBe('identity.host_invalid');
	});

	test('a save sends the changed fields; an empty password field keeps the stored one', () => {
		const v = {
			...directoryValues(null),
			host: ' dc1.fernhill.example ',
			port: 636,
			security: 'ldaps' as const
		};
		expect(directoryBody(v, ['host', 'port', 'security', 'bind_password'], [])).toEqual({
			host: 'dc1.fernhill.example',
			port: 636,
			security: 'ldaps'
		});
		expect(directoryBody({ ...v, bind_password: 'svc' }, ['bind_password'], [])).toEqual({
			bind_password: 'svc'
		});
		expect(directoryBody({ ...v, allowed_networks: [' 10.0.0.0/8 ', ''] }, ['allowed_networks'], [])).toEqual(
			{
				allowed_networks: ['10.0.0.0/8']
			}
		);
	});
});

describe('the tabs of Settings', () => {
	test('each tab needs its permission; the page falls back to an allowed one', async () => {
		const { TABS, allowedTab, tabAllowed } = await import('../../../src/lib/settings/tabs.ts');
		const integrations = (p: string) => p === 'integration.view';
		expect(TABS.filter((tab) => tabAllowed(tab, integrations))).toEqual(['sso', 'directory']);
		expect(allowedTab('general', integrations)).toBe('sso');
		expect(allowedTab('directory', integrations)).toBe('directory');
		const config = (p: string) => p === 'server.config';
		expect(TABS.filter((tab) => tabAllowed(tab, config))).toEqual([
			'general',
			'appearance',
			'network',
			'media',
			'certificates',
			'calling',
			'signin',
			'mail',
			'fax',
			'recordings',
			'speech'
		]);
	});
});

describe('auth_time, which confirmations need', () => {
	test('the sheet speaks when the last sign-in had none, or for Microsoft Entra ID before one had it', () => {
		expect(authTimeNote({ auth_time_claim: 'sent' }, '', 'Fernhill Login')).toBeNull();
		expect(authTimeNote({ auth_time_claim: 'unknown' }, 'keycloak', 'Fernhill Login')).toBeNull();
		expect(authTimeNote(null, '', 'Fernhill Login')).toBeNull();
		expect(authTimeNote({ auth_time_claim: 'missing' }, 'keycloak', 'Fernhill Login')).toEqual({
			key: 'identity.auth_time_missing',
			name: 'Fernhill Login',
			kind: 'keycloak',
			missing: true
		});
		expect(authTimeNote({ auth_time_claim: 'missing' }, 'microsoft_entra_id', 'Entra')?.key).toBe(
			'identity.auth_time_missing_entra'
		);
		expect(authTimeNote({ auth_time_claim: 'unknown' }, 'microsoft_entra_id', 'Entra')).toMatchObject({
			key: 'identity.auth_time_entra',
			missing: false
		});
		expect(authTimeNote(null, 'microsoft_entra_id', 'Entra')?.key).toBe('identity.auth_time_entra');
		expect(authTimeNote({ auth_time_claim: 'sent' }, 'microsoft_entra_id', 'Entra')).toBeNull();
	});

	test('the docs section of each kind of provider', () => {
		const base = 'https://neopbx.org/docs/administration/provider-check#';
		expect(providerCheckHref('microsoft_entra_id')).toBe(base + 'microsoft-entra-id');
		expect(providerCheckHref('keycloak')).toBe(base + 'keycloak');
		expect(providerCheckHref('authentik')).toBe(base + 'authentik');
		expect(providerCheckHref('')).toBe(base + 'what-neopbx-asks-for');
	});
});
