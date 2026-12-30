/**
 * Trunks and numbers from outside (docs/calling.md): provider templates
 * (/api/providers), trunks with their state and departments
 * (/api/trunks, /api/trunks/{id}/status, /register, /departments), the
 * lines' states, connection test and history (/api/trunks/states,
 * /api/trunks/{id}/test, /history; docs/lines.md), DIDs
 * (/api/dids, /api/dids/range) and the destinations calls can go to
 * (/api/destinations). Shapes as in openapi.json: Provider,
 * ProviderVariant, ProviderField, ProviderProfile, Trunk, TrunkInputs,
 * GenericSettings, TrunkDepartment, TrunkStatus, DID, DIDList,
 * DestinationOption and their pages.
 */

import * as v from 'valibot';
import { Ok, api, wrapped } from './client.ts';
import { allItems } from './pages.ts';
import { DID, DIDPage, type HoursFields } from './schedules.ts';
import { pageOf } from './users.ts';

/* ── Provider templates ── */

export const ProviderField = v.object({
	id: v.string(),
	label_key: v.string(),
	required: v.boolean(),
	/** The provider hands this value out for each number (its own password) or each block of numbers (its own login) */
	per_number: v.boolean()
});
export type ProviderField = v.InferOutput<typeof ProviderField>;

export const ProviderProfile = v.object({
	network_header: v.string(),
	caller_id_format: v.string(),
	from_format: v.string(),
	dial_format: v.string(),
	inbound_source: v.string(),
	inbound_header: v.string(),
	inbound_format: v.string(),
	privacy_id: v.boolean(),
	anonymous_from: v.boolean(),
	emergency_numbers: v.array(v.string()),
	call_limit: v.number(),
	/** The template's notes for the admin, in the provider's documentation language (English) */
	notes: v.array(v.string())
});
export type ProviderProfile = v.InferOutput<typeof ProviderProfile>;

export const ProviderVariant = v.object({
	id: v.string(),
	/** providers.variants.*, the variant in plain words; empty when the mode says enough */
	label_key: v.string(),
	/** register or address */
	mode: v.string(),
	/** Every number signs in by itself: one line per number */
	login_per_number: v.boolean(),
	/** Every block of numbers signs in by itself: one line per block */
	login_per_block: v.boolean(),
	transports: v.array(v.string()),
	/** The transports on which the calls' audio is encrypted too */
	srtp_transports: v.array(v.string()),
	recommended_transport: v.string(),
	fields: v.array(ProviderField),
	/** Only in the answer of one template */
	profile: v.optional(ProviderProfile)
});
export type ProviderVariant = v.InferOutput<typeof ProviderVariant>;

export const Provider = v.object({
	id: v.string(),
	country: v.string(),
	provider: v.string(),
	product: v.string(),
	/** Other names people know the provider or product by, for the search */
	aliases: v.array(v.string()),
	sources: v.array(v.string()),
	variants: v.array(ProviderVariant)
});
export type Provider = v.InferOutput<typeof Provider>;

export const ProviderPage = v.object({
	...pageOf(Provider).entries,
	/** The server's country, whose templates come first */
	country: v.string()
});
export type ProviderPage = v.InferOutput<typeof ProviderPage>;

/** The most templates one page of /api/providers holds */
const PROVIDER_PAGE = 500;

/**
 * The whole catalogue, page by page: a catalogue larger than one page
 * must not end at its first page.
 */
export async function listProviders(signal?: AbortSignal): Promise<ProviderPage> {
	const first = await api(wrapped(ProviderPage), '/api/providers', {
		query: { limit: PROVIDER_PAGE },
		signal
	});
	const items = [...first.items];
	while (items.length < first.total) {
		const next = await api(wrapped(ProviderPage), '/api/providers', {
			query: { limit: PROVIDER_PAGE, offset: items.length },
			signal
		});
		if (!next.items.length) break;
		items.push(...next.items);
	}
	return { ...first, items, limit: items.length };
}

export function getProvider(id: string, signal?: AbortSignal): Promise<Provider> {
	return api(wrapped(Provider), `/api/providers/${encodeURIComponent(id)}`, { signal });
}

/* ── Trunks ── */

export const Destination = v.object({ kind: v.string(), id: v.string() });
export type Destination = v.InferOutput<typeof Destination>;

export const TrunkInputs = v.object({
	login: v.string(),
	auth_login: v.string(),
	domain: v.string(),
	host: v.string(),
	proxy: v.string(),
	/** What an easybell line saved by 1.0.0 registers as (#105); the server ignores it in a request */
	registration_user: v.optional(v.string()),
	/** Only on a line whose variant signs in for its whole block of numbers: whether it does (#211) */
	bulk_registration: v.optional(v.boolean()),
	/** ipv4 or ipv6 towards the provider's name; missing for the server's choice (#2657) */
	ip_version: v.optional(v.string())
});
export type TrunkInputs = v.InferOutput<typeof TrunkInputs>;

/** A line's second server at the same provider, with the line's own sign-in (#213) */
export const SecondServer = v.object({
	host: v.string(),
	port: v.number(),
	outbound_proxy: v.string(),
	outbound_proxy_port: v.number(),
	/** on_failure: registers there only while the first fails; always: at both */
	register: v.string()
});
export type SecondServer = v.InferOutput<typeof SecondServer>;

export const GenericSettings = v.object({
	mode: v.string(),
	host: v.string(),
	port: v.number(),
	username: v.string(),
	auth_username: v.string(),
	from_user: v.string(),
	from_domain: v.string(),
	match: v.array(v.string()),
	codecs: v.array(v.string()),
	caller_id_mode: v.string(),
	number_format: v.string(),
	dtmf_mode: v.string(),
	srtp: v.boolean(),
	t38: v.boolean(),
	outbound_proxy: v.string(),
	outbound_proxy_port: v.number(),
	inbound_source: v.string(),
	inbound_header: v.string(),
	/** Signs in once for the whole block of numbers (RFC 6140) */
	bulk_registration: v.boolean(),
	/** ipv4 or ipv6 towards the provider's name; missing for the server's choice (#2657) */
	ip_version: v.optional(v.string()),
	second_server: v.nullable(SecondServer)
});
export type GenericSettings = v.InferOutput<typeof GenericSettings>;

export const TrunkDepartment = v.object({ department_id: v.string(), call_limit: v.number() });
export type TrunkDepartment = v.InferOutput<typeof TrunkDepartment>;

export const Trunk = v.object({
	id: v.string(),
	name: v.string(),
	/** A provider template's id, or generic */
	template_id: v.string(),
	variant: v.string(),
	transport: v.string(),
	enabled: v.boolean(),
	inputs: TrunkInputs,
	settings: GenericSettings,
	has_password: v.boolean(),
	main_number: v.string(),
	call_limit: v.number(),
	inbound: v.boolean(),
	outbound: v.boolean(),
	/** The provider lets calls show numbers that are not the line's */
	foreign_numbers: v.boolean(),
	default_destination: v.nullable(Destination),
	/** Sends the caller's address, floor and room with an emergency call; only over TCP or TLS */
	emergency_location: v.boolean(),
	departments: v.array(TrunkDepartment),
	created_at: v.string(),
	updated_at: v.string()
});
export type Trunk = v.InferOutput<typeof Trunk>;

export const TrunkPage = pageOf(Trunk);

export const TrunkStatus = v.object({
	trunk_id: v.string(),
	enabled: v.boolean(),
	/** off, disconnected or connected */
	asterisk: v.string(),
	registered: v.nullable(v.boolean()),
	/** Asterisk's word for the registration: Registered, Rejected, Unregistered; '' when it has none */
	registration: v.string(),
	reachable: v.nullable(v.boolean()),
	calls_up: v.number(),
	last_error: v.string(),
	last_error_at: v.nullable(v.string()),
	/** The line's state in the console's words (LineState) */
	state: v.string(),
	reason: v.string(),
	since: v.nullable(v.string()),
	/** True when nothing tells when the state began: since is when the server first saw it */
	since_at_least: v.boolean(),
	/** For a line with a second server: first or second; '' for none */
	server: v.string(),
	/** When it moved to that server; null when it has not moved since the server started */
	server_since: v.nullable(v.string()),
	/** With several companies: no answer came for a name of its servers */
	names_unanswered: v.boolean(),
	/** The provider's address the line uses */
	host: v.string(),
	port: v.number(),
	transport: v.string(),
	/** Whether the line signs in at the provider, so that Test connection signs it in again */
	registers: v.boolean(),
	/** In multi-company mode: the other lines at the same provider, and those that no longer count as it */
	same_provider: v.array(
		v.object({
			trunk_id: v.string(),
			name: v.string(),
			agrees: v.boolean(),
			/** When they stopped agreeing; null while they agree, or when it was so as the server started */
			since: v.nullable(v.string())
		})
	)
});
export type TrunkStatus = v.InferOutput<typeof TrunkStatus>;

/**
 * A line's state (GET /api/trunks/states, docs/lines.md): up, down, off,
 * waiting or no_engine, with the reason, since when and its calls now.
 */
export const LineState = v.object({
	trunk_id: v.string(),
	state: v.string(),
	reason: v.string(),
	since: v.nullable(v.string()),
	/** True when nothing tells when the state began: since is when the server first saw it */
	since_at_least: v.boolean(),
	/** For a line with a second server: first or second; '' for none */
	server: v.string(),
	/** When it moved to that server; null when it has not moved since the server started */
	server_since: v.nullable(v.string()),
	calls_up: v.number()
});
export type LineState = v.InferOutput<typeof LineState>;

export const LineStatePage = pageOf(LineState);

export function listLineStates(signal?: AbortSignal): Promise<LineState[]> {
	return allItems((limit, offset) =>
		api(wrapped(LineStatePage), '/api/trunks/states', { query: { limit, offset }, signal })
	);
}

/** What a connection test found (POST /api/trunks/{id}/test) */
export const TrunkTest = v.object({
	result: v.string(),
	registration: v.string(),
	reachable: v.nullable(v.boolean()),
	/** How long the test waited for the provider */
	waited_ms: v.number(),
	host: v.string(),
	port: v.number(),
	transport: v.string(),
	state: LineState,
	/** What is wrong with the external address or the local networks for this line, '' for nothing (#156) */
	nat_problem: v.string(),
	nat_address: v.string(),
	nat_network: v.string(),
	external_address: v.string()
});
export type TrunkTest = v.InferOutput<typeof TrunkTest>;

export function testTrunk(id: string): Promise<TrunkTest> {
	return api(wrapped(TrunkTest), `/api/trunks/${encodeURIComponent(id)}/test`, { method: 'POST' });
}

/** A change of a line's state from the event log */
/** A change of a line's state; reason is why it went down, by the rule of its state ('' for up) */
export const TrunkEvent = v.object({
	at: v.string(),
	state: v.string(),
	registration: v.string(),
	reason: v.string()
});
export type TrunkEvent = v.InferOutput<typeof TrunkEvent>;
export const TrunkEventPage = pageOf(TrunkEvent);

export function listTrunkHistory(id: string, signal?: AbortSignal): Promise<TrunkEvent[]> {
	return api(wrapped(TrunkEventPage), `/api/trunks/${encodeURIComponent(id)}/history`, {
		query: { limit: 10 },
		signal
	}).then((p) => p.items);
}

/**
 * What the places of the called number carried on one of a line's last
 * inbound calls, and where the number was taken from (used: request_uri,
 * to, header, called_party). trunk.edit for every department.
 */
export const TrunkCalledPlace = v.object({
	at: v.string(),
	request: v.string(),
	to: v.string(),
	called_party: v.string(),
	header: v.string(),
	header_value: v.string(),
	used: v.string()
});
export type TrunkCalledPlace = v.InferOutput<typeof TrunkCalledPlace>;
export const TrunkCalledPlacePage = pageOf(TrunkCalledPlace);

export function listCalledPlaces(id: string, signal?: AbortSignal): Promise<TrunkCalledPlace[]> {
	return api(wrapped(TrunkCalledPlacePage), `/api/trunks/${encodeURIComponent(id)}/called-places`, {
		query: { limit: 10 },
		signal
	}).then((p) => p.items);
}

/** Every trunk the account may see */
export function listTrunks(signal?: AbortSignal): Promise<Trunk[]> {
	return allItems((limit, offset) =>
		api(wrapped(TrunkPage), '/api/trunks', { query: { limit, offset }, signal })
	);
}

export function getTrunk(id: string, signal?: AbortSignal): Promise<Trunk> {
	return api(wrapped(Trunk), `/api/trunks/${encodeURIComponent(id)}`, { signal });
}

export function getTrunkStatus(id: string, signal?: AbortSignal): Promise<TrunkStatus> {
	return api(wrapped(TrunkStatus), `/api/trunks/${encodeURIComponent(id)}/status`, { signal });
}

export interface TrunkFields {
	name?: string;
	template_id?: string;
	variant?: string;
	transport?: string;
	inputs?: Partial<TrunkInputs>;
	password?: string;
	settings?: Partial<GenericSettings>;
	main_number?: string;
	call_limit?: number;
	inbound?: boolean;
	outbound?: boolean;
	foreign_numbers?: boolean;
	enabled?: boolean;
	default_destination?: Destination | null;
	emergency_location?: boolean;
	/** A new trunk's DIDs (E.164) */
	numbers?: string[];
	department_id?: string;
}

export function createTrunk(body: TrunkFields): Promise<Trunk> {
	return api(wrapped(Trunk), '/api/trunks', { method: 'POST', body });
}

/** With `version` (the copy's updated_at), a change on an older copy is refused with 412 changed_meanwhile */
export function updateTrunk(id: string, body: TrunkFields, version?: string): Promise<Trunk> {
	return api(wrapped(Trunk), `/api/trunks/${encodeURIComponent(id)}`, {
		method: 'PATCH',
		body,
		...(version ? { headers: { 'If-Match': `"${version}"` } } : {})
	});
}

export function deleteTrunk(id: string): Promise<unknown> {
	return api(Ok, `/api/trunks/${encodeURIComponent(id)}`, { method: 'DELETE' });
}

export function registerTrunk(id: string): Promise<unknown> {
	return api(Ok, `/api/trunks/${encodeURIComponent(id)}/register`, { method: 'POST' });
}

export function setTrunkDepartments(id: string, departments: TrunkDepartment[]): Promise<Trunk> {
	return api(wrapped(Trunk), `/api/trunks/${encodeURIComponent(id)}/departments`, {
		method: 'PUT',
		body: { departments }
	});
}

/* ── DIDs ── */

/* DIDs have one schema, the office hours members included (schedules.ts) */
export { DID, DIDPage } from './schedules.ts';

export const DIDList = v.object({ items: v.array(DID) });

export interface DIDQuery {
	trunk_id?: string;
	department_id?: string;
	q?: string;
	limit: number;
	offset: number;
}

export function listDIDs(query: DIDQuery, signal?: AbortSignal): Promise<DIDPage> {
	return api(wrapped(DIDPage), '/api/dids', { query: { ...query }, signal });
}

/** Every number the account may see, for pickers and names */
export function allDIDs(signal?: AbortSignal): Promise<DID[]> {
	return allItems((limit, offset) => listDIDs({ limit, offset }, signal));
}

export interface DIDFields {
	number?: string;
	trunk_id?: string;
	department_id?: string;
	name?: string;
	show_name?: DID['show_name'];
	destination?: Destination | null;
}

export function createDID(body: DIDFields): Promise<DID> {
	return api(wrapped(DID), '/api/dids', { method: 'POST', body });
}

export interface DIDRangeFields {
	first: string;
	last: string;
	trunk_id: string;
	department_id?: string;
	name?: string;
	show_name?: DID['show_name'];
	destination?: Destination | null;
}

export async function createDIDRange(body: DIDRangeFields): Promise<DID[]> {
	return (await api(wrapped(DIDList), '/api/dids/range', { method: 'POST', body })).items;
}

export function getDID(id: string, signal?: AbortSignal): Promise<DID> {
	return api(wrapped(DID), `/api/dids/${encodeURIComponent(id)}`, { signal });
}

/** With `version` (the copy's updated_at), a change on an older copy is refused with 412 changed_meanwhile */
export function updateDID(id: string, body: DIDFields & Partial<HoursFields>, version: string): Promise<DID> {
	return api(wrapped(DID), `/api/dids/${encodeURIComponent(id)}`, {
		method: 'PATCH',
		body,
		headers: { 'If-Match': `"${version}"` }
	});
}

export function deleteDID(id: string): Promise<unknown> {
	return api(Ok, `/api/dids/${encodeURIComponent(id)}`, { method: 'DELETE' });
}

/* ── Destinations ── */

export const DestinationOption = v.object({
	kind: v.string(),
	id: v.string(),
	number: v.string(),
	name: v.string(),
	department_id: v.string()
});
export type DestinationOption = v.InferOutput<typeof DestinationOption>;

export const DestinationOptionPage = pageOf(DestinationOption);

export interface DestinationQuery {
	kind?: string | readonly string[];
	q?: string;
	department_id?: string;
	/** Only what a record of this department may use: with several companies its own */
	for_department?: string;
	/** Single destinations, each as kind:id */
	ref?: string | readonly string[];
	limit?: number;
}

/** Where a picker reads its destinations, a page at a time */
export type DestinationSource = (
	query: DestinationQuery & { limit: number; offset: number },
	signal?: AbortSignal
) => Promise<v.InferOutput<typeof DestinationOptionPage>>;

/** One page of the destinations that fit the query, for a list that loads on */
export const destinationPage: DestinationSource = (query, signal) => {
	return api(wrapped(DestinationOptionPage), '/api/destinations', { query: { ...query }, signal });
};

/** Every destination that fits the query, or one page when the query sets a limit */
export async function listDestinations(
	query: DestinationQuery,
	signal?: AbortSignal
): Promise<DestinationOption[]> {
	const one = (limit: number, offset: number) => destinationPage({ limit, offset, ...query }, signal);
	if (query.limit !== undefined) return (await one(query.limit, 0)).items;
	return allItems(one);
}

/** The voicemail boxes a call can go to: an extension's box by the extension's number, a shared box by its own if it has one */
export function listVoicemailTargets(signal?: AbortSignal): Promise<DestinationOption[]> {
	return listDestinations({ kind: 'voicemail' }, signal);
}
