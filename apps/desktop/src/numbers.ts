import at from '../../../neopbx-server/numbering/countries/at.json' with { type: 'json' };
import be from '../../../neopbx-server/numbering/countries/be.json' with { type: 'json' };
import ch from '../../../neopbx-server/numbering/countries/ch.json' with { type: 'json' };
import cz from '../../../neopbx-server/numbering/countries/cz.json' with { type: 'json' };
import de from '../../../neopbx-server/numbering/countries/de.json' with { type: 'json' };
import dk from '../../../neopbx-server/numbering/countries/dk.json' with { type: 'json' };
import es from '../../../neopbx-server/numbering/countries/es.json' with { type: 'json' };
import fr from '../../../neopbx-server/numbering/countries/fr.json' with { type: 'json' };
import gb from '../../../neopbx-server/numbering/countries/gb.json' with { type: 'json' };
import ie from '../../../neopbx-server/numbering/countries/ie.json' with { type: 'json' };
import it from '../../../neopbx-server/numbering/countries/it.json' with { type: 'json' };
import li from '../../../neopbx-server/numbering/countries/li.json' with { type: 'json' };
import lu from '../../../neopbx-server/numbering/countries/lu.json' with { type: 'json' };
import nl from '../../../neopbx-server/numbering/countries/nl.json' with { type: 'json' };
import pl from '../../../neopbx-server/numbering/countries/pl.json' with { type: 'json' };
import us from '../../../neopbx-server/numbering/countries/us.json' with { type: 'json' };

/**
 * Numbers that come from outside the web caller: tel:, callto: and sip:
 * links the system hands the app, and the text of the selection or the
 * clipboard when the dial shortcut is pressed.
 */

/**
 * Codes after which a number may carry a number in international form,
 * plus and all ("#31#+49112", France's "3651+3317"): the codes that hide or
 * show the caller's number for one call and the anonymous prefixes of the
 * server's number plans (Go numbering.PlusPrefixes), which take an
 * emergency number in that form. numbers-plans.test.ts compares this list
 * with the plans.
 */
export const PLUS_PREFIXES: readonly string[] = ['#31#', '*31#', '3651', '141', '067'];

const NUMBER = new RegExp(
	`^(?:\\+|${PLUS_PREFIXES.map((p) => p.replace(/[*#+]/g, '\\$&') + '\\+').join('|')})?[0-9*#]{1,32}$`
);
const LINK_SCHEME = /^(tel|callto|sip):/i;

/**
 * The server's number plans, built into the app (and the browser
 * extension): every one of them, numbers-plans.test.ts fails when the
 * folder holds another.
 */
export const PLAN_FILES = [at, be, ch, cz, de, dk, es, fr, gb, ie, it, li, lu, nl, pl, us] as const;

export type LinkScheme = 'tel' | 'callto' | 'sip';

/**
 * Common emergency numbers across Europe, North America, Australia and
 * international standards, and those of every country a NeoPBX server can
 * be in. Without a phone system's own list, links to these always ask for
 * confirmation (P90).
 */
const EMERGENCY_NUMBERS = new Set([
	...PLAN_FILES.flatMap((p) => p.emergency.numbers),
	'112',
	'110',
	'911',
	'999',
	'000',
	'111',
	'113',
	'114',
	'115',
	'117',
	'118',
	'119',
	'122',
	'128',
	'133',
	'140',
	'141',
	'142',
	'143',
	'144',
	'145',
	'147',
	'1414',
	'1415',
	'1530',
	'116000',
	'116117',
	'100',
	'101',
	'102',
	'103',
	'15',
	'17',
	'18',
	'190',
	'191',
	'192',
	'193',
	'196',
	'197',
	'199',
	'995',
	'997',
	'998',
	'10111'
]);

/** What people write numbers with goes; null when what is left is no number. */
export function cleanNumber(text: string): string | null {
	let t = text.trim();
	// "+49 (0)30 ...": the national prefix in parentheses is not dialled. Only
	// landlines in Italy begin with the zero ("+39 (0)6 ..."), neither mobiles
	// there ("+39 (0)333 123 4567") nor emergency numbers
	t = t.replace(/^\+(\d{1,3})\s*\(0\)/, (all: string, cc: string) => {
		const rest = t.slice(all.length).replace(/\D/g, '');
		const keep = cc === '39' && !/^3[2-9]\d{8}$/.test(rest) && !EMERGENCY_NUMBERS.has(rest);
		return keep ? all : `+${cc}`;
	});
	t = t.replace(/[\s\u00a0()./-]/g, '');
	return NUMBER.test(t) ? t : null;
}

/** Returns the supported phone link scheme, or null. */
export function schemeOfLink(link: string): LinkScheme | null {
	const m = LINK_SCHEME.exec(link.trim());
	if (!m) return null;
	return m[1]!.toLowerCase() as LinkScheme;
}

/**
 * The normalised number of a tel:, callto: or sip: link, or null.
 * Examples: "tel:+49-30-23125000", "callto://202", "sip:202@pbx.example.com".
 */
export function numberOfLink(link: string): string | null {
	// A raw # belongs to the number ("tel:*31#112", as the phone app reads it),
	// not to a fragment: RFC 3966 wants %23, but pages and apps write it raw.
	const m = /^(tel|callto|sip):(?:\/\/)?([^?;]*)/i.exec(link.trim());
	if (!m) return null;
	const scheme = m[1]!.toLowerCase();
	let target = m[2]!;
	if (scheme === 'sip') {
		const at = target.indexOf('@');
		if (at >= 0) target = target.slice(0, at);
	}
	let raw: string;
	try {
		raw = decodeURIComponent(target);
	} catch {
		return null;
	}
	const number = cleanNumber(raw);
	// Two numbers, or a date with the digits of an emergency number ("1.12")
	const digits = raw.replace(/\D/g, '');
	return digits.length > 18 || (EMERGENCY_NUMBERS.has(digits) && mayBeTwo(raw)) ? null : number;
}

/**
 * What a phone system says of its emergency numbers
 * (GET /api/emergency/numbers): its country, the numbers and every form
 * the server takes, without separators, mapped to the number.
 */
export interface EmergencyList {
	country: string;
	numbers: string[];
	forms: Record<string, string>;
}

/**
 * The data of a GET /api/emergency/numbers answer, or null when it is not
 * one. A list without numbers or forms counts as none, so every country's
 * numbers count (P90), as in the phone app.
 */
/**
 * The most a phone system's emergency list may hold; the largest plan
 * (France) has 12 numbers and 480 forms. A list over these, from a broken or
 * hostile server, counts as none (#1363), as in the phone app.
 */
export const LIST_LIMITS = { numbers: 64, forms: 5000, formLength: 40 } as const;

/**
 * What a server's answer to GET /api/emergency/numbers is: its list, NO_LIST
 * when it is a list that counts as none (over the limits, or empty), and
 * null when it is not a list at all. As in the phone app, NO_LIST drops a
 * kept list, so every country's numbers count (P90, #1444); null keeps it,
 * as when the server does not answer.
 */
export const NO_LIST = 'none' as const;

export function readEmergencyAnswer(data: unknown): EmergencyList | typeof NO_LIST | null {
	if (!data || typeof data !== 'object') return null;
	const d = data as Record<string, unknown>;
	if (typeof d.country !== 'string' || !Array.isArray(d.numbers) || !d.forms || typeof d.forms !== 'object')
		return null;
	if (!d.numbers.every((n) => typeof n === 'string')) return null;
	return parseEmergencyList(data) ?? NO_LIST;
}

export function parseEmergencyList(data: unknown): EmergencyList | null {
	if (!data || typeof data !== 'object') return null;
	const d = data as Record<string, unknown>;
	if (typeof d.country !== 'string' || !Array.isArray(d.numbers) || !d.forms || typeof d.forms !== 'object')
		return null;
	if (!d.numbers.every((n) => typeof n === 'string')) return null;
	const long = (v: string) => v.length > LIST_LIMITS.formLength;
	if (d.numbers.length > LIST_LIMITS.numbers || (d.numbers as string[]).some(long)) return null;
	const forms: Record<string, string> = {};
	let count = 0;
	for (const [k, v] of Object.entries(d.forms as Record<string, unknown>)) {
		if (typeof v !== 'string' || long(k) || long(v) || ++count > LIST_LIMITS.forms) return null;
		forms[k] = v;
	}
	if (d.numbers.length === 0 || count === 0) return null;
	return { country: d.country, numbers: d.numbers as string[], forms };
}

/**
 * Whether a cleaned or raw number is an emergency number. With the lists
 * of the phone systems the number may go to, by their forms; when one of
 * them has none yet, every country's numbers count (P90): an emergency
 * call is never treated as an ordinary one because the app was unsure.
 */
export function isEmergencyNumber(input: string, lists: readonly (EmergencyList | null)[] = []): boolean {
	const cleaned = cleanNumber(input);
	if (!cleaned) return false;
	const key = emergencyKey(cleaned);
	if (lists.length > 0 && lists.every((l) => l !== null))
		return lists.some((l) =>
			readAfterCodes(key, presentationCodes(l!.country), (k) => Object.hasOwn(l!.forms, k))
		);
	return readAfterCodes(key, presentationCodes(null), (k) =>
		EMERGENCY_NUMBERS.has(k.startsWith('+') ? k.slice(1) : k)
	);
}

/** Codes of a country beside #31# and *31# that hide the caller's number for one call ("3651 17"). */
const ANONYMOUS_PREFIXES: Record<string, readonly string[]> = {
	FR: ['3651'],
	GB: ['141'],
	IE: ['141'],
	ES: ['067']
};

/** Codes of a country that count before an emergency number only (#2687) */
const EMERGENCY_CODES: Record<string, readonly string[]> = { NL: ['*31*'] };

/**
 * The codes that hide or show the caller's number for one call before a
 * number, in a country or, without one, in every country a server can be
 * in (Go Plan.PresentationCodes).
 */
function presentationCodes(country: string | null): readonly string[] {
	const own = [ANONYMOUS_PREFIXES, EMERGENCY_CODES].flatMap((codes) =>
		country === null ? Object.values(codes).flat() : (codes[country] ?? [])
	);
	// *67 too, as the server reads it before an emergency number (#1916)
	return ['#31#', '*31#', '*67', ...own];
}

/**
 * Whether a key is a form, also after any number of codes come off its
 * front, as the server reads it (Go Plan.EmergencyReading, P158):
 * "#31#*31#112" is 112. At most one code fits at each place, so it is a
 * loop over the key, not a recursion (P158c (5)).
 */
function readAfterCodes(key: string, codes: readonly string[], isForm: (k: string) => boolean): boolean {
	let i = 0;
	for (;;) {
		if (isForm(key.slice(i))) return true;
		const code = codes.find((c) => key.length - i > c.length && key.startsWith(c, i));
		if (!code) return false;
		i += code.length;
	}
}

/**
 * A cleaned number as the server compares it with its emergency forms (Go
 * numbering.EmergencyKey): a run of # after the last digit is a phone's
 * send key and goes ("112##" is 112, P157b).
 */
export function emergencyKey(cleaned: string): string {
	const rest = cleaned.replace(/#+$/, '');
	return rest !== cleaned && /[0-9]$/.test(rest) ? rest : cleaned;
}

/** Formats a dialable number for display with single spaces (Quiet rules). */
export function formatDisplayNumber(raw: string): string {
	if (/^030\d{5,}$/.test(raw))
		return [raw.slice(0, 3), raw.slice(3, 8), raw.slice(8)].filter(Boolean).join(' ');
	if (/^\+4930\d{5,}$/.test(raw))
		return [raw.slice(0, 3), raw.slice(3, 5), raw.slice(5, 10), raw.slice(10)].filter(Boolean).join(' ');
	if (/^\+49\d+$/.test(raw)) return [raw.slice(0, 3), raw.slice(3)].filter(Boolean).join(' ');
	return raw;
}

/** The phone link among the arguments the system started the app with, or null. */
export function linkInArgs(argv: readonly string[]): string | null {
	return argv.find((a) => LINK_SCHEME.test(a)) ?? null;
}

/**
 * A few digits with a slash and no area code before it, such as "1/12", "24/7"
 * or "9/11": a date, a fraction, nobody's number.
 */
function isFraction(text: string): boolean {
	return /^\s*[1-9][\d\s]*(?:\/[\d\s]+)+$/.test(text) && text.replace(/\D/g, '').length <= 6;
}

/**
 * Whether a text holds an emergency number or help line beside another
 * number: "030 23125 417 / 112" is not one number to dial. What only goes
 * before a number is none, so "0711/112", "0049/112" and "#31#/112" stay one,
 * and so does "030 23125 - 112": that is how an extension is written.
 */
function holdsSeparateHelpNumber(text: string): boolean {
	const parts = text
		.split('/')
		.map((p) => p.trim())
		.filter((p) => /\d/.test(p));
	const help = (p: string) => EMERGENCY_NUMBERS.has(p.replace(/\s/g, ''));
	if (parts.length < 2 || !parts.some(help)) return false;
	// A code that hides or shows the caller's number, the 9 for an outside
	// line, a country or area code
	const before = parts
		.slice(0, -1)
		.join('')
		.replace(/[\s()]/g, '');
	const prefix = /^(?:[*#]\d{2}#?|3651|141|067)?9?(?:\+\d{0,6}|00\d{0,6}|0\d{0,5}|\d)?$/.test(before);
	if (!help(parts[0]!) && help(parts.at(-1)!) && prefix) return false;
	if (parts.length === 2) return true;
	// Of several groups some look like one: "06 / 39 / 98 / 17 / 78",
	// "0800 / 100 / 2030"
	return /\s\/|\/\s/.test(text) && [parts[0]!, parts.at(-1)!].some((p) => help(p) && p.length > 2);
}

/** An emergency number or help line, also behind a country code or the digit for an outside line */
function isHelpNumber(cleaned: string): boolean {
	const plain = cleaned.replace(/^(?:#31#|\*31#|\*67|\*82)+/, '');
	const digits = plain.replace(/\D/g, '');
	if (EMERGENCY_NUMBERS.has(digits)) return true;
	if (plain.startsWith('+')) return [1, 2, 3].some((n) => EMERGENCY_NUMBERS.has(digits.slice(n)));
	return digits.length > 3 && EMERGENCY_NUMBERS.has(digits.slice(1));
}

/**
 * Whether a number, as it is written, may be two numbers or a date: "202 203",
 * "030 23125 417 112", "1.12". The web caller's rule (`mayBeTwo` and
 * `helpNumberAlone` in web-ui/src/lib/caller/smartpaste.ts), held to the same
 * cases (web-ui/tests/fixtures/smart-paste.json). `home`: the country's own
 * emergency numbers and help lines, where they are known.
 */
export function mayBeTwo(run: string, home: readonly string[] = []): boolean {
	const t = run.trim();
	const all = t.replace(/\D/g, '');
	const m = /^(?:(?:#31#|\*31#|\*67|\*82)\s*)?(?:\+\d{1,3}\s*(?:\(0\))?\s*)?(\d[\d .-]*)$/.exec(t);
	const written = m?.[1] ?? '';
	if (
		/^(?:\d{2,6}|\d(?:([ .-])\d(?:\1\d)*)|\d{3} \d{3})$/.test(written) &&
		EMERGENCY_NUMBERS.has(written.replace(/\D/g, ''))
	)
		return false;
	// Digit by digit: "1 4 1 1 1 2"
	if (/^[+*#\s]*\d(?:[ .-]+(?:[+*#]\s*)?\d)+$/.test(t)) return false;
	if (t.includes('\n') || all.length > 18) return true;
	if (all.length < 7)
		return /\d[\s.()-]+\d/.test(t) && (EMERGENCY_NUMBERS.has(all) || (!isHelpNumber(all) && !/^[+0(#*]/.test(t)));
	const groups = t.split(/\s+/);
	if (groups.length < 2) return false;
	const first = groups[0]!;
	const last = groups.at(-1)!;
	const before = all.slice(0, -last.length).replace(t.startsWith('+') ? /^$/ : /^00?/, '');
	if (/^\d{3,}$/.test(last) && EMERGENCY_NUMBERS.has(last) && before.length >= 10) return true;
	const rest = all.length - first.length;
	return (
		/^\d+$/.test(first) &&
		((home.includes(first) && rest >= 7) || (EMERGENCY_NUMBERS.has(first) && all.length >= 12))
	);
}

/** Emergency numbers no ordinary number begins with, for a selection whose country is not known */
const WELL_KNOWN = ['110', '112', '911', '988', '999'];

/**
 * The number in a selected text: the whole selection when it is a number,
 * else the first run in it that reads as one (at least three digits). Never
 * an emergency number out of a text, and never what may be two numbers.
 */
export function numberInText(text: string): string | null {
	const t = text.trim();
	if (!t || t.length > 200) return null;
	const link = LINK_SCHEME.test(t);
	const whole = link ? numberOfLink(t) : cleanNumber(t);
	const noNumber = (s: string) => isFraction(s) || holdsSeparateHelpNumber(s);
	if (whole && (link || !t.includes('\n'))) return !link && (noNumber(t) || mayBeTwo(t, WELL_KNOWN)) ? null : whole;
	for (const m of t.matchAll(/\+?\(?\d[\d \t\u00a0()./-]{1,30}\d/g)) {
		const n = noNumber(m[0]) || mayBeTwo(m[0], WELL_KNOWN) ? null : cleanNumber(m[0]);
		if (n && n.replace(/\D/g, '').length >= 3 && !isHelpNumber(n)) return n;
	}
	return null;
}
