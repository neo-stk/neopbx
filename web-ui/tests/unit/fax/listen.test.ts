// @vitest-environment node
/**
 * Where numbers and lines take faxes (src/lib/fax/listen.ts): the line the
 * switch adds about a line's last calls, the box a line's switch takes, a
 * person's own numbers, what delivers into each box and how a box reads.
 */
import { describe, expect, test } from 'vitest';
import type { FaxBox } from '../../../src/lib/api/fax.ts';
import type { DID } from '../../../src/lib/api/schedules.ts';
import {
	boxKindKey,
	deliveriesByBox,
	directNumbers,
	lineBox,
	lineNote,
	numberNote,
	personTakesFaxes
} from '../../../src/lib/fax/listen.ts';
import { ADVANCED_FIELDS, faxValues, notDefault } from '../../../src/lib/settings/tabs/fax-values.ts';

const at = '2026-12-10T09:00:00.000Z';
const calls = (n: number, matched: number, unmatched: number) => ({
	last_calls: n,
	last_calls_matched: matched,
	last_calls_unmatched: unmatched
});

function box(over: Partial<FaxBox>): FaxBox {
	return {
		id: '1',
		department_id: '1',
		name: 'Box',
		kind: 'department',
		extension_id: null,
		user_id: null,
		number: '',
		fax_number: '',
		station_id: '',
		header: '',
		mail_to: [],
		mail_members: true,
		member_ids: [],
		automatic: false,
		unread: 0,
		created_at: at,
		updated_at: at,
		allowed: {
			read: true,
			send: true,
			retry: true,
			cancel: true,
			delete: true,
			unread: true,
			forward: true,
			print: false,
			edit: true
		},
		...over
	};
}

function did(over: Partial<DID>): DID {
	return {
		id: '1',
		number: '+493023125000',
		trunk_id: '1',
		department_id: '1',
		name: '',
		show_name: 'off' as const,
		destination: null,
		schedule_id: '',
		closed_destination: null,
		break_destination: null,
		holiday_destination: null,
		created_at: at,
		updated_at: at,
		fax_detection: null,
		...over
	};
}

describe("what the line's last calls say under the switch", () => {
	test('a number none of the calls reached while some were for no entered number', () => {
		expect(numberNote({ ...calls(6, 0, 4) })).toEqual({
			key: 'fax.detection_missed_number',
			values: { count: '6', unmatched: '4' }
		});
	});

	test('nothing when there is nothing to say', () => {
		expect(numberNote(null)).toBeNull();
		expect(numberNote(undefined)).toBeNull();
		// No calls yet
		expect(numberNote(calls(0, 0, 0))).toBeNull();
		// The number got one of them
		expect(numberNote(calls(6, 1, 4))).toBeNull();
		// The calls went to other entered numbers: not the switch's to say
		expect(numberNote(calls(6, 0, 0))).toBeNull();
	});

	test('a line whose calls all matched an entered number never listened', () => {
		expect(lineNote(calls(5, 5, 0))).toEqual({ key: 'fax.detection_missed_line', values: { count: '5' } });
		expect(lineNote(calls(5, 3, 2))).toBeNull();
		expect(lineNote(calls(0, 0, 0))).toBeNull();
		expect(lineNote(null)).toBeNull();
	});
});

describe("the box a line's switch takes", () => {
	const sales = box({ id: '7', department_id: '3', name: 'Sales', automatic: true });
	const salesShared = box({ id: '8', department_id: '3', name: 'Sales team', kind: 'shared' });
	const orders = box({ id: '9', department_id: '3', name: 'Orders' });
	const office = box({ id: '2', department_id: '1', name: 'Fernhill IT', automatic: true });
	const person = box({ id: '5', department_id: '1', kind: 'user', automatic: true, user_id: '4' });

	test("the own box of the line's first department", () => {
		expect(lineBox([person, office, orders, sales], ['3', '1'], '1')).toBe('7');
	});

	test('another department box of that department when it has no own one in reach', () => {
		expect(lineBox([salesShared, orders, office], ['3'], '1')).toBe('9');
	});

	test("the default department's box for a line of no department", () => {
		expect(lineBox([person, sales, office], [], '1')).toBe('2');
	});

	test('nothing when no department box fits', () => {
		expect(lineBox([person, salesShared], ['3'], '1')).toBe('');
	});
});

describe("a person's own numbers", () => {
	const mine = { kind: 'extension', id: '12' };
	const numbers = [
		did({ id: '1', destination: mine }),
		did({ id: '2', destination: { kind: 'ring_group', id: '12' } }),
		did({ id: '3', destination: { kind: 'extension', id: '13' } }),
		did({ id: '4', destination: mine, fax_detection: { box_id: '5', box_name: 'Ben Schulz' } })
	];

	test('are the numbers that lead straight to their extension', () => {
		expect(directNumbers(numbers, '12').map((d) => d.id)).toEqual(['1', '4']);
		expect(directNumbers(numbers, null)).toEqual([]);
	});

	test('take faxes when every one of them does', () => {
		const own = directNumbers(numbers, '12');
		expect(personTakesFaxes(own)).toBe(false);
		expect(personTakesFaxes(own.slice(1))).toBe(true);
		expect(personTakesFaxes([])).toBe(false);
	});
});

describe('the boxes list', () => {
	test('names the numbers and lines whose faxes arrive in each box', () => {
		const d = deliveriesByBox(
			[
				{
					did_id: '1',
					did_number: '+493023125000',
					department_id: '1',
					box_id: '2',
					box_name: 'Office',
					updated_at: at,
					...calls(0, 0, 0)
				},
				{
					did_id: '4',
					did_number: '+493023125004',
					department_id: '2',
					box_id: '5',
					box_name: 'Ben',
					updated_at: at,
					...calls(0, 0, 0)
				},
				{
					did_id: '9',
					did_number: '+493023125009',
					department_id: '1',
					box_id: '2',
					box_name: 'Office',
					updated_at: at,
					...calls(0, 0, 0)
				}
			],
			[
				{
					trunk_id: '1',
					trunk_name: 'Main line',
					department_id: '1',
					box_id: '2',
					box_name: 'Office',
					updated_at: at,
					...calls(0, 0, 0)
				}
			]
		);
		expect(d.get('2')).toEqual({ numbers: ['+493023125000', '+493023125009'], lines: ['Main line'] });
		expect(d.get('5')).toEqual({ numbers: ['+493023125004'], lines: [] });
		expect(d.get('3')).toBeUndefined();
	});

	test("says a person's or a department's own box", () => {
		expect(boxKindKey({ kind: 'user', automatic: true })).toBe('fax.kind_own_user');
		expect(boxKindKey({ kind: 'department', automatic: true })).toBe('fax.kind_own_department');
		expect(boxKindKey({ kind: 'user', automatic: false })).toBe('fax.kind_user');
		expect(boxKindKey({ kind: 'shared', automatic: false })).toBe('fax.kind_shared');
	});
});

describe('the fax settings under Advanced', () => {
	test('names only the settings that are not at their default', () => {
		const v = faxValues(null);
		expect(notDefault(v, ADVANCED_FIELDS)).toEqual([]);
		expect(
			notDefault({ ...v, attempts: 5, max_rate_bps: 9600, retention_days: 30 }, ADVANCED_FIELDS)
		).toEqual(['max_rate_bps', 'attempts']);
	});

	test('new numbers take faxes on a new server', () => {
		expect(faxValues(null).detect_new_numbers).toBe('all');
	});
});
