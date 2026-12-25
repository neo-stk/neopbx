/**
 * The logic of the Integrations page (webhooks) and the API page: a
 * webhook's state in words, the event catalogue grouped for the pickers,
 * allowed networks as lines of text, a delivery's tone, and JSON for
 * people.
 */

import type { Delivery, EventType, Webhook } from '#lib/api/webhooks.ts';

export type WebhookState = 'running' | 'presence_stopped' | 'paused_failures' | 'paused_gone' | 'off';

/** What a webhook does now: delivers, was paused by the server and why, or is switched off */
export function webhookState(
	w: Pick<Webhook, 'enabled' | 'paused_reason' | 'presence_stopped'>
): WebhookState {
	if (w.enabled) return w.presence_stopped ? 'presence_stopped' : 'running';
	if (w.paused_reason === 'failures') return 'paused_failures';
	if (w.paused_reason === 'gone') return 'paused_gone';
	return 'off';
}

export const STATE_KEY: Readonly<Record<WebhookState, string>> = {
	running: 'webhooks.state_running',
	presence_stopped: 'webhooks.state_presence_stopped',
	paused_failures: 'webhooks.state_paused_failures',
	paused_gone: 'webhooks.state_paused_gone',
	off: 'webhooks.state_off'
};

export const STATE_TONE: Readonly<Record<WebhookState, string>> = {
	running: 'good',
	presence_stopped: 'warning',
	paused_failures: 'danger',
	paused_gone: 'danger',
	off: 'neutral'
};

/** The groups of the catalogue in the order the server lists them, with their names */
export const GROUP_KEY: Readonly<Record<string, string>> = {
	calls: 'webhooks.group_calls',
	devices: 'webhooks.group_devices',
	trunks: 'webhooks.group_trunks',
	presence: 'webhooks.group_presence',
	system: 'webhooks.group_system',
	queues: 'webhooks.group_queues',
	supervision: 'webhooks.group_supervision',
	route_points: 'webhooks.group_route_points',
	voicemail: 'webhooks.group_voicemail',
	recordings: 'webhooks.group_recordings',
	fax: 'webhooks.group_fax',
	chat: 'webhooks.group_chat',
	reports: 'webhooks.group_reports',
	accounts: 'webhooks.group_accounts',
	security: 'webhooks.group_security',
	audit: 'webhooks.group_audit',
	webhooks: 'webhooks.group_webhooks'
};

export interface EventGroup {
	group: string;
	types: EventType[];
}

/** The event types in their groups, in the catalogue's order; onlySubscribable leaves out webhook.test */
export function groupEvents(types: readonly EventType[], onlySubscribable = false): EventGroup[] {
	const out: EventGroup[] = [];
	for (const t of types) {
		if (onlySubscribable && !t.subscribable) continue;
		let g = out.find((x) => x.group === t.group);
		if (!g) {
			g = { group: t.group, types: [] };
			out.push(g);
		}
		g.types.push(t);
	}
	return out;
}

/** Allowed networks from a text field: one per line or separated by commas, blanks dropped */
export function parseNetworks(text: string): string[] {
	return text
		.split(/[\n,]+/)
		.map((s) => s.trim())
		.filter(Boolean);
}

export function formatNetworks(list: readonly string[]): string {
	return list.join('\n');
}

export const DELIVERY_KEY: Readonly<Record<Delivery['status'], string>> = {
	pending: 'webhooks.delivery_pending',
	succeeded: 'webhooks.delivery_succeeded',
	failed: 'webhooks.delivery_failed',
	cancelled: 'webhooks.delivery_cancelled'
};

export const DELIVERY_TONE: Readonly<Record<Delivery['status'], string>> = {
	pending: 'waiting',
	succeeded: 'good',
	failed: 'danger',
	cancelled: 'neutral'
};

/** A JSON text indented for reading; text that is no JSON comes back as it is */
export function prettyJSON(value: unknown): string {
	if (typeof value === 'string') {
		try {
			return JSON.stringify(JSON.parse(value), null, 2);
		} catch {
			return value;
		}
	}
	return JSON.stringify(value, null, 2) ?? '';
}

/** Headers as lines "Name: value", sorted by name */
export function headerLines(headers: Readonly<Record<string, string>>): string {
	return Object.keys(headers)
		.sort((a, b) => a.localeCompare(b))
		.map((k) => `${k}: ${headers[k]}`)
		.join('\n');
}

/** The websocket address of the API's events socket on this console's origin */
export function eventsSocketURL(origin: string): string {
	return origin.replace(/^http/, 'ws') + '/ws/api-events';
}

/** The address of the MCP endpoint on this console's origin */
export function mcpURL(origin: string): string {
	return `${origin}/api/mcp`;
}

/** The base address of the API on this console's origin */
export function apiURL(origin: string): string {
	return `${origin}/api`;
}

/**
 * Whether the delivery sheet offers to send a delivery again: to someone
 * who may change the webhook and read what it sent. A body the server
 * hid needs a permission the person lacks, and the server refuses the
 * redelivery then (decision P151).
 */
export function mayRedeliver(canEdit: boolean, d: { body_hidden: boolean }): boolean {
	return canEdit && !d.body_hidden;
}
