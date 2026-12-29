/**
 * The caller's places: what the menu at the left (on a phone the bar at
 * the bottom) leads to, and which one an address shows. On a phone /phone
 * is the keypad; everywhere else it is the calls, since the field with its
 * dial pad stands above every page.
 */

import type { GlyphName } from './Glyph.svelte';
import type { CallerLayout } from './viewport.svelte.ts';

export type CallerPlace = 'dial' | 'calls' | 'people' | 'chat' | 'voicemail' | 'fax' | 'settings';

export interface MenuPlace {
	id: CallerPlace;
	href: string;
	key: string;
	glyph: GlyphName;
}

export const KEYPAD_PLACE: MenuPlace = {
	id: 'dial',
	href: '/phone',
	key: 'caller.call.keypad',
	glyph: 'dialpad'
};

export const PLACES: readonly MenuPlace[] = [
	{ id: 'calls', href: '/phone/recent', key: 'caller.menu.calls', glyph: 'call' },
	{ id: 'people', href: '/phone/team', key: 'caller.menu.people', glyph: 'group' },
	{ id: 'chat', href: '/phone/chat', key: 'caller.tabs.chat', glyph: 'chat' },
	{ id: 'voicemail', href: '/phone/voicemail', key: 'caller.tabs.voicemail', glyph: 'voicemail' },
	{ id: 'fax', href: '/phone/fax', key: 'caller.tabs.fax', glyph: 'fax' }
];

/** The place an address shows; the base in front of /phone does not count */
export function placeOf(pathname: string, layout: CallerLayout): CallerPlace {
	const i = pathname.lastIndexOf('/phone');
	const first = (i < 0 ? '' : pathname.slice(i)).split('/')[2] ?? '';
	switch (first) {
		case 'recent':
		case 'history':
			return 'calls';
		case 'team':
		case 'contacts':
			return 'people';
		case 'chat':
		case 'voicemail':
		case 'fax':
		case 'settings':
			return first;
		default:
			return layout === 'phone' ? 'dial' : 'calls';
	}
}
