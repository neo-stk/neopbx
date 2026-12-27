/**
 * Call rules (docs/calling.md): inbound rules (/api/inbound-rules),
 * outbound rules with their order and dry run (/api/outbound-rules,
 * /order, /dry-run), blocked numbers (/api/blocked-numbers), refused
 * ranges (/api/refused-ranges), the emergency route (/api/emergency,
 * /departments/{id}, /dry-run) and the calling settings
 * (/api/calling/settings, /api/calling/countries). Shapes as in
 * openapi.json: InboundRule, OutboundRule, DryRun, DryRunTrunk,
 * DryRunDestination, BlockedNumber, RefusedRange, Emergency,
 * DepartmentEmergency, CallingSettings, CountryPlan and their pages.
 */

import * as v from 'valibot';
import { Ok, api, wrapped } from './client.ts';
import { allItems } from './pages.ts';
import { Destination } from './trunks.ts';
import { InboundRule, InboundRulePage } from './schedules.ts';
import { pageOf } from './users.ts';

/* ── Inbound rules ── */

/* Inbound rules have one schema, the office hours members included (schedules.ts) */
export { InboundRule, InboundRulePage } from './schedules.ts';

export function listInboundRules(query: { did_id?: string }, signal?: AbortSignal): Promise<InboundRule[]> {
	return allItems((limit, offset) =>
		api(wrapped(InboundRulePage), '/api/inbound-rules', { query: { ...query, limit, offset }, signal })
	);
}

export interface InboundFields {
	did_id?: string;
	position?: number;
	name?: string;
	caller_pattern?: string;
	destination?: Destination;
}

export function createInboundRule(body: InboundFields): Promise<InboundRule> {
	return api(wrapped(InboundRule), '/api/inbound-rules', { method: 'POST', body });
}

export function updateInboundRule(id: string, body: InboundFields): Promise<InboundRule> {
	return api(wrapped(InboundRule), `/api/inbound-rules/${encodeURIComponent(id)}`, { method: 'PATCH', body });
}

export function deleteInboundRule(id: string): Promise<unknown> {
	return api(Ok, `/api/inbound-rules/${encodeURIComponent(id)}`, { method: 'DELETE' });
}

/* ── Outbound rules ── */

export const OutboundRule = v.object({
	id: v.string(),
	/** null: a rule of the whole server */
	department_id: v.nullable(v.string()),
	position: v.number(),
	name: v.string(),
	prefix: v.string(),
	min_length: v.number(),
	max_length: v.number(),
	/** 200-299,301 */
	extensions: v.string(),
	strip_digits: v.number(),
	prepend: v.string(),
	trunk_ids: v.array(v.string()),
	/** What the rule's calls show; caller_id is the number of `number` */
	shows: v.picklist(['extension', 'main', 'number']),
	caller_id: v.string(),
	created_at: v.string(),
	updated_at: v.string()
});
export type OutboundRule = v.InferOutput<typeof OutboundRule>;

export const OutboundRulePage = pageOf(OutboundRule);

/** Every outbound rule: the order route needs all of them (rule_order_stale otherwise) */
export function listOutboundRules(signal?: AbortSignal): Promise<OutboundRule[]> {
	return allItems((limit, offset) =>
		api(wrapped(OutboundRulePage), '/api/outbound-rules', { query: { limit, offset }, signal })
	);
}

export interface OutboundFields {
	department_id?: string;
	position?: number;
	name?: string;
	prefix?: string;
	min_length?: number;
	max_length?: number;
	extensions?: string;
	strip_digits?: number;
	prepend?: string;
	trunk_ids?: string[];
	shows?: OutboundRule['shows'];
	caller_id?: string;
}

export function createOutboundRule(body: OutboundFields): Promise<OutboundRule> {
	return api(wrapped(OutboundRule), '/api/outbound-rules', { method: 'POST', body });
}

export function updateOutboundRule(id: string, body: OutboundFields): Promise<OutboundRule> {
	return api(wrapped(OutboundRule), `/api/outbound-rules/${encodeURIComponent(id)}`, {
		method: 'PATCH',
		body
	});
}

export function deleteOutboundRule(id: string): Promise<unknown> {
	return api(Ok, `/api/outbound-rules/${encodeURIComponent(id)}`, { method: 'DELETE' });
}

/** Puts every rule the person sees into this order; answers the rules in their new order */
export function orderOutboundRules(ids: string[]): Promise<OutboundRule[]> {
	return api(wrapped(OutboundRulePage), '/api/outbound-rules/order', { method: 'PUT', body: { ids } }).then(
		(p) => p.items
	);
}

/* ── The dry run ── */

export const DryRunTrunk = v.object({
	trunk_id: v.string(),
	trunk_name: v.string(),
	/** The number as this trunk's provider gets it */
	number: v.string(),
	caller_id: v.string(),
	caller_id_e164: v.string(),
	/** Why the trunk is not tried: disabled, outbound_off, not_assigned, unknown_trunk; '' when it is */
	skipped: v.string(),
	/** False when the trunk sends its own number whatever caller ID the call asks for */
	carries_caller_id: v.boolean(),
	/** An emergency call's line that only other companies may use, tried last */
	last_resort: v.boolean(),
	/** An emergency call's line with outgoing calls off, tried after every line with them on */
	outgoing_off: v.optional(v.boolean()),
	/** after: the line's second server right after it; first: first while the line runs on it */
	second_server: v.optional(v.picklist(['after', 'first'])),
	/** A bridge: the other phone system places the call and shows a number of its own */
	bridge: v.optional(v.boolean())
});
export type DryRunTrunk = v.InferOutput<typeof DryRunTrunk>;

export const DryRunDestination = v.object({
	kind: v.string(),
	id: v.string(),
	number: v.string(),
	name: v.string()
});

export const DryRun = v.object({
	/** internal, outbound, emergency, blocked, refused, barred, no_route, unknown_number */
	kind: v.string(),
	dialled: v.string(),
	number: v.string(),
	emergency: v.boolean(),
	anonymous: v.boolean(),
	rule_id: v.string(),
	destination: v.nullable(DryRunDestination),
	trunks: v.array(DryRunTrunk),
	/** Rules that matched before rule_id but could use none of their trunks, each with why every trunk was skipped */
	passed_rules: v.array(v.object({ rule_id: v.string(), trunks: v.array(DryRunTrunk) })),
	/** An emergency call that goes out with the trunk's own number: no usable trunk carries the emergency caller ID */
	caller_id_warning: v.boolean(),
	/** Where an emergency call's caller ID comes from; '' when each line shows its own, and for other calls */
	caller_id_source: v.picklist(['device', 'extension', 'site', 'department', 'server', '']),
	/** The number goes across a bridge to another phone system; the bridge is the one trunk */
	bridge: v.boolean()
});
export type DryRun = v.InferOutput<typeof DryRun>;

export interface DryRunFields {
	extension_id: string;
	number: string;
	device_id?: string;
	anonymous?: boolean;
}

export function dryRun(body: DryRunFields): Promise<DryRun> {
	return api(wrapped(DryRun), '/api/outbound-rules/dry-run', { method: 'POST', body });
}

export function emergencyDryRun(body: DryRunFields): Promise<DryRun> {
	return api(wrapped(DryRun), '/api/emergency/dry-run', { method: 'POST', body });
}

/* ── Blocked numbers and refused ranges ── */

export const BlockedNumber = v.object({
	id: v.string(),
	department_id: v.nullable(v.string()),
	pattern: v.string(),
	/** inbound, outbound or both */
	direction: v.string(),
	note: v.string(),
	created_at: v.string()
});
export type BlockedNumber = v.InferOutput<typeof BlockedNumber>;

export const BlockedNumberPage = pageOf(BlockedNumber);

export function listBlockedNumbers(signal?: AbortSignal): Promise<BlockedNumber[]> {
	return allItems((limit, offset) =>
		api(wrapped(BlockedNumberPage), '/api/blocked-numbers', { query: { limit, offset }, signal })
	);
}

export function createBlockedNumber(body: {
	pattern: string;
	direction: string;
	note?: string;
	department_id?: string;
}): Promise<BlockedNumber> {
	return api(wrapped(BlockedNumber), '/api/blocked-numbers', { method: 'POST', body });
}

export function deleteBlockedNumber(id: string): Promise<unknown> {
	return api(Ok, `/api/blocked-numbers/${encodeURIComponent(id)}`, { method: 'DELETE' });
}

export const RefusedRange = v.object({
	id: v.string(),
	/** The start of the refused numbers, or the whole number that is allowed */
	prefix: v.string(),
	allowed: v.boolean(),
	note: v.string(),
	created_at: v.string()
});
export type RefusedRange = v.InferOutput<typeof RefusedRange>;

export const RefusedRangePage = pageOf(RefusedRange);

export function listRefusedRanges(signal?: AbortSignal): Promise<RefusedRange[]> {
	return allItems((limit, offset) =>
		api(wrapped(RefusedRangePage), '/api/refused-ranges', { query: { limit, offset }, signal })
	);
}

export function createRefusedRange(body: {
	prefix: string;
	allowed?: boolean;
	note?: string;
}): Promise<RefusedRange> {
	return api(wrapped(RefusedRange), '/api/refused-ranges', { method: 'POST', body });
}

export function deleteRefusedRange(id: string): Promise<unknown> {
	return api(Ok, `/api/refused-ranges/${encodeURIComponent(id)}`, { method: 'DELETE' });
}

/* ── Emergency calls ── */

export const DepartmentEmergency = v.object({
	department_id: v.string(),
	trunk_id: v.string(),
	caller_id: v.string()
});
export type DepartmentEmergency = v.InferOutput<typeof DepartmentEmergency>;

/**
 * One line an emergency call tries; trunk_id is '' for a line the person
 * may not see. last_resort marks, in multi-company mode, a line only other
 * companies may use: it comes after every line of the caller's company.
 */
export const EmergencyHop = v.object({
	trunk_id: v.string(),
	caller_id: v.string(),
	last_resort: v.boolean(),
	/** A line with outgoing calls off: the call takes it only when every line with them on failed */
	outgoing_off: v.optional(v.boolean()),
	/** A line that cannot send the emergency caller ID: its calls show its own number (P42a) */
	hides_caller_id: v.optional(v.boolean()),
	/** after: the line's second server right after it; first: first while the line runs on it */
	second_server: v.optional(v.picklist(['after', 'first']))
});
export type EmergencyHop = v.InferOutput<typeof EmergencyHop>;

/** What an emergency call of one kind of caller does, from the engine's own decision */
export const EmergencyRoute = v.object({
	/** '' for calls that have no route of their own */
	department_id: v.string(),
	lines: v.array(EmergencyHop),
	hidden_lines: v.number(),
	/** The number every line shows; '' when each line shows its own main number */
	caller_id: v.string(),
	/** What is missing: none, no_trunk_set, trunk_off; '' for nothing */
	gap: v.picklist(['', 'none', 'no_trunk_set', 'trunk_off'])
});
export type EmergencyRoute = v.InferOutput<typeof EmergencyRoute>;

/** An extension, or one of its devices, whose emergency calls show a number of their own */
export const EmergencyCaller = v.object({
	extension_id: v.string(),
	extension: v.string(),
	name: v.string(),
	department_id: v.string(),
	device_id: v.string(),
	device_name: v.string(),
	caller_id: v.string()
});
export type EmergencyCaller = v.InferOutput<typeof EmergencyCaller>;

/** The number an emergency call from a phone at a site shows, and where it comes from (#1859) */
export const EmergencySiteCallerID = v.object({
	site_id: v.string(),
	name: v.string(),
	department_id: v.string(),
	caller_id: v.string(),
	source: v.picklist(['site', 'department', 'server', ''])
});
export type EmergencySiteCallerID = v.InferOutput<typeof EmergencySiteCallerID>;

export const Emergency = v.object({
	country: v.string(),
	area_code: v.string(),
	/** The country's emergency numbers, from its number plan */
	numbers: v.array(v.string()),
	trunk_id: v.string(),
	caller_id: v.string(),
	/** Seconds an emergency call rings on one line before it tries the next; the last line rings on */
	ring_seconds: v.number(),
	departments: v.array(DepartmentEmergency),
	/** The route of calls without one of their own first, then each department's own the person sees */
	routes: v.array(EmergencyRoute),
	callers: v.array(EmergencyCaller),
	callers_total: v.number(),
	/** Every site the person sees, with the number its phones show and why */
	site_caller_ids: v.array(EmergencySiteCallerID),
	/** Saved dial codes that call the emergency services when dialled */
	dial_code_clashes: v.array(v.object({ feature: v.string(), code: v.string() })),
	/** Internal numbers that call the emergency services when dialled */
	number_clashes: v.array(
		v.object({ number: v.string(), kind: v.string(), department_id: v.string(), emergency: v.string() })
	),
	/** Sites with their own country: their emergency numbers and their department's own line ('' when gone) */
	sites: v.array(
		v.object({
			site_id: v.string(),
			name: v.string(),
			country: v.string(),
			numbers: v.array(v.string()),
			department_id: v.nullable(v.string()),
			trunk_id: v.string(),
			/** The site's numbers the server's country does not share */
			unreached: v.array(v.string()),
			/** Whether the department's line carries the site's emergency calls */
			line: v.picklist(['ok', 'none', 'off', 'down'])
		})
	)
});
export type Emergency = v.InferOutput<typeof Emergency>;

export function getEmergency(signal?: AbortSignal): Promise<Emergency> {
	return api(wrapped(Emergency), '/api/emergency', { signal });
}

export function setEmergency(body: {
	trunk_id?: string;
	caller_id?: string;
	ring_seconds?: number;
}): Promise<Emergency> {
	return api(wrapped(Emergency), '/api/emergency', { method: 'PUT', body });
}

export function setDepartmentEmergency(
	departmentId: string,
	body: { trunk_id: string; caller_id: string }
): Promise<Emergency> {
	return api(wrapped(Emergency), `/api/emergency/departments/${encodeURIComponent(departmentId)}`, {
		method: 'PUT',
		body
	});
}

/* ── Where phones are, and who is told (trunk.edit from a system role) ── */

export const EmergencyLocation = v.object({
	house_number: v.string(),
	street: v.string(),
	city: v.string(),
	state: v.string(),
	postal_code: v.string(),
	/** ISO 3166-1 alpha-2 */
	country: v.string(),
	floor: v.string(),
	room: v.string()
});
export type EmergencyLocation = v.InferOutput<typeof EmergencyLocation>;

export const EmergencyPlace = v.object({
	/** The site's id, or main for the phones at no site */
	id: v.string(),
	name: v.string(),
	location: EmergencyLocation,
	/** Called, and sent a message in the app */
	people: v.array(v.object({ extension_id: v.string(), number: v.string(), name: v.string() })),
	/** Sent a mail */
	addresses: v.array(v.string())
});
export type EmergencyPlace = v.InferOutput<typeof EmergencyPlace>;

export const EmergencyPlaces = v.object({
	places: v.array(EmergencyPlace),
	/** The phones with a location of their own */
	phones: v.array(
		v.object({
			device_id: v.string(),
			name: v.string(),
			extension_id: v.string(),
			number: v.string(),
			location: EmergencyLocation
		})
	)
});
export type EmergencyPlaces = v.InferOutput<typeof EmergencyPlaces>;
export type EmergencyPhone = EmergencyPlaces['phones'][number];

export function getEmergencyPlaces(signal?: AbortSignal): Promise<EmergencyPlaces> {
	return api(wrapped(EmergencyPlaces), '/api/emergency/places', { signal });
}

export function setEmergencyPlace(
	id: string,
	body: { location?: EmergencyLocation; extension_ids?: string[]; addresses?: string[] }
): Promise<EmergencyPlaces> {
	return api(wrapped(EmergencyPlaces), `/api/emergency/places/${encodeURIComponent(id)}`, {
		method: 'PUT',
		body
	});
}

export function setEmergencyPhonePlace(
	deviceId: string,
	location: Partial<EmergencyLocation>
): Promise<EmergencyPlaces> {
	return api(wrapped(EmergencyPlaces), `/api/emergency/phones/${encodeURIComponent(deviceId)}`, {
		method: 'PUT',
		body: { location }
	});
}

/* ── Calling settings ── */

export const CallingSettings = v.object({
	country: v.string(),
	area_code: v.string(),
	journal_retention_days: v.number(),
	inbound_fallback_extension_id: v.string(),
	/** What a forwarded call shows: our number or the caller's */
	forwarded_caller: v.picklist(['own', 'caller']),
	/** Phones of extensions without a person may forward outside by dial code */
	phones_forward_outside: v.boolean()
});
export type CallingSettings = v.InferOutput<typeof CallingSettings>;

export function getCallingSettings(signal?: AbortSignal): Promise<CallingSettings> {
	return api(wrapped(CallingSettings), '/api/calling/settings', { signal });
}

export function saveCallingSettings(body: Partial<CallingSettings>): Promise<CallingSettings> {
	return api(wrapped(CallingSettings), '/api/calling/settings', { method: 'PATCH', body });
}

export const CountryPlan = v.object({
	country: v.string(),
	country_code: v.string(),
	national_prefix: v.string(),
	emergency_numbers: v.array(v.string())
});
export type CountryPlan = v.InferOutput<typeof CountryPlan>;

export const CountryPlanPage = pageOf(CountryPlan);

export function listCountries(signal?: AbortSignal): Promise<CountryPlan[]> {
	return api(wrapped(CountryPlanPage), '/api/calling/countries', { signal }).then((p) => p.items);
}
