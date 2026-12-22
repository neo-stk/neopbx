/**
 * The logic of the call rule pages without a DOM: moving a rule in the
 * order, the words for a dry run's decision and for a skipped trunk, the
 * names of destination kinds, a rule's conditions in one line, caller
 * patterns. Whether emergency calls have a way out the server says
 * (GET /api/emergency, gap). Unit tested in tests/unit/callrules.
 */

import type { Bridge } from '#lib/api/bridges.ts';
import type { OutboundRule } from '#lib/api/callrules.ts';
import type { DID, DestinationOption, Trunk } from '#lib/api/trunks.ts';
import { formatNumber } from '#lib/i18n/format.ts';
import { t } from '#lib/i18n/i18n.svelte.ts';
import { ltr } from '#lib/i18n/phone.ts';
import type { Tone } from '#lib/util/display.ts';

/** The list with the item at from moved to to; the same list when either is outside it */
export function moved<T>(list: readonly T[], from: number, to: number): T[] {
	const out = [...list];
	if (from === to || from < 0 || to < 0 || from >= out.length || to >= out.length) return out;
	out.splice(to, 0, ...out.splice(from, 1));
	return out;
}

/**
 * Whether moving the item at `from` to `to` changes the place of only items
 * the person may change. The server refuses an order that moves anything
 * else (PUT /api/outbound-rules/order), so the page offers only these moves.
 */
export function movesOnlyOwn<T>(
	list: readonly T[],
	from: number,
	to: number,
	changeable: (item: T) => boolean
): boolean {
	if (from === to || from < 0 || to < 0 || from >= list.length || to >= list.length) return false;
	for (let i = Math.min(from, to); i <= Math.max(from, to); i++) {
		const item = list[i];
		if (item === undefined || !changeable(item)) return false;
	}
	return true;
}

/** The words of a dry run's decision, by kind, and the tone it is shown in */
export const DECISION: Readonly<Record<string, { key: string; tone: Tone }>> = {
	internal: { key: 'callrules.decision_internal', tone: 'good' },
	outbound: { key: 'callrules.decision_outbound', tone: 'good' },
	emergency: { key: 'callrules.decision_emergency', tone: 'good' },
	blocked: { key: 'callrules.decision_blocked', tone: 'danger' },
	refused: { key: 'callrules.decision_refused', tone: 'danger' },
	barred: { key: 'callrules.decision_barred', tone: 'danger' },
	no_route: { key: 'callrules.decision_no_route', tone: 'warning' },
	cannot_hide: { key: 'callrules.decision_cannot_hide', tone: 'warning' },
	unknown_number: { key: 'callrules.decision_unknown', tone: 'warning' }
};

export function decision(kind: string): { key: string; tone: Tone } {
	return DECISION[kind] ?? { key: 'callrules.decision_unknown', tone: 'warning' };
}

/** Why a trunk of a rule is not tried */
export const SKIPPED: Readonly<Record<string, string>> = {
	disabled: 'callrules.skipped_disabled',
	outbound_off: 'callrules.skipped_outbound_off',
	not_assigned: 'callrules.skipped_not_assigned',
	cannot_hide: 'callrules.skipped_cannot_hide',
	help_line: 'callrules.skipped_help_line',
	unknown_trunk: 'callrules.skipped_unknown'
};

export function skippedKey(reason: string): string {
	return SKIPPED[reason] ?? 'callrules.skipped_unknown';
}

/**
 * The names of the destination kinds the console knows. A kind a later
 * feature adds shows its own word until it gets a name here.
 */
export const KIND_KEY: Readonly<Record<string, string>> = {
	extension: 'callrules.kind_extension',
	ring_group: 'callrules.kind_ring_group',
	paging_group: 'callrules.kind_paging_group',
	queue: 'callrules.kind_queue',
	ivr_menu: 'callrules.kind_ivr_menu',
	call_flow: 'callrules.kind_call_flow',
	route_point: 'callrules.kind_route_point',
	conference_room: 'callrules.kind_conference_room',
	discord_channel: 'callrules.kind_discord_channel',
	fax: 'callrules.kind_fax',
	voicemail: 'incoming.kind_voicemail'
};

/** A destination in one line: its kind's name, number and name */
export function destinationParts(o: Pick<DestinationOption, 'kind' | 'number' | 'name'>): {
	kindKey: string | null;
	kind: string;
	number: string;
	name: string;
} {
	return { kindKey: KIND_KEY[o.kind] ?? null, kind: o.kind, number: o.number, name: o.name };
}

/** The conditions of an outbound rule as keys with their values, in the order they are checked */
export function ruleConditions(r: OutboundRule): { key: string; values: Record<string, string> }[] {
	const out: { key: string; values: Record<string, string> }[] = [];
	if (r.prefix) out.push({ key: 'callrules.cond_prefix', values: { prefix: r.prefix } });
	if (r.min_length && r.max_length)
		out.push({
			key: 'callrules.cond_length_between',
			values: { min: formatNumber(r.min_length), max: formatNumber(r.max_length) }
		});
	else if (r.min_length)
		out.push({ key: 'callrules.cond_length_min', values: { min: formatNumber(r.min_length) } });
	else if (r.max_length)
		out.push({ key: 'callrules.cond_length_max', values: { max: formatNumber(r.max_length) } });
	if (r.extensions) out.push({ key: 'callrules.cond_extensions', values: { extensions: r.extensions } });
	return out;
}

/** What an outbound rule does to the number, as keys with their values */
export function ruleChanges(r: OutboundRule): { key: string; values: Record<string, string> }[] {
	const out: { key: string; values: Record<string, string> }[] = [];
	if (r.strip_digits)
		out.push({ key: 'callrules.change_strip', values: { count: formatNumber(r.strip_digits) } });
	if (r.prepend) out.push({ key: 'callrules.change_prepend', values: { digits: r.prepend } });
	if (r.shows === 'main') out.push({ key: 'callrules.change_shows_main', values: {} });
	if (r.shows === 'number')
		out.push({ key: 'callrules.change_shows_number', values: { number: ltr(r.caller_id) } });
	return out;
}

/** A way out an outbound rule may name: a line, or a bridge as b and its id */
export interface Route {
	id: string;
	name: string;
	enabled: boolean;
}

/** The lines and bridges an outbound rule may name, the lines first */
export function ruleRoutes(
	trunks: readonly Pick<Trunk, 'id' | 'name' | 'enabled'>[],
	bridges: readonly Pick<Bridge, 'id' | 'name' | 'enabled'>[]
): Route[] {
	return [
		...trunks.map(({ id, name, enabled }) => ({ id, name, enabled })),
		...bridges.map((b) => ({
			id: `b${b.id}`,
			name: t('callrules.bridge_name', { name: b.name }),
			enabled: b.enabled
		}))
	];
}

/**
 * The numbers an outbound rule may show: the main number of each of its
 * lines and the numbers on them, for a department's rule without those of
 * other departments, in the lines' order and each once.
 */
export function shownNumbers(
	trunkIds: readonly string[],
	departmentId: string,
	trunks: readonly Pick<Trunk, 'id' | 'name' | 'main_number'>[],
	dids: readonly Pick<DID, 'number' | 'trunk_id' | 'department_id'>[]
): { number: string; line: string }[] {
	const out: { number: string; line: string }[] = [];
	for (const id of trunkIds) {
		const line = trunks.find((x) => x.id === id);
		if (!line) continue;
		const own = dids.filter((d) => d.trunk_id === id);
		const other = new Set(
			departmentId ? own.filter((d) => d.department_id !== departmentId).map((d) => d.number) : []
		);
		for (const number of [line.main_number, ...own.map((d) => d.number)])
			if (number && !other.has(number) && !out.some((x) => x.number === number))
				out.push({ number, line: line.name });
	}
	return out;
}

/**
 * The number as a phone's keypad would send it: the spaces, dashes,
 * dots, slashes and brackets people write numbers with go, since the
 * rules match the digits as dialled.
 */
export function asDialled(s: string): string {
	return s.replace(/[\s\-./()]/g, '');
}

/**
 * A caller pattern of an inbound rule or a block, as the server takes it:
 * anonymous, * (not for a block), or up to 15 digits with an optional +
 * and a * at the start, the end or both (contains).
 */
export function patternOk(p: string, allowAll = true): boolean {
	const s = p.trim();
	if (s === 'anonymous') return true;
	if (s === '*') return allowAll;
	return /^\*?\+?[0-9]{1,15}\*?$/.test(s);
}

/** An E.164 prefix of a refused range: + and 1 to 15 digits */
export function prefixOk(p: string): boolean {
	return /^\+[1-9]([0-9x]{0,13}[0-9])?$/i.test(p.trim());
}

/** Extension numbers and ranges an outbound rule names: 200-299,301 */
export function extensionsOk(s: string): boolean {
	return (
		s.trim() === '' || /^[0-9]{1,8}(-[0-9]{1,8})?(,[0-9]{1,8}(-[0-9]{1,8})?)*$/.test(s.replace(/\s/g, ''))
	);
}

/**
 * The ring time per line of emergency calls to save (PUT /api/emergency,
 * ring_seconds): the number in the field when the person changed it from
 * the one loaded, else undefined, so saving the line or the caller ID
 * never stores the environment's ring time as the server's own (#2264).
 */
export function changedRingSeconds(text: string, loaded: number | undefined): number | undefined {
	const trimmed = text.trim();
	if (!/^\d+$/.test(trimmed)) return undefined;
	const n = Number(trimmed);
	return n === loaded ? undefined : n;
}
