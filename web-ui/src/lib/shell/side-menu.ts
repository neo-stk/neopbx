/**
 * Which entry of the navigation shows its sub-pages as the side list
 * (SideMenu.svelte, drawn by Shell.svelte). Tested without a DOM.
 */

import type { NavEntry, NavMatch, NavTab } from '#lib/shell/nav-model.ts';

/** One line of the side list */
export interface SideItem {
	id: string;
	/** Its address without the base */
	href: string;
	text: string;
	/** A count beside the name, none for 0 */
	count?: number;
	/** What screen readers hear for the count */
	countText?: string;
	/** A red dot beside the name; the text is what screen readers hear for it */
	attention?: string;
	/** It opens in a new tab, outside the console */
	external?: boolean;
}

const pathOf = (href: string): string => href.replace(/[?#].*$/, '').replace(/\/+$/, '') || '/';

/**
 * The open entry and its open tab when the address is the page of one of
 * its tabs and it has more than one, else null: a page below a tab (a
 * phone, a flow, a user) shows no side list. Settings draws its own.
 */
export function sideEntry(match: NavMatch, path: string): { entry: NavEntry; tab: NavTab } | null {
	const { entry, tab } = match;
	if (!entry || !tab || entry.id === 'settings' || entry.tabs.length < 2) return null;
	return pathOf(tab.href) === pathOf(path) ? { entry, tab } : null;
}
