// @vitest-environment node
/**
 * Things to do and recent searches in the search of the top bar.
 */
import { describe, expect, test } from 'vitest';
import { searchActions, type ActionContext } from '../../../src/lib/shell/actions.ts';
import {
	addRecent,
	readRecent,
	recentKey,
	searchGrouped,
	writeRecent,
	RECENT_MAX
} from '#lib/shell/search.ts';

const t = (k: string) => k;
const ctx = (perms: string[], extra: Partial<ActionContext> = {}): ActionContext => ({
	can: (p) => perms.includes(p),
	dark: false,
	t,
	...extra
});

describe('searchActions', () => {
	test('every account may do the three of the console itself; account.create adds Add a person', () => {
		expect(searchActions(ctx([])).map((a) => a.id)).toEqual(['accessibility', 'theme', 'sign-out']);
		expect(searchActions(ctx(['server.config'])).map((a) => a.id)).toEqual([
			'accessibility',
			'theme',
			'sign-out'
		]);
		expect(searchActions(ctx(['account.create'])).map((a) => a.id)).toEqual([
			'add-person',
			'accessibility',
			'theme',
			'sign-out'
		]);
	});

	test('the theme action names the theme it switches to', () => {
		expect(searchActions(ctx([])).find((a) => a.id === 'theme')?.title).toBe('search.action_theme_dark');
		expect(searchActions(ctx([], { dark: true })).find((a) => a.id === 'theme')?.title).toBe(
			'search.action_theme_light'
		);
	});

	test('found by other words in English and German', () => {
		const actions = searchActions(ctx(['account.create']));
		const ids = (q: string) =>
			searchGrouped(q, { pages: [], actions })
				.results.filter((r) => r.kind === 'action')
				.map((r) => r.id);
		expect(ids('add person')).toEqual(['add-person']);
		expect(ids('benutzer anlegen')).toEqual(['add-person']);
		expect(ids('abmelden')).toEqual(['sign-out']);
		expect(ids('log out')).toEqual(['sign-out']);
		expect(ids('barrierefreiheit')).toEqual(['accessibility']);
		expect(ids('dunkel')).toEqual(['theme']);
	});
});

describe('recent searches', () => {
	test('newest first, no repeats in any case, at most six', () => {
		let list: string[] = [];
		for (const q of ['one', 'two', 'One ', 'three', 'four', 'five', 'six', 'seven'])
			list = addRecent(list, q);
		expect(list).toHaveLength(RECENT_MAX);
		expect(list[0]).toBe('seven');
		expect(list.filter((x) => x.toLowerCase() === 'one')).toHaveLength(1);
		expect(addRecent(list, '   ')).toEqual(list);
	});

	test('kept per account; anything unreadable reads as empty', () => {
		const store = new Map<string, string>();
		const storage = {
			getItem: (k: string) => store.get(k) ?? null,
			setItem: (k: string, v: string) => void store.set(k, v),
			removeItem: (k: string) => void store.delete(k)
		};
		writeRecent(storage, recentKey(1), ['ldap']);
		expect(readRecent(storage, recentKey(1))).toEqual(['ldap']);
		expect(readRecent(storage, recentKey(2))).toEqual([]);
		store.set(recentKey(3), '{bad');
		expect(readRecent(storage, recentKey(3))).toEqual([]);
		writeRecent(storage, recentKey(1), []);
		expect(store.has(recentKey(1))).toBe(false);
	});
});
