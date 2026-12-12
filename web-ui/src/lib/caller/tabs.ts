/**
 * The caller's places: the five tabs and the pages behind the gear, and
 * which one an address shows. On the phone /phone is the dial pad; where
 * the dial pad has its own column, /phone shows the recent calls.
 */

import type { GlyphName } from './Glyph.svelte';
import type { CallerLayout } from './viewport.svelte.ts';

export type CallerTab = 'dial' | 'recent' | 'team' | 'chat' | 'voicemail' | 'fax' | 'settings' | 'contacts';

export const CALLER_TABS: readonly { id: CallerTab; href: string; key: string; glyph: GlyphName }[] = [
	{ id: 'dial', href: '/phone', key: 'caller.tabs.dial', glyph: 'dialpad' },
	{ id: 'recent', href: '/phone/recent', key: 'caller.tabs.recent', glyph: 'history' },
	{ id: 'team', href: '/phone/team', key: 'caller.tabs.team', glyph: 'group' },
	{ id: 'chat', href: '/phone/chat', key: 'caller.tabs.chat', glyph: 'chat' },
	{ id: 'voicemail', href: '/phone/voicemail', key: 'caller.tabs.voicemail', glyph: 'voicemail' },
	{ id: 'fax', href: '/phone/fax', key: 'caller.tabs.fax', glyph: 'fax' }
];

/** The tab or page an address shows; the base in front of /phone does not count */
export function tabOf(pathname: string, layout: CallerLayout): CallerTab {
	const i = pathname.lastIndexOf('/phone');
	const rest = (i < 0 ? pathname : pathname.slice(i)).replace(/\/$/, '');
	switch (rest) {
		case '/phone/recent':
		case '/phone/history':
			return 'recent';
		case '/phone/team':
			return 'team';
		case '/phone/contacts':
			return 'contacts';
		case '/phone/chat':
			return 'chat';
		case '/phone/voicemail':
			return 'voicemail';
		case '/phone/fax':
			return 'fax';
		case '/phone/settings':
			return 'settings';
		default:
			return layout === 'phone' ? 'dial' : 'recent';
	}
}
