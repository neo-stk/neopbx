// @vitest-environment node
import { describe, expect, test } from 'vitest';
import type { IVROption } from '../../../src/lib/api/ivr.ts';
import {
	cleanOptions,
	destOf,
	destValue,
	newOption,
	nextKey,
	optionProblem,
	validPattern
} from '../../../src/lib/ivr/menu.ts';

const opt = (key: IVROption['key'], change: Partial<IVROption> = {}): IVROption => ({
	key,
	action: 'destination',
	destination: { kind: 'extension', id: '5' },
	language: '',
	prompt: '',
	...change
});

describe('destinations', () => {
	test('a picker value and a destination turn into each other; empty is none', () => {
		expect(destValue({ kind: 'ivr_menu', id: '12' })).toBe('ivr_menu:12');
		expect(destOf('ivr_menu:12')).toEqual({ kind: 'ivr_menu', id: '12' });
		expect(destValue(null)).toBe('');
		expect(destOf('')).toBeNull();
	});
});

describe('the key table', () => {
	test('a new option takes the first free key of the keypad', () => {
		expect(nextKey([])).toBe('1');
		expect(nextKey([{ key: '1' }, { key: '2' }])).toBe('3');
		const full = ['1', '2', '3', '4', '5', '6', '7', '8', '9', '0', '*', '#'].map((k) =>
			opt(k as IVROption['key'])
		);
		expect(newOption(full)).toBeNull();
		expect(newOption([opt('1')])).toMatchObject({ key: '2', action: 'destination', destination: null });
	});

	test('a key used twice, a missing destination and a missing language are problems', () => {
		const twice = [opt('1'), opt('1')];
		expect(optionProblem(twice[0]!, twice)).toBe('key');
		expect(optionProblem(opt('2', { destination: null }), [])).toBe('destination');
		expect(optionProblem(opt('3', { action: 'language', language: '' }), [])).toBe('language');
		expect(optionProblem(opt('3', { action: 'language', language: 'de', destination: null }), [])).toBeNull();
		expect(optionProblem(opt('4', { action: 'repeat', destination: null }), [])).toBeNull();
	});

	test('options go to the server in keypad order, without what their action does not use', () => {
		const out = cleanOptions([
			opt('*', { action: 'repeat', language: 'de' }),
			opt('0', { action: 'language', language: 'en' }),
			opt('1')
		]);
		expect(out.map((o) => o.key)).toEqual(['1', '0', '*']);
		expect(out[2]).toMatchObject({ destination: null, language: '' });
		expect(out[1]).toMatchObject({ language: 'en' });
	});

	test('caller patterns follow the server', () => {
		for (const p of ['anonymous', '*', '+43*', '*000', '+4930231250']) expect(validPattern(p)).toBe(true);
		for (const p of ['', '43**', 'abc', '+43*1']) expect(validPattern(p)).toBe(false);
	});
});
