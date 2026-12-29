/**
 * The keys of a device without DOM: which kinds point at an extension and
 * which take a value, what a key shows in the list, how the list moves,
 * and the input PUT /api/devices/{id}/keys takes. The server checks every
 * value again (presence.CheckKeys); the checks here only say early what
 * it would refuse.
 */

import type { DeviceKey, KeyInput, KeyKind } from '#lib/api/presence.ts';

/** Kinds that point at an extension */
export const TARGET_KINDS: readonly KeyKind[] = ['blf', 'intercom'];

/** Kinds that take a value, with the pattern the server checks it against */
export const VALUE_PATTERNS: Partial<Record<KeyKind, RegExp>> = {
	bridge: /^[1-9][0-9]{1,23}$/,
	speed_dial: /^[0-9*#+]{1,32}$/,
	dtmf: /^[0-9*#A-D]{1,32}$/,
	park: /^[0-9]{1,8}$/,
	queue_login: /^[0-9]{0,8}$/,
	status: /^[a-z][a-z0-9_]{0,31}$/
};

export const MAX_LABEL = 40;

export function needsTarget(kind: KeyKind): boolean {
	return TARGET_KINDS.includes(kind);
}

export function needsValue(kind: KeyKind): boolean {
	return kind in VALUE_PATTERNS;
}

/** The language key of a kind's name */
export const KIND_KEY: Record<KeyKind, string> = {
	blf: 'presence.kind_blf',
	bridge: 'presence.kind_bridge',
	speed_dial: 'presence.kind_speed_dial',
	line: 'presence.kind_line',
	intercom: 'presence.kind_intercom',
	park: 'presence.kind_park',
	queue_login: 'presence.kind_queue_login',
	status: 'presence.kind_status',
	voicemail: 'presence.kind_voicemail',
	dtmf: 'presence.kind_dtmf',
	none: 'presence.kind_none'
};

/** The language key of the hint under a kind's value field */
export const VALUE_HINT_KEY: Partial<Record<KeyKind, string>> = {
	bridge: 'presence.value_hint_bridge',
	speed_dial: 'presence.value_hint_speed_dial',
	dtmf: 'presence.value_hint_dtmf',
	park: 'presence.value_hint_park',
	queue_login: 'presence.value_hint_queue_login',
	status: 'presence.value_hint_status'
};

const lineOk = (line: number) => Number.isInteger(line) && line >= 1 && line <= 16;

/** What is wrong with a key, as a language key, or null */
export function keyProblem(k: KeyInput): string | null {
	if (k.label.trim().length > MAX_LABEL || /[\p{Cc}]/u.test(k.label)) return 'api_errors.key_label_invalid';
	if (needsTarget(k.kind) && !k.extension_id) return 'api_errors.key_target_missing';
	const re = VALUE_PATTERNS[k.kind];
	if (re && !re.test(k.value.trim())) return 'api_errors.key_value_invalid';
	if (k.kind === 'line' && !lineOk(k.line)) return 'api_errors.key_line_invalid';
	return null;
}

/** The input for a key as the server answered it */
export function toInput(k: DeviceKey): KeyInput {
	return { kind: k.kind, label: k.label, extension_id: k.extension_id, value: k.value, line: k.line || 1 };
}

/** Only the fields its kind uses, trimmed */
export function clean(k: KeyInput): KeyInput {
	return {
		kind: k.kind,
		label: k.label.trim(),
		extension_id: needsTarget(k.kind) ? k.extension_id : null,
		value: needsValue(k.kind) ? k.value.trim() : '',
		line: lineOk(k.line) ? k.line : 1
	};
}

/** The list with the key at index moved by delta (-1 up, +1 down); the same list when it cannot move */
export function move<T>(list: readonly T[], index: number, delta: -1 | 1): T[] {
	const to = index + delta;
	if (index < 0 || index >= list.length || to < 0 || to >= list.length) return [...list];
	return list.map((x, i) => (i === index ? list[to] : i === to ? list[index] : x) as T);
}

/** The list with the key at index replaced, or added at the end when index is -1 */
export function put<T>(list: readonly T[], index: number, item: T): T[] {
	if (index < 0) return [...list, item];
	return list.map((x, i) => (i === index ? item : x));
}

/** The list without the key at index */
export function without<T>(list: readonly T[], index: number): T[] {
	return list.filter((_, i) => i !== index);
}

/**
 * Where a key is in a list that changed since: at its old place, else where
 * the same key is now, or -1 when it was changed or removed.
 */
export function find(list: readonly KeyInput[], key: KeyInput, index: number): number {
	const same = (k: KeyInput | undefined) => JSON.stringify(k) === JSON.stringify(key);
	return same(list[index]) ? index : list.findIndex(same);
}

/**
 * What the list shows as a key's target: the extension's number and name
 * for blf and intercom keys (deleted when it is gone), the value for the
 * others, the line for line keys.
 */
export function targetText(
	k: DeviceKey,
	t: (key: string, vars?: Record<string, string | number>) => string
): string {
	if (needsTarget(k.kind)) {
		if (!k.extension_id) return t('presence.target_deleted');
		// The server leaves out what the reader may not see of the target
		if (!k.number) return t('presence.target_hidden');
		return k.name ? t('presence.target_extension', { number: k.number, name: k.name }) : k.number;
	}
	if (k.kind === 'line') return t('presence.target_line', { line: k.line });
	if (k.kind === 'queue_login' && !k.value) return t('presence.target_all_queues');
	return k.value;
}
