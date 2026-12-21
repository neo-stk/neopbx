/**
 * /api/webcaller/*: what the web caller needs from the server. Shapes as in
 * openapi.json (WebCallerCredentials).
 *
 *   POST /api/webcaller/credentials   the SIP login of your own web device
 *   POST /api/webcaller/quality       a call's quality summary from your device (CallQualityReport)
 */

import * as v from 'valibot';
import { api, Ok, wrapped } from './client.ts';
import { pageOf } from './users.ts';
import { CallQuality } from './calls.ts';
import type { QualitySummary } from '#lib/softphone/types.ts';

export const WebCallerCredentials = v.object({
	device_id: v.string(),
	/** The device's name, which the person may change under Your devices */
	device_name: v.string(),
	/** web, desktop or mobile; '' for a client without an id */
	client_kind: v.picklist(['', 'web', 'desktop', 'mobile']),
	/** dev-<device_id>: the SIP user, also in From */
	username: v.string(),
	password: v.string(),
	extension: v.string(),
	display_name: v.string(),
	/** The host for SIP URIs */
	domain: v.string(),
	/** Where the socket opens on the console's origin: /ws/sip */
	socket_path: v.literal('/ws/sip'),
	expires_at: v.string()
});
export type WebCallerCredentials = v.InferOutput<typeof WebCallerCredentials>;

/** Who asks: the client's kept id, its kind and a name hint (docs/own-devices.md). */
export interface CredentialsClient {
	client_id: string;
	client_kind: 'web' | 'desktop' | 'mobile';
	client_name?: string;
}

export function issueWebCallerCredentials(client?: CredentialsClient): Promise<WebCallerCredentials> {
	return api(wrapped(WebCallerCredentials), '/api/webcaller/credentials', {
		method: 'POST',
		body: client,
		activity: false
	});
}

/** The body of POST /api/webcaller/quality. */
export type CallQualityReport = QualitySummary & {
	device_id: string;
	direction: 'incoming' | 'outgoing';
};

/**
 * Stores a call's quality summary on the device's leg; 404 while the
 * server has no answered call of the device that fits. keepalive: the
 * request outlives the page (#651).
 */
export function reportCallQuality(report: CallQualityReport, keepalive = false): Promise<CallQuality> {
	return api(wrapped(CallQuality), '/api/webcaller/quality', {
		method: 'POST',
		body: report,
		activity: false,
		keepalive
	});
}

/*
 * The web caller app's own routes (WebCallerProfile, WebCallerPush,
 * PushSubscription, WebCallerSettings in openapi.json):
 *
 *   GET    /api/webcaller/me                         your extension and what this server offers
 *   GET    /api/webcaller/push                       push on or off, the server's VAPID key
 *   GET    /api/webcaller/push/subscriptions         your browsers that get calls by push
 *   POST   /api/webcaller/push/subscriptions         this browser subscribes
 *   DELETE /api/webcaller/push/subscriptions/{id}    stop pushing to a browser
 *   POST   /api/webcaller/push/test                  a test notification
 *   GET    /api/webcaller/settings                   push settings (server.config)
 *   PATCH  /api/webcaller/settings
 */

export const WebCallerPush = v.object({
	enabled: v.boolean(),
	/** base64url of the uncompressed P-256 point, '' while push is off */
	public_key: v.string(),
	show_caller: v.boolean()
});
export type WebCallerPush = v.InferOutput<typeof WebCallerPush>;

export const WebCallerProfile = v.object({
	extension: v.nullable(
		v.object({
			id: v.string(),
			number: v.string(),
			name: v.string(),
			department_id: v.string(),
			enabled: v.boolean()
		})
	),
	web_device_id: v.nullable(v.string()),
	features: v.object({
		status: v.boolean(),
		record: v.boolean(),
		merge: v.boolean(),
		transfer: v.boolean(),
		/** A call can move to another device of the person, or be taken from one */
		move: v.boolean(),
		/** A ringing call can go straight to the person's enabled voicemail box */
		voicemail: v.optional(v.boolean(), false),
		/** A ringing call can be answered with a short chat or SMS message and declined */
		reply: v.optional(v.boolean(), false),
		pickup_code: v.string()
	}),
	push: WebCallerPush
});
export type WebCallerProfile = v.InferOutput<typeof WebCallerProfile>;

export const PushSubscription = v.object({
	id: v.string(),
	service: v.string(),
	label: v.string(),
	created_at: v.string(),
	last_sent_at: v.nullable(v.string()),
	last_error: v.string()
});
export type PushSubscription = v.InferOutput<typeof PushSubscription>;

export const PushSubscriptionPage = pageOf(PushSubscription);

export const WebCallerSettings = v.object({ enabled: v.boolean(), show_caller: v.boolean() });
export type WebCallerSettings = v.InferOutput<typeof WebCallerSettings>;

export function getWebCallerProfile(): Promise<WebCallerProfile> {
	return api(wrapped(WebCallerProfile), '/api/webcaller/me');
}

export function getWebCallerPush(): Promise<WebCallerPush> {
	return api(wrapped(WebCallerPush), '/api/webcaller/push');
}

export function listPushSubscriptions(): Promise<v.InferOutput<typeof PushSubscriptionPage>> {
	return api(wrapped(PushSubscriptionPage), '/api/webcaller/push/subscriptions');
}

/** The browser's PushSubscription.toJSON() and a label */
export interface PushSubscriptionInput {
	endpoint: string;
	expirationTime?: number | null;
	keys: { p256dh: string; auth: string };
	label: string;
}

export function subscribePush(input: PushSubscriptionInput): Promise<PushSubscription> {
	return api(wrapped(PushSubscription), '/api/webcaller/push/subscriptions', { method: 'POST', body: input });
}

export async function unsubscribePush(id: string): Promise<void> {
	await api(Ok, `/api/webcaller/push/subscriptions/${encodeURIComponent(id)}`, { method: 'DELETE' });
}

export function testPush(): Promise<{ sent: number; failed: number }> {
	return api(wrapped(v.object({ sent: v.number(), failed: v.number() })), '/api/webcaller/push/test', {
		method: 'POST'
	});
}

export function getWebCallerSettings(): Promise<WebCallerSettings> {
	return api(wrapped(WebCallerSettings), '/api/webcaller/settings');
}

export function saveWebCallerSettings(patch: Partial<WebCallerSettings>): Promise<WebCallerSettings> {
	return api(wrapped(WebCallerSettings), '/api/webcaller/settings', { method: 'PATCH', body: patch });
}
