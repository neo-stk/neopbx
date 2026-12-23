/**
 * The contact of a call: what a lookup provider found for the other side
 * (docs/lookup.md), and the words for a contact's computers.
 */

import type { LookupContact, LookupDevice } from '#lib/api/lookup.ts';
import type { PhonebookLookup } from '#lib/api/phonebook.ts';

/** The provider's contact of a lookup, null when a phonebook or nobody named the number. */
export function contactOf(l: PhonebookLookup | undefined): LookupContact | null {
	if (!l || l.source !== 'provider' || !l.contact) return null;
	return l.contact;
}

/** Whether a lookup says nobody knows an outside number, so it can become a contact. */
export function isUnknown(l: PhonebookLookup | undefined, number: string): boolean {
	return !!l && l.source === '' && !l.name && /^(\+|0)\d{5,}$/.test(number.replace(/[\s()./-]/g, ''));
}

/** Whether a contact has anything the call screen shows besides its name. */
export function hasDetails(c: LookupContact): boolean {
	return !!(c.company || c.email || c.open_url || c.fields.length || c.devices.length);
}

/** The word and tone of a computer's state. */
export function deviceState(d: LookupDevice): { key: string; tone: string } {
	if (d.online === true) return { key: 'webcaller.contact.online', tone: 'good' };
	if (d.online === false) return { key: 'webcaller.contact.offline', tone: 'neutral' };
	return { key: 'webcaller.contact.state_unknown', tone: 'neutral' };
}
