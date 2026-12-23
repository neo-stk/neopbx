/**
 * The logic of the Lookup providers page (src/lib/lookup/providers.ts) and
 * the contact of a call (src/lib/webcaller/contact.ts), with the recorded
 * provider of tests/fixtures/lookup.
 */
import * as v from 'valibot';
import { describe, expect, test } from 'vitest';
import {
	LookupProvider,
	LookupProviderPage,
	type LookupMapping,
	type LookupOAuth
} from '../../../src/lib/api/lookup.ts';
import { PhonebookLookup } from '../../../src/lib/api/phonebook.ts';
import {
	checkForm,
	failureKey,
	formOf,
	lastErrorKey,
	missesNumbers,
	moved,
	needsSignIn,
	parseMapping,
	parseNetworks,
	payloadOf,
	providerState,
	refusedKey,
	signInFailureKey
} from '../../../src/lib/lookup/providers.ts';
import { byProvider, limitNotices } from '../../../src/lib/webcaller/lookupsearch.svelte.ts';
import { contactOf, deviceState, hasDetails, isUnknown } from '../../../src/lib/webcaller/contact.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import page from '../../fixtures/lookup/providers.json';
import lookup from '../../fixtures/lookup/phonebook-lookup.json';

const providers = v.parse(LookupProviderPage, page.data).items;
const neodesk = providers[0] as LookupProvider;
const crm = providers[1] as LookupProvider;

const oauth: LookupOAuth = {
	grant: 'authorization_code',
	client_id: 'neopbx',
	authorize_url: 'https://login.example.com/authorize',
	token_url: 'https://login.example.com/token',
	scopes: 'contacts.read',
	client_auth: 'basic',
	issuer: '',
	revoke_url: '',
	redirect_url: 'https://pbx.fernhill.example/api/lookup/callback/k1',
	old_redirect: false,
	state: 'signed_in',
	signed_in_at: '2026-12-23T08:00:00.000Z',
	signed_in_by: 'olivia',
	error: '',
	error_at: null
};
const signedIn: LookupProvider = { ...neodesk, auth_kind: 'oauth2', oauth };

describe('a provider in words', () => {
	test('a provider with OAuth 2 says when it waits for a sign-in', () => {
		expect(providerState(signedIn)).toBe('working');
		const out = { ...signedIn, oauth: { ...oauth, state: 'signed_out' as const } };
		expect(providerState(out)).toBe('signed_out');
		expect(providerState({ ...out, enabled: false })).toBe('off');
		const refused = { ...signedIn, oauth: { ...oauth, state: 'refused' as const, error: 'invalid_grant' } };
		expect(providerState(refused)).toBe('refused');
		expect(needsSignIn(refused.oauth)).toBe(true);
		// The server signs in by itself: there is nothing to sign in to
		const own = { ...oauth, grant: 'client_credentials' as const, state: 'signed_out' as const };
		expect(needsSignIn(own)).toBe(false);
		expect(providerState({ ...signedIn, oauth: own })).toBe('working');
		expect(refusedKey({ error: 'expired' })).toBe('lookup.expired_detail');
		expect(refusedKey({ error: 'invalid_grant' })).toBe('lookup.refused_detail');
	});

	test('only a mapping that can be searched and names no numbers says so', () => {
		expect(missesNumbers(crm)).toBe(false);
		const contact = { ...crm.mapping.contact, numbers: [] };
		expect(missesNumbers({ mapping: { ...crm.mapping, contact } })).toBe(true);
		expect(missesNumbers({ mapping: { ...crm.mapping, contact, search: null } })).toBe(false);
	});

	test('the outcome of a sign-in has its text', () => {
		expect(signInFailureKey('done')).toBe('');
		expect(signInFailureKey('ended')).toBe('lookup.sign_in_ended');
		expect(signInFailureKey('other_provider')).toBe('lookup.sign_in_other_provider');
		expect(signInFailureKey('sign_in_refused')).toBe('lookup.failure.sign_in_refused');
		expect(signInFailureKey('<b>')).toBe('lookup.failure.unreachable');
	});

	test('the state follows enabled and the last lookup', () => {
		expect(providerState(neodesk)).toBe('working');
		expect(providerState(crm)).toBe('off');
		expect(providerState({ ...neodesk, status: { ...neodesk.status, last_error: 'timeout' } })).toBe(
			'failing'
		);
		expect(providerState({ ...neodesk, status: { ...neodesk.status, last_lookup_at: null } })).toBe('unused');
	});

	test('failure codes have their own text, unknown ones the unreachable one', () => {
		expect(failureKey('timeout')).toBe('lookup.failure.timeout');
		expect(failureKey('address_refused')).toBe('lookup.failure.address_refused');
		expect(failureKey('something new')).toBe('lookup.failure.unreachable');
		expect(lastErrorKey('bad_status')).toBe('lookup.failure.bad_status_any');
		expect(lastErrorKey('redirect_refused')).toBe('lookup.failure.redirect_refused');
	});
});

describe('the sheet', () => {
	test('a change sends only what changed and never the stored secret', () => {
		const f = formOf(neodesk);
		expect(payloadOf(f, neodesk)).toEqual({});
		f.name = 'NeoDesk support';
		f.cache_seconds = '60';
		expect(payloadOf(f, neodesk)).toEqual({ name: 'NeoDesk support', cache_seconds: 60 });
		f.secret = 'new-token';
		expect(payloadOf(f, neodesk)).toMatchObject({ secret: 'new-token' });
		f.secret = '';
		f.clear_secret = true;
		expect(payloadOf(f, neodesk).secret).toBe('');
	});

	test('a new provider sends everything with its template', () => {
		const f = formOf(null);
		f.template = 'neodesk';
		f.name = 'NeoDesk';
		f.base_url = 'https://desk.example.com';
		f.auth_kind = 'bearer';
		f.secret = 'token';
		f.networks = '10.20.0.0/16, 192.0.2.7\n';
		f.mapping = JSON.stringify(neodesk.mapping);
		const body = payloadOf(f, null);
		expect(body).toMatchObject({
			template: 'neodesk',
			name: 'NeoDesk',
			auth_kind: 'bearer',
			auth_header: '',
			secret: 'token',
			allowed_networks: ['10.20.0.0/16', '192.0.2.7'],
			timeout_ms: 2000,
			cache_seconds: 300
		});
		expect(body.mapping?.lookup.path).toBe(neodesk.mapping.lookup.path);
	});

	test('a provider from before says once that its own address is registered', () => {
		const old = { ...signedIn, oauth: { ...oauth, old_redirect: true } };
		const f = formOf(old);
		expect(payloadOf(f, old)).toEqual({});
		f.oauth_old_redirect = false;
		expect(payloadOf(f, old).oauth).toMatchObject({ old_redirect: false });
		// One that is there never names a key, and a new one always does
		expect(payloadOf(f, old).oauth).not.toHaveProperty('redirect_key');
		const fresh = { ...formOf(null), auth_kind: 'oauth2' as const, oauth_redirect_key: 'k1' };
		expect(payloadOf(fresh, null).oauth).toMatchObject({ redirect_key: 'k1' });
		expect(payloadOf(fresh, null).oauth).not.toHaveProperty('old_redirect');
	});

	test('a revocation address stays on the host of the token address', () => {
		const f = { ...formOf(signedIn), oauth_revoke_url: 'https://other.example.com/revoke' };
		expect(checkForm(f, signedIn).oauth_revoke_url).toBe('revoke_host');
		f.oauth_revoke_url = 'https://login.example.com/revoke';
		expect(checkForm(f, signedIn).oauth_revoke_url).toBeUndefined();
	});

	test('the checks name what is wrong', () => {
		const f = formOf(null);
		f.auth_kind = 'bearer';
		f.timeout_ms = '50';
		f.cache_seconds = '-1';
		f.mapping = '[1]';
		expect(checkForm(f, null)).toEqual({
			name: 'name_required',
			base_url: 'url_required',
			timeout_ms: 'timeout_range',
			cache_seconds: 'cache_range',
			mapping: 'mapping_json',
			secret: 'secret_required'
		});
		// A stored secret stays, but a new host needs it again.
		const g = formOf(neodesk);
		expect(checkForm(g, neodesk)).toEqual({});
		g.base_url = 'https://other.example.com';
		expect(checkForm(g, neodesk)).toEqual({ secret: 'secret_required' });
	});

	test('OAuth 2 sends its settings and binds the secret to both addresses', () => {
		const f = { ...formOf(signedIn), oauth_scopes: ' contacts.read  calls ' };
		expect(payloadOf(formOf(signedIn), signedIn)).toEqual({});
		expect(payloadOf(f, signedIn).oauth).toMatchObject({
			client_id: 'neopbx',
			scopes: 'contacts.read calls'
		});
		// The token goes to the address and the secret to the token address: a new host for either wants the secret again
		expect(checkForm({ ...f, oauth_token_url: 'https://other.example.com/token' }, signedIn)).toEqual({
			secret: 'client_secret_required'
		});
		expect(checkForm({ ...f, base_url: 'https://other.example.com/api' }, signedIn)).toEqual({
			secret: 'client_secret_required'
		});
		expect(checkForm({ ...f, oauth_client_id: ' ', oauth_authorize_url: '' }, signedIn)).toEqual({
			oauth_client_id: 'client_id_required',
			oauth_authorize_url: 'url_required'
		});
		// A key is no client secret
		expect(checkForm({ ...f, auth_kind: 'bearer' }, signedIn)).toEqual({ secret: 'secret_required' });
		const fresh = { ...f, secret: '', oauth_grant: 'client_credentials' as const };
		expect(checkForm(fresh, null)).toEqual({ secret: 'client_secret_required' });
		// A public client signs a person in without one
		expect(checkForm({ ...fresh, oauth_grant: 'authorization_code' }, null)).toEqual({});
	});

	test('networks and the mapping read from text', () => {
		expect(parseNetworks(' 10.0.0.0/8\n\n192.0.2.1 , fd00::/8')).toEqual([
			'10.0.0.0/8',
			'192.0.2.1',
			'fd00::/8'
		]);
		expect(parseMapping('{"number_formats":["e164"]}')).toEqual({
			number_formats: ['e164']
		} as unknown as LookupMapping);
		expect(parseMapping('nope')).toBeNull();
		expect(parseMapping('"text"')).toBeNull();
	});

	test('moving a provider swaps it with its neighbour', () => {
		expect(moved(['1', '2', '3'], '3', -1)).toEqual(['1', '3', '2']);
		expect(moved(['1', '2', '3'], '1', 1)).toEqual(['2', '1', '3']);
		expect(moved(['1', '2', '3'], '1', -1)).toEqual(['1', '2', '3']);
		expect(moved(['1', '2', '3'], '9', 1)).toEqual(['1', '2', '3']);
	});
});

describe('the contact of a call', () => {
	const found = v.parse(PhonebookLookup, lookup.data);

	test('only an outside number nobody knows can become a contact', () => {
		const nobody = { ...found, source: '' as const, name: '', contact: null };
		expect(isUnknown(nobody, '+49 30 23125799')).toBe(true);
		expect(isUnknown(found, '+493023125700')).toBe(false);
		expect(isUnknown(nobody, '201')).toBe(false);
		expect(isUnknown(undefined, '+493023125799')).toBe(false);
	});

	test('found contacts stand under their provider, and one that failed says so', () => {
		const p = (id: string) => ({ id, name: 'P' + id, can_search: true, can_add_contact: false });
		const c = contactOf(found)!;
		const r = byProvider(
			[p('1'), p('2'), p('3')],
			[
				{ ...c, provider_id: '1' },
				{ ...c, provider_id: '9' }
			],
			['3']
		);
		expect(r.map((x) => [x.provider.id, x.contacts.length, x.failed])).toEqual([
			['1', 1, false],
			['3', 0, true]
		]);
	});

	test('a provider somebody searched too often says when to try again', () => {
		const p = { id: '1', name: 'CRM', can_search: true, can_add_contact: false };
		const at = (id: string, retry_after_seconds: number) => ({ id, retry_after_seconds });
		setStrings('en', 'ltr', en as unknown as Parameters<typeof setStrings>[2]);
		expect(limitNotices([p], [at('1', 61), at('9', 5)])).toEqual([
			'You have searched CRM too often. Try again in 2 min.'
		]);
		expect(limitNotices([p], [at('1', 5)])[0]).toContain('in 1 min.');
	});

	test('only a provider gives a contact', () => {
		const c = contactOf(found);
		expect(c?.provider_name).toBe('NeoDesk');
		expect(c && hasDetails(c)).toBe(true);
		expect(contactOf({ ...found, source: 'company', contact: null })).toBeNull();
		expect(contactOf(undefined)).toBeNull();
	});

	test('a computer says whether it is online', () => {
		expect(deviceState({ id: '1', name: 'A', online: true, open_url: '' }).key).toBe(
			'webcaller.contact.online'
		);
		expect(deviceState({ id: '1', name: 'A', online: false, open_url: '' }).key).toBe(
			'webcaller.contact.offline'
		);
		expect(deviceState({ id: '1', name: 'A', online: null, open_url: '' }).key).toBe(
			'webcaller.contact.state_unknown'
		);
	});
});
