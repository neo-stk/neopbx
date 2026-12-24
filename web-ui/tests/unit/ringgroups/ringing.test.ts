// @vitest-environment node
import { describe, expect, test } from 'vitest';
import { applyRingGroupCall, ringingIn, type RingingNow } from '../../../src/lib/ringgroups/ringing.ts';

const call = (group: string, id: string, state: string, ringing: string[] = []) => ({
	type: 'ring_group.call',
	ring_group_call: { ring_group_id: group, department_id: '1', call_id: id, state, ringing, answered_by: '' }
});

describe('who rings in a ring group (#319)', () => {
	test('follows the ringing members of each call until it is answered', () => {
		let now: RingingNow = {};
		now = applyRingGroupCall(now, call('7', 'c1', 'ringing', ['2', '3']));
		now = applyRingGroupCall(now, call('7', 'c2', 'ringing', ['3', '4']));
		expect(ringingIn(now, '7')).toEqual(['2', '3', '4']);
		now = applyRingGroupCall(now, call('7', 'c1', 'answered'));
		expect(ringingIn(now, '7')).toEqual(['3', '4']);
		now = applyRingGroupCall(now, call('7', 'c2', 'no_answer'));
		expect(ringingIn(now, '7')).toEqual([]);
		expect(now).toEqual({});
	});

	test('a hunt moves from one member to the next', () => {
		let now: RingingNow = applyRingGroupCall({}, call('7', 'c1', 'ringing', ['2']));
		now = applyRingGroupCall(now, call('7', 'c1', 'ringing', ['3']));
		expect(ringingIn(now, '7')).toEqual(['3']);
	});

	test('forgets everything on a resync and ignores other events', () => {
		const now = applyRingGroupCall({}, call('7', 'c1', 'ringing', ['2']));
		expect(applyRingGroupCall(now, { type: 'queue.changed' })).toBe(now);
		expect(applyRingGroupCall(now, { type: 'resync' })).toEqual({});
	});
});
