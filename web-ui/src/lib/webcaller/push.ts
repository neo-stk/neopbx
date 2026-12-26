/**
 * Web Push for the web caller: whether this browser can get calls by push,
 * and the steps to switch it on and off. The browser parts come in as
 * dependencies, so the steps are unit tested with fakes.
 *
 * Browsers differ (docs/web-push.md): Chrome, Edge and Firefox on the
 * desktop and on Android take a subscription in a normal tab; Safari on
 * macOS from version 16; on iPhone and iPad only once the web caller is
 * added to the home screen (iOS 16.4 and later).
 */

import type { PushSubscriptionInput } from '#lib/api/webcaller.ts';

export type PushSupport = 'supported' | 'install_first' | 'unsupported';

export interface PushEnvironment {
	hasServiceWorker: boolean;
	hasPushManager: boolean;
	hasNotification: boolean;
	/** iPhone or iPad */
	ios: boolean;
	/** Opened from the home screen or as an installed app */
	standalone: boolean;
}

/** Whether this browser can get calls by push now, or after installing. */
export function pushSupport(env: PushEnvironment): PushSupport {
	if (env.hasServiceWorker && env.hasPushManager && env.hasNotification) return 'supported';
	if (env.ios && !env.standalone && env.hasServiceWorker) return 'install_first';
	return 'unsupported';
}

/** The VAPID key as pushManager.subscribe takes it. */
export function keyBytes(base64url: string): Uint8Array<ArrayBuffer> {
	const pad = '='.repeat((4 - (base64url.length % 4)) % 4);
	const raw = atob((base64url + pad).replace(/-/g, '+').replace(/_/g, '/'));
	const out = new Uint8Array(new ArrayBuffer(raw.length));
	for (let i = 0; i < raw.length; i++) out[i] = raw.charCodeAt(i);
	return out;
}

/** A short name for this browser and system, for the list of browsers. */
export function browserLabel(ua: string): string {
	const browser = /Edg(A|iOS)?\//.test(ua)
		? 'Edge'
		: /(Firefox|FxiOS)\//.test(ua)
			? 'Firefox'
			: /(Chrome|CriOS)\//.test(ua)
				? 'Chrome'
				: /Safari\//.test(ua)
					? 'Safari'
					: 'Browser';
	const system = /iPhone|iPad/.test(ua)
		? 'iOS'
		: /Android/.test(ua)
			? 'Android'
			: /Mac OS X/.test(ua)
				? 'macOS'
				: /Windows/.test(ua)
					? 'Windows'
					: /Linux/.test(ua)
						? 'Linux'
						: '';
	return system ? `${browser}, ${system}` : browser;
}

/** What subscribing needs from the browser and the server. */
export interface PushDeps {
	permission(): NotificationPermission;
	requestPermission(): Promise<NotificationPermission>;
	/** The service worker's current subscription, null without one */
	current(): Promise<PushSubscription | null>;
	subscribe(key: Uint8Array<ArrayBuffer>): Promise<PushSubscription>;
	save(input: PushSubscriptionInput): Promise<{ id: string }>;
	label: string;
}

export type EnableResult =
	{ ok: true; id: string } | { ok: false; reason: 'denied' | 'dismissed' | 'push_off' | 'failed' };

/**
 * Switches push on for this browser: asks for permission when it was not
 * given, subscribes with the server's key (a subscription made with
 * another key is replaced), and saves the subscription on the server.
 */
export async function enablePush(deps: PushDeps, publicKey: string): Promise<EnableResult> {
	if (!publicKey) return { ok: false, reason: 'push_off' };
	let perm = deps.permission();
	if (perm === 'denied') return { ok: false, reason: 'denied' };
	if (perm === 'default') perm = await deps.requestPermission();
	if (perm === 'denied') return { ok: false, reason: 'denied' };
	if (perm !== 'granted') return { ok: false, reason: 'dismissed' };
	try {
		const key = keyBytes(publicKey);
		let sub = await deps.current();
		if (sub && !sameKey(sub, key)) {
			await sub.unsubscribe();
			sub = null;
		}
		sub ??= await deps.subscribe(key);
		const json = sub.toJSON();
		if (!json.endpoint || !json.keys?.p256dh || !json.keys?.auth) return { ok: false, reason: 'failed' };
		const saved = await deps.save({
			endpoint: json.endpoint,
			expirationTime: json.expirationTime ?? null,
			keys: { p256dh: json.keys.p256dh, auth: json.keys.auth },
			label: deps.label
		});
		return { ok: true, id: saved.id };
	} catch {
		return { ok: false, reason: 'failed' };
	}
}

function sameKey(sub: PushSubscription, key: Uint8Array): boolean {
	const k = sub.options?.applicationServerKey;
	if (!k) return true;
	const a = new Uint8Array(k);
	return a.length === key.length && a.every((b, i) => b === key[i]);
}

/**
 * Ends this browser's push subscription at sign-out, so a shared computer
 * shows the next person none of the calls of the one who left (#464). The
 * server drops the subscription with the session anyway; this also tells
 * the push service. Nothing here may stop the sign-out, so every failure
 * is ignored.
 */
export async function forgetPush(current: () => Promise<PushSubscription | null>): Promise<boolean> {
	try {
		const sub = await current();
		return sub ? await sub.unsubscribe() : false;
	} catch {
		return false;
	}
}

/** The service worker's push subscription, null without one or without push */
export async function browserPushSubscription(): Promise<PushSubscription | null> {
	if (typeof navigator === 'undefined' || !('serviceWorker' in navigator)) return null;
	try {
		const reg = await navigator.serviceWorker.getRegistration();
		return (await reg?.pushManager?.getSubscription()) ?? null;
	} catch {
		return null;
	}
}
