/**
 * Smart paste: which phone number a clipboard text holds. The same rules as
 * the phone app (apps/mobile/lib/features/dialpad/number_format.dart), held
 * to the same cases (tests/fixtures/smart-paste.json, read by both test
 * suites).
 *
 * - `pastedNumber` is what Paste takes: a number written any way people
 *   write one, a tel: or sip: link, a number in a sentence, an emergency
 *   number or an extension.
 * - `smartPasteNumber` is what the dial pad offers by itself: only a clear
 *   phone number of six digits and more from a short text, never a date, a
 *   time, an amount, an address on the web, a sign-in code or TAN (four to
 *   eight digits that do not start with 0 or +, also in groups), and never
 *   anything hidden in a link.
 *
 * Both return the number as the dial pad dials it ("+493023125417"), or
 * null.
 */

const MAX_PASTE_CHARS = 4096;
const MAX_OFFER_CHARS = 320;

const NON_DIAL = /[^\d+*#]/g;
const HAS_DIGIT = /\d/;
const RLO = /\u202E/;
const BIDI = /[\u00AD\u061C\u200B-\u200F\u202A-\u202E\u2060-\u206F\uFEFF\uFFF9-\uFFFB]/g;
const DASHES = /[\u2010-\u2015\u2212\uFE58\uFE63\uFF0D]/g;
const SPACES = /[\u00A0\u1680\u2000-\u200A\u202F\u205F\u3000]/g;
const NON_ASCII_NUMBER = /(?![0-9])\p{N}/u;
const SERVICE_CODE = /^(?:#31#|\*31#|\*67|\*82)+/;
const TRUNK = /^(\+\d{1,3})\s*\(0\)/;
const DOUBLE_ZERO = /^00(?=[1-9]\d[\d\s\-()/.]*\d)/;
const URI_SCHEME = /^(tel|callto|sip|sips):(?:\/\/)?/i;
const EMBEDDED_URI = /(?<![\p{L}\p{N}\p{M}_])(tel|callto|sip|sips):(?:\/\/)?[^\s<>)"']+/giu;
const POST_DIAL = /[,;]|(?<=\d)\s*(?:[pPwWxX]|ext\.?(?:\s|$))/;
const PHONE_LABEL = /^(?:tel(?:ephone|efon)?|phone|call|fax|mob(?:ile)?)\.?\s*:?\s+/i;
const PHONE_CHARS = /^[\d\s+*#()\-/.]+$/;
const URL =
	/(?<![A-Za-z0-9+.-])(?!tel:|callto:|sip:|sips:)[A-Za-z][A-Za-z0-9+.-]*:\/\/\S+|\b(?:mailto|javascript|data|blob|about):\S+|\bwww\.\S+|(?<![A-Za-z0-9.@_-])(?:[A-Za-z0-9-]+\.){1,32}[A-Za-z]{2,24}(?::\d{1,5})?(?:[/?#]\S*)/gi;
const EMAIL =
	/(?<![A-Za-z0-9._%+-])[A-Za-z0-9._%+-]{1,128}@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,24}\b/g;
const ISO_DATE = /\b\d{4}-\d{1,2}-\d{1,2}(?:[T\s]\d{1,2}:\d{2}(?::\d{2})?)?\b/g;
const DOTTED_DATE = /\b(?:\d{1,2}[./]\d{1,2}[./]\d{2,4}|\d{4}[./]\d{1,2}[./]\d{1,2})\b/g;
const DASHED_DATE = /^\d{1,2}-\d{1,2}-\d{2,4}$/;
const TIME = /\b\d{1,2}:\d{2}(?::\d{2})?\b/g;
const IPV4 = /\b(?:\d{1,3}\.){3}\d{1,3}(?::\d+)?(?:\/\S*)?/g;
const MONEY = /(?:[$€£¥]\s*\d+(?:[.,]\d{1,2})?|\b\d+(?:[.,]\d{1,2})\s*(?:[$€£¥%]|EUR|USD|GBP|CHF)\b)/gi;
const DECIMAL = /^\d+[.,]\d{1,2}$/;
const SEMVER = /^v?\d{1,3}\.\d{1,3}\.\d{1,3}$/i;
const CANDIDATE =
	/(?<![\p{L}\p{N}\p{M}_@])(?:(?:#31#|\*31#|\*67|\*82)\s*)?(?:\+\d{1,3}(?:\s*\(0\))?|\(\d{1,5}\)|\d)[\d\s\-()/.]{1,28}\d(?![\p{L}\p{N}\p{M}_])/gu;
const MIXED_BEFORE = /(?:\+\s*)?(?:\d\p{L}|\p{L}\d)[\p{L}\d]*[\s\-()/.]*$/u;
/** A sign-in code or TAN rather than a phone number, tested on the number as dialled ("482 913" too) */
const CODE_LIKE = /^[1-9]\d{3,7}$/;

/**
 * Short numbers a pasted text may hold as a number: emergency numbers
 * around the world and every emergency number of the countries a NeoPBX
 * server can be in (#1284; smartpaste.test.ts compares them with the
 * plans), as the phone app's list.
 */
export const EMERGENCY: ReadonlySet<string> = new Set(
	'15 17 18 000 061 062 080 085 088 091 092 100 101 102 103 104 105 106 107 108 110 111 112 113 114 115 117 118 119 120 122 128 133 140 141 142 143 144 145 147 150 155 156 158 190 191 192 193 196 197 199 911 984 985 986 987 988 991 992 993 994 995 996 997 998 999 1006 1414 1415 1530 1669 1712 1813 18000 116000 116117'.split(
		' '
	)
);

/**
 * Removes the national prefix in brackets after a country code, which is not
 * dialled: "+49 (0)30 ...". Only landlines in Italy begin with the zero
 * ("+39 (0)6 ..."), neither mobiles there ("+39 (0)333 123 4567") nor
 * emergency numbers.
 */
export function withoutTrunkZero(text: string): string {
	return text.replace(TRUNK, (all: string, code: string) => {
		const rest = text.slice(all.length).replace(/\D/g, '');
		return code === '+39' && !/^3[2-9]\d{8}$/.test(rest) && !EMERGENCY.has(rest) ? all : code;
	});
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
		.filter((p) => HAS_DIGIT.test(p));
	const help = (p: string | undefined) => EMERGENCY.has((p ?? '').replaceAll(' ', ''));
	if (parts.length < 2 || !parts.some(help)) return false;
	// A code that hides or shows the caller's number, the 9 for an outside
	// line, a country or area code
	const before = parts
		.slice(0, -1)
		.join('')
		.replace(/[\s()]/g, '');
	const prefix = /^(?:[*#]\d{2}#?|3651|141|067)?9?(?:\+\d{0,6}|00\d{0,6}|0\d{0,5}|\d)?$/.test(before);
	if (!help(parts[0]) && help(parts.at(-1)) && prefix) return false;
	if (parts.length === 2) return true;
	// Of several groups some look like one: "06 / 39 / 98 / 17 / 78",
	// "0800 / 100 / 2030"
	return /\s\/|\/\s/.test(text) && [parts[0] ?? '', parts.at(-1) ?? ''].some((p) => help(p) && p.length > 2);
}

/** The whole of `text` matches `re` (a global regex used with match) */
function whole(re: RegExp, text: string): boolean {
	const m = text.match(new RegExp(re.source, re.flags.replace('g', '')));
	return m !== null && m[0] === text;
}

function sanitize(raw: string): string {
	return raw.replace(BIDI, '').replace(DASHES, '-').replace(SPACES, ' ').trim();
}

function dialDigits(value: string): string {
	const raw = value.replace(NON_DIAL, '');
	if (!raw.includes('+')) return raw;
	const service = SERVICE_CODE.exec(raw);
	if (service) {
		const prefix = raw.slice(0, service[0].length);
		const rest = raw.slice(service[0].length);
		return rest.startsWith('+')
			? `${prefix}+${rest.replaceAll('+', '')}`
			: `${prefix}${rest.replaceAll('+', '')}`;
	}
	return raw.startsWith('+') ? `+${raw.replaceAll('+', '')}` : raw.replaceAll('+', '');
}

/**
 * The codes before a pasted number as one code the server reads: #31#
 * hides the caller's number and *31# shows it (3GPP). North America's *67
 * (hide) becomes #31#, its *82 (show) is dropped, and when the codes
 * disagree the number stays hidden.
 */
function presentation(codes: string): string {
	if (codes.includes('#31#') || codes.includes('*67')) return '#31#';
	return codes.includes('*31#') ? '*31#' : '';
}

function cleanChunk(text: string): string {
	let body = text.trim();
	let prefix = '';
	const service = SERVICE_CODE.exec(body);
	if (service) {
		prefix = presentation(service[0]);
		body = body.slice(service[0].length).trimStart();
	}
	if (DOUBLE_ZERO.test(body)) body = `+${body.slice(2)}`;
	body = withoutTrunkZero(body);
	return dialDigits(`${prefix}${body}`);
}

function decode(text: string): string {
	try {
		return decodeURIComponent(text);
	} catch {
		return text;
	}
}

function unwrapUri(uri: string): string | null {
	const m = URI_SCHEME.exec(uri);
	if (!m) return null;
	const scheme = (m[1] ?? '').toLowerCase();
	// RFC 3966 tel: links have no // authority
	if (scheme === 'tel' && m[0].endsWith('//')) return null;
	let body = uri.slice(m[0].length);
	const q = body.indexOf('?');
	if (q >= 0) body = body.slice(0, q);
	const semi = body.indexOf(';');
	if (semi >= 0) body = body.slice(0, semi);
	if (scheme === 'sip' || scheme === 'sips') {
		const at = body.indexOf('@');
		if (at >= 0) body = body.slice(0, at);
	}
	if (body.includes('%')) body = decode(body);
	if (RLO.test(body)) return null;
	body = sanitize(body);
	if (!body || NON_ASCII_NUMBER.test(body)) return null;
	return body;
}

function notAPhoneNumber(token: string): boolean {
	const t = token.trim();
	if (!t || isFraction(t) || holdsSeparateHelpNumber(t)) return true;
	if (whole(ISO_DATE, t) || whole(DOTTED_DATE, t) || DASHED_DATE.test(t)) return true;
	if (whole(TIME, t) || whole(IPV4, t) || DECIMAL.test(t)) return true;
	return SEMVER.test(t) && t.replace(/\D/g, '').length <= 6;
}

function direct(raw: string, minDigits: number, maxDigits: number): string | null {
	if (RLO.test(raw)) return null;
	let body = sanitize(raw);
	if (!body || NON_ASCII_NUMBER.test(body)) return null;
	if (URI_SCHEME.test(body)) {
		const unwrapped = unwrapUri(body);
		if (unwrapped === null) return null;
		body = unwrapped;
	}
	body = body.replace(PHONE_LABEL, '').trim();
	const pause = POST_DIAL.exec(body);
	if (pause) body = body.slice(0, pause.index).trim();
	if (!body || !PHONE_CHARS.test(body) || notAPhoneNumber(body)) return null;
	const cleaned = cleanChunk(body);
	const digits = cleaned.replace(/\D/g, '');
	if (!digits) return null;
	if (cleaned.startsWith('+') && digits.length < 3) return null;
	if (digits.length > maxDigits) return null;
	if (digits.length >= minDigits) return cleaned;
	return EMERGENCY.has(digits) ? cleaned : null;
}

function fromSentence(raw: string, strict: boolean): string | null {
	// Links, mail addresses and IP addresses go first, so a number inside
	// one is never taken
	let text = raw.replace(URL, ' ').replace(EMAIL, ' ').replace(IPV4, ' ');
	for (const m of text.matchAll(EMBEDDED_URI)) {
		const n = direct(m[0], strict ? 3 : 2, 18);
		if (n) return n;
	}
	text = text.replace(ISO_DATE, ' ').replace(DOTTED_DATE, ' ').replace(TIME, ' ').replace(MONEY, ' ');
	let best: string | null = null;
	let bestScore = -1;
	for (const m of text.matchAll(CANDIDATE)) {
		if (MIXED_BEFORE.test(text.slice(0, m.index))) continue;
		const token = m[0].replace(/[\s\-()/.]+$/, '').trim();
		if (!token || notAPhoneNumber(token)) continue;
		const cleaned = cleanChunk(token);
		const digits = cleaned.replace(/\D/g, '');
		const len = digits.length;
		if (len > 16) continue;
		const emergency = EMERGENCY.has(digits) && (!strict || raw.trim() === token);
		if (len < 6 && !emergency) continue;
		if (strict && CODE_LIKE.test(cleaned)) continue;
		if (cleaned.startsWith('+') && len < 5) continue;
		let score = len;
		if (cleaned.startsWith('+')) score += 20;
		if (cleaned.startsWith('0')) score += 10;
		if (/[\s\-()/]/.test(token)) score += 5;
		if (score > bestScore) {
			bestScore = score;
			best = cleaned;
		}
	}
	return best;
}

function usable(raw: string, max: number): string | null {
	if (raw.length > max || RLO.test(raw)) return null;
	const text = sanitize(raw);
	if (!text || NON_ASCII_NUMBER.test(text) || !HAS_DIGIT.test(text)) return null;
	if (whole(URL, text) || whole(EMAIL, text)) return null;
	return text;
}

/** The number Paste takes from `raw`, or null when it holds none */
export function pastedNumber(raw: string): string | null {
	const text = usable(raw, MAX_PASTE_CHARS);
	if (text === null) return null;
	const n = direct(text, 2, 18);
	if (n) return n;
	// A link whose target is no phone number is not scraped for digits
	if (URI_SCHEME.test(text) && !text.includes(' ')) return null;
	if (PHONE_CHARS.test(text) || notAPhoneNumber(text)) return null;
	return fromSentence(text, false);
}

/** The number the dial pad offers by itself for `raw`, or null */
export function smartPasteNumber(raw: string): string | null {
	const text = usable(raw, MAX_OFFER_CHARS);
	if (text === null || text.length > 160) return null;
	if (URI_SCHEME.test(text)) return direct(text, 3, 16);
	const n = direct(text, 6, 16);
	if (n) return CODE_LIKE.test(n) ? null : n;
	if (PHONE_CHARS.test(text) || notAPhoneNumber(text)) return null;
	return fromSentence(text, true);
}
