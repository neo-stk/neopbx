/**
 * Statuses and forwarding (docs/forwarding.md): GET /api/me/status,
 * GET /api/statuses, GET and PUT /api/extensions/{id}/status, GET and
 * PATCH /api/extensions/{id}/forwarding, the exceptions under
 * /api/extensions/{id}/forwarding/exceptions, the call forwards under
 * /api/extensions/{id}/forwarding/calls, the status schedule under
 * /api/extensions/{id}/status-schedule, GET /api/feature-codes and
 * GET /api/status-settings. Shapes as in openapi.json (ExtensionStatus,
 * ExtensionStatusPage, Forwarding, StatusProfile, ForwardRules,
 * ForwardRule, ForwardTarget, ForwardException, ForwardHours,
 * StatusScheduleEntry, FeatureCode, StatusNames).
 */

import * as v from 'valibot';
import { Ok, api, wrapped } from './client.ts';
import { NamedLine } from './departments.ts';
import { allItems } from './pages.ts';
import { DestinationOption, DestinationOptionPage } from './trunks.ts';
import { pageOf } from './users.ts';

export const STATUSES = ['available', 'away', 'dnd', 'custom_1', 'custom_2'] as const;
export const StatusValue = v.picklist(STATUSES);
export type StatusValue = v.InferOutput<typeof StatusValue>;

export const StatusNames = v.object({ custom_1: v.string(), custom_2: v.string() });
export type StatusNames = v.InferOutput<typeof StatusNames>;

export const ExtensionStatus = v.object({
	extension_id: v.string(),
	number: v.string(),
	name: v.string(),
	department_id: v.string(),
	status: StatusValue,
	message: v.string(),
	until: v.nullable(v.string()),
	revert_to: v.string(),
	on_call: v.boolean(),
	names: StatusNames,
	changed_at: v.nullable(v.string())
});
export type ExtensionStatus = v.InferOutput<typeof ExtensionStatus>;

export const ExtensionStatusPage = pageOf(ExtensionStatus);
export type ExtensionStatusPage = v.InferOutput<typeof ExtensionStatusPage>;

export const ForwardTarget = v.object({ kind: v.string(), id: v.string() });
export type ForwardTarget = v.InferOutput<typeof ForwardTarget>;

export const ForwardRule = v.object({
	internal: v.nullable(ForwardTarget),
	external: v.nullable(ForwardTarget)
});
export type ForwardRule = v.InferOutput<typeof ForwardRule>;

export const ForwardRules = v.object({
	no_answer: ForwardRule,
	busy: ForwardRule,
	unregistered: ForwardRule
});
export type ForwardRules = v.InferOutput<typeof ForwardRules>;

export const QueueMode = v.picklist(['keep', 'log_in', 'log_out']);

export const StatusProfile = v.object({
	status: StatusValue,
	no_answer_seconds: v.number(),
	ring_devices: v.boolean(),
	ring_mobile: v.boolean(),
	accept_multiple_calls: v.boolean(),
	push: v.boolean(),
	ignore_ring_group_calls: v.boolean(),
	queues: QueueMode,
	forward: ForwardRules
});
export type StatusProfile = v.InferOutput<typeof StatusProfile>;

/** The statuses the office hours of the extension's department set */
export const HoursStatuses = v.object({
	enabled: v.boolean(),
	open: StatusValue,
	closed: StatusValue,
	break: StatusValue
});
export type HoursStatuses = v.InferOutput<typeof HoursStatuses>;

export const FORWARD_CASES = ['all', 'no_answer', 'busy'] as const;
export type ForwardCase = (typeof FORWARD_CASES)[number];

/** A call forward, which holds in every status; the number stays while it is off */
export const CallForward = v.object({
	enabled: v.boolean(),
	number: v.string(),
	kind: v.picklist(['', 'extension', 'external_number'])
});
export type CallForward = v.InferOutput<typeof CallForward>;

export const CallForwards = v.object({ all: CallForward, no_answer: CallForward, busy: CallForward });
export type CallForwards = v.InferOutput<typeof CallForwards>;

export const Forwarding = v.object({
	extension_id: v.string(),
	mobile_number: v.string(),
	mobile_confirm: v.boolean(),
	custom_1_name: v.string(),
	custom_2_name: v.string(),
	profiles: v.array(StatusProfile),
	office_hours: HoursStatuses,
	/** The department has office hours of its own, which statuses and exceptions can follow */
	has_office_hours: v.boolean(),
	forwards: CallForwards,
	/** What a call that goes on outside shows: the server's choice, our number or the caller's */
	forwarded_caller: v.picklist(['server', 'own', 'caller']),
	/** Whether the phone may forward outside by dial code; only for an extension without a person */
	phone_forwards_outside: v.optional(v.picklist(['server', 'on', 'off'])),
	/** The server's setting for it */
	phones_forward_outside: v.optional(v.boolean()),
	/** The lines where it shows our number whatever is chosen */
	lines_with_own_number: v.optional(v.array(NamedLine)),
	updated_at: v.string()
});
export type Forwarding = v.InferOutput<typeof Forwarding>;

export const HOURS_WHEN = ['', 'office_hours', 'out_of_office', 'break', 'holiday'] as const;
export const ForwardHours = v.object({
	days: v.array(v.number()),
	from: v.string(),
	to: v.string(),
	/** The office hours it follows instead; '' for the days and times */
	when: v.picklist(HOURS_WHEN),
	/** Its days and times leave out the holidays of the office hours */
	skip_holidays: v.boolean()
});
export type ForwardHours = v.InferOutput<typeof ForwardHours>;

export const ForwardException = v.object({
	id: v.string(),
	extension_id: v.string(),
	position: v.number(),
	name: v.string(),
	caller_pattern: v.string(),
	did: v.string(),
	hours: ForwardHours,
	destination: ForwardTarget,
	/** The extension rings when nobody answers at the destination */
	rebound: v.boolean(),
	created_at: v.string(),
	updated_at: v.string()
});
export type ForwardException = v.InferOutput<typeof ForwardException>;
export const ForwardExceptionPage = pageOf(ForwardException);

export const StatusScheduleEntry = v.object({
	id: v.string(),
	extension_id: v.string(),
	days: v.array(v.number()),
	time: v.string(),
	status: StatusValue,
	created_at: v.string()
});
export type StatusScheduleEntry = v.InferOutput<typeof StatusScheduleEntry>;
export const StatusSchedulePage = pageOf(StatusScheduleEntry);

export const FeatureCode = v.object({
	id: v.string(),
	feature: v.string(),
	code: v.string(),
	enabled: v.boolean(),
	updated_at: v.string(),
	/** Dialling the code calls the emergency services, so it never runs */
	emergency_clash: v.boolean(),
	/** The feature of another code this one starts or that starts it, saved before the check covered it; '' for none */
	overlaps: v.string()
});
export type FeatureCode = v.InferOutput<typeof FeatureCode>;
export const FeatureCodePage = pageOf(FeatureCode);

const ext = (id: string) => `/api/extensions/${encodeURIComponent(id)}`;

export function getMyStatus(signal?: AbortSignal): Promise<ExtensionStatus> {
	return api(wrapped(ExtensionStatus), '/api/me/status', { signal });
}

export function listStatuses(
	query: { status?: string; limit: number; offset: number },
	signal?: AbortSignal
): Promise<ExtensionStatusPage> {
	return api(wrapped(ExtensionStatusPage), '/api/statuses', {
		query: { status: query.status || undefined, limit: query.limit, offset: query.offset },
		signal
	});
}

export function getStatus(id: string, signal?: AbortSignal): Promise<ExtensionStatus> {
	return api(wrapped(ExtensionStatus), `${ext(id)}/status`, { signal });
}

export interface StatusChange {
	status: StatusValue;
	message: string;
	/** How long the status lasts; left out for a status without an end */
	duration_seconds?: number;
}

export function setStatus(id: string, body: StatusChange): Promise<ExtensionStatus> {
	return api(wrapped(ExtensionStatus), `${ext(id)}/status`, { method: 'PUT', body });
}

export function getForwarding(id: string, signal?: AbortSignal): Promise<Forwarding> {
	return api(wrapped(Forwarding), `${ext(id)}/forwarding`, { signal });
}

/** Without a number the forward keeps the one it had */
export function setCallForward(
	id: string,
	forwardCase: ForwardCase,
	body: { enabled: boolean; number?: string }
): Promise<Forwarding> {
	return api(wrapped(Forwarding), `${ext(id)}/forwarding/calls/${forwardCase}`, { method: 'PUT', body });
}

export interface ForwardingChange {
	forwarded_caller?: Forwarding['forwarded_caller'];
	phone_forwards_outside?: 'server' | 'on' | 'off';
	mobile_number?: string;
	mobile_confirm?: boolean;
	custom_1_name?: string;
	custom_2_name?: string;
	profiles?: StatusProfile[];
	office_hours?: HoursStatuses;
}

/** With `version` (the settings' updated_at as loaded), a change on an older copy is refused with 412 changed_meanwhile */
export function updateForwarding(id: string, body: ForwardingChange, version?: string): Promise<Forwarding> {
	return api(wrapped(Forwarding), `${ext(id)}/forwarding`, {
		method: 'PATCH',
		body,
		...(version ? { headers: { 'If-Match': `"${version}"` } } : {})
	});
}

/** The places in the phone system a rule of the extension may send calls to */
export function listForwardTargets(id: string, signal?: AbortSignal): Promise<DestinationOption[]> {
	return allItems((limit, offset) =>
		api(wrapped(DestinationOptionPage), `${ext(id)}/forwarding/targets`, { query: { limit, offset }, signal })
	);
}

export function listExceptions(id: string, signal?: AbortSignal): Promise<ForwardException[]> {
	return api(wrapped(ForwardExceptionPage), `${ext(id)}/forwarding/exceptions`, { signal }).then(
		(p) => p.items
	);
}

export interface ExceptionFields {
	name: string;
	caller_pattern: string;
	did: string;
	hours: ForwardHours;
	destination: ForwardTarget;
	rebound: boolean;
	position?: number;
}

export function createException(id: string, body: ExceptionFields): Promise<ForwardException> {
	return api(wrapped(ForwardException), `${ext(id)}/forwarding/exceptions`, { method: 'POST', body });
}

export function updateException(
	id: string,
	exceptionId: string,
	body: ExceptionFields
): Promise<ForwardException> {
	return api(
		wrapped(ForwardException),
		`${ext(id)}/forwarding/exceptions/${encodeURIComponent(exceptionId)}`,
		{
			method: 'PATCH',
			body
		}
	);
}

export async function deleteException(id: string, exceptionId: string): Promise<void> {
	await api(Ok, `${ext(id)}/forwarding/exceptions/${encodeURIComponent(exceptionId)}`, { method: 'DELETE' });
}

export function listSchedule(id: string, signal?: AbortSignal): Promise<StatusScheduleEntry[]> {
	return api(wrapped(StatusSchedulePage), `${ext(id)}/status-schedule`, { signal }).then((p) => p.items);
}

export function createScheduleEntry(
	id: string,
	body: { days: number[]; time: string; status: StatusValue }
): Promise<StatusScheduleEntry> {
	return api(wrapped(StatusScheduleEntry), `${ext(id)}/status-schedule`, { method: 'POST', body });
}

export async function deleteScheduleEntry(id: string, entryId: string): Promise<void> {
	await api(Ok, `${ext(id)}/status-schedule/${encodeURIComponent(entryId)}`, { method: 'DELETE' });
}

export function listFeatureCodes(signal?: AbortSignal): Promise<FeatureCode[]> {
	return api(wrapped(FeatureCodePage), '/api/feature-codes', { signal }).then((p) => p.items);
}

/** Changes a dial code or switches it off (server.config; a step-up for browser sessions) */
export function updateFeatureCode(
	id: string,
	body: { code?: string; enabled?: boolean }
): Promise<FeatureCode> {
	return api(wrapped(FeatureCode), `/api/feature-codes/${encodeURIComponent(id)}`, { method: 'PATCH', body });
}

export function getStatusNames(signal?: AbortSignal): Promise<StatusNames> {
	return api(wrapped(StatusNames), '/api/status-settings', { signal });
}
