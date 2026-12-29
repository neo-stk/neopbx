/**
 * /api/schedules and /api/holiday-sets: office hours with their weekly
 * hours, breaks, holidays, public holiday sets and open days, the override
 * that opens or closes them by hand, and the public holiday sets. Also the DIDs and
 * inbound rules that follow office hours (/api/dids, /api/inbound-rules).
 * Shapes as in openapi.json (Schedule, SchedulePage, HolidayDatePage,
 * HolidaySet, HolidaySetPage, HolidaySetYear, DID, DIDPage, InboundRule,
 * InboundRulePage); docs/office-hours.md describes the model.
 */

import * as v from 'valibot';
import { Ok, api, wrapped } from './client.ts';
import { allItems } from './pages.ts';
import { pageOf } from './users.ts';

export const HOURS_STATES = ['open', 'closed', 'break', 'holiday'] as const;
export type HoursState = (typeof HOURS_STATES)[number];

export const DAYS = ['monday', 'tuesday', 'wednesday', 'thursday', 'friday', 'saturday', 'sunday'] as const;
export type Day = (typeof DAYS)[number];

export const ScheduleRange = v.object({ day: v.picklist(DAYS), start: v.string(), end: v.string() });
export type ScheduleRange = v.InferOutput<typeof ScheduleRange>;

export const ScheduleHoliday = v.object({
	name: v.string(),
	/** YYYY-MM-DD */
	date: v.string(),
	/** YYYY-MM-DD of the last day; '' for one day */
	end_date: v.string(),
	yearly: v.boolean(),
	/** What a menu plays on the holiday before the call goes on: an announcement's key, '' for nothing */
	prompt: v.string()
});
export type ScheduleHoliday = v.InferOutput<typeof ScheduleHoliday>;

/** A day or a run of days with hours of its own, dates as a holiday's */
export const ScheduleOpenDay = v.object({
	name: v.string(),
	date: v.string(),
	end_date: v.string(),
	yearly: v.boolean(),
	hours: v.array(v.object({ start: v.string(), end: v.string() }))
});
export type ScheduleOpenDay = v.InferOutput<typeof ScheduleOpenDay>;

export const ScheduleOverride = v.object({
	state: v.picklist(HOURS_STATES),
	until: v.nullable(v.string()),
	set_at: v.string(),
	set_by: v.string()
});

export const ScheduleState = v.object({
	state: v.picklist(HOURS_STATES),
	reason: v.picklist(['hours', 'break', 'holiday', 'override', 'closed']),
	holiday: v.string(),
	/** The open day whose hours decide today; '' on any other day */
	open_day: v.string(),
	until: v.nullable(v.string()),
	/** The state from until on; '' without one */
	next: v.picklist(['', ...HOURS_STATES]),
	time_zone: v.string()
});
export type ScheduleState = v.InferOutput<typeof ScheduleState>;

export const ScheduleUse = v.object({
	kind: v.picklist([
		'did',
		'inbound_rule',
		'ivr_menu',
		'live_chat_widget',
		'queue',
		'ring_group',
		'sms_number'
	]),
	id: v.string(),
	name: v.string()
});
export type ScheduleUse = v.InferOutput<typeof ScheduleUse>;

export const Schedule = v.object({
	id: v.string(),
	department_id: v.string(),
	name: v.string(),
	time_zone: v.string(),
	department_hours: v.boolean(),
	code: v.string(),
	hours: v.array(ScheduleRange),
	breaks: v.array(ScheduleRange),
	holidays: v.array(ScheduleHoliday),
	holiday_sets: v.array(v.string()),
	open_days: v.array(ScheduleOpenDay),
	override: v.nullable(ScheduleOverride),
	created_at: v.string(),
	updated_at: v.string(),
	state: ScheduleState,
	/** Only in the answers about one schedule */
	used_by: v.optional(v.array(ScheduleUse))
});
export type Schedule = v.InferOutput<typeof Schedule>;

export const SchedulePage = pageOf(Schedule);

export const HolidayDate = v.object({ date: v.string(), name: v.string(), set: v.string() });
export type HolidayDate = v.InferOutput<typeof HolidayDate>;
export const HolidayDatePage = pageOf(HolidayDate);

const setMembers = {
	id: v.string(),
	country: v.string(),
	region: v.string(),
	name: v.string(),
	include: v.array(v.string()),
	sources: v.array(v.string()),
	holidays: v.number()
};
export const HolidaySet = v.object(setMembers);
export type HolidaySet = v.InferOutput<typeof HolidaySet>;
export const HolidaySetPage = v.object({
	...pageOf(HolidaySet).entries,
	/** The server's country, whose sets come first */
	country: v.string()
});
export const HolidaySetYear = v.object({ ...setMembers, year: v.number(), days: v.array(HolidayDate) });
export type HolidaySetYear = v.InferOutput<typeof HolidaySetYear>;

export interface ScheduleFields {
	name?: string;
	department_id?: string;
	time_zone?: string;
	department_hours?: boolean;
	code?: string;
	hours?: ScheduleRange[];
	breaks?: ScheduleRange[];
	holidays?: ScheduleHoliday[];
	holiday_sets?: string[];
	open_days?: ScheduleOpenDay[];
}

export function listSchedules(
	query: { limit: number; offset: number; department_id?: string },
	signal?: AbortSignal
): Promise<v.InferOutput<typeof SchedulePage>> {
	return api(wrapped(SchedulePage), '/api/schedules', { query: { ...query }, signal });
}

/** Every schedule the person may see, for pickers */
export async function allSchedules(signal?: AbortSignal): Promise<Schedule[]> {
	const out: Schedule[] = [];
	for (let offset = 0; ; offset += 500) {
		const page = await listSchedules({ limit: 500, offset }, signal);
		out.push(...page.items);
		if (!page.items.length || out.length >= page.total) return out;
	}
}

const path = (id: string) => `/api/schedules/${encodeURIComponent(id)}`;

export function getSchedule(id: string, signal?: AbortSignal): Promise<Schedule> {
	return api(wrapped(Schedule), path(id), { signal });
}

export function createSchedule(body: ScheduleFields & { name: string }): Promise<Schedule> {
	return api(wrapped(Schedule), '/api/schedules', { method: 'POST', body });
}

/** A change on an older copy than `version` (its updated_at) is refused with 412 changed_meanwhile */
export function updateSchedule(id: string, body: ScheduleFields, version: string): Promise<Schedule> {
	return api(wrapped(Schedule), path(id), {
		method: 'PATCH',
		body,
		headers: { 'If-Match': `"${version}"` }
	});
}

export function deleteSchedule(id: string): Promise<unknown> {
	return api(Ok, path(id), { method: 'DELETE' });
}

/** Opens or closes by hand until an instant (RFC 3339), or until taken back when until is null */
export function setOverride(id: string, state: HoursState, until: string | null): Promise<Schedule> {
	return api(wrapped(Schedule), `${path(id)}/override`, { method: 'PUT', body: { state, until } });
}

export function clearOverride(id: string): Promise<Schedule> {
	return api(wrapped(Schedule), `${path(id)}/override`, { method: 'DELETE' });
}

export function listScheduleHolidays(id: string, year: number, signal?: AbortSignal) {
	return api(wrapped(HolidayDatePage), `${path(id)}/holidays`, {
		query: { year, limit: 1000, offset: 0 },
		signal
	});
}

/** Every holiday set, and the server's country */
export async function listHolidaySets(
	signal?: AbortSignal
): Promise<{ items: v.InferOutput<typeof HolidaySetPage>['items']; country: string }> {
	let country = '';
	const items = await allItems(async (limit, offset) => {
		const page = await api(wrapped(HolidaySetPage), '/api/holiday-sets', {
			query: { limit, offset },
			signal
		});
		country = page.country;
		return page;
	});
	return { items, country };
}

export function getHolidaySet(id: string, year: number, signal?: AbortSignal): Promise<HolidaySetYear> {
	return api(wrapped(HolidaySetYear), `/api/holiday-sets/${encodeURIComponent(id)}`, {
		query: { year },
		signal
	});
}

/* ── DIDs and inbound rules that follow office hours ── */

export const Destination = v.object({ kind: v.string(), id: v.string() });
export type Destination = v.InferOutput<typeof Destination>;

const hoursMembers = {
	schedule_id: v.string(),
	closed_destination: v.nullable(Destination),
	break_destination: v.nullable(Destination),
	holiday_destination: v.nullable(Destination)
};

export const DID = v.object({
	id: v.string(),
	number: v.string(),
	trunk_id: v.string(),
	department_id: v.string(),
	name: v.string(),
	/** Where the name goes with the caller's on ringing devices */
	show_name: v.picklist(['off', 'before', 'after']),
	destination: v.nullable(Destination),
	...hoursMembers,
	created_at: v.string(),
	updated_at: v.string(),
	/** The box the number's fax machines go to; null when it does not listen for them */
	fax_detection: v.nullable(v.object({ box_id: v.string(), box_name: v.string() }))
});
export type DID = v.InferOutput<typeof DID>;
export const DIDPage = pageOf(DID);
export type DIDPage = v.InferOutput<typeof DIDPage>;

export const InboundRule = v.object({
	id: v.string(),
	did_id: v.string(),
	department_id: v.string(),
	position: v.number(),
	name: v.string(),
	caller_pattern: v.string(),
	destination: Destination,
	...hoursMembers,
	created_at: v.string(),
	updated_at: v.string()
});
export type InboundRule = v.InferOutput<typeof InboundRule>;
export const InboundRulePage = pageOf(InboundRule);

/** The office hours members of a DID, an inbound rule or an IVR menu */
export interface HoursFields {
	schedule_id: string;
	closed_destination: Destination | null;
	break_destination: Destination | null;
	holiday_destination: Destination | null;
}

export function listInboundRules(signal?: AbortSignal): Promise<InboundRule[]> {
	return allItems((limit, offset) =>
		api(wrapped(InboundRulePage), '/api/inbound-rules', { query: { limit, offset }, signal })
	);
}

export function setDIDHours(id: string, body: HoursFields): Promise<DID> {
	return api(wrapped(DID), `/api/dids/${encodeURIComponent(id)}`, { method: 'PATCH', body });
}

export function setInboundRuleHours(id: string, body: HoursFields): Promise<InboundRule> {
	return api(wrapped(InboundRule), `/api/inbound-rules/${encodeURIComponent(id)}`, { method: 'PATCH', body });
}
