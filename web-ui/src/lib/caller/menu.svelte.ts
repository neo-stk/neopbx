/**
 * The menu's entries for this person, shared by the menu at the left, the
 * bar of a phone and its More sheet: only the places they have, each with
 * its count, and Supervisor and Admin only with the right to them.
 */

import type { NavArea } from '#lib/api/console.ts';
import { session } from '#lib/state/session.svelte.ts';
import { caller } from '#lib/webcaller/caller.svelte.ts';
import { counts } from './counts.svelte.ts';
import { callerFax } from './fax.svelte.ts';
import type { GlyphName } from './Glyph.svelte';
import { missed } from './missed.svelte.ts';
import { PLACES, type CallerPlace, type MenuPlace } from './places.ts';
import { ui, upCalls } from './ui.svelte.ts';

export function hasPlace(id: CallerPlace): boolean {
	// Closed while an admin is signed in as the person
	if (session.impersonation && (id === 'chat' || id === 'voicemail')) return false;
	if (id === 'fax') return callerFax.available;
	if (id === 'voicemail') return counts.hasVoicemail;
	return true;
}

export function menuPlaces(): MenuPlace[] {
	return PLACES.filter((p) => hasPlace(p.id));
}

/** The count of a place and the words a screen reader hears with it */
export function placeCount(id: CallerPlace, here: CallerPlace): { count: number; key: string } {
	switch (id) {
		case 'calls':
			// One's own missed calls; looking at the calls marks them seen. What a queue waits for has its count at its filter
			return { count: here === 'calls' ? 0 : missed.unseen, key: 'caller.recent.unseen' };
		case 'chat':
			return { count: counts.chats, key: 'caller.fax.unread' };
		case 'voicemail':
			return { count: counts.voicemails, key: 'caller.fax.unread' };
		case 'fax':
			return { count: callerFax.unread, key: 'caller.fax.unread' };
		default:
			return { count: 0, key: '' };
	}
}

const AREA_GLYPH: Record<string, GlyphName> = { supervisor: 'desktop', admin: 'tune' };

/** Supervisor and Admin, as far as the person may open them */
export function areaLinks(): { area: NavArea; glyph: GlyphName }[] {
	return session.nav
		.filter((a) => a.id !== 'phone')
		.map((area) => ({ area, glyph: AREA_GLYPH[area.id] ?? 'open' }));
}

/** A page outside the caller ends its softphone: while a call is up it opens in a window of its own */
export function leavesCall(): boolean {
	return upCalls(caller.phone?.snapshot ?? null).length > 0;
}

/** A place was chosen: what was picked before goes, and on a phone the call makes room for the page */
export function arrive(): void {
	ui.selected = null;
	ui.large = false;
	ui.micPrompt = false;
}
