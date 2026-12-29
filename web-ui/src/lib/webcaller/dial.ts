/**
 * What people type or paste into the web caller's number field: a number
 * to dial, or a name to search for. Pure functions, unit tested.
 */

import { withoutTrunkZero } from '#lib/caller/smartpaste.ts';

/** The keys of the dial pad with the letters printed on them. */
export const KEYPAD: readonly { key: string; letters: string }[] = [
	{ key: '1', letters: '' },
	{ key: '2', letters: 'ABC' },
	{ key: '3', letters: 'DEF' },
	{ key: '4', letters: 'GHI' },
	{ key: '5', letters: 'JKL' },
	{ key: '6', letters: 'MNO' },
	{ key: '7', letters: 'PQRS' },
	{ key: '8', letters: 'TUV' },
	{ key: '9', letters: 'WXYZ' },
	{ key: '*', letters: '' },
	{ key: '0', letters: '+' },
	{ key: '#', letters: '' }
];

/** The keys a call can send as tones. */
export function isKey(k: string): boolean {
	return /^[0-9*#]$/.test(k);
}

/**
 * Whether a text is a number rather than a name: digits with the
 * characters people write numbers with (spaces, dashes, dots, slashes,
 * parentheses), an optional + in front, * and #, or a tel: link.
 */
export function isNumberLike(text: string): boolean {
	const t = text.trim().replace(/^tel:/i, '');
	return /[0-9*#]/.test(t) && /^\+?[\s0-9*#()./-]+$/.test(t);
}

/**
 * The number in a text people pasted: "+49 (30) 231 25-000" gives
 * "+493023125000", "tel:+49-30-23125000" the same. A "(0)" after the
 * country code goes, as people write it in Germany, where the country has a
 * national prefix. Returns null for a text that is no number.
 */
export function cleanNumber(text: string): string | null {
	let t = text.trim().replace(/^tel:/i, '');
	t = withoutTrunkZero(t);
	if (!isNumberLike(t)) return null;
	const plus = t.startsWith('+');
	const digits = t.replace(/[^0-9*#]/g, '');
	if (!digits || digits.length > 32) return null;
	return (plus ? '+' : '') + digits;
}

/** The field's value after pressing a key of the pad. */
export function appendKey(value: string, key: string): string {
	if (key === '+' && value === '') return '+';
	if (!isKey(key)) return value;
	return value + key;
}

/** The field's value after pasting: a number is cleaned, anything else kept. */
export function pasted(value: string, text: string): string {
	const n = cleanNumber(text);
	return n ?? value + text.trim();
}

/** The digits of a number for matching: "030 2312" matches "+49302312...". */
export function matchDigits(text: string): string {
	let d = text.replace(/[^0-9]/g, '');
	if (d.startsWith('00')) d = d.slice(2);
	else if (d.startsWith('0')) d = d.slice(1);
	return d;
}
