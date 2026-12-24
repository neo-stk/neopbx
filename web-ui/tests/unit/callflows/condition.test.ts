/** Conditions built from parts and the expressions the document keeps for them, both ways */
import { beforeEach, describe, expect, test } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { expressionOf, ruleOf, whenText, type Rule } from '../../../src/lib/callflows/condition.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';

type Kind = 'string' | 'number' | 'boolean';
const kinds: Record<string, Kind> = {
	'caller.number': 'string',
	state: 'string',
	tries: 'number',
	vip: 'boolean'
};
const kindOf = (name: string) => kinds[name];
const parse = (when: string) => ruleOf(when, kindOf);

beforeEach(() => setStrings('en', 'ltr', en as unknown as Parameters<typeof setStrings>[2]));

test('every comparison is written and read back as the same parts', () => {
	const rules: Rule[] = [
		...(['is', 'is_not', 'starts', 'ends', 'contains'] as const).map((op) => ({
			all: true,
			tests: [{ value: 'state', op, to: 'it\'s a \\ "test"' }]
		})),
		...(['empty', 'filled'] as const).map((op) => ({ all: true, tests: [{ value: 'state', op, to: '' }] })),
		...(['is', 'is_not', 'more', 'less', 'at_least', 'at_most'] as const).map((op) => ({
			all: true,
			tests: [{ value: 'tries', op, to: '-2.5' }]
		})),
		...(['yes', 'no'] as const).map((op) => ({ all: true, tests: [{ value: 'vip', op, to: '' }] })),
		{
			all: false,
			tests: [
				{ value: 'state', op: 'is', to: 'a || b' },
				{ value: 'tries', op: 'more', to: '3' }
			]
		},
		{
			all: true,
			tests: [
				{ value: 'state', op: 'is', to: 'a && (b' },
				{ value: 'vip', op: 'yes', to: '' }
			]
		}
	];
	for (const rule of rules)
		expect(parse(expressionOf(rule, kindOf)), expressionOf(rule, kindOf)).toEqual(rule);
});

test('what people wrote by hand reads as parts where it is that simple', () => {
	expect(parse('state=="shipped"')).toEqual({
		all: true,
		tests: [{ value: 'state', op: 'is', to: 'shipped' }]
	});
	expect(parse('!vip')).toEqual({ all: true, tests: [{ value: 'vip', op: 'no', to: '' }] });
	expect(parse('vip != true')?.tests[0]?.op).toBe('no');
});

test('a comparison that is not finished drops nothing and is no other condition', () => {
	const state = { value: 'state', op: 'is', to: 'shipped' } as const;
	const open = { all: true, tests: [state, { value: '', op: 'is', to: '' }] } satisfies Rule;
	expect(expressionOf(open, kindOf)).toBe("state == 'shipped' && ");
	const tries = (to: string): Rule => ({ all: true, tests: [{ value: 'tries', op: 'more', to }] });
	expect(expressionOf(tries('1,5'), kindOf)).toBe('tries > 1.5');
	expect(expressionOf(tries('abc'), kindOf)).toBe('tries > abc');
	expect(expressionOf(tries(''), kindOf)).toBe('tries > ');
});

test('anything more stays an expression', () => {
	for (const when of [
		'true',
		'len(state) > 3',
		"state == 'a' && tries > 1 || vip",
		"(state == 'a')",
		'tries + 1 == 2',
		"tries == '2'",
		'state > 2',
		"state == 'a' &&",
		"starts_with(state, 'a') == false",
		'state == other'
	])
		expect(parse(when), when).toBeNull();
});

describe('in words', () => {
	test('parts read as a sentence, the rest as it is written', () => {
		expect(whenText("caller.number != '' && state == 'shipped'")).toBe(
			"The caller's number is not empty and state is shipped"
		);
		expect(whenText('tries >= 3 || vip == true')).toBe('Tries is at least 3 or vip is yes');
		expect(whenText('len(state) > 3')).toBe('len(state) > 3');
		expect(whenText('true')).toBe('Always');
	});
});
