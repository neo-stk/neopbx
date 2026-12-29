// @vitest-environment node
/**
 * The keys of a device without DOM: which fields a kind takes, what the
 * console refuses before the server would, how the list moves, and what a
 * key shows as its target.
 */
import { describe, expect, test } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import type { DeviceKey, KeyInput } from '../../../src/lib/api/presence.ts';
import { KEY_KINDS } from '../../../src/lib/api/presence.ts';
import {
	KIND_KEY,
	VALUE_HINT_KEY,
	clean,
	keyProblem,
	move,
	needsTarget,
	needsValue,
	put,
	targetText,
	toInput,
	without
} from '../../../src/lib/presence/keys.ts';

const base: KeyInput = { kind: 'blf', label: '', extension_id: '5', value: '', line: 1 };
const t = (key: string, vars: Record<string, string | number> = {}) =>
	`${key}(${Object.entries(vars)
		.map(([k, v]) => `${k}=${v}`)
		.join(',')})`;

describe('kinds', () => {
	test('blf and intercom point at an extension, the kinds with a value take one, the rest neither', () => {
		expect(KEY_KINDS.filter(needsTarget)).toEqual(['blf', 'intercom']);
		expect(KEY_KINDS.filter(needsValue)).toEqual([
			'bridge',
			'speed_dial',
			'park',
			'queue_login',
			'status',
			'dtmf'
		]);
	});

	test('every kind has a name and every value kind a hint in English', () => {
		const presence = (en as { presence: Record<string, string> }).presence;
		for (const kind of KEY_KINDS) {
			expect(presence[KIND_KEY[kind].replace('presence.', '')], kind).toBeTruthy();
			if (needsValue(kind))
				expect(presence[VALUE_HINT_KEY[kind]!.replace('presence.', '')], kind).toBeTruthy();
		}
	});
});

describe('keyProblem', () => {
	test('a BLF key needs an extension', () => {
		expect(keyProblem({ ...base, extension_id: null })).toBe('api_errors.key_target_missing');
		expect(keyProblem(base)).toBeNull();
	});

	test('values follow the patterns the server checks', () => {
		expect(keyProblem({ ...base, kind: 'speed_dial', value: '+493023125000' })).toBeNull();
		expect(keyProblem({ ...base, kind: 'speed_dial', value: '*20*' })).toBeNull();
		expect(keyProblem({ ...base, kind: 'speed_dial', value: 'call me' })).toBe(
			'api_errors.key_value_invalid'
		);
		expect(keyProblem({ ...base, kind: 'speed_dial', value: '' })).toBe('api_errors.key_value_invalid');
		expect(keyProblem({ ...base, kind: 'queue_login', value: '' })).toBeNull();
		expect(keyProblem({ ...base, kind: 'bridge', value: '9201' })).toBeNull();
		expect(keyProblem({ ...base, kind: 'bridge', value: '0301' })).toBe('api_errors.key_value_invalid');
		expect(keyProblem({ ...base, kind: 'status', value: 'Do not disturb' })).toBe(
			'api_errors.key_value_invalid'
		);
		expect(keyProblem({ ...base, kind: 'dtmf', value: '*9#' })).toBeNull();
	});

	test('labels and lines have limits', () => {
		expect(keyProblem({ ...base, label: 'x'.repeat(41) })).toBe('api_errors.key_label_invalid');
		expect(keyProblem({ ...base, label: 'a\nb' })).toBe('api_errors.key_label_invalid');
		expect(keyProblem({ ...base, kind: 'line', line: 17 })).toBe('api_errors.key_line_invalid');
		expect(keyProblem({ ...base, kind: 'line', line: 2 })).toBeNull();
		// Another kind has no line to correct: what was typed before goes
		const dial = { ...base, kind: 'speed_dial' as const, value: '*20', line: 99 };
		expect(keyProblem(dial)).toBeNull();
		expect(clean(dial).line).toBe(1);
	});
});

describe('the list', () => {
	const list = ['a', 'b', 'c'];
	test('move swaps with the neighbour and stays put at the ends', () => {
		expect(move(list, 0, 1)).toEqual(['b', 'a', 'c']);
		expect(move(list, 2, -1)).toEqual(['a', 'c', 'b']);
		expect(move(list, 0, -1)).toEqual(list);
		expect(move(list, 2, 1)).toEqual(list);
	});

	test('put replaces or adds at the end, without changes the rest', () => {
		expect(put(list, 1, 'x')).toEqual(['a', 'x', 'c']);
		expect(put(list, -1, 'd')).toEqual(['a', 'b', 'c', 'd']);
		expect(without(list, 1)).toEqual(['a', 'c']);
	});

	test('clean keeps only the fields of the kind', () => {
		expect(
			clean({ kind: 'speed_dial', label: ' Main ', extension_id: '5', value: ' 200 ', line: 0 })
		).toEqual({
			kind: 'speed_dial',
			label: 'Main',
			extension_id: null,
			value: '200',
			line: 1
		});
		expect(clean({ ...base, value: 'x' }).value).toBe('');
	});
});

describe('targetText', () => {
	const key = (k: Partial<DeviceKey>): DeviceKey => ({
		position: 1,
		kind: 'blf',
		label: '',
		extension_id: '5',
		number: '202',
		name: 'Lea Brandt',
		value: '',
		line: 1,
		...k
	});
	test('a BLF key names its extension, or says it was deleted', () => {
		expect(targetText(key({}), t)).toBe('presence.target_extension(number=202,name=Lea Brandt)');
		expect(targetText(key({ extension_id: null }), t)).toBe('presence.target_deleted()');
	});
	test('a BLF key whose target the reader may not see says so', () => {
		expect(targetText(key({ number: '', name: '' }), t)).toBe('presence.target_hidden()');
	});
	test('other kinds show their value or line', () => {
		expect(targetText(key({ kind: 'speed_dial', value: '+493023125000' }), t)).toBe('+493023125000');
		expect(targetText(key({ kind: 'line', line: 2 }), t)).toBe('presence.target_line(line=2)');
		expect(targetText(key({ kind: 'queue_login', value: '' }), t)).toBe('presence.target_all_queues()');
	});
	test('toInput keeps what the PUT takes', () => {
		expect(toInput(key({ label: 'Lea' }))).toEqual({
			kind: 'blf',
			label: 'Lea',
			extension_id: '5',
			value: '',
			line: 1
		});
	});
});
