/** Which addresses show an entry's tabs as the side list. */
import { describe, expect, it } from 'vitest';
import { findNavMatch, type NavArea } from '#lib/shell/nav-model.ts';
import { sideEntry } from '#lib/shell/side-menu.ts';

const tab = (id: string, href: string) => ({ id, href, text: id, keywords: '' });
const entry = (id: string, tabs: ReturnType<typeof tab>[]) => ({
	id,
	href: tabs[0]!.href,
	text: id,
	keywords: '',
	tabs
});

const nav: NavArea[] = [
	{
		id: 'admin',
		icon: 'admin',
		text: 'Admin',
		href: '/admin/devices',
		entries: [
			entry('devices', [tab('phones', '/admin/devices'), tab('paging', '/admin/devices/paging')]),
			entry('lines', [tab('providers', '/admin/lines')]),
			entry('calls', [tab('faxes', '/calls/faxes'), tab('boxes', '/calls/faxes?tab=boxes')]),
			entry('settings', [tab('server', '/admin/settings/server'), tab('logs', '/admin/settings/logs')])
		]
	}
];

const open = (path: string, search = '') => sideEntry(findNavMatch(nav, path, search), path)?.tab.id ?? null;

describe('sideEntry', () => {
	it.each([
		['/admin/devices', '', 'phones'],
		['/admin/devices/paging/', '', 'paging'],
		['/calls/faxes', '?box=3', 'faxes'],
		['/calls/faxes', '?tab=boxes', 'boxes']
	])('shows the list on %s%s with %s open', (path, search, id) => {
		expect(open(path, search)).toBe(id);
	});

	it.each([
		['a page below a tab', '/admin/devices/phones/12'],
		['an entry with one tab', '/admin/lines'],
		['Settings, which draws its own', '/admin/settings/logs'],
		['a page outside the navigation', '/account']
	])('shows none on %s', (_, path) => {
		expect(open(path)).toBeNull();
	});
});
