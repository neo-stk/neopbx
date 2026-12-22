/**
 * The logic of the call rule pages (src/lib/callrules/callrules.ts), with
 * the recorded rules of a seeded server.
 */
import { beforeEach, describe, expect, test } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import type { OutboundRule } from '../../../src/lib/api/callrules.ts';
import {
	DECISION,
	KIND_KEY,
	SKIPPED,
	asDialled,
	changedRingSeconds,
	decision,
	destinationParts,
	extensionsOk,
	moved,
	movesOnlyOwn,
	patternOk,
	prefixOk,
	ruleChanges,
	shownNumbers,
	ruleConditions,
	ruleRoutes,
	skippedKey
} from '../../../src/lib/callrules/callrules.ts';
import { setStrings, t } from '#lib/i18n/i18n.svelte.ts';
import outbound from '../../fixtures/calling/outbound-rules.json';

type Strings = Parameters<typeof setStrings>[2];
beforeEach(() => setStrings('en', 'ltr', en as unknown as Strings));

const rule = outbound.data.items[0] as unknown as OutboundRule;

describe('the order of rules', () => {
	test('moves one item and keeps the rest in order', () => {
		expect(moved(['a', 'b', 'c', 'd'], 0, 2)).toEqual(['b', 'c', 'a', 'd']);
		expect(moved(['a', 'b', 'c', 'd'], 3, 1)).toEqual(['a', 'd', 'b', 'c']);
	});

	test('a move outside the list leaves it as it is', () => {
		expect(moved(['a', 'b'], 0, 2)).toEqual(['a', 'b']);
		expect(moved(['a', 'b'], -1, 0)).toEqual(['a', 'b']);
	});
});

describe('a rule in words', () => {
	test('names its conditions in the order they are checked', () => {
		const r = { ...rule, prefix: '01', min_length: 10, max_length: 12, extensions: '200-299' };
		expect(ruleConditions(r).map((c) => t(c.key, c.values))).toEqual([
			'starts with 01',
			'10 to 12 digits',
			'from extensions 200-299'
		]);
		expect(
			ruleConditions({ ...r, prefix: '', max_length: 0, extensions: '' }).map((c) => t(c.key, c.values))
		).toEqual(['at least 10 digits']);
	});

	test('names what it does to the number', () => {
		expect(ruleChanges({ ...rule, strip_digits: 1, prepend: '0049' }).map((c) => t(c.key, c.values))).toEqual(
			['takes off 1 digits', 'puts 0049 in front']
		);
		expect(ruleChanges({ ...rule, strip_digits: 0, prepend: '' })).toEqual([]);
		const says = (r: object) => ruleChanges({ ...rule, ...r }).map((c) => t(c.key, c.values));
		expect(says({ shows: 'main' })).toEqual(["shows the trunk's main number"]);
		expect(says({ shows: 'number', caller_id: '+493023125000' })).toEqual(['shows +493023125000']);
	});

	test('names a bridge as b and its id, after the lines', () => {
		const on = { enabled: true };
		expect(
			ruleRoutes([{ id: '1', name: 'Main line', ...on }], [{ id: '1', name: 'Hamburg office', ...on }])
		).toEqual([
			{ id: '1', name: 'Main line', enabled: true },
			{ id: 'b1', name: 'Hamburg office (bridge)', enabled: true }
		]);
	});

	test("offers the numbers of the lines, without another department's", () => {
		const trunks = [
			{ id: '1', name: 'Main line', main_number: '+493023125000' },
			{ id: '2', name: 'Backup', main_number: '' }
		];
		const dids = [
			{ number: '+493023125000', trunk_id: '1', department_id: '1' },
			{ number: '+493023125001', trunk_id: '1', department_id: '1' },
			{ number: '+493023125100', trunk_id: '2', department_id: '3' }
		];
		const numbers = (ids: string[], dept: string) =>
			shownNumbers(ids, dept, trunks, dids).map((n) => n.number);
		expect(numbers(['2', '1'], '')).toEqual(['+493023125100', '+493023125000', '+493023125001']);
		expect(numbers(['1'], '')).toEqual(['+493023125000', '+493023125001']);
		expect(numbers(['1', '2'], '3')).toEqual(['+493023125100']);
	});

	test('every decision and skip reason of the engine has its words', () => {
		const kinds = [
			'internal',
			'outbound',
			'emergency',
			'blocked',
			'refused',
			'barred',
			'no_route',
			'cannot_hide',
			'unknown_number'
		];
		expect(Object.keys(DECISION).sort()).toEqual([...kinds].sort());
		for (const k of kinds) expect(t(decision(k).key)).not.toBe(decision(k).key);
		expect(decision('something_new').key).toBe('callrules.decision_unknown');
		for (const r of ['disabled', 'outbound_off', 'not_assigned', 'unknown_trunk', 'cannot_hide', 'help_line'])
			expect(t(skippedKey(r))).not.toBe(SKIPPED[r]);
		expect(t(KIND_KEY.extension!)).toBe('Extension');
		// Every destination kind the server registers has its name, not its raw kind
		const names: Record<string, string> = {
			ring_group: 'Ring group',
			paging_group: 'Paging group',
			queue: 'Queue',
			ivr_menu: 'Menu',
			conference_room: 'Conference room',
			fax: 'Fax box',
			voicemail: 'Voicemail'
		};
		for (const [kind, name] of Object.entries(names)) expect(t(KIND_KEY[kind]!)).toBe(name);
		expect(destinationParts({ kind: 'fax', number: '888', name: 'Office fax' }).kindKey).toBe(
			'callrules.kind_fax'
		);
	});
});

describe('what people type', () => {
	test('caller patterns follow the server: anonymous, *, digits with a * at the start or end', () => {
		for (const ok of ['anonymous', '*', '+4930*', '*000', '+493023125000', '*231*'])
			expect(patternOk(ok)).toBe(true);
		for (const bad of ['', 'abc', '+49 30', '1234567890123456', '**']) expect(patternOk(bad)).toBe(false);
		// A block may not catch every number
		expect(patternOk('*', false)).toBe(false);
	});

	test('refused ranges are E.164 prefixes', () => {
		expect(prefixOk('+49900')).toBe(true);
		expect(prefixOk('0900')).toBe(false);
		expect(prefixOk('+0900')).toBe(false);
	});

	test('extension lists are numbers and ranges', () => {
		expect(extensionsOk('')).toBe(true);
		expect(extensionsOk('200-299, 301')).toBe(true);
		expect(extensionsOk('200-')).toBe(false);
		expect(extensionsOk('abc')).toBe(false);
	});

	test('a number to try goes to the server as a keypad sends it', () => {
		expect(asDialled(' 030 23125-999 ')).toBe('03023125999');
		expect(asDialled('+49 (30) 23125.999/0')).toBe('+4930231259990');
		expect(asDialled('*31#030231259')).toBe('*31#030231259');
	});
});

describe('movesOnlyOwn', () => {
	// A group admin's view: S is a server rule, D rules are the department's
	const rules = ['D1', 'S', 'D2', 'D3'];
	const own = (r: string) => r.startsWith('D');

	test('allows a move that shifts only the own rules', () => {
		expect(movesOnlyOwn(rules, 2, 3, own)).toBe(true);
		expect(movesOnlyOwn(rules, 3, 2, own)).toBe(true);
	});

	test('refuses a move that would shift a rule the person may not change (#379)', () => {
		expect(movesOnlyOwn(rules, 0, 1, own)).toBe(false);
		expect(movesOnlyOwn(rules, 2, 1, own)).toBe(false);
		// A drag over the server rule shifts it too
		expect(movesOnlyOwn(rules, 0, 2, own)).toBe(false);
	});

	test('refuses no move and a place outside the list', () => {
		expect(movesOnlyOwn(rules, 1, 1, () => true)).toBe(false);
		expect(movesOnlyOwn(rules, 3, 4, () => true)).toBe(false);
		expect(movesOnlyOwn(rules, 0, 3, () => true)).toBe(true);
	});
});

// The emergency calls page sends the ring time only when the person
// changed it: saving the line alone keeps the environment's (#2264)
describe('changedRingSeconds', () => {
	test('a ring time as loaded is not sent', () => {
		expect(changedRingSeconds('30', 30)).toBeUndefined();
		expect(changedRingSeconds(' 30 ', 30)).toBeUndefined();
	});
	test('a changed ring time is sent', () => {
		expect(changedRingSeconds('45', 30)).toBe(45);
		expect(changedRingSeconds('30', undefined)).toBe(30);
	});
	test('a field that is no number sends nothing', () => {
		expect(changedRingSeconds('', 30)).toBeUndefined();
		expect(changedRingSeconds('4.5', 30)).toBeUndefined();
	});
});
