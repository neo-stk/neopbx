// @vitest-environment node
import { describe, expect, test } from 'vitest';
import { shareChoices, sharesChanged } from '../../../src/lib/presence/rules.ts';

const dep = (id: string, name: string) =>
	({ id, name }) as unknown as Parameters<typeof shareChoices>[0][number];

describe('presence rules', () => {
	test('a department never shares with itself, and the others come by name', () => {
		const choices = shareChoices([dep('1', 'Support'), dep('2', 'Accounting'), dep('3', 'Sales')], {
			id: '3'
		});
		expect(choices).toEqual([
			{ value: '2', title: 'Accounting' },
			{ value: '1', title: 'Support' }
		]);
	});

	test('shares changed only when the set differs', () => {
		expect(sharesChanged(['1', '2'], ['2', '1'])).toBe(false);
		expect(sharesChanged(['1'], ['1', '2'])).toBe(true);
		expect(sharesChanged(['1', '2'], ['1', '3'])).toBe(true);
	});
});
