/**
 * The logic of the ring group and paging group pages without a DOM: the
 * order of members, which extensions a picker still offers, destinations,
 * the texts of strategies and senders, and what a sheet sends.
 */

import type { Destination, ExtensionChoice, GroupMember, Senders, Strategy } from '#lib/api/ringgroups.ts';
import { compareText } from '#lib/i18n/format.ts';

/** A member as the editors keep it: the extension's id with what the list shows */
export interface MemberItem {
	id: string;
	number: string;
	name: string;
}

export function fromGroupMembers(list: readonly GroupMember[]): MemberItem[] {
	return list.map((m) => ({ id: m.extension_id, number: m.number, name: m.name }));
}

export function fromExtension(x: ExtensionChoice): MemberItem {
	return { id: x.id, number: x.number, name: x.name };
}

/** The list with the item at `from` moved to `to` (both clamped); the same list when nothing moves */
export function moveItem<T>(list: readonly T[], from: number, to: number): T[] {
	if (from < 0 || from >= list.length) return [...list];
	const target = Math.max(0, Math.min(list.length - 1, to));
	if (target === from) return [...list];
	const out = [...list];
	out.splice(target, 0, ...out.splice(from, 1));
	return out;
}

/** The list with an extension added at the end, unless it is in it already */
export function addItem(list: readonly MemberItem[], item: MemberItem): MemberItem[] {
	return list.some((m) => m.id === item.id) ? [...list] : [...list, item];
}

export function removeItem(list: readonly MemberItem[], id: string): MemberItem[] {
	return list.filter((m) => m.id !== id);
}

/** The extensions a picker still offers: those not in the list, by number */
export function available(
	extensions: readonly ExtensionChoice[],
	list: readonly MemberItem[]
): ExtensionChoice[] {
	const taken = new Set(list.map((m) => m.id));
	return extensions
		.filter((x) => !taken.has(x.id))
		.sort((a, b) => a.number.length - b.number.length || compareText(a.number, b.number, { numeric: true }));
}

/** "201 Anna Weber": how pickers and lists name an extension or a group */
export function label(item: { number: string; name: string }): string {
	return `${item.number} ${item.name}`.trim();
}

/**
 * Where a dragged row lands: the number of other rows whose vertical
 * middle lies above the pointer. `mids` are the middles of every row in
 * order, `from` the dragged row's index.
 */
export function dropIndex(mids: readonly number[], from: number, y: number): number {
	let n = 0;
	mids.forEach((mid, i) => {
		if (i !== from && y > mid) n++;
	});
	return n;
}

/** Language keys of the strategies, their hints and the ring time's hint */
export const STRATEGY_KEY: Record<Strategy, string> = {
	ring_all: 'ring_groups.strategy_ring_all',
	hunt: 'ring_groups.strategy_hunt',
	prioritised_hunt: 'ring_groups.strategy_prioritised_hunt'
};
export const STRATEGY_HINT_KEY: Record<Strategy, string> = {
	ring_all: 'ring_groups.strategy_ring_all_hint',
	hunt: 'ring_groups.strategy_hunt_hint',
	prioritised_hunt: 'ring_groups.strategy_prioritised_hunt_hint'
};
export function ringSecondsHintKey(s: Strategy): string {
	return s === 'ring_all' ? 'ring_groups.ring_seconds_hint_all' : 'ring_groups.ring_seconds_hint_hunt';
}

export const SENDERS_KEY: Record<Senders, string> = {
	everyone: 'paging.senders_everyone',
	department: 'paging.senders_department',
	listed: 'paging.senders_listed'
};
export const SENDERS_HINT_KEY: Record<Senders, string> = {
	everyone: 'paging.senders_everyone_hint',
	department: 'paging.senders_department_hint',
	listed: 'paging.senders_listed_hint'
};

export const INTERCOM_SCOPE_KEY = {
	off: 'paging.intercom_scope_off',
	department: 'paging.intercom_scope_department',
	everyone: 'paging.intercom_scope_everyone'
} as const;

/** The kinds a no-answer destination may have, and "" for ending the call */
export const DESTINATION_KINDS = ['', 'extension', 'ring_group', 'voicemail'] as const;
export type DestinationKind = (typeof DESTINATION_KINDS)[number];
export const DESTINATION_KIND_KEY: Record<DestinationKind, string> = {
	'': 'destinations.none',
	extension: 'destinations.extension',
	ring_group: 'destinations.ring_group',
	voicemail: 'incoming.kind_voicemail'
};

/** What a destination picker holds: a kind ('' for none) and an id */
export interface DestinationValue {
	kind: DestinationKind | string;
	id: string;
}

export function toDestination(v: DestinationValue): Destination | null {
	return v.kind && v.id ? { kind: v.kind, id: v.id } : null;
}

export function fromDestination(d: Destination | null): DestinationValue {
	return d ? { kind: d.kind, id: d.id } : { kind: '', id: '' };
}

/** Whether a destination value is complete: none, or a kind with a target */
export function destinationComplete(v: DestinationValue): boolean {
	return !v.kind || !!v.id;
}

export function sameDestination(a: Destination | null, b: Destination | null): boolean {
	return (a?.kind ?? '') === (b?.kind ?? '') && (a?.id ?? '') === (b?.id ?? '');
}

export function sameIds(a: readonly string[], b: readonly string[]): boolean {
	return a.length === b.length && a.every((x, i) => x === b[i]);
}

/** Whole seconds within the bounds, or null for text that is no such number */
export function seconds(text: string | number, min: number, max: number, zeroOk = false): number | null {
	const s = String(text).trim();
	if (!/^\d+$/.test(s)) return null;
	const n = Number(s);
	if (zeroOk && n === 0) return 0;
	return n >= min && n <= max ? n : null;
}
