/**
 * Endpoints the shell calls: notifications, sign-out, the session check
 * and the records of the global search. The branding details come with the bootstrap. The shapes are
 * written down for the server in web-ui/API-NEEDS.md.
 */

import * as v from 'valibot';
import { SignedOut } from '#lib/api/identity.ts';
import { Ok, api, wrapped, TimeMsSet } from '#lib/api/client.ts';
import { parseDate } from '#lib/i18n/format.ts';
import type { Bootstrap } from '#lib/api/console.ts';

/* ── Notifications: GET /api/notifications, POST .../{id}/read, POST .../read-all ── */

export const Notification = v.object({
	id: v.string(),
	/** What happened, as a stable word ("voicemail", "missed_call"); the text says it for people */
	kind: v.string(),
	/** A Material Symbols name for the row */
	icon: v.string(),
	/** The first line, in the person's language */
	title: v.string(),
	/** More about it ('' for nothing more) */
	detail: v.string(),
	/** The console page the row opens, without the base */
	link: v.string(),
	read: v.boolean(),
	created_at: v.string()
});
export type Notification = v.InferOutput<typeof Notification>;

export const NotificationList = v.object({
	items: v.array(Notification),
	total: v.number(),
	limit: v.number(),
	offset: v.number(),
	/** Unread notifications of the person, all of them, not only the ones in items */
	unread: v.number()
});

export const NOTIFICATION_LIMIT = 10;

export async function listNotifications(
	signal?: AbortSignal
): Promise<{ items: Notification[]; unread: number }> {
	const out = await api(wrapped(NotificationList), '/api/notifications', {
		query: { limit: NOTIFICATION_LIMIT, offset: 0 },
		signal
	});
	return { items: out.items, unread: Math.max(0, out.unread) };
}

export function markNotificationRead(id: string): Promise<unknown> {
	// Sent as the person follows the notification's link, so it must survive leaving the page
	return api(Ok, `/api/notifications/${encodeURIComponent(id)}/read`, { method: 'POST', keepalive: true });
}

export function markAllNotificationsRead(): Promise<unknown> {
	return api(Ok, '/api/notifications/read-all', { method: 'POST' });
}

/* ── Session: POST /api/auth/logout, GET /api/auth/verify ── */

/** Ends the session; a session that came through a provider names where its sign-out continues. keepalive: the page goes meanwhile */
export function logout(keepalive = false): Promise<SignedOut> {
	return api(wrapped(SignedOut), '/api/auth/logout', { method: 'POST', keepalive });
}

/** A time the API sends as text or null, as milliseconds since 1970 (null: none) */
const TimeMsOrNull = v.pipe(
	v.nullable(v.string()),
	v.transform((s) => (s === null ? null : (parseDate(s)?.getTime() ?? null)))
);

export const SessionInfo = v.object({
	last_activity_at: TimeMsSet,
	idle_timeout_ms: v.number(),
	warn_before_ms: v.number(),
	/** 0: no fixed end */
	max_age_ms: v.number(),
	absolute_expires_at: TimeMsOrNull,
	server_now: TimeMsSet
});
export type SessionInfo = v.InferOutput<typeof SessionInfo>;

/** activity: the person is here (the session guard's ping), so the server's idle clock restarts */
export function verifySession(activity = false): Promise<SessionInfo> {
	return api(wrapped(SessionInfo), '/api/auth/verify', { activity });
}

/* ── Records for the global search: GET /api/search ── */

export const SearchRecordList = v.object({
	items: v.array(v.object({ title: v.string(), sub: v.string(), href: v.string(), icon: v.string() })),
	total: v.number(),
	limit: v.number(),
	offset: v.number()
});
export type SearchRecordList = v.InferOutput<typeof SearchRecordList>;

/** The records the person may see that match the words, best first */
export function searchRecords(q: string, limit: number, signal?: AbortSignal): Promise<SearchRecordList> {
	return api(wrapped(SearchRecordList), '/api/search', { query: { q, limit, offset: 0 }, signal });
}

/* ── The logo and footer: in the bootstrap ── */

/** The logo and footer from Settings › Appearance, as the sidebar draws them */
export interface BrandingExtras {
	/** An uploaded logo; '' draws the NeoPBX logo */
	logoUrl: string;
	/** The logo for dark backgrounds; '' uses logoUrl */
	logoDarkUrl: string;
	footerText: string;
}

export function brandingExtras(b: Bootstrap['branding']): BrandingExtras {
	return { logoUrl: b.logo_url, logoDarkUrl: b.logo_dark_url, footerText: b.footer_text };
}
