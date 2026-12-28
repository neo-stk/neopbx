/**
 * /api/call-flows: call flows (the call flow designer). A flow has a number
 * of the number space, a draft (a CallFlowDocument), published versions
 * with rollback, secrets for its HTTP requests, the check of a document,
 * the component catalogue and test runs. Shapes as in openapi.json
 * (CallFlow, CallFlowDetail, CallFlowDocument, CallFlowFinding,
 * CallFlowCatalogue, CallFlowRun, ...); docs/call-flows.md describes the
 * model.
 */

import * as v from 'valibot';
import { Ok, api, wrapped } from './client.ts';
import { Destination } from './schedules.ts';
import { pageOf } from './users.ts';

export const Variable = v.object({
	name: v.string(),
	type: v.picklist(['string', 'number', 'boolean']),
	default: v.string()
});
export type Variable = v.InferOutput<typeof Variable>;

/** A node's settings: their members depend on its type (CallFlowConfig<Type>) */
export const Config = v.record(v.string(), v.unknown());
export type Config = v.InferOutput<typeof Config>;

export const FlowNode = v.object({
	id: v.string(),
	type: v.string(),
	label: v.string(),
	x: v.number(),
	y: v.number(),
	/** How far from its own place on the map a person put it; missing when it stands there */
	offset: v.optional(v.object({ x: v.number(), y: v.number() })),
	config: Config
});
export type FlowNode = v.InferOutput<typeof FlowNode>;

export const Edge = v.object({ from: v.string(), port: v.string(), to: v.string() });
export type Edge = v.InferOutput<typeof Edge>;

export const Limits = v.object({
	max_steps: v.number(),
	max_seconds: v.number(),
	max_requests: v.number(),
	max_mails: v.number(),
	max_calls: v.number()
});
export type Limits = v.InferOutput<typeof Limits>;

export const FlowDocument = v.object({
	format: v.literal('neopbx.call_flow'),
	version: v.literal(1),
	time_zone: v.string(),
	language: v.string(),
	variables: v.array(Variable),
	nodes: v.array(FlowNode),
	edges: v.array(Edge),
	limits: Limits,
	fallback: v.nullable(Destination)
});
export type FlowDocument = v.InferOutput<typeof FlowDocument>;

export const Finding = v.object({
	severity: v.picklist(['error', 'warning']),
	code: v.string(),
	node_id: v.string(),
	field: v.string(),
	params: v.record(v.string(), v.string()),
	message: v.string()
});
export type Finding = v.InferOutput<typeof Finding>;

const flowMembers = {
	id: v.string(),
	number: v.string(),
	department_id: v.string(),
	name: v.string(),
	description: v.string(),
	published_version: v.number(),
	draft_changed: v.boolean(),
	draft_updated_at: v.string(),
	draft_updated_by: v.string(),
	created_at: v.string(),
	updated_at: v.string()
};

export const CallFlow = v.object(flowMembers);
export type CallFlow = v.InferOutput<typeof CallFlow>;
export const CallFlowPage = pageOf(CallFlow);

export const CallFlowDetail = v.object({
	...flowMembers,
	sms_permission_required_in: v.optional(v.string()),
	recording_permission_required_in: v.optional(v.string()),
	draft: FlowDocument,
	findings: v.array(Finding),
	secret_names: v.array(v.string())
});
export type CallFlowDetail = v.InferOutput<typeof CallFlowDetail>;

export const Version = v.object({
	sms_unavailable: v.optional(v.string()),
	version: v.number(),
	note: v.string(),
	published_at: v.string(),
	published_by: v.string()
});
export type Version = v.InferOutput<typeof Version>;
export const VersionPage = pageOf(Version);
export const VersionDetail = v.object({ ...Version.entries, document: FlowDocument });
export type VersionDetail = v.InferOutput<typeof VersionDetail>;

export const Published = v.object({ version: v.number() });

/** How a flow's real calls went over the last days (#954) */
export const Figures = v.object({
	days: v.number(),
	calls: v.number(),
	steps: v.record(v.string(), v.number()),
	ways: v.array(v.object({ from: v.string(), to: v.string(), calls: v.number() })),
	results: v.record(v.string(), v.number())
});
export type Figures = v.InferOutput<typeof Figures>;
const CallMe = v.object({ call_id: v.string() });

export const Field = v.object({
	name: v.string(),
	kind: v.string(),
	required: v.boolean(),
	min: v.nullable(v.number()),
	max: v.nullable(v.number()),
	default: v.unknown(),
	options: v.nullable(v.array(v.string()))
});
export type Field = v.InferOutput<typeof Field>;

export const Component = v.object({
	type: v.string(),
	category: v.picklist(['call', 'logic', 'tools', 'phone_system']),
	ports: v.nullable(v.array(v.object({ name: v.string(), optional: v.boolean() }))),
	dynamic_ports: v.string(),
	fields: v.nullable(v.array(Field)),
	terminal: v.boolean(),
	waits: v.boolean()
});
export type Component = v.InferOutput<typeof Component>;

export const Catalogue = v.object({
	components: v.array(Component),
	functions: v.array(v.object({ name: v.string(), signature: v.string() })),
	builtins: v.array(v.object({ name: v.string(), type: v.picklist(['string', 'number', 'boolean']) })),
	providers: v.array(v.string()),
	text_to_speech: v.boolean(),
	speech_to_text: v.boolean(),
	keys: v.array(v.string()),
	default_limits: Limits,
	max_limits: Limits
});
export type Catalogue = v.InferOutput<typeof Catalogue>;

export const Template = v.object({ id: v.string(), document: FlowDocument });
export type Template = v.InferOutput<typeof Template>;
export const TemplatePage = pageOf(Template);

export const CheckResult = v.object({
	findings: v.array(Finding),
	sms_permission_required_in: v.optional(v.string()),
	recording_permission_required_in: v.optional(v.string())
});

export const TraceEvent = v.object({
	at: v.string(),
	node_id: v.string(),
	type: v.string(),
	event: v.picklist(['entered', 'port', 'said', 'heard', 'request', 'set', 'log', 'end']),
	port: v.string(),
	detail: v.string()
});
export type TraceEvent = v.InferOutput<typeof TraceEvent>;

export const Run = v.object({
	result: v.string(),
	path: v.array(v.string()),
	events: v.array(TraceEvent),
	variables: v.record(v.string(), v.union([v.string(), v.number(), v.boolean()])),
	inputs_used: v.number(),
	duration_ms: v.number(),
	mails: v.array(v.string()),
	/** The texts, team chat posts and webhook events it would have sent; nothing is sent */
	messages: v.array(
		v.object({ kind: v.picklist(['sms', 'chat', 'webhook']), to: v.string(), text: v.string() })
	)
});
export type Run = v.InferOutput<typeof Run>;

/** A secret without its value, with the one host requests may send it to (#587) */
export const Secret = v.object({ name: v.string(), host: v.string() });
export type Secret = v.InferOutput<typeof Secret>;
export const SecretPage = pageOf(Secret);

export const Settings = v.object({
	allowed_networks: v.array(v.string()),
	allow_http: v.boolean(),
	sms_per_flow_hour: v.number(),
	sms_per_recipient_day: v.number(),
	mails_per_flow_hour: v.number(),
	mails_per_recipient_day: v.number(),
	posts_per_flow_hour: v.number()
});
export type Settings = v.InferOutput<typeof Settings>;

export interface ScriptResponse {
	node_id: string;
	status?: number;
	body?: string;
	fail?: boolean;
}

export interface Script {
	caller_number?: string;
	caller_name?: string;
	did?: string;
	start_at?: string;
	inputs?: string[];
	responses?: ScriptResponse[];
	live_requests?: boolean;
	recordings?: ('speak' | 'silent')[];
	lookups?: { node_id: string; found?: boolean; name?: string; company?: string }[];
	hours?: Record<string, 'open' | 'closed' | 'break' | 'holiday'>;
	speech?: string;
	extension_states?: Record<string, string>;
	queues?: Record<string, { free?: number; logged_in?: number; waiting?: number; longest_seconds?: number }>;
	discord?: { node_id: string; end: string }[];
	max_seconds?: number;
}

export interface FlowFields {
	number?: string;
	department_id?: string;
	name?: string;
	description?: string;
}

const path = (id: string) => `/api/call-flows/${encodeURIComponent(id)}`;

export function listFlows(
	query: { limit: number; offset: number; q?: string },
	signal?: AbortSignal
): Promise<v.InferOutput<typeof CallFlowPage>> {
	return api(wrapped(CallFlowPage), '/api/call-flows', {
		query: { ...query, q: query.q || undefined },
		signal
	});
}

export function getFlow(id: string, signal?: AbortSignal): Promise<CallFlowDetail> {
	return api(wrapped(CallFlowDetail), path(id), { signal });
}

export function createFlow(
	body: FlowFields & { number: string; name: string; template?: string; document?: FlowDocument }
): Promise<CallFlowDetail> {
	return api(wrapped(CallFlowDetail), '/api/call-flows', { method: 'POST', body });
}

/** A flow made from a voice menu: what it leaves out, and how many numbers it took over */
export const FromMenu = v.object({
	id: v.string(),
	published: v.boolean(),
	left: v.array(v.string()),
	moved: v.number(),
	skipped: v.optional(v.number())
});
export type FromMenu = v.InferOutput<typeof FromMenu>;

/**
 * Makes a flow from a voice menu. dry_run makes nothing and answers what
 * the flow would leave out; moving the numbers needs accept_left to name
 * exactly that (P100).
 */
export function flowFromMenu(body: {
	menu_id: string;
	number?: string;
	move_numbers?: boolean;
	accept_left?: string[];
	dry_run?: boolean;
}): Promise<FromMenu> {
	return api(wrapped(FromMenu), '/api/call-flows/from-menu', { method: 'POST', body });
}

export function updateFlow(id: string, body: FlowFields): Promise<CallFlowDetail> {
	return api(wrapped(CallFlowDetail), path(id), { method: 'PATCH', body });
}

export function deleteFlow(id: string): Promise<unknown> {
	return api(Ok, path(id), { method: 'DELETE' });
}

/**
 * Saves the draft; since is the draft_updated_at it started from, so a
 * colleague's newer draft is refused instead of overwritten (#1019).
 */
export function saveDraft(id: string, document: FlowDocument, since = ''): Promise<CallFlowDetail> {
	return api(wrapped(CallFlowDetail), `${path(id)}/draft`, {
		method: 'PUT',
		body: { document, draft_updated_at: since }
	});
}

/** Publishes the draft; since is the draft the person saw (#1019) */
export function publishFlow(id: string, note: string, since = ''): Promise<number> {
	return api(wrapped(Published), `${path(id)}/publish`, {
		method: 'POST',
		body: { note, draft_updated_at: since }
	}).then((p) => p.version);
}

export function testFlow(id: string, source: 'draft' | 'published', script: Script): Promise<Run> {
	return api(wrapped(Run), `${path(id)}/test`, { method: 'POST', body: { source, script } });
}

/** Rings one's own phone; answering runs the flow's draft (#954) */
export function callMe(id: string): Promise<string> {
	return api(wrapped(CallMe), `${path(id)}/call-me`, { method: 'POST' }).then((c) => c.call_id);
}

export function getFigures(id: string, days: 7 | 30, signal?: AbortSignal): Promise<Figures> {
	return api(wrapped(Figures), `${path(id)}/figures`, { query: { days }, signal });
}

export function listVersions(id: string, signal?: AbortSignal): Promise<Version[]> {
	return api(wrapped(VersionPage), `${path(id)}/versions`, { query: { limit: 200, offset: 0 }, signal }).then(
		(p) => p.items
	);
}

export function getVersion(id: string, version: number, signal?: AbortSignal): Promise<VersionDetail> {
	return api(wrapped(VersionDetail), `${path(id)}/versions/${version}`, { signal });
}

export function rollback(id: string, version: number, note: string): Promise<number> {
	return api(wrapped(Published), `${path(id)}/versions/${version}/publish`, {
		method: 'POST',
		body: { note }
	}).then((p) => p.version);
}

export function restoreVersion(id: string, version: number): Promise<CallFlowDetail> {
	return api(wrapped(CallFlowDetail), `${path(id)}/versions/${version}/restore`, { method: 'POST' });
}

export function listSecrets(id: string, signal?: AbortSignal): Promise<Secret[]> {
	return api(wrapped(SecretPage), `${path(id)}/secrets`, { signal }).then((p) => p.items);
}

/** Keeps a secret; an empty host takes the host of the draft's requests that name it */
export function setSecret(id: string, name: string, value: string, host = ''): Promise<Secret> {
	return api(wrapped(Secret), `${path(id)}/secrets/${encodeURIComponent(name)}`, {
		method: 'PUT',
		body: host ? { value, host } : { value }
	});
}

export function deleteSecret(id: string, name: string): Promise<unknown> {
	return api(Ok, `${path(id)}/secrets/${encodeURIComponent(name)}`, { method: 'DELETE' });
}

/** Checks a document; with flowId as that flow's draft (its department and secrets) */
export function checkDocument(
	document: unknown,
	where: { flowId?: string; departmentId?: string } = {},
	signal?: AbortSignal
): Promise<Finding[]> {
	return checkFlow(document, where, signal).then((result) => result.findings);
}

export function checkFlow(
	document: unknown,
	where: { flowId?: string; departmentId?: string },
	signal?: AbortSignal
): Promise<v.InferOutput<typeof CheckResult>> {
	return api(wrapped(CheckResult), '/api/call-flows/check', {
		method: 'POST',
		body: { document, flow_id: where.flowId || undefined, department_id: where.departmentId || undefined },
		signal
	});
}

export function getCatalogue(signal?: AbortSignal): Promise<Catalogue> {
	return api(wrapped(Catalogue), '/api/call-flows/components', { signal });
}

export function listTemplates(signal?: AbortSignal): Promise<Template[]> {
	return api(wrapped(TemplatePage), '/api/call-flows/templates', { signal }).then((p) => p.items);
}

export function getSettings(signal?: AbortSignal): Promise<Settings> {
	return api(wrapped(Settings), '/api/call-flows/settings', { signal });
}

export function saveSettings(body: Partial<Settings>): Promise<Settings> {
	return api(wrapped(Settings), '/api/call-flows/settings', { method: 'PATCH', body });
}
