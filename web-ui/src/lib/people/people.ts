/**
 * Pure helpers of the people pages (Users, Departments, Roles, API tokens,
 * Audit log, Your account): no DOM, no requests, unit tested.
 */

import type { CatalogPermission, CatalogSection, Role } from '#lib/api/roles.ts';
import { joinParts } from '#lib/i18n/parts.ts';
import type { Token } from '#lib/api/tokens.ts';
import type { User } from '#lib/api/users.ts';
import { BUILT_IN_ROLES, DEPARTMENT_ROLES, NO_SECTION, roleKey } from './labels.ts';

type Translate = (key: string, params?: Record<string, string | number>) => string;

/** A role's name: the server's name from the role list, a built-in role's own words, else its key */
export function roleName(key: string, roles: readonly Role[], t: Translate): string {
	if (!key) return '';
	const found = roles.find((r) => r.key === key);
	if (found?.name) return found.name;
	const builtIn = roleKey(key);
	return builtIn ? t(builtIn) : key;
}

const RANK: Readonly<Record<string, number>> = {
	owner: 100,
	system_admin: 90,
	manager: 40,
	group_admin: 30,
	receptionist: 20,
	user: 10
};

/** A role's rank: from the role list, else the built-in rank, else 0 */
export function rankOf(key: string, roles: readonly Role[]): number {
	return roles.find((r) => r.key === key)?.rank ?? RANK[key] ?? 0;
}

/**
 * The department roles to offer when adding an account or a member: every
 * department role (built-in and custom) below the person's own rank; the
 * owner may give every one. The server decides per department; this only
 * leaves out what it would refuse anyway.
 */
export function assignableRoles(
	roles: readonly Role[],
	me: { role: string; isOwner: boolean }
): { key: string; rank: number }[] {
	const list: { key: string; rank: number }[] = roles.length
		? roles.filter((r) => r.scope === 'department').map((r) => ({ key: r.key, rank: r.rank }))
		: DEPARTMENT_ROLES.map((key) => ({ key, rank: RANK[key] ?? 0 }));
	const mine = rankOf(me.role, roles);
	return list
		.filter((r) => me.isOwner || r.rank < mine)
		.sort((a, b) => b.rank - a.rank || a.key.localeCompare(b.key));
}

/** The system roles to offer: only the owner gives them (docs/accounts.md) */
export function systemRoleChoices(roles: readonly Role[]): string[] {
	const custom = roles.filter((r) => r.scope === 'system' && r.custom).map((r) => r.key);
	return ['', 'owner', 'system_admin', ...custom];
}

/** Built-in roles first in their order, then custom roles by name */
export function sortRoles(roles: readonly Role[]): Role[] {
	const order = (r: Role) => {
		const i = (BUILT_IN_ROLES as readonly string[]).indexOf(r.key);
		return i === -1 ? BUILT_IN_ROLES.length : i;
	};
	return [...roles].sort((a, b) => order(a) - order(b) || b.rank - a.rank || a.name.localeCompare(b.name));
}

export interface PermissionGroup {
	/** The panel section, '' for permissions of none */
	section: string;
	permissions: CatalogPermission[];
}

/**
 * The catalog's permissions grouped by panel section, in the console's
 * order of the sections, the ones of no section last. `only` limits them
 * (to a role's ceiling, to what the person holds).
 */
export function groupPermissions(
	catalog: { permissions: readonly CatalogPermission[]; sections: readonly CatalogSection[] },
	only?: readonly string[]
): PermissionGroup[] {
	const allowed = only ? new Set(only) : null;
	const order = [...catalog.sections.map((s) => s.key), NO_SECTION];
	const bySection = new Map<string, CatalogPermission[]>();
	for (const p of catalog.permissions) {
		if (allowed && !allowed.has(p.name)) continue;
		const key = order.includes(p.section) ? p.section : NO_SECTION;
		const list = bySection.get(key) ?? [];
		list.push(p);
		bySection.set(key, list);
	}
	return order.flatMap((section) => {
		const permissions = bySection.get(section);
		return permissions?.length ? [{ section, permissions }] : [];
	});
}

/** What changed between two permission lists, for the save line and the audit */
export function permissionDiff(
	before: readonly string[],
	after: readonly string[]
): { added: string[]; removed: string[] } {
	const a = new Set(before);
	const b = new Set(after);
	return { added: [...b].filter((p) => !a.has(p)).sort(), removed: [...a].filter((p) => !b.has(p)).sort() };
}

/** The account's status for the lists: a word and its tone */
export function accountStatus(u: Pick<User, 'status'>): { tone: 'good' | 'warning'; key: string } {
	return u.status === 'disabled'
		? { tone: 'warning', key: 'users.status_disabled' }
		: { tone: 'good', key: 'users.status_active' };
}

/** The account's department roles in one line: "Sales (Manager), Support (User)" */
export function membershipLine(u: Pick<User, 'memberships'>): string {
	return joinParts(u.memberships.map((m) => `${m.department_name} (${m.role_label})`));
}

export type TokenState = 'active' | 'expired' | 'revoked';

/** Whether a token still works at `now` (ms) */
export function tokenState(tok: Pick<Token, 'revoked_at' | 'expires_at'>, now: number): TokenState {
	if (tok.revoked_at) return 'revoked';
	if (tok.expires_at && Date.parse(tok.expires_at) <= now) return 'expired';
	return 'active';
}

/** The expiry choices of a new token, in days; 0 is no end */
export const TOKEN_EXPIRY_DAYS = [7, 30, 90, 365, 0] as const;

/** The expiry time to send for a choice of days, from `now` (ms) */
export function tokenExpiry(days: number, now: number): string | null {
	return days > 0 ? new Date(now + days * 86_400_000).toISOString() : null;
}

/** The users list's view in the address: ?q= ?status= ?department= ?page= */
export interface UserListView {
	q: string;
	status: '' | 'active' | 'disabled';
	department: string;
	page: number;
}

export function userViewFromParams(p: Pick<URLSearchParams, 'get'>): UserListView {
	const status = p.get('status');
	const page = Number(p.get('page'));
	return {
		q: (p.get('q') ?? '').trim(),
		status: status === 'active' || status === 'disabled' ? status : '',
		department: /^\d+$/.test(p.get('department') ?? '') ? (p.get('department') ?? '') : '',
		page: Number.isInteger(page) && page > 1 ? page : 1
	};
}

export function userViewSearch(view: UserListView): string {
	const p = new URLSearchParams();
	if (view.q) p.set('q', view.q);
	if (view.status) p.set('status', view.status);
	if (view.department) p.set('department', view.department);
	if (view.page > 1) p.set('page', String(view.page));
	const s = p.toString();
	return s ? `?${s}` : '';
}

/** The audit log's view in the address: ?area= ?actor= ?target_type= ?target_id= ?from= ?to= ?page= */
export interface AuditView {
	area: string;
	actor: string;
	targetType: string;
	targetId: string;
	/** YYYY-MM-DD, days in the reader's time zone */
	from: string;
	to: string;
	page: number;
}

const DAY = /^\d{4}-\d{2}-\d{2}$/;

export function auditViewFromParams(p: Pick<URLSearchParams, 'get'>): AuditView {
	const page = Number(p.get('page'));
	const day = (name: string) => (DAY.test(p.get(name) ?? '') ? (p.get(name) ?? '') : '');
	return {
		area: /^[a-z_]+$/.test(p.get('area') ?? '') ? (p.get('area') ?? '') : '',
		actor: /^\d+$/.test(p.get('actor') ?? '') ? (p.get('actor') ?? '') : '',
		targetType: /^[a-z_]+$/.test(p.get('target_type') ?? '') ? (p.get('target_type') ?? '') : '',
		targetId: (p.get('target_id') ?? '').slice(0, 100),
		from: day('from'),
		to: day('to'),
		page: Number.isInteger(page) && page > 1 ? page : 1
	};
}

export function auditViewSearch(view: AuditView): string {
	const p = new URLSearchParams();
	if (view.area) p.set('area', view.area);
	if (view.actor) p.set('actor', view.actor);
	if (view.targetType) p.set('target_type', view.targetType);
	if (view.targetId) p.set('target_id', view.targetId);
	if (view.from) p.set('from', view.from);
	if (view.to) p.set('to', view.to);
	if (view.page > 1) p.set('page', String(view.page));
	const s = p.toString();
	return s ? `?${s}` : '';
}

/** An audit action's area: "account.created" → "account" */
export function auditArea(action: string): string {
	const i = action.indexOf('.');
	return i === -1 ? action : action.slice(0, i);
}

/** An audit entry's details as label and text rows, nested values as JSON */
export function detailRows(details: Record<string, unknown>): { name: string; value: string }[] {
	return Object.keys(details)
		.sort()
		.map((name) => {
			const v = details[name];
			const value =
				v === null || v === undefined
					? ''
					: typeof v === 'string'
						? v
						: typeof v === 'number' || typeof v === 'boolean'
							? String(v)
							: JSON.stringify(v);
			return { name, value };
		});
}

/**
 * Whether a number range is whole: both ends or neither, digits, both of
 * the same length, start not after end (the server's rule)
 */
export function rangeProblem(start: string, end: string): 'both' | 'digits' | 'length' | 'order' | null {
	const s = start.trim();
	const e = end.trim();
	if (!s && !e) return null;
	if (!s || !e) return 'both';
	if (!/^\d+$/.test(s) || !/^\d+$/.test(e)) return 'digits';
	if (s.length !== e.length) return 'length';
	if (s > e) return 'order';
	return null;
}

/**
 * The members of `next` whose value differs from `before`, for a PATCH
 * that sends only what the person changed (a company admin may not send
 * the range or the published flag at all in multi-company mode, P22)
 */
export function changedOnly<T extends Record<string, unknown>>(before: Partial<T>, next: T): Partial<T> {
	const out: Partial<T> = {};
	for (const key of Object.keys(next) as (keyof T)[]) {
		if (before[key] !== next[key]) out[key] = next[key];
	}
	return out;
}

/** Seconds as whole minutes for a field, and back */
export const toMinutes = (seconds: number): number => Math.round(seconds / 60);
export const fromMinutes = (minutes: number): number => Math.round(minutes * 60);

/** A session's browser and system in a few words, from its user agent: "Firefox, Linux" */
export function deviceOf(userAgent: string): { browser: string; system: string } {
	const ua = userAgent;
	const browser = /Edg(A|iOS)?\//.test(ua)
		? 'Edge'
		: /OPR\//.test(ua)
			? 'Opera'
			: /(Firefox|FxiOS)\//.test(ua)
				? 'Firefox'
				: /(Chrome|CriOS)\//.test(ua)
					? 'Chrome'
					: /Safari\//.test(ua)
						? 'Safari'
						: /^curl\//.test(ua)
							? 'curl'
							: '';
	const system = /Android/.test(ua)
		? 'Android'
		: /iPhone|iPad|iPod/.test(ua)
			? 'iOS'
			: /Windows/.test(ua)
				? 'Windows'
				: /Mac OS X|Macintosh/.test(ua)
					? 'macOS'
					: /CrOS/.test(ua)
						? 'ChromeOS'
						: /Linux/.test(ua)
							? 'Linux'
							: '';
	return { browser, system };
}

/**
 * A custom role's key from its name: "Night shift lead" → "night_shift_lead".
 * The server takes ^[a-z][a-z0-9_]{1,39}$ (auth.ValidCustomKey): a name that
 * starts with a digit gets "role_" before it ("1st line" → "role_1st_line"),
 * and a name without Latin letters, such as one in Arabic or Chinese, gets
 * "role_" and a short code of the name, the same each time (#149). Only an
 * empty name has no key.
 */
export function roleKeyOf(name: string): string {
	const trimmed = name.trim();
	if (!trimmed) return '';
	const latin = trimmed
		.toLowerCase()
		.normalize('NFKD')
		.replace(/[\u0300-\u036f]/g, '')
		.replace(/[^a-z0-9\s_]/g, '')
		.trim()
		.replace(/\s+/g, '_')
		.replace(/^_+|_+$/g, '');
	if (/^[a-z][a-z0-9_]{1,39}$/.test(latin)) return latin;
	if (latin) return `role_${latin}`.slice(0, 40);
	// FNV-1a over the name's code points: a short code that stays the same for the same name
	let h = 0x811c9dc5;
	for (const ch of trimmed) {
		h ^= ch.codePointAt(0) ?? 0;
		h = Math.imul(h, 0x01000193) >>> 0;
	}
	return `role_${h.toString(36)}`;
}

/** The permissions after an Undo: each changed one back to what it was */
export function undoPermissions(
	current: readonly string[],
	changes: readonly { field: string; fromValue: unknown }[]
): string[] {
	const back = new Set(current);
	for (const c of changes) {
		if (c.fromValue) back.add(c.field);
		else back.delete(c.field);
	}
	return [...back].sort();
}

/**
 * A form after the record was loaded again (a live resync): the fresh
 * values, with each field the person edited since the last load (`mine`
 * differs from `was`) kept as they typed it, so nothing unsaved is lost.
 */
export function keepEdits<T extends object>(fresh: T, mine: T, was: T): T {
	const out = { ...fresh };
	for (const key of Object.keys(fresh) as (keyof T)[]) {
		if (JSON.stringify(mine[key]) !== JSON.stringify(was[key])) out[key] = mine[key];
	}
	return out;
}
