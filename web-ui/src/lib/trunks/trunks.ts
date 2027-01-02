/**
 * The logic of the trunk and number pages without a DOM: the provider
 * catalogue by country and search, the words of a template's fields, the
 * body of a new trunk, numbers typed in any common form, and DID ranges.
 * A line's state in words is in lib/lines, from the server. Unit tested
 * in tests/unit/trunks.
 */

import type { DID, Provider, ProviderVariant, Trunk, TrunkFields } from '#lib/api/trunks.ts';

/** The template id of a trunk made by hand */
export const GENERIC = 'generic';

/**
 * The language keys a provider template may name for its fields
 * (providers/templates/*.json, label_key). They are the provider's own
 * words for a value, so the console shows them as the label.
 */
export const FIELD_LABEL_KEYS = [
	'providers.fields.account_peer',
	'providers.fields.account_proxy',
	'providers.fields.account_registrar',
	'providers.fields.account_sip_domain',
	'providers.fields.contract_password',
	'providers.fields.customer_number',
	'providers.fields.numbers',
	'providers.fields.pilot_number',
	'providers.fields.registration_id',
	'providers.fields.registration_number',
	'providers.fields.separate_sip_auth_user',
	'providers.fields.sip_device_id',
	'providers.fields.sip_login',
	'providers.fields.sip_password',
	'providers.fields.sip_user_number',
	'providers.fields.telekom_email',
	'providers.fields.telephony_access_number',
	'providers.fields.telephony_password',
	'providers.fields.telephony_username'
] as const;

/** The key for a field's label: the template's when the console has it, else one for the field id */
export function fieldLabelKey(labelKey: string, fieldId: string): string {
	if ((FIELD_LABEL_KEYS as readonly string[]).includes(labelKey)) return labelKey;
	return FIELD_ID_KEY[fieldId] ?? 'providers.fields.sip_login';
}

const FIELD_ID_KEY: Readonly<Record<string, string>> = {
	login: 'providers.fields.sip_login',
	auth_login: 'providers.fields.separate_sip_auth_user',
	password: 'providers.fields.sip_password',
	numbers: 'providers.fields.numbers',
	domain: 'providers.fields.account_sip_domain',
	host: 'providers.fields.account_registrar',
	proxy: 'providers.fields.account_proxy'
};

/** The countries of the catalogue, sorted */
export function countriesOf(list: readonly Provider[]): string[] {
	return [...new Set(list.map((p) => p.country))].sort();
}

/**
 * The language keys a template may name for a variant (variants[].label_key):
 * the choice in plain words when a product connects in more than one way.
 */
export const VARIANT_LABEL_KEYS = [
	'providers.variants.auth_same',
	'providers.variants.auth_separate',
	'providers.variants.bulk_registration',
	'providers.variants.encrypted',
	'providers.variants.fixed_address',
	'providers.variants.single_registration',
	'providers.variants.unencrypted'
] as const;

/** The title of a variant in the choice: its words, else what its mode does */
export function variantTitleKey(v: Pick<ProviderVariant, 'label_key' | 'mode'>): string {
	if ((VARIANT_LABEL_KEYS as readonly string[]).includes(v.label_key)) return v.label_key;
	return v.mode === 'address' ? 'trunks.variant_address' : 'trunks.variant_register';
}

/** The key for a transport in the choice, in plain words: whether it encrypts, and the calls too */
export function transportKey(v: Pick<ProviderVariant, 'srtp_transports'>, transport: string): string {
	if (transport === 'tls')
		return v.srtp_transports.includes('tls') ? 'trunks.transport_tls_srtp' : 'trunks.transport_tls';
	return transport === 'tcp' ? 'trunks.transport_tcp' : 'trunks.transport_udp';
}

/** Lower case without accents, for searching */
function fold(s: string): string {
	return s.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase();
}

/** Only letters and digits: "dus.net" and "dusnet", "M-net" and "mnet" meet */
function compact(s: string): string {
	return s.replace(/[^\p{L}\p{N}]+/gu, '');
}

function matches(p: Provider, words: readonly string[]): boolean {
	const hay = fold([p.provider, p.product, ...p.aliases].join(' '));
	const hayCompact = compact(hay);
	return words.every((w) => hay.includes(w) || (compact(w) !== '' && hayCompact.includes(compact(w))));
}

const byName = (a: Provider, b: Provider) =>
	a.provider.localeCompare(b.provider) || a.product.localeCompare(b.product);

/**
 * The templates of a country that fit the search, by provider and product.
 * Every word of the search must appear in the provider's or product's name
 * or in one of the names people know them by (aliases).
 */
export function findProviders(list: readonly Provider[], country: string, query: string): Provider[] {
	const words = fold(query).split(/\s+/).filter(Boolean);
	return list.filter((p) => (!country || p.country === country) && matches(p, words)).sort(byName);
}

/**
 * What the picker shows: the templates of the chosen country that fit the
 * search, and, once something is typed, those of the other countries that
 * fit it, so a provider is found even with another country chosen.
 */
export function pickProviders(
	list: readonly Provider[],
	country: string,
	query: string
): { here: Provider[]; elsewhere: Provider[] } {
	const here = findProviders(list, country, query);
	if (!country || !query.trim()) return { here, elsewhere: [] };
	const words = fold(query).split(/\s+/).filter(Boolean);
	const elsewhere = list.filter((p) => p.country !== country && matches(p, words)).sort(byName);
	return { here, elsewhere };
}

/** The transport a new trunk takes: the template's recommendation, else its only one, else udp */
export function defaultTransport(v: ProviderVariant | undefined): string {
	if (!v) return 'udp';
	if (v.recommended_transport) return v.recommended_transport;
	return v.transports[0] ?? 'udp';
}

/** "Plusnet IPfonie Extended", or '' for a trunk made by hand or an unknown template */
export function templateName(trunk: Pick<Trunk, 'template_id'>, list: readonly Provider[]): string {
	const p = list.find((x) => x.id === trunk.template_id);
	return p ? `${p.provider} ${p.product}` : '';
}

/**
 * A number as people type it (+49 30 23125-000, 0049 (0)30 ...) in E.164, or
 * null when it is none. The 0 of a "(0)" or "(030)" after the country code is
 * not dialled, except in Italy, San Marino, Ivory Coast, Benin and Congo,
 * where it belongs to the number.
 */
export function toE164(text: string): string | null {
	let s = text
		.replace(/[\s\-./]/g, '')
		.replace(/^(\(?(?:\+|00)\(?(?!39|378|225|229|242)\d{1,3}\)?\()0(?=\d*\))/, '$1')
		.replace(/[()]/g, '');
	if (s.startsWith('00')) s = '+' + s.slice(2);
	return /^\+[1-9]\d{6,14}$/.test(s) ? s : null;
}

/** Numbers typed one per line or separated by commas: the E.164 ones, and the parts that are none */
export function parseNumbers(text: string): { numbers: string[]; bad: string[] } {
	const numbers: string[] = [];
	const bad: string[] = [];
	for (const part of text.split(/[\n,;]+/)) {
		if (!part.trim()) continue;
		const n = toE164(part);
		if (n) {
			if (!numbers.includes(n)) numbers.push(n);
		} else bad.push(part.trim());
	}
	return { numbers, bad };
}

/** The most numbers one range adds, as the server allows */
export const MAX_RANGE = 1000;

/** How many numbers a range holds, or why it is none: invalid, length, order, size */
export function rangeSize(
	first: string,
	last: string
): { count: number; problem: '' } | { count: 0; problem: 'invalid' | 'length' | 'order' | 'size' } {
	const a = toE164(first);
	const b = toE164(last);
	if (!a || !b) return { count: 0, problem: 'invalid' };
	if (a.length !== b.length) return { count: 0, problem: 'length' };
	const diff = BigInt(b.slice(1)) - BigInt(a.slice(1));
	if (diff < 0n) return { count: 0, problem: 'order' };
	if (diff >= BigInt(MAX_RANGE)) return { count: 0, problem: 'size' };
	return { count: Number(diff) + 1, problem: '' };
}

/** What a new trunk from a template sends */
export interface TemplateValues {
	name: string;
	variant: string;
	transport: string;
	login: string;
	auth_login: string;
	password: string;
	domain: string;
	host: string;
	proxy: string;
	numbers: string;
}

/**
 * One number of an account where every number signs in by itself, or one
 * block of numbers where every block does, with what the provider gave for it
 */
export interface NumberLogin {
	/** The number, or the first of the block */
	number: string;
	/** The last number of the block; '' without blocks */
	last: string;
	login: string;
	password: string;
}

/** The numbers of a block from its first to its last, or [] when they are none (rangeSize) */
export function blockNumbers(first: string, last: string): string[] {
	const { count } = rangeSize(first, last);
	const start = toE164(first);
	if (!count || !start) return [];
	const from = BigInt(start.slice(1));
	return Array.from({ length: count }, (_, i) => `+${from + BigInt(i)}`);
}

/** For each block, whether it shares a number with one before it in the list */
export function blocksThatOverlap(blocks: readonly Pick<NumberLogin, 'number' | 'last'>[]): boolean[] {
	const ranges = blocks.map((b) => {
		const first = toE164(b.number);
		const { count } = rangeSize(b.number, b.last);
		if (!first || !count) return null;
		const from = BigInt(first.slice(1));
		return { from, to: from + BigInt(count - 1) };
	});
	return ranges.map((r, i) => !!r && ranges.slice(0, i).some((o) => !!o && o.from <= r.to && r.from <= o.to));
}

/**
 * The bodies of POST /api/trunks for an account with one login per number
 * (variant.login_per_number) or per block (variant.login_per_block): one
 * line per number or block, named after its (first) number, with its own
 * login and password where the template asks for them per number
 * (field.per_number), and the values for the whole account otherwise.
 */
export function perNumberBodies(
	provider: Provider,
	variant: ProviderVariant,
	v: TemplateValues,
	rows: readonly NumberLogin[]
): TrunkFields[] {
	const perNumber = new Set(variant.fields.filter((f) => f.per_number).map((f) => f.id));
	return rows.flatMap((row) => {
		const number = toE164(row.number);
		if (!number) return [];
		const numbers = variant.login_per_block ? blockNumbers(row.number, row.last) : [number];
		if (!numbers.length) return [];
		const body = templateBody(provider, variant, {
			...v,
			name: `${v.name.trim()} ${number}`,
			login: perNumber.has('login') ? row.login : v.login,
			password: perNumber.has('password') ? row.password : v.password,
			numbers: numbers.join('\n')
		});
		return [body];
	});
}

/** The body of POST /api/trunks for a trunk from a template; only the fields the variant names go */
export function templateBody(provider: Provider, variant: ProviderVariant, v: TemplateValues): TrunkFields {
	const ids = new Set(variant.fields.map((f) => f.id));
	const inputs: Record<string, string> = {};
	for (const id of ['login', 'auth_login', 'domain', 'host', 'proxy'] as const) {
		if (ids.has(id) && v[id].trim()) inputs[id] = v[id].trim();
	}
	const numbers = parseNumbers(v.numbers).numbers;
	const body: TrunkFields = {
		name: v.name.trim(),
		template_id: provider.id,
		variant: variant.id,
		transport: v.transport,
		inputs,
		numbers
	};
	if (ids.has('password') && v.password) body.password = v.password;
	if (numbers.length) body.main_number = numbers[0];
	return body;
}

/** What a trunk made by hand sends */
export interface GenericValues {
	name: string;
	mode: 'register' | 'address';
	host: string;
	port: string;
	transport: string;
	username: string;
	auth_username: string;
	password: string;
	from_user: string;
	from_domain: string;
	match: string;
	codecs: string;
	caller_id_mode: string;
	number_format: string;
	dtmf_mode: string;
	srtp: boolean;
	t38: boolean;
	bulk_registration: boolean;
	numbers: string;
}

export const CALLER_ID_MODES = ['pai', 'ppi', 'from'] as const;
export const CALLER_ID_KEY: Record<(typeof CALLER_ID_MODES)[number], string> = {
	pai: 'trunks.cid_pai',
	ppi: 'trunks.cid_ppi',
	from: 'trunks.cid_from'
};
export const NUMBER_FORMATS = ['e164', 'e164_no_plus', 'national', 'international_00'] as const;
export const DTMF_MODES = ['rfc4733', 'inband', 'info', 'auto'] as const;
export const TRANSPORTS = ['udp', 'tcp', 'tls'] as const;

const list = (s: string) =>
	s
		.split(/[\s,]+/)
		.map((x) => x.trim())
		.filter(Boolean);

/** The body of POST /api/trunks for a generic trunk */
export function genericBody(v: GenericValues): TrunkFields {
	const numbers = parseNumbers(v.numbers).numbers;
	const body: TrunkFields = {
		name: v.name.trim(),
		template_id: GENERIC,
		transport: v.transport,
		settings: {
			mode: v.mode,
			host: v.host.trim(),
			port: Number(v.port) || 0,
			username: v.username.trim(),
			auth_username: v.auth_username.trim(),
			from_user: v.from_user.trim(),
			from_domain: v.from_domain.trim(),
			match: list(v.match),
			codecs: list(v.codecs),
			caller_id_mode: v.caller_id_mode,
			number_format: v.number_format,
			dtmf_mode: v.dtmf_mode,
			srtp: v.srtp,
			t38: v.t38,
			bulk_registration: v.mode === 'register' && v.bulk_registration
		},
		numbers
	};
	if (v.password) body.password = v.password;
	if (numbers.length) body.main_number = numbers[0];
	return body;
}

/** The numbers of a trunk, main number first */
export function trunkNumbers(trunk: Pick<Trunk, 'id' | 'main_number'>, dids: readonly DID[]): string[] {
	const own = dids.filter((d) => d.trunk_id === trunk.id).map((d) => d.number);
	return own.sort((a, b) =>
		a === trunk.main_number ? -1 : b === trunk.main_number ? 1 : a.localeCompare(b)
	);
}

/** The Numbers page's view, kept in the address: ?q=&trunk=&department=&page= */
export interface NumberView {
	q: string;
	trunk: string;
	department: string;
	page: number;
}

export function numberViewFromParams(p: { get(name: string): string | null }): NumberView {
	const id = (v: string | null) => (v && /^[0-9]+$/.test(v) ? v : '');
	return {
		q: (p.get('q') ?? '').trim(),
		trunk: id(p.get('trunk')),
		department: id(p.get('department')),
		page: Math.max(1, Math.floor(Number(p.get('page'))) || 1)
	};
}

export function numberViewSearch(v: NumberView): string {
	const p = new URLSearchParams();
	if (v.q) p.set('q', v.q);
	if (v.trunk) p.set('trunk', v.trunk);
	if (v.department) p.set('department', v.department);
	if (v.page > 1) p.set('page', String(v.page));
	const s = p.toString();
	return s ? `?${s}` : '';
}
