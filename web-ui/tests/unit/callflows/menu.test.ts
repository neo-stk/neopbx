// @vitest-environment node
/**
 * A menu's options are set by key, what the caller hears and where it
 * goes, and the three stay in step (#1017).
 */
import { describe, expect, test } from 'vitest';
import type { FlowDocument, FlowNode } from '../../../src/lib/api/callflows.ts';
import {
	addOption,
	freeKeys,
	greetingOf,
	menuOptions,
	removeOption,
	saidWith,
	setOptionKey,
	setOptionSays,
	withGreeting
} from '../../../src/lib/callflows/menu.ts';

const welcome = { prompt: 'ivr.welcome' };
const closing = { prompt: 'ivr.stay_on_the_line' };

function doc(prompts: Record<string, unknown>[], options: string[]): FlowDocument {
	return {
		format: 'neopbx-callflow',
		version: 1,
		variables: [],
		nodes: [
			{ id: 'start', type: 'start', label: '', x: 0, y: 0, config: {} },
			{ id: 'menu', type: 'menu', label: '', x: 0, y: 0, config: { prompts, options } },
			{ id: 'sales', type: 'transfer', label: '', x: 0, y: 0, config: {} },
			{ id: 'help', type: 'transfer', label: '', x: 0, y: 0, config: {} }
		],
		edges: [
			{ from: 'start', port: 'next', to: 'menu' },
			{ from: 'menu', port: '1', to: 'sales' },
			{ from: 'menu', port: 'timeout', to: 'help' }
		]
	} as unknown as FlowDocument;
}
const menu = (d: FlowDocument): FlowNode => d.nodes.find((n) => n.id === 'menu')!;
const sales = { prompt: 'ivr.option_sales', vars: { key: "'1'" } };

describe('menu options', () => {
	test('the consent question says the key that leads to agreement', () => {
		const original = doc([{ prompt: 'recording.ask_key', vars: { key: "'1'" } }], ['1']);
		const changed = setOptionKey(original, menu(original), '1', '2');
		expect(menu(changed).config.prompts).toEqual([{ prompt: 'recording.ask_key', vars: { key: "'2'" } }]);
		expect(changed.edges).toContainEqual({ from: 'menu', port: '2', to: 'sales' });
	});

	test('each key says its own prompt, and the greeting is the rest', () => {
		const d = doc([welcome, sales, closing], ['1', '2']);
		expect(menuOptions(menu(d))).toEqual([
			{ key: '1', says: 'ivr.option_sales' },
			{ key: '2', says: '' }
		]);
		expect(greetingOf(menu(d))).toEqual([welcome, closing]);
		expect(freeKeys(menu(d))[0]).toBe('3');
	});

	test('a new option takes the first free key and its prompt says that key', () => {
		const d = addOption(
			doc([welcome, sales, closing], ['1']),
			menu(doc([welcome, sales, closing], ['1'])),
			'ivr.option_support'
		);
		expect(menu(d).config.options).toEqual(['1', '2']);
		expect(menu(d).config.prompts).toEqual([
			welcome,
			sales,
			{ prompt: 'ivr.option_support', vars: { key: "'2'" } },
			closing
		]);
	});

	test('every key taken: nothing is added', () => {
		const all = ['1', '2', '3', '4', '5', '6', '7', '8', '9', '0', '*', '#'];
		const d = doc([], all);
		expect(addOption(d, menu(d), 'ivr.option_sales')).toBe(d);
	});

	test('another key moves the prompt and the way with it', () => {
		const d0 = doc([welcome, sales], ['1']);
		const d = setOptionKey(d0, menu(d0), '1', '3');
		expect(menu(d).config.options).toEqual(['3']);
		expect(menu(d).config.prompts).toEqual([welcome, { prompt: 'ivr.option_sales', vars: { key: "'3'" } }]);
		expect(d.edges).toContainEqual({ from: 'menu', port: '3', to: 'sales' });
		expect(d.edges.some((e) => e.from === 'menu' && e.port === '1')).toBe(false);
		// A key another option has is refused
		const two = doc([], ['1', '2']);
		expect(setOptionKey(two, menu(two), '1', '2')).toBe(two);
	});

	test('what a key says changes, goes and comes back in place', () => {
		const d0 = doc([welcome, sales, closing], ['1']);
		const d1 = setOptionSays(d0, menu(d0), '1', 'ivr.option_accounts');
		expect(menu(d1).config.prompts).toEqual([
			welcome,
			{ prompt: 'ivr.option_accounts', vars: { key: "'1'" } },
			closing
		]);
		const d2 = setOptionSays(d1, menu(d1), '1', '');
		expect(menu(d2).config.prompts).toEqual([welcome, closing]);
		expect(menu(d2).config.options).toEqual(['1']);
	});

	test('removing an option takes its prompt and its way, and leaves the rest', () => {
		const d0 = doc([welcome, sales, closing], ['1', '2']);
		const d = removeOption(d0, menu(d0), '1');
		expect(menu(d).config.options).toEqual(['2']);
		expect(menu(d).config.prompts).toEqual([welcome, closing]);
		expect(d.edges).toEqual([
			{ from: 'start', port: 'next', to: 'menu' },
			{ from: 'menu', port: 'timeout', to: 'help' }
		]);
	});

	test('a new greeting keeps the option prompts where they stood', () => {
		const d0 = doc([welcome, sales, closing], ['1']);
		const other = { prompt: 'ivr.welcome_after_hours' };
		const d = withGreeting(d0, menu(d0), [other, closing]);
		expect(menu(d).config.prompts).toEqual([other, sales, closing]);
		const short = withGreeting(d0, menu(d0), []);
		expect(menu(short).config.prompts).toEqual([sales]);
	});

	test('a prompt whose key is no option of the menu stays in the greeting', () => {
		const stray = { prompt: 'ivr.option_support', vars: { key: "'7'" } };
		const d = doc([welcome, stray], ['1']);
		expect(greetingOf(menu(d))).toEqual([welcome, stray]);
		expect(menuOptions(menu(d))).toEqual([{ key: '1', says: '' }]);
	});

	test('the prompt text says the key', () => {
		expect(saidWith('For sales, press {key}.', '3')).toBe('For sales, press 3.');
	});
});
