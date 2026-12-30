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
 * null. `pastedNumbers` and `smartPasteNumbers` are what the pages use: a
 * text with several phone numbers gives them all to pick from, with a fax
 * named as one.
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

const ALONE = /^((?:#31#|\*31#|\*67|\*82)\s*)?(\+\d{1,3}\s*(?:\(0\))?\s*)?(\d[\d .-]*)$/;
/** "112", "1.1.2", "116 117": not "1.12" or "11 2", which may be a date or two numbers */
const AS_ONE = /^(?:\d{2,6}|\d(?:([ .-])\d(?:\1\d)*)|\d{3} \d{3})$/;

/** The emergency number a text consists of, as it is dialled */
function helpNumberAlone(text: string): string | null {
	// France's "+15" is no country code
	if (/^(?:#31#|\*31#)?\+\d+$/.test(text) && EMERGENCY.has(text.replace(/^.*\+/, ''))) return text;
	const m = ALONE.exec(text);
	if (!m?.[3] || !AS_ONE.test(m[3])) return null;
	const digits = m[3].replace(/\D/g, '');
	return EMERGENCY.has(digits) ? cleanChunk(`${m[1] ?? ''}${m[2] ?? ''}${digits}`) : null;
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
	text = apart(text.replace(ISO_DATE, ' ').replace(DOTTED_DATE, ' ').replace(TIME, ' ').replace(MONEY, ' '));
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

/** A number in a pasted text, and whether the text calls it a fax */
export interface Pasted {
	number: string;
	fax: boolean;
}

/** The most numbers of one text to pick from */
const MAX_CHOICE = 6;

/** What may stand between two numbers, and inside one: "030 / 23125417" */
const GAP = /\s*\n\s*|\s*\/\s*|\s+-\s+|\s+(?=\(0)|\s{2,}/g;
const NOT_PHONE_CHAR = /[^\d\s+()\-/.*#]/;
const PHONE_RUN = /^[\d\s+()\-/.]*/;
const STARTS_NUMBER = /^[\s(]*[+0]/;
const NUMBER_WORD = String.raw`(?:[\s\-]*(?:nr|no|num|number|nummer|n°|nº|№)\.?)?[\s.:)|\-]*$`;
const FAX_WORD = String.raw`(?:(?:tele?|télé|теле)?(?:fax|faks|факс|φαξ)[\p{L}\p{M}]{0,8}|télécopi\p{L}{0,3}|फ़ैक्स|फ़ैक्स|ファックス|ファクス|팩스|แฟกซ์|传真|傳真|(?:ال)?فاكس)`;
const FAX_BEFORE = new RegExp(String.raw`(?<![\p{L}\p{M}])${FAX_WORD}${NUMBER_WORD}`, 'iu');
const F_BEFORE = /(?<![\p{L}\p{M}\p{N}])F[\s.:|]*$/u;
const FAX_AFTER = new RegExp(
	String.raw`^[ \t]*(?:[([][ \t]*${FAX_WORD}\.?[ \t]*[)\]]|[-,]?[ \t]*${FAX_WORD}[ \t]*(?=[\n|]|$))`,
	'iu'
);
const PHONE_WORD = String.raw`(?:tel\p{L}{0,12}|tél\p{L}{0,8}|phone|fon|mob\p{L}{0,8}|handy|cell|gsm|тел\p{L}{0,8}|моб\p{L}{0,8})`;
const PHONE_BEFORE = new RegExp(String.raw`(?<![\p{L}\p{M}])${PHONE_WORD}${NUMBER_WORD}`, 'iu');
/** "Tel/Fax", "Tel. und Fax", "T/F": one number for both, which is a phone's */
const PHONE_AND = new RegExp(String.raw`(?<![\p{L}\p{M}])(?:${PHONE_WORD}|T)[^\d\n]{0,6}$`, 'iu');

/** How many characters `digitsOf` looked at, for the tests: long texts must not be read again and again */
export const looked = { at: 0 };

function digitsOf(text: string): string {
	looked.at += text.length;
	return text.replace(/\D/g, '');
}

/** What stands before a gap since the last word: how many digits, and whether it begins like a number (+ or 0) */
interface Run {
	digits: number;
	/** null until something other than a space or a bracket was read */
	begins: boolean | null;
}

/** Whether the gap after `run` stands between two numbers, not inside one */
function separates(run: Run, gap: string, rest: string): boolean {
	const lines = gap.includes('\n');
	if (run.digits < 7 && !lines) return false;
	const right = digitsOf(PHONE_RUN.exec(rest)?.[0] ?? '').length;
	if (!right) return false;
	// "Zimmer 12", and a number on the next line
	if (run.digits < 7) return STARTS_NUMBER.test(rest) && right >= 7;
	if (STARTS_NUMBER.test(rest)) return lines || right >= 7;
	// "0049 (0)221 / 4710123" is one number: before a gap stands a whole one
	const whole = run.digits >= (run.begins ? 11 : 9);
	return whole && (lines || (/\s\/\s/.test(gap) && right >= 7));
}

/** The text with a "|" between numbers that only a space, a slash or a line parts */
function apart(text: string): string {
	let out = '';
	let run: Run = { digits: 0, begins: null };
	let from = 0;
	for (const m of text.matchAll(GAP)) {
		const part = text.slice(from, m.index);
		const words = part.split(NOT_PHONE_CHAR);
		if (words.length > 1) run = { digits: 0, begins: null };
		const last = words.at(-1) ?? '';
		run.digits += digitsOf(last).length;
		const first = run.begins === null ? /[^\s(]/.exec(last) : null;
		if (first) run.begins = first[0] === '+' || first[0] === '0';
		else if (run.begins === null && m[0].includes('/')) run.begins = false;
		from = m.index + m[0].length;
		out += part;
		if (separates(run, m[0], text.slice(from, from + 40))) {
			out += `|${m[0]}`;
			run = { digits: 0, begins: null };
		} else out += m[0];
	}
	return out + text.slice(from);
}

/** "+49 30 23125 417" and "030 23125 417", which one text writes for the same phone */
function sameNumber(a: string, b: string): boolean {
	const [x, y] = [a.replace(SERVICE_CODE, ''), b.replace(SERVICE_CODE, '')];
	if (x === y) return true;
	const [long, short] = x.startsWith('+') ? [x, y] : [y, x];
	if (!long.startsWith('+') || !/^0[1-9]/.test(short)) return false;
	return new RegExp(`^\\+\\d{1,3}0?${short.slice(1)}$`).test(long);
}

/**
 * The phone numbers of a text that holds several, in their order. Only what
 * is clearly one counts: it starts with + or 0, stands behind a word like
 * Tel or Fax, or, where none of these is in the text, is written in groups
 * of nine digits and more ("555-123-4567"). Never an emergency number.
 */
function severalNumbers(sanitized: string): Pasted[] {
	if (URI_SCHEME.test(sanitized) || sanitized.search(EMBEDDED_URI) >= 0) return [];
	const text = apart(
		sanitized
			.replace(URL, ' ')
			.replace(EMAIL, ' ')
			.replace(IPV4, ' ')
			.replace(ISO_DATE, ' ')
			.replace(DOTTED_DATE, ' ')
			.replace(TIME, ' ')
			.replace(MONEY, ' ')
	);
	const found: (Pasted & { clear: boolean })[] = [];
	let from = 0;
	for (const m of text.matchAll(CANDIDATE)) {
		if (MIXED_BEFORE.test(text.slice(Math.max(0, m.index - 80), m.index))) continue;
		const token = m[0].replace(/[\s\-()/.]+$/, '').trim();
		const end = m.index + m[0].length;
		const before = text.slice(Math.max(from, m.index - 40), m.index);
		from = end;
		// The digits after a pause are keys to press, not a number
		if (!token || notAPhoneNumber(token) || /,,\s*$/.test(before) || text[end] === '#') continue;
		const cleaned = cleanChunk(token);
		const plain = cleaned.replace(SERVICE_CODE, '');
		const digits = digitsOf(plain);
		const label = FAX_BEFORE.exec(before) ?? F_BEFORE.exec(before);
		let fax = label !== null && !PHONE_AND.test(before.slice(0, label.index));
		const after = FAX_AFTER.exec(text.slice(end, end + 40));
		if (after) {
			fax = true;
			from = end + after[0].length;
		}
		if (digits.length > 16 || isHelpNumber(cleaned)) continue;
		const clear =
			(/^[+0]/.test(plain) && digits.length >= 7) ||
			((label !== null || PHONE_BEFORE.test(before)) && digits.length >= 6);
		if (!clear && (digits.length < 9 || !/\d[\s\-()/.]+\d/.test(token))) continue;
		const had = found.find((f) => sameNumber(f.number, cleaned));
		if (!had) found.push({ number: cleaned, fax, clear });
		else {
			had.fax &&= fax;
			had.clear ||= clear;
			if (plain.startsWith('+') && had.number.startsWith('0')) had.number = cleaned;
		}
	}
	const clear = found.filter((f) => f.clear);
	return (clear.length ? clear : found).slice(0, MAX_CHOICE).map(({ number, fax }) => ({ number, fax }));
}

/**
 * An emergency number or help line of any country, also behind a code, a
 * country code ("+49 112") or the digit for an outside line ("0 112"), which
 * the server takes off the front.
 */
function isHelpNumber(number: string): boolean {
	const plain = number.replace(SERVICE_CODE, '');
	const digits = plain.replace(/\D/g, '');
	if (EMERGENCY.has(digits)) return true;
	if (plain.startsWith('+')) return [1, 2, 3].some((n) => EMERGENCY.has(digits.slice(n)));
	return digits.length > 3 && EMERGENCY.has(digits.slice(1));
}

/** The emergency numbers and help lines of the server's country; empty while they are not known */
let homeHelp: ReadonlySet<string> = new Set();

export function setHomeHelpNumbers(numbers: Iterable<string>): void {
	homeHelp = new Set(numbers);
}

/** A number at the start of what is written with digits, a blank, and more after it */
const HELP_FIRST = /(?<=(?:^|[^\d\s()\-/.+*#])[\s(]*)(\d{2,6})\s+(?=[+(\d])([\d\s+()\-/.]*)/g;

/**
 * "911 (212) 555-0142" in the US is two numbers. Only the country's own
 * emergency numbers are taken off, and only before a whole number: with +, 0
 * or a bracket in front, or of ten digits. Other countries' ones are the
 * beginning of ordinary numbers ("984 555 0142"). A link is one number.
 */
function helpNumberApart(text: string, home: ReadonlySet<string>): string {
	if (!home.size || URI_SCHEME.test(text)) return text;
	return text.replace(HELP_FIRST, (all: string, help: string, rest: string) => {
		const digits = rest.replace(/\D/g, '').length;
		return home.has(help) && digits >= 7 && (/^[+0(]/.test(rest) || digits >= 10) ? `${help} | ${rest}` : all;
	});
}

/** All numbers of a text with several, or the one of `one`; none where it holds none */
function numbersIn(text: string | null, one: string | null): Pasted[] {
	const several = text === null ? [] : severalNumbers(text);
	// "112, office 030 23125 417": the first number is not the one that is meant
	const [other] = several;
	if (several.length > 1 || (other && one !== null && isHelpNumber(one))) return several;
	return one === null ? [] : [{ number: one, fax: false }];
}

function usable(raw: string, max: number, home: ReadonlySet<string>): string | null {
	if (raw.length > max || RLO.test(raw)) return null;
	const text = helpNumberApart(sanitize(raw), home);
	if (!text || NON_ASCII_NUMBER.test(text) || !HAS_DIGIT.test(text)) return null;
	if (whole(URL, text) || whole(EMAIL, text)) return null;
	return text;
}

/** The numbers Paste takes from `raw`: one, several to pick from, or none */
export function pastedNumbers(raw: string, home = homeHelp): Pasted[] {
	return numbersIn(usable(raw, MAX_PASTE_CHARS, home), pastedNumber(raw, home));
}

/** The numbers the dial pad offers by itself for `raw` */
export function smartPasteNumbers(raw: string, home = homeHelp): Pasted[] {
	const text = usable(raw, MAX_OFFER_CHARS, home);
	return numbersIn(text !== null && text.length > 160 ? null : text, smartPasteNumber(raw, home));
}

/** The number Paste takes from `raw`, or null when it holds none */
function pastedNumber(raw: string, home: ReadonlySet<string>): string | null {
	const text = usable(raw, MAX_PASTE_CHARS, home);
	if (text === null) return null;
	const n = helpNumberAlone(text.replace(/^tel:/i, '')) ?? direct(text, 2, 18);
	if (n) return n;
	// A link whose target is no phone number is not scraped for digits
	if (URI_SCHEME.test(text) && (!text.includes(' ') || PHONE_CHARS.test(text.replace(URI_SCHEME, ''))))
		return null;
	if (PHONE_CHARS.test(text) || notAPhoneNumber(text)) return null;
	return fromSentence(text, false);
}

/** The number the dial pad offers by itself for `raw`, or null */
function smartPasteNumber(raw: string, home: ReadonlySet<string>): string | null {
	const text = usable(raw, MAX_OFFER_CHARS, home);
	if (text === null || text.length > 160) return null;
	if (URI_SCHEME.test(text)) return direct(text, 3, 16);
	const n = direct(text, 6, 16);
	if (n) return CODE_LIKE.test(n) ? null : n;
	if (PHONE_CHARS.test(text) || notAPhoneNumber(text)) return null;
	return fromSentence(text, true);
}

/** What the desktop app's dial shortcut does with a selected text */
export type Selected = { call: string } | { choose: Pasted[] } | { fill: string };

const RUN = /[\d+(#*][\d \t+()\-/.#*]*\d/g;

/**
 * Whether a number, as it is written, may be two: "202 203", "112 110",
 * "030 23125 417 112". "030 23125 112" is one, with the extension 112.
 */
function mayBeTwo(run: string, home: ReadonlySet<string>): boolean {
	// Digit by digit: "1 4 1 1 1 2"
	if (/^[+*#\s]*\d(?:[ .-]+(?:[+*#]\s*)?\d)+$/.test(run)) return false;
	const all = run.replace(/\D/g, '');
	const groups = run.trim().split(/\s+/);
	const first = groups[0] ?? '';
	const last = groups.at(-1) ?? '';
	if (all.length < 7) return /\d[\s.()-]+\d/.test(run) && !isHelpNumber(all) && !/^[+0(#*]/.test(run);
	if (groups.length < 2) return false;
	const before = all.slice(0, -last.length).replace(run.startsWith('+') ? /^$/ : /^00?/, '');
	if (/^\d{3,}$/.test(last) && EMERGENCY.has(last) && before.length >= 10) return true;
	const rest = all.length - first.length;
	return (
		/^\d+$/.test(first) && ((home.has(first) && rest >= 7) || (EMERGENCY.has(first) && all.length >= 12))
	);
}

/** A text as it goes into the dial field: never half a word or a number */
function forField(text: string): string {
	const line = text.replace(/\s+/g, ' ');
	return line.length <= 60 ? line : line.slice(0, line.lastIndexOf(' ', 60)).slice(0, 60);
}

/**
 * Calls the number that is meant: the only one in the text. Several are to
 * pick from. Anything else goes into the field and nobody is called: a text
 * in which no number is read, one whose number may be two or would be put
 * together from two lines, and an emergency number with other words around it.
 */
export function selectedNumber(raw: string, home = homeHelp): Selected {
	const text = sanitize(raw);
	const alone = helpNumberAlone(text.replace(/^tel:/i, ''));
	if (alone) return { call: alone };
	const found = pastedNumbers(raw, home);
	if (found.length > 1) return { choose: found };
	const fill = { fill: forField(text) };
	const number = found[0]?.number;
	if (!number) return fill;
	const link = URI_SCHEME.test(text) && !/\s/.test(text);
	if (link) return { call: number };
	const lines = text.split('\n').map((l) => helpNumberApart(l, home));
	const line = lines.find((l) => pastedNumbers(l, home)[0]?.number === number);
	const run = line?.match(RUN)?.find((w) => cleanChunk(w) === number);
	if (!run || mayBeTwo(run, home)) return fill;
	return isHelpNumber(number) && !PHONE_CHARS.test(text) ? { fill: number } : { call: number };
}
