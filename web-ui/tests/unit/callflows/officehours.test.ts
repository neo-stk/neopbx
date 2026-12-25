// @vitest-environment node
import { describe, expect, test } from 'vitest';
import { departmentHours, type HoursChoice } from '../../../src/lib/callflows/officehours.ts';

const hours = (id: string, department_id: string, department_hours = false): HoursChoice => ({
	id,
	department_id,
	department_hours
});

describe('departmentHours (#1014)', () => {
	test("takes the department's main hours, never another department's", () => {
		const list = [hours('1', 'acc', true), hours('2', 'sup'), hours('3', 'sup', true)];
		expect(departmentHours(list, 'sup')).toBe('3');
		expect(departmentHours(list, 'acc')).toBe('1');
	});
	test('takes the only hours of the department when none are its main ones', () => {
		expect(departmentHours([hours('1', 'acc', true), hours('2', 'sup')], 'sup')).toBe('2');
	});
	test('leaves the choice open with several and none main, or none at all', () => {
		expect(departmentHours([hours('1', 'sup'), hours('2', 'sup')], 'sup')).toBe('');
		expect(departmentHours([hours('1', 'acc', true)], 'sup')).toBe('');
		expect(departmentHours([], 'sup')).toBe('');
	});
});
