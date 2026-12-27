/**
 * /api/webhooks and /api/event-types: webhooks that send events to other
 * systems, their delivery log, and the catalogue of events. The secret
 * comes once, in the answer that creates a webhook or makes a new secret.
 * Shapes as in openapi.json (Webhook, WebhookPage, WebhookWithSecret,
 * Delivery, DeliveryPage, EventType, EventTypePage).
 */

import * as v from 'valibot';
import { Ok, api, wrapped } from './client.ts';
import { pageOf } from './users.ts';

export const Webhook = v.object({
	id: v.string(),
	name: v.string(),
	url: v.string(),
	events: v.array(v.string()),
	/** "" for every department */
	department_id: v.string(),
	allowed_networks: v.array(v.string()),
	enabled: v.boolean(),
	/** call.record carries the mood score of a recorded call */
	send_sentiment: v.boolean(),
	/** Why the server paused it: "failures", "gone"; "" otherwise */
	paused_reason: v.picklist(['', 'failures', 'gone']),
	/** No presence event is sent: who set it up may no longer see them */
	presence_stopped: v.boolean(),
	failures: v.number(),
	failing_since: v.nullable(v.string()),
	last_success_at: v.nullable(v.string()),
	last_failure_at: v.nullable(v.string()),
	created_at: v.string(),
	updated_at: v.string()
});
export type Webhook = v.InferOutput<typeof Webhook>;

export const WebhookPage = pageOf(Webhook);
export type WebhookPage = v.InferOutput<typeof WebhookPage>;

export const WebhookWithSecret = v.object({ webhook: Webhook, secret: v.string() });
export type WebhookWithSecret = v.InferOutput<typeof WebhookWithSecret>;

export const DeliveryResponse = v.object({
	status: v.number(),
	headers: v.record(v.string(), v.string()),
	body: v.string()
});

export const Delivery = v.object({
	id: v.string(),
	webhook_id: v.string(),
	event_id: v.string(),
	event_type: v.string(),
	status: v.picklist(['pending', 'succeeded', 'failed', 'cancelled']),
	test: v.boolean(),
	attempts: v.number(),
	next_attempt_at: v.nullable(v.string()),
	request: v.object({ url: v.string(), headers: v.record(v.string(), v.string()), body: v.string() }),
	response: v.nullable(DeliveryResponse),
	error: v.string(),
	duration_ms: v.number(),
	created_at: v.string(),
	updated_at: v.string(),
	/** The bodies are left out: the reader may not see the event's data */
	body_hidden: v.boolean()
});
export type Delivery = v.InferOutput<typeof Delivery>;

export const DeliveryPage = pageOf(Delivery);
export type DeliveryPage = v.InferOutput<typeof DeliveryPage>;

export const EventType = v.object({
	type: v.string(),
	group: v.string(),
	subscribable: v.boolean(),
	/** In the request's language */
	description: v.string(),
	example: v.unknown()
});
export type EventType = v.InferOutput<typeof EventType>;

export const EventTypePage = pageOf(EventType);

export function listEventTypes(signal?: AbortSignal): Promise<EventType[]> {
	return api(wrapped(EventTypePage), '/api/event-types', { signal }).then((p) => p.items);
}

export function listWebhooks(
	query: { limit: number; offset: number },
	signal?: AbortSignal
): Promise<WebhookPage> {
	return api(wrapped(WebhookPage), '/api/webhooks', { query: { ...query }, signal });
}

export interface WebhookInput {
	name: string;
	url: string;
	events: string[];
	department_id: string;
	allowed_networks: string[];
	enabled: boolean;
	send_sentiment: boolean;
}

export function createWebhook(body: WebhookInput): Promise<WebhookWithSecret> {
	return api(wrapped(WebhookWithSecret), '/api/webhooks', { method: 'POST', body });
}

export function updateWebhook(id: string, body: Partial<WebhookInput>): Promise<Webhook> {
	return api(wrapped(Webhook), `/api/webhooks/${encodeURIComponent(id)}`, { method: 'PATCH', body });
}

export function deleteWebhook(id: string): Promise<unknown> {
	return api(Ok, `/api/webhooks/${encodeURIComponent(id)}`, { method: 'DELETE' });
}

export function rotateWebhookSecret(id: string): Promise<WebhookWithSecret> {
	return api(wrapped(WebhookWithSecret), `/api/webhooks/${encodeURIComponent(id)}/secret`, {
		method: 'POST'
	});
}

export function testWebhook(id: string): Promise<Delivery> {
	return api(wrapped(Delivery), `/api/webhooks/${encodeURIComponent(id)}/test`, { method: 'POST' });
}

export function listDeliveries(
	id: string,
	query: { status?: string; limit: number; offset: number },
	signal?: AbortSignal
): Promise<DeliveryPage> {
	return api(wrapped(DeliveryPage), `/api/webhooks/${encodeURIComponent(id)}/deliveries`, {
		query: { status: query.status || undefined, limit: query.limit, offset: query.offset },
		signal
	});
}

export function redeliver(id: string, deliveryId: string): Promise<Delivery> {
	return api(
		wrapped(Delivery),
		`/api/webhooks/${encodeURIComponent(id)}/deliveries/${encodeURIComponent(deliveryId)}/redeliver`,
		{ method: 'POST' }
	);
}
