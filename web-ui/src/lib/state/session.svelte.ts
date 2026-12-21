/**
 * Who is signed in and what they may do.
 *
 * The server checks every request; `can()` only decides what the UI hides,
 * so an action that would fail with 403 is not offered. Never use it to
 * show something the server would refuse to send anyway.
 */

import * as v from 'valibot';
import { DEFAULT_POLICY } from '#lib/account/password-rules.ts';
import { fromWire } from '#lib/api/accessibility.ts';
import { Bootstrap, saveLanguage, type NavArea, type PanelAccess } from '#lib/api/console.ts';
import type { PasswordPolicy } from '#lib/api/password-policy.ts';
import { wrapped } from '#lib/api/client.ts';
import { ApiError, clientMessages, setCsrfToken, setViewingAs } from '#lib/api/client.ts';
import { setStrings, savedLanguage, switchLanguage } from '#lib/i18n/i18n.svelte.ts';
import { setFormatPrefs } from '#lib/i18n/prefs.svelte.ts';
import { applyAccountA11y, leaveAccountA11y } from '#lib/shell/a11y.svelte.ts';
import { resetHomeBadge } from './home-badge.svelte.ts';
import { PREF, writePref } from '#lib/util/storage.ts';

export type User = Bootstrap['user'];

class Session {
	user = $state.raw<User | null>(null);
	permissions = $state.raw<readonly string[]>([]);
	/** Where the permissions hold (the bootstrap's grants) */
	grants = $state.raw<Bootstrap['grants']>({ everywhere: [], departments: [] });
	/** Panel access policy; null without one (the role alone decides) */
	access = $state.raw<PanelAccess | null>(null);
	/** The page being shown, without the base: the console layout keeps it current */
	path = $state('');
	/** The owner holds every permission */
	isOwner = $state(false);
	nav = $state.raw<NavArea[]>([]);
	appName = $state('NeoPBX');
	serverName = $state('');
	mailReady = $state(false);
	passwordPolicy = $state.raw<PasswordPolicy>(DEFAULT_POLICY);
	appVersion = $state('');
	/** The server's time zone (IANA name), for times the server schedules */
	serverTimeZone = $state('UTC');
	/** null while loading; an error when the console could not start */
	ready = $state(false);
	error = $state<string | null>(null);
	raw = $state.raw<Bootstrap | null>(null);
	/** An admin views the console as this account (Sign in as): read-only, null otherwise */
	impersonation = $state.raw<Bootstrap['impersonation']>(null);
}

export const session = new Session();

const RANK = { none: 0, read: 1, write: 2 } as const;

/** The panel access section a page belongs to: the longest matching rule, as the server's findRule */
function sectionAt(path: string): string | null {
	let best: { length: number; section: string } | null = null;
	for (const rule of session.access?.pages ?? []) {
		const at = rule.path ?? rule.prefix ?? '';
		const hit = rule.path !== undefined ? path === rule.path : path === at || path.startsWith(at + '/');
		if (hit && (!best || at.length > best.length)) best = { length: at.length, section: rule.section };
	}
	return best?.section ?? null;
}

/** The panel access section of the page shown and the account's level there, when the policy has one */
function sectionHere() {
	const access = session.access;
	const section = access ? sectionAt(session.path) : null;
	if (!access || !section) return null;
	const level = access.sections[section];
	if (!level) return null;
	return { level, entry: access.catalog.find((e) => e.key === section) };
}

/**
 * Whether the signed-in person may do something here, as HasPermission on
 * the server decides it: the role must hold the permission, and on a page
 * of a panel access section the section's level can take it away. The
 * section's read permission needs read and its write permission write;
 * the read permission is looked at first, so where both are the same one
 * it needs read. Controls that write ask canWrite.
 */
export function can(permission: string): boolean {
	if (session.isOwner) return true;
	if (!session.permissions.includes(permission)) return false;
	const here = sectionHere();
	if (here?.entry?.read === permission) return RANK[here.level] >= RANK.read;
	if (here?.entry?.write === permission) return RANK[here.level] >= RANK.write;
	const own = sectionOf(permission);
	if (own?.entry.read === permission) return RANK[own.level] >= RANK.read;
	if (own?.entry.write === permission) return RANK[own.level] >= RANK.write;
	return true;
}

/**
 * The panel access section whose read or write permission this is, with the
 * account's level there: the server caps a permission by its own section
 * wherever it is used, so a page that shows parts of several sections (a
 * Settings section) asks each part's permission this way.
 */
function sectionOf(permission: string) {
	const access = session.access;
	if (!access) return null;
	const entry =
		access.catalog.find((e) => e.read === permission) ?? access.catalog.find((e) => e.write === permission);
	const level = entry ? access.sections[entry.key] : undefined;
	return entry && level ? { entry, level } : null;
}

/** The account's panel access level for one section, or null without a policy */
export function panelLevel(section: string): 'none' | 'read' | 'write' | null {
	if (session.isOwner) return 'write';
	if (!session.access) return null;
	return session.access.sections[section] ?? null;
}

/**
 * Whether the signed-in person may view/use a permission in a named panel
 * section (for unified pages that combine multiple panel sections, such as
 * Settings). Without a panel section, falls back to the permission's catalog
 * section if present.
 */
export function canPanel(permission: string, panelSection?: string): boolean {
	if (session.isOwner) return true;
	if (!session.permissions.includes(permission)) return false;
	const access = session.access;
	if (!access) return true;
	const entry = panelSection
		? access.catalog.find((e) => e.key === panelSection)
		: access.catalog.find((e) => e.read === permission || e.write === permission);
	const key = panelSection ?? entry?.key;
	if (!key) return true;
	const level = access.sections[key];
	if (!level) return true;
	if (entry?.read === permission) return RANK[level] >= RANK.read;
	if (entry?.write === permission) return RANK[level] >= RANK.write;
	return RANK[level] >= RANK.read;
}

/**
 * Whether the signed-in person may write with a permission in a named panel
 * section (requires level 'write' when panel access caps that section, and
 * refuses impersonation).
 */
export function canWritePanel(permission: string, panelSection?: string): boolean {
	if (session.impersonation) return false;
	if (!canPanel(permission, panelSection)) return false;
	if (session.isOwner) return true;
	const access = session.access;
	if (!access) return true;
	const entry = panelSection
		? access.catalog.find((e) => e.key === panelSection)
		: access.catalog.find((e) => e.read === permission || e.write === permission);
	const key = panelSection ?? entry?.key;
	if (!key) return true;
	const level = access.sections[key];
	return !level || level === 'write';
}

/**
 * Whether the person may write with this permission here: can(), and on a
 * page of a panel access section whose read or write permission it is,
 * the level write there, as the server's guard asks for every write.
 */
export function canWrite(permission: string): boolean {
	if (session.impersonation) return false;
	if (!can(permission)) return false;
	if (session.isOwner) return true;
	const here = sectionHere();
	if (here?.entry?.read === permission || here?.entry?.write === permission) return here.level === 'write';
	const own = sectionOf(permission);
	if (own) return own.level === 'write';
	return true;
}

/** The page's panel access section, when it has one, is at write: the guard lets its writes through */
export function sectionWritable(): boolean {
	if (session.impersonation) return false;
	if (session.isOwner) return true;
	const here = sectionHere();
	return !here || here.level === 'write';
}

/** The server's panel access guard refuses this page (its section is not readable) */
export function sectionDenied(path: string): boolean {
	const access = session.access;
	const section = access ? sectionAt(path) : null;
	if (!access || !section) return false;
	const level = access.sections[section];
	return !level || level === 'none';
}

/**
 * Whether the person may write with this permission in every department,
 * as the server asks for settings of the whole server: canWrite() and a
 * permission from a system role.
 */
export function canWriteEverywhere(permission: string): boolean {
	return canWrite(permission) && (session.isOwner || session.grants.everywhere.includes(permission));
}

/**
 * Whether the permission holds in the department: everywhere, or in that
 * department of a membership.
 */
export function holdsIn(permission: string, departmentId: string): boolean {
	if (session.isOwner || session.grants.everywhere.includes(permission)) return true;
	return session.grants.departments.some((d) => d.id === departmentId && d.permissions.includes(permission));
}

/** The departments of the person's memberships where the permission holds */
export function departmentsWith(permission: string): { id: string; name: string }[] {
	return session.grants.departments
		.filter((d) => d.permissions.includes(permission))
		.map((d) => ({ id: d.id, name: d.name }));
}

export function canAny(...permissions: string[]): boolean {
	return permissions.some(can);
}

/** Apply a bootstrap response (also used by tests). */
export function applyBootstrap(boot: Bootstrap): void {
	const prevUser = session.user?.id ?? null;
	const prevImp = session.impersonation?.admin_username ?? null;
	const nextImp = boot.impersonation?.admin_username ?? null;
	if (prevUser !== boot.user.id || prevImp !== nextImp) {
		resetHomeBadge();
	}
	session.raw = boot;
	session.user = boot.user;
	session.permissions = boot.permissions;
	session.grants = boot.grants;
	session.access = boot.access;
	session.isOwner = boot.is_owner;
	session.nav = boot.nav;
	session.appName = boot.branding.app_name;
	session.serverName = boot.server_name;
	session.mailReady = boot.mail_ready;
	session.passwordPolicy = boot.password_policy ?? DEFAULT_POLICY;
	session.appVersion = boot.app_version;
	session.serverTimeZone = boot.server_time_zone;
	setFormatPrefs({
		formats: boot.user.formats,
		clock: boot.user.clock,
		timeZone: boot.user.time_zone,
		serverTimeZone: boot.server_time_zone,
		serverFormats: boot.default_formats,
		serverClock: boot.default_clock,
		offered: boot.formats_locales
	});
	session.impersonation = boot.impersonation;
	setViewingAs(!!session.impersonation);
	setCsrfToken(boot.csrf_token);
	// The account's accessibility settings win over the browser's copy
	applyAccountA11y(fromWire(boot.user.accessibility));
}

interface BootWindow {
	__NEOPBX_BOOT__?: {
		lang: string;
		dir: 'ltr' | 'rtl';
		strings_url: string;
		strings?: Promise<Response>;
		session?: Promise<Response>;
	};
}

async function json(
	res: Promise<Response> | undefined,
	url: string
): Promise<{ status: number; body: unknown; retryAfter: number }> {
	const r = await (res ??
		fetch(url, { credentials: 'same-origin', headers: { Accept: 'application/json' } }));
	let body: unknown;
	try {
		body = await r.json();
	} catch {
		body = null;
	}
	return { status: r.status, body, retryAfter: Number(r.headers.get('Retry-After')) || 0 };
}

/** The start was refused for the server's rate limit: the seconds to wait, from Retry-After */
export function startRefusedFor(err: unknown): number | null {
	if (!(err instanceof ApiError) || err.status !== 429) return null;
	const wait = (err.data as { retry_after?: unknown } | undefined)?.retry_after;
	return typeof wait === 'number' && wait > 0 ? Math.min(Math.ceil(wait), 600) : 30;
}

/**
 * The start got no answer: the network failed, or a proxy in front said the
 * server is down (502, 503, 504). The seconds to the next try, growing
 * with each failed try (5, 10, 20, 40, then every 60), or null for any
 * other failure (#974).
 */
export function startUnreachableFor(err: unknown, tries: number): number | null {
	const down =
		err instanceof TypeError || (err instanceof ApiError && [0, 502, 503, 504].includes(err.status));
	return down ? Math.min(5 * 2 ** Math.max(0, tries), 60) : null;
}

/** The refusal counted the requests of a network address, which other people may share (#893) */
export function startRefusedByAddress(err: unknown): boolean {
	return (
		err instanceof ApiError &&
		err.status === 429 &&
		(err.data as { limited_by?: unknown } | undefined)?.limited_by === 'address'
	);
}

/**
 * Start the console: use the requests /console-boot.js already started (or
 * start them), load strings and session in parallel, apply both. The
 * strings answer is the bare map of the language's strings, without the
 * envelope (API-NEEDS.md).
 * Throws ApiError(401) when nobody is signed in.
 */
export async function startSession(): Promise<void> {
	const boot = (window as unknown as BootWindow).__NEOPBX_BOOT__;
	const fallbackLang = document.documentElement.lang || 'en';
	// A response body can be read once: take the early requests, so a second
	// start (Try again) asks the server again
	const early = { strings: boot?.strings, session: boot?.session };
	if (boot) {
		boot.strings = undefined;
		boot.session = undefined;
	}
	const [strings, sess] = await Promise.all([
		json(early.strings, boot?.strings_url ?? `/api/console/strings/${fallbackLang}`),
		json(early.session, '/api/console/bootstrap')
	]);
	if (sess.status === 401) {
		// A session ended elsewhere says why (session_signed_out, ...): the
		// sign-in page tells the person, whichever request noticed first
		const code = (sess.body as { code?: unknown } | null)?.code;
		throw new ApiError('Signed out', 401, {
			code: typeof code === 'string' && /^session_[a-z_]{1,40}$/.test(code) ? code : 'session_required'
		});
	}
	// The rate limit refused the start (or its strings): say so and how long to wait (#802)
	const limited = [sess, strings].find((r) => r.status === 429);
	if (limited) {
		const by = (limited.body as { limited_by?: unknown } | null)?.limited_by;
		throw new ApiError('HTTP 429', 429, {
			code: 'rate_limited',
			data: { retry_after: limited.retryAfter, limited_by: by === 'address' ? 'address' : 'person' }
		});
	}
	if (sess.status !== 200) throw new ApiError(`HTTP ${sess.status}`, sess.status);
	const parsed = v.safeParse(wrapped(Bootstrap), sess.body);
	if (!parsed.success) throw new ApiError(clientMessages.invalid, 200, { code: 'invalid_response' });
	const b = parsed.output;
	setStrings(
		b.lang.code,
		b.lang.dir,
		(strings.status === 200 ? (strings.body ?? {}) : {}) as Parameters<typeof setStrings>[2],
		b.lang.available
	);
	applyBootstrap(b);
	session.ready = true;
	restoreLanguage(b);
}

/**
 * A language picked in this browser (before signing in, or on another
 * account) comes back when neither the account nor a cookie has one; it is
 * then saved on the account. Otherwise the browser remembers the current one.
 */
function restoreLanguage(b: Bootstrap): void {
	const saved = savedLanguage();
	const cookie = document.cookie.split(';').some((c) => c.trim().startsWith('neopbx_lang='));
	const known = b.lang.available.some((l) => l.code === saved);
	if (saved && saved !== b.lang.code && known && !cookie && !b.user.preferred_language) {
		void switchLanguage(saved, saveLanguage).catch(() => {});
	} else {
		writePref(PREF.lang, b.lang.code);
	}
}

/** Forget everything about the signed-in person (after sign-out) */
export function clearSession(): void {
	resetHomeBadge();
	session.user = null;
	session.permissions = [];
	session.grants = { everywhere: [], departments: [] };
	session.access = null;
	session.path = '';
	session.isOwner = false;
	session.nav = [];
	session.serverName = '';
	session.mailReady = false;
	session.raw = null;
	session.impersonation = null;
	setViewingAs(false);
	session.ready = false;
	setCsrfToken('');
	leaveAccountA11y();
}
