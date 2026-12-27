// @vitest-environment node
/**
 * The logic of the ring group and paging group pages: member order,
 * pickers, drop positions, destinations and the number fields.
 */
import { describe, expect, test } from 'vitest';
import type { ExtensionChoice } from '../../../src/lib/api/ringgroups.ts';
import {
	addItem,
	available,
	destinationComplete,
	dropIndex,
	fromDestination,
	fromGroupMembers,
	moveItem,
	removeItem,
	ringSecondsHintKey,
	sameDestination,
	sameIds,
	seconds,
	toDestination
} from '../../../src/lib/ringgroups/groups.ts';

const ext = (id: string, number: string, name: string): ExtensionChoice => ({
	id,
	number,
	name,
	department_id: '1',
	account_id: null,
	account_name: '',
	enabled: true,
	outbound_caller_id: '',
	emergency_caller_id: '',
	outbound_calls: 'all',
	hide_in_phonebook: false,
	recording_mail: false,
	recording_transcripts: 'server',
	voicemail_transcripts: 'server',
	prompt_set_id: '',
	show_number: 'department',
	forwarded_caller: 'server',
	ring_seconds: 0,
	devices: 1,
	created_at: '2026-12-05T09:00:00.000Z',
	updated_at: '2026-12-05T09:00:00.000Z'
});

const a = { id: '1', number: '201', name: 'Anna' };
const b = { id: '2', number: '202', name: 'Ben' };
const c = { id: '3', number: '203', name: 'Cem' };

describe('member order', () => {
	test('moves a member up and down and clamps at the ends', () => {
		expect(moveItem([a, b, c], 2, 0).map((m) => m.id)).toEqual(['3', '1', '2']);
		expect(moveItem([a, b, c], 0, 1).map((m) => m.id)).toEqual(['2', '1', '3']);
		expect(moveItem([a, b, c], 0, -1).map((m) => m.id)).toEqual(['1', '2', '3']);
		expect(moveItem([a, b, c], 1, 9).map((m) => m.id)).toEqual(['1', '3', '2']);
	});

	test('adds a member once and removes it', () => {
		expect(addItem([a], b).map((m) => m.id)).toEqual(['1', '2']);
		expect(addItem([a, b], b).map((m) => m.id)).toEqual(['1', '2']);
		expect(removeItem([a, b, c], '2').map((m) => m.id)).toEqual(['1', '3']);
	});

	test('the picker offers the extensions not in the list, by number', () => {
		const all = [
			ext('9', '1000', 'Long'),
			ext('2', '202', 'Ben'),
			ext('1', '201', 'Anna'),
			ext('5', '30', 'Short')
		];
		expect(available(all, [a]).map((x) => x.number)).toEqual(['30', '202', '1000']);
	});

	test('reads the members of an answer', () => {
		expect(fromGroupMembers([{ extension_id: '7', number: '207', name: 'Gil', department_id: '1' }])).toEqual(
			[{ id: '7', number: '207', name: 'Gil' }]
		);
	});

	test('a dragged row lands after the rows whose middle it passed', () => {
		const mids = [10, 30, 50, 70];
		expect(dropIndex(mids, 0, 5)).toBe(0);
		expect(dropIndex(mids, 0, 35)).toBe(1);
		expect(dropIndex(mids, 0, 99)).toBe(3);
		expect(dropIndex(mids, 3, 25)).toBe(1);
		expect(dropIndex(mids, 3, 0)).toBe(0);
	});
});

describe('destinations', () => {
	test('none, or a kind with a target', () => {
		expect(toDestination({ kind: '', id: '' })).toBeNull();
		expect(toDestination({ kind: 'extension', id: '' })).toBeNull();
		expect(toDestination({ kind: 'extension', id: '4' })).toEqual({ kind: 'extension', id: '4' });
		expect(fromDestination(null)).toEqual({ kind: '', id: '' });
		expect(destinationComplete({ kind: 'ring_group', id: '' })).toBe(false);
		expect(destinationComplete({ kind: '', id: '' })).toBe(true);
	});

	test('compares destinations and member lists', () => {
		expect(sameDestination(null, { kind: 'extension', id: '1' })).toBe(false);
		expect(sameDestination({ kind: 'extension', id: '1' }, { kind: 'extension', id: '1' })).toBe(true);
		expect(sameIds(['1', '2'], ['2', '1'])).toBe(false);
		expect(sameIds(['1', '2'], ['1', '2'])).toBe(true);
	});
});

describe('numbers', () => {
	test('whole seconds in bounds, and 0 only where it means no limit', () => {
		expect(seconds('20', 5, 600)).toBe(20);
		expect(seconds(' 600 ', 5, 600)).toBe(600);
		expect(seconds('4', 5, 600)).toBeNull();
		expect(seconds('2.5', 5, 600)).toBeNull();
		expect(seconds('0', 5, 3600)).toBeNull();
		expect(seconds('0', 5, 3600, true)).toBe(0);
	});

	test('the ring time hint follows the strategy', () => {
		expect(ringSecondsHintKey('ring_all')).toBe('ring_groups.ring_seconds_hint_all');
		expect(ringSecondsHintKey('prioritised_hunt')).toBe('ring_groups.ring_seconds_hint_hunt');
	});
});
