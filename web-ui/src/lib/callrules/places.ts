/**
 * The places emergency calls come from, without a DOM: an address in one
 * line, whether one is whole, and what a place in the United States still
 * lacks. Unit tested in tests/unit/calling/places.test.ts.
 */
import type { Emergency, EmergencyLocation, EmergencyPlace } from '#lib/api/callrules.ts';

export const NO_LOCATION: EmergencyLocation = {
	house_number: '',
	street: '',
	city: '',
	state: '',
	postal_code: '',
	country: '',
	floor: '',
	room: ''
};

/** The address in one line: "350 Fifth Avenue, New York, NY 10118"; the floor and the room are for the caller */
export function addressText(l: EmergencyLocation): string {
	const words = (...parts: string[]) => parts.filter(Boolean).join(' ');
	return [words(l.house_number, l.street), l.city, words(l.state, l.postal_code)].filter(Boolean).join(', ');
}

/** The parts without spaces around them, as the server keeps them */
export function trimmed(l: EmergencyLocation): EmergencyLocation {
	const out = { ...l };
	for (const k of Object.keys(out) as (keyof EmergencyLocation)[]) out[k] = out[k].trim();
	return out;
}

/** Whether nobody wrote any part of the address; a chosen country alone is none */
export const noAddress = (l: EmergencyLocation) =>
	![l.house_number, l.street, l.city, l.state, l.postal_code].some((x) => x.trim());

/**
 * Whether the server takes the address: a street needs a city and a country,
 * in the United States also a state and a ZIP code. No address at all is
 * fine, and its floor and room stay only where they refine another one.
 */
export function addressOk(l: EmergencyLocation): boolean {
	const x = trimmed(l);
	if (noAddress(x)) return true;
	if (!x.street || !x.city || !x.country) return false;
	return x.country !== 'US' || (/^[A-Za-z]{2}$/.test(x.state) && /^\d{5}(-\d{4})?$/.test(x.postal_code));
}

/** The mail addresses of a text, one per line or with commas between */
export const mailLines = (text: string): string[] =>
	text
		.split(/[\n,;]/)
		.map((x) => x.trim())
		.filter(Boolean);

/** The first that is no mail address, '' when all are */
export const wrongMail = (list: readonly string[]): string =>
	list.find((x) => !/^[^\s@<>]+@[^\s@<>]+$/.test(x)) ?? '';

/**
 * The places in the United States where nobody is told about an emergency
 * call or no address is set: 47 CFR 9.16 asks for both. A site is in its own
 * country, else in the server's.
 */
export function incompleteInUS(
	places: readonly EmergencyPlace[],
	emergency: Pick<Emergency, 'country' | 'sites'>
): EmergencyPlace[] {
	const country = (id: string) => emergency.sites.find((s) => s.site_id === id)?.country || emergency.country;
	return places.filter(
		(p) => country(p.id) === 'US' && (!p.location.street || p.people.length + p.addresses.length === 0)
	);
}
