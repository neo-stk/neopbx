/**
 * The logic of the trunk and number pages (src/lib/trunks/trunks.ts),
 * with the recorded provider catalogue and trunks of a seeded server.
 */
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { listProviders, type Provider, type Trunk } from '../../../src/lib/api/trunks.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import {
	FIELD_LABEL_KEYS,
	VARIANT_LABEL_KEYS,
	defaultTransport,
	fieldLabelKey,
	findProviders,
	genericBody,
	blocksThatOverlap,
	perNumberBodies,
	pickProviders,
	transportKey,
	variantTitleKey,
	numberViewFromParams,
	numberViewSearch,
	parseNumbers,
	rangeSize,
	templateBody,
	toE164,
	trunkNumbers,
	type GenericValues,
	type TemplateValues
} from '../../../src/lib/trunks/trunks.ts';
import fs from 'node:fs';
import path from 'node:path';
import providerFixture from '../../fixtures/calling/provider.json';
import trunksFixture from '../../fixtures/calling/trunks.json';

type Strings = Parameters<typeof setStrings>[2];
beforeEach(() => setStrings('en', 'ltr', en as unknown as Strings));

const plusnet = providerFixture.data as unknown as Provider;
const trunk = trunksFixture.data.items[0] as unknown as Trunk;

const catalogue: Provider[] = [
	{
		...plusnet,
		id: 'telekom-companyflex',
		provider: 'Deutsche Telekom',
		product: 'CompanyFlex SIP-Trunk',
		aliases: ['Telekom', 'T-Online']
	},
	plusnet,
	{ ...plusnet, id: 'sipgate-trunking', provider: 'sipgate', product: 'trunking', aliases: [] },
	{ ...plusnet, id: 'dusnet-dustel', provider: 'dus.net', product: 'DUStel', aliases: [] },
	{
		...plusnet,
		id: 'acme-at',
		country: 'AT',
		provider: 'Acme Telefonie',
		product: 'Österreich',
		aliases: []
	},
	{
		...plusnet,
		id: 'acme-at-trunk',
		country: 'AT',
		provider: 'Acme Telefonie',
		product: 'SIP-Trunk',
		aliases: []
	}
];

describe('the provider catalogue', () => {
	test('finds providers of a country by every word of the search, in name order', () => {
		expect(findProviders(catalogue, 'DE', '').map((p) => p.id)).toEqual([
			'telekom-companyflex',
			'dusnet-dustel',
			'plusnet-ipfonie-basic',
			'sipgate-trunking'
		]);
		expect(findProviders(catalogue, 'DE', 'telekom flex').map((p) => p.id)).toEqual(['telekom-companyflex']);
		expect(findProviders(catalogue, 'DE', 'telekom basic')).toEqual([]);
		// Without a country every template; accents do not matter
		expect(findProviders(catalogue, '', 'osterreich').map((p) => p.id)).toEqual(['acme-at']);
	});

	test('finds a provider by the names people know it by, and across punctuation', () => {
		expect(findProviders(catalogue, 'DE', 'telekom').map((p) => p.id)).toEqual(['telekom-companyflex']);
		expect(findProviders(catalogue, 'DE', 't-online').map((p) => p.id)).toEqual(['telekom-companyflex']);
		expect(findProviders(catalogue, 'DE', 'qsc').map((p) => p.id)).toEqual(['plusnet-ipfonie-basic']);
		expect(findProviders(catalogue, 'DE', 'dusnet').map((p) => p.id)).toEqual(['dusnet-dustel']);
		expect(findProviders(catalogue, 'DE', 'dus net dustel').map((p) => p.id)).toEqual(['dusnet-dustel']);
	});

	test('a search shows the chosen country first and the other countries under it', () => {
		const empty = pickProviders(catalogue, 'DE', '');
		expect(empty.elsewhere).toEqual([]);
		expect(empty.here).toHaveLength(4);
		const acme = pickProviders(catalogue, 'DE', 'acme');
		expect(acme.here).toEqual([]);
		expect(acme.elsewhere.map((p) => p.id)).toEqual(['acme-at', 'acme-at-trunk']);
		const all = pickProviders(catalogue, '', 'acme');
		expect(all.here.map((p) => p.id)).toEqual(['acme-at', 'acme-at-trunk']);
		expect(all.elsewhere).toEqual([]);
	});

	test('a variant and a transport are named in plain words', () => {
		expect(variantTitleKey({ label_key: 'providers.variants.encrypted', mode: 'register' })).toBe(
			'providers.variants.encrypted'
		);
		expect(variantTitleKey({ label_key: '', mode: 'address' })).toBe('trunks.variant_address');
		expect(variantTitleKey({ label_key: 'providers.variants.unknown', mode: 'register' })).toBe(
			'trunks.variant_register'
		);
		expect(transportKey({ srtp_transports: ['tls'] }, 'tls')).toBe('trunks.transport_tls_srtp');
		expect(transportKey({ srtp_transports: [] }, 'tls')).toBe('trunks.transport_tls');
		expect(transportKey({ srtp_transports: [] }, 'udp')).toBe('trunks.transport_udp');
		expect(transportKey({ srtp_transports: [] }, 'tcp')).toBe('trunks.transport_tcp');
	});

	test('a template field takes the provider word the console has, else the word for its kind', () => {
		expect(fieldLabelKey('providers.fields.telekom_email', 'login')).toBe('providers.fields.telekom_email');
		expect(fieldLabelKey('providers.fields.unknown_word', 'password')).toBe('providers.fields.sip_password');
		expect(fieldLabelKey('', 'numbers')).toBe('providers.fields.numbers');
	});

	test('every label key a template in the catalogue names is in the console', () => {
		const dir = path.resolve(__dirname, '../../../../neopbx-server/providers/templates');
		const named = new Set<string>();
		for (const country of fs.readdirSync(dir))
			for (const file of fs.readdirSync(path.join(dir, country))) {
				const t = JSON.parse(fs.readFileSync(path.join(dir, country, file), 'utf8')) as {
					variants: { fields: { label_key: string }[] }[];
				};
				for (const v of t.variants) for (const f of v.fields) named.add(f.label_key);
			}
		expect([...named].filter((k) => !(FIELD_LABEL_KEYS as readonly string[]).includes(k))).toEqual([]);
	});

	test('every variant label key a template in the catalogue names is in the console', () => {
		const dir = path.resolve(__dirname, '../../../../neopbx-server/providers/templates');
		const named = new Set<string>();
		for (const country of fs.readdirSync(dir))
			for (const file of fs.readdirSync(path.join(dir, country))) {
				const t = JSON.parse(fs.readFileSync(path.join(dir, country, file), 'utf8')) as {
					variants: { label_key?: string }[];
				};
				for (const v of t.variants) if (v.label_key) named.add(v.label_key);
			}
		expect([...named].filter((k) => !(VARIANT_LABEL_KEYS as readonly string[]).includes(k))).toEqual([]);
		for (const k of VARIANT_LABEL_KEYS)
			expect(k.split('.').reduce<unknown>((o, p) => (o as Record<string, unknown>)?.[p], en)).toBeTypeOf(
				'string'
			);
	});

	test('the transport is the recommended one, else the first offered', () => {
		const v = plusnet.variants[0]!;
		expect(defaultTransport({ ...v, recommended_transport: 'tls', transports: ['udp', 'tls'] })).toBe('tls');
		expect(defaultTransport({ ...v, recommended_transport: '', transports: ['tcp', 'udp'] })).toBe('tcp');
		expect(defaultTransport(undefined)).toBe('udp');
	});
});

describe('numbers as people type them', () => {
	test('become E.164 with spaces, dashes and 00 handled', () => {
		expect(toE164('+49 30 23125-000')).toBe('+493023125000');
		expect(toE164('0049 (30) 23125000')).toBe('+493023125000');
		expect(toE164('+49 (0)30 23125000')).toBe('+493023125000');
		expect(toE164('0049-(0)30-23125000')).toBe('+493023125000');
		expect(toE164('(+49) (0)30 23125000')).toBe('+493023125000');
		expect(toE164('+49 (030) 23125000')).toBe('+493023125000');
		expect(toE164('+(49) (0)30 23125000')).toBe('+493023125000');
		expect(toE164('+39 (0)6 1234567')).toBe('+39061234567');
		expect(toE164('+(39) (06) 1234567')).toBe('+39061234567');
		expect(toE164('030 23125000')).toBeNull();
		expect(toE164('+0 30')).toBeNull();
	});

	test('a list keeps the numbers once and names what is no number', () => {
		expect(parseNumbers('+49 30 23125000\n+49 30 23125001, +4930231250 00; 4711')).toEqual({
			numbers: ['+493023125000', '+493023125001'],
			bad: ['4711']
		});
	});

	test('a range counts its numbers and says why it is none', () => {
		expect(rangeSize('+49 30 23125100', '+49 30 23125199')).toEqual({ count: 100, problem: '' });
		expect(rangeSize('+493023125100', '+493023125100')).toEqual({ count: 1, problem: '' });
		expect(rangeSize('+493023125199', '+493023125100').problem).toBe('order');
		expect(rangeSize('+49302312510', '+493023125100').problem).toBe('length');
		expect(rangeSize('+493000000000', '+493000001000').problem).toBe('size');
		expect(rangeSize('+493000000000', '+493000000999')).toEqual({ count: 1000, problem: '' });
		expect(rangeSize('abc', '+493023125100').problem).toBe('invalid');
	});
});

describe('the body of a new trunk', () => {
	const values: TemplateValues = {
		name: ' Plusnet ',
		variant: 'registration',
		transport: 'udp',
		login: '3023125',
		auth_login: 'not-asked',
		password: 'secret-for-test',
		domain: 'not-asked',
		host: '',
		proxy: '',
		numbers: '+49 30 23125000\n+49 30 23125001'
	};

	test('a template sends only the fields its variant names, and the first number as main number', () => {
		const body = templateBody(plusnet, plusnet.variants[0]!, values);
		expect(body).toEqual({
			name: 'Plusnet',
			template_id: 'plusnet-ipfonie-basic',
			variant: 'registration',
			transport: 'udp',
			inputs: { login: '3023125' },
			password: 'secret-for-test',
			numbers: ['+493023125000', '+493023125001'],
			main_number: '+493023125000'
		});
	});

	test("an account with one login per number makes one line per number, with each number's own values", () => {
		const v = {
			...plusnet.variants[0]!,
			login_per_number: true,
			fields: [
				{ id: 'auth_login', label_key: 'providers.fields.telekom_email', required: true, per_number: false },
				{ id: 'password', label_key: 'providers.fields.sip_password', required: true, per_number: true },
				{ id: 'numbers', label_key: 'providers.fields.numbers', required: true, per_number: false }
			]
		};
		const bodies = perNumberBodies(
			plusnet,
			v,
			{ ...values, auth_login: 'line@example.net', password: 'shared' },
			[
				{ number: '+49 30 23125 010', last: '', login: '', password: 'first-password' },
				{ number: '0049 30 23125011', last: '', login: '', password: 'second-password' },
				{ number: 'no number', last: '', login: '', password: 'x' }
			]
		);
		expect(bodies).toEqual([
			{
				name: 'Plusnet +493023125010',
				template_id: 'plusnet-ipfonie-basic',
				variant: 'registration',
				transport: 'udp',
				inputs: { auth_login: 'line@example.net' },
				password: 'first-password',
				numbers: ['+493023125010'],
				main_number: '+493023125010'
			},
			{
				name: 'Plusnet +493023125011',
				template_id: 'plusnet-ipfonie-basic',
				variant: 'registration',
				transport: 'udp',
				inputs: { auth_login: 'line@example.net' },
				password: 'second-password',
				numbers: ['+493023125011'],
				main_number: '+493023125011'
			}
		]);
		// A value the provider gives once for the account goes to every line
		const shared = { ...v, fields: v.fields.map((f) => ({ ...f, per_number: false })) };
		expect(
			perNumberBodies(plusnet, shared, { ...values, password: 'shared' }, [
				{ number: '+493023125010', last: '', login: '', password: 'ignored' }
			])[0]?.password
		).toBe('shared');
	});

	test('an account with one login per block makes one line per block, with every number of it', () => {
		const v = {
			...plusnet.variants[0]!,
			login_per_block: true,
			fields: [
				{ id: 'login', label_key: 'providers.fields.sip_login', required: true, per_number: true },
				{ id: 'password', label_key: 'providers.fields.sip_password', required: true, per_number: false },
				{ id: 'numbers', label_key: 'providers.fields.numbers', required: true, per_number: false }
			]
		};
		const bodies = perNumberBodies(plusnet, v, { ...values, password: 'shared' }, [
			{ number: '+49 30 23125 098', last: '+49 30 23125 101', login: '0302312509', password: '' },
			{ number: '+49 30 23125 200', last: '+49 30 23125 299', login: '030231252', password: '' },
			{ number: '+49 30 23125 300', last: '+49 30 23125 200', login: 'x', password: '' }
		]);
		expect(bodies).toHaveLength(2);
		expect(bodies[0]).toMatchObject({
			name: 'Plusnet +493023125098',
			inputs: { login: '0302312509' },
			password: 'shared',
			main_number: '+493023125098',
			numbers: ['+493023125098', '+493023125099', '+493023125100', '+493023125101']
		});
		expect(bodies[1]?.numbers).toHaveLength(100);
		expect(bodies[1]?.numbers?.at(-1)).toBe('+493023125299');
	});

	test('a block that shares numbers with one before it is found, wherever it begins', () => {
		const block = (number: string, last: string) => ({ number, last });
		expect(
			blocksThatOverlap([
				block('+49 30 23125 100', '+49 30 23125 199'),
				block('+49 30 23125 200', '+49 30 23125 299'),
				block('+49 30 23125 050', '+49 30 23125 100'),
				block('+49 30 23125 300', '')
			])
		).toEqual([false, false, true, false]);
	});

	test('a generic trunk sends every setting, lists split', () => {
		const g: GenericValues = {
			name: 'Carrier',
			mode: 'address',
			host: ' sip.example.net ',
			port: '5070',
			transport: 'tcp',
			username: '',
			auth_username: '',
			password: '',
			from_user: '',
			from_domain: '',
			match: '192.0.2.0/24, 198.51.100.7',
			codecs: 'alaw ulaw',
			caller_id_mode: 'pai',
			number_format: 'national',
			dtmf_mode: 'rfc4733',
			srtp: false,
			t38: true,
			bulk_registration: true,
			numbers: ''
		};
		const body = genericBody(g);
		expect(body.template_id).toBe('generic');
		expect(body.password).toBeUndefined();
		expect(body.main_number).toBeUndefined();
		expect(body.settings).toMatchObject({
			mode: 'address',
			host: 'sip.example.net',
			port: 5070,
			match: ['192.0.2.0/24', '198.51.100.7'],
			codecs: ['alaw', 'ulaw'],
			number_format: 'national',
			t38: true,
			// Only a line that signs in registers its block
			bulk_registration: false
		});
	});
});

describe('the numbers of a trunk', () => {
	test('the numbers of a trunk start with its main number', () => {
		const dids = ['+493023125002', '+493023125000', '+493023125001'].map((number, i) => ({
			id: String(i),
			number,
			trunk_id: trunk.id,
			department_id: '1',
			name: '',
			show_name: 'off' as const,
			destination: null,
			schedule_id: '',
			closed_destination: null,
			break_destination: null,
			holiday_destination: null,
			created_at: '',
			updated_at: '',
			fax_detection: null
		}));
		expect(trunkNumbers({ id: trunk.id, main_number: '+493023125001' }, dids)).toEqual([
			'+493023125001',
			'+493023125000',
			'+493023125002'
		]);
	});
});

describe('the Numbers page address', () => {
	test('reads ids only and drops the page 1', () => {
		const v = numberViewFromParams(new URLSearchParams('q=%2B49%2030&trunk=2&department=x&page=0'));
		expect(v).toEqual({ q: '+49 30', trunk: '2', department: '', page: 1 });
		expect(numberViewSearch(v)).toBe('?q=%2B49+30&trunk=2');
		expect(numberViewSearch({ q: '', trunk: '', department: '3', page: 2 })).toBe('?department=3&page=2');
	});
});

describe('the catalogue from the server', () => {
	afterEach(() => vi.unstubAllGlobals());

	test('is read page by page until every template is there', async () => {
		const asked: string[] = [];
		const all = Array.from({ length: 1201 }, (_, i) => ({ ...plusnet, id: `p${i}` }));
		vi.stubGlobal('fetch', (url: string) => {
			asked.push(url);
			const q = new URL(url, 'http://x').searchParams;
			const offset = Number(q.get('offset') ?? 0);
			const limit = Number(q.get('limit'));
			const body = {
				success: true,
				data: { items: all.slice(offset, offset + limit), total: all.length, limit, offset, country: 'DE' }
			};
			return Promise.resolve(
				new Response(JSON.stringify(body), { status: 200, headers: { 'content-type': 'application/json' } })
			);
		});
		const page = await listProviders();
		expect(page.items).toHaveLength(1201);
		expect(new Set(page.items.map((p) => p.id)).size).toBe(1201);
		expect(page.country).toBe('DE');
		expect(asked).toHaveLength(3);
	});
});
